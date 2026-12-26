package reports

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/jobs"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/runs"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/timeline"
)

// Many mail servers take at most 10 MB, and files grow by a third when they are sent. The
// texts are there twice, as plain text and as HTML.
const (
	maxFile  = 2_000_000
	maxFiles = 4_000_000 // together
	maxTexts = 300_000   // everything else, before it is written as HTML
	maxCards = 30        // with a question

	// maxRows is for a report with few cards. With many, each has fewer: some mail programs
	// cut a message that has more than about 100 KB of HTML.
	maxRows, minRows, rowsOfAll = 20, 5, 120
	maxColumns                  = 8
	maxCell                     = 200 // characters
)

// maxTime is how long the queries of a report can take together. Other reports wait for a
// scheduled one, and a person for a preview.
const maxTime = 5 * time.Minute

// These are for people who may have no access to Plotgres.
const (
	hiddenTitle  = "A card that cannot be shown"
	deletedTitle = "A card that was deleted"
	textTitle    = "A text"

	whyNoAccess  = "The owner of this report has no access to it."
	whyDeleted   = "Its question was deleted."
	whyArchived  = "Its question is in the archive."
	whyIdentity  = "Its database shows each person other rows, so it cannot be sent to others."
	whyForbidden = "An administrator does not allow its data in reports."
	whyFailed    = "Its query failed or took too long."
	whyAway      = "Its database was not available."
	whyUnfit     = "It does not fit the settings of this report."
	whyTooMany   = "This report has too many cards."
	whyTooLong   = "This report is too long for one message."
	whyLate      = "The other cards took too long."
)

// show returns a dashboard as the current user may send it. That is as they see it, except for questions that
// are private to someone else: an administrator can open them, but not send them.
func show(ctx context.Context, tx pgx.Tx, id string) (dashboards.Shown, error) {
	user := server.CurrentUser(ctx)
	dashboard, err := dashboards.Show(ctx, tx, user, id)
	for i, c := range dashboard.Cards {
		if c.Question != nil && !library.MaySend(user.ID, c.Question.FolderID, c.Question.Owner.ID) {
			dashboard.Cards[i] = dashboards.ShownCard{ID: c.ID, Hidden: true, Tab: c.Tab}
		}
	}
	return dashboard, err
}

// content is what to send.
type content struct {
	dashboardID string
	values      map[string]parameters.Value // of filters, by their identifiers
	files       bool
	timeZone    string
	// pictures is whether anybody gets an email, because the other channels have none. A run that began without them is still sent to
	// an address that was added meanwhile.
	pictures bool
}

// head is the beginning of a report.
type head struct {
	Dashboard string
	// At is when it began, in words. The data is not older.
	At      string
	Filters []delivery.Field
	// Link leads to the dashboard with the same filters, without the origin.
	Link           string
	Missing, Cards int
}

// omission is a card that could not be included.
type omission struct {
	cardID, title string
	// why is for recipients, and detail for the owner.
	why, detail string
}

// collected is what a run found.
type collected struct {
	dashboardID string
	parts       []part   // the first one has the head
	origins     []origin // of each part
	omissions   []omission
	// passing is the detail of a card that another attempt could include, or empty.
	passing string
}

// origin is where a part is from. It is empty for what is from no connection.
type origin struct {
	connectionID, questionID string
	// onlyName is whether the part has no data, but the name of a card that is missing. The owner
	// needs the access for that too, but what the connection forbids does not matter.
	onlyName bool
}

// viewer is what somebody may see now of what a report found.
type viewer struct {
	user      server.User
	levels    access.Levels
	questions map[string]questions.Question
}

// viewerOf is for the origins of one report. It returns access.ErrNotFound if this person may not send the
// dashboard at all.
func viewerOf(ctx context.Context, tx pgx.Tx, user server.User, dashboardID string, origins []origin) (v viewer, err error) {
	if err := library.RequireToSend(ctx, tx, user, dashboardID); err != nil {
		return v, err
	}
	var ids []string
	for _, o := range origins {
		if o.questionID != "" {
			ids = append(ids, o.questionID)
		}
	}
	v.user = user
	if v.levels, err = access.All(ctx, tx, user); err == nil {
		v.questions, err = questions.Find(ctx, tx, ids...)
	}
	return v, err
}

