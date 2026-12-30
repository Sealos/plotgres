//go:build integration

package builder

import (
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/catalog"
)

func rat(t *testing.T, text string) *big.Rat {
	t.Helper()
	number, ok := new(big.Rat).SetString(text)
	if !ok {
		t.Fatalf("%q is no number", text)
	}
	return number
}

// Every group is counted again by hand, with exact numbers, and the rows behind it and what it leads to have to be the same ones.
func TestRandomHistograms(t *testing.T) {
	t.Parallel()
	r, rounds := random(t, 120)
	conn, c := database(t, `CREATE TABLE sales (id integer PRIMARY KEY, state text CHECK (state IN ('new', 'paid')),
		whole integer, exact numeric, double double precision, short real)`)
	for round := range rounds {
		exec(t, conn, "TRUNCATE sales")
		column, digits := pick(r, []string{"whole", "exact", "double", "short"}), 0
		if column != "whole" {
			digits = r.IntN(4)
		}
		spread := pick(r, []int{1, 30, 5000})
		var numbers []string
		missing, values := 0, []string{}
		for id := range 1 + r.IntN(60) {
			text := strconv.FormatFloat(float64(r.IntN(2*spread+1)-spread)/float64([]int{1, 10, 100, 1000}[digits]), 'f', digits, 64)
			set := "'" + text + "'"
			switch r.IntN(10) {
			case 0:
				set = "NULL"
			case 1:
				if column != "whole" {
					set = pick(r, []string{"'NaN'", "'Infinity'", "'-Infinity'"})
				}
			}
			if set == "'"+text+"'" {
				numbers = append(numbers, text)
			} else {
				missing++
			}
			values = append(values, fmt.Sprintf("(%d, '%s', %s)", id, pick(r, []string{"new", "paid"}), set))
		}
		exec(t, conn, fmt.Sprintf("INSERT INTO sales (id, state, %s) VALUES %s", column, strings.Join(values, ", ")))
		h := Histogram{Field: field("sales", column)}
		switch r.IntN(3) {
		case 0:
			h.Groups = 2 + r.IntN(60)
		case 1:
			h.Width = pick(r, []float64{0.1, 0.5, 3, 7.25, 1000})
		}
		d := Definition{Source: Source{Alias: "sales", Schema: "public", Table: "sales"}, Histogram: &h}
		sql := mustCompile(t, c, d).SQL()
		rows := mustRun(t, conn, sql)
		fail := func(format string, args ...any) {
			t.Helper()
			t.Fatalf("round %d of %s, %+v: %s\n%s\n%v", round, column, h, fmt.Sprintf(format, args...), sql, rows)
		}
		if missing > 0 {
			last := rows[len(rows)-1]
			if !slices.Equal(last, []string{"NULL", "NULL", strconv.Itoa(missing)}) {
				fail("%d rows have no number", missing)
			}
			rows = rows[:len(rows)-1]
		}
		if len(numbers) == 0 {
			if len(rows) > 0 {
				fail("there are groups of nothing")
			}
			continue
		}
		least, most := rat(t, numbers[0]), rat(t, numbers[0])
		for _, text := range numbers {
			if n := rat(t, text); n.Cmp(least) < 0 {
				least = n
			} else if n.Cmp(most) > 0 {
				most = n
			}
		}
		width := new(big.Rat).Sub(rat(t, rows[0][1]), rat(t, rows[0][0]))
		counted, before := 0, (*big.Rat)(nil)
		for _, row := range rows {
			from, to := rat(t, row[0]), rat(t, row[1])
			if new(big.Rat).Sub(to, from).Cmp(width) != 0 || !new(big.Rat).Quo(from, width).IsInt() || before != nil && from.Cmp(before) < 0 {
				fail("the ends %s and %s are wrong", row[0], row[1])
			}
			before = to
			count := 0
			for _, text := range numbers {
				if n := rat(t, text); n.Cmp(from) >= 0 && n.Cmp(to) < 0 {
					count++
				}
			}
			if strconv.Itoa(count) != row[2] || count == 0 {
				fail("from %s there are %d", row[0], count)
			}
			counted += count
		}
		if counted != len(numbers) {
			fail("%d of %d numbers are in a group", counted, len(numbers))
		}
		if h.Width != 0 {
			if width.Cmp(rat(t, strconv.FormatFloat(h.Width, 'f', -1, 64))) != 0 {
				fail("the width is %s", width)
			}
		} else {
			groups := h.Groups
			if groups == 0 {
				groups = usualGroups
			}
			places := new(big.Rat).Quo(new(big.Rat).Sub(rat(t, rows[len(rows)-1][1]), rat(t, rows[0][0])), width)
			if places.Cmp(big.NewRat(int64(groups)+1, 1)) > 0 {
				fail("there are %s places", places)
			}
			if first := strings.Trim(width.FloatString(6), "0."); !slices.Contains([]string{"1", "2", "5"}, first) {
				fail("the width is %s", width)
			}
			if column == "whole" && !width.IsInt() {
				fail("whole numbers have groups of %s", width)
			}
		}

		one := pick(r, rows)
		part := Part{Groups: []PartGroup{{Column: 0, Values: one[:1]}, {Column: 1, Values: one[1:2]}}}
		if ids := idsBehind(t, conn, c, d, part, nil); strconv.Itoa(len(ids)) != one[2] {
			fail("%d rows are behind %v", len(ids), one)
		}
		steps, err := Steps(c, d, part)
		if err != nil {
			fail("%v", err)
		}
		for _, step := range steps {
			total := 0
			for _, row := range mustRun(t, conn, mustCompile(t, c, step.Definition).SQL()) {
				n, _ := strconv.Atoi(row[1])
				total += n
			}
			if strconv.Itoa(total) != one[2] {
				fail("split by %s, %v has %d rows\n%s", step.SplitBy, one, total, mustCompile(t, c, step.Definition).SQL())
			}
		}
		if missing > 0 {
			part := Part{Groups: []PartGroup{{Column: 0, Empty: true}, {Column: 1, Empty: true}}}
			if ids := idsBehind(t, conn, c, d, part, nil); len(ids) != missing {
				fail("%d rows are behind those without a number, and there are %d", len(ids), missing)
			}
		}
	}
}

