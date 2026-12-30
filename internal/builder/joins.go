package builder

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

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

// collationsConflict reports whether PostgreSQL would refuse to compare the columns,
// because each has its own collation. The default of the database gives way to another.
func collationsConflict(left, right catalog.Column) bool {
	return left.Collation != "" && right.Collation != "" && left.Collation != right.Collation
}

// matchesOne reports whether a value of from can be equal to only one value of the
// unique column key. The operator that PostgreSQL chooses for two types, or for two
// collations, can find values equal that are different for the key.
func matchesOne(c *catalog.Catalog, from, key catalog.Column) bool {
	// The key is unique in its own collation. A deterministic one compares bytes, so
	// it finds no more values equal than any other.
	if from.NondeterministicCollation && from.Collation != key.Collation {
		return false
	}
	f, k := columnType(c, from), columnType(c, key)
	switch k.category { //nolint:exhaustive // The others have one way to compare.
	case catalog.CategoryNumber:
		// Compared as double precision, which rounds large and long numbers.
		return !f.isFloat() || k.name != "bigint" && k.name != typeNumeric
	case catalog.CategoryText:
		// Compared as character, which ignores spaces at the end.
		return f.name != typeCharacter || k.name != typeVarchar
	case catalog.CategoryTimestamp:
		// When clocks go forward, two times without a zone are the same one with it.
		return f.name != typeTimestamptz || k.name == typeTimestamptz
	default:
		return true
	}
}

// isUnique reports whether at most one row of the table matches a row of from, when
// each of the columns is equal to the one of fromColumns at the same position. The keys
// of a table with children do not cover the rows of its children.
func isUnique(c *catalog.Catalog, table *catalog.Table, columns []string, from *catalog.Table, fromColumns []string) bool {
	if table.HasChildren {
		return false
	}
	var fixed []string // Columns with at most one value.
	for i, name := range columns {
		key, _ := findColumn(table, name)
		if other, ok := findColumn(from, fromColumns[i]); ok && matchesOne(c, other, key) {
			fixed = append(fixed, name)
		}
	}
	covered := func(key []string) bool {
		return len(key) > 0 && !slices.ContainsFunc(key, func(c string) bool { return !slices.Contains(fixed, c) })
	}
	return covered(table.PrimaryKey) || slices.ContainsFunc(table.Unique, covered)
}

// JoinSuggestion is a join along a foreign key, ready to be added to the definition. If it
// has none, it is a guess by names and types, which a person has to confirm.
type JoinSuggestion struct {
	Join Join `json:"join"`
	// ForeignKey is the name of the constraint, or empty for a guess.
	ForeignKey string `json:"foreign_key"`
	// MultipliesRows means that a row on the left can match several on the right, so
	// that sums and counts of the tables already there would change.
	MultipliesRows bool `json:"multiplies_rows,omitempty"`
}

