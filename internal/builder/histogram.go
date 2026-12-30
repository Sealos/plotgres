package builder

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/Sealos/plotgres/internal/catalog"
)

// Histogram asks how often numbers of a field occur. PostgreSQL puts them into groups of equal width and counts every row that
// matches the filters, so that no limit of rows changes the picture. docs/adr/0067 has the reasons for what follows.
//
//   - A group has the numbers from its start up to its end, without the end itself: 10 is in "10 to 20".
//   - The starts are multiples of the width. Without a Width, it is 1, 2 or 5 with zeros, and at least 1 for whole numbers. There
//     are then no more than Groups and one, from the smallest to the largest number.
//   - Groups without a number are not in the result. The web app draws their place.
//   - Rows without a number, or with one that is not finite, are counted in a last row without a start and an end.
type Histogram struct {
	Field
	// Groups is about how many are wanted. Zero is usualGroups, or that Width decides.
	Groups int `json:"groups,omitempty"`
	// Width is that of each group. Zero is one that fits Groups.
	Width float64 `json:"width,omitempty"`
}

// The columns of the result of a Histogram. The names are always the same, so that the web app knows how to draw them, also
// those of SQL.
const (
	BinFrom  = "bin_from"
	BinTo    = "bin_to"
	BinCount = "value_count"
)

// BinColumns returns these names, in their order.
func BinColumns() []string { return []string{BinFrom, BinTo, BinCount} }

const (
	usualGroups = 20
	minGroups   = 2
	maxGroups   = 200
)

// histogram is what compile does for a Histogram, after the tables and the formulas. The query has only the text around its filters.
func (b *compiler) histogram(query *Query, from []string) (*Query, error) {
	d, h := b.definition, *b.definition.Histogram
	if d.Box != nil || len(d.Columns) > 0 || len(d.Sorts) > 0 || d.RowLimit != 0 || d.FillPeriods {
		b.fail("histogram", "cannot be combined with columns, a box plot, sorts, a limit of rows or periods without rows")
	}
	if d.Comparison != nil {
		b.fail("histogram", "cannot be compared with another period")
	}
	if h.Groups != 0 && (h.Groups < minGroups || h.Groups > maxGroups) {
		b.fail("histogram.groups", "must be between %d and %d", minGroups, maxGroups)
	}
	if h.Width < 0 || math.IsNaN(h.Width) || math.IsInf(h.Width, 0) {
		b.fail("histogram.width", "must be a number above zero")
	}
	if h.Width != 0 && h.Groups != 0 {
		b.fail("histogram.width", "cannot be combined with a number of groups, because each decides about the other")
	}
	of, ok := b.field("histogram", h.Field)
	if ok && of.t.category != catalog.CategoryNumber {
		b.fail("histogram.column", "must be a number")
	}
	query.conditions, query.matchAny = b.filters(), d.MatchAny
	if len(b.errors) > 0 {
		return nil, b.errors
	}

	query.Warnings = b.warnings()
	outer := "\n" + query.outer
	query.margin += "  "
	line := "\n" + query.margin
	query.head = fmt.Sprintf("%sWITH numbers AS (%sSELECT %s AS value%sFROM ", query.outer, line, exactly(of), line)
	if query.source == nil {
		query.head += strings.Join(from, line)
	} else {
		query.joined = strings.Join(from, line)
	}
	query.Columns = BinColumns()
	query.end = h.steps(outer)

	query.types = map[uint32]catalog.Type{}
	for i, name := range BinColumns() {
		column := catalog.Column{Name: name, Position: int16(i + 1), Type: typeNumeric, Nullable: name != BinCount}
		if name == BinCount {
			column.Type = typeBigint
		}
		known := builtin[column.Type]
		column.TypeOID = known.oid
		query.types[known.oid] = catalog.Type{Category: known.category}
		query.results = append(query.results, column)
	}
	return query, nil
}

// exactly is a number as a numeric. A cast of a double precision keeps only 15 digits, so that a number just below the end of a
// group could get into the next one. Its text has all of them.
func exactly(of expression) string {
	if of.t.isFloat() {
		return "(" + of.sql + ")::text::numeric"
	}
	return "(" + of.sql + ")::numeric"
}

