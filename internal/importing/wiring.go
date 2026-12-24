package importing

import (
	"fmt"
	"slices"

	"github.com/Sealos/plotgres/internal/parameters"
)

const maxFilters = 20

// candidate is a filter that a dashboard has in the other product, with everything on which it acts.
type candidate struct {
	// id is what the product calls it, whatever its name is, or empty.
	id          string
	name, label string
	// several is whether it can have more than one value.
	several bool
	values  []string
	choices func(i *item, p parameters.Parameter) *parameters.Choices
	targets []target
	// linked is whether its list depends on other filters.
	linked bool
}

// target is a parameter of the question of a card.
type target struct {
	card      int // in the list of the dashboard
	question  *foundQuestion
	parameter string
	// missing is why the filter cannot act there, or empty.
	missing string
}

// wire makes the filters of a dashboard. A filter of Plotgres has one type and acts only on parameters of the same.
func (d *foundDashboard) wire(candidates []candidate) {
	given := newNames()
	for _, c := range candidates {
		var (
			first *parameters.Parameter
			fits  []target
		)
		for _, t := range c.targets {
			if t.question.Why != nil {
				continue // Its card is not there either.
			}
			p, ok := t.question.parameter(t.parameter)
			if t.missing == "" && !ok {
				t.missing = "the question has no parameter for it"
			}
			if other := d.Cards[t.card].Parameters[t.parameter]; t.missing == "" && other != "" {
				t.missing = fmt.Sprintf("the filter %s acts on the same there", other)
			}
			switch {
			case t.missing != "":
			case first == nil:
				first = &p
				fits = append(fits, t)
				continue
			case first.Type == p.Type:
				fits = append(fits, t)
				continue
			default:
				t.missing = "it has another type there"
			}
			d.approximate(fmt.Sprintf("The filter %q does not act on %q: %s.", c.label, t.question.Name, t.missing), "Give the question a parameter, and connect the filter with it.")
		}
		if first == nil {
			if len(c.targets) == 0 {
				d.approximate(fmt.Sprintf("The filter %q acts on nothing there, so it is left out.", c.label), "")
			} else {
				d.approximate(fmt.Sprintf("The filter %q is left out, because it would act on nothing.", c.label), "")
			}
			continue
		}
		if len(d.Filters) == maxFilters {
			d.approximate(fmt.Sprintf("The filter %q is left out: a dashboard can have %d.", c.label, maxFilters), "")
			continue
		}
		f := parameters.Parameter{Name: given.fresh(c.name), Label: cut(oneLine(c.label), 200), Type: first.Type}
		f.Multiple = c.several
		for _, t := range fits {
			p, _ := t.question.parameter(t.parameter)
			f.Multiple = f.Multiple && p.Multiple
		}
		setDefault(&d.item, &f, slices.Clone(c.values))
		if c.choices != nil {
			f.Choices = c.choices(&d.item, f)
		}
		if f.Choices == nil && f.Type == first.Type {
			f.Choices = forDashboard(first.Choices, fits[0].question.ConnectionID)
		}
		if c.linked {
			d.approximate(fmt.Sprintf("The list of the filter %q depended on other filters, and shows everything now.", c.label), "Say in the filter on what its list depends.")
		}
		d.Filters = append(d.Filters, f)
		if external := d.ID + "/" + c.id; c.id != "" && len(external) <= 200 {
			if d.FilterIDs == nil {
				d.FilterIDs = map[string]string{}
			}
			d.FilterIDs[f.Name] = external
		}
		for _, t := range fits {
			d.Cards[t.card].Parameters[t.parameter] = f.Name
		}
	}
}

// forDashboard is the list of a parameter for a filter, which has to say of which connection a column is.
func forDashboard(c *parameters.Choices, connectionID string) *parameters.Choices {
	if c == nil {
		return nil
	}
	list := *c
	list.Values = slices.Clone(c.Values)
	if list.From == parameters.FromColumn {
		list.ConnectionID = connectionID
	}
	return &list
}
