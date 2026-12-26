package dashboards

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
)

// What a click on a part of a card does. docs/adr/0046 has the reasons.

type clickKind string

// The values are the ones stored in the metadata database.
const (
	// clickSteps offers the next steps of a question that was made without SQL. Every card begins with it.
	clickSteps  clickKind = "steps"
	clickNone   clickKind = "none"
	clickFilter clickKind = "filter"
	// clickDashboard and clickQuestion open another one.
	clickDashboard clickKind = "dashboard"
	clickQuestion  clickKind = "question"
	// clickRows shows the rows behind the part to whoever may explore the connection.
	clickRows clickKind = "rows"
)

const maxClickValues = 20

var clickPeriods = []string{"day", "week", "month", "quarter", "year"}

// click is what a card does. As JSON it is part of the earlier versions of a dashboard, with the identifiers of the filters. In a
// request, a filter of the same dashboard has its name, as in a mapping.
type click struct {
	Kind clickKind `json:"kind"`
	// DashboardID and QuestionID are nil without a target, also after it was deleted.
	DashboardID *string      `json:"dashboard_id,omitempty"`
	QuestionID  *string      `json:"question_id,omitempty"`
	Values      []clickValue `json:"values,omitempty"`

	// The rest is for whoever reads it, and is ignored in a request.

	// TargetName is there if they can open the target, and so can everybody who sees the dashboard. It is also there if the target is
	// in the archive, where they can see it.
	TargetName *string `json:"target_name,omitempty"`
	// Hidden is whether there is a target that they may not know. Only editors hear of it.
	Hidden bool `json:"hidden,omitempty"`
	// Archived is whether the target is in the archive, for whoever can see it there.
	Archived bool `json:"archived,omitempty"`
	// Works is whether a click does all that its author wanted.
	Works bool `json:"works,omitempty"`
}

// clickValue gives a filter or a parameter the value that a column of the result has in the part.
type clickValue struct {
	Column string `json:"column"`
	// Filter is the name of a filter of this dashboard, and FilterID one of this or another. It is nil once the filter was deleted.
	Filter    string  `json:"filter,omitempty"`
	FilterID  *string `json:"filter_id,omitempty"`
	Parameter string  `json:"parameter,omitempty"`
	// Period is what a date in the column stands for, if somebody said it.
	Period string `json:"period,omitempty"`

	// Name, Type and Multiple are those of the filter or the parameter, if the click works.
	Name     string          `json:"name,omitempty"`
	Type     parameters.Type `json:"type,omitempty"`
	Multiple bool            `json:"multiple,omitempty"`
}

// stored leaves out what is only for reading.
func (c click) stored() click {
	c.TargetName, c.Hidden, c.Archived, c.Works = nil, false, false, false
	values := make([]clickValue, len(c.Values))
	for i, v := range c.Values {
		values[i] = clickValue{Column: v.Column, Filter: v.Filter, FilterID: v.FilterID, Parameter: v.Parameter, Period: v.Period}
	}
	if c.Values = values; len(values) == 0 {
		c.Values = nil
	}
	return c
}

func invalidClick(format string, args ...any) error {
	return server.Invalid("invalid_click", fmt.Sprintf(format, args...))
}

func (c *click) validate() error {
	if c == nil {
		return nil
	}
	*c = c.stored()
	switch c.Kind {
	case clickSteps, clickNone, clickRows, clickFilter, clickDashboard, clickQuestion:
	default:
		return invalidClick("What a click does must be steps, none, filter, dashboard, question or rows.")
	}
	if c.DashboardID != nil && c.Kind != clickDashboard || c.QuestionID != nil && c.Kind != clickQuestion {
		return invalidClick("Only a click that opens a dashboard or a question leads to one.")
	}
	if len(c.Values) > maxClickValues {
		return invalidClick("A click can set at most %d values.", maxClickValues)
	}
	if c.Kind == clickFilter && len(c.Values) == 0 {
		return invalidClick("Choose a filter that a click sets.")
	}
	for i, v := range c.Values {
		if err := server.CheckText("column", v.Column, 1, 63); err != nil {
			return err
		}
		if v.Period != "" && !slices.Contains(clickPeriods, v.Period) {
			return invalidClick("The period of a value must be day, week, month, quarter or year.")
		}
		fits := false
		switch c.Kind {
		case clickFilter:
			fits = v.Filter != "" && v.FilterID == nil && v.Parameter == ""
		case clickDashboard:
			fits = v.Filter == "" && v.Parameter == "" && v.FilterID != nil && c.DashboardID != nil
		case clickQuestion:
			fits = v.Filter == "" && v.FilterID == nil && parameters.ValidName(v.Parameter) && c.QuestionID != nil
		case clickSteps, clickNone, clickRows:
		}
		if !fits {
			return invalidClick("A value of a click must name what it sets, which is a filter or a parameter of where the click leads.")
		}
		if slices.ContainsFunc(c.Values[:i], func(other clickValue) bool {
			return other.Filter == v.Filter && other.Parameter == v.Parameter && textOf(other.FilterID) == textOf(v.FilterID)
		}) {
			return invalidClick("A click sets the same filter or parameter twice.")
		}
	}
	return nil
}

