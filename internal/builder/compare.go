package builder

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/catalog"
)

// Comparison asks how a count or a sum changed between two periods, by the values of a column. docs/adr/0050 has the reasons
// for what follows.
type Comparison struct {
	// Part has one period, and the other groups that both sides keep.
	Part Part `json:"part"`
	// With is the start of the other period.
	With string `json:"with"`
	// Measure is an index of Definition.Columns.
	Measure int   `json:"measure"`
	By      Field `json:"by"`
}

const (
	// maxNamed is how many values of the column have a row of their own. The others share one.
	maxNamed = 8
	// maxTried is how many columns are compared before somebody chooses one.
	maxTried = 4
	// maxOffered is how many columns can be chosen.
	maxOffered = 200
)

// comparedColumns are those of the answer to a Comparison. now and before are empty if the period has no value, and groups is
// how many values of the column a row stands for.
var comparedColumns = []string{"value", "is_rest", "now", "before", "groups"}

// periodOf returns the only column with periods, or -1.
func (d Definition) periodOf() int {
	found := -1
	for i, c := range d.Columns {
		if c.TimeBucket == "" {
			continue
		}
		if found >= 0 {
			return -1
		}
		found = i
	}
	return found
}

// addsUp reports whether the values of groups add up to that of all of them. A row can be in the groups of several elements.
func (d Definition) addsUp(measure int) bool {
	if measure < 0 || measure >= len(d.Columns) || slices.ContainsFunc(d.Columns, func(c Column) bool { return c.EachElement }) {
		return false
	}
	c := d.Columns[measure]
	return c.WindowFunction == "" && (c.Aggregate == Count || c.Aggregate == Sum)
}

// compared returns the definition that has the amounts of both periods for each value, and the part to which it is limited.
func (b *compiler) compared(d Definition) (Definition, Part) {
	comparison, period := *d.Comparison, d.periodOf()
	if period < 0 {
		b.fail("compare.part", "needs exactly one date that forms groups, such as by month")
		return d, Part{}
	}
	if !d.addsUp(comparison.Measure) {
		b.fail("compare.measure", "must be a count or a sum, because nothing else adds up")
		return d, Part{}
	}
	part := comparison.Part
	part.Groups = slices.Clone(part.Groups)
	at := slices.IndexFunc(part.Groups, func(g PartGroup) bool { return g.Column == period })
	if at < 0 || len(part.Groups[at].Values) != 1 || part.Groups[at].Empty {
		b.fail("compare.part", "must have one period")
		return d, Part{}
	}
	if comparison.With == "" || comparison.With == part.Groups[at].Values[0] {
		b.fail("compare.with", "must be another period")
		return d, Part{}
	}
	// The period comes first, so that the answer can name it.
	both := part.Groups[at]
	both.Values = []string{both.Values[0], comparison.With}
	part.Groups = append([]PartGroup{both}, slices.Delete(part.Groups, at, at+1)...)

	value, start, amount := Column{Field: comparison.By, Label: "value"}, d.Columns[period], d.Columns[comparison.Measure]
	start.Label, amount.Label = "period", "amount"
	d.Columns, d.Sorts, d.RowLimit, d.FillPeriods = []Column{value, start, amount}, nil, 0, false
	return d, part
}

// checkMeasure refuses the sum of durations, which have no share of anything.
func (b *compiler) checkMeasure(d Definition) {
	c := d.Columns[d.Comparison.Measure]
	if c.Aggregate != Sum {
		return
	}
	if e, ok := b.field("compare.measure", c.Field); ok && e.t.category != catalog.CategoryNumber {
		b.fail("compare.measure", "must be a sum of numbers")
	}
}

