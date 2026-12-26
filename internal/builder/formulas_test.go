package builder

import (
	"strings"
	"testing"
)

func constant(value string, operator Arithmetic) FormulaOperand {
	return FormulaOperand{Operator: operator, Number: value}
}

func value(alias, column string, operator Arithmetic) FormulaOperand {
	return FormulaOperand{Operator: operator, Field: Field{Alias: alias, Column: column}}
}

func formula(name string, operator Arithmetic) FormulaOperand {
	return FormulaOperand{Operator: operator, Field: Field{Formula: name}}
}

func TestFormulaSQL(t *testing.T) {
	t.Parallel()
	rest := Formula{"rest", []FormulaOperand{constant("1", ""), value("i", "price", Minus)}}
	credit := value("c", "credit", Plus)
	credit.EmptyAsZero = true
	empty := value("i", "price", Plus)
	empty.EmptyAsZero = true
	for name, test := range map[string]struct {
		formulas []Formula
		want     string
	}{
		"with a numeric":             {[]Formula{{"f", []FormulaOperand{value("i", "price", ""), value("i", "quantity", Times)}}}, "i.price * i.quantity"},
		"whole numbers":              {[]Formula{{"f", []FormulaOperand{value("i", "quantity", ""), value("i", "line", Times)}}}, "i.quantity::numeric * i.line"},
		"dividing":                   {[]Formula{{"f", []FormulaOperand{value("i", "quantity", ""), value("i", "line", Divide)}}}, "i.quantity::numeric / NULLIF(i.line, 0)"},
		"dividing by a number":       {[]Formula{{"f", []FormulaOperand{value("i", "quantity", ""), constant("3", Divide)}}}, "i.quantity::numeric / 3"},
		"a number first":             {[]Formula{{"f", []FormulaOperand{constant("1", ""), value("i", "quantity", Divide)}}}, "1 / NULLIF(i.quantity, 0)::numeric"},
		"only numbers":               {[]Formula{{"f", []FormulaOperand{constant("1", ""), constant("2", Divide)}}}, "1::numeric / 2"},
		"negative":                   {[]Formula{{"f", []FormulaOperand{value("i", "price", ""), constant("-1.5", Minus)}}}, "i.price - (-1.5)"},
		"from the left to the right": {[]Formula{{"f", []FormulaOperand{constant("2", ""), value("i", "price", Plus), constant("4", Times), constant("1", Minus)}}}, "(2 + i.price) * 4 - 1"},
		"a formula inside":           {[]Formula{rest, {"f", []FormulaOperand{value("i", "price", ""), formula("rest", Times)}}}, "i.price * (1 - i.price)"},
		"a formula after minus":      {[]Formula{rest, {"f", []FormulaOperand{constant("3", ""), formula("rest", Minus)}}}, "3 - (1 - i.price)"},
		"dividing by a formula":      {[]Formula{rest, {"f", []FormulaOperand{constant("3", ""), formula("rest", Divide)}}}, "3 / NULLIF(1 - i.price, 0)"},
		"empty as zero":              {[]Formula{{"f", []FormulaOperand{constant("3", ""), credit}}}, "3 + COALESCE(c.credit, 0)"},
		"that is never empty":        {[]Formula{{"f", []FormulaOperand{constant("3", ""), empty}}}, "3 + i.price"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := Definition{
				Source: Source{Alias: "i", Schema: "shop", Table: "items"}, Formulas: test.formulas, Columns: []Column{{Field: Field{Formula: "f"}}},
				Joins: []Join{
					{JoinInner, "i", "o", "shop", "orders", []string{"order_id"}, []string{"id"}, ""},
					{JoinLeft, "o", "c", "shop", "customers", []string{"customer_id"}, []string{"id"}, ""},
				},
			}
			query := mustCompile(t, shop(), d)
			got, _, _ := strings.Cut(strings.TrimPrefix(query.SQL(), "SELECT\n  "), " AS f\n")
			equal(t, "sql", got, test.want)
			equal(t, "columns", query.Columns, []string{"f"})
		})
	}
}

func TestFormulasAreUsedLikeColumns(t *testing.T) {
	t.Parallel()
	revenue := Field{Formula: "revenue"}
	d := Definition{
		Source:   Source{Alias: "items", Schema: "shop", Table: "items"},
		Formulas: []Formula{{"revenue", []FormulaOperand{value("items", "price", ""), value("items", "quantity", Times)}}},
		Columns:  []Column{{Field: field("items", "line")}, {Field: revenue, Aggregate: Sum}, {Field: revenue, Aggregate: Sum, WindowFunction: PercentOfTotal, Label: "share"}},
		Filters:  []Filter{{Field: revenue, Operator: Greater, Operands: []string{"10"}}, {Field: revenue, Operator: LessOrEqual, Parameter: "most"}},
		Sorts:    []Sort{{Column: 1, Descending: true}}, Parameters: []Parameter{{Name: "most", Type: ParameterNumber}},
	}
	query := mustCompile(t, shop(), d)
	equal(t, "sql", query.SQL(), `SELECT
  line,
  sum(price * quantity) AS sum_revenue,
  100.0 * sum(price * quantity) / NULLIF(sum(sum(price * quantity)) OVER (), 0) AS share
FROM shop.items
WHERE price * quantity > 10
  AND price * quantity <= {{most}}
GROUP BY 1
ORDER BY sum_revenue DESC`)
	headings := Headings(d)
	equal(t, "heading", headings[1], Heading{Name: "sum_revenue", Title: "Sum of revenue"})
}