// clickColumns are the columns with which findCards reads what a click does, for readClick.
const clickColumns = `c.click, c.click_dashboard_id::text, c.click_question_id::text,
	ARRAY(SELECT v.column_name FROM plotgres.card_click_values v WHERE v.card_id = c.id ORDER BY v.position),
	ARRAY(SELECT v.filter_id::text FROM plotgres.card_click_values v WHERE v.card_id = c.id ORDER BY v.position),
	ARRAY(SELECT coalesce(v.parameter_name, '') FROM plotgres.card_click_values v WHERE v.card_id = c.id ORDER BY v.position),
	ARRAY(SELECT coalesce(v.period, '') FROM plotgres.card_click_values v WHERE v.card_id = c.id ORDER BY v.position)`

type clickRow struct {
	click
	columns, parameters, periods []string
	filters                      []*string
}

func (r *clickRow) fields() []any {
	return []any{&r.Kind, &r.DashboardID, &r.QuestionID, &r.columns, &r.filters, &r.parameters, &r.periods}
}

// read returns nil for what every card has to begin with.
func (r clickRow) read() *click {
	if r.Kind == clickSteps {
		return nil
	}
	for i, column := range r.columns {
		r.Values = append(r.Values, clickValue{Column: column, FilterID: r.filters[i], Parameter: r.parameters[i], Period: r.periods[i]})
	}
	return &r.click
}

// place says who can open something: the identifier of its folder or library.Personal, and its owner.
type audienceOf struct{ folder, owner string }

// includes reports whether whoever can open a can also open the other one, as far as folders decide it.
func (a audienceOf) includes(other audienceOf) bool {
	return other.folder != library.Personal || a.folder == library.Personal && a.owner == other.owner
}

func audienceOfDashboard(ctx context.Context, tx pgx.Tx, id string) (a audienceOf, err error) {
	err = tx.QueryRow(ctx, "SELECT "+library.FolderOf("d")+", "+library.OwnerOf("d")+"::text FROM plotgres.dashboards d WHERE d.id = $1", id).Scan(&a.folder, &a.owner)
	if err != nil {
		return a, fmt.Errorf("find who sees a dashboard: %w", err)
	}
	return a, nil
}

// showClicks says what a click on each card does for one user. Before, the cards have what is stored. filters are those of the
// dashboard that the user may know. Whatever a click leads to is looked up as this user, each time.
func showClicks(ctx context.Context, tx pgx.Tx, user server.User, dashboardID string, cards []cardBody, filters []filterBody) error {
	var dashboardIDs, questionIDs, filterIDs []string
	for _, c := range cards {
		if c.Click == nil {
			continue
		}
		if c.Click.DashboardID != nil {
			dashboardIDs = append(dashboardIDs, *c.Click.DashboardID)
		}
		if c.Click.QuestionID != nil {
			questionIDs = append(questionIDs, *c.Click.QuestionID)
		}
		for _, v := range c.Click.Values {
			if v.FilterID != nil && c.Click.Kind == clickDashboard {
				filterIDs = append(filterIDs, *v.FilterID)
			}
		}
	}
	targets := clickTargets{user: user, dashboardID: dashboardID, filters: filters}
	if len(dashboardIDs)+len(questionIDs) > 0 {
		if err := targets.find(ctx, tx, dashboardID, dashboardIDs, questionIDs, filterIDs); err != nil {
			return err
		}
	}
	for i := range cards {
		if cards[i].Click == nil {
			continue
		}
		shown := targets.show(*cards[i].Click, cards[i])
		if cards[i].Click = &shown; !shown.Works && shown.Kind != clickNone && user.Role == server.RoleViewer {
			cards[i].Click = nil // Nobody who cannot repair it hears of it. The next steps are not for viewers either.
		}
	}
	return nil
}

