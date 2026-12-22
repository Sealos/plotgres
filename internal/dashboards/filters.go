package dashboards

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	maxFilters            = 20
	maxFilterDefaultBytes = 50_000 // of all filters of a dashboard
)

// filter is an input for the whole dashboard. Its name identifies it.
type filter struct {
	Name         string          `json:"name"`
	Label        string          `json:"label"`
	Type         parameters.Type `json:"type"`
	DefaultValue *string         `json:"default_value"`
}

func (f filter) equal(other filter) bool {
	return f.Name == other.Name && f.Label == other.Label && f.Type == other.Type && textOf(f.DefaultValue) == textOf(other.DefaultValue)
}

// title is what people know the filter by.
func (f filter) title() string {
	if strings.TrimSpace(f.Label) == "" {
		return f.Name
	}
	return f.Label
}

func textOf(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// filterBody is a filter as a user sees it.
type filterBody struct {
	filter
	// Locked is whether it also acts on a card that the user cannot see. Then they cannot
	// change it.
	Locked bool `json:"locked"`
}

// mapping says which filter gives a parameter of a card its value.
type mapping struct {
	Parameter string `json:"parameter"`
	Filter    string `json:"filter"`
}

func invalidFilter(format string, args ...any) error {
	return server.Invalid("invalid_filter", fmt.Sprintf(format, args...))
}

func validateFilters(filters []filter) error {
	if len(filters) > maxFilters {
		return invalidFilter("A dashboard can have at most %d filters.", maxFilters)
	}
	names := map[string]bool{}
	for i := range filters {
		f := &filters[i]
		switch {
		case !parameters.ValidName(f.Name):
			return invalidFilter("The name of a filter must have at most 63 letters, digits and underscores, and not start with a digit.")
		case names[f.Name]:
			return invalidFilter("There are two filters named %s.", f.Name)
		case !f.Type.Valid():
			return invalidFilter("The filter %s has an unknown type.", f.Name)
		}
		names[f.Name] = true
		if err := server.CheckLine("filter_label", f.Label, 0, 200); err != nil {
			return err
		}
		if textOf(f.DefaultValue) == "" { // An empty text is no value.
			f.DefaultValue = nil
			continue
		}
		if err := f.check(*f.DefaultValue); err != nil {
			return err
		}
	}
	return checkDefaultBytes(filters)
}

func checkDefaultBytes(filters []filter) error {
	defaultBytes := 0
	for _, f := range filters {
		defaultBytes += len(textOf(f.DefaultValue))
	}
	if defaultBytes > maxFilterDefaultBytes {
		return invalidFilter("The default values of all filters can have at most %d bytes together.", maxFilterDefaultBytes)
	}
	return nil
}

func (f filter) check(value string) error {
	return parameters.Parameter{Name: f.title(), Type: f.Type}.CheckValue(value)
}

func findFilters(ctx context.Context, db access.DB, dashboardID string) ([]filter, error) {
	rows, _ := db.Query(ctx, `
		SELECT name, label, type, default_value FROM plotgres.dashboard_filters
		WHERE dashboard_id = $1 ORDER BY position, name`, dashboardID)
	filters, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (f filter, err error) {
		return f, row.Scan(&f.Name, &f.Label, &f.Type, &f.DefaultValue)
	})
	if err != nil {
		return nil, fmt.Errorf("find filters: %w", err)
	}
	return filters, nil
}

