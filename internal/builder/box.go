package builder

import (
	"fmt"
	"strings"

	"github.com/Sealos/plotgres/internal/catalog"
)

// Box asks how the numbers of a field spread, for each group of the only column of the definition, or for all rows. The
// result has one row for each group, so that not a single number has to leave the database for nothing. docs/adr/0057 has the
// reasons for what follows.
//
//   - Half of the numbers lie from the first to the third quartile. A quartile between two numbers is worked out from both,
//     as percentile_cont does it.
//   - The whiskers end at the furthest numbers that are no more than one and a half times as far from the box as it is
//     long. What is further away is an outlier.
//   - Of the outliers, the furthest ones are in the result, and how many there are.
//   - A row without a number, or with one that is not finite, counts for nothing.
type Box struct {
	Field
}

// The columns of the result of a Box, after that of its group. The names are always the same, so that the web app knows how
// to draw them, also those of SQL.
const (
	BoxLow          = "low"
	BoxFirst        = "q1"
	BoxMedian       = "median"
	BoxThird        = "q3"
	BoxHigh         = "high"
	BoxOutliers     = "outliers"
	BoxOutlierCount = "outlier_count"
	BoxValueCount   = "value_count"
)

// BoxColumns returns these names, in their order.
func BoxColumns() []string {
	return []string{BoxLow, BoxFirst, BoxMedian, BoxThird, BoxHigh, BoxOutliers, BoxOutlierCount, BoxValueCount}
}

// maxOutliers is how many outliers of a group are in the result. More dots than this are one line.
const maxOutliers = 100

// box is what compile does for a Box, after the tables and the formulas. The query has only the text around its filters.
func (b *compiler) box(query *Query, from []string) (*Query, error) {
	d := b.definition
	if len(d.Sorts) > 0 || d.RowLimit != 0 || d.FillPeriods {
		b.fail("box", "cannot be combined with sorts, a limit of rows or periods without rows")
	}
	if d.Comparison != nil {
		b.fail("box", "cannot be compared with another period, because quartiles do not add up")
	}
	if len(d.Columns) > 1 {
		b.fail("box", "can be split by one column only")
		return nil, b.errors // The names below are for one.
	}
	of, ok := b.field("box", d.Box.Field)
	if ok && of.t.category != catalog.CategoryNumber {
		b.fail("box.column", "must be a number")
	}
	group, name := expression{sql: "1"}, ""
	for i, c := range d.Columns {
		if c.Aggregate != "" || c.WindowFunction != "" {
			b.fail(fmt.Sprintf("columns[%d].aggregate", i), "cannot be used here, because the column forms the groups")
			continue
		}
		group = b.column(fmt.Sprintf("columns[%d]", i), c, true)
		name = b.names([]expression{group})[0]
	}
	query.conditions, query.matchAny = b.filters(), d.MatchAny
	if len(b.errors) > 0 {
		return nil, b.errors
	}

	query.Warnings = b.warnings()
	outer := "\n" + query.outer
	query.margin += "  "
	line := "\n" + query.margin
	query.head = fmt.Sprintf("%sWITH numbers AS (%sSELECT %s AS part, (%s)::double precision AS value%sFROM ", query.outer, line, group.sql, of.sql, line)
	if query.source == nil {
		query.head += strings.Join(from, line)
	} else {
		query.joined = strings.Join(from, line)
	}
	if len(d.Columns) > 0 {
		query.Columns = []string{name}
	}
	query.Columns = append(query.Columns, BoxColumns()...)
	query.end = boxSteps(name, outer)
	b.describeBox(query, group)
	return query, nil
}

