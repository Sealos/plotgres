//go:build integration

package builder

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// boxByHand calculates a row of the result from the numbers of a group.
func boxByHand(numbers []float64) []string {
	slices.Sort(numbers)
	quartile := func(p float64) float64 {
		at := p * float64(len(numbers)-1)
		below, above := numbers[int(math.Floor(at))], numbers[int(math.Ceil(at))]
		return below + (above-below)*(at-math.Floor(at))
	}
	q1, median, q3 := quartile(0.25), quartile(0.5), quartile(0.75)
	low, high, outside := q1, q3, []float64{}
	for _, n := range numbers {
		if n < q1-1.5*(q3-q1) || n > q3+1.5*(q3-q1) {
			outside = append(outside, n)
		} else {
			low, high = min(low, n), max(high, n)
		}
	}
	write := func(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }
	kept := slices.Clone(outside)
	slices.SortStableFunc(kept, func(a, b float64) int {
		return int(math.Copysign(1, max(q1-b, b-q3)-max(q1-a, a-q3)))
	})
	kept = kept[:min(len(kept), maxOutliers)]
	slices.Sort(kept)
	texts := make([]string, len(kept))
	for i, n := range kept {
		texts[i] = write(n)
	}
	return []string{write(low), write(q1), write(median), write(q3), write(high), "{" + strings.Join(texts, ",") + "}", strconv.Itoa(len(outside)), strconv.Itoa(len(numbers))}
}

func TestRandomBoxes(t *testing.T) {
	t.Parallel()
	r, rounds := random(t, 150)
	conn, c := database(t, `CREATE TABLE sales (id integer PRIMARY KEY, shop text, day date, whole integer, exact numeric, tags text[])`)
	seenOutliers := 0
	for round := range rounds {
		exec(t, conn, "TRUNCATE sales")
		column := pick(r, []string{"whole", "exact"})
		by := pick(r, []string{"", "shop", "day", "tags"})
		groups, values := map[string][]float64{}, []string{}
		for id := range 1 + r.IntN(80) {
			n := r.IntN(40)
			if r.IntN(10) == 0 {
				n = r.IntN(2000) - 1000
			}
			// Quarters are exact in both.
			number, text := float64(n), strconv.Itoa(n)
			if column == "exact" {
				number /= 4
				text = strconv.FormatFloat(number, 'f', 2, 64)
			}
			shop, month, isIn := pick(r, []string{"a", "b", ""}), 1+r.IntN(3), r.IntN(4) > 0
			tags := pick(r, [][]string{{}, {"x"}, {"x", "y"}})
			set := "NULL"
			switch r.IntN(12) {
			case 0:
			case 1:
				if column == "exact" {
					set = pick(r, []string{"'NaN'", "'Infinity'", "'-Infinity'"})
				}
			default:
				set = text
			}
			if set == text && isIn {
				keys := map[string][]string{"": {""}, "shop": {shop}, "day": {fmt.Sprintf("2026-%02d-01", month)}, "tags": tags}[by]
				for _, key := range keys {
					groups[key] = append(groups[key], number)
				}
			}
			whole, exact := "NULL", "NULL"
			if column == "whole" {
				whole = set
			} else {
				exact = set
			}
			at := fmt.Sprintf("2026-%02d-%02d", month, 1+r.IntN(28))
			if !isIn {
				at = "2020-01-01"
			}
			values = append(values, fmt.Sprintf("(%d, nullif('%s', ''), '%s', %s, %s, '{%s}')", id, shop, at, whole, exact, strings.Join(tags, ",")))
		}
		exec(t, conn, "INSERT INTO sales VALUES "+strings.Join(values, ", "))
		d := Definition{Source: Source{Alias: "sales", Schema: "public", Table: "sales"}, Box: &Box{field("sales", column)},
			Filters:    []Filter{{Field: field("sales", "day"), Operator: Greater, Parameter: "after"}},
			Parameters: []Parameter{{Name: "after", Type: ParameterDate}}}
		switch by {
		case "":
		case "day":
			d.Columns = []Column{bucket("sales", "day", Month)}
		case "tags":
			d.Columns = []Column{{Field: field("sales", "tags"), EachElement: true}}
		default:
			d.Columns = []Column{group("sales", by)}
		}
		want := [][]string{}
		keys := []string{}
		for key := range groups {
			keys = append(keys, key)
		}
		slices.SortFunc(keys, func(a, b string) int { // The group without a value comes last.
			if (a == "") != (b == "") {
				return strings.Compare(b, a)
			}
			return strings.Compare(a, b)
		})
		for _, key := range keys {
			row := boxByHand(groups[key])
			if n, _ := strconv.Atoi(row[6]); n > 0 {
				seenOutliers++
			}
			if by != "" {
				if key == "" {
					key = "NULL"
				}
				row = append([]string{key}, row...)
			}
			want = append(want, row)
		}
		statement, err := mustCompile(t, c, d).Bind(map[string]string{"after": "2025-01-01"})
		if err != nil {
			t.Fatal(err)
		}
		got, err := run(t, conn, statement.SQL, statement.Values)
		if err != nil {
			t.Fatalf("round %d: %v\n%s", round, err, statement.SQL)
		}
		if !slices.EqualFunc(got, want, slices.Equal) {
			t.Fatalf("round %d by %q\n%s\ngot  %v\nwant %v", round, by, statement.SQL, got, want)
		}
	}
	if seenOutliers < rounds/10 {
		t.Errorf("only %d boxes had outliers", seenOutliers)
	}
}

