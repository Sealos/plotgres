package parameters

import (
	"slices"
	"strings"
	"testing"
)

// flat returns the first form of each way, also of those that are only tried if another one is refused.
func flat(ways []Way) (all []string) {
	for _, w := range ways {
		all = append(all, strings.Join(strings.Fields(w.SQL[0]), " "))
		for _, sql := range flat(w.Otherwise) {
			all = append(all, "or "+sql)
		}
	}
	return all
}

func TestWays(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, sql string
		want      []string
	}{
		{"no part", "SELECT {{a}}", []string{"SELECT $1"}},
		{"conditions at once", "SELECT 1 FROM t WHERE true [[ AND a = {{a}} ]] [[ OR b IN (SELECT b FROM u WHERE c = {{b}}) ]]", []string{
			"SELECT 1 FROM t WHERE true AND a = $1 OR b IN (SELECT b FROM u WHERE c = $2)",
			"or SELECT 1 FROM t WHERE true", "or SELECT 1 FROM t WHERE true AND a = $1", "or SELECT 1 FROM t WHERE true OR b IN (SELECT b FROM u WHERE c = $1)",
		}},
		{"a table that a part hides", "WITH [[ secret AS (SELECT {{a}}), ]] b AS (SELECT 1) SELECT * FROM secret, b", []string{
			"WITH secret AS (SELECT $1), b AS (SELECT 1) SELECT * FROM secret, b", "WITH b AS (SELECT 1) SELECT * FROM secret, b",
		}},
		{"parts that exclude each other", "SELECT 1 FROM t [[ WHERE a = {{a}} ]] [[ WHERE b = {{b}} ]]", []string{
			"SELECT 1 FROM t WHERE a = $1 WHERE b = $2", "SELECT 1 FROM t WHERE b = $1", "SELECT 1 FROM t WHERE a = $1", "SELECT 1 FROM t",
		}},
		{"parts of one parameter are there together", "SELECT 1 FROM t [[ JOIN u ON u.a = {{a}} ]] WHERE true [[ AND u.b = {{a}} ]]", []string{
			"SELECT 1 FROM t JOIN u ON u.a = $1 WHERE true AND u.b = $2", "SELECT 1 FROM t WHERE true",
		}},
		{"values of two conditions bring a third part", "SELECT 1 [[ , {{a}}, {{b}} FROM t ]] WHERE true [[ AND 1 = {{a}} ]] [[ AND 2 = {{b}} ]]", []string{
			"SELECT 1 , $1, $2 FROM t WHERE true AND 1 = $3 AND 2 = $4", "SELECT 1 WHERE true", "SELECT 1 WHERE true AND 1 = $1", "SELECT 1 WHERE true AND 2 = $1",
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			template, err := Parse(test.sql)
			if err != nil {
				t.Fatal(err)
			}
			ways := template.Ways()
			if got := flat(ways.All); !slices.Equal(got, test.want) || ways.Incomplete {
				t.Errorf("the ways are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(test.want, "\n"))
			}
		})
	}
}

func TestWaysHaveBothNumberings(t *testing.T) {
	t.Parallel()
	template, _ := Parse("SELECT date_trunc({{unit}}, day) FROM t [[ WHERE x = {{x}} ]] GROUP BY date_trunc({{unit}}, day)")
	for _, w := range template.Ways().All {
		if len(w.SQL) != 2 || !strings.Contains(w.SQL[1], "GROUP BY date_trunc($1, day)") {
			t.Errorf("the forms are %q", w.SQL)
		}
	}
}

func TestConditions(t *testing.T) {
	t.Parallel()
	for part, want := range map[string]bool{
		"AND a = {{a}}": true, "or a = {{a}} -- from\n": true, "AND a IN (SELECT a FROM t ORDER BY 1 LIMIT {{a}})": true, `AND "from" = {{a}}`: true, "AND 'x, y' = {{a}}": true, "AND a BETWEEN {{a}} AND 2": true,
		"AND a <= {{period.end}}": true, "AND a = {{from}} OR a = {{ limit }}": true, "AND a = {{order}}": true, "AND a = {{on}}": true, "AND a = {{between}} AND b": true,
		"AND a IS DISTINCT FROM {{a}}": true, "AND a is /* x */ not distinct\n from {{a}}": true,
		"AND a IS DISTINCT FROM {{a}} FROM u": false, "AND {{a}} FROM u": false, "AND {{a}} DISTINCT FROM u": false, `AND {{a}} "is" DISTINCT FROM u`: false, "AND {{a}} IS DISTINCT": false, "AND {{a}} IS": false, "AND {{a}} IS NOT": false, "AND {{a}} = u.": false, "AND {{a}} = 1.5": true,
		"{{and}} = 1": false, "AND {{end}} END": false,
		"a = {{a}}": false, "AND a = {{a}} UNION SELECT 1": false, "AND a = {{a}}) x, (SELECT 1": false, "AND a = {{a}}, b": false,
		"AND {{a}} GROUP BY 1": false, "{{a}} AND": false, "AND a BETWEEN {{a}}": false, "WHERE {{a}}": false,
	} {
		template, err := Parse("SELECT 1 FROM t WHERE b [[ " + part + " ]]")
		if err != nil {
			t.Fatalf("%s: %v", part, err)
		}
		if got := template.conditions()[0]; got != want {
			t.Errorf("%s: %v", part, got)
		}
	}
	template, _ := Parse("SELECT 1 WHERE b BETWEEN 1 [[ AND {{a}} ]] AND 3 [[ AND c = {{c}} ]]")
	if got := template.conditions(); got[0] || !got[1] {
		t.Errorf("after BETWEEN: %v", got)
	}
	template, _ = Parse("SELECT {{between}} WHERE b [[ AND c = {{c}} ]]")
	if got := template.conditions(); !got[0] {
		t.Error("a parameter called between counts as the word")
	}
}

func TestManyParts(t *testing.T) {
	t.Parallel()
	free, conditions := "SELECT 1", "SELECT 1 WHERE true"
	for _, name := range strings.Split("abcdefgh", "") {
		free += " [[ , {{" + name + "}} ]]"
		conditions += " [[ AND x = {{" + name + "}} ]]"
	}
	template, _ := Parse(free)
	if ways := template.Ways(); !ways.Incomplete || len(ways.All) != 18 || ways.Parts != 8 {
		t.Errorf("%d ways, incomplete: %v", len(ways.All), ways.Incomplete)
	}
	template, _ = Parse(conditions)
	if ways := template.Ways(); ways.Incomplete || len(ways.All) != 1 || len(ways.All[0].Otherwise) != 9 {
		t.Errorf("%d ways, incomplete: %v", len(ways.All), ways.Incomplete)
	}
}
