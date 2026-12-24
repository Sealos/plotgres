package runs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/builder"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// shownChoices is how many values an answer has. For others, people search.
	shownChoices = 100
	// loadedChoices and loadedBytes bound what is read of a list at once. A longer one is searched by
	// the database if it is a column, and otherwise ends there.
	loadedChoices = 5000
	loadedBytes   = 1_000_000
	maxSearch     = 200
	// extraTime is how long a search can take longer to put first what is exactly what somebody typed. No index helps
	// with that in many tables, and what the search found waits for it.
	extraTime = 2 * time.Second
)

// ListSearch is what somebody looks for in a list.
type ListSearch struct {
	Search string `json:"search"`
	// Selected are chosen values whose labels are asked for. Those that are not in the list are left out.
	Selected []string `json:"selected"`
	// Refresh reads the list again, also if it was read a moment ago.
	Refresh bool `json:"refresh"`
}

func (in ListSearch) validate() error {
	if len(in.Selected) > 1000 {
		return server.Invalid("invalid_selected", "At most 1000 values can be looked up at once.")
	}
	return server.CheckText("search", in.Search, 0, maxSearch)
}

// listAnswer is a part of a list.
type listAnswer struct {
	Choices  []parameters.Choice `json:"choices"`
	Selected []parameters.Choice `json:"selected"`
	// Unchecked are chosen values of which it is not known whether they are in the list, because it is too long.
	Unchecked []string `json:"unchecked,omitempty"`
	// More is whether there are values that Choices does not have.
	More bool `json:"more"`
}

// listOwner is what a list belongs to: a saved question, or nothing for a dashboard or a draft.
type listOwner struct {
	connectionID, questionID string
	// level is what the person needs on the connection of a column.
	level access.Level
}

// listBusy is the code of a list that could be there in a moment.
const listBusy = "choices_unavailable"

var (
	errNoList     = server.Invalid("choices_failed", "This list does not exist any more. Someone who can edit it can choose another one.")
	errListHidden = server.Invalid("choices_failed", "You have no access to where this list comes from, so you do not get its values.")
	errListBroken = server.Invalid("choices_failed", "This list does not work any more, because the database or the question behind it changed. Someone who can edit it can repair it.")
)

func (s *Service) listOfQuestion(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ListSearch
		Values parameters.Values `json:"values"`
	}
	s.answerList(w, r, &in, func(r *http.Request) (listAnswer, error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return listAnswer{}, err
		}
		var q questions.Question
		err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
			q, _, err = questions.Open(r.Context(), tx, server.CurrentUser(r.Context()), id)
			return err
		})
		if err != nil {
			return listAnswer{}, err
		}
		i := slices.IndexFunc(q.Parameters, func(p parameters.Parameter) bool { return p.Name == r.PathValue("name") })
		if i < 0 || q.Parameters[i].Choices == nil {
			return listAnswer{}, access.ErrNotFound
		}
		return s.search(r, listOwner{q.Connection.ID, q.ID, access.View}, q.Parameters[i], q.Parameters, in.Values, in.ListSearch)
	})
}

func (s *Service) listOfDashboard(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ListSearch
		Filters dashboards.FilterValues `json:"filters"`
	}
	s.answerList(w, r, &in, func(r *http.Request) (listAnswer, error) {
		dashboardID, err := access.PathID(r, "id")
		if err != nil {
			return listAnswer{}, err
		}
		filterID, err := access.PathID(r, "filter_id")
		if err != nil {
			return listAnswer{}, err
		}
		var (
			p   parameters.Parameter
			all []parameters.Parameter
		)
		err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
			p, all, err = dashboards.FilterWithList(r.Context(), tx, server.CurrentUser(r.Context()), dashboardID, filterID)
			return err
		})
		if err != nil {
			return listAnswer{}, err
		}
		return s.search(r, listOwner{level: access.View}, p, all, in.Filters.Given(), in.ListSearch)
	})
}

