package dashboards

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/versions"
)

// content is all that people save of a dashboard, whoever may see it. This is what a version has.
type content struct {
	Name           string     `json:"name"`
	Description    string     `json:"description"`
	RefreshSeconds *int       `json:"refresh_seconds"`
	HideEvents     bool       `json:"hide_events"`
	Tags           []string   `json:"tags"`
	Filters        []filter   `json:"filters"`
	Tabs           []tab      `json:"tabs"`
	Cards          []keptCard `json:"cards"`
	// ImportedFilters is as what an import knows the filters, by their identifiers.
	ImportedFilters map[string][]importedAs `json:"imported_filters,omitempty"`
}

type keptCard struct {
	card
	Feeds feeds `json:"feeds,omitempty"`
	// ConnectionID is that of its question then. The title and the filters are about what was there.
	ConnectionID string `json:"connection_id,omitempty"`
	// Imported is as what an import knows the card. That is gone with the card, and comes back with it.
	Imported []importedAs `json:"imported,omitempty"`
}

// saysTheSame reports whether a card had the same title, text, filters and click. The place does not count.
func (c keptCard) saysTheSame(other keptCard) bool {
	return c.Title == other.Title && textOf(c.Body) == textOf(other.Body) && reflect.DeepEqual(c.Format, other.Format) && maps.Equal(c.Feeds, other.Feeds) && reflect.DeepEqual(c.Click, other.Click)
}

// contentOf reads a dashboard as it is.
func contentOf(ctx context.Context, tx pgx.Tx, id string) (content, error) {
	c := content{Cards: []keptCard{}}
	rows, _ := tx.Query(ctx, "SELECT name, description, refresh_seconds, hide_events, "+library.TagsOf(library.Dashboard, "d.id")+" FROM plotgres.dashboards d WHERE id = $1", id)
	if _, err := pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (struct{}, error) {
		return struct{}{}, row.Scan(&c.Name, &c.Description, &c.RefreshSeconds, &c.HideEvents, &c.Tags)
	}); err != nil {
		return c, fmt.Errorf("read a dashboard: %w", err)
	}
	cards, err := findCards(ctx, tx, id)
	if err != nil {
		return c, err
	}
	mappings, err := findMappings(ctx, tx, id)
	if err != nil {
		return c, err
	}
	for _, found := range cards {
		c.Cards = append(c.Cards, keptCard{card: found, Feeds: mappings[found.ID]})
	}
	if err := addConnections(ctx, tx, c.Cards); err != nil {
		return c, err
	}
	if c.Tabs, err = findTabs(ctx, tx, id); err != nil {
		return c, err
	}
	c.Filters, err = findFilters(ctx, tx, id)
	return c, err
}

// eachClick calls do for what a click does on each card of versions that has one.
func eachClick(all []content, do func(c content, clicked *click)) {
	for _, c := range all {
		for _, kept := range c.Cards {
			if kept.Click != nil {
				do(c, kept.Click)
			}
		}
	}
}

// addConnections says of each card on which connection its question is.
func addConnections(ctx context.Context, tx pgx.Tx, cards []keptCard) error {
	asked := []string{}
	for _, c := range cards {
		if c.QuestionID != nil {
			asked = append(asked, *c.QuestionID)
		}
	}
	if len(asked) == 0 {
		return nil
	}
	connections := map[string]string{}
	var question, connection string
	rows, _ := tx.Query(ctx, "SELECT id::text, connection_id::text FROM plotgres.questions WHERE id = ANY ($1::uuid[])", asked)
	if _, err := pgx.ForEachRow(rows, []any{&question, &connection}, func() error { connections[question] = connection; return nil }); err != nil {
		return fmt.Errorf("find the connections of cards: %w", err)
	}
	for i, c := range cards {
		if c.QuestionID != nil {
			cards[i].ConnectionID = connections[*c.QuestionID]
		}
	}
	return nil
}

