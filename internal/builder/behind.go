package builder

import (
	"fmt"
	"slices"

	"github.com/Sealos/plotgres/internal/catalog"
)

// Part is a part of the result of a definition, such as a bar of a chart: some of its groups. docs/adr/0046 has the reasons for
// what follows.
type Part struct {
	Groups []PartGroup `json:"groups"`
}

// PartGroup says which values a column has in the part. Columns that are not named can have any.
type PartGroup struct {
	// Column is an index of Definition.Columns.
	Column int `json:"column"`
	// Values are written as PostgreSQL returned them.
	Values []string `json:"values,omitempty"`
	// Empty is whether the group without a value is a part of it. An empty text is a value.
	Empty bool `json:"empty,omitempty"`
}

// Behind asks for the rows of the tables of which a part of a summary is made, and not for the summary.
type Behind struct {
	Part Part
	// Limit is how many rows, or zero for all of them.
	Limit int
}

// maxTableColumns is how many columns the rows behind a part have at most, which is less than PostgreSQL returns.
const maxTableColumns = 1600

// lister returns the definition that lists the rows from which another one is made: every column of its tables, the newest
// first if there is a period.
func (b *compiler) lister(d Definition) Definition {
	columns := []Column{}
	used, joined := map[string]bool{}, false
	add := func(alias string, table *catalog.Table, repeated []string) {
		if table == nil {
			return // There is a problem that says so.
		}
		for _, c := range table.Columns {
			if len(columns) == maxTableColumns || slices.Contains(repeated, c.Name) {
				continue
			}
			column := Column{Field: Field{Alias: alias, Column: c.Name}}
			if joined && used[c.Name] {
				if label := cut(alias+" "+c.Name, maxNameBytes); !used[label] {
					column.Label = label
				}
			}
			used[c.Name], used[column.Label] = true, true
			columns = append(columns, column)
		}
	}
	schema, table := d.Source.place()
	add(d.Source.Alias, findTable(b.catalog, schema, table), nil)
	joined = true
	for _, join := range d.Joins {
		schema, table := join.place()
		add(join.Alias, findTable(b.catalog, schema, table), join.RightColumns) // They are the same on the left.
	}
	list := Definition{Source: d.Source, Joins: d.Joins, Formulas: d.Formulas, Filters: d.Filters, MatchAny: d.MatchAny, Parameters: d.Parameters, Lists: d.Lists,
		Columns: columns, RowLimit: d.Behind.Limit}
	if len(columns) == 0 {
		list.Columns = d.Columns
	}
	for _, c := range d.Columns {
		at := slices.IndexFunc(columns, func(other Column) bool { return other.Alias == c.Alias && other.Column == c.Column })
		if c.TimeBucket != "" && len(c.JSONPath) == 0 && at >= 0 {
			list.Sorts = []Sort{{Column: at, Descending: true}}
			break
		}
	}
	return list
}

// behind writes the conditions for the part of a summary. Each compares the expression by which PostgreSQL made the groups, so
// it is true for exactly their rows.
func (b *compiler) behind(d Definition) []any {
	if !d.isSummary() {
		b.fail("behind", "needs a calculation, because the rows are shown already")
		return nil
	}
	var parts []any
	written := 0
	// The history has the SQL that people see, and no values that somebody chose, because they can be personal. So it has
	// parameters in their places.
	write := func(value string) operand {
		written++
		return operand{value: value, literal: fmt.Sprintf("{{clicked_%d}}", written)}
	}
	for i, g := range d.Behind.Part.Groups {
		part := fmt.Sprintf("behind.groups[%d]", i)
		if !d.checkGroup(b, part, i, d.Behind.Part) {
			continue
		}
		c := d.Columns[g.Column]
		var condition []any
		if c.EachElement {
			e, ok := b.field(part, c.Field)
			if !ok {
				continue
			}
			list := e.sql
			if e.t.element == catalog.CategoryEnum {
				list += "::text[]" // As in includesSQL.
			}
			condition = append(append([]any{"EXISTS (SELECT FROM unnest(" + list + `) AS "element" ("value") WHERE `}, g.sql(`"element"."value"`, write)...), ")")
		} else {
			e := b.column(part, c, true)
			if e.t.category == catalog.CategoryEnum && e.t.domain {
				e.sql += "::text" // As in filterSQL.
			}
			condition = g.sql(e.sql, write)
		}
		if len(parts) > 0 {
			parts = append(parts, "\n  AND ")
		}
		parts = append(parts, condition...)
	}
	return parts
}

// sql is the condition for the values of a group. PostgreSQL infers their types from the expression.
func (g PartGroup) sql(expression string, write func(value string) operand) []any {
	parts := []any{expression}
	switch len(g.Values) {
	case 0:
		return append(parts, " IS NULL")
	case 1:
		parts = append(parts, " = ", write(g.Values[0]))
	default:
		parts = append(parts, " IN (")
		for i, value := range g.Values {
			if i > 0 {
				parts = append(parts, ", ")
			}
			parts = append(parts, write(value))
		}
		parts = append(parts, ")")
	}
	if g.Empty {
		return append(append([]any{"("}, parts...), " OR ", expression, " IS NULL)")
	}
	return parts
}

func (d Definition) isSummary() bool {
	return slices.ContainsFunc(d.Columns, func(c Column) bool { return c.Aggregate != "" })
}

// checkGroup says what is wrong with a group of a part.
func (d Definition) checkGroup(b *compiler, at string, index int, part Part) bool {
	g := part.Groups[index]
	switch {
	case g.Column < 0 || g.Column >= len(d.Columns) || d.Columns[g.Column].Aggregate != "":
		b.fail(at+".column", "is not a group of the question")
	case slices.ContainsFunc(part.Groups[:index], func(other PartGroup) bool { return other.Column == g.Column }):
		b.fail(at+".column", "is there twice")
	case len(g.Values) == 0 && !g.Empty:
		b.fail(at+".values", "must have at least one value")
	case b.tooMany(at+".values", len(g.Values), maxOperands):
	default:
		for _, value := range g.Values {
			if err := checkText(value); err != nil {
				b.fail(at+".values", "%v", err)
				return false
			}
		}
		return true
	}
	return false
}
