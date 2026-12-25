package builder

import (
	"strings"
	"testing"
)

func TestBoxSQL(t *testing.T) {
	t.Parallel()
	d := Definition{Source: orders, Box: &Box{field("orders", "total")}, Columns: []Column{{Field: field("orders", "created_at"), TimeBucket: Month}},
		Filters: []Filter{{Field: field("orders", "gift"), Operator: Equals, Operands: []string{"true"}}}}
	query := mustCompile(t, shop(), d)
	equal(t, "columns", query.Columns, append([]string{"created_at_month"}, BoxColumns()...))
	if want := `WITH numbers AS (
  SELECT date_trunc('month', created_at) AS part, (total)::double precision AS value
  FROM shop.orders
  WHERE gift = true
), parts AS (`; !strings.HasPrefix(query.SQL(), want) {
		t.Errorf("got\n%s\nwant\n%s", query.SQL(), want)
	}
	headings := Headings(d)
	equal(t, "first", headings[0], Heading{Name: "created_at_month", Title: "Month of created at", Period: Month})
	equal(t, "median", headings[3], Heading{Name: BoxMedian, Title: "Median of total"})
	if d.Columns = nil; len(Headings(d)) != len(BoxColumns()) || len(mustCompile(t, shop(), d).Columns) != len(BoxColumns()) {
		t.Error("a box of all rows has other columns than its own")
	}
}

// The page has no field for the name of the group, so a column called median must work by itself.
func TestBoxesByAColumnWithATakenName(t *testing.T) {
	t.Parallel()
	d := Definition{Source: orders, Box: &Box{field("orders", "total")}, Columns: []Column{{Field: field("orders", "gift")}},
		Formulas: []Formula{{Name: BoxMedian, Operands: []FormulaOperand{{Field: field("orders", "total")}, {Operator: "plus", Number: "1"}}}}}
	d.Columns[0].Field = Field{Formula: BoxMedian}
	query := mustCompile(t, shop(), d)
	equal(t, "columns", query.Columns, append([]string{"median_2"}, BoxColumns()...))
	if !strings.Contains(query.SQL(), "part AS median_2,") {
		t.Errorf("the SQL is\n%s", query.SQL())
	}
	equal(t, "heading", Headings(d)[0], Heading{Name: "median_2", Title: "median"})
}

func TestInvalidBoxes(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change func(*Definition)
		part   string
	}{
		"of a text":            {func(d *Definition) { d.Box = &Box{field("orders", "note")} }, "box.column"},
		"of a missing column":  {func(d *Definition) { d.Box = &Box{field("orders", `total"; DROP TABLE orders; --`)} }, "box.column"},
		"by two columns":       {func(d *Definition) { d.Columns = append(d.Columns, Column{Field: field("orders", "id")}) }, "box"},
		"with a calculation":   {func(d *Definition) { d.Columns[0].Aggregate = Count }, "columns[0].aggregate"},
		"with a sort":          {func(d *Definition) { d.Sorts = []Sort{{}} }, "box"},
		"with a limit":         {func(d *Definition) { d.RowLimit = 5 }, "box"},
		"with a name of its":   {func(d *Definition) { d.Columns[0].Label = BoxMedian }, "columns[0].label"},
		"together with people": {func(d *Definition) { d.Cohort = cohortOfOrders().Cohort }, "cohort"},
	} {
		d := Definition{Source: orders, Box: &Box{field("orders", "total")}, Columns: []Column{{Field: field("orders", "gift")}}}
		test.change(&d)
		_, err := Compile(shop(), d)
		problems, _ := err.(Errors) //nolint:errorlint // It promises this type.
		if len(problems) == 0 || problems[0].Part != test.part {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A name is quoted, whatever is in it.
	d := Definition{Source: orders, Box: &Box{field("orders", "total")}, Columns: []Column{{Field: field("orders", "gift"), Label: `a", (SELECT 1) AS "b`}}}
	if sql := mustCompile(t, shop(), d).SQL(); !strings.Contains(sql, `part AS "a"", (SELECT 1) AS ""b",`) {
		t.Errorf("the name is not quoted:\n%s", sql)
	}
}

func TestBoxesOfRepeatedRows(t *testing.T) {
	t.Parallel()
	d := Definition{Source: orders, Joins: []Join{withItems},
		Box: &Box{field("orders", "total")}}
	warnings := mustCompile(t, shop(), d).Warnings
	if len(warnings) != 1 || warnings[0].Part != "box" {
		t.Errorf("the warnings are %+v", warnings)
	}
}

// It has to say what is wrong, also if the second column has a name of its own.
func TestBoxesByTwoColumnsWithNames(t *testing.T) {
	t.Parallel()
	for _, labels := range [][2]string{{"", "second"}, {"first", ""}, {"first", "second"}, {"first", "first"}} {
		d := Definition{Source: orders, Box: &Box{field("orders", "total")}, Columns: []Column{{Field: field("orders", "gift"), Label: labels[0]}, {Field: field("orders", "id"), Label: labels[1]}}}
		_, err := Compile(shop(), d)
		problems, _ := err.(Errors) //nolint:errorlint // It promises this type.
		if len(problems) != 1 || problems[0].Message != "can be split by one column only" {
			t.Errorf("%q: %v", labels, err)
		}
		if headings := Headings(d); len(headings) != 2+len(BoxColumns()) {
			t.Errorf("%q: the headings are %v", labels, headings)
		}
	}
}