func TestHistogramsOfExtremeNumbers(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE TABLE sales (id integer, tiny double precision, huge double precision, digits numeric, same integer, nothing numeric);
		INSERT INTO sales VALUES (1, 1e-20, -1e300, 2.99999999999999999999999999, 7, NULL), (2, 5e-19, 1e300, 3, 7, NULL), (3, 0, 0, 9, 7, NULL)`)
	of := func(column string, width float64) [][]string {
		return mustRun(t, conn, mustCompile(t, c, Definition{Source: Source{Alias: "sales", Schema: "public", Table: "sales"}, Histogram: &Histogram{Field: field("sales", column), Width: width}}).SQL())
	}
	equal(t, "a number just below an end", of("digits", 3), [][]string{{"0", "3", "1"}, {"3", "6", "1"}, {"9", "12", "1"}})
	exec(t, conn, "UPDATE sales SET nothing = id")
	equal(t, "whole numbers of a type with decimals", of("nothing", 0), [][]string{{"1", "2", "1"}, {"2", "3", "1"}, {"3", "4", "1"}})
	exec(t, conn, "UPDATE sales SET nothing = NULL")
	equal(t, "the same number", of("same", 0), [][]string{{"7", "8", "3"}})
	equal(t, "nothing", of("nothing", 0), [][]string{{"NULL", "NULL", "3"}})
	if rows := of("tiny", 0); len(rows) != 2 || rows[0][1] != "0.00000000000000000005" || rows[0][2] != "2" {
		t.Errorf("tiny numbers: %v", rows)
	}
	if rows := of("huge", 0); len(rows) != 3 {
		t.Errorf("huge numbers: %v", rows)
	}
	exec(t, conn, "TRUNCATE sales")
	equal(t, "no rows", of("digits", 0), [][]string{})

	// Between 100000000 and 100000008 there is no real. Filters could not say what is in this group, so there are none.
	exec(t, conn, "ALTER TABLE sales ADD short real, ADD paid boolean; INSERT INTO sales (id, short, paid) VALUES (1, 1e8, true), (2, 0.7, true)")
	of1 := Definition{Source: Source{Alias: "sales", Schema: "public", Table: "sales"}, Histogram: &Histogram{Field: field("sales", "short"), Width: 1}}
	c, err := catalog.Load(t.Context(), conn.PgConn())
	if err != nil {
		t.Fatal(err)
	}
	for from, want := range map[string]int{"100000000": 0, "0": 1} {
		to := map[string]string{"100000000": "100000001", "0": "1"}[from]
		part := Part{Groups: []PartGroup{{Column: 0, Values: []string{from}}, {Column: 1, Values: []string{to}}}}
		if steps, err := Steps(c, of1, part); err != nil || len(steps) != want {
			t.Errorf("from %s, there are %d steps, %v", from, len(steps), err)
		}
		if ids := idsBehind(t, conn, c, of1, part, nil); len(ids) != 1 {
			t.Errorf("behind the group from %s are %v", from, ids)
		}
	}
	exec(t, conn, "TRUNCATE sales")

	d := Definition{Source: Source{Alias: "sales", Schema: "public", Table: "sales"}, Histogram: &Histogram{Field: field("sales", "same"), Width: 5}}
	exec(t, conn, "INSERT INTO sales (id, same) SELECT n, n FROM generate_series(1, 9) n")
	outer := Definition{Source: Source{Alias: "groups", QuestionID: "q", Nested: &Nested{Name: "Groups", Definition: d}}, Columns: []Column{{Field: field("groups", BinCount), Aggregate: Sum}, {Aggregate: Count}}}
	equal(t, "read by another question", mustRun(t, conn, mustCompile(t, c, outer).SQL()), [][]string{{"9", "2"}})
}
