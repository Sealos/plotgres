//go:build integration

package builder

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/catalog"
)

// compareAll runs a comparison, bound and as people see it, and compares it with a calculation in Go from the rows of both
// periods. It returns the answer.
func compareAll(t *testing.T, conn *pgx.Conn, c *catalog.Catalog, d Definition, comparison Comparison, values map[string]string) [][]string {
	t.Helper()
	period := comparison.Part.Groups[slices.IndexFunc(comparison.Part.Groups, func(g PartGroup) bool { return g.Column == d.periodOf() })].Values[0]
	d.Comparison = &comparison
	query, err := Compile(c, d)
	if err != nil {
		t.Fatalf("compile %+v: %v", comparison, err)
	}
	statement, err := query.Bind(values)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := run(t, conn, statement.SQL, statement.Values)
	if err != nil {
		t.Fatalf("%v\n%s\n%q", err, statement.SQL, statement.Values)
	}
	for _, value := range []string{period, comparison.With} {
		if strings.Contains(query.SQL()+statement.SQL, value) {
			t.Errorf("%q is a part of the SQL: %s", value, query.SQL())
		}
	}

	// All rows with the value, and no summary: one amount for each row.
	d.Comparison = nil
	measure := d.Columns[comparison.Measure]
	type change struct{ now, before *big.Rat }
	want, total := map[string]*change{}, change{new(big.Rat), new(big.Rat)}
	add := func(start string, isNow bool) {
		part := Part{Groups: slices.Clone(comparison.Part.Groups), FirstDays: comparison.Part.FirstDays}
		at := slices.IndexFunc(part.Groups, func(g PartGroup) bool { return g.Column == d.periodOf() })
		part.Groups[at].Values = []string{start}
		each := d
		each.Behind = &Behind{Part: part}
		query, err := Compile(c, each)
		if err != nil {
			t.Fatal(err)
		}
		statement, err := query.Bind(values)
		if err != nil {
			t.Fatal(err)
		}
		found, err := run(t, conn, statement.SQL, statement.Values)
		if err != nil {
			t.Fatalf("%v\n%s", err, statement.SQL)
		}
		by := slices.Index(query.Columns, comparison.By.Column)
		amount := slices.Index(query.Columns, measure.Column)
		for _, row := range found {
			one := big.NewRat(1, 1)
			if amount >= 0 {
				if row[amount] == "NULL" {
					continue
				}
				if measure.Aggregate == Sum {
					one = number(t, row[amount])
				}
			}
			if want[row[by]] == nil {
				want[row[by]] = &change{new(big.Rat), new(big.Rat)}
			}
			if isNow {
				want[row[by]].now.Add(want[row[by]].now, one)
				total.now.Add(total.now, one)
			} else {
				want[row[by]].before.Add(want[row[by]].before, one)
				total.before.Add(total.before, one)
			}
		}
	}
	add(period, true)
	add(comparison.With, false)

	amount := func(text string) *big.Rat {
		if text == "NULL" {
			return new(big.Rat)
		}
		return number(t, text)
	}
	size := func(now, before *big.Rat) *big.Rat {
		difference := new(big.Rat).Sub(now, before)
		return difference.Abs(difference)
	}
	sum := change{new(big.Rat), new(big.Rat)}
	var least *big.Rat
	for i, row := range rows {
		now, before := amount(row[2]), amount(row[3])
		sum.now.Add(sum.now, now)
		sum.before.Add(sum.before, before)
		if row[1] == "t" {
			if i != len(rows)-1 || row[0] != "NULL" {
				t.Errorf("the rest is %v at %d of %d", row, i, len(rows))
			}
			continue
		}
		expected := want[row[0]]
		if expected == nil {
			expected = &change{new(big.Rat), new(big.Rat)}
		}
		if now.Cmp(expected.now) != 0 || before.Cmp(expected.before) != 0 {
			t.Errorf("%s has %s and %s, want %s and %s", row[0], row[2], row[3], expected.now.FloatString(4), expected.before.FloatString(4))
		}
		if least != nil && size(now, before).Cmp(least) > 0 {
			t.Errorf("%s comes after a smaller change: %s", row[0], flat(rows))
		}
		least = size(now, before)
		delete(want, row[0])
	}
	// What is left is in the rest, and none of it is larger.
	for value, left := range want {
		if least != nil && size(left.now, left.before).Cmp(least) > 0 {
			t.Errorf("%s changed more than a value with a row of its own: %s", value, flat(rows))
		}
	}
	if sum.now.Cmp(total.now) != 0 || sum.before.Cmp(total.before) != 0 {
		t.Errorf("the rows have %s and %s together, want %s and %s", sum.now.FloatString(4), sum.before.FloatString(4), total.now.FloatString(4), total.before.FloatString(4))
	}
	return rows
}