func (v viewer) maySee(o origin, rule rules) bool {
	if o.connectionID == "" {
		return true
	}
	q, exists := v.questions[o.questionID]
	return exists && q.MaySee(v.user, v.levels.Of(q.Connection.ID)) && library.MaySend(v.user.ID, q.FolderID, q.Owner.ID) &&
		v.levels.Of(o.connectionID).Allows(access.View) && (o.onlyName || rule.refusal() == "")
}

// connections returns where the parts are from, each once.
func (c *collected) connections() []string {
	var ids []string
	for _, o := range c.origins {
		if o.connectionID != "" && !slices.Contains(ids, o.connectionID) {
			ids = append(ids, o.connectionID)
		}
	}
	return ids
}

// check returns errChanged if someone may not have all of what was found any more. The queries
// can have taken long.
func (c *collected) check(ctx context.Context, tx pgx.Tx, user server.User) error {
	v, err := viewerOf(ctx, tx, user, c.dashboardID, c.origins)
	if errors.Is(err, access.ErrNotFound) {
		return errChanged
	}
	if err != nil {
		return err
	}
	allowed, err := findRules(ctx, tx, c.connections())
	if err != nil {
		return err
	}
	for _, o := range c.origins {
		if rule, exists := allowed[o.connectionID]; !exists && o.connectionID != "" || !v.maySee(o, rule) {
			return errChanged
		}
	}
	return nil
}

var errChanged = &jobs.Failure{Message: "The dashboard, the report or a connection changed while it ran."}

// rules are what a connection allows.
type rules struct{ identity, forbidden bool }

func (r rules) refusal() string {
	switch {
	case r.identity:
		return whyIdentity
	case r.forbidden:
		return whyForbidden
	}
	return ""
}

