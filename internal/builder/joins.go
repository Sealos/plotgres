package builder

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/Sealos/plotgres/internal/catalog"
)

// joinable reports whether PostgreSQL can compare the columns with =. Enums, arrays
// and ranges have to be of the same type.
func joinable(c *catalog.Catalog, left, right catalog.Column) bool {
	l, r := columnType(c, left), columnType(c, right)
	if !l.groupable() || l.category != r.category {
		return false
	}
	switch l.category { //nolint:exhaustive // The others compare within their category.
	case catalog.CategoryEnum, catalog.CategoryArray, catalog.CategoryRange:
		return left.TypeOID == right.TypeOID && !l.domain
	case catalog.CategoryTime:
		return l.name == r.name
	default:
		return true
	}
}

// isUnique reports whether at most one row of the table has given values in the
// columns. The keys of a table with children do not cover the rows of its children.
func isUnique(table *catalog.Table, columns []string) bool {
	if table.HasChildren {
		return false
	}
	covered := func(key []string) bool {
		return len(key) > 0 && !slices.ContainsFunc(key, func(c string) bool { return !slices.Contains(columns, c) })
	}
	return covered(table.PrimaryKey) || slices.ContainsFunc(table.Unique, covered)
}

// JoinSuggestion is a join along a foreign key, ready to be added to the definition.
type JoinSuggestion struct {
	Join Join `json:"join"`
	// ForeignKey is the name of the constraint.
	ForeignKey string `json:"foreign_key"`
	// MultipliesRows means that a row on the left can match several on the right, so
	// that sums and counts of the tables already there would change.
	MultipliesRows bool `json:"multiplies_rows,omitempty"`
}

// SuggestJoins follows the foreign keys of every table in the definition, first those
// it has, then those that point to it. The joins are left joins, which keep every row,
// and have aliases that are not used yet.
func SuggestJoins(c *catalog.Catalog, d Definition) []JoinSuggestion {
	type use struct{ alias, schema, table string }
	uses := []use{{d.Source.Alias, d.Source.Schema, d.Source.Table}}
	for _, join := range d.Joins {
		uses = append(uses, use{join.Alias, join.Schema, join.Table})
	}
	free := func(name string) string {
		alias := name
		for n := 2; slices.ContainsFunc(uses, func(u use) bool { return u.alias == alias }); n++ {
			suffix := "_" + strconv.Itoa(n)
			alias = cut(name, maxNameBytes-len(suffix)) + suffix
		}
		return alias
	}

	suggestions := []JoinSuggestion{}
	suggest := func(left use, key catalog.ForeignKey, schema, table string, leftColumns, rightColumns []string) {
		from, to := findTable(c, left.schema, left.table), findTable(c, schema, table)
		if from == nil || to == nil {
			return
		}
		for i := range leftColumns {
			l, lok := findColumn(from, leftColumns[i])
			r, rok := findColumn(to, rightColumns[i])
			if !lok || !rok || !joinable(c, l, r) {
				return
			}
		}
		suggestions = append(suggestions, JoinSuggestion{
			Join: Join{
				Type: JoinLeft, LeftAlias: left.alias, Alias: free(table), Schema: schema, Table: table,
				LeftColumns: slices.Clone(leftColumns), RightColumns: slices.Clone(rightColumns),
			},
			ForeignKey:     key.Name,
			MultipliesRows: !isUnique(to, rightColumns),
		})
	}
	for _, left := range uses {
		if table := findTable(c, left.schema, left.table); table != nil {
			for _, key := range table.ForeignKeys {
				suggest(left, key, key.References.Schema, key.References.Table, key.Columns, key.References.Columns)
			}
		}
		for i := range c.Schemas {
			for j := range c.Schemas[i].Tables {
				table := &c.Schemas[i].Tables[j]
				for _, key := range table.ForeignKeys {
					if key.References.Schema == left.schema && key.References.Table == left.table {
						suggest(left, key, c.Schemas[i].Name, table.Name, key.References.Columns, key.Columns)
					}
				}
			}
		}
	}
	return suggestions
}

// warnings finds sums, averages and counts that a join can change. The joins form a
// tree. Rows of a table repeat if, on a way from it to another table, one row can
// match several. The smallest, largest and distinct values stay the same.
func (b *compiler) warnings() []Warning {
	var warnings []Warning
	for i, c := range b.definition.Columns {
		if c.Aggregate != Count && c.Aggregate != Sum && c.Aggregate != Average {
			continue
		}
		start := c.Alias
		if start == "" {
			start = b.definition.Source.Alias // Counting rows means those of the source.
		}
		if other := b.multipliedBy(start, ""); other != "" {
			warnings = append(warnings, Warning{
				Part: fmt.Sprintf("columns[%d]", i),
				Message: fmt.Sprintf("Rows of %s can count more than once, because several rows of %s can match each of them.",
					start, other),
			})
		}
	}
	return warnings
}

// multipliedBy returns an alias whose rows can repeat those of start, or nothing. The
// walk does not go back to where it came from.
func (b *compiler) multipliedBy(start, from string) string {
	step := func(next string, columns []string) string {
		if next == from {
			return ""
		}
		if !isUnique(b.relations[next].table, columns) {
			return next
		}
		return b.multipliedBy(next, start)
	}
	if join := b.relations[start].join; join != nil {
		if found := step(join.LeftAlias, join.LeftColumns); found != "" {
			return found
		}
	}
	for _, join := range b.definition.Joins {
		if join.LeftAlias == start {
			if found := step(join.Alias, join.RightColumns); found != "" {
				return found
			}
		}
	}
	return ""
}