func pressed(column int, period, with string, measure int, by Field, others ...PartGroup) Comparison {
	return Comparison{Part: Part{Groups: append(others, PartGroup{Column: column, Values: []string{period}})}, With: with, Measure: measure, By: by}
}

// The cases that are easy to get wrong, each with an answer that was written by hand.
func TestChangesBetweenPeriods(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE TABLE sales (id serial PRIMARY KEY, at date, land text, amount numeric, rough double precision, took interval);
		CREATE TABLE tags (sale_id integer REFERENCES sales, tag text);
		INSERT INTO sales (at, land, amount) VALUES
			('2026-05-03', 'against', 480), ('2026-06-03', 'with', 500),
			('2026-05-04', 'same', 7), ('2026-06-30', 'same', 7),
			('2026-05-05', 'below', -10.10), ('2026-06-05', 'below', -30.35),
			('2026-05-31', NULL, 0.1), ('2026-06-01', NULL, 0.3),
			('2026-05-31', '', 0.2), ('2026-06-01', '', 0.1),
			('2026-05-09', 'unknown', NULL),
			('2026-04-30', 'other', 1000), ('2026-07-01', 'other', 1000);
		UPDATE sales SET rough = amount;
		INSERT INTO tags SELECT id, tag FROM sales, unnest(ARRAY['a', 'b', 'b']) tag WHERE land IN ('with', 'below')`)
	source := Source{Alias: "sales", Schema: "public", Table: "sales"}
	d := Definition{Source: source, Columns: []Column{bucket("sales", "at", Month), {Field: field("sales", "amount"), Aggregate: Sum}, countRows}}
	land := field("sales", "land")
	june := func(measure int) Comparison { return pressed(0, "2026-06-01", "2026-05-01", measure, land) }

	rows := compareAll(t, conn, c, d, june(1), nil)
	want := "with f 500 NULL 1, against f NULL 480 1, below f -30.35 -10.10 1, NULL f 0.3 0.1 1,  f 0.1 0.2 1, same f 7 7 1, unknown f NULL NULL 1"
	if got := flat(rows); got != want {
		t.Errorf("the sums are\n%s, want\n%s", got, want)
	}
	if got := flat(compareAll(t, conn, c, d, june(2), nil)); !strings.HasPrefix(got, "against f NULL 1 1, unknown f NULL 1 1, with f 1 NULL 1") {
		t.Errorf("the counts are %s", got)
	}
	// A double precision is compared as PostgreSQL writes it, so that nothing is left over.
	rough := d
	rough.Columns = []Column{d.Columns[0], {Field: field("sales", "rough"), Aggregate: Sum}}
	compareAll(t, conn, c, rough, june(1), nil)
	// The other direction, a period without rows, and one with itself.
	compareAll(t, conn, c, d, pressed(0, "2026-05-01", "2026-06-01", 1, land), nil)
	compareAll(t, conn, c, d, pressed(0, "2026-06-01", "2025-06-01", 1, land), nil)
	if rows := compareAll(t, conn, c, d, pressed(0, "2024-06-01", "2024-05-01", 1, land), nil); len(rows) != 0 {
		t.Errorf("no rows at all are %v", rows)
	}

	// The first days of both, also if one of the months is shorter.
	first := june(1)
	first.Part.FirstDays = 4
	if got := flat(compareAll(t, conn, c, d, first, nil)); got != "with f 500 NULL 1, against f NULL 480 1, same f NULL 7 1, NULL f 0.3 NULL 1,  f 0.1 NULL 1" {
		t.Errorf("the first days are %s", got)
	}
	first.Part.FirstDays = 31
	if got := flat(compareAll(t, conn, c, d, first, nil)); got != want {
		t.Errorf("all days are %s", got)
	}

	// A join repeats rows, for the chart as well as here.
	joined := d
	joined.Joins = []Join{{Type: JoinInner, LeftAlias: "sales", Alias: "tags", Schema: "public", Table: "tags", LeftColumns: []string{"id"}, RightColumns: []string{"sale_id"}}}
	if got := flat(compareAll(t, conn, c, joined, pressed(0, "2026-06-01", "2026-05-01", 1, field("tags", "tag")), nil)); got != "b f 939.30 -20.20 1, a f 469.65 -10.10 1" {
		t.Errorf("with a join, the changes are %s", got)
	}

	for name, wrong := range map[string]Comparison{
		"the same period": pressed(0, "2026-06-01", "2026-06-01", 1, land),
		"no period":       {With: "2026-05-01", Measure: 1, By: land},
		"two periods":     {Part: Part{Groups: []PartGroup{{Column: 0, Values: []string{"2026-06-01", "2026-04-01"}}}}, With: "2026-05-01", Measure: 1, By: land},
		"a group":         pressed(0, "2026-06-01", "2026-05-01", 0, land),
		"no column":       pressed(0, "2026-06-01", "2026-05-01", 7, land),
		"below zero":      pressed(0, "2026-06-01", "2026-05-01", -1, land),
		"no such field":   pressed(0, "2026-06-01", "2026-05-01", 1, field("sales", "gone")),
		"no field":        pressed(0, "2026-06-01", "2026-05-01", 1, Field{}),
		"days below zero": {Part: Part{Groups: []PartGroup{{Column: 0, Values: []string{"2026-06-01"}}}, FirstDays: -1}, With: "2026-05-01", Measure: 1, By: land},
	} {
		d.Comparison = &wrong
		if _, err := Compile(c, d); err == nil {
			t.Errorf("%s can be compared", name)
		}
	}
	d.Comparison = nil
	for name, column := range map[string]Column{
		"an average":       {Field: field("sales", "amount"), Aggregate: Average},
		"different values": {Field: land, Aggregate: CountDistinct},
		"a share":          {Aggregate: Count, WindowFunction: PercentOfTotal},
		"a running total":  {Aggregate: Count, WindowFunction: RunningTotal},
		"durations":        {Field: field("sales", "took"), Aggregate: Sum},
	} {
		d.Columns[1] = column
		comparison := june(1)
		if found, err := Compare(c, d, comparison.Part, 1); found != nil || err != nil {
			t.Errorf("%s: %v, %v", name, found, err)
		}
		d.Comparison = &comparison
		if _, err := Compile(c, d); err == nil {
			t.Errorf("%s can be compared", name)
		}
		d.Comparison = nil
	}
}

// Many values, filters and other groups, with every period and in time zones whose clocks change.
func TestChangesAddUp(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE TABLE sales (id serial PRIMARY KEY, at timestamptz, local timestamp, day date, region text, shop text, amount numeric(12,3));
		INSERT INTO sales (at, region, shop, amount)
		SELECT timestamptz '2025-09-01Z' + i * interval '97 minutes', (ARRAY['north', 'south', NULL, ''])[1 + i % 4],
			'shop ' || (i * 7919) % 23, ((i * 7907) % 20011 - 9000) / 1000.0
		FROM generate_series(1, 4000) i;
		UPDATE sales SET local = at AT TIME ZONE 'UTC', day = (at AT TIME ZONE 'UTC')::date`)
	for _, zone := range []string{"UTC", "Europe/Rome", "America/Havana", "Asia/Kolkata"} {
		exec(t, conn, "SET TIME ZONE '"+zone+"'")
		for _, name := range []string{"at", "local", "day"} {
			for _, b := range []TimeBucket{Hour, Day, Week, Month, Quarter, Year} {
				if name == "day" && b == Hour {
					continue
				}
				t.Run(zone+" "+name+" "+string(b), func(t *testing.T) {
					d := Definition{Source: Source{Alias: "sales", Schema: "public", Table: "sales"}, Parameters: []Parameter{{Name: "least", Type: ParameterNumber}},
						Columns:  []Column{bucket("sales", name, b), group("sales", "region"), {Field: field("sales", "amount"), Aggregate: Sum}},
						Filters:  []Filter{{Field: field("sales", "amount"), Operator: Greater, Parameter: "least"}, {Field: field("sales", "region"), Operator: IsEmpty}},
						MatchAny: true, FillPeriods: b != Hour, RowLimit: 5000}
					values := map[string]string{"least": "-2.5"}
					rows := answer(t, conn, c, Definition{Source: d.Source, Columns: d.Columns[:1], Sorts: []Sort{{Column: 0}}}, nil)
					starts := []string{}
					for _, row := range rows {
						if !slices.Contains(starts, row[0]) {
							starts = append(starts, row[0])
						}
					}
					for i := 1; i < len(starts); i += 1 + len(starts)/4 {
						for _, others := range [][]PartGroup{nil, {{Column: 1, Values: []string{"north", ""}, Empty: true}}} {
							part := Part{Groups: append(slices.Clone(others), PartGroup{Column: 0, Values: []string{starts[i]}})}
							found, err := Compare(c, d, part, 2)
							if err != nil || found == nil {
								t.Fatalf("compare %s: %v, %v", starts[i], found, err)
							}
							by := pressed(0, starts[i], found.With, 2, field("sales", "shop"), others...)
							before := compareAll(t, conn, c, d, by, values)
							if len(before) > maxNamed+1 {
								t.Errorf("there are %d rows", len(before))
							}
							// What was calculated as the period before is the one of the chart.
							if b != Hour && b != Day {
								by.With = starts[i-1]
								equal(t, "compared with "+starts[i-1], compareAll(t, conn, c, d, by, values), before)
							}
						}
					}
				})
			}
		}
	}
}

