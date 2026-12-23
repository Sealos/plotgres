//go:build integration

package builder

import (
	"math/big"
	"slices"
	"testing"
)

// TestFormulas has what people get from numbers of each type, by hand.
func TestFormulas(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE DOMAIN amount AS integer;
		CREATE TABLE n (id integer, small smallint, whole integer, large bigint, exact numeric(10,2), little real, float double precision,
			custom amount, doc jsonb, name text);
		INSERT INTO n VALUES
			(1, 7, 2, 9223372036854775807, 1.50, 0.5, 0.25, 3, '{"n": 4}', 'a'),
			(2, 32767, 2147483647, 2, 0.00, 0, 0, 0, '{"n": 0}', 'b'),
			(3, NULL, 5, NULL, NULL, NULL, NULL, NULL, '{}', 'c');`)
	column := func(name string, operator Arithmetic) FormulaOperand { return value("n", name, operator) }
	inside := FormulaOperand{Operator: Times, Field: Field{Alias: "n", Column: "doc", JSONPath: []string{"n"}, JSONType: JSONNumber}}
	orZero := column("exact", Plus)
	orZero.EmptyAsZero = true
	for name, test := range map[string]struct {
		operands []FormulaOperand
		want     string
	}{
		"whole numbers do not overflow":     {[]FormulaOperand{column("small", ""), column("whole", Times)}, "14, 70366596661249, NULL"},
		"also the largest":                  {[]FormulaOperand{column("large", ""), column("large", Plus)}, "18446744073709551614, 4, NULL"},
		"dividing keeps the rest":           {[]FormulaOperand{column("small", ""), column("whole", Divide)}, "3.5000000000000000, 0.000015258323408317902781, NULL"},
		"dividing by zero is empty":         {[]FormulaOperand{column("whole", ""), column("exact", Divide)}, "1.3333333333333333, NULL, NULL"},
		"also with floating point numbers":  {[]FormulaOperand{column("whole", ""), column("float", Divide)}, "8, NULL, NULL"},
		"a real is taken as it is":          {[]FormulaOperand{column("little", ""), column("little", Times)}, "0.25, 0, NULL"},
		"a domain":                          {[]FormulaOperand{column("custom", ""), column("custom", Times)}, "9, 0, NULL"},
		"a value in JSON":                   {[]FormulaOperand{column("whole", ""), inside}, "8, 0, NULL"},
		"a missing value as zero":           {[]FormulaOperand{column("whole", ""), orZero}, "3.50, 2147483647.00, 5"},
		"from the left to the right":        {[]FormulaOperand{constant("2", ""), constant("3", Plus), constant("4", Times)}, "20, 20, 20"},
		"a negative number after minus":     {[]FormulaOperand{column("whole", ""), constant("-1", Minus)}, "3, 2147483648, 6"},
		"a number divided by whole numbers": {[]FormulaOperand{constant("1", ""), column("custom", Divide)}, "0.33333333333333333333, NULL, NULL"},
	} {
		d := Definition{
			Source: Source{Alias: "n", Schema: "public", Table: "n"}, Formulas: []Formula{{"result", test.operands}},
			Columns: []Column{{Field: field("n", "id")}, {Field: Field{Formula: "result"}}}, Sorts: []Sort{{}},
		}
		var results [][]string
		for _, row := range answer(t, conn, c, d, nil) {
			results = append(results, row[1:])
		}
		equal(t, name, flat(results), test.want)
	}
}

// TestFormulasInQuestions uses one everywhere where a column can be, compared with a calculation in Go.
func TestFormulasInQuestions(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE TABLE lines (day date, kind text, price numeric(10,2), quantity integer);
		INSERT INTO lines SELECT '2026-01-01'::date + n % 90, 'k' || n % 3, (n % 7) * 1.25, nullif(n % 5, 4) FROM generate_series(1, 400) n;`)
	revenue := Field{Formula: "revenue"}
	d := Definition{
		Source:   Source{Alias: "lines", Schema: "public", Table: "lines"},
		Formulas: []Formula{{"revenue", []FormulaOperand{value("lines", "price", ""), value("lines", "quantity", Times), constant("2", Times)}}},
		Columns: []Column{
			{Field: field("lines", "kind")}, {Field: field("lines", "day"), TimeBucket: Month}, {Field: revenue, Aggregate: Sum},
			{Field: revenue, Aggregate: Sum, WindowFunction: Change}, {Field: revenue, Aggregate: CountDistinct},
		},
		Filters: []Filter{{Field: revenue, Operator: GreaterOrEqual, Parameter: "least"}},
		Sorts:   []Sort{{Column: 0}, {Column: 1}}, Parameters: []Parameter{{Name: "least", Type: ParameterNumber}},
	}
	sums := map[string]*big.Rat{}
	for n := 1; n <= 400; n++ {
		if n%5 == 4 || int64(n%7)*125*int64(n%5)*2 < 500 {
			continue
		}
		month := []string{"01", "02", "03"}[map[bool]int{true: 1}[n%90 >= 31]+map[bool]int{true: 1}[n%90 >= 59]]
		key := "k" + itoa(n%3) + " 2026-" + month + "-01"
		if sums[key] == nil {
			sums[key] = new(big.Rat)
		}
		sums[key].Add(sums[key], big.NewRat(int64(n%7)*125*int64(n%5)*2, 100))
	}
	for _, fills := range []bool{false, true} {
		d.FillPeriods = fills
		rows := answer(t, conn, c, d, map[string]string{"least": "5"})
		equal(t, "groups", len(rows), len(sums))
		for _, row := range rows {
			if want := sums[row[0]+" "+row[1]]; want == nil || !near(t, row[2], want) {
				t.Errorf("row %q, want the sum %v", row, want)
			}
		}
	}
	// Each value of a formula is a group, and what it has as a fixed number can be repeated by a window.
	d.FillPeriods = false
	d.Columns = []Column{{Field: revenue}, {Aggregate: Count}, {Field: field("lines", "day"), TimeBucket: Month}, {Aggregate: Count, WindowFunction: Change}}
	answer(t, conn, c, d, map[string]string{"least": "5"})
}