// listOfDraft is for a list that is not saved yet. Its column can be any that the person may explore.
func (s *Service) listOfDraft(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ListSearch
		Parameters []parameters.Parameter `json:"parameters"`
		Parameter  string                 `json:"parameter"`
		Values     parameters.Values      `json:"values"`
	}
	s.answerList(w, r, &in, func(r *http.Request) (listAnswer, error) {
		if err := (parameters.Template{}).Check(in.Parameters); err != nil {
			return listAnswer{}, err
		}
		i := slices.IndexFunc(in.Parameters, func(p parameters.Parameter) bool { return p.Name == in.Parameter })
		if i < 0 || in.Parameters[i].Choices == nil || in.Parameters[i].Choices.Hidden {
			return listAnswer{}, access.ErrNotFound
		}
		return s.search(r, listOwner{level: access.Explore}, in.Parameters[i], in.Parameters, in.Values, in.ListSearch)
	})
}

// VisitedList is a list that a visitor asks for.
type VisitedList struct {
	DashboardID string
	CardID      *string
	Filter      string
	Search      ListSearch
	Filters     dashboards.FilterValues
}

// ListForVisitor answers with a list for the visitor of the request, with the access that the maker
// of the link has now. The errors are those of RunForVisitor.
func (s *Service) ListForVisitor(w http.ResponseWriter, r *http.Request, visited VisitedList) {
	r = r.WithContext(query.InBackground(r.Context()))
	var answer listAnswer
	err := visited.Search.validate()
	if err == nil {
		var (
			p      parameters.Parameter
			all    []parameters.Parameter
			values parameters.Values
		)
		err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
			p, all, values, err = dashboards.ListForVisitor(r.Context(), tx, visited.DashboardID, visited.CardID, visited.Filter, visited.Filters)
			return err
		})
		if errors.Is(err, access.ErrNotFound) {
			err = errNoList // The link itself works.
		}
		if err == nil {
			visited.Search.Refresh = false // They could make the database work again and again.
			answer, err = s.search(r, listOwner{level: access.View}, p, all, values, visited.Search)
		}
	}
	if err != nil {
		s.refuse(w, r, job{visitor: true}, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}

func (s *Service) answerList(w http.ResponseWriter, r *http.Request, in interface{ validate() error }, search func(*http.Request) (listAnswer, error)) {
	if !server.ReadJSON(w, r, in) {
		return
	}
	var answer listAnswer
	err := in.validate()
	if err == nil {
		// The body can have arrived long after the session was checked.
		var now *http.Request
		if now, err = s.recheck.Again(r, s.db); err == nil {
			answer, err = search(now)
		}
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}

// search returns what fits a search in the list of a parameter. The caller has checked that the
// person may know of the parameter. Whether they may see what gives the list is checked here, each time.
func (s *Service) search(r *http.Request, owner listOwner, p parameters.Parameter, all []parameters.Parameter, values parameters.Values, in ListSearch) (listAnswer, error) {
	l, err := s.openList(r, owner, p, all, values, in.Refresh)
	if err != nil {
		return listAnswer{}, listError(err)
	}
	answer := listAnswer{Choices: []parameters.Choice{}, Selected: []parameters.Choice{}}
	found, more, err := l.find(strings.TrimSpace(in.Search))
	if err != nil {
		return listAnswer{}, listError(err)
	}
	answer.Choices, answer.More = append(answer.Choices, found...), more
	if len(in.Selected) > 0 {
		selected, unchecked, err := l.lookUp(in.Selected)
		if errors.As(err, new(*results.RunError)) {
			unchecked, err = in.Selected, nil // What the search found is there all the same.
		}
		if err != nil {
			return listAnswer{}, listError(err)
		}
		answer.Selected, answer.Unchecked = append(answer.Selected, selected...), unchecked
	}
	return answer, nil
}

// checkListed refuses a value that is not in its list, where the list is the only choice. The
// default, also that of a filter, is what the author wrote, so it is not looked up: then schedules and most people who
// open a dashboard need no other query.
func (s *Service) checkListed(r *http.Request, owner listOwner, all []parameters.Parameter, values given) error {
	owner.level = access.View
	for _, p := range all {
		value, isGiven := values.chosen[p.Name]
		if p.Choices == nil || !p.Choices.Only || !isGiven || len(value) == 0 || slices.Equal(value, p.Default()) || slices.Equal(value, values.written[p.Name]) {
			continue
		}
		if err := p.CheckValue(value); err != nil {
			return err
		}
		if owner.questionID != "" && values.written == nil {
			// Somebody can come from a card, which says so itself.
			isWritten, err := dashboards.IsWrittenDefault(r.Context(), s.db, server.CurrentUser(r.Context()), owner.questionID, p, value)
			if err != nil {
				return err
			}
			if isWritten {
				continue
			}
		}
		l, err := s.openList(r, owner, p, all, values.chosen, false)
		var (
			found     []parameters.Choice
			unchecked []string
		)
		if err == nil {
			found, unchecked, err = l.lookUp(value)
		}
		if tookTooLong(err) {
			continue // As for what is not found in a list that is too long.
		}
		if errors.Is(err, errListHidden) {
			return server.Invalid(errListHidden.Code, fmt.Sprintf("You have no access to where the list of %s comes from, and only values of that list are accepted. So only the default works for you.", p.Name))
		}
		if err != nil {
			return listError(err)
		}
		for _, text := range value {
			// What cannot be checked is not refused: a list helps to write a value, and protects nothing.
			if !slices.Contains(unchecked, text) && !slices.ContainsFunc(found, func(c parameters.Choice) bool { return c.Value == text }) {
				return server.Invalid("value_not_listed", fmt.Sprintf("%.100q is not in the list of %s.", text, p.Name))
			}
		}
	}
	return nil
}

func tookTooLong(err error) bool {
	failed := new(results.RunError)
	return errors.As(err, &failed) && failed.TimedOut
}

// listError keeps what the person can do something about, and hides what a question or the
// database behind a list says.
func listError(err error) error {
	known, failed := new(server.APIError), new(results.RunError)
	switch {
	case errors.As(err, &failed) && failed.Passing:
		return &server.APIError{Status: http.StatusServiceUnavailable, Code: listBusy, Message: "The list could not be loaded now. " + failed.Message}
	case errors.As(err, &failed):
		return server.Invalid("choices_failed", "The list could not be loaded. "+failed.Message)
	case errors.As(err, new(questions.Problems)):
		return errListBroken
	case errors.As(err, &known):
		switch known.Code {
		case "invalid_definition", "unknown_parameter", "invalid_parameter_value", "parameter_required":
			return errListBroken
		}
	}
	return err
}

// asked is what is looked for in all of a list, when the part that was loaded at once does not have all of it.
// Only one of them is there.
type asked struct {
	search string
	// values and labels have to be exactly these.
	values, labels []string
	// until is when it is given up, for what is only looked for besides. A text that does not fit the type of the
	// column is then not looked for at all. It is zero for everything else.
	until time.Time
}

// list is one that was opened for a person. rest reads the whole source for what is asked, and is nil if there
// is no more than what was loaded.
type list struct {
	*loadedList
	rest func(asked) (*loadedList, error)
	// isSearched is whether rest also takes a search and labels.
	isSearched bool
}

// find returns the first values that fit a search. What is exactly that comes first, so that nobody takes 15 for 5.
func (l *list) find(search string) (found []parameters.Choice, more bool, err error) {
	from, exact := l.loadedList, []parameters.Choice(nil)
	if l.cut && search != "" && l.isSearched {
		if from, err = l.rest(asked{search: search}); err != nil {
			return nil, false, err
		}
		until := time.Now().Add(extraTime)                          // for both together
		lookUp := []asked{{values: []string{search}, until: until}} // The search can be about the labels.
		if from.cut {
			lookUp = append(lookUp, asked{labels: []string{search}, until: until})
		}
		for _, in := range lookUp {
			// Without it, there still is what the search found.
			if same, err := l.rest(in); err == nil {
				exact = append(exact, same.choices...)
			}
		}
	}
	wanted := strings.ToLower(search)
	for _, c := range append(slices.Clone(exact), from.choices...) {
		fits := strings.Contains(strings.ToLower(c.Label), wanted) || strings.Contains(strings.ToLower(c.Value), wanted)
		if fits && !slices.ContainsFunc(found[:min(len(found), len(exact))], func(other parameters.Choice) bool { return other.Value == c.Value }) {
			found = append(found, c)
		}
	}
	if search != "" {
		slices.SortStableFunc(found, func(a, b parameters.Choice) int { return distance(a, search) - distance(b, search) })
	}
	if len(found) > shownChoices {
		return found[:shownChoices], true, nil
	}
	return found, from.cut, nil
}

// distance is 0 for the value itself, 1 for its label, 2 for either of them in another case, and otherwise 3. The
// field in web/src/editor/ListField.tsx sorts in the same way.
func distance(c parameters.Choice, search string) int {
	switch {
	case c.Value == search:
		return 0
	case c.Label == search:
		return 1
	case strings.EqualFold(c.Value, search), strings.EqualFold(c.Label, search):
		return 2
	}
	return 3
}

// lookUp returns those of the values that are in the list. unchecked are the others of which that is not
// known, because even all that could be read is not the whole list.
func (l *list) lookUp(values []string) (found []parameters.Choice, unchecked []string, err error) {
	byValue := make(map[string]*parameters.Choice, len(l.choices))
	add := func(choices []parameters.Choice) {
		for i := range choices {
			if c := &choices[i]; byValue[c.Value] == nil {
				byValue[c.Value] = c
			}
		}
	}
	add(l.choices)
	isWhole := !l.cut
	missing := slices.DeleteFunc(slices.Clone(values), func(value string) bool { return byValue[value] != nil })
	if len(missing) > 0 && l.cut && l.rest != nil {
		rest, err := l.rest(asked{values: missing})
		switch {
		case err == nil:
			add(rest.choices)
			isWhole = !rest.cut
		case !tookTooLong(err):
			return nil, nil, err
		}
	}
	for _, value := range values {
		if c := byValue[value]; c != nil {
			found = append(found, *c)
		} else if !isWhole {
			unchecked = append(unchecked, value)
		}
	}
	return found, unchecked, nil
}

// openList loads a list, or takes it from what this person loaded a moment ago.
func (s *Service) openList(r *http.Request, owner listOwner, p parameters.Parameter, all []parameters.Parameter, values parameters.Values, refresh bool) (*list, error) {
	c := p.Choices
	given, err := parentsOf(c, all, values)
	if err != nil {
		return nil, err
	}
	switch c.From {
	case parameters.FromColumn:
		if owner.connectionID == "" {
			owner.connectionID = c.ConnectionID
		}
		if owner.connectionID == "" {
			return nil, errNoList
		}
		if owner.connectionID, err = access.ParseID(owner.connectionID); err != nil {
			return nil, err
		}
		open := func(r *http.Request, in asked, limit int) (*loadedList, error) {
			return s.columnList(r, owner, p, given, in, limit, refresh)
		}
		loaded, err := open(r, asked{}, loadedChoices)
		if owner.questionID == "" && owner.level == access.View && errors.Is(err, access.ErrNotFound) {
			return nil, errListHidden // The dashboard is there all the same.
		}
		if err != nil {
			return nil, err
		}
		return &list{loaded, func(in asked) (*loadedList, error) {
			within := r
			if !in.until.IsZero() {
				if in.values != nil && p.CheckValue(in.values) != nil {
					return &loadedList{}, nil // Nobody could choose it.
				}
				ctx, cancel := context.WithDeadline(r.Context(), in.until)
				defer cancel()
				within = r.WithContext(ctx)
			}
			if in.values != nil {
				return open(within, in, 0) // A value can have many labels, and each of them is a row.
			}
			return open(within, in, shownChoices)
		}, true}, nil
	case parameters.FromQuestion:
		loaded, err := s.questionList(r, p, given, nil, refresh)
		if err != nil {
			return nil, err
		}
		// A search ends with what was loaded, see ADR 26.
		return &list{loaded, func(in asked) (*loadedList, error) {
			if loaded.isAllThereIs {
				return &loadedList{cut: true}, nil // It would only read the same again.
			}
			return s.questionList(r, p, given, in.values, refresh)
		}, false}, nil
	case parameters.FromValues:
		loaded := &loadedList{choices: slices.Clone(c.Values)}
		for i, choice := range loaded.choices {
			if choice.Label == "" {
				loaded.choices[i].Label = choice.Value
			}
		}
		return &list{loadedList: loaded}, nil
	case parameters.FromNothing: // It is never stored.
	}
	return nil, errNoList
}

// parent is the value of another parameter that narrows a list.
type parent struct {
	parameters.Parameter
	target string
	value  parameters.Value
}

// parentsOf leaves out those without a value: they narrow nothing.
func parentsOf(c *parameters.Choices, all []parameters.Parameter, values parameters.Values) ([]parent, error) {
	var found []parent
	for _, d := range c.DependsOn {
		i := slices.IndexFunc(all, func(p parameters.Parameter) bool { return p.Name == d.On })
		if i < 0 {
			continue // It was removed since.
		}
		value, given := values[d.On]
		if !given {
			value = all[i].Default()
		}
		if err := all[i].CheckValue(value); err != nil {
			return nil, err
		}
		if len(value) > 0 {
			found = append(found, parent{all[i], d.Target, value})
		}
	}
	return found, nil
}

// columnList reads the different values of a column. The builder makes the SQL, so the column has
// to be one that it offers, and every value is bound.
func (s *Service) columnList(r *http.Request, owner listOwner, p parameters.Parameter, parents []parent, in asked, limit int, refresh bool) (*loadedList, error) {
	c := p.Choices
	field := func(column string) builder.Field { return builder.Field{Alias: "list", Column: column} }
	// The count is only there to have each value once.
	d := builder.Definition{
		Source:  builder.Source{Alias: "list", Schema: c.Schema, Table: c.Table},
		Columns: []builder.Column{{Field: field(c.ValueColumn), Label: "value"}},
		Filters: []builder.Filter{{Field: field(c.ValueColumn), Operator: builder.IsNotEmpty}},
	}
	if limit > 0 {
		d.RowLimit = limit + 1
	}
	label := c.ValueColumn
	if c.LabelColumn != "" {
		label = c.LabelColumn
		d.Columns = append(d.Columns, builder.Column{Field: field(c.LabelColumn), Label: "label"})
	}
	d.Sorts = []builder.Sort{{Column: len(d.Columns) - 1}}
	d.Columns = append(d.Columns, builder.Column{Aggregate: builder.Count, Label: "rows"})
	// The first ones can use an index, and do not fit every type and every text. The last one always does.
	var attempts [][]builder.Filter
	exactly := func(column string, texts []string) {
		same := builder.Filter{Field: field(column), Operator: builder.In, Operands: texts, Match: builder.MatchText}
		attempts = [][]builder.Filter{{{Field: field(column), Operator: builder.In, Operands: texts}, same}, {same}}
	}
	switch {
	case in.values != nil:
		exactly(c.ValueColumn, in.values)
	case in.labels != nil:
		exactly(label, in.labels)
	case in.search != "":
		attempts = [][]builder.Filter{{{Field: field(label), Operator: builder.Contains, Operands: []string{in.search}}},
			{{Field: field(label), Operator: builder.Contains, Operands: []string{in.search}, Match: builder.MatchText}}}
	default:
		attempts = [][]builder.Filter{nil}
	}
	if !in.until.IsZero() {
		attempts = attempts[:1]
	}
	need := access.Need{ConnectionID: owner.connectionID, Level: owner.level, QuestionID: owner.questionID}
	j := job{connectionID: owner.connectionID, kind: questions.KindBuilder, needed: &need, visitor: server.CurrentUser(r.Context()).Link != nil}
	err := s.recheck.Read(r, s.db, need, func(r *http.Request, _ access.Level) error {
		for _, on := range parents {
			narrowed, err := s.narrow(r.Context(), owner.connectionID, field(on.target), on)
			if err != nil {
				return err
			}
			d.Filters = append(d.Filters, narrowed...)
		}
		var err error
		for _, filters := range attempts {
			next := d
			next.Filters = append(slices.Clone(d.Filters), filters...)
			var built questions.Built
			if built, err = s.compiler.Build(r, j.connectionID, next, nil, nil, parameters.Calendar{}, false); err == nil {
				j.sql, j.statements = built.SQL, []parameters.Statement{built.Statement}
			}
			if !errors.As(err, new(questions.Problems)) {
				break
			}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.load(r, j, &loadedList{limit: limit, value: "value", label: labelIf(c.LabelColumn != ""), wanted: in.values}, p, refresh)
}

func labelIf(has bool) string {
	if has {
		return "label"
	}
	return "value"
}

// narrow makes the filters for the value of another parameter.
func (s *Service) narrow(ctx context.Context, connectionID string, field builder.Field, on parent) ([]builder.Filter, error) {
	if on.Type == parameters.Period {
		now, err := s.calendars.Of(ctx, s.db, connectionID)
		if err != nil {
			return nil, err
		}
		var filters []builder.Filter
		bounds, _ := parameters.PeriodBounds(on.value[0], now)
		if bounds.Start != "-infinity" {
			filters = append(filters, builder.Filter{Field: field, Operator: builder.GreaterOrEqual, Operands: []string{bounds.Start}})
		}
		if bounds.End != "infinity" {
			filters = append(filters, builder.Filter{Field: field, Operator: builder.Less, Operands: []string{bounds.End}})
		}
		return filters, nil
	}
	// A value can be one that the column cannot have, and then nothing is left.
	return []builder.Filter{{Field: field, Operator: builder.In, Operands: on.value, Match: builder.MatchLoosely}}, nil
}

// questionList runs the question that gives a list, for the person who asks. They have to be
// allowed to see it themselves. With wanted, it looks for these values in the whole answer, as far as the limits of
// the connection go.
func (s *Service) questionList(r *http.Request, p parameters.Parameter, parents []parent, wanted []string, refresh bool) (*loadedList, error) {
	c := p.Choices
	if c.QuestionID == "" {
		return nil, errNoList
	}
	if _, err := access.ParseID(c.QuestionID); err != nil {
		return nil, errListHidden // The one of a draft can be anything.
	}
	values, needed := parameters.Values{}, []string(nil)
	isSigned := server.CurrentUser(r.Context()).Link != nil && server.CurrentUser(r.Context()).Link.Signed != nil
	for _, on := range parents {
		if _, twice := values[on.target]; twice && isSigned {
			return nil, errNotNeeded // The other value could be the signed one.
		}
		values[on.target] = on.value
		if isSigned { // Otherwise the list could have what belongs to others.
			needed = append(needed, on.target)
		}
	}
	// Its own lists are not asked, because two of them could ask each other.
	j, _, err := s.saved(r, func(pgx.Tx) (string, valuesFor, error) {
		return c.QuestionID, func(_, _ []parameters.Parameter) (given, error) { return given{chosen: values, needed: needed}, nil }, nil
	}, false)
	if errors.Is(err, access.ErrNotFound) {
		return nil, errListHidden
	}
	if err != nil {
		return nil, err
	}
	j.visitor = server.CurrentUser(r.Context()).Link != nil
	into := &loadedList{limit: loadedChoices, value: c.ValueColumn, label: c.LabelColumn, byPlace: true, wanted: wanted}
	if wanted != nil {
		into.limit = 0
	}
	return s.load(r, j, into, p, refresh)
}

// load reads a list with a job whose access was just checked. What somebody loaded a moment ago is
// for that person only, and only for the same query with the same values on the same connection.
func (s *Service) load(r *http.Request, j job, into *loadedList, p parameters.Parameter, refresh bool) (*loadedList, error) {
	user := server.CurrentUser(r.Context())
	connection, err := s.connections.Load(r.Context(), j.connectionID)
	if err != nil {
		return nil, err
	}
	j.forList = true
	return s.lists.load(r.Context(), listKey(user, connection, j, into, p), refresh, func() (*loadedList, error) {
		into.fits = func(value string) bool { return p.CheckValue(parameters.One(value)) == nil }
		if j.source != nil && !refresh {
			// The question has a schedule, so its answer is there already.
			if found, err := s.loadStoredList(r, j, into); err != nil || found {
				return into, err
			}
		}
		j.source = nil
		summary, err := s.runJob(r, j, into)
		into.isAllThereIs = !into.cut
		into.cut = into.cut || summary.Truncation != query.Complete
		return into, err
	})
}

func (s *Service) loadStoredList(r *http.Request, j job, into *loadedList) (found bool, err error) {
	err = s.recheck.Read(r, s.db, j.need(), func(r *http.Request, _ access.Level) error {
		stored, err := s.results.Find(r.Context(), *j.source)
		if err != nil || stored == nil {
			return err
		}
		err = stored.Read(r.Context(), forJob{into, j})
		switch {
		case errors.Is(err, results.ErrReplaced):
			into.choices, into.bytes, into.rows, into.seen, into.cut = nil, 0, 0, nil, false
			return nil // The query runs instead.
		case err != nil && !errors.Is(err, errEnough):
			return err
		}
		into.isAllThereIs = !into.cut
		into.cut = into.cut || stored.Summary.Truncation != query.Complete
		found = true
		return nil
	})
	return found, err
}

// loadedList is what was read of a list. It is a query.Consumer while that happens, and does not
// change afterwards.
type loadedList struct {
	choices []parameters.Choice
	// cut is whether there are more.
	cut bool
	// isAllThereIs is whether the query ended by itself, or at the limits of its connection.
	isAllThereIs bool

	// limit is how many values it can have, or 0 for all. The query of a column has the same limit for its rows, and
	// one more shows that there are others: a value with several labels has several rows.
	limit int
	// wanted are the only values that count, or nil for all.
	wanted []string
	// value and label are the names of the columns. byPlace takes the first and the second one if they
	// are empty.
	value, label string
	byPlace      bool
	// fits is whether the parameter takes a value. A list can have others, which nobody could choose.
	fits    func(string) bool
	valueAt int
	labelAt int
	bytes   int
	rows    int
	seen    map[string]bool
	// missing has what is still wanted, or is nil for all.
	missing map[string]bool
}

// Columns implements query.Consumer.
func (l *loadedList) Columns(_ context.Context, columns []query.Column) error {
	at := func(name string, place int) int {
		if name == "" && l.byPlace {
			return min(place, len(columns)-1)
		}
		if found := slices.IndexFunc(columns, func(c query.Column) bool { return c.Name == name }); found >= 0 || name == "" {
			return found
		}
		// What people read above a column of a built question is not its name.
		return slices.IndexFunc(columns, func(c query.Column) bool { return c.Title == name })
	}
	l.valueAt, l.labelAt = at(l.value, 0), at(l.label, 1)
	if l.label == "" && l.value != "" {
		l.labelAt = l.valueAt // Only one of them was chosen.
	}
	l.choices, l.seen, l.bytes, l.rows, l.cut = nil, map[string]bool{}, 0, 0, false
	if l.missing = nil; l.wanted != nil {
		l.missing = make(map[string]bool, len(l.wanted))
		for _, value := range l.wanted {
			l.missing[value] = true
		}
	}
	if l.valueAt < 0 || l.labelAt < 0 {
		return errListBroken
	}
	return nil
}

// Row implements query.Consumer.
func (l *loadedList) Row(_ context.Context, values [][]byte) error {
	if l.rows++; !l.byPlace && l.limit > 0 && l.rows > l.limit {
		l.cut = true
		return errEnough
	}
	value := values[l.valueAt]
	if l.missing != nil && !l.missing[string(value)] {
		return nil
	}
	if value == nil || !utf8.Valid(value) || l.seen[string(value)] || !l.fits(string(value)) {
		return nil
	}
	if l.limit > 0 && len(l.choices) == l.limit || l.bytes > loadedBytes {
		l.cut = true
		return errEnough
	}
	choice := parameters.Choice{Value: string(value), Label: string(value)}
	if label := values[l.labelAt]; len(label) > 0 {
		choice.Label = strings.ToValidUTF8(string(label), "�")
	}
	l.seen[choice.Value] = true
	l.choices = append(l.choices, choice)
	l.bytes += len(choice.Value) + len(choice.Label) + valueOverhead
	if l.missing != nil {
		if delete(l.missing, choice.Value); len(l.missing) == 0 {
			return errEnough // There is nothing else to look for.
		}
	}
	return nil
}
