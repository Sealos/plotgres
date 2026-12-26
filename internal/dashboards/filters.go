package dashboards

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/choices"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	maxFilters            = 20
	maxFilterDefaultBytes = 50_000 // of all filters of a dashboard
)

// filter is an input for the whole dashboard. A new one has no ID yet. People and
// addresses know it by its name, which can change.
type filter struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Label        string          `json:"label"`
	Type         parameters.Type `json:"type"`
	DefaultValue *string         `json:"default_value"`
	// Multiple and DefaultValues are those of a parameter.
	Multiple      bool     `json:"multiple,omitempty"`
	DefaultValues []string `json:"default_values,omitempty"`
	// Choices are what people can choose from, or nil.
	Choices *parameters.Choices `json:"choices,omitempty"`
}

// parameter is what checks the values. It has the name that people know.
func (f filter) parameter() parameters.Parameter {
	return parameters.Parameter{Name: f.title(), Type: f.Type, Multiple: f.Multiple, DefaultValue: f.DefaultValue, DefaultValues: f.DefaultValues}
}

// declared are the filters as parameters with lists, by the names that lists depend on.
func declared(filters []filter) []parameters.Parameter {
	all := make([]parameters.Parameter, len(filters))
	for i, f := range filters {
		all[i] = f.parameter()
		all[i].Name, all[i].Choices = f.Name, f.Choices
	}
	return all
}

// equal reports whether what somebody sent changes nothing about a stored filter. named has the names that the filters
// had before this request, by those that they have in it.
func (f filter) equal(other filter, named map[string]string) bool {
	return f.Name == other.Name && f.Label == other.Label && f.Type == other.Type &&
		f.Multiple == other.Multiple && slices.Equal(f.parameter().Default(), other.parameter().Default()) && f.hasList(other.Choices, named)
}

// hasList reports whether what somebody sent is the list of the filter, as far as they know it.
func (f filter) hasList(sent *parameters.Choices, named map[string]string) bool {
	if f.Choices == nil || sent == nil {
		return f.Choices == sent
	}
	before := *sent
	before.DependsOn = slices.Clone(sent.DependsOn)
	for i, d := range before.DependsOn {
		if name, ok := named[d.On]; ok {
			before.DependsOn[i].On = name
		}
	}
	sent = &before
	return sent.Hidden || reflect.DeepEqual(sent, f.Choices.Without(func(d parameters.Dependency) bool { return !slices.Contains(sent.DependsOn, d) }))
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

// mapping says which filter gives a parameter of a card its value. In a request, the name
// is the one that the filter has in the same request.
type mapping struct {
	Parameter string `json:"parameter"`
	Filter    string `json:"filter"`
}

func invalidFilter(format string, args ...any) error {
	return server.Invalid("invalid_filter", fmt.Sprintf(format, args...))
}

func validateFilters(filters []filter) error {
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
		}
		if f.DefaultValues = parameters.Value(f.DefaultValues).WithoutEmpty(); len(f.DefaultValues) == 0 {
			f.DefaultValues = nil
		}
		p := f.parameter()
		if err := errors.Join(p.CheckKind(), p.CheckValue(p.Default())); err != nil {
			return err
		}
	}
	return nil
}

// checkLists makes sure that a person may use where a new list comes from. A list that they did not
// change stays as it is, also what they do not know about it.
func (change *filterChange) checkLists(ctx context.Context, tx pgx.Tx) error {
	isSecret := func(d parameters.Dependency) bool {
		return slices.ContainsFunc(change.after, func(f filter) bool { return f.Name == d.On && change.reaches[f.ID].isSecret() })
	}
	for i := range change.after {
		f := &change.after[i]
		if f.Choices == nil {
			continue
		}
		stored, _ := withID(change.filters, f.ID)
		kept := change.renamed(stored.Choices)
		if f.Choices.Hidden || kept != nil && (reflect.DeepEqual(f.Choices, stored.Choices) || reflect.DeepEqual(f.Choices, kept.Without(isSecret))) {
			f.Choices = kept
			continue
		}
		if err := change.checkSource(ctx, tx, f); err != nil {
			return err
		}
		if kept != nil && kept.From == f.Choices.From && kept.Table == f.Choices.Table && kept.QuestionID == f.Choices.QuestionID {
			for _, d := range kept.DependsOn {
				if isSecret(d) {
					f.Choices.DependsOn = append(f.Choices.DependsOn, d)
				}
			}
		}
	}
	return parameters.CheckChoices(declared(change.after))
}

