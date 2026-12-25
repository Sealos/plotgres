package builder

import (
	"strings"
	"testing"
)

// byCustomer has the orders of each customer for each month, those of one state.
var byCustomer = Definition{
	Source: orders,
	Columns: []Column{
		{Field: field("orders", "customer_id")}, {Field: field("orders", "created_at"), TimeBucket: Month, Label: "month"},
		{Field: field("orders", "total"), Aggregate: Sum}, {Aggregate: Count, Label: "Orders"},
	},
	Filters: []Filter{
		{Field: field("orders", "state"), Operator: In, Parameter: "states"}, {Field: field("orders", "created_at"), Operator: InPeriod, Parameter: "period"},
		{Field: field("orders", "id"), Operator: Greater, Parameter: "after"}, {Field: field("orders", "gift"), Operator: Equals, Operands: []string{"true"}},
	},
	Sorts:      []Sort{{Column: 2, Descending: true}},
	Parameters: []Parameter{{Name: "states", Type: ParameterText, Multiple: true}, {Name: "period", Type: ParameterPeriod}, {Name: "after", Type: ParameterNumber}},
}

func reading(nested Definition, values map[string][]string) Source {
	return Source{Alias: "source", QuestionID: "q1", Nested: &Nested{Name: "By customer", Definition: nested, Values: values}}
}

func TestQuestionAsSource(t *testing.T) {
	t.Parallel()
	source := reading(byCustomer, map[string][]string{"states": {"new", "paid"}, "period": {"2026-01-01..2026-01-31"}})
	average := Formula{"average", []FormulaOperand{value("source", "sum_total", ""), value("source", "Orders", Divide)}}
	d := Definition{
		Source: source, Formulas: []Formula{average},
		Columns:    []Column{{Field: field("source", "month")}, {Field: Field{Formula: "average"}}, {Field: field("source", "Orders")}},
		Filters:    []Filter{{Field: field("source", "Orders"), Operator: Greater, Parameter: "states"}},
		Parameters: []Parameter{{Name: "states", Type: ParameterNumber}}, // The same name means something else here.
	}
	query := mustCompile(t, shop(), d)
	equal(t, "SQL", query.SQL(), `SELECT
  month,
  sum_total / NULLIF("Orders", 0) AS average,
  "Orders"
FROM (
    SELECT
      customer_id,
      date_trunc('month', created_at) AS month,
      sum(total) AS sum_total,
      count(*) AS "Orders"
    FROM shop.orders
    WHERE state = ANY ('{"new","paid"}')
      AND created_at >= '2026-01-01' AND created_at < '2026-02-01'
      AND gift = true
    GROUP BY 1, 2
) AS source
WHERE "Orders" > {{states}}`)
	statement, err := query.Bind(map[string]string{"states": "2"})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "values", statement.Values, []string{`{"new","paid"}`, "2026-01-01", "2026-02-01", "true", "2"})
	equal(t, "headings", Headings(d), []Heading{{"month", "", Month}, {"average", "", ""}, {"Orders", "", ""}})
	equal(t, "periods", d.UsesPeriods(), []string{"2026-01-01..2026-01-31"})

	// A question on that one. Whatever was a key is one here too.
	next := Definition{Source: Source{Alias: "again", QuestionID: "q2", Nested: &Nested{Name: "Averages", Definition: d, Values: map[string][]string{"states": {"5"}}}},
		Columns: []Column{{Field: field("again", "average"), Aggregate: Maximum}}, RowLimit: 3}
	if sql := mustCompile(t, shop(), next).SQL(); strings.Count(sql, "FROM (\n") != 2 || !strings.Contains(sql, `    WHERE "Orders" > '5'`+"\n) AS again\nLIMIT 3") {
		t.Errorf("a question on it:\n%s", sql)
	}
}

func TestResultAsTable(t *testing.T) {
	t.Parallel()
	d := Definition{Source: reading(byCustomer, nil), Columns: []Column{{Aggregate: Count}}}
	c, table, types := WithSource(shop(), d)
	var columns []string
	for _, column := range table.Columns {
		columns = append(columns, column.Name+" "+column.Type+" "+string(types[column.TypeOID].Category))
	}
	equal(t, "columns", columns, []string{"customer_id integer number", "month timestamp with time zone timestamp", "sum_total numeric number", "Orders bigint number"})
	equal(t, "keys", table.Unique, [][]string{{"customer_id", "month"}})
	suggestions := SuggestJoins(c, d)
	if len(suggestions) != 1 || suggestions[0].Join.Table != "customers" || suggestions[0].Join.LeftAlias != "source" || suggestions[0].MultipliesRows {
		t.Errorf("suggestions = %+v", suggestions)
	}
	d.Joins = []Join{suggestions[0].Join}
	for _, suggestion := range SuggestJoins(c, d) {
		if suggestion.Join.Schema == "" {
			t.Errorf("the question is suggested as a table: %+v", suggestion)
		}
	}
	itself := d
	itself.Joins = []Join{{JoinInner, "source", "again", "", "q1", []string{"customer_id"}, []string{"customer_id"}, ""}}
	if _, err := Compile(shop(), itself); err == nil {
		t.Error("a question was joined")
	}
	d.Columns = []Column{{Field: field("customers", "country")}, {Field: field("source", "sum_total"), Aggregate: Sum}, {Field: field("customers", "credit"), Aggregate: Sum}}
	query := mustCompile(t, shop(), d)
	equal(t, "warnings", len(query.Warnings), 1) // Only the credit of a customer is there for each month.
	if !strings.Contains(query.SQL(), "\n) AS source\nLEFT JOIN shop.customers ON source.customer_id = customers.id\n") {
		t.Errorf("SQL:\n%s", query.SQL())
	}
	if before := len(shop().Schemas); len(c.Schemas) != before+1 {
		t.Errorf("%d schemas", len(c.Schemas))
	}
}