// clickBoard is a dashboard to which a click leads.
type clickBoard struct {
	name string
	audienceOf
	archived bool
}

// clickTargets is what the clicks of a dashboard lead to.
type clickTargets struct {
	user        server.User
	dashboardID string
	// filters are those of the dashboard itself, which can be an earlier version of it.
	filters []filterBody
	board   audienceOf
	// dashboards are those that the user may see, by identifier, also in the archive. So are the questions.
	dashboards map[string]clickBoard
	questions  map[string]questions.Question
	// others are the filters of these dashboards.
	others map[string]struct {
		filter
		dashboardID string
	}
}

func (t *clickTargets) find(ctx context.Context, tx pgx.Tx, dashboardID string, dashboardIDs, questionIDs, filterIDs []string) (err error) {
	if t.board, err = audienceOfDashboard(ctx, tx, dashboardID); err != nil {
		return err
	}
	t.dashboards = map[string]clickBoard{}
	t.others = map[string]struct {
		filter
		dashboardID string
	}{}
	if len(dashboardIDs) > 0 {
		var (
			id    string
			board clickBoard
		)
		rows, _ := tx.Query(ctx, "SELECT d.id::text, d.name, "+library.FolderOf("d")+", "+library.OwnerOf("d")+"::text, d.archived_at IS NOT NULL FROM plotgres.dashboards d WHERE d.id = ANY ($1::uuid[])", dashboardIDs)
		if _, err := pgx.ForEachRow(rows, []any{&id, &board.name, &board.folder, &board.owner, &board.archived}, func() error {
			if library.MaySee(t.user, board.folder, board.owner) {
				t.dashboards[id] = board
			}
			return nil
		}); err != nil {
			return fmt.Errorf("find where clicks lead: %w", err)
		}
		var f filter
		rows, _ = tx.Query(ctx, "SELECT id::text, name, type, multiple, dashboard_id::text FROM plotgres.dashboard_filters WHERE id = ANY ($1::uuid[])", filterIDs)
		if _, err := pgx.ForEachRow(rows, []any{&f.ID, &f.Name, &f.Type, &f.Multiple, &id}, func() error {
			t.others[f.ID] = struct {
				filter
				dashboardID string
			}{f, id}
			return nil
		}); err != nil {
			return fmt.Errorf("find the filters that clicks set: %w", err)
		}
		if err := t.forgetSecrets(ctx, tx, filterIDs); err != nil {
			return err
		}
	}
	if len(questionIDs) > 0 {
		levels, err := access.All(ctx, tx, t.user)
		if err != nil {
			return err
		}
		if t.questions, err = questions.Find(ctx, tx, questionIDs...); err != nil {
			return err
		}
		for id, q := range t.questions {
			level, needed := levels.Of(q.Connection.ID), access.View
			if q.Archived {
				needed = q.Kind.Editing() // as in the list of the archive
			}
			if !level.Allows(needed) || !library.MaySee(t.user, q.FolderID, q.Owner.ID) {
				delete(t.questions, id)
			}
		}
	}
	return nil
}

// filterOf returns a filter that the user may know of. If a click leads to its own dashboard, it is one of what is shown, also
// of an earlier version.
func (t clickTargets) filterOf(dashboardID, id string) (filter, bool) {
	if dashboardID == t.dashboardID {
		at := slices.IndexFunc(t.filters, func(f filterBody) bool { return f.ID == id })
		if at < 0 {
			return filter{}, false
		}
		return t.filters[at].filter, true
	}
	f, ok := t.others[id]
	return f.filter, ok && f.dashboardID == dashboardID
}