// findMappings returns the mappings of each card.
func findMappings(ctx context.Context, db access.DB, dashboardID string) (map[string][]mapping, error) {
	found := map[string][]mapping{}
	rows, _ := db.Query(ctx, `
		SELECT card_id, parameter_name, filter_name FROM plotgres.filter_mappings
		WHERE dashboard_id = $1 ORDER BY card_id, parameter_name COLLATE "C"`, dashboardID)
	var (
		cardID string
		m      mapping
	)
	_, err := pgx.ForEachRow(rows, []any{&cardID, &m.Parameter, &m.Filter}, func() error {
		found[cardID] = append(found[cardID], m)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find filter mappings: %w", err)
	}
	return found, nil
}

// reach says on which cards a filter acts, for one user.
type reach struct{ visible, hidden, deleted bool }

// isSecret is whether the user may not know that the filter exists: its label could
// reveal something about the cards that they cannot see. That stays so if their question
// was deleted, because nobody knows any more who could see it.
func (r reach) isSecret() bool { return !r.visible && (r.hidden || r.deleted) }

// reachOf returns the reach of each filter that has one. cards are as the user sees them.
func reachOf(cards []cardBody, mappings map[string][]mapping) map[string]reach {
	reaches := map[string]reach{}
	for _, c := range cards {
		for _, m := range mappings[c.ID] {
			r := reaches[m.Filter]
			r.visible = r.visible || c.Status == statusReady
			r.hidden = r.hidden || c.Status == statusNoAccess
			r.deleted = r.deleted || c.Status == statusQuestionDeleted
			reaches[m.Filter] = r
		}
	}
	return reaches
}

// showFilters adds the mappings to the cards that the user can see, and returns the
// filters that they may know of.
func showFilters(ctx context.Context, tx pgx.Tx, dashboardID string, cards []cardBody) ([]filterBody, error) {
	filters, err := findFilters(ctx, tx, dashboardID)
	if err != nil {
		return nil, err
	}
	mappings, err := findMappings(ctx, tx, dashboardID)
	if err != nil {
		return nil, err
	}
	for i := range cards {
		if c := &cards[i]; c.Question != nil {
			c.Mappings = append([]mapping{}, mappings[c.ID]...)
		}
	}
	reaches, shown := reachOf(cards, mappings), []filterBody{}
	for _, f := range filters {
		if r := reaches[f.Name]; !r.isSecret() {
			shown = append(shown, filterBody{f, r.hidden})
		}
	}
	return shown, nil
}

// filterState is what a dashboard has, with the cards as the user sees them.
type filterState struct {
	filters  []filter
	mappings map[string][]mapping // by card
	cards    []cardBody
	reaches  map[string]reach // by filter
}

func findFilterState(ctx context.Context, tx pgx.Tx, user server.User, dashboardID string) (state filterState, err error) {
	if state.filters, err = findFilters(ctx, tx, dashboardID); err != nil {
		return state, err
	}
	if state.mappings, err = findMappings(ctx, tx, dashboardID); err != nil {
		return state, err
	}
	cards, err := findCards(ctx, tx, dashboardID)
	if err != nil {
		return state, err
	}
	state.cards, err = show(ctx, tx, user, cards)
	state.reaches = reachOf(state.cards, state.mappings)
	return state, err
}

// errLockedFilter is about a filter that the user can see.
func errLockedFilter(f filter) error {
	return &server.APIError{Status: http.StatusForbidden, Code: "filter_locked",
		Message: fmt.Sprintf("The filter %s also acts on cards that you cannot see, so you cannot change it.", f.title())}
}

// writeFilters stores the filters and what they are mapped to. If filters is nil, they stay
// as they are, and so do the mappings of a card that leaves them out. ids are those of the
// cards, which must have been written and their questions locked. old is from before that.
func writeFilters(ctx context.Context, tx pgx.Tx, user server.User, dashboardID string, old filterState, filters *[]filter, cards []cardInput, ids []string) error {
	mapped := map[string][]mapping{} // of the cards that say it
	for i, c := range cards {
		if c.Mappings != nil {
			mapped[ids[i]] = *c.Mappings
		}
	}
	if filters == nil && len(mapped) == 0 && len(old.filters) == 0 {
		return nil
	}
	state, err := findFilterState(ctx, tx, user, dashboardID)
	if err != nil {
		return err
	}
	change := filterChange{filterState: state}
	if filters == nil {
		// One that was secret must not appear because the card that it acted on is gone.
		change.after = slices.DeleteFunc(slices.Clone(state.filters), func(f filter) bool {
			return old.reaches[f.Name].isSecret() && !state.reaches[f.Name].hidden
		})
	} else if change.after, err = change.merge(*filters); err != nil {
		return err
	}
	for _, c := range state.cards {
		if c.Kind == questionCard && c.Question == nil {
			// The user could see it when they began. What is hidden now stays as it is.
			delete(mapped, c.ID)
		}
	}
	if err := change.check(mapped); err != nil {
		return err
	}

	names := make([]string, len(change.after))
	batch := &pgx.Batch{}
	for i, f := range change.after {
		names[i] = f.Name
		batch.Queue(`INSERT INTO plotgres.dashboard_filters (dashboard_id, name, position, label, type, default_value)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (dashboard_id, name) DO UPDATE
			SET position = excluded.position, label = excluded.label, type = excluded.type, default_value = excluded.default_value`,
			dashboardID, f.Name, i+1, f.Label, f.Type, f.DefaultValue)
	}
	batch.Queue("DELETE FROM plotgres.dashboard_filters WHERE dashboard_id = $1 AND name <> ALL ($2)", dashboardID, names)
	batch.Queue(`DELETE FROM plotgres.filter_mappings
		WHERE card_id IN (SELECT id FROM plotgres.cards WHERE dashboard_id = $1 AND question_id IS NULL)`, dashboardID)
	for cardID, mappings := range mapped {
		batch.Queue("DELETE FROM plotgres.filter_mappings WHERE card_id = $1", cardID)
		for _, m := range mappings {
			batch.Queue(`INSERT INTO plotgres.filter_mappings (card_id, parameter_name, dashboard_id, filter_name)
				VALUES ($1, $2, $3, $4)`, cardID, m.Parameter, dashboardID, m.Filter)
		}
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("write filters: %w", err)
	}
	return nil
}

// filterChange decides what a user may change about the filters of a dashboard.
type filterChange struct {
	filterState // before the change, but without the cards that it removes
	after       []filter
}

func named(filters []filter, name string) (filter, bool) {
	i := slices.IndexFunc(filters, func(f filter) bool { return f.Name == name })
	if i < 0 {
		return filter{}, false
	}
	return filters[i], true
}

// merge returns the filters after the change: the given ones, and those that act on cards
// the user cannot see, at their old places.
func (change filterChange) merge(given []filter) ([]filter, error) {
	after := slices.Clone(given)
	for i, f := range change.filters {
		r := change.reaches[f.Name]
		next, kept := named(given, f.Name)
		// The user can have seen one that is secret now, and then sends it as it is.
		if !r.hidden || kept && f.equal(next) {
			continue
		}
		if r.visible {
			return nil, errLockedFilter(f)
		}
		if kept {
			return nil, invalidFilter("The name %s is taken by a filter for cards that you cannot see. Choose another one.", f.Name)
		}
		at := 0
		if i > 0 {
			at = slices.IndexFunc(after, func(other filter) bool { return other.Name == change.filters[i-1].Name }) + 1
			if at == 0 {
				at = len(after)
			}
		}
		after = slices.Insert(after, at, f)
	}
	if len(after) > maxFilters {
		return nil, invalidFilter("A dashboard can have at most %d filters. Some act on cards that you cannot see.", maxFilters)
	}
	return after, checkDefaultBytes(after)
}

// check validates the mappings: those of the cards in mapped are new, the others stay.
func (change filterChange) check(mapped map[string][]mapping) error {
	for _, c := range change.cards {
		next, given := mapped[c.ID]
		if c.Question == nil {
			if given {
				return invalidCard("Only a question can have filters.")
			}
			continue
		}
		before := change.mappings[c.ID]
		if !given {
			next = before
		}
		parametersSeen := map[string]bool{}
		for _, m := range next {
			if parametersSeen[m.Parameter] {
				return invalidFilter("The parameter %.63q of a card has two filters.", m.Parameter)
			}
			parametersSeen[m.Parameter] = true
			f, known := named(change.after, m.Filter)
			if !known && !given {
				continue // The filter was removed, and its mappings go with it.
			}
			if !known || change.reaches[m.Filter].isSecret() {
				return invalidFilter("A card uses the filter %.63q, which this dashboard does not have.", m.Filter)
			}
			old, existed := named(change.filters, m.Filter)
			isNew := !slices.Contains(before, m)
			if isNew && change.reaches[m.Filter].hidden {
				return errLockedFilter(f)
			}
			if !isNew && existed && old.Type == f.Type {
				// It can have stopped to fit because the question changed. That must not
				// keep people from saving something else.
				continue
			}
			if err := f.checkParameter(c.Question.Name, c.Question.Parameters, m.Parameter); err != nil {
				return err
			}
		}
		for _, m := range before {
			if !slices.Contains(next, m) && change.reaches[m.Filter].hidden {
				f, _ := named(change.filters, m.Filter)
				return errLockedFilter(f)
			}
		}
	}
	return nil
}

var typeWords = map[parameters.Type]string{
	parameters.Text: "text", parameters.Integer: "whole number", parameters.Number: "number", parameters.Boolean: "true or false",
	parameters.Date: "date", parameters.Timestamp: "date and time", parameters.UUID: "UUID",
}

// checkParameter refuses a parameter of another type, because no value would be right for both.
func (f filter) checkParameter(question string, declared []parameters.Parameter, name string) error {
	for _, p := range declared {
		if p.Name != name {
			continue
		}
		if p.Type != f.Type {
			return invalidFilter("The filter %s has the type %q, but the parameter %s of %s has the type %q. Use one filter for each type.",
				f.title(), typeWords[f.Type], name, question, typeWords[p.Type])
		}
		return nil
	}
	return invalidFilter("%s has no parameter %.63q.", question, name)
}

// FilterValues are what a person chose, by the name of the filter. An empty text is no value.
type FilterValues map[string]string

// CardQuery is what a card runs.
type CardQuery struct {
	QuestionID string
	// fed has the filter of each parameter that has one.
	fed map[string]filter
}

// CardToRun returns the question of a card and its filters, or access.ErrNotFound. The
// caller checks the user's access to the question.
func CardToRun(ctx context.Context, db access.DB, dashboardID, cardID string) (CardQuery, error) {
	card := CardQuery{fed: map[string]filter{}}
	rows, _ := db.Query(ctx, `
		SELECT question_id FROM plotgres.cards
		WHERE id = $1 AND dashboard_id = $2 AND question_id IS NOT NULL`, cardID, dashboardID)
	questionID, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[string])
	if errors.Is(err, pgx.ErrNoRows) {
		return card, access.ErrNotFound
	}
	if err != nil {
		return card, fmt.Errorf("find the question of a card: %w", err)
	}
	card.QuestionID = questionID

	rows, _ = db.Query(ctx, `
		SELECT m.parameter_name, f.name, f.label, f.type, f.default_value
		FROM plotgres.filter_mappings m
		JOIN plotgres.dashboard_filters f ON f.dashboard_id = m.dashboard_id AND f.name = m.filter_name
		WHERE m.card_id = $1`, cardID)
	var (
		parameter string
		f         filter
	)
	_, err = pgx.ForEachRow(rows, []any{&parameter, &f.Name, &f.Label, &f.Type, &f.DefaultValue}, func() error {
		card.fed[parameter] = f
		return nil
	})
	if err != nil {
		return card, fmt.Errorf("find the filters of a card: %w", err)
	}
	return card, nil
}