// Without groups there is one row, also if nothing matches. Then only counts have a value.
func TestResultOfNoRows(t *testing.T) {
	t.Parallel()
	total := field("orders", "total")
	columns := []Column{{Field: total, Aggregate: Sum}, {Field: total, Aggregate: Average}, {Field: total, Aggregate: Minimum}, {Field: total, Aggregate: Maximum},
		{Aggregate: Count, Label: "rows"}, {Field: total, Aggregate: CountDistinct}}
	nullable := func(columns []Column) []bool {
		_, table, _ := WithSource(shop(), Definition{Source: reading(Definition{Source: orders, Columns: columns}, nil)})
		var all []bool
		for _, column := range table.Columns {
			all = append(all, column.Nullable)
		}
		return all
	}
	equal(t, "without groups", nullable(columns), []bool{true, true, true, true, false, false})
	equal(t, "with a group", nullable(append([]Column{{Field: field("orders", "id")}}, columns...)), []bool{false, false, false, false, false, false, false})

	sum := value("source", "sum_total", "")
	sum.EmptyAsZero = true
	sql := mustCompile(t, shop(), Definition{Source: reading(Definition{Source: orders, Columns: columns}, nil),
		Formulas: []Formula{{"f", []FormulaOperand{sum, constant("1", Plus)}}}, Columns: []Column{{Field: Field{Formula: "f"}}}}).SQL()
	if !strings.HasPrefix(sql, "SELECT\n  COALESCE(sum_total, 0) + 1 AS f\n") {
		t.Errorf("SQL:\n%s", sql)
	}
}

// A limit cuts what is read, however far below it is.
func TestLimitsBelow(t *testing.T) {
	t.Parallel()
	on := func(name string, d Definition) Source {
		return Source{Alias: "source", QuestionID: name, Nested: &Nested{Name: name, Definition: d}}
	}
	id := []Column{{Field: field("source", "id")}}
	first := Definition{Source: orders, Columns: []Column{{Field: field("orders", "id")}}, RowLimit: 10}
	second := Definition{Source: on("First", first), Columns: id}
	third := Definition{Source: on("Second", second), Columns: id, RowLimit: 5}
	query := mustCompile(t, shop(), Definition{Source: on("Third", third), Columns: id})
	equal(t, "warnings", query.Warnings, []Warning{
		{"source", "Third returns at most 5 rows, and only those are read here. Change its limit to read all."},
		{"source", "First returns at most 10 rows, and only those are read by Second. Change its limit to read all."},
	})
}

func TestSourceProblems(t *testing.T) {
	t.Parallel()
	limited := byCustomer
	limited.RowLimit = 10
	broken := byCustomer
	broken.Columns = []Column{{Field: field("orders", "gone")}}
	compile := func(source Source, column string) (*Query, error) {
		return Compile(shop(), Definition{Source: source, Columns: []Column{{Field: field("source", column)}}})
	}
	query, err := compile(reading(limited, nil), "month")
	if err != nil || len(query.Warnings) != 1 || query.Warnings[0].Part != "source" || !strings.Contains(query.SQL(), "    ORDER BY sum_total DESC\n    LIMIT 10\n)") {
		t.Errorf("with a limit: %+v, %v", query, err)
	}
	for name, test := range map[string]struct {
		source  Source
		want    string
		missing bool
	}{
		"hidden":  {Source{Alias: "source", QuestionID: "q1"}, "The question that is read here does not exist, or you cannot see it.", false},
		"gone":    {Source{Alias: "source"}, "The question that is read here does not exist, or you cannot see it.", false},
		"both":    {Source{Alias: "source", QuestionID: "q1", Schema: "shop", Table: "orders"}, "The question cannot be combined with a table.", false},
		"useless": {Source{Alias: "source", QuestionID: "q1", Nested: &Nested{Name: "X", Problem: "is written in SQL"}}, `The question "X" is written in SQL.`, false},
		"broken":  {reading(broken, nil), `The question "By customer" does not work any more. The column "orders.gone" does not exist, or the connection cannot read it.`, true},
		"values":  {reading(byCustomer, map[string][]string{"after": {"x"}}), `The question "By customer" does not work any more. The parameter "after" must be a number`, false},
	} {
		_, err := compile(test.source, "month")
		problems, ok := err.(Errors) //nolint:errorlint // Compile promises this type.
		if !ok || len(problems) != 1 || !strings.HasPrefix(problems.Explain(), test.want) || problems.Missing() != test.missing {
			t.Errorf("%s: %v, want %q", name, err, test.want)
		}
	}
	if _, err := compile(reading(byCustomer, nil), "total"); err == nil || !strings.Contains(err.Error(), "columns[0].column") {
		t.Errorf("a column that the question does not return: %v", err)
	}
	// Nobody names the schema of questions by hand.
	forged := Definition{Source: Source{Alias: "t", Schema: "", Table: "q1"}, Columns: []Column{{Aggregate: Count}}}
	if _, err := Compile(shop(), forged); err == nil {
		t.Error("a table without a schema was accepted")
	}
}