// TestFilterGroupsAgainstModel tries every way to join and group three conditions.
func TestFilterGroupsAgainstModel(t *testing.T) {
	t.Parallel()
	conn, c := database(t, "CREATE TABLE b (id integer, x integer, y integer, z integer); INSERT INTO b SELECT n, n & 1, n >> 1 & 1, n >> 2 & 1 FROM generate_series(0, 7) n;")
	names := []string{"x", "y", "z"}
	for _, matchAny := range []bool{false, true} {
		for groups := range 27 {
			group := []int{groups % 3, groups / 3 % 3, groups / 9}
			d := Definition{Source: Source{Alias: "b", Schema: "public", Table: "b"}, Columns: []Column{{Field: field("b", "id")}}, Sorts: []Sort{{}}, MatchAny: matchAny}
			for i, name := range names {
				d.Filters = append(d.Filters, Filter{Field: field("b", name), Operator: Equals, Operands: []string{"1"}, Group: group[i]})
			}
			want := [][]string{}
			for id := range 8 {
				together := map[int][]bool{}
				for i := range names {
					key := group[i]
					if key == 0 {
						key = -1 - i
					}
					together[key] = append(together[key], id>>i&1 == 1)
				}
				var each []bool
				for _, members := range together {
					each = append(each, matches(members, !matchAny))
				}
				if matches(each, matchAny) {
					want = append(want, []string{itoa(id)})
				}
			}
			equal(t, "rows of "+mustCompile(t, c, d).SQL(), answer(t, conn, c, d, nil), want)
		}
	}
}

func matches(all []bool, oneIsEnough bool) bool {
	if oneIsEnough {
		return slices.Contains(all, true)
	}
	return !slices.Contains(all, false)
}