func TestBoxesOfCitextAndManyOutliers(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE SCHEMA extensions; CREATE EXTENSION citext SCHEMA extensions;
		CREATE TABLE sales (id integer, shop extensions.citext, total double precision);
		INSERT INTO sales SELECT n, CASE WHEN n % 2 = 0 THEN 'Rome' ELSE 'ROME' END, 10 FROM generate_series(1, 2000) n;
		INSERT INTO sales SELECT 2000 + n, 'rome', 100 + n FROM generate_series(1, 150) n;
		INSERT INTO sales VALUES (3000, 'Bern', 0.1), (3001, 'Bern', 0.1), (3002, 'Bern', 0.1), (3003, 'Bern', 'NaN'), (3004, NULL, 7)`)
	d := Definition{Source: Source{Alias: "sales", Schema: "public", Table: "sales"}, Box: &Box{field("sales", "total")}, Columns: []Column{group("sales", "shop")}}
	rows := mustRun(t, conn, mustCompile(t, c, d).SQL())
	if len(rows) != 3 || rows[0][0] != "Bern" || !strings.EqualFold(rows[1][0], "rome") || rows[2][0] != "NULL" {
		t.Fatalf("the groups are %v", rows)
	}
	// Equal numbers with rounding are no outliers of themselves.
	equal(t, "Bern", rows[0][1:], []string{"0.1", "0.1", "0.1", "0.1", "0.1", "{}", "0", "3"})
	equal(t, "nobody", rows[2][1:], []string{"7", "7", "7", "7", "7", "{}", "0", "1"})
	outliers := strings.Split(strings.Trim(rows[1][6], "{}"), ",")
	if len(outliers) != maxOutliers || outliers[0] != "151" || outliers[maxOutliers-1] != "250" || rows[1][7] != "150" || rows[1][8] != "2150" {
		t.Errorf("Rome has %v", rows[1])
	}

	equal(t, "rows behind", idsBehind(t, conn, c, d, Part{Groups: []PartGroup{{Column: 0, Values: []string{"Bern"}}}}, nil), []string{"3000", "3001", "3002"}) // Without the one that is no number.
	if steps, err := Steps(c, d, Part{Groups: []PartGroup{{Column: 0, Values: []string{"Bern"}}}}); err != nil {
		t.Error(err)
	} else {
		for _, step := range steps {
			mustRun(t, conn, mustCompile(t, c, step.Definition).SQL())
		}
	}
	if comparable, err := Compare(c, d, Part{Groups: []PartGroup{{Column: 0, Values: []string{"Bern"}}}}, 1); comparable != nil || err != nil {
		t.Errorf("boxes are compared: %v, %v", comparable, err)
	}

	outer := Definition{Source: Source{Alias: "spread", QuestionID: "q", Nested: &Nested{Name: "Spread", Definition: d}},
		Columns: []Column{{Field: field("spread", BoxMedian), Aggregate: Maximum}, {Field: field("spread", BoxValueCount), Aggregate: Sum}}}
	equal(t, "read by another question", mustRun(t, conn, mustCompile(t, c, outer).SQL()), [][]string{{"10", "2154"}})
	// A name can have line breaks, also where the lines of the SQL begin further to the right.
	d.Columns[0].Label = "the\nshop"
	outer.Source.Nested.Definition, outer.Columns = d, []Column{{Field: field("spread", "the\nshop")}, {Field: field("spread", BoxMedian)}}
	if named := mustRun(t, conn, mustCompile(t, c, outer).SQL()); len(named) != 3 || !slices.Equal(mustCompile(t, c, outer).Columns, []string{"the\nshop", BoxMedian}) {
		t.Errorf("a name with a line break: %v", named)
	}
	d.Columns[0].Label = ""
	query := mustCompile(t, c, d)
	for i, column := range query.results[1:] {
		equal(t, column.Name, mustRun(t, conn, "SELECT pg_typeof("+quoteIdentifier(column.Name)+") FROM ("+query.SQL()+") q LIMIT 1")[0][0], column.Type)
		equal(t, "name", column.Name, BoxColumns()[i])
	}
}