// SuggestJoins follows the foreign keys of every table in the definition, first those
// it has, then those that point to it. The joins are left joins, which keep every row,
// and have aliases that are not used yet. A key along which the definition already joins
// the table is left out, in both directions. There are none if no join can be added.
//
// Foreign tables have no foreign keys. For them, and only for them, guesses follow at the end.
func SuggestJoins(c *catalog.Catalog, d Definition) []JoinSuggestion {
	if len(d.Joins) >= maxJoins {
		return []JoinSuggestion{}
	}
	type use struct{ alias, schema, table string }
	sourceSchema, sourceTable := d.Source.place()
	uses := []use{{d.Source.Alias, sourceSchema, sourceTable}}
	for _, join := range d.Joins {
		joinedSchema, joinedTable := join.place()
		uses = append(uses, use{join.Alias, joinedSchema, joinedTable})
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
	suggest := func(left use, key, schema, table string, leftColumns, rightColumns []string) {
		from, to := findTable(c, left.schema, left.table), findTable(c, schema, table)
		if schema == "" || from == nil || to == nil || isJoined(d, left.alias, schema, table, leftColumns, rightColumns) {
			return
		}
		for i := range leftColumns {
			l, lok := findColumn(from, leftColumns[i])
			r, rok := findColumn(to, rightColumns[i])
			if !lok || !rok || !joinable(c, l, r) || collationsConflict(l, r) {
				return
			}
		}
		suggestions = append(suggestions, JoinSuggestion{
			Join: Join{
				Type: JoinLeft, LeftAlias: left.alias, Alias: free(table), Schema: schema, Table: table,
				LeftColumns: slices.Clone(leftColumns), RightColumns: slices.Clone(rightColumns),
			},
			ForeignKey:     key,
			MultipliesRows: !isUnique(c, to, rightColumns, from, leftColumns),
		})
	}
	for _, left := range uses {
		if table := findTable(c, left.schema, left.table); table != nil {
			for _, key := range table.ForeignKeys {
				suggest(left, key.Name, key.References.Schema, key.References.Table, key.Columns, key.References.Columns)
			}
		}
		for i := range c.Schemas {
			for j := range c.Schemas[i].Tables {
				table := &c.Schemas[i].Tables[j]
				for _, key := range table.ForeignKeys {
					if key.References.Schema == left.schema && key.References.Table == left.table {
						suggest(left, key.Name, c.Schemas[i].Name, table.Name, key.References.Columns, key.Columns)
					}
				}
			}
		}
	}
	guessed := 0
	for _, left := range uses {
		from := findTable(c, left.schema, left.table)
		if from == nil {
			continue
		}
		for i := range c.Schemas {
			for j := range c.Schemas[i].Tables {
				to := &c.Schemas[i].Tables[j]
				if from == to || from.Kind != catalog.KindForeignTable && to.Kind != catalog.KindForeignTable {
					continue
				}
				if leftColumn, rightColumn := guessPair(c, from, to); leftColumn != "" && guessed < maxGuesses {
					before := len(suggestions)
					suggest(left, "", c.Schemas[i].Name, to.Name, []string{leftColumn}, []string{rightColumn})
					guessed += len(suggestions) - before
				}
			}
		}
	}
	return suggestions
}

// maxGuesses keeps the list short enough to read.
const maxGuesses = 20

// guessPair finds a column of each table that probably mean the same, or nothing: one that is
// named after the other table and its key, or a key of one that has the same name in both.
func guessPair(c *catalog.Catalog, left, right *catalog.Table) (leftColumn, rightColumn string) {
	if from, to := reference(c, left, right); from != "" {
		return from, to
	}
	if from, to := reference(c, right, left); from != "" {
		return to, from
	}
	for _, column := range left.Columns {
		name := strings.ToLower(column.Name)
		other, found := findColumn(right, column.Name)
		if found && name != "id" && name != "name" && sameKind(c, column, other) &&
			(strings.HasSuffix(name, "_id") || isKey(left, column.Name) || isKey(right, column.Name)) {
			return column.Name, column.Name
		}
	}
	return "", ""
}

// reference finds a column such as customer_id for a table customers, and the key of that.
func reference(c *catalog.Catalog, from, to *catalog.Table) (column, key string) {
	target, found := findColumn(to, "id")
	if len(to.PrimaryKey) == 1 {
		target, found = findColumn(to, to.PrimaryKey[0])
	}
	if !found {
		return "", ""
	}
	table := strings.ToLower(to.Name)
	words := []string{table, strings.TrimSuffix(table, "s"), strings.TrimSuffix(table, "es")}
	if stem, isPlural := strings.CutSuffix(table, "ies"); isPlural {
		words = append(words, stem+"y") // countries and country_id
	}
	for _, word := range words {
		for _, candidate := range from.Columns {
			if name := strings.ToLower(candidate.Name); (name == word+"_id" || name == word+"id") && sameKind(c, candidate, target) {
				return candidate.Name, target.Name
			}
		}
	}
	return "", ""
}

// sameKind is stricter than joinable, for a guess: both have the same type, or are whole numbers.
func sameKind(c *catalog.Catalog, left, right catalog.Column) bool {
	l, r := columnType(c, left), columnType(c, right)
	whole := func(name string) bool { return name == "smallint" || name == "integer" || name == "bigint" }
	return joinable(c, left, right) && (l.name == r.name || whole(l.name) && whole(r.name) || l.category == catalog.CategoryText)
}

func isKey(table *catalog.Table, column string) bool {
	single := func(key []string) bool { return len(key) == 1 && key[0] == column }
	return single(table.PrimaryKey) || slices.ContainsFunc(table.Unique, single)
}

// isJoined reports whether a join already connects this use of a table to a use of the
// other one by the same pairs of columns.
func isJoined(d Definition, alias, schema, table string, columns, otherColumns []string) bool {
	samePairs := func(left, right []string) bool {
		if len(left) != len(columns) || len(right) != len(columns) {
			return false
		}
		for i := range columns { // The columns of a key are all different.
			at := slices.Index(left, columns[i])
			if at < 0 || right[at] != otherColumns[i] {
				return false
			}
		}
		return true
	}
	sourceSchema, sourceTable := d.Source.place()
	tables := map[string][2]string{d.Source.Alias: {sourceSchema, sourceTable}}
	for _, join := range d.Joins {
		joinedSchema, joinedTable := join.place()
		tables[join.Alias] = [2]string{joinedSchema, joinedTable}
	}
	other := [2]string{schema, table}
	return slices.ContainsFunc(d.Joins, func(join Join) bool {
		return join.LeftAlias == alias && tables[join.Alias] == other && samePairs(join.LeftColumns, join.RightColumns) ||
			join.Alias == alias && tables[join.LeftAlias] == other && samePairs(join.RightColumns, join.LeftColumns)
	})
}

// warnings finds sums, averages and counts that a join can change. The joins form a
// tree. Rows of a table repeat if, on a way from it to another table, one row can
// match several. The smallest, largest and distinct values stay the same.
func (b *compiler) warnings() []Warning {
	var warnings []Warning
	reads := "here"
	for nested := b.definition.Source.Nested; nested != nil; nested = nested.Definition.Source.Nested {
		if limit := nested.Definition.RowLimit; limit > 0 {
			warnings = append(warnings, Warning{Part: "source",
				Message: fmt.Sprintf("%s returns at most %d rows, and only those are read %s. Change its limit to read all.", nested.Name, limit, reads)})
		}
		reads = "by " + nested.Name
	}
	columns := slices.Clone(b.definition.Columns)
	if b.definition.Box != nil { // A row that is there twice moves quartiles as it does an average.
		columns = append(columns, Column{Field: b.definition.Box.Field, Aggregate: Average})
	}
	if b.definition.Histogram != nil { // Each row counts.
		columns = append(columns, Column{Field: b.definition.Histogram.Field, Aggregate: Count})
	}
	for i, c := range columns {
		part := fmt.Sprintf("columns[%d]", i)
		if i == len(b.definition.Columns) {
			part = "box"
			if b.definition.Histogram != nil {
				part = "histogram"
			}
		}
		if c.Aggregate != Count && c.Aggregate != Sum && c.Aggregate != Average {
			continue
		}
		if at := slices.IndexFunc(b.definition.Columns, func(c Column) bool { return c.EachElement }); at >= 0 &&
			(c.WindowFunction == PercentOfTotal || c.WindowFunction == PercentOfPeriod) {
			warnings = append(warnings, Warning{
				Part: part,
				Message: fmt.Sprintf("A row with several values in %s counts for each of them, also in the total that this is a percentage of.",
					b.definition.Columns[at].Column),
			})
		}
		for _, tables := range b.addedUp(c) {
			if start, other := b.multipliedBy(tables); other != "" {
				warnings = append(warnings, Warning{
					Part: part,
					Message: fmt.Sprintf("Rows of %s can count more than once, because several rows of %s can match each of them.",
						start, other),
				})
				break
			}
		}
	}
	return warnings
}

// MultiplyingJoins returns the indexes of the joins that can find several rows for one
// row on their left. It leaves out those whose tables or columns do not exist, about
// which nothing is known, and does not mind problems elsewhere in the definition.
func MultiplyingJoins(c *catalog.Catalog, d Definition) []int {
	found := []int{}
	schema, table := d.Source.place()
	tables := map[string]*catalog.Table{d.Source.Alias: findTable(c, schema, table)}
	for i, join := range d.Joins[:min(len(d.Joins), maxJoins)] {
		joinedSchema, joinedTable := join.place()
		left, right := tables[join.LeftAlias], findTable(c, joinedSchema, joinedTable)
		tables[join.Alias] = right
		if left == nil || right == nil || len(join.LeftColumns) != len(join.RightColumns) ||
			!hasColumns(left, join.LeftColumns) || !hasColumns(right, join.RightColumns) {
			continue
		}
		if !isUnique(c, right, join.RightColumns, left, join.LeftColumns) {
			found = append(found, i)
		}
	}
	return found
}

func hasColumns(table *catalog.Table, names []string) bool {
	return !slices.ContainsFunc(names, func(name string) bool {
		_, ok := findColumn(table, name)
		return !ok
	})
}

// multipliedBy returns one of the aliases whose rows, taken together, can repeat, and the one that repeats them, or
// nothing. They do not repeat if they decide which row of every other table there is.
func (b *compiler) multipliedBy(tables []string) (start, other string) {
	// Where the walk to each table began.
	from := map[string]string{}
	for _, alias := range tables {
		from[alias] = alias
	}
	type step struct{ start, other string }
	var several []step
	queue := slices.Clone(tables)
	for at := 0; at < len(queue); at++ {
		here := queue[at]
		visit := func(next string, columns, hereColumns []string) {
			if _, known := from[next]; known {
				return
			}
			if !isUnique(b.catalog, b.relations[next].table, columns, b.relations[here].table, hereColumns) {
				several = append(several, step{from[here], next})
				return
			}
			from[next] = from[here]
			queue = append(queue, next)
		}
		if join := b.relations[here].join; join != nil {
			visit(join.LeftAlias, join.LeftColumns, join.RightColumns)
		}
		for _, join := range b.definition.Joins {
			if join.LeftAlias == here {
				visit(join.Alias, join.RightColumns, join.LeftColumns)
			}
		}
	}
	for _, s := range several {
		if _, known := from[s.other]; !known { // Otherwise another table decides it.
			return s.start, s.other
		}
	}
	return "", ""
}
