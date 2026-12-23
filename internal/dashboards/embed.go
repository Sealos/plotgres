package dashboards

import (
	"context"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
)

// What an embed shows is what a public link shows, with these differences: some filters have a value that the other site
// signed, and a card on which one of them does not act is never shown. docs/adr/0040 has the reasons.

// errNotFiltered is for a card that would show rows of others. Visitors do not learn that.
var errNotFiltered = server.Invalid("filter_not_applied", "A signed filter does not act on this card, so it is not shown.")

// errNotOpen is for a filter that a visitor cannot set. It says the same whether there is one or not.
var errNotOpen = server.Invalid("unknown_filter", "There is no such filter here.")

// lacksSigned reports whether a signed filter does not act on a card, as far as the card itself says it. What the SQL does
// with the value is checked when it runs, see SignedParameters.
func lacksSigned(c cardBody, filters []filterBody, signed *server.Signed) bool {
	for id := range signed.Values {
		i := slices.IndexFunc(filters, func(f filterBody) bool { return f.ID == id })
		if i < 0 {
			return true // It acts on nothing that this visitor sees.
		}
		if acts, _ := actsOn(filters[i].filter, []cardBody{c}); !acts {
			return true
		}
	}
	return false
}

// isNarrowed reports whether a list shows only what belongs to the signed values. Any other list could have the names of
// others.
func isNarrowed(c *parameters.Choices, filters []filter, signed *server.Signed) bool {
	for id := range signed.Values {
		f, ok := withID(filters, id)
		if !ok || !slices.ContainsFunc(c.DependsOn, func(d parameters.Dependency) bool { return d.On == f.Name }) {
			return false
		}
	}
	return len(signed.Values) > 0
}

// signInto puts the signed values in the place of what a visitor sent, by the names that the filters have now. It
// refuses what a visitor may not set, so nothing can win over a signed value.
func signInto(given FilterValues, filters []filter, signed *server.Signed) (FilterValues, error) {
	for name := range given {
		if !slices.ContainsFunc(filters, func(f filter) bool { return f.Name == name && slices.Contains(signed.Open, f.ID) }) {
			return nil, FilterError{errNotOpen}
		}
	}
	all := FilterValues{}
	maps.Copy(all, given)
	for id, value := range signed.Values {
		f, ok := withID(filters, id)
		if !ok || len(parameters.Value(value).WithoutEmpty()) != len(value) || len(value) == 0 {
			return nil, errNotFiltered
		}
		all[f.Name] = value
	}
	return all, nil
}

// SignedParameters returns the values for a card of an embed, and the parameters that have to reach the query, because their
// values are signed.
func (c CardQuery) SignedParameters(signed *server.Signed, given FilterValues, declared []parameters.Parameter) (values parameters.Values, needed []string, err error) {
	all, err := signInto(given, slices.Collect(maps.Values(c.fed)), signed)
	if err != nil {
		return nil, nil, err
	}
	acting := map[string]bool{}
	for parameter, f := range c.fed {
		value, isSigned := signed.Values[f.ID]
		if !isSigned {
			continue
		}
		if err := f.check(value); err != nil {
			return nil, nil, err // Not for the visitor, who did not enter it.
		}
		if !slices.ContainsFunc(declared, func(p parameters.Parameter) bool { return p.Name == parameter && f.feedsInto(p) }) {
			return nil, nil, errNotFiltered
		}
		acting[f.ID] = true
		needed = append(needed, parameter)
	}
	if len(acting) == 0 || len(acting) != len(signed.Values) {
		return nil, nil, errNotFiltered
	}
	values, err = c.ValuesForVisitor(all, declared)
	return values, needed, err
}

// Unfiltered is a card that an embed does not show.
type Unfiltered struct {
	CardID string `json:"card_id"`
	// Filters are the IDs of the signed filters that do not act on it. There are none if the reason is another one: nobody
	// gets it through this user, or its question is gone.
	Filters []string `json:"filters"`
	// Title is for messages.
	Title string `json:"-"`
}

// FindUnfiltered returns the cards that a visitor does not get: those on which not all of these filters act, whatever the visitor
// sends, and those that the visitor cannot see. ids are those of the signed filters.
func FindUnfiltered(ctx context.Context, tx pgx.Tx, user server.User, dashboardID string, ids []string) ([]Unfiltered, error) {
	state, err := findFilterState(ctx, tx, user, dashboardID)
	if err != nil {
		return nil, err
	}
	found := []Unfiltered{}
	for _, c := range state.cards {
		if c.Question == nil {
			if c.Kind == questionCard {
				found = append(found, Unfiltered{CardID: c.ID, Filters: []string{}})
			}
			continue
		}
		q, _, err := questions.Open(ctx, tx, user, c.Question.ID)
		if err != nil {
			return nil, err
		}
		feeds := state.mappings[c.ID]
		// has is whether a parameter always has a value, even if the visitor sends none.
		has := func(name string) bool {
			i := slices.IndexFunc(q.Parameters, func(p parameters.Parameter) bool { return p.Name == name })
			if i < 0 {
				return false
			}
			p := q.Parameters[i]
			f, isFed := withID(state.filters, feeds[name])
			return p.Default() != nil || p.Required || isFed && f.feedsInto(p) && (slices.Contains(ids, f.ID) || f.parameter().Default() != nil)
		}
		missing := []string{}
		for _, id := range ids {
			f, _ := withID(state.filters, id)
			acts, broken := false, false
			for parameter, fedBy := range feeds {
				if fedBy != id {
					continue
				}
				i := slices.IndexFunc(q.Parameters, func(p parameters.Parameter) bool { return p.Name == parameter })
				always, err := q.AlwaysUses(parameter, has)
				if err != nil {
					return nil, err
				}
				acts = true
				broken = broken || i < 0 || !f.feedsInto(q.Parameters[i]) || !always
			}
			if !acts || broken {
				missing = append(missing, id)
			}
		}
		if len(missing) > 0 {
			title := textOf(c.Title)
			if title == "" {
				title = q.Name
			}
			found = append(found, Unfiltered{CardID: c.ID, Filters: missing, Title: title})
		}
	}
	return found, nil
}

// FilterName is a filter as whoever makes an embed chooses it.
type FilterName struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Title string `json:"title"`
}

// FilterNames returns the filters of a dashboard that a user may know of.
func FilterNames(ctx context.Context, tx pgx.Tx, user server.User, dashboardID string) ([]FilterName, error) {
	state, err := findFilterState(ctx, tx, user, dashboardID)
	if err != nil {
		return nil, err
	}
	names := []FilterName{}
	for _, f := range state.filters {
		if !state.reaches[f.ID].isSecret() {
			names = append(names, FilterName{f.ID, f.Name, f.title()})
		}
	}
	return names, nil
}