// Which columns are tried is decided as for the next steps, and others can be chosen.
func TestColumnsOfAChange(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE TYPE size AS ENUM ('s', 'm');
		CREATE TABLE customers (id integer PRIMARY KEY, name text, status text);
		CREATE TABLE orders (id integer PRIMARY KEY, customer_id integer REFERENCES customers, note text, channel text, status text, size size, paid boolean, total numeric, at timestamptz, extra jsonb);
		INSERT INTO orders VALUES (1, NULL, '', 'web', 'new', 's', true, 5, '2026-05-02Z'), (2, NULL, '', 'shop', 'new', 'm', true, 7, '2026-06-02Z')`)
	d := Definition{Source: Source{Alias: "orders", Schema: "public", Table: "orders"},
		Joins:   []Join{{Type: JoinLeft, LeftAlias: "orders", Alias: "customers", Schema: "public", Table: "customers", LeftColumns: []string{"customer_id"}, RightColumns: []string{"id"}}},
		Columns: []Column{group("orders", "channel"), bucket("orders", "at", Month), {Field: field("orders", "total"), Aggregate: Average}, countRows}}
	titles := func(part Part, measure int) (*Comparable, string) {
		t.Helper()
		found, err := Compare(c, d, part, measure)
		if err != nil {
			t.Fatal(err)
		}
		if found == nil {
			return nil, ""
		}
		all := make([]string, len(found.Columns))
		for i, column := range found.Columns {
			all[i] = column.Title
			d.Comparison = &Comparison{Part: part, With: found.With, Measure: found.Measure, By: column.Field}
			if _, err := Compile(c, d); err != nil {
				t.Errorf("%s cannot be compared: %v", column.Title, err)
			}
			d.Comparison = nil
		}
		return found, strings.Join(all[:found.Tried], ", ") + " | " + strings.Join(all[found.Tried:], ", ")
	}
	may := PartGroup{Column: 1, Values: []string{"2026-06-01 00:00:00+00"}}
	found, got := titles(Part{Groups: []PartGroup{may}}, 3)
	if want := "channel, size, paid, status (orders) | status (customers), customer id, note, total, name"; got != want {
		t.Errorf("the columns are %s, want %s", got, want)
	}
	if found.With != "2026-05-01" || found.Period != 1 || found.Measure != 3 {
		t.Errorf("found %+v", found)
	}
	found, got = titles(Part{Groups: []PartGroup{{Column: 0, Values: []string{"web"}}, may}}, 3)
	if strings.Contains(got, "channel") {
		t.Errorf("a fixed group can be chosen: %s", got)
	}
	if rows := answer(t, conn, c, *found.OverTime, nil); len(rows) != 1 || rows[0][1] != "1" {
		t.Errorf("over time there are %v", rows)
	}
	if found, _ := titles(Part{Groups: []PartGroup{may}}, 2); found != nil {
		t.Errorf("an average can be compared: %+v", found)
	}
	// Of a cell with a date, the first number that adds up would not be the one that people see beside it.
	if found, _ := titles(Part{Groups: []PartGroup{may}}, 1); found != nil {
		t.Errorf("the average beside a date can be compared: %+v", found)
	}
	d.Columns = append(d.Columns[:2:2], d.Columns[3])
	if found, _ := titles(Part{Groups: []PartGroup{may}}, 1); found == nil || found.Measure != 2 {
		t.Errorf("the only number beside a date is %+v", found)
	}
	if found, _ := titles(Part{Groups: []PartGroup{{Column: 0, Values: []string{"web"}}}}, 2); found != nil {
		t.Errorf("a part without a period can be compared: %+v", found)
	}
	many := []string{}
	for i := range 3 {
		many = append(many, fmt.Sprintf("2026-0%d-01 00:00:00+00", i+1))
	}
	if found, _ := titles(Part{Groups: []PartGroup{{Column: 1, Values: many}}}, 2); found != nil {
		t.Errorf("several periods can be compared: %+v", found)
	}
}

func TestPeriodsBefore(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"hour 2026-03-29 03:00:00+02": "2026-03-29 02:00:00+02", "hour 2026-01-01 00:00:00": "2025-12-31 23:00:00",
		"day 2026-03-01": "2026-02-28", "week 2026-01-05": "2025-12-29", "month 2026-01-01 00:00:00+05:30": "2025-12-01",
		"quarter 2026-01-01": "2025-10-01", "year 2026-01-01": "2025-01-01", "year 0001-01-01": "", "day infinity": "", "month 0044-03-01 BC": "",
	}
	for given, want := range tests {
		name, value, _ := strings.Cut(given, " ")
		got, ok := periodBefore(TimeBucket(name), value)
		if ok != (want != "") || cmp.Or(want, got) != got {
			t.Errorf("before %s is %q, %v, want %q", given, got, ok, want)
		}
	}
}
