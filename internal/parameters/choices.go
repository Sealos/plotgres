package parameters

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/server"
)

const (
	maxChoices     = 1000
	maxChoiceBytes = 100_000 // of all lists of one question or dashboard that were written by hand
	maxNameBytes   = 63      // of a column
	maxDependsOn   = 10
)

// ChoicesFrom says where a list of values comes from.
type ChoicesFrom string

// The values are the ones stored in the metadata database.
const (
	FromValues   ChoicesFrom = "values"
	FromColumn   ChoicesFrom = "column"
	FromQuestion ChoicesFrom = "question"
	// FromNothing is only in what a program sends, and never stored: it takes the list away, see Choices.Instead.
	FromNothing ChoicesFrom = "none"
)

// Choice is a value with what people read instead of it.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Dependency narrows a list by the value of another parameter.
type Dependency struct {
	// On is the name of the other parameter or filter.
	On string `json:"on"`
	// Target is the column of the same table that has its value, or the parameter of the question that gets it.
	Target string `json:"target,omitempty"`
}

// Choices are the values that people can choose for a parameter. Which of the fields there are
// depends on From.
type Choices struct {
	From ChoicesFrom `json:"from"`
	// Only refuses every other value.
	Only   bool     `json:"only,omitempty"`
	Values []Choice `json:"values,omitempty"`
	// ConnectionID is the database of a column, for a filter of a dashboard. A question has its own.
	ConnectionID string `json:"connection_id,omitempty"`
	Schema       string `json:"schema,omitempty"`
	Table        string `json:"table,omitempty"`
	QuestionID   string `json:"question_id,omitempty"`
	// ValueColumn and LabelColumn are those of the table or of the result. For a result, the first and
	// the second one if they are empty.
	ValueColumn string       `json:"value_column,omitempty"`
	LabelColumn string       `json:"label_column,omitempty"`
	DependsOn   []Dependency `json:"depends_on,omitempty"`

	// Hidden is set for people who may use a list, and may not know where it comes from. From and the
	// targets are then empty. Whoever sends it back changes nothing.
	Hidden bool `json:"hidden,omitempty"`
	// HasLabels is only there together with Hidden.
	HasLabels bool `json:"has_labels,omitempty"`
}

// IsStrict reports whether there is a list, and nothing else than its values is accepted.
func (c *Choices) IsStrict() bool { return c != nil && c.Only }

// ForUse leaves out where a list comes from.
func (c *Choices) ForUse() *Choices {
	if c == nil {
		return nil
	}
	used := &Choices{Only: c.Only, Hidden: true, HasLabels: c.From == FromQuestion || c.LabelColumn != "" ||
		slices.ContainsFunc(c.Values, func(v Choice) bool { return v.Label != v.Value })}
	for _, d := range c.DependsOn {
		used.DependsOn = append(used.DependsOn, Dependency{On: d.On})
	}
	return used
}

// Instead returns the list that is stored after a program sent this one. Programs that do not know of lists leave
// them out, so without one, the list from before stays.
func (c *Choices) Instead(before *Choices) *Choices {
	switch {
	case c == nil:
		return before
	case c.From == FromNothing:
		return nil
	}
	return c
}

// Clean leaves out what does not belong to where the list comes from, so that nothing is stored that nobody checked.
func (c *Choices) Clean() {
	if c.From != FromValues {
		c.Values = nil
	} else {
		c.ValueColumn, c.LabelColumn = "", ""
	}
	if c.From != FromColumn {
		c.ConnectionID, c.Schema, c.Table = "", "", ""
	}
	if c.From != FromQuestion {
		c.QuestionID = ""
	}
}

// Without returns the list without some of what it depends on.
func (c *Choices) Without(left func(Dependency) bool) *Choices {
	next := *c
	next.DependsOn = nil
	for _, d := range c.DependsOn {
		if !left(d) {
			next.DependsOn = append(next.DependsOn, d)
		}
	}
	return &next
}

func invalidChoices(p Parameter, format string, args ...any) error {
	return server.Invalid("invalid_choices", fmt.Sprintf("The list of %s ", p.Name)+fmt.Sprintf(format, args...))
}