// renamed is a stored list with the names that the filters have after the change, without those that
// are gone.
func (change *filterChange) renamed(c *parameters.Choices) *parameters.Choices {
	if c == nil {
		return nil
	}
	next := *c
	next.DependsOn = nil
	for _, d := range c.DependsOn {
		i := slices.IndexFunc(change.filters, func(f filter) bool { return f.Name == d.On })
		if i < 0 {
			continue
		}
		if now, ok := withID(change.after, change.filters[i].ID); ok {
			next.DependsOn = append(next.DependsOn, parameters.Dependency{On: now.Name, Target: d.Target})
		}
	}
	return &next
}

// checkSource also puts the list of a filter in its canonical form.
func (change *filterChange) checkSource(ctx context.Context, tx pgx.Tx, f *filter) error {
	c := f.Choices
	c.Clean()
	switch {
	case c.From == parameters.FromColumn:
		id, err := access.ParseID(c.ConnectionID)
		if err != nil {
			return invalidFilter("Choose the connection of the list of %s.", f.title())
		}
		c.ConnectionID = id
		return access.Require(ctx, tx, change.user, id, access.Explore)
	case c.From == parameters.FromQuestion && c.QuestionID != "":
		id, err := access.ParseID(c.QuestionID)
		if err != nil {
			return err
		}
		q, _, err := questions.Open(ctx, tx, change.user, id)
		if err != nil {
			return questions.ListError(err)
		}
		c.QuestionID = id
		return checkPrivate(ctx, tx, q, change.dashboardID)
	}
	return nil
}

// checkLimits compares only what the person can see, because the rest is a secret. It can
// be more than the limits, with what others added, and must not grow then.
func checkLimits(before, after []filter) error {
	defaultBytes := func(filters []filter) (sum int) {
		for _, f := range filters {
			sum += f.parameter().Default().Bytes()
		}
		return sum
	}
	if len(after) > max(maxFilters, len(before)) {
		return invalidFilter("A dashboard can have at most %d filters.", maxFilters)
	}
	if defaultBytes(after) > max(maxFilterDefaultBytes, defaultBytes(before)) {
		return invalidFilter("The default values of all filters can have at most %d bytes together.", maxFilterDefaultBytes)
	}
	return nil
}

func (f filter) check(value parameters.Value) error { return f.parameter().CheckValue(value) }

// feedsInto reports whether every value of the filter is one of the parameter.
func (f filter) feedsInto(p parameters.Parameter) bool {
	return f.Type == p.Type && (!f.Multiple || p.Multiple)
}

// fits reports whether a mapping of the filter still does something: whether the question uses this parameter, and it can
// have every value of the filter. used is from questions.Question.UsedParameters.
func (f filter) fits(parameter string, used []parameters.Parameter) bool {
	return slices.ContainsFunc(used, func(p parameters.Parameter) bool { return p.Name == parameter && f.feedsInto(p) })
}

func findFilters(ctx context.Context, db access.DB, dashboardID string) ([]filter, error) {
	batch := &pgx.Batch{}
	found := queueFindFilters(batch, dashboardID)
	if err := db.SendBatch(ctx, batch).Close(); err != nil {
		return nil, fmt.Errorf("find filters: %w", err)
	}
	return found(), nil
}