func TestFormulaProblems(t *testing.T) {
	t.Parallel()
	price, other := value("items", "price", ""), value("items", "quantity", Times)
	twice := func(name, before string) Formula {
		all := []FormulaOperand{formula(before, "")}
		for range maxFormulaOperands - 1 {
			all = append(all, formula(before, Times))
		}
		return Formula{name, all}
	}
	for name, test := range map[string]struct {
		formulas []Formula
		want     string
	}{
		"one value":         {[]Formula{{"f", []FormulaOperand{price}}}, "Formula 1: The formula must have at least two entries."},
		"no name":           {[]Formula{{"", []FormulaOperand{price, other}}}, "Formula 1: The name is required."},
		"a name twice":      {[]Formula{{"f", []FormulaOperand{price, other}}, {"f", []FormulaOperand{price, other}}}, "Formula 2: The name is already used."},
		"no operator":       {[]Formula{{"f", []FormulaOperand{price, price}}}, "Formula 1: The operator must be plus, minus, times or divide."},
		"an operator first": {[]Formula{{"f", []FormulaOperand{other, other}}}, "Formula 1: The operator must be empty for the first value."},
		"by zero":           {[]Formula{{"f", []FormulaOperand{price, constant("-0.00", Divide)}}}, "Formula 1: The number must not be zero, because nothing can be divided by it."},
		"SQL":               {[]Formula{{"f", []FormulaOperand{price, constant("1); DROP TABLE x; --", Times)}}}, "Formula 1: The number must be a number, such as 12.5."},
		"a type":            {[]Formula{{"f", []FormulaOperand{price, {Operator: Times, Number: "1", Field: Field{JSONType: JSONNumber}}}}}, "Formula 1: The number cannot be combined with a column."},
		"an exponent":       {[]Formula{{"f", []FormulaOperand{price, constant("1e9", Times)}}}, "Formula 1: The number must be a number, such as 12.5."},
		"a line break":      {[]Formula{{"f", []FormulaOperand{price, constant("1\n", Times)}}}, "Formula 1: The number must be a number, such as 12.5."},
		"a missing column":  {[]Formula{{"f", []FormulaOperand{price, value("items", "gone", Times)}}}, `The column "items.gone" does not exist, or the connection cannot read it.`},
		"itself":            {[]Formula{{"f", []FormulaOperand{price, formula("f", Times)}}}, "Formula 1: The formula must be a formula before this one."},
		"a later one":       {[]Formula{{"f", []FormulaOperand{price, formula("g", Times)}}, {"g", []FormulaOperand{price, other}}}, "Formula 1: The formula must be a formula before this one."},
		"too long": {[]Formula{{"a", []FormulaOperand{price, other}}, twice("b", "a"), twice("c", "b"), twice("f", "c")},
			"Formula 3: The formula is too long, with the formulas in it."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := Definition{Source: Source{Alias: "items", Schema: "shop", Table: "items"}, Formulas: test.formulas, Columns: []Column{{Field: Field{Formula: "f"}}}}
			_, err := Compile(shop(), d)
			problems, ok := err.(Errors) //nolint:errorlint // Compile promises this type.
			if !ok || !strings.HasPrefix(problems.Explain(), test.want) {
				t.Errorf("got %v, want %q", err, test.want)
			}
		})
	}
	text := Definition{Source: Source{Alias: "customers", Schema: "shop", Table: "customers"}, Columns: []Column{{Field: Field{Formula: "f"}}},
		Formulas: []Formula{{"f", []FormulaOperand{constant("1", ""), value("customers", "name", Plus)}}}}
	if _, err := Compile(shop(), text); err == nil || !strings.Contains(err.Error(), "is not a number") {
		t.Errorf("a text: %v", err)
	}
}