// compare puts the query with the amounts into a WITH, and what compares them after it. As numeric values they add up without
// rounding. The rest is what all other values have together, so the rows are always the whole change.
func (q *Query) compare(now operand) {
	line := "\n" + q.outer
	q.head = q.outer + "WITH amounts AS (\n" + q.head
	lines := func(text string) string { return strings.ReplaceAll(text, "\n", line) }
	q.after = []any{
		lines("\n), changes AS (\n  SELECT \"value\", sum(\"amount\"::numeric) FILTER (WHERE \"period\" = "), now,
		lines(") AS \"now\",\n    sum(\"amount\"::numeric) FILTER (WHERE \"period\" <> "), now,
		lines(fmt.Sprintf(`) AS "before"
  FROM amounts
  GROUP BY "value"
), ranked AS (
  SELECT *, row_number() OVER (ORDER BY abs(coalesce("now", 0) - coalesce("before", 0)) DESC, "value") > %d AS "is_rest"
  FROM changes
)
SELECT
  CASE WHEN NOT "is_rest" THEN "value" END AS "value",
  "is_rest",
  sum("now") AS "now",
  sum("before") AS "before",
  count(*) AS "groups"
FROM ranked
GROUP BY 1, 2
ORDER BY 2, abs(coalesce(sum("now"), 0) - coalesce(sum("before"), 0)) DESC, 1`, maxNamed)),
	}
	q.Columns = comparedColumns
}

// Comparable is what somebody can compare of a part of a result.
type Comparable struct {
	// Period and Measure are indexes of the columns of the definition.
	Period  int `json:"period"`
	Measure int `json:"measure"`
	// With is the start of the period before.
	With string `json:"with"`
	// Columns are those by which the change can be split, the most useful first.
	Columns []Split `json:"columns"`
	// Tried is how many of them are worth a query before anybody chooses.
	Tried int `json:"tried"`
	// OverTime has the measure for each period, with the other groups of the part as ordinary filters. Another group makes a
	// chart of it that shows the change. It is nil if filters cannot say the same.
	OverTime *Definition `json:"over_time,omitempty"`
}

// Split is a column by which a change can be split.
type Split struct {
	Field Field `json:"field"`
	// Title is what people read.
	Title string `json:"title"`
}

// Compare says how a part of the result of a definition can be compared with the period before. measure is the column that was
// pressed, or any other for the first one that adds up. The answer is nil if there is nothing to compare. The error is of type
// Errors if the definition or the part is at fault.
func Compare(c *catalog.Catalog, d Definition, part Part, measure int) (*Comparable, error) {
	if d.Cohort != nil || d.Box != nil || d.Histogram != nil {
		return nil, nil //nolint:nilnil // The same person comes in several periods, and quartiles are no sums. So nothing adds up.
	}
	b, err := ready(c, d, part)
	if err != nil {
		return nil, err
	}
	if measure < 0 || measure >= len(d.Columns) || d.Columns[measure].Aggregate == "" {
		measure = max(slices.IndexFunc(d.Columns, func(c Column) bool { return c.Aggregate != "" && c.WindowFunction == "" }), 0)
	}
	period := d.periodOf()
	at := slices.IndexFunc(part.Groups, func(g PartGroup) bool { return g.Column == period })
	if period < 0 || at < 0 || !d.addsUp(measure) || len(part.Groups[at].Values) != 1 || part.Groups[at].Empty {
		return nil, nil //nolint:nilnil // There is no error either.
	}
	with, ok := periodBefore(d.Columns[period].TimeBucket, part.Groups[at].Values[0])
	if !ok {
		return nil, nil //nolint:nilnil // As above.
	}
	found := &Comparable{Period: period, Measure: measure, With: with}
	found.Columns, found.Tried = b.splits(d, part)
	if len(found.Columns) == 0 {
		return nil, nil //nolint:nilnil // As above.
	}
	d.Comparison = &Comparison{Part: part, With: with, Measure: measure, By: found.Columns[0].Field}
	if _, err := Compile(c, d); err != nil {
		return nil, nil //nolint:nilerr,nilnil // It is a sum of durations.
	}
	d.Comparison = nil
	found.OverTime = b.overTime(d, part, period, measure)
	return found, nil
}

