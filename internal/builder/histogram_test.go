package builder

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func TestHistogram(t *testing.T) {
	t.Parallel()
	d := Definition{Source: orders, Histogram: &Histogram{Field: field("orders", "total"), Width: 12.5},
		Filters: []Filter{{Field: field("orders", "gift"), Operator: Equals, Operands: []string{"true"}}}}
	query := mustCompile(t, shop(), d)
	equal(t, "a chosen width", query.SQL(), `WITH numbers AS (
  SELECT (total)::numeric AS value
  FROM shop.orders
  WHERE gift = true
), step AS (
  SELECT 12.5::numeric AS width
), groups AS (
  SELECT CASE WHEN value > '-Infinity' AND value < 'Infinity' THEN value - mod(mod(value, width) + width, width) END AS start, width
  FROM numbers CROSS JOIN step
)
SELECT trim_scale(start) AS bin_from, trim_scale(start + width) AS bin_to, count(*) AS value_count
FROM groups
GROUP BY start, width
ORDER BY start`)
	equal(t, "columns", query.Columns, BinColumns())
	equal(t, "headings", Headings(d), []Heading{{Name: BinFrom, Title: "From total"}, {Name: BinTo, Title: "To total"}, {Name: BinCount, Title: "Number of rows"}})

	d.Histogram = &Histogram{Field: field("orders", "id")}
	if sql := mustCompile(t, shop(), d).SQL(); !strings.Contains(sql, "(max(value) - min(value)) / 20 AS size") || !strings.Contains(sql, "greatest(") {
		t.Errorf("whole numbers do not get about 20 groups with whole ends:\n%s", sql)
	}
}

func TestHistogramProblems(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change func(d *Definition)
		part   string
	}{
		"of a text":             {func(d *Definition) { d.Histogram.Field = field("orders", "note") }, "histogram.column"},
		"one group":             {func(d *Definition) { d.Histogram.Groups = 1 }, "histogram.groups"},
		"too many groups":       {func(d *Definition) { d.Histogram.Groups = 201 }, "histogram.groups"},
		"a width below zero":    {func(d *Definition) { d.Histogram.Width = -1 }, "histogram.width"},
		"an infinite width":     {func(d *Definition) { d.Histogram.Width = math.Inf(1) }, "histogram.width"},
		"groups and a width":    {func(d *Definition) { d.Histogram.Groups, d.Histogram.Width = 10, 5 }, "histogram.width"},
		"with columns":          {func(d *Definition) { d.Columns = []Column{{Aggregate: Count}} }, "histogram"},
		"with a limit":          {func(d *Definition) { d.RowLimit = 5 }, "histogram"},
		"with a box plot":       {func(d *Definition) { d.Box = &Box{field("orders", "total")} }, "histogram"},
		"with who comes back":   {func(d *Definition) { d.Cohort = &Cohort{} }, "cohort"},
		"with a missing column": {func(d *Definition) { d.Histogram.Field = field("orders", `total"; --`) }, "histogram.column"},
	} {
		d := Definition{Source: orders, Histogram: &Histogram{Field: field("orders", "total")}}
		test.change(&d)
		_, err := Compile(shop(), d)
		problems, _ := err.(Errors) //nolint:errorlint // It promises this type.
		if !slices.ContainsFunc(problems, func(e Error) bool { return e.Part == test.part }) {
			t.Errorf("%s: %v", name, err)
		}
	}
	warnings := mustCompile(t, shop(), Definition{Source: orders, Joins: []Join{withItems}, Histogram: &Histogram{Field: field("orders", "total")}}).Warnings
	if len(warnings) != 1 || warnings[0].Part != "histogram" {
		t.Errorf("the warnings of repeated rows are %+v", warnings)
	}
}

func TestAGroupOfAHistogramHasBothEnds(t *testing.T) {
	t.Parallel()
	end := func(column int, values ...string) PartGroup {
		return PartGroup{Column: column, Values: values, Empty: len(values) == 0}
	}
	for name, groups := range map[string][]PartGroup{
		"none":        {},
		"one end":     {end(0, "10")},
		"twice":       {end(0, "10"), end(0, "20")},
		"another one": {end(0, "10"), end(2, "20")},
		"half empty":  {end(0, "10"), end(1)},
		"two values":  {end(0, "10", "20"), end(1, "30")},
		"no number":   {end(0, "10"), end(1, "1) OR (1=1")},
	} {
		d := Definition{Source: orders, Histogram: &Histogram{Field: field("orders", "total")}, Behind: &Behind{Part: Part{Groups: groups}}}
		if _, err := Compile(shop(), d); err == nil {
			t.Errorf("%s: it has rows", name)
		}
	}
}