// TestFormulaOverTables counts a pair of rows once, however many of one there are for the other.
func TestFormulaOverTables(t *testing.T) {
	t.Parallel()
	d := Definition{
		Source: orders, Joins: []Join{withItems},
		Formulas: []Formula{{"f", []FormulaOperand{value("orders", "total", ""), value("items", "quantity", Times)}}},
		Columns:  []Column{{Field: Field{Formula: "f"}, Aggregate: Sum}},
	}
	equal(t, "warnings", len(mustCompile(t, shop(), d).Warnings), 0)
	d.Formulas[0].Operands[1] = value("orders", "id", Times)
	equal(t, "warnings of one table", len(mustCompile(t, shop(), d).Warnings), 1)

	total, price, quantity, credit := value("orders", "total", ""), value("items", "price", ""), value("items", "quantity", ""), value("customers", "credit", "")
	then := func(operator Arithmetic, o FormulaOperand) FormulaOperand { o.Operator = operator; return o }
	inner := func(operands ...FormulaOperand) []Formula {
		return []Formula{{"inner", operands}}
	}
	for name, test := range map[string]struct {
		before   []Formula
		operands []FormulaOperand
		by       string // Whose rows repeat those of orders.
	}{
		"plus":                          {nil, []FormulaOperand{total, then(Plus, price)}, "items"},
		"minus":                         {nil, []FormulaOperand{price, then(Minus, total)}, "items"},
		"plus, then times a number":     {nil, []FormulaOperand{total, then(Plus, price), constant("2", Times)}, "items"},
		"plus, then times the many":     {nil, []FormulaOperand{total, then(Plus, price), then(Times, quantity)}, ""},
		"a product and one of its own":  {inner(price, then(Times, quantity)), []FormulaOperand{total, {Operator: Plus, Field: Field{Formula: "inner"}}}, "items"},
		"times a sum":                   {inner(price, then(Plus, quantity)), []FormulaOperand{total, formula("inner", Times)}, ""},
		"times one without a number":    {inner(constant("1", ""), then(Minus, price)), []FormulaOperand{total, formula("inner", Times)}, ""},
		"divided by a sum":              {inner(total, then(Plus, price)), []FormulaOperand{total, formula("inner", Divide)}, ""},
		"plus a number":                 {nil, []FormulaOperand{price, constant("2", Plus)}, ""},
		"a table between, which is one": {nil, []FormulaOperand{price, then(Times, credit)}, ""},
	} {
		d.Joins = []Join{withItems, withCustomer}
		d.Formulas = append(test.before, Formula{"f", test.operands})
		for _, aggregate := range []Aggregate{Sum, Average} {
			d.Columns[0].Aggregate = aggregate
			warnings := mustCompile(t, shop(), d).Warnings
			if test.by == "" {
				equal(t, name, len(warnings), 0)
			} else if len(warnings) != 1 || !strings.HasPrefix(warnings[0].Message, "Rows of orders can count more than once, because several rows of "+test.by) {
				t.Errorf("%s: warnings = %v", name, warnings)
			}
		}
		// It is there once for each pair of rows, whatever it is made of.
		d.Columns[0].Aggregate = Count
		equal(t, name+", counted", len(mustCompile(t, shop(), d).Warnings), 0)
	}
}

func TestFilterGroups(t *testing.T) {
	t.Parallel()
	filter := func(group int, column string, operator Operator, operands ...string) Filter {
		return Filter{Field: field("orders", column), Operator: operator, Operands: operands, Group: group}
	}
	paid, large, gift := filter(0, "state", Equals, "paid"), filter(1, "total", Between, "5", "9"), filter(1, "gift", NotEquals, "true")
	asked := Filter{Field: field("orders", "id"), Operator: Equals, Parameter: "id", Group: 1}
	period := filter(0, "due", InPeriod, "2026-01-01..2026-01-31")
	for name, test := range map[string]struct {
		filters  []Filter
		matchAny bool
		values   map[string]string
		want     string
	}{
		"all":                     {[]Filter{paid, large, gift}, false, nil, "state = $1\n  AND ((total BETWEEN $2 AND $3) OR gift IS DISTINCT FROM $4)"},
		"any":                     {[]Filter{paid, large, gift}, true, nil, "state = $1\n   OR (total BETWEEN $2 AND $3 AND gift IS DISTINCT FROM $4)"},
		"any without groups":      {[]Filter{period, paid}, true, nil, "(due::date >= $1 AND due::date < $2)\n   OR state = $3"},
		"apart":                   {[]Filter{gift, paid, large}, false, nil, "(gift IS DISTINCT FROM $1 OR (total BETWEEN $2 AND $3))\n  AND state = $4"},
		"a value that is missing": {[]Filter{asked, gift, paid}, false, nil, "gift IS DISTINCT FROM $1\n  AND state = $2"},
		"a value that is there":   {[]Filter{asked, gift, paid}, false, map[string]string{"id": "3"}, "(id = $1 OR gift IS DISTINCT FROM $2)\n  AND state = $3"},
		"a group without a value": {[]Filter{asked, paid}, true, nil, "state = $1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := Definition{Source: orders, Columns: []Column{{Aggregate: Count}}, Filters: test.filters, MatchAny: test.matchAny,
				Parameters: []Parameter{{Name: "id", Type: ParameterNumber}}}
			statement, err := mustCompile(t, shop(), d).Bind(test.values)
			if err != nil {
				t.Fatal(err)
			}
			_, got, _ := strings.Cut(statement.SQL, "\nWHERE ")
			equal(t, "conditions", got, test.want)
		})
	}
	wrong := paid
	wrong.Group = -1
	if _, err := Compile(shop(), Definition{Source: orders, Columns: []Column{{Aggregate: Count}}, Filters: []Filter{wrong}}); err == nil {
		t.Error("a negative group was accepted")
	}
}