// Values gives the parameters of the card's question, as it is now, the values of the
// filters. A filter without a value leaves its parameters alone, so they have their own
// defaults. Nothing else can set a parameter of a card.
func (c CardQuery) Values(given FilterValues, declared []parameters.Parameter) (parameters.Values, error) {
	known := map[string]bool{}
	for _, f := range c.fed {
		known[f.Name] = true
	}
	for name := range given {
		if !known[name] {
			// Also for a filter of other cards, whose existence can be a secret.
			return nil, server.Invalid("unknown_filter", fmt.Sprintf("This card has no filter named %.63q.", name))
		}
	}
	values := parameters.Values{}
	found := map[string]bool{}
	for _, p := range declared {
		f, ok := c.fed[p.Name]
		if !ok {
			continue
		}
		value := f.value(given)
		switch {
		case value == "" && p.Required && p.DefaultValue == nil:
			return nil, server.Invalid("filter_required", fmt.Sprintf("Enter a value for the filter %s.", f.title()))
		case value == "":
			found[p.Name] = true
		case p.Type == f.Type:
			if err := f.check(value); err != nil {
				return nil, err
			}
			values[p.Name], found[p.Name] = &value, true
		}
	}
	for parameter, f := range c.fed {
		// Rows that ignore a filter would look as if they were filtered.
		if !found[parameter] && f.value(given) != "" {
			return nil, server.Invalid("filter_outdated", fmt.Sprintf(
				"The filter %s does not fit this card any more, because its question changed. Someone who can edit the dashboard can map it again.", f.title()))
		}
	}
	return values, nil
}

func (f filter) value(given FilterValues) string {
	if value := given[f.Name]; value != "" {
		return value
	}
	return textOf(f.DefaultValue)
}
