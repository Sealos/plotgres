package builder

import (
	"fmt"
	"slices"
	"time"

	"github.com/Sealos/plotgres/internal/catalog"
)

// Part is a part of the result of a definition, such as a bar of a chart: some of its groups. docs/adr/0046 has the reasons for
// what follows.
type Part struct {
	Groups []PartGroup `json:"groups"`
	// FirstDays leaves out what comes after so many days of each period, for a comparison with one that is not over. Zero is
	// all of it.
	FirstDays int `json:"first_days,omitempty"`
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
		if d.sortsBehind(c) && at >= 0 {
			list.Sorts = []Sort{{Column: at, Descending: true}}
			break
		}
	}
	return list
}

// SortsBehind tells whether the rows behind a part come in an order.
func (d Definition) SortsBehind() bool { return slices.ContainsFunc(d.Columns, d.sortsBehind) }

// sortsBehind tells whether a column is a period of a date that is a column of the list too. One inside JSON or of a formula is
// not, and what a join compares is there only once, on its left.
func (d Definition) sortsBehind(c Column) bool {
	return c.TimeBucket != "" && c.Column != "" && len(c.JSONPath) == 0 && !slices.ContainsFunc(d.Joins, func(j Join) bool {
		return j.Alias == c.Alias && slices.Contains(j.RightColumns, c.Column)
	})
}

// behind writes the conditions for the part of a summary. Each compares the expression by which PostgreSQL made the groups, so
// it is true for exactly their rows.
func (b *compiler) behind(d Definition, chosen Part, write func(value string) operand) []any {
	if d.Histogram != nil {
		return d.Histogram.behind(b, chosen, write)
	}
	if !d.isSummary() {
		b.fail("behind", "needs a calculation, because the rows are shown already")
		return nil
	}
	if chosen.FirstDays < 0 || chosen.FirstDays > maxFirstDays {
		b.fail("behind.first_days", "must be between 0 and %d", maxFirstDays)
		return nil
	}
	var parts []any
	for i, g := range chosen.Groups {
		part := fmt.Sprintf("behind.groups[%d]", i)
		if !d.checkGroup(b, part, i, chosen) {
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
			if c.TimeBucket != "" && chosen.FirstDays > 0 {
				condition = b.firstDays(part, c, g, e.sql, chosen.FirstDays, write)
			} else {
				condition = g.sql(e.sql, write)
			}
		}
		if len(parts) > 0 {
			parts = append(parts, "\n  AND ")
		}
		parts = append(parts, condition...)
	}
	if d.Box != nil { // Only these rows are in it, see Box.
		if e, ok := b.field("box", d.Box.Field); ok {
			if len(parts) > 0 {
				parts = append(parts, "\n  AND ")
			}
			parts = append(parts, fmt.Sprintf("(%[1]s)::double precision > '-Infinity' AND (%[1]s)::double precision < 'Infinity'", e.sql))
		}
	}
	return parts
}

// maxFirstDays is a leap year.
const maxFirstDays = 366

// firstDays is the condition for the first days of each period of a group.
func (b *compiler) firstDays(part string, c Column, g PartGroup, period string, days int, write func(value string) operand) []any {
	e, _ := b.field(part, c.Field)
	condition := []any{"("}
	for i, value := range g.Values {
		first, _, ok := daysOf(c.TimeBucket, value)
		if !ok {
			b.fail(part+".values", "must be periods of at least a day")
			return nil
		}
		start, _ := time.Parse(time.DateOnly, first)
		if i > 0 {
			condition = append(condition, " OR ")
		}
		condition = append(condition, period+" = ", write(value), " AND "+e.sql+" < ", write(start.AddDate(0, 0, days).Format(time.DateOnly)))
	}
	if g.Empty {
		condition = append(condition, " OR "+period+" IS NULL")
	}
	return append(condition, ")")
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
	return d.Box != nil || d.Histogram != nil || slices.ContainsFunc(d.Columns, func(c Column) bool { return c.Aggregate != "" })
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