// KeepVersion stores what a dashboard is, right before a change gives it another version. The caller has locked it.
func KeepVersion(ctx context.Context, tx pgx.Tx, keeper versions.Keeper, id string) error {
	c, err := contentOf(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := c.addImported(ctx, tx); err != nil {
		return err
	}
	return keeper.Keep(ctx, tx, library.Dashboard, id, c)
}

// versionContent is what one user may see of a version, by the rules for a dashboard.
type versionContent struct {
	Name           string        `json:"name"`
	Description    string        `json:"description"`
	RefreshSeconds *int          `json:"refresh_seconds"`
	HideEvents     bool          `json:"hide_events"`
	Tags           []string      `json:"tags"`
	Filters        []filterBody  `json:"filters"`
	Tabs           []tab         `json:"tabs"`
	Cards          []versionCard `json:"cards"`
}

type versionCard struct {
	cardBody
	// Question takes the place of the whole one, which is as it is now and not as it was.
	Question *questions.Named `json:"question,omitempty"`
}

// see applies the present access of a user to what versions have. What was deleted since is gone from them, as it is
// from a dashboard.
func see(ctx context.Context, tx pgx.Tx, user server.User, id string, all []content) ([]versionContent, error) {
	if err := forgetDeleted(ctx, tx, all); err != nil {
		return nil, err
	}
	var cards []card
	for _, c := range all {
		for _, kept := range c.Cards {
			cards = append(cards, kept.card)
		}
	}
	shown, err := show(ctx, tx, user, cards)
	if err != nil {
		return nil, err
	}
	levels, err := access.All(ctx, tx, user)
	if err != nil {
		return nil, err
	}
	seen := make([]versionContent, len(all))
	for i, c := range all {
		own, mappings := shown[:len(c.Cards):len(c.Cards)], map[string]feeds{}
		shown = shown[len(c.Cards):]
		for j, kept := range c.Cards {
			mappings[kept.ID] = kept.Feeds
			// The question can be on another connection now. Who has no access to the one of then sees only the place.
			// So can it if it is in the archive.
			if own[j].Kind == questionCard && (own[j].Status == statusReady || own[j].Status == statusQuestionArchived) && !levels.Of(kept.ConnectionID).Allows(access.View) {
				own[j] = cardBody{ID: kept.ID, Kind: kept.Kind, Status: statusNoAccess, TabID: kept.TabID, place: kept.place}
			}
		}
		filters, err := arrangeFilters(ctx, tx, user, c.Filters, mappings, own)
		if err != nil {
			return nil, err
		}
		for j, f := range filters {
			// Nobody knows any more who could see where such a list came from.
			if f.Choices != nil && (f.Choices.From == parameters.FromColumn && f.Choices.ConnectionID == "" || f.Choices.From == parameters.FromQuestion && f.Choices.QuestionID == "") {
				filters[j].Choices = f.Choices.ForUse()
			}
		}
		// Where a click leads is looked up now, as for the names of filters and questions.
		if err := showClicks(ctx, tx, user, id, own, filters); err != nil {
			return nil, err
		}
		seen[i] = versionContent{c.Name, c.Description, c.RefreshSeconds, c.HideEvents, c.Tags, filters, c.Tabs, make([]versionCard, len(own))}
		for j, body := range own {
			seen[i].Cards[j].cardBody = body
			if body.Question != nil {
				seen[i].Cards[j].Question = &questions.Named{ID: body.Question.ID, Name: body.Question.Name}
			}
		}
	}
	return seen, nil
}

func forgetDeleted(ctx context.Context, tx pgx.Tx, all []content) error {
	var asked, connections, dashboards, filters []string
	eachClick(all, func(_ content, clicked *click) {
		if clicked.QuestionID != nil {
			asked = append(asked, *clicked.QuestionID)
		}
		if clicked.DashboardID != nil {
			dashboards = append(dashboards, *clicked.DashboardID)
		}
		for _, v := range clicked.Values {
			if v.FilterID != nil {
				filters = append(filters, *v.FilterID)
			}
		}
	})
	for _, c := range all {
		for _, kept := range c.Cards {
			if kept.QuestionID != nil {
				asked = append(asked, *kept.QuestionID)
			}
		}
		for _, f := range c.Filters {
			if f.Choices != nil && f.Choices.QuestionID != "" {
				asked = append(asked, f.Choices.QuestionID)
			}
			if f.Choices != nil && f.Choices.ConnectionID != "" {
				connections = append(connections, f.Choices.ConnectionID)
			}
		}
	}
	questionsLeft, err := versions.Existing(ctx, tx, "plotgres.questions", asked)
	if err != nil {
		return err
	}
	connectionsLeft, err := versions.Existing(ctx, tx, "plotgres.connections", connections)
	if err != nil {
		return err
	}
	dashboardsLeft, err := versions.Existing(ctx, tx, "plotgres.dashboards", dashboards)
	if err != nil {
		return err
	}
	filtersLeft, err := versions.Existing(ctx, tx, "plotgres.dashboard_filters", filters)
	if err != nil {
		return err
	}
	eachClick(all, func(c content, clicked *click) {
		if clicked.QuestionID != nil && !questionsLeft[*clicked.QuestionID] {
			clicked.QuestionID = nil
		}
		if clicked.DashboardID != nil && !dashboardsLeft[*clicked.DashboardID] {
			clicked.DashboardID = nil
		}
		for i, v := range clicked.Values {
			// One of the version itself comes back with it.
			if _, isOwn := withID(c.Filters, textOf(v.FilterID)); v.FilterID != nil && !isOwn && !filtersLeft[*v.FilterID] {
				clicked.Values[i].FilterID = nil
			}
		}
	})
	for _, c := range all {
		for i, kept := range c.Cards {
			if kept.QuestionID != nil && !questionsLeft[*kept.QuestionID] {
				c.Cards[i].QuestionID = nil
			}
		}
		for _, f := range c.Filters {
			if f.Choices != nil && !questionsLeft[f.Choices.QuestionID] {
				f.Choices.QuestionID = ""
			}
			if f.Choices != nil && !connectionsLeft[f.Choices.ConnectionID] {
				f.Choices.ConnectionID = ""
			}
		}
	}
	return nil
}

// readContent reads what KeepVersion wrote, maybe in an older version of Plotgres. A setting that did not exist
// then has the value for whoever leaves it out.
func readContent(document []byte) (c content, err error) {
	if err := json.Unmarshal(document, &c); err != nil {
		return c, fmt.Errorf("read a version of a dashboard: %w", err)
	}
	if c.Tabs == nil {
		c.Tabs = []tab{} // Otherwise restoring it would keep those of now.
	}
	return c, nil
}

// openForVersions checks that the user may see a dashboard, and says which of its versions.
func openForVersions(ctx context.Context, tx pgx.Tx, id string) (sight versions.Sight, err error) {
	user := server.CurrentUser(ctx)
	if err := library.RequireDashboard(ctx, tx, user, id); err != nil {
		return sight, err
	}
	return versions.SightOf(user, nil), nil
}

// listVersions answers with what the dashboard is and was, the newest first.
func (s *Service) listVersions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	page := versions.Page[versionContent]{Versions: []versions.Entry[versionContent]{}}
	id, err := access.PathID(r, "id")
	before, isFirst := 0, false
	if err == nil {
		before, isFirst, err = versions.Before(r)
	}
	if err == nil {
		err = store.InSnapshot(ctx, s.db, func(tx pgx.Tx) error {
			sight, err := openForVersions(ctx, tx, id)
			if err != nil {
				return err
			}
			var (
				facts []versions.Facts
				all   []content
			)
			if isFirst {
				present, err := versions.Current(ctx, tx, library.Dashboard, id)
				if err != nil {
					return err
				}
				c, err := contentOf(ctx, tx, id)
				if err != nil {
					return err
				}
				facts, all, before = append(facts, present), append(all, c), present.Version
			}
			var kept []versions.Kept
			if kept, page.Hidden, page.NextBefore, err = versions.List(ctx, tx, library.Dashboard, id, sight, before); err != nil {
				return err
			}
			for _, v := range kept {
				c, err := readContent(v.Content)
				if err != nil {
					return err
				}
				facts, all = append(facts, v.Facts), append(all, c)
			}
			seen, err := see(ctx, tx, server.CurrentUser(ctx), id, all)
			for i, c := range seen {
				page.Versions = append(page.Versions, versions.Entry[versionContent]{Facts: facts[i], Content: c})
			}
			return err
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("list the versions of a dashboard: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, page)
}

// restoreVersion saves an earlier version once more. It is a change by an editor who has it on the screen: what they
// cannot see of it does not come back, and what they may not change stops it.
func (s *Service) restoreVersion(w http.ResponseWriter, r *http.Request) {
	var given versions.Request
	if !server.ReadJSON(w, r, &given) {
		return
	}
	answer := struct {
		body
		versions.Effects
	}{}
	id, err := access.PathID(r, "id")
	number := 0
	if err == nil {
		number, err = versions.PathVersion(r)
	}
	if err == nil {
		answer.body, err = s.store(r, false, input{}, "version of a dashboard restored", func(ctx context.Context, tx pgx.Tx, in *input) (string, error) {
			if err := lockVersion(ctx, tx, id, given.Version); err != nil {
				return "", err
			}
			again, err := startRestoring(ctx, tx, id, number)
			if err != nil {
				return "", err
			}
			before, err := findUsesWithAudience(ctx, tx, server.CurrentUser(ctx), id)
			if err != nil {
				return "", err
			}
			if *in, err = again.input(); err != nil {
				return "", err
			}
			sent := in.Cards
			in.restores = &number
			in.after = func(ctx context.Context, tx pgx.Tx, saved body) error {
				after, err := findUsesWithAudience(ctx, tx, server.CurrentUser(ctx), id)
				if err != nil {
					return err
				}
				if err := again.connect(ctx, tx, after.content); err != nil {
					return err
				}
				again.compare(sent, saved)
				answer.Effects = endings(again.now, before, after, versions.Restoring, again)
				answer.LeftOut = again.leftOut
				answer.Complete()
				if given.Preview {
					return versions.ErrPreview
				}
				return nil
			}
			if err := in.validate(); err != nil {
				return "", err
			}
			return id, s.replace(ctx, tx, id, in)
		})
	}
	if errors.Is(err, versions.ErrPreview) {
		server.WriteJSON(w, http.StatusOK, answer.Effects)
		return
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("restore a version: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}

// restoring turns a version into what an editor would send to get it back.
type restoring struct {
	then versionContent
	now  body
	used parametersOf
	// differs has the cards whose title, text or filters were others than now, also if the user may not see them.
	differs map[string]bool
	// clicks has the cards on which a click did the same as now, also if the user may not know what.
	clicks map[string]bool
	// lists has the filters whose list is the same as now, also if the user may not see where it comes from.
	lists map[string]bool
	// secret has the filters of the version that the user may not know of in it, because all of their cards are hidden or gone.
	secret map[string]bool
	// narrowed has the filters whose list depended on one of those, and does not now.
	narrowed map[string]bool
	// importedCards and importedFilters are as what an import knew them.
	importedCards, importedFilters map[string][]importedAs
	// leftOut is what cannot come back.
	leftOut []string
}

func startRestoring(ctx context.Context, tx pgx.Tx, id string, number int) (*restoring, error) {
	user := server.CurrentUser(ctx)
	sight, err := openForVersions(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	kept, err := versions.Find(ctx, tx, library.Dashboard, id, sight, number)
	if err != nil {
		return nil, err
	}
	c, err := readContent(kept.Content)
	if err != nil {
		return nil, err
	}
	seen, err := see(ctx, tx, user, id, []content{c})
	if err != nil {
		return nil, err
	}
	present, err := contentOf(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	differs, clicks, imported := map[string]bool{}, map[string]bool{}, map[string][]importedAs{}
	for _, old := range c.Cards {
		imported[old.ID] = old.Imported
		at := slices.IndexFunc(present.Cards, func(other keptCard) bool { return other.ID == old.ID })
		differs[old.ID] = at >= 0 && !old.saysTheSame(present.Cards[at])
		clicks[old.ID] = at >= 0 && reflect.DeepEqual(old.Click, present.Cards[at].Click)
	}
	lists, secret, narrowed := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, f := range c.Filters {
		now, ok := withID(present.Filters, f.ID)
		lists[f.ID] = ok && reflect.DeepEqual(now.Choices, f.Choices)
		at := slices.IndexFunc(seen[0].Filters, func(shown filterBody) bool { return shown.ID == f.ID })
		if at < 0 {
			secret[f.ID] = true
			continue
		}
		if shown := seen[0].Filters[at].Choices; f.Choices != nil && shown != nil && !shown.Hidden {
			narrowed[f.ID] = slices.ContainsFunc(f.Choices.DependsOn, func(d parameters.Dependency) bool {
				return !slices.Contains(shown.DependsOn, d) && (now.Choices == nil || !slices.Contains(now.Choices.DependsOn, d))
			})
		}
	}
	now, err := open(ctx, tx, user, id)
	return &restoring{then: seen[0], now: now, used: usedParameters(ctx, tx, user), differs: differs, clicks: clicks, lists: lists, secret: secret, narrowed: narrowed, importedCards: imported, importedFilters: c.ImportedFilters, leftOut: []string{}}, err
}

// connect makes an import know again what came back.
func (r *restoring) connect(ctx context.Context, tx pgx.Tx, now content) error {
	cards, filters := map[string][]importedAs{}, map[string][]importedAs{}
	for _, c := range now.Cards {
		cards[c.ID] = r.importedCards[c.ID]
	}
	for _, f := range now.Filters {
		filters[f.ID] = r.importedFilters[f.ID]
	}
	return errors.Join(connectImported(ctx, tx, "card", cards), connectImported(ctx, tx, "filter", filters))
}

// hides reports whether the version has a filter that the user may not know of in it.
func (r *restoring) hides(filterID string) bool { return r != nil && r.secret[filterID] }

func (r *restoring) leave(format string, args ...any) {
	r.leftOut = append(r.leftOut, fmt.Sprintf(format, args...))
}

func (r *restoring) input() (input, error) {
	in := input{Name: r.then.Name, Description: r.then.Description, RefreshSeconds: r.then.RefreshSeconds, HideEvents: r.then.HideEvents, Tags: &r.then.Tags, Tabs: &r.then.Tabs, Cards: []cardInput{}}
	filters := []filter{}
	for _, f := range r.then.Filters {
		filters = append(filters, r.filter(f.filter))
	}
	in.Filters = &filters
	for _, f := range r.now.Filters {
		if !r.secret[f.ID] { // The version has such a one, so it is not one to remove. See endings.
			in.KnownFilters = append(in.KnownFilters, f.ID)
		}
	}
	for _, c := range r.then.Cards {
		next, ok, err := r.card(c)
		if err != nil {
			return in, err
		}
		if ok {
			in.Cards = append(in.Cards, next)
		}
	}
	return in, nil
}

// filter returns a filter to send. A list whose source is gone, or that the user may not know, does not come back: a
// hidden one stands for what the filter has now, if it has one.
func (r *restoring) filter(f filter) filter {
	if r.narrowed[f.ID] {
		r.leave("A part of the list of values of the filter %s, because of what you cannot see.", f.title())
	}
	if f.Choices == nil || !f.Choices.Hidden || r.lists[f.ID] {
		return f
	}
	r.leave("The list of values of the filter %s, because what it came from was deleted, or you cannot see it.", f.title())
	if !slices.ContainsFunc(r.now.Filters, func(now filterBody) bool { return now.ID == f.ID && now.Choices != nil }) {
		f.Choices = nil
	}
	return f
}

// card returns what to send for a card, unless it cannot come back.
func (r *restoring) card(then versionCard) (next cardInput, ok bool, err error) {
	next = cardInput{place: then.place}
	if name := nameOfTab(r.then.Tabs, then.TabID); name != "" {
		next.Tab = &name
	}
	at := slices.IndexFunc(r.now.Cards, func(c cardBody) bool { return c.ID == then.ID })
	var now *cardBody
	if at >= 0 {
		now = &r.now.Cards[at]
		next.ID = &now.ID
		// Such a card is only moved. It also has another question if its first one stayed with somebody else.
		if then.Status != statusReady || now.Status != statusReady {
			if r.differs[then.ID] {
				which := "that you cannot see, or could not see then"
				switch {
				case then.Status == statusNoAccess || now.Status == statusNoAccess:
				case now.Status == statusQuestionDeleted:
					which = "whose question was deleted"
				case now.Status == statusQuestionArchived:
					which = "whose question is in the archive"
				}
				r.leave("The title and the filters of a card %s.", which)
			}
			return next, true, nil
		}
		if then.Question != nil && now.Question.ID != then.Question.ID {
			r.leave("What the card %s showed, with its title and its filters, because it has another question now.", nameOfCard(now.Title, now.Question.Name))
			return next, true, nil
		}
		next.Title, next.Body, next.Format = then.Title, then.Body, then.Format
	} else {
		switch then.Status {
		case statusReady:
		case statusNoAccess:
			r.leave("A card that you cannot see.")
			return next, false, nil
		case statusQuestionArchived:
			r.leave("A card whose question is in the archive. Restore the question first.")
			return next, false, nil
		case statusQuestionDeleted:
			r.leave("A card whose question was deleted.")
			return next, false, nil
		}
		next.keptID, next.Kind, next.Title, next.Body, next.Format = &then.ID, then.Kind, then.Title, then.Body, then.Format
		if then.Question != nil {
			next.QuestionID = &then.Question.ID
		}
	}
	if then.Question == nil {
		return next, true, nil
	}
	next.Click = r.click(then)
	mappings, err := r.mappings(then, now)
	next.Mappings = &mappings
	return next, true, err
}

// click returns what to send for a click, or nil if it stays as it is now. One that would do nothing does not come back.
func (r *restoring) click(then versionCard) *click {
	switch {
	case r.clicks[then.ID]:
		return nil
	case then.Click == nil:
		return &click{Kind: clickSteps}
	case then.Click.Works || then.Click.Kind == clickNone:
		again := then.Click.stored()
		if again.Kind == clickFilter {
			for i := range again.Values {
				again.Values[i].FilterID = nil // The name says which one it is, as for a mapping.
			}
		}
		return &again
	}
	r.leave("What a click on the card %s did, because what it needs is gone, in the archive or private, or you cannot see it.", nameOfCard(then.Title, then.Question.Name))
	return nil
}

// mappings leaves out the filters that do not fit the question any more, unless the card has them now too.
func (r *restoring) mappings(then versionCard, now *cardBody) ([]mapping, error) {
	fitting := []mapping{}
	for _, m := range then.Mappings {
		at := slices.IndexFunc(r.then.Filters, func(f filterBody) bool { return f.Name == m.Filter })
		if at < 0 {
			continue
		}
		f := r.then.Filters[at].filter
		if now != nil && r.has(now, m.Parameter, f) {
			fitting = append(fitting, m)
			continue
		}
		declared, err := r.used(then.Question.ID)
		if err != nil {
			return nil, err
		}
		if f.checkParameter(then.Question.Name, declared, m.Parameter) != nil {
			r.leave("The filter %s of the card %s, because its question changed.", f.title(), nameOfCard(then.Title, then.Question.Name))
			continue
		}
		fitting = append(fitting, m)
	}
	return fitting, nil
}

// nameOfCard is what people know a card by.
func nameOfCard(title *string, question string) string {
	if name := textOf(title); name != "" {
		return name
	}
	return question
}

// compare looks for filters that cards should have had back and do not have. A filter that meanwhile acts only on cards
// which the user cannot see is a secret from them, so saving ignores what they send about it.
func (r *restoring) compare(sent []cardInput, saved body) {
	for _, card := range sent {
		if card.Mappings == nil {
			continue
		}
		id := card.ID
		if id == nil {
			id = card.keptID
		}
		at := slices.IndexFunc(saved.Cards, func(c cardBody) bool { return c.ID == *id })
		for _, m := range *card.Mappings {
			if at >= 0 && slices.Contains(saved.Cards[at].Mappings, m) {
				continue
			}
			title := m.Filter
			if i := slices.IndexFunc(r.then.Filters, func(f filterBody) bool { return f.Name == m.Filter }); i >= 0 {
				title = r.then.Filters[i].title()
			}
			name := textOf(card.Title)
			if name == "" && at >= 0 && saved.Cards[at].Question != nil {
				name = saved.Cards[at].Question.Name
			}
			r.leave("The filter %s of the card %s, because it acts on other cards that you cannot see.", title, name)
		}
	}
}

// has reports whether a card has a filter of this type for a parameter now.
func (r *restoring) has(now *cardBody, parameter string, f filter) bool {
	return slices.ContainsFunc(now.Mappings, func(m mapping) bool {
		return m.Parameter == parameter && slices.ContainsFunc(r.now.Filters, func(other filterBody) bool {
			return other.Name == m.Filter && other.ID == f.ID && other.Type == f.Type && other.Multiple == f.Multiple
		})
	})
}