// forgetSecrets takes away the filters of other dashboards that act only on cards which the user cannot see: whoever opens the
// dashboard does not learn of them there either. See reach.
func (t *clickTargets) forgetSecrets(ctx context.Context, tx pgx.Tx, filterIDs []string) error {
	acting := map[string][]*string{} // the questions of the cards, by filter
	var (
		id       string
		question *string
		asked    []string
	)
	rows, _ := tx.Query(ctx, `
		SELECT m.filter_id::text, c.question_id::text FROM plotgres.filter_mappings m JOIN plotgres.cards c ON c.id = m.card_id
		WHERE m.filter_id = ANY ($1::uuid[])`, filterIDs)
	if _, err := pgx.ForEachRow(rows, []any{&id, &question}, func() error {
		acting[id] = append(acting[id], question)
		if question != nil {
			asked = append(asked, *question)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("find on what the filters of clicks act: %w", err)
	}
	if len(acting) == 0 {
		return nil
	}
	levels, err := access.All(ctx, tx, t.user)
	if err != nil {
		return err
	}
	found, err := questions.Find(ctx, tx, asked...)
	if err != nil {
		return err
	}
	for id, on := range acting {
		r := reach{}
		for _, question := range on {
			if question == nil {
				r.deleted = true
				continue
			}
			q, ok := found[*question]
			archived := q.Archived
			q.Archived = false
			switch {
			case !ok || !q.MaySee(t.user, levels.Of(q.Connection.ID)):
				r.hidden = true
			case !archived:
				r.visible = true
			}
		}
		if r.isSecret() {
			delete(t.others, id)
		}
	}
	return nil
}

// show returns a click as the user may know it.
func (t clickTargets) show(c click, card cardBody) click {
	c = c.stored()
	c.Works = true
	name := func(i int, f filter) {
		c.Values[i].Name, c.Values[i].Type, c.Values[i].Multiple = f.Name, f.Type, f.Multiple
	}
	switch c.Kind {
	case clickFilter:
		for i, v := range c.Values {
			at := slices.IndexFunc(t.filters, func(f filterBody) bool { return v.FilterID != nil && f.ID == *v.FilterID })
			if at < 0 { // It was deleted, or acts only on cards that this user cannot see. Both look the same.
				c.Works, c.Values[i].FilterID = false, nil
				continue
			}
			c.Values[i].Filter = t.filters[at].Name
			name(i, t.filters[at].filter)
		}
	case clickDashboard:
		if c.DashboardID == nil {
			c.Works = false
			break
		}
		target, isKnown := t.dashboards[*c.DashboardID]
		if !isKnown {
			return click{Kind: c.Kind, Hidden: true}
		}
		if !t.board.includes(target.audienceOf) {
			c.Works = false
			break
		}
		c.TargetName = &target.name
		c.Archived, c.Works = target.archived, !target.archived
		for i, v := range c.Values {
			f, ok := t.filterOf(*c.DashboardID, textOf(v.FilterID))
			if !ok {
				c.Works, c.Values[i].FilterID = false, nil
				continue
			}
			name(i, f)
		}
	case clickQuestion:
		if c.QuestionID == nil {
			c.Works = false
			break
		}
		q, isKnown := t.questions[*c.QuestionID]
		if !isKnown {
			return click{Kind: c.Kind, Hidden: true}
		}
		if !t.board.includes(audienceOf{q.FolderID, q.Owner.ID}) {
			c.Works = false
			break
		}
		c.TargetName = &q.Name
		c.Archived, c.Works = q.Archived, !q.Archived
		for i, v := range c.Values {
			at := slices.IndexFunc(q.Parameters, func(p parameters.Parameter) bool { return p.Name == v.Parameter })
			if at < 0 {
				c.Works = false
				continue
			}
			p := q.Parameters[at]
			name(i, filter{Name: p.Name, Type: p.Type, Multiple: p.Multiple})
		}
	case clickRows:
		c.Works = card.Question != nil && card.Question.Kind == questions.KindBuilder && card.Question.Access.Allows(access.Explore)
	case clickSteps, clickNone:
	}
	return c
}

// writeClicks stores what clicks do, after the cards and the filters were written. A card that leaves it out keeps what it has.
func writeClicks(ctx context.Context, tx pgx.Tx, user server.User, dashboardID string, in input, ids []string) (leftOut int, err error) {
	if !slices.ContainsFunc(in.Cards, func(c cardInput) bool { return c.Click != nil }) {
		return 0, nil
	}
	cards, err := findCards(ctx, tx, dashboardID)
	if err != nil {
		return 0, err
	}
	state, err := findFilterState(ctx, tx, user, dashboardID)
	if err != nil {
		return 0, err
	}
	board, err := audienceOfDashboard(ctx, tx, dashboardID)
	if err != nil {
		return 0, err
	}
	batch := &pgx.Batch{}
	for i, sent := range in.Cards {
		if sent.Click == nil {
			continue
		}
		at := slices.IndexFunc(cards, func(c card) bool { return c.ID == ids[i] })
		if at < 0 {
			return 0, errUnknownCard
		}
		shown := state.cards[slices.IndexFunc(state.cards, func(c cardBody) bool { return c.ID == ids[i] })]
		if sent.ID != nil && shown.Status == statusNoAccess {
			continue // It stays, as the title does. See writeCards.
		}
		change := clickChange{tx: tx, user: user, dashboardID: dashboardID, board: board, state: state, card: shown, toItself: sent.clickToItself}
		if before := cards[at].Click; before != nil {
			change.before = *before
		}
		next, err := change.resolve(ctx, *sent.Click)
		if refused := new(server.APIError); sent.clickIfAllowed && errors.As(err, &refused) {
			leftOut++
			continue
		}
		if err != nil {
			return 0, err
		}
		batch.Queue("UPDATE plotgres.cards SET click = $2, click_dashboard_id = $3, click_question_id = $4 WHERE id = $1", ids[i], next.Kind, next.DashboardID, next.QuestionID)
		batch.Queue("DELETE FROM plotgres.card_click_values WHERE card_id = $1", ids[i])
		for n, v := range next.Values {
			batch.Queue(`INSERT INTO plotgres.card_click_values (card_id, position, column_name, filter_id, parameter_name, period)
				VALUES ($1, $2, $3, $4, nullif($5, ''), nullif($6, ''))`, ids[i], n+1, v.Column, v.FilterID, v.Parameter, v.Period)
		}
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return 0, fmt.Errorf("write clicks: %w", err)
	}
	return leftOut, nil
}

// clickChange decides what a user may make a click do.
type clickChange struct {
	tx          pgx.Tx
	user        server.User
	dashboardID string
	board       audienceOf
	state       filterState
	card        cardBody
	before      click
	toItself    []string
}

var (
	// The same for one that does not exist and one that is hidden.
	errNoClickDashboard = invalidClick("The dashboard to which a click leads does not exist, or you cannot see it.")
	errNoClickQuestion  = invalidClick("The question to which a click leads does not exist, or you cannot see it.")
)

func errPrivateTarget(what string) error {
	return &server.APIError{Status: http.StatusConflict, Code: "private_target",
		Message: fmt.Sprintf("The %s to which a click leads is private, and others can open this dashboard. Move it to a folder of the team first.", what)}
}

// resolve checks a click that somebody sent, and gives its filters their identifiers. What the card had before can stay, because
// a target can come back from the archive.
func (change clickChange) resolve(ctx context.Context, c click) (click, error) {
	if c.Kind == clickSteps {
		return c, nil
	}
	if change.card.Question == nil {
		return c, invalidClick("Only a card with a question that you can see does something on a click.")
	}
	known := func(name string) (filter, bool) {
		at := slices.IndexFunc(change.state.filters, func(f filter) bool { return f.Name == name })
		if at < 0 || change.state.reaches[change.state.filters[at].ID].isSecret() {
			return filter{}, false
		}
		return change.state.filters[at], true
	}
	c.Values = slices.Clone(c.Values)
	set := func(i int, f filter) {
		c.Values[i].Filter, c.Values[i].FilterID = "", &f.ID
		if f.Type != parameters.Period {
			c.Values[i].Period = "" // Only a period needs it.
		}
	}
	switch c.Kind {
	case clickFilter:
		for i, v := range c.Values {
			f, ok := known(v.Filter)
			if !ok {
				return c, invalidClick("A click sets the filter %.63q, which this dashboard does not have.", v.Filter)
			}
			set(i, f)
		}
	case clickDashboard:
		if change.toItself != nil {
			c.DashboardID = &change.dashboardID
			for i, name := range change.toItself {
				f, ok := known(name)
				if !ok {
					return c, errNoClickDashboard
				}
				set(i, f)
			}
			break
		}
		if c.DashboardID == nil {
			return c, invalidClick("Choose the dashboard that a click opens.")
		}
		id, err := access.ParseID(*c.DashboardID)
		if err != nil {
			return c, errNoClickDashboard
		}
		c.DashboardID = &id
		if textOf(change.before.DashboardID) != id {
			if err := library.RequireDashboard(ctx, change.tx, change.user, id); errors.Is(err, access.ErrNotFound) {
				return c, errNoClickDashboard
			} else if err != nil {
				return c, err
			}
			target, err := audienceOfDashboard(ctx, change.tx, id)
			if err != nil {
				return c, err
			}
			if !change.board.includes(target) {
				return c, errPrivateTarget("dashboard")
			}
		}
		// With the filters that the user may know there, as when they open it.
		target, err := findFilterState(ctx, change.tx, change.user, id)
		if err != nil {
			return c, err
		}
		filters := slices.DeleteFunc(target.filters, func(f filter) bool { return target.reaches[f.ID].isSecret() })
		for i, v := range c.Values {
			filterID, err := access.ParseID(*v.FilterID)
			f, ok := withID(filters, filterID)
			if err != nil || !ok {
				return c, invalidClick("A filter that a click sets is not on its dashboard any more. Choose another one.")
			}
			set(i, f)
		}
	case clickQuestion:
		if c.QuestionID == nil {
			return c, invalidClick("Choose the question that a click opens.")
		}
		id, err := access.ParseID(*c.QuestionID)
		if err != nil {
			return c, errNoClickQuestion
		}
		c.QuestionID = &id
		q, _, err := questions.Open(ctx, change.tx, change.user, id)
		if errors.Is(err, access.ErrNotFound) {
			if textOf(change.before.QuestionID) == id && slices.Equal(change.before.Values, c.Values) {
				return c, nil
			}
			return c, errNoClickQuestion
		}
		if err != nil {
			return c, err
		}
		if textOf(change.before.QuestionID) != id && !change.board.includes(audienceOf{q.FolderID, q.Owner.ID}) {
			return c, errPrivateTarget("question")
		}
		for i, v := range c.Values {
			at := slices.IndexFunc(q.Parameters, func(p parameters.Parameter) bool { return p.Name == v.Parameter })
			if at < 0 {
				return c, invalidClick("%s has no parameter %.63q.", q.Name, v.Parameter)
			}
			if q.Parameters[at].Type != parameters.Period {
				c.Values[i].Period = ""
			}
		}
	case clickRows:
		if change.card.Question.Kind != questions.KindBuilder {
			return c, invalidClick("The rows behind a value can be shown only for questions made in the query builder. Make a question that lists the rows, and let a click open it with the value.")
		}
		if change.before.Kind != clickRows && !change.card.Question.Access.Allows(access.Explore) {
			return c, &server.APIError{Status: http.StatusForbidden, Code: "forbidden", Message: "To show the rows behind a value, you need the access level Explore on the connection of the question."}
		}
	case clickSteps, clickNone:
	}
	return c, nil
}

// clickForVisitor returns what a click does for somebody without an account, or nil if it does nothing. It only ever sets filters
// that they see and can change, from columns that they get. If that is not so for one of them, nothing is left: without it, the
// page would show something else than the author of the click meant.
func clickForVisitor(c cardBody, filters []visitorFilter) *visitorClick {
	if c.Click == nil || c.Click.Kind != clickFilter || !c.Click.Works {
		return nil
	}
	shown := visitorClick{Values: []visitorClickValue{}}
	for _, v := range c.Click.Values {
		isFree := slices.ContainsFunc(filters, func(f visitorFilter) bool { return f.Name == v.Filter && !f.Fixed })
		if !isFree || !c.Question.Visualization.IsForVisitors(v.Column) {
			return nil
		}
		shown.Values = append(shown.Values, visitorClickValue{v.Column, v.Filter, v.Period})
	}
	return &shown
}

// visitorClick is what a click does for a visitor. There is only one kind.
type visitorClick struct {
	Values []visitorClickValue `json:"values"`
}

type visitorClickValue struct {
	Column string `json:"column"`
	Filter string `json:"filter"`
	Period string `json:"period,omitempty"`
}