func findRules(ctx context.Context, db access.DB, connectionIDs []string) (map[string]rules, error) {
	found := map[string]rules{}
	rows, _ := db.Query(ctx, "SELECT id::text, expose_user_identity, forbid_stored_results FROM plotgres.connections WHERE id = ANY ($1::uuid[])", connectionIDs)
	var (
		id string
		r  rules
	)
	_, err := pgx.ForEachRow(rows, []any{&id, &r.identity, &r.forbidden}, func() error {
		found[id] = r
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find what connections allow: %w", err)
	}
	return found, nil
}

// refusals says of each card with a question that cannot be in a report why, by its
// identifier, and whether there is any other card with a question.
func refusals(ctx context.Context, db access.DB, dashboard dashboards.Shown) (why map[string]string, included bool, err error) {
	var ids []string
	for _, c := range dashboard.Cards {
		if c.Question != nil {
			ids = append(ids, c.Question.Connection.ID)
		}
	}
	allowed, err := findRules(ctx, db, ids)
	why = map[string]string{}
	for _, c := range dashboard.Cards {
		switch {
		case c.Hidden:
			why[c.ID] = whyNoAccess
		case c.Deleted:
			why[c.ID] = whyDeleted
		case c.Archived:
			why[c.ID] = whyArchived
		case c.Question != nil:
			if refusal := allowed[c.Question.Connection.ID].refusal(); refusal != "" {
				why[c.ID] = refusal
			} else {
				included = true
			}
		}
	}
	return why, included, err
}

// nothingLeft is why a dashboard cannot be sent, or empty. If it has questions and none of them
// may be included, its texts are not sent either: the owner may have lost the access.
func nothingLeft(user server.User, dashboard dashboards.Shown, why map[string]string, included bool) string {
	switch {
	case !library.MaySend(user.ID, dashboard.FolderID, dashboard.OwnerID): // An administrator can open it.
		return "This dashboard is private to someone else, and only they can send it."
	case included:
		return ""
	case len(dashboard.Cards) == 0:
		return "The dashboard is empty."
	case len(why) == 0:
		return "" // Only texts.
	}
	reasons := []string{}
	for _, c := range dashboard.Cards {
		if reason := why[c.ID]; reason != "" && !slices.Contains(reasons, reason) {
			reasons = append(reasons, reason)
		}
	}
	return "None of the cards can be in a report. " + strings.Join(reasons, " ")
}

// chosen is a filter with the value that a report has for it, or its default.
type chosen struct {
	dashboards.ShownFilter
	given parameters.Value
}

func (c chosen) value() parameters.Value {
	if c.given != nil {
		return c.given
	}
	return c.Default
}

// choose finds the filters of the values. It refuses one that is gone, because without it the
// report would send more than its owner wanted.
func choose(dashboard dashboards.Shown, values map[string]parameters.Value) ([]chosen, error) {
	var all []chosen
	found := 0
	for _, f := range dashboard.Filters {
		value, given := values[f.ID]
		if given {
			found++
			if err := f.Check(value); err != nil {
				return nil, &jobs.Failure{Message: "The filter " + f.Title + " does not take the value of this report any more. Edit the report and enter another one.", Final: true}
			}
		}
		all = append(all, chosen{f, value})
	}
	if found < len(values) {
		return nil, &jobs.Failure{Message: "A filter that this report uses is not on the dashboard any more, or acts on no card that its owner can see. Edit the report to go on without it.", Final: true}
	}
	return all, nil
}

// collect runs the cards for whoever sent the request, one after the other. A *jobs.Failure
// says why nothing can be sent.
func (s *Service) collect(r *http.Request, scheduled bool, what content) (*collected, error) {
	ctx, cancel := context.WithTimeout(r.Context(), maxTime)
	defer cancel()
	var (
		dashboard dashboards.Shown
		why       map[string]string
		filters   []chosen
		begin     head
		days      map[string]string
	)
	err := store.InSnapshot(ctx, s.db, func(tx pgx.Tx) (err error) {
		if dashboard, err = show(ctx, tx, what.dashboardID); errors.Is(err, access.ErrNotFound) {
			return &jobs.Failure{Message: "The dashboard is private to someone else now, or was deleted.", Final: true}
		} else if err != nil {
			return err
		}
		var included bool
		if why, included, err = refusals(ctx, tx, dashboard); err != nil {
			return err
		}
		if reason := nothingLeft(server.CurrentUser(ctx), dashboard, why, included); reason != "" {
			return &jobs.Failure{Message: reason, Final: true}
		}
		if filters, err = choose(dashboard, what.values); err != nil {
			return err
		}
		if days, err = s.daysOf(ctx, tx, dashboard, filters); err != nil {
			return err
		}
		begin.At, err = localTime(ctx, tx, what.timeZone)
		return err
	})
	if err != nil {
		return nil, err
	}
	begin.Dashboard, begin.Link = dashboard.Name, link(dashboard.ID, filters)
	for _, f := range filters {
		if value := f.value(); value != nil {
			begin.Filters = append(begin.Filters, delivery.Field{Name: f.Title, Value: delivery.Shorten(f.Describe(value)+days[f.Name], maxCell)})
		}
	}

	c := collection{Service: s, r: r.WithContext(ctx), scheduled: scheduled, what: what, dashboard: dashboard, filters: filters, names: map[string]bool{},
		collected: collected{dashboardID: dashboard.ID, parts: []part{{}}, origins: []origin{{}}}}
	c.rows = min(max(rowsOfAll/max(len(dashboard.Cards), 1), minRows), maxRows)
	tab := ""
	for _, card := range dashboard.Cards {
		first := len(c.parts)
		if err := c.add(card, why[card.ID]); err != nil {
			if r.Context().Err() != nil {
				err = context.Cause(r.Context())
			}
			return nil, err
		}
		if card.Tab != tab {
			tab = card.Tab
			c.parts[first].Section.Group = tab
		}
	}
	begin.Missing, begin.Cards = len(c.omissions), len(dashboard.Cards)
	c.parts[0].Head = &begin
	return &c.collected, nil
}

// daysOf says which days the words of periods mean, by the name of the filter, because a message
// is also read later. It leaves out those that mean other days in the time zones of other cards.
func (s *Service) daysOf(ctx context.Context, tx pgx.Tx, dashboard dashboards.Shown, filters []chosen) (map[string]string, error) {
	days, calendars := map[string]string{}, map[string]parameters.Calendar{}
	for _, f := range filters {
		if !f.IsWord(f.value()) {
			continue
		}
		var found []string
		for _, card := range dashboard.Cards {
			if card.Question == nil || !slices.Contains(card.Filters, f.Name) {
				continue
			}
			id := card.Question.Connection.ID
			calendar, known := calendars[id]
			if !known {
				var err error
				if calendar, err = s.calendars.Of(ctx, tx, id); err != nil {
					return nil, err
				}
				calendars[id] = calendar
			}
			bounds, _ := parameters.PeriodBounds(f.value()[0], calendar)
			if text := " (" + bounds.Describe() + ")"; !slices.Contains(found, text) {
				found = append(found, text)
			}
		}
		if len(found) == 1 {
			days[f.Name] = found[0]
		}
	}
	return days, nil
}

// localTime says what time it is now in a time zone, or in UTC if there is none.
func localTime(ctx context.Context, tx pgx.Tx, timeZone string) (string, error) {
	// PostgreSQL has the rules of the time zones, as for the schedules. The setting ends with the
	// transaction.
	var now time.Time
	err := tx.QueryRow(ctx, "SELECT set_config('TimeZone', coalesce((SELECT name FROM pg_timezone_names WHERE name = $1), 'UTC'), true)", timeZone).Scan(&timeZone)
	if err == nil {
		err = tx.QueryRow(ctx, "SELECT now()::timestamp").Scan(&now)
	}
	if err != nil {
		return "", fmt.Errorf("find the local time: %w", err)
	}
	return now.Format("2 January 2006 at 15:04") + " (" + strings.ReplaceAll(timeZone, "_", " ") + ")", nil
}

// collection is a report while its cards run.
type collection struct {
	*Service
	collected
	r         *http.Request
	scheduled bool
	what      content
	dashboard dashboards.Shown
	filters   []chosen
	rows      int // of each table

	run                    int             // cards that ran
	texts, files, pictures int             // bytes so far
	names                  map[string]bool // of files
}

// add adds a card, or says why it is missing. An error ends the report.
func (c *collection) add(card dashboards.ShownCard, refusal string) error {
	if refusal != "" {
		c.omit(card, refusal, refusal)
		return nil
	}
	if card.Question == nil {
		c.include(card, "", delivery.Section{Title: card.Title, Text: card.Text, Formatted: card.Format == dashboards.Markdown}, nil)
		return nil
	}
	if c.run++; c.run > maxCards {
		c.omit(card, whyTooMany, fmt.Sprintf("A report runs at most %d cards.", maxCards))
		return nil
	}
	if c.r.Context().Err() != nil {
		return c.late(card)
	}
	table := newTable(card.Question, c.rows, c.publicOrigin)
	table.draws = c.what.pictures
	var file *runs.File
	if c.what.files {
		file = runs.NewFile(min(maxFile, maxFiles-c.files))
	}
	var connectionID string
	summary, err := c.runner.RunCard(c.r, runs.Card{DashboardID: c.dashboard.ID, ID: card.ID, Version: c.dashboard.Version, Filters: c.valuesFor(card)}, c.scheduled,
		func(id string) (query.Consumer, error) {
			// The question can be on another connection by now.
			allowed, err := findRules(c.r.Context(), c.db, []string{id})
			if err != nil {
				return nil, err
			}
			if allowed[id].refusal() != "" {
				return nil, errChanged
			}
			connectionID = id
			return both{table, file}, nil
		})
	if err != nil {
		return c.explain(card, err)
	}
	section := table.section(card.Title, summary)
	c.draw(&section, table, card.Title, card.ID, summary)
	var attached *delivery.File
	if file != nil {
		attached = c.attach(&section, table, file, card.Title, summary)
	}
	c.include(card, connectionID, section, attached)
	return nil
}

// late is for a card after the time of the whole report, or the end of the request.
func (c *collection) late(card dashboards.ShownCard) error {
	if !errors.Is(context.Cause(c.r.Context()), context.DeadlineExceeded) {
		return context.Cause(c.r.Context())
	}
	c.omit(card, whyLate, "The report has no more time. Make its queries faster, or use fewer cards.")
	return nil
}

// explain says why a card is missing whose query did not end well.
func (c *collection) explain(card dashboards.ShownCard, err error) error {
	known := new(results.RunError)
	switch {
	case errors.Is(err, errChanged), errors.Is(err, dashboards.ErrVersionConflict):
		return errChanged
	case c.r.Context().Err() != nil:
		return c.late(card)
	case errors.Is(err, access.ErrNotFound):
		card = dashboards.ShownCard{ID: card.ID, Hidden: true} // It is hidden now, so nobody may learn its name.
		c.omit(card, whyNoAccess, whyNoAccess)
	case errors.As(err, &known):
		why := whyUnfit
		switch {
		case known.Passing:
			why, c.passing = whyAway, known.Message
		case known.Database, known.Canceled:
			why = whyFailed
		}
		c.omit(card, why, known.Message)
	default:
		const message = "Something went wrong. An administrator can find the details in the server log."
		c.logger.LogAttrs(c.r.Context(), slog.LevelError, "a card of a report failed", slog.String("card_id", card.ID), slog.Any("error", err))
		c.passing = message
		c.omit(card, whyAway, message)
	}
	return nil
}

// titleOf names a card for people, also one without a title.
func titleOf(card dashboards.ShownCard) string {
	switch {
	case card.Title != "":
		return card.Title
	case card.Hidden, card.Archived:
		return hiddenTitle
	case card.Deleted:
		return deletedTitle
	}
	return textTitle // Any other card has the name of its question.
}

func (c *collection) omit(card dashboards.ShownCard, why, detail string) {
	title, from := titleOf(card), origin{}
	if card.Question != nil {
		from = origin{card.Question.Connection.ID, card.Question.ID, true}
	}
	c.omissions = append(c.omissions, omission{card.ID, title, why, detail})
	c.parts, c.origins = append(c.parts, part{Section: delivery.Section{Title: title, Note: "This card is missing. " + why}}), append(c.origins, from)
}

func (c *collection) include(card dashboards.ShownCard, connectionID string, section delivery.Section, file *delivery.File) {
	size := sizeOf(section)
	if c.texts+size > maxTexts {
		c.omit(card, whyTooLong, whyTooLong)
		return
	}
	c.texts += size
	if file != nil {
		c.files += len(file.Content)
	}
	if section.Picture != nil {
		c.pictures += weightOf(section.Picture)
	}
	from := origin{connectionID: connectionID}
	if card.Question != nil {
		from.questionID = card.Question.ID
	}
	c.parts, c.origins = append(c.parts, part{Section: section, File: file}), append(c.origins, from)
}

// sizeOf leaves out the picture, which has a limit of its own: it must never take the room of another card.
func sizeOf(section delivery.Section) int {
	size := len(section.Title) + len(section.Text)
	for _, f := range section.Figures {
		size += len(f.Name) + len(f.Value) + len(f.Row) + len(f.Detail) + len(f.Look.Address)
	}
	if section.Table != nil {
		for _, column := range section.Table.Columns {
			size += len(column.Name)
		}
		for _, row := range section.Table.Rows {
			for _, cell := range row {
				size += len(cell)
			}
		}
		for _, row := range section.Table.Looks {
			for _, look := range row {
				size += len(look.Address)
			}
		}
	}
	return size
}

// attach returns the file of a card, and says in its section what it has. There is none if every column is hidden.
func (c *collection) attach(section *delivery.Section, table *table, file *runs.File, title string, summary query.Summary) *delivery.File {
	if len(table.shown) == 0 {
		return nil
	}
	content, rows, whole := file.End(summary)
	if rows == 0 && !whole {
		section.FileNote = "Its file is too large for this message."
		return nil
	}
	name := runs.FileName(delivery.Shorten(title, 80))
	for n := 2; c.names[name]; n++ {
		name = runs.FileName(delivery.Shorten(title, 80) + " " + strconv.Itoa(n))
	}
	c.names[name] = true
	if section.FileNote = "All rows are in the file " + name + "."; !whole {
		section.FileNote = fmt.Sprintf("The first %d rows are in the file %s.", rows, name)
	}
	return &delivery.File{Name: name, Content: content}
}

// valuesFor leaves out the values that a card has no use for, which it would refuse.
func (c *collection) valuesFor(card dashboards.ShownCard) dashboards.FilterValues {
	values := dashboards.FilterValues{}
	for _, f := range c.filters {
		if f.given != nil && slices.Contains(card.Filters, f.Name) {
			values[f.Name] = f.given
		}
	}
	return values
}

// both gives a result to a table and to a file, which can be nil. The file has the columns that the table does not
// hide, because it can go to people who cannot open the question.
type both struct {
	table *table
	file  *runs.File
}

// About implements timeline.Aware.
func (b both) About(run timeline.Run) { b.table.About(run) }

func (b both) Columns(ctx context.Context, columns []query.Column) error {
	if err := b.table.Columns(ctx, columns); err != nil || b.file == nil {
		return err
	}
	return b.file.Columns(ctx, pick(b.table.shown, columns))
}

func (b both) Row(ctx context.Context, values [][]byte) error {
	if b.file != nil {
		_ = b.file.Row(ctx, pick(b.table.shown, values)) // It never fails.
	}
	return b.table.Row(ctx, values)
}

// pick returns what is at the places of these columns.
func pick[T any](shown []questions.Shown, all []T) []T {
	picked := make([]T, len(shown))
	for i, c := range shown {
		picked[i] = all[c.Position]
	}
	return picked
}