func (b *compiler) overTime(d Definition, part Part, period, measure int) *Definition {
	needed := []need{}
	for _, g := range part.Groups {
		if g.Column == period {
			continue
		}
		n, ok := b.needOf(d.Columns[g.Column], g)
		if !ok {
			return nil
		}
		needed = append(needed, n)
	}
	d.Columns = []Column{d.Columns[period], d.Columns[measure]}
	d.Sorts, d.RowLimit = []Sort{{Column: 0}}, 0
	next, ok := d.narrowed(needed)
	if !ok {
		return nil
	}
	if _, err := Compile(b.catalog, next); err != nil {
		return nil
	}
	return &next
}

// splits returns the columns by which a part can be split, and how many of them probably have few values. Those by which the
// question makes groups already come first.
func (b *compiler) splits(d Definition, part Part) ([]Split, int) {
	var fields []Field
	add := func(f Field) {
		isFixed := slices.ContainsFunc(part.Groups, func(g PartGroup) bool { return g.isSingle() && d.Columns[g.Column].same(f) })
		if len(fields) < maxOffered && !isFixed && !d.isHeld(f) && !slices.ContainsFunc(fields, f.same) {
			fields = append(fields, f)
		}
	}
	for _, c := range d.Columns {
		if c.Aggregate == "" && c.TimeBucket == "" {
			add(c.Field)
		}
	}
	for _, f := range b.others(d) {
		add(f)
	}
	tried := min(len(fields), maxTried)
	schema, table := d.Source.place()
	b.addSplits(d.Source.Alias, findTable(b.catalog, schema, table), add)
	for _, join := range d.Joins {
		schema, table := join.place()
		b.addSplits(join.Alias, findTable(b.catalog, schema, table), add)
	}

	named := map[string]int{}
	name := func(f Field) string {
		return strings.ReplaceAll(strings.Join(append([]string{f.Column + f.Formula}, f.JSONPath...), " › "), "_", " ")
	}
	for _, f := range fields {
		named[name(f)]++
	}
	splits := make([]Split, len(fields))
	for i, f := range fields {
		splits[i] = Split{Field: f, Title: name(f)}
		if named[splits[i].Title] > 1 && f.Alias != "" {
			splits[i].Title += " (" + f.Alias + ")"
		}
	}
	return splits, tried
}

// addSplits adds the columns of a table that somebody can choose, also those with many values: the largest changes are still
// worth a look.
func (b *compiler) addSplits(alias string, t *catalog.Table, add func(Field)) {
	if t == nil {
		return
	}
	for _, c := range t.Columns {
		if slices.Contains(t.PrimaryKey, c.Name) {
			continue // Each row would be a group.
		}
		switch columnType(b.catalog, c).category { //nolint:exhaustive // The others are hard to read as groups.
		case catalog.CategoryEnum, catalog.CategoryBoolean, catalog.CategoryText, catalog.CategoryNumber, catalog.CategoryDate, catalog.CategoryUUID:
			add(Field{Alias: alias, Column: c.Name})
		}
	}
}

// periodBefore returns the start of the period right before another one. Of a day and longer, it has no time and so no distance
// from UTC, which can be another one there: PostgreSQL takes it as the midnight of the session, as date_trunc does.
func periodBefore(bucket TimeBucket, value string) (string, bool) {
	if bucket == Hour {
		return hoursAfter(value, -1)
	}
	first, _, ok := daysOf(bucket, value)
	if !ok {
		return "", false
	}
	start, _ := time.Parse(time.DateOnly, first)
	switch bucket {
	case Day:
		start = start.AddDate(0, 0, -1)
	case Week:
		start = start.AddDate(0, 0, -7)
	case Month:
		start = start.AddDate(0, -1, 0)
	case Quarter:
		start = start.AddDate(0, -3, 0)
	case Year:
		start = start.AddDate(-1, 0, 0)
	case Hour:
	}
	return start.Format(time.DateOnly), start.Year() > 0
}