// steps is the SQL after the rows with their value. The remainder of a numeric is exact, and a quotient is rounded, so the start of
// a group is worked out without one. The power of ten is made from a text, because PostgreSQL 14 rounds a small one to zero. NaN is
// above infinity.
func (h Histogram) steps(line string) string {
	step := fmt.Sprintf(`
), step AS (
  SELECT %s::numeric AS width`, strconv.FormatFloat(h.Width, 'f', -1, 64))
	if h.Width == 0 {
		groups := h.Groups
		if groups == 0 {
			groups = usualGroups
		}
		width := "CASE WHEN size <= power THEN 1 WHEN size <= 2 * power THEN 2 WHEN size <= 5 * power THEN 5 ELSE 10 END * power"
		step = fmt.Sprintf(`
), sizes AS (
  SELECT (max(value) - min(value)) / %d AS size, bool_and(value = trunc(value)) AS is_whole
  FROM numbers
  WHERE value > '-Infinity' AND value < 'Infinity'
), powers AS (
  SELECT size, is_whole, CASE WHEN size > 0 THEN ('1e' || floor(log(size)))::numeric END AS power
  FROM sizes
), step AS (
  SELECT coalesce(greatest(%s, CASE WHEN is_whole THEN 1 END), 1) AS width
  FROM powers`, groups, width)
	}
	return strings.ReplaceAll(step+`
), groups AS (
  SELECT CASE WHEN value > '-Infinity' AND value < 'Infinity' THEN value - mod(mod(value, width) + width, width) END AS start, width
  FROM numbers CROSS JOIN step
)
SELECT trim_scale(start) AS bin_from, trim_scale(start + width) AS bin_to, count(*) AS value_count
FROM groups
GROUP BY start, width
ORDER BY start`, "\n", line)
}

// binHeadings are those of the result of a Histogram.
func binHeadings(f Field) []Heading {
	of := strings.TrimPrefix(titleOf(Column{Field: f, Aggregate: Sum}), aggregateTitles[Sum])
	return []Heading{{Name: BinFrom, Title: "From " + of}, {Name: BinTo, Title: "To " + of}, {Name: BinCount, Title: "Number of rows"}}
}

// ends returns those of a group of the result, or isEmpty for the row without them. The groups of the part are bin_from and
// bin_to, by their places in BinColumns.
func (h Histogram) ends(b *compiler, part Part) (from, to string, isEmpty, ok bool) {
	var found [2]*PartGroup
	for i, g := range part.Groups {
		at := fmt.Sprintf("behind.groups[%d]", i)
		if g.Column < 0 || g.Column >= len(found) || found[g.Column] != nil {
			b.fail(at+".column", "must be bin_from or bin_to, each of them once")
			return "", "", false, false
		}
		if len(g.Values) > 1 || (len(g.Values) == 1) == g.Empty {
			b.fail(at+".values", "must be a single one, because each row is a group")
			return "", "", false, false
		}
		if len(g.Values) == 1 && (valueType{category: catalog.CategoryNumber, name: typeNumeric}).check(g.Values[0]) != nil {
			b.fail(at+".values", "must be a number")
			return "", "", false, false
		}
		found[g.Column] = &g
	}
	if found[0] == nil || found[1] == nil || found[0].Empty != found[1].Empty {
		b.fail("behind", "must have both borders of a group")
		return "", "", false, false
	}
	if found[0].Empty {
		return "", "", true, true
	}
	return found[0].Values[0], found[1].Values[0], false, true
}

// behind is the condition for the rows of a group.
func (h Histogram) behind(b *compiler, part Part, write func(value string) operand) []any {
	from, to, isEmpty, ok := h.ends(b, part)
	e, isKnown := b.field("histogram", h.Field)
	if !ok || !isKnown {
		return nil
	}
	value := exactly(e)
	if isEmpty {
		return []any{"((" + e.sql + ") IS NULL OR " + value + " IN ('NaN', 'Infinity', '-Infinity'))"}
	}
	return []any{value + " >= ", write(from), "::numeric AND " + value + " < ", write(to), "::numeric"}
}

// holds reports whether a type has a number as it is written. PostgreSQL compares a column with the nearest number that the type of
// the column has, and among large ones that can be the start of the same group.
func (t valueType) holds(value string) bool {
	bits, isRounded := map[string]int{typeReal: 32, typeDouble: 64}[t.name]
	if !isRounded {
		return true
	}
	number, err := strconv.ParseFloat(value, bits)
	if err != nil {
		return false
	}
	nearest, _ := new(big.Rat).SetString(strconv.FormatFloat(number, 'f', -1, bits))
	exact, ok := new(big.Rat).SetString(value)
	return ok && nearest.Cmp(exact) == 0
}

// needOf writes a group as ordinary filters. It returns false if none say exactly the same.
func (h Histogram) needOf(b *compiler, part Part) (need, bool) {
	from, to, isEmpty, ok := h.ends(b, part)
	e, isKnown := b.field("histogram", h.Field)
	if !ok || !isKnown || isEmpty || e.t.check(from) != nil || e.t.check(to) != nil || !e.t.holds(from) || !e.t.holds(to) {
		return need{}, false
	}
	return need{filters: []Filter{{Field: h.Field, Operator: GreaterOrEqual, Operands: []string{from}}, {Field: h.Field, Operator: Less, Operands: []string{to}}}}, true
}
