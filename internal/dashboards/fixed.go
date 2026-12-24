package dashboards

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/choices"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/server"
)

// Everything here keeps a public link from telling whether a value is in a list that it does not show. Where only the values of
// such a list are accepted, a visitor gets the default, and every other value is refused without a look at the list. docs/adr/0043
// has the reasons.

// isFixed reports whether a visitor cannot choose the value that a filter gives to the parameter p of a question on this
// connection. No list is asked for an embed, so nobody learns anything from it there, and its open filters take every value: see
// docs/adr/0040. all are the parameters of the question, and fed has the filter of each one that has one.
func isFixed(link server.Link, f filter, p parameters.Parameter, connectionID string, all []parameters.Parameter, fed map[string]filter) bool {
	return link.Signed == nil && (f.Choices.IsStrict() && !link.ShowLists ||
		p.Choices.IsStrict() && (!link.ShowLists || !showsListOf(f, p, connectionID, all, fed)))
}

// showsListOf reports whether the list of a filter is also that of the parameter. Then whoever sees it learns nothing from
// what the parameter refuses. In doubt it is another one.
func showsListOf(f filter, p parameters.Parameter, connectionID string, all []parameters.Parameter, fed map[string]filter) bool {
	shown, asked := f.Choices, p.Choices
	if shown == nil || shown.From != asked.From || shown.ValueColumn != asked.ValueColumn {
		return false
	}
	switch shown.From {
	case parameters.FromValues:
		return maps.Equal(valuesOf(shown), valuesOf(asked))
	case parameters.FromColumn:
		if shown.ConnectionID != connectionID || shown.Schema != asked.Schema || shown.Table != asked.Table {
			return false
		}
	case parameters.FromQuestion:
		if shown.QuestionID == "" || shown.QuestionID != asked.QuestionID {
			return false
		}
	case parameters.FromNothing:
		return false
	}
	// Both have to be narrowed by the same values.
	narrowed := map[parameters.Dependency]bool{}
	for _, d := range asked.DependsOn {
		i := slices.IndexFunc(all, func(other parameters.Parameter) bool { return other.Name == d.On })
		if i < 0 {
			return false // It should be there. Its default could narrow the list.
		}
		from, isFed := fed[d.On]
		isFed = isFed && from.feedsInto(all[i])
		switch hasDefault := all[i].Default() != nil; {
		case !isFed && !hasDefault:
			continue // It never has a value.
		case !isFed, hasDefault && from.parameter().Default() == nil:
			return false // Its own default narrows only this one.
		}
		narrowed[parameters.Dependency{On: from.Name, Target: d.Target}] = true
	}
	for _, d := range shown.DependsOn {
		if !narrowed[d] {
			return false
		}
		delete(narrowed, d)
	}
	return len(narrowed) == 0
}

func valuesOf(c *parameters.Choices) map[string]bool {
	values := map[string]bool{}
	for _, choice := range c.Values {
		values[choice.Value] = true
	}
	return values
}

// knownLists has the filters of a dashboard and the parameters of the questions on some of its cards, all with their lists.
type knownLists struct {
	filters    []filter
	parameters map[choices.Key]*parameters.Choices
}

func findLists(ctx context.Context, tx pgx.Tx, dashboardID string, cards []cardBody) (known knownLists, err error) {
	// What a visitor gets does not say where a list comes from.
	if known.filters, err = findFilters(ctx, tx, dashboardID); err != nil || len(known.filters) == 0 {
		return known, err
	}
	var ids []string
	for _, c := range cards {
		if c.Question != nil {
			ids = append(ids, c.Question.ID)
		}
	}
	known.parameters, err = choices.OfQuestions(ctx, tx, ids...)
	return known, err
}

// fixed returns the names of the filters that a visitor cannot change on any of these cards.
func (known knownLists) fixed(link server.Link, cards ...cardBody) map[string]bool {
	fixed, free := map[string]bool{}, map[string]bool{}
	for _, c := range cards {
		acting, _ := known.onCard(link, c)
		for name, isFixed := range acting {
			if isFixed {
				fixed[name] = true
			} else {
				free[name] = true
			}
		}
	}
	maps.DeleteFunc(fixed, func(name string, _ bool) bool { return free[name] })
	return fixed
}