// CheckChoices validates the lists of parameters that belong together. What a column or a
// question is, and who may use it, is up to the caller.
func CheckChoices(declared []Parameter) error {
	bytes := 0
	for _, p := range declared {
		if p.Choices == nil {
			continue
		}
		if err := p.checkChoices(declared); err != nil {
			return err
		}
		for _, choice := range p.Choices.Values {
			bytes += len(choice.Value) + len(choice.Label)
		}
	}
	if bytes > maxChoiceBytes {
		return server.Invalid("invalid_choices", fmt.Sprintf("All lists that are written by hand can have at most %d bytes together. Use a column or a question.", maxChoiceBytes))
	}
	return checkCycles(declared)
}

func (p Parameter) checkChoices(declared []Parameter) error {
	c := p.Choices
	if p.Type == Period || p.Type == Boolean {
		return invalidChoices(p, "cannot be there, because of the type.")
	}
	if c.Hidden {
		return nil // It stands for what is stored.
	}
	switch c.From {
	case FromValues:
		if len(c.Values) == 0 || len(c.Values) > maxChoices {
			return invalidChoices(p, "must have 1 to %d values.", maxChoices)
		}
		seen := map[string]bool{}
		for _, choice := range c.Values {
			if err := p.checkText(choice.Value); err != nil {
				return err
			}
			if err := server.CheckLine("choice_label", choice.Label, 0, 200); err != nil {
				return err
			}
			if seen[choice.Value] {
				return invalidChoices(p, "has the value %.63q twice.", choice.Value)
			}
			seen[choice.Value] = true
		}
	case FromColumn:
		if c.Schema == "" || c.Table == "" || c.ValueColumn == "" {
			return invalidChoices(p, "needs a table and a column.")
		}
	case FromQuestion: // Without one, it was deleted.
	case FromNothing:
		fallthrough
	default:
		return invalidChoices(p, "must come from values, a column or a question.")
	}
	for _, name := range []string{c.Schema, c.Table, c.ValueColumn, c.LabelColumn} {
		if len(name) > maxNameBytes || server.CheckText("choice_column", name, 0, maxNameBytes) != nil {
			return invalidChoices(p, "has a name that no table or column can have.")
		}
	}
	if len(c.DependsOn) > maxDependsOn || len(c.DependsOn) > 0 && c.From == FromValues {
		return invalidChoices(p, "cannot depend on this many others. One that is written by hand depends on none.")
	}
	for i, d := range c.DependsOn {
		switch {
		case !slices.ContainsFunc(declared, func(other Parameter) bool { return other.Name == d.On }):
			return invalidChoices(p, "depends on %.63q, which does not exist.", d.On)
		case d.Target == "" || len(d.Target) > maxNameBytes || server.CheckText("choice_column", d.Target, 1, maxNameBytes) != nil:
			return invalidChoices(p, "needs the column or the parameter that has the value of %s.", d.On)
		case slices.ContainsFunc(c.DependsOn[:i], func(other Dependency) bool { return other.On == d.On }):
			return invalidChoices(p, "depends on %s twice.", d.On)
		}
	}
	return nil
}

// checkCycles refuses lists that wait for each other: nobody could choose anything first.
func checkCycles(declared []Parameter) error {
	const visiting, done = 1, 2
	state := map[string]int{}
	var visit func(name string, path []string) error
	visit = func(name string, path []string) error {
		switch state[name] {
		case visiting:
			return server.Invalid("invalid_choices", "These lists depend on each other in a circle: "+strings.Join(append(path, name), ", ")+".")
		case done:
			return nil
		}
		state[name] = visiting
		i := slices.IndexFunc(declared, func(p Parameter) bool { return p.Name == name })
		if i >= 0 && declared[i].Choices != nil {
			for _, d := range declared[i].Choices.DependsOn {
				if err := visit(d.On, append(slices.Clone(path), name)); err != nil {
					return err
				}
			}
		}
		state[name] = done
		return nil
	}
	for _, p := range declared {
		if err := visit(p.Name, nil); err != nil {
			return err
		}
	}
	return nil
}