// boxSteps is the SQL after the rows with their part and their value. Without a name, there is no column for the part.
// Its lines begin with line, but not those of the name, which can have line breaks too.
//
// The parts have numbers, because "=" can be another one than that of the groups, as for a citext whose schema is not in the
// search_path. NaN is above infinity.
func boxSteps(name, line string) string {
	named := ""
	if name != "" {
		named = line + "  part AS " + quoteIdentifier(name) + ","
	}
	return fmt.Sprintf(strings.ReplaceAll(`
), parts AS (
  SELECT part, value, dense_rank() OVER (ORDER BY part) AS box
  FROM numbers
  WHERE value > '-Infinity' AND value < 'Infinity'
), quartiles AS (
  SELECT box, count(*) AS value_count, percentile_cont(ARRAY[0.25, 0.5, 0.75]) WITHIN GROUP (ORDER BY value) AS q
  FROM parts
  GROUP BY box
), boxes AS (
  SELECT box, value_count, q[1] AS q1, q[2] AS median, q[3] AS q3,
    q[1] - 1.5 * (q[3] - q[1]) AS least, q[3] + 1.5 * (q[3] - q[1]) AS most
  FROM quartiles
), beyond AS (
  SELECT box, value, row_number() OVER (PARTITION BY box ORDER BY greatest(q1 - value, value - q3) DESC) AS place
  FROM parts JOIN boxes USING (box)
  WHERE value < least OR value > most
), outside AS (
  SELECT box, count(*) AS outlier_count, array_agg(value ORDER BY value) FILTER (WHERE place <= %d) AS outliers
  FROM beyond
  GROUP BY box
)
SELECT%s
  least(min(value) FILTER (WHERE value >= least), q1) AS low,
  q1,
  median,
  q3,
  greatest(max(value) FILTER (WHERE value <= most), q3) AS high,
  coalesce(outliers, '{}') AS outliers,
  coalesce(outlier_count, 0) AS outlier_count,
  value_count
FROM parts JOIN boxes USING (box) LEFT JOIN outside USING (box)
GROUP BY box, part, q1, median, q3, least, most, outliers, outlier_count, value_count
ORDER BY box`, "\n", line), maxOutliers, named)
}

// BoxSQL is the SQL of a Box for the rows of another query, which returns the numbers and what names their boxes. It is for
// questions in SQL that come from elsewhere. The query must have nothing after its end, not even a semicolon. name is what the
// column of the group is called in the result: another name, if a box has a column that is called so.
func BoxSQL(query, group, value string) (sql, name string) {
	name = (&compiler{definition: Definition{Box: &Box{}, Columns: []Column{{}}}}).names([]expression{{name: group}})[0]
	return "WITH numbers AS (\n  SELECT " + quoteIdentifier(group) + " AS part, (" + quoteIdentifier(value) + ")::double precision AS value\n  FROM (\n" + query + "\n) AS result" + boxSteps(name, "\n"), name
}

// describeBox is describe for a box.
func (b *compiler) describeBox(query *Query, group expression) {
	query.types = map[uint32]catalog.Type{}
	if len(b.definition.Columns) > 0 {
		column := b.resultColumn(b.definition.Columns[0], group, query.types)
		column.Name, column.Position, column.Nullable = query.Columns[0], 1, group.nullable
		query.results = append(query.results, column)
		query.keys.Unique = [][]string{{column.Name}}
	}
	position := int16(len(b.definition.Columns)) //nolint:gosec // There is at most one.
	for _, name := range BoxColumns() {
		position++
		column := catalog.Column{Name: name, Position: position, Type: typeDouble}
		switch name {
		case BoxOutliers:
			column.Type, column.TypeOID = typeDouble+"[]", 1022
			query.types[column.TypeOID] = catalog.Type{Category: catalog.CategoryArray, Element: catalog.CategoryNumber, ElementType: typeDouble}
			query.results = append(query.results, column)
			continue
		case BoxOutlierCount, BoxValueCount:
			column.Type = typeBigint
		}
		known := builtin[column.Type]
		column.TypeOID = known.oid
		query.types[known.oid] = catalog.Type{Category: known.category}
		query.results = append(query.results, column)
	}
}

// boxHeadings are those of the result of a Box, after that of its group.
func boxHeadings(c Column) []Heading {
	of := strings.TrimPrefix(titleOf(Column{Field: c.Field, Aggregate: Sum}), aggregateTitles[Sum])
	return []Heading{
		{Name: BoxLow, Title: "Lower whisker"},
		{Name: BoxFirst, Title: "First quartile"},
		{Name: BoxMedian, Title: "Median of " + of},
		{Name: BoxThird, Title: "Third quartile"},
		{Name: BoxHigh, Title: "Upper whisker"},
		{Name: BoxOutliers, Title: "Outliers"},
		{Name: BoxOutlierCount, Title: "Number of outliers"},
		{Name: BoxValueCount, Title: "Number of values"},
	}
}