// onCard says of each filter that acts on a card whether it is fixed there, by its name: one of its parameters is enough, because
// the card then refuses every other value. isBlocked is whether the card needs a value that a visitor cannot give it.
func (known knownLists) onCard(link server.Link, c cardBody) (acting map[string]bool, isBlocked bool) {
	acting = map[string]bool{}
	if c.Question == nil {
		return acting, false
	}
	fed := map[string]filter{}
	for _, m := range c.Mappings {
		if i := slices.IndexFunc(known.filters, func(f filter) bool { return f.Name == m.Filter }); i >= 0 {
			fed[m.Parameter] = known.filters[i]
		}
	}
	for _, p := range c.Question.Parameters {
		f, isFed := fed[p.Name]
		if !isFed || !f.feedsInto(p) {
			continue
		}
		p.Choices = known.parameters[choices.Key{QuestionID: c.Question.ID, Parameter: p.Name}]
		isFixedHere := isFixed(link, f, p, c.Question.Connection.ID, c.Question.Parameters, fed)
		acting[f.Name] = acting[f.Name] || isFixedHere
	}
	for _, p := range c.Question.Parameters {
		f, isFed := fed[p.Name]
		if isFed && acting[f.Name] && f.feedsInto(p) && f.parameter().Default() == nil && p.Required && p.Default() == nil {
			isBlocked = true
		}
	}
	return acting, isBlocked
}

// FixedFilter is a filter that visitors of a link could not change.
type FixedFilter struct {
	// Name is what people know it by.
	Name string `json:"name"`
	// CardID is the card that the link would be for, or nil for the whole dashboard.
	CardID *string `json:"card_id"`
	// WithLists is whether that is so even if the link shows the lists.
	WithLists bool `json:"with_lists"`
}

// BlockedCard is a card whose data visitors of a link would never see, because it needs a value that they could not choose.
type BlockedCard struct {
	CardID string `json:"card_id"`
	// WithLists is as for a filter.
	WithLists bool `json:"with_lists"`
}

// FixedForVisitors returns what visitors could not change or see with a link that this user makes, to the whole dashboard or to
// one card. Only cards that such a link shows count. A private dashboard has none. tx must be a snapshot.
func FixedForVisitors(ctx context.Context, tx pgx.Tx, user server.User, dashboardID string) ([]FixedFilter, []BlockedCard, error) {
	filters, blocked := []FixedFilter{}, []BlockedCard{}
	// Which link it is does not matter, only that there is one.
	user.Link = &server.Link{}
	dashboard, err := open(ctx, tx, user, dashboardID)
	if errors.Is(err, access.ErrNotFound) {
		return filters, blocked, nil
	}
	if err != nil {
		return nil, nil, err
	}
	known, err := findLists(ctx, tx, dashboardID, dashboard.Cards)
	if err != nil {
		return nil, nil, err
	}
	hidden, shown := server.Link{}, server.Link{ShowLists: true}
	add := func(cardID *string, cards ...cardBody) {
		without, with := known.fixed(hidden, cards...), known.fixed(shown, cards...)
		for _, f := range dashboard.Filters {
			if without[f.Name] {
				filters = append(filters, FixedFilter{f.title(), cardID, with[f.Name]})
			}
		}
	}
	add(nil, dashboard.Cards...)
	for _, c := range dashboard.Cards {
		add(&c.ID, c)
		if _, isBlocked := known.onCard(hidden, c); isBlocked {
			_, always := known.onCard(shown, c)
			blocked = append(blocked, BlockedCard{c.ID, always})
		}
	}
	return filters, blocked, nil
}

// CheckFixed refuses every value for a filter that a visitor cannot choose on this card, except for its default. It says the
// same about each of them. used are the parameters that the question uses, out of all that it has, with their lists.
func (c CardQuery) CheckFixed(link server.Link, given FilterValues, used, all []parameters.Parameter) error {
	for _, name := range slices.Sorted(maps.Keys(c.fed)) {
		f := c.fed[name]
		i := slices.IndexFunc(used, func(p parameters.Parameter) bool { return p.Name == name })
		if i < 0 || !f.feedsInto(used[i]) {
			continue // Every value is refused, because the question changed.
		}
		p, value := used[i], given[f.Name].WithoutEmpty()
		isDefault := len(value) == 0 || slices.Equal(value, f.parameter().Default())
		isMissing := f.value(given) == nil && p.Required && p.Default() == nil
		if isDefault && !isMissing || !isFixed(link, f, p, c.connectionID, all, c.fed) {
			continue
		}
		if isMissing {
			return FilterError{server.Invalid("filter_fixed", fmt.Sprintf("This card needs a value for the filter %s, which cannot be chosen with this link.", f.title()))}
		}
		return FilterError{server.Invalid("filter_fixed", fmt.Sprintf("The filter %s cannot be changed for this card with this link.", f.title()))}
	}
	return nil
}