// queueFindFilters is findFilters in a batch. The function that it returns is for after the batch.
func queueFindFilters(batch *pgx.Batch, dashboardID string) func() []filter {
	var filters []filter
	batch.Queue(`
		SELECT id, name, label, type, default_value, multiple, default_values FROM plotgres.dashboard_filters
		WHERE dashboard_id = $1 ORDER BY position, name`, dashboardID).Query(func(rows pgx.Rows) (err error) {
		filters, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (f filter, err error) {
			return f, row.Scan(&f.ID, &f.Name, &f.Label, &f.Type, &f.DefaultValue, &f.Multiple, &f.DefaultValues)
		})
		return err
	})
	lists := choices.QueueOfDashboard(batch, dashboardID)
	return func() []filter {
		for i, f := range filters {
			filters[i].Choices = lists[choices.Key{FilterID: f.ID}]
		}
		return filters
	}
}

// feeds has the filter of each parameter of a card that has one, by its ID.
type feeds map[string]string

// findMappings returns the mappings of each card.
func findMappings(ctx context.Context, db access.DB, dashboardID string) (map[string]feeds, error) {
	found := map[string]feeds{}
	rows, _ := db.Query(ctx, "SELECT card_id, parameter_name, filter_id FROM plotgres.filter_mappings WHERE dashboard_id = $1", dashboardID)
	var cardID, parameter, filterID string
	_, err := pgx.ForEachRow(rows, []any{&cardID, &parameter, &filterID}, func() error {
		if found[cardID] == nil {
			found[cardID] = feeds{}
		}
		found[cardID][parameter] = filterID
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
func reachOf(cards []cardBody, mappings map[string]feeds) map[string]reach {
	reaches := map[string]reach{}
	for _, c := range cards {
		for _, id := range mappings[c.ID] {
			r := reaches[id]
			r.visible = r.visible || c.Status == statusReady
			r.hidden = r.hidden || c.Status == statusNoAccess
			r.deleted = r.deleted || c.Status == statusQuestionDeleted
			reaches[id] = r
		}
	}
	return reaches
}

// showFilters adds the mappings to the cards that the user can see, and returns the
// filters that they may know of.
func showFilters(ctx context.Context, tx pgx.Tx, user server.User, dashboardID string, cards []cardBody) ([]filterBody, error) {
	filters, err := findFilters(ctx, tx, dashboardID)
	if err != nil {
		return nil, err
	}
	mappings, err := findMappings(ctx, tx, dashboardID)
	if err != nil {
		return nil, err
	}
	return arrangeFilters(ctx, tx, user, filters, mappings, cards)
}

// arrangeFilters is showFilters for filters and mappings that were read.
func arrangeFilters(ctx context.Context, tx pgx.Tx, user server.User, filters []filter, mappings map[string]feeds, cards []cardBody) ([]filterBody, error) {
	for i := range cards {
		c := &cards[i]
		if c.Question == nil {
			continue
		}
		c.Mappings = []mapping{}
		for _, parameter := range slices.Sorted(maps.Keys(mappings[c.ID])) {
			f, _ := withID(filters, mappings[c.ID][parameter])
			c.Mappings = append(c.Mappings, mapping{parameter, f.Name})
		}
	}
	reaches, shown := reachOf(cards, mappings), []filterBody{}
	for _, f := range filters {
		if r := reaches[f.ID]; !r.isSecret() {
			if f.Choices != nil {
				f.Choices = f.Choices.Without(func(d parameters.Dependency) bool {
					return slices.ContainsFunc(filters, func(other filter) bool { return other.Name == d.On && reaches[other.ID].isSecret() })
				})
				mayKnow, err := maySeeSource(ctx, tx, user, f.Choices)
				if err != nil {
					return nil, err
				}
				if !mayKnow {
					f.Choices = f.Choices.ForUse()
				}
			}
			shown = append(shown, filterBody{f, r.hidden})
		}
	}
	return shown, nil
}

// maySeeSource reports whether a person may know where a list comes from, to change it.
func maySeeSource(ctx context.Context, tx pgx.Tx, user server.User, c *parameters.Choices) (bool, error) {
	switch {
	case user.Role == server.RoleViewer || user.Link != nil:
		return false, nil
	case c.From == parameters.FromColumn && c.ConnectionID != "":
		level, err := access.On(ctx, tx, user, c.ConnectionID)
		return level.Allows(access.Explore), err
	case c.From == parameters.FromQuestion && c.QuestionID != "":
		_, _, err := questions.Open(ctx, tx, user, c.QuestionID)
		if errors.Is(err, access.ErrNotFound) {
			return false, nil
		}
		return err == nil, err
	}
	return true, nil
}

// filterState is what a dashboard has, with the cards as the user sees them.
type filterState struct {
	filters  []filter
	mappings map[string]feeds // by card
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

// writeFilters stores the filters of the input and what they are mapped to. If it has no
// filters, they stay as they are, and so do the mappings of a card that leaves them out. ids
// are those of the cards, which must have been written and their questions locked. old is
// from before that.
func writeFilters(ctx context.Context, tx pgx.Tx, user server.User, dashboardID string, old filterState, in input, ids []string) error {
	given := map[string][]mapping{} // of the cards that say it
	for i, c := range in.Cards {
		if c.Mappings != nil {
			given[ids[i]] = *c.Mappings
		}
	}
	if in.Filters == nil && len(given) == 0 && len(old.filters) == 0 {
		return nil
	}
	state, err := findFilterState(ctx, tx, user, dashboardID)
	if err != nil {
		return err
	}
	change := filterChange{filterState: state, old: old, named: map[string]filter{}, user: user, dashboardID: dashboardID, keepIDs: in.restores != nil, keepsMappings: in.keepsMappings}
	if in.Filters == nil {
		change.keepAll()
	} else if err := change.merge(ctx, tx, *in.Filters, in.KnownFilters); err != nil {
		return err
	} else if err := change.checkLists(ctx, tx); err != nil {
		return err
	}
	mapped, err := change.resolve(given, usedParameters(ctx, tx, user))
	if err != nil {
		return err
	}

	batch := &pgx.Batch{}
	kept := make([]string, len(change.after))
	for i, f := range change.after {
		kept[i] = f.ID
	}
	batch.Queue("DELETE FROM plotgres.dashboard_filters WHERE dashboard_id = $1 AND id <> ALL ($2)", dashboardID, kept)
	for i, f := range change.after {
		batch.Queue(`INSERT INTO plotgres.dashboard_filters (id, dashboard_id, name, position, label, type, default_value, multiple, default_values)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (id) DO UPDATE SET name = excluded.name, position = excluded.position,
				label = excluded.label, type = excluded.type, default_value = excluded.default_value,
				multiple = excluded.multiple, default_values = excluded.default_values`,
			f.ID, dashboardID, f.Name, i+1, f.Label, f.Type, f.DefaultValue, f.Multiple, f.DefaultValues)
		choices.QueueRemoval(batch, f.ID)
		choices.Queue(batch, choices.Key{FilterID: f.ID}, f.Choices)
	}
	for cardID, mappings := range mapped {
		batch.Queue("DELETE FROM plotgres.filter_mappings WHERE card_id = $1", cardID)
		for parameter, filterID := range mappings {
			batch.Queue(`INSERT INTO plotgres.filter_mappings (card_id, parameter_name, dashboard_id, filter_id)
				VALUES ($1, $2, $3, $4)`, cardID, parameter, dashboardID, filterID)
		}
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("write filters: %w", err)
	}
	return nil
}

// filterChange decides what a user may change about the filters of a dashboard.
type filterChange struct {
	filterState             // before the change, but without the cards that it removes
	old         filterState // with them
	after       []filter
	// named has the filters that the mappings of the request can name.
	named       map[string]filter
	user        server.User
	dashboardID string
	// keepIDs is whether a filter that is new now had its identifier here before. Others get one.
	keepIDs bool
	// keepsMappings is that of the input.
	keepsMappings bool
}

func withID(filters []filter, id string) (filter, bool) {
	i := slices.IndexFunc(filters, func(f filter) bool { return f.ID == id })
	if i < 0 {
		return filter{}, false
	}
	return filters[i], true
}

// losesLastCard is whether the filter acts on nothing any more once the cards are removed.
// One that the person did not know of goes with them. If it stayed, everyone would see it.
func (change *filterChange) losesLastCard(f filter) bool {
	return change.reaches[f.ID] == reach{} && change.old.reaches[f.ID] != reach{}
}

// keepAll changes no filter.
func (change *filterChange) keepAll() {
	for _, f := range change.filters {
		if change.old.reaches[f.ID].isSecret() && change.losesLastCard(f) {
			continue
		}
		change.after = append(change.after, f)
		if !change.reaches[f.ID].isSecret() {
			change.named[f.Name] = f
		}
	}
}

// merge makes the filters the given ones. A filter is removed only if known has it and given
// does not: the person can have got access to its cards after they loaded the dashboard, or
// not know that it exists. Those that act only on cards they cannot see stay as they are,
// whatever the request says about them. One whose ID is gone is made again, because somebody
// else removed it meanwhile.
func (change *filterChange) merge(ctx context.Context, tx pgx.Tx, given []filter, known []string) error {
	sent, named := map[string]bool{}, map[string]string{}
	for _, f := range given {
		if stored, ok := withID(change.filters, f.ID); ok {
			named[f.Name] = stored.Name
		}
	}
	for _, f := range given {
		stored, ok := withID(change.filters, f.ID)
		if !ok {
			if !change.keepIDs {
				if err := tx.QueryRow(ctx, "SELECT gen_random_uuid()").Scan(&f.ID); err != nil {
					return fmt.Errorf("create a filter: %w", err)
				}
			}
			change.named[f.Name] = f
			change.after = append(change.after, f)
			continue
		}
		if sent[f.ID] {
			return invalidFilter("The filter %s is there twice.", f.Name)
		}
		sent[f.ID], change.named[f.Name] = true, f
		if r := change.reaches[f.ID]; r.hidden {
			if r.visible && !stored.equal(f, named) {
				return errLockedFilter(stored)
			}
			f = stored
		}
		change.after = append(change.after, f)
	}
	for i, f := range change.filters {
		if sent[f.ID] {
			continue
		}
		r := change.reaches[f.ID]
		if slices.Contains(known, f.ID) {
			if !r.hidden {
				continue // Removed.
			}
			if r.visible {
				return errLockedFilter(f)
			}
		} else if change.losesLastCard(f) {
			continue
		}
		at := 0
		if i > 0 {
			at = slices.IndexFunc(change.after, func(other filter) bool { return other.ID == change.filters[i-1].ID }) + 1
			if at == 0 {
				at = len(change.after)
			}
		}
		change.after = slices.Insert(change.after, at, f)
	}
	if err := change.checkNames(); err != nil {
		return err
	}
	visible := func(filters []filter, reaches map[string]reach) []filter {
		return slices.DeleteFunc(slices.Clone(filters), func(f filter) bool { return reaches[f.ID].isSecret() })
	}
	if err := checkLimits(visible(change.filters, change.old.reaches), visible(change.after, change.reaches)); err != nil {
		return err
	}
	for _, f := range visible(change.after, change.reaches) {
		if _, ok := change.named[f.Name]; !ok {
			change.named[f.Name] = f
		}
	}
	return nil
}

// checkNames refuses a name that a filter which stays has. This is the only thing that
// somebody can learn about one that they cannot see.
func (change *filterChange) checkNames() error {
	names := map[string]bool{}
	for _, f := range change.after {
		if names[f.Name] {
			return server.Invalid("filter_name_taken", fmt.Sprintf(
				"This dashboard already has another filter named %s, which you may not be able to see. Choose another name.", f.Name))
		}
		names[f.Name] = true
	}
	return nil
}

// resolve validates the mappings and returns the new ones, by card. A card that is not in
// given keeps those that it has.
func (change *filterChange) resolve(given map[string][]mapping, used parametersOf) (map[string]feeds, error) {
	resolved := map[string]feeds{}
	for _, c := range change.cards {
		mappings, isGiven := given[c.ID]
		before := change.mappings[c.ID]
		switch {
		case c.Kind == textCard && isGiven:
			return nil, invalidCard("Only a question can have filters.")
		case c.Question == nil:
			// The user could see it when they began. What is hidden now stays as it is.
			continue
		case !isGiven:
			for _, parameter := range slices.Sorted(maps.Keys(before)) {
				if f, ok := withID(change.after, before[parameter]); ok {
					if err := change.checkFit(c, parameter, f, used); err != nil {
						return nil, err
					}
				}
			}
			continue
		}
		next := feeds{}
		for _, m := range mappings {
			if next[m.Parameter] != "" {
				return nil, invalidFilter("The parameter %.63q of a card has two filters.", m.Parameter)
			}
			f, ok := change.named[m.Filter]
			if !ok {
				return nil, invalidFilter("A card uses the filter %.63q, which this dashboard does not have.", m.Filter)
			}
			if r := change.reaches[f.ID]; before[m.Parameter] != f.ID && r.hidden {
				if !r.visible {
					// Their card can be new again, and they cannot know that the filter is hidden.
					continue
				}
				return nil, errLockedFilter(f)
			}
			if err := change.checkFit(c, m.Parameter, f, used); err != nil {
				return nil, err
			}
			next[m.Parameter] = f.ID
		}
		for parameter, id := range before {
			if next[parameter] != id && change.reaches[id].hidden {
				f, _ := withID(change.filters, id)
				return nil, errLockedFilter(f)
			}
		}
		resolved[c.ID] = next
	}
	return resolved, nil
}

// checkFit looks only at what changes. A mapping can have stopped to fit because the
// question changed, and that must not keep people from saving something else.
func (change *filterChange) checkFit(c cardBody, parameter string, f filter, used parametersOf) error {
	if change.keepsMappings {
		return nil
	}
	if stored, ok := withID(change.filters, f.ID); ok && change.mappings[c.ID][parameter] == f.ID && stored.Type == f.Type && stored.Multiple == f.Multiple {
		return nil
	}
	declared, err := used(c.Question.ID)
	if err != nil {
		return err
	}
	return f.checkParameter(c.Question.Name, declared, parameter)
}

// parametersOf returns the parameters that a question uses.
type parametersOf func(questionID string) ([]parameters.Parameter, error)

// usedParameters reads each question once, and only if it is asked for, because the cards
// come without their SQL and definitions, which can be long.
func usedParameters(ctx context.Context, tx pgx.Tx, user server.User) parametersOf {
	found := map[string][]parameters.Parameter{}
	return func(questionID string) ([]parameters.Parameter, error) {
		if used, ok := found[questionID]; ok {
			return used, nil
		}
		q, _, err := questions.Open(ctx, tx, user, questionID)
		if err != nil {
			return nil, err
		}
		found[questionID], err = q.UsedParameters()
		return found[questionID], err
	}
}

var typeWords = map[parameters.Type]string{
	parameters.Text: "text", parameters.Integer: "whole number", parameters.Number: "number", parameters.Boolean: "true or false",
	parameters.Date: "date", parameters.Timestamp: "date and time", parameters.UUID: "UUID",
	parameters.Period: "period",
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
		if !f.feedsInto(p) {
			return invalidFilter("The filter %s can have several values, but the parameter %s of %s has only one.", f.title(), name, question)
		}
		return nil
	}
	return invalidFilter("%s has no parameter %.63q.", question, name)
}

// FilterValues are what a person chose, by the name of the filter. An empty text is no value.
type FilterValues map[string]parameters.Value

// FilterWithList returns the filters of a dashboard that a person may know of, as parameters with
// their lists, and which of them has this identifier. The error is access.ErrNotFound if none has
// it, or if it has no list. tx must be a snapshot.
func FilterWithList(ctx context.Context, tx pgx.Tx, user server.User, dashboardID, filterID string) (parameters.Parameter, []parameters.Parameter, error) {
	if err := library.RequireDashboard(ctx, tx, user, dashboardID); err != nil {
		return parameters.Parameter{}, nil, err
	}
	state, err := findFilterState(ctx, tx, user, dashboardID)
	if err != nil {
		return parameters.Parameter{}, nil, err
	}
	visible := slices.DeleteFunc(state.filters, func(f filter) bool { return state.reaches[f.ID].isSecret() })
	all := declared(visible)
	i := slices.IndexFunc(visible, func(f filter) bool { return f.ID == filterID })
	if i < 0 || all[i].Choices == nil {
		return parameters.Parameter{}, nil, access.ErrNotFound
	}
	return all[i], all, nil
}

// IsWrittenDefault reports whether a value is the default of a filter that gives it to this parameter of a question, on a
// dashboard that the person sees. Its card runs with it, so the question has to do that too. The caller has checked the
// access to the question.
func IsWrittenDefault(ctx context.Context, db access.DB, user server.User, questionID string, p parameters.Parameter, value parameters.Value) (bool, error) {
	rows, _ := db.Query(ctx, `
		SELECT f.type, f.default_value, f.multiple, f.default_values
		FROM plotgres.cards c JOIN plotgres.dashboards d ON d.id = c.dashboard_id
		JOIN plotgres.filter_mappings m ON m.card_id = c.id JOIN plotgres.dashboard_filters f ON f.id = m.filter_id
		WHERE c.question_id = $2 AND m.parameter_name = $3 AND `+library.Listed("d", "$1"), user.ID, questionID, p.Name)
	filters, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (f filter, err error) {
		return f, row.Scan(&f.Type, &f.DefaultValue, &f.Multiple, &f.DefaultValues)
	})
	if err != nil {
		return false, fmt.Errorf("find the defaults of filters: %w", err)
	}
	return slices.ContainsFunc(filters, func(f filter) bool { return f.feedsInto(p) && slices.Equal(value, f.parameter().Default()) }), nil
}

// CardQuery is what a card runs.
type CardQuery struct {
	QuestionID, connectionID string
	// fed has the filter of each parameter that has one, and filters are all of the dashboard.
	fed     map[string]filter
	filters []filter
}

// CardToRun returns the question of a card and its filters, or access.ErrNotFound. version
// is the one of the dashboard that the client shows, or nil for whichever there is: with
// another one, the filters, their defaults or their mappings could be others than those on
// the screen. The caller checks the user's access to the question.
func CardToRun(ctx context.Context, tx pgx.Tx, user server.User, dashboardID, cardID string, version *int) (CardQuery, error) {
	card := CardQuery{fed: map[string]filter{}}
	var (
		current                  int
		found                    bool
		questionID, connectionID *string
		feeding                  = feeds{}
	)
	batch := &pgx.Batch{}
	batch.Queue(`
		SELECT d.version, q.id::text, q.connection_id::text
		FROM plotgres.dashboards d LEFT JOIN plotgres.cards c ON c.id = $1 AND c.dashboard_id = d.id LEFT JOIN plotgres.questions q ON q.id = c.question_id
		WHERE d.id = $2`, cardID, dashboardID).Query(func(rows pgx.Rows) error {
		_, err := pgx.ForEachRow(rows, []any{&current, &questionID, &connectionID}, func() error {
			found = true
			return nil
		})
		return err
	})
	batch.Queue(`
		SELECT parameter_name, filter_id::text FROM plotgres.filter_mappings WHERE card_id = $1`, cardID).Query(func(rows pgx.Rows) error {
		var parameter, filterID string
		_, err := pgx.ForEachRow(rows, []any{&parameter, &filterID}, func() error {
			feeding[parameter] = filterID
			return nil
		})
		return err
	})
	filters := queueFindFilters(batch, dashboardID)
	allowed := library.QueueRequireDashboard(batch, user, dashboardID) // Last, see access.Recheck.Now.
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return card, fmt.Errorf("find a card: %w", err)
	}
	// Everything was read at once, and counts only in this order: nobody hears of a version or a card of a dashboard
	// that they may not see.
	if err := allowed(); err != nil {
		return card, err
	}
	switch {
	case !found:
		return card, access.ErrNotFound
	case version != nil && *version != current:
		return card, ErrVersionConflict
	case questionID == nil || connectionID == nil:
		return card, access.ErrNotFound
	}
	card.QuestionID, card.connectionID = *questionID, *connectionID
	card.filters = filters()
	for parameter, filterID := range feeding {
		if f, ok := withID(card.filters, filterID); ok {
			card.fed[parameter] = f
		}
	}
	return card, nil
}

// Listed returns the filters of the card that take only what is in their lists, together with all
// others that a person may know of, whose values such a list can depend on.
func (c CardQuery) Listed() []parameters.Parameter {
	var strict []string
	for _, f := range c.fed {
		if f.Choices.IsStrict() {
			strict = append(strict, f.ID)
		}
	}
	if len(strict) == 0 {
		return nil
	}
	filters := slices.Clone(c.filters)
	for i, f := range filters {
		if !slices.Contains(strict, f.ID) {
			filters[i].Choices = nil
		}
		if !slices.ContainsFunc(slices.Collect(maps.Values(c.fed)), func(fed filter) bool { return fed.ID == f.ID }) {
			// The card does not hear of its value, so it is not known whether that is the default.
			filters[i].DefaultValue, filters[i].DefaultValues = nil, nil
		}
	}
	return declared(filters)
}

// Given are the values as those of parameters, without those that are empty.
func (v FilterValues) Given() parameters.Values {
	given := parameters.Values{}
	for name, value := range v {
		if value = value.WithoutEmpty(); len(value) > 0 {
			given[name] = value
		}
	}
	return given
}

// Values gives the parameters that the card's question uses, as it is now, the values of the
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
	for _, p := range declared {
		f, ok := c.fed[p.Name]
		if !ok {
			continue
		}
		value := f.value(given)
		needsValue := value == nil && p.Required && p.Default() == nil
		switch {
		case !f.feedsInto(p):
			if needsValue {
				return nil, errOutdatedFilter(f)
			}
			continue
		case needsValue:
			return nil, server.Invalid("filter_required", fmt.Sprintf("Enter a value for the filter %s.", f.title()))
		case value != nil:
			if err := f.check(value); err != nil {
				return nil, err
			}
			values[p.Name] = value
		}
	}
	for parameter, f := range c.fed {
		// Rows that ignore a filter would look as if they were filtered.
		if !f.fits(parameter, declared) && f.value(given) != nil {
			return nil, errOutdatedFilter(f)
		}
	}
	return values, nil
}

// Defaults are those of the filters, by the parameters of the card that get them.
func (c CardQuery) Defaults() parameters.Values {
	defaults := parameters.Values{}
	for parameter, f := range c.fed {
		defaults[parameter] = f.parameter().Default()
	}
	return defaults
}

const errCodeOutdatedFilter = "filter_outdated"

func errOutdatedFilter(f filter) error {
	return server.Invalid(errCodeOutdatedFilter, fmt.Sprintf(
		"The filter %s does not fit this card any more, because its question changed. Someone who can edit the dashboard can map it again.", f.title()))
}

// value is nil if there is none.
func (f filter) value(given FilterValues) parameters.Value {
	if value := given[f.Name].WithoutEmpty(); len(value) > 0 {
		return value
	}
	return f.parameter().Default()
}
