//go:build integration

package builder

import (
	"cmp"
	"fmt"
	"maps"
	"math/big"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/catalog"
)

// random returns a generator with a printed seed. Set SEED to repeat a failure, and
// ROUNDS to search for longer.
func random(t *testing.T, rounds int) (*rand.Rand, int) {
	t.Helper()
	seed := uint64(time.Now().UnixNano())
	if text := os.Getenv("SEED"); text != "" {
		seed, _ = strconv.ParseUint(text, 10, 64)
	}
	if text := os.Getenv("ROUNDS"); text != "" {
		rounds, _ = strconv.Atoi(text)
	}
	t.Logf("SEED=%d ROUNDS=%d", seed, rounds)
	return rand.New(rand.NewPCG(seed, 0)), rounds
}

func pick[T any](r *rand.Rand, from []T) T { return from[r.IntN(len(from))] }

// sale is a row of the table in the tests below. nil is NULL.
type sale struct {
	at     *time.Time
	region *string
	amount *int64
}

// startOf rounds down in a time zone, without the help of PostgreSQL.
func startOf(bucket TimeBucket, at time.Time, zone *time.Location) time.Time {
	at = at.In(zone)
	year, month, day := at.Date()
	switch bucket {
	case Hour: // Each of the two hours when clocks go back is its own.
		return at.Add(-time.Duration(at.Minute())*time.Minute - time.Duration(at.Second())*time.Second)
	case Day:
	case Week:
		day -= (int(at.Weekday()) + 6) % 7
	case Month:
		day = 1
	case Quarter:
		month, day = month-(month-1)%3, 1
	case Year:
		month, day = 1, 1
	}
	start := time.Date(year, month, day, 0, 0, 0, 0, zone)
	// Where clocks go forward at midnight, the day begins at one.
	if noon := time.Date(year, month, day, 12, 0, 0, 0, zone); start.Day() != noon.Day() {
		start = start.Add(time.Hour)
	}
	return start
}

func createSales(t *testing.T, r *rand.Rand) (*pgx.Conn, *catalog.Catalog, []sale) {
	t.Helper()
	conn, c := database(t, "CREATE TABLE sales (at timestamptz, region text, amount integer)")
	// Around every change of the clocks in the time zones below, and in between.
	centers := []string{"2025-03-09T07:00:00Z", "2025-03-30T01:00:00Z", "2025-10-26T01:00:00Z", "2025-11-02T06:00:00Z",
		"2018-11-04T03:00:00Z", "2018-02-18T02:00:00Z", "2024-12-31T23:30:00Z", "2025-06-15T12:00:00Z"}
	sales := make([]sale, 300)
	for i := range sales {
		s := &sales[i]
		if r.IntN(15) > 0 {
			center, err := time.Parse(time.RFC3339, pick(r, centers))
			if err != nil {
				t.Fatal(err)
			}
			at := center.Add(time.Duration(r.IntN(6*24*3600)-3*24*3600) * time.Second)
			s.at = &at
		}
		if r.IntN(10) > 0 {
			region := pick(r, []string{"north", "South", "", "it's"})
			s.region = &region
		}
		if r.IntN(10) > 0 {
			amount := int64(r.IntN(2_000_000_000) - 500_000_000) // Sums do not fit an integer.
			if r.IntN(4) == 0 {
				amount = int64(r.IntN(5) - 2)
			}
			s.amount = &amount
		}
		if _, err := conn.Exec(t.Context(), "INSERT INTO sales VALUES ($1, $2, $3)", s.at, s.region, s.amount); err != nil {
			t.Fatal(err)
		}
	}
	return conn, c, sales
}

// summarise calculates an aggregate of amounts, or nil for NULL.
func summarise(aggregate Aggregate, field string, group []sale) *big.Rat {
	if field == "" {
		return big.NewRat(int64(len(group)), 1)
	}
	var amounts []int64
	for _, s := range group {
		if s.amount != nil {
			amounts = append(amounts, *s.amount)
		}
	}
	slices.Sort(amounts)
	sum := new(big.Rat)
	for _, amount := range amounts {
		sum.Add(sum, big.NewRat(amount, 1))
	}
	switch aggregate {
	case Count:
		return big.NewRat(int64(len(amounts)), 1)
	case CountDistinct:
		return big.NewRat(int64(len(slices.Compact(amounts))), 1)
	case Sum, Average, Minimum, Maximum:
	}
	if len(amounts) == 0 {
		return nil
	}
	switch aggregate {
	case Average:
		return sum.Quo(sum, big.NewRat(int64(len(amounts)), 1))
	case Minimum:
		return big.NewRat(amounts[0], 1)
	case Maximum:
		return big.NewRat(amounts[len(amounts)-1], 1)
	case Count, CountDistinct, Sum:
	}
	return sum
}

// TestAgainstModel answers random questions about one table twice, with SQL and with
// a calculation in Go, in time zones that change their clocks at different times.
func TestAgainstModel(t *testing.T) {
	t.Parallel()
	r, rounds := random(t, 400)
	conn, c, sales := createSales(t, r)
	type groupKey struct {
		at     int64 // Seconds, or noTime.
		region string
	}
	const noTime = int64(1) << 60
	const noRegion = "\xff" // Sorts after every text.

	for round := range rounds {
		zoneName := pick(r, []string{"UTC", "America/New_York", "Europe/Rome", "Asia/Kolkata", "America/Sao_Paulo"})
		zone, err := time.LoadLocation(zoneName)
		if err != nil {
			t.Fatal(err)
		}
		exec(t, conn, "SET TimeZone = '"+zoneName+"'")
		bucket := pick(r, []TimeBucket{Hour, Day, Week, Month, Quarter, Year})
		byRegion := r.IntN(2) == 0
		aggregate := pick(r, []Aggregate{Count, CountDistinct, Sum, Average, Minimum, Maximum})
		amount := field("s", "amount")
		if aggregate == Count && r.IntN(2) == 0 {
			amount = Field{}
		}
		window := pick(r, []WindowFunction{"", RunningTotal, Change, PercentOfTotal})
		if aggregate != Count && aggregate != Sum && window != "" {
			window = Change
		}

		d := Definition{
			Source: Source{Alias: "s", Schema: "public", Table: "sales"},
			Columns: []Column{
				{Field: field("s", "at"), TimeBucket: bucket},
				{Field: amount, Aggregate: aggregate, WindowFunction: window},
			},
		}
		if byRegion {
			d.Columns = append(d.Columns, Column{Field: field("s", "region")})
		}
		var filters []func(sale) bool
		if r.IntN(2) == 0 {
			region := pick(r, []string{"north", "", "it's"})
			d.Filters = append(d.Filters, Filter{Field: field("s", "region"), Operator: NotEquals, Operands: []string{region}})
			filters = append(filters, func(s sale) bool { return s.region == nil || *s.region != region })
		}
		if r.IntN(2) == 0 {
			day := time.Date(2025, pick(r, []time.Month{3, 10, 11}), 1+r.IntN(30), 12, 0, 0, 0, zone)
			start, end := startOf(Day, day, zone), startOf(Day, day.AddDate(0, 0, 1), zone)
			comparison := pick(r, []struct {
				operator Operator
				match    func(at time.Time) bool
			}{
				{Equals, func(at time.Time) bool { return !at.Before(start) && at.Before(end) }},
				{NotEquals, func(at time.Time) bool { return at.Before(start) || !at.Before(end) }},
				{Less, func(at time.Time) bool { return at.Before(start) }},
				{LessOrEqual, func(at time.Time) bool { return at.Before(end) }},
				{Greater, func(at time.Time) bool { return !at.Before(end) }},
				{GreaterOrEqual, func(at time.Time) bool { return !at.Before(start) }},
			})
			d.Filters = append(d.Filters, Filter{Field: field("s", "at"), Operator: comparison.operator, Operands: []string{day.Format(time.DateOnly)}})
			filters = append(filters, func(s sale) bool {
				if s.at == nil {
					return comparison.operator == NotEquals
				}
				return comparison.match(*s.at)
			})
		}

		groups := map[groupKey][]sale{}
		for _, s := range sales {
			if slices.ContainsFunc(filters, func(f func(sale) bool) bool { return !f(s) }) {
				continue
			}
			key := groupKey{at: noTime}
			if s.at != nil {
				key.at = startOf(bucket, *s.at, zone).Unix()
			}
			if byRegion {
				key.region = noRegion
				if s.region != nil {
					key.region = *s.region
				}
			}
			groups[key] = append(groups[key], s)
		}
		keys := slices.SortedFunc(maps.Keys(groups), func(a, b groupKey) int {
			return cmp.Or(cmp.Compare(a.region, b.region), cmp.Compare(a.at, b.at))
		})
		total := new(big.Rat)
		for _, group := range groups {
			if value := summarise(aggregate, amount.Column, group); value != nil {
				total.Add(total, value)
			}
		}
		want := map[groupKey]*big.Rat{}
		var running, previous *big.Rat
		for i, key := range keys {
			if i == 0 || keys[i-1].region != key.region {
				running, previous = nil, nil
			}
			value := summarise(aggregate, amount.Column, groups[key])
			switch window { //nolint:exhaustive // TestCalculationsByHand has the others.
			case "":
				want[key] = value
			case RunningTotal: // Without a time, it is the total of everything.
				if value != nil {
					if running == nil {
						running = new(big.Rat)
					}
					running = new(big.Rat).Add(running, value)
				}
				want[key] = running
			case Change:
				isNext := i > 0 && key.at != noTime && startOf(bucket, time.Unix(key.at, 0).Add(-time.Second), zone).Unix() == keys[i-1].at
				if isNext && value != nil && previous != nil {
					want[key] = new(big.Rat).Sub(value, previous)
				} else {
					want[key] = nil
				}
				previous = value
			case PercentOfTotal:
				want[key] = nil
				if value != nil && total.Sign() != 0 {
					want[key] = new(big.Rat).Quo(new(big.Rat).Mul(value, big.NewRat(100, 1)), total)
				}
			}
		}

		rows := answer(t, conn, c, d, nil)
		problem := ""
		if len(rows) != len(want) {
			problem = fmt.Sprintf("%d rows, want %d", len(rows), len(want))
		}
		for _, row := range rows {
			key := groupKey{at: noTime}
			if row[0] != "NULL" {
				at, err := time.Parse("2006-01-02 15:04:05Z07", row[0])
				if err != nil {
					if at, err = time.Parse("2006-01-02 15:04:05Z07:00", row[0]); err != nil {
						t.Fatal(err)
					}
				}
				key.at = at.Unix()
			}
			if byRegion {
				key.region = row[2]
				if row[2] == "NULL" {
					key.region = noRegion
				}
			}
			value, found := want[key]
			// PostgreSQL gives an average about 16 digits, so one of hundreds of millions has eight after the point. The
			// difference of two such averages can be small, but it is not more exact than they are.
			inexact := new(big.Rat)
			if window == Change {
				inexact = big.NewRat(1, 50_000_000)
			}
			if !found || !within(t, row[1], value, inexact) {
				problem = fmt.Sprintf("row %q, want %v (known group: %v)", row, value, found)
			}
			delete(want, key) // A group that comes twice is not known the second time.
		}
		if problem != "" {
			t.Fatalf("round %d in %s: %s\n%s", round, zoneName, problem, mustCompile(t, c, d).SQL())
		}
	}
}

// TestWindowFunctions shows what happens to periods without rows, to groups that
// miss a period, to empty values and to a total of zero.
func TestWindowFunctions(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE TABLE sales (day date, region text, amount integer, kept interval);
		INSERT INTO sales VALUES
			('2026-01-05', 'n', 10, '1 hour'), ('2026-01-20', 'n', 5, '1 hour'), ('2026-01-31', 's', 100, NULL),
			('2026-02-01', 's', NULL, NULL), ('2026-04-01', 'n', 1, '3 hours'), ('2026-04-02', 's', 50, NULL);
		CREATE TABLE zero (day date, amount integer); INSERT INTO zero VALUES ('2026-01-01', 5), ('2026-02-01', -5);`)
	month := Column{Field: field("sales", "day"), TimeBucket: Month}
	sum := func(window WindowFunction) Column {
		return Column{Field: field("sales", "amount"), Aggregate: Sum, WindowFunction: window}
	}
	d := Definition{
		Source:  Source{Alias: "sales", Schema: "public", Table: "sales"},
		Columns: []Column{month, sum(""), sum(RunningTotal), sum(Change)},
		Sorts:   []Sort{{}},
	}
	// March has no rows, so April has no change. February has no sum.
	equal(t, "months", flat(answer(t, conn, c, d, nil)),
		"2026-01-01 115 115 NULL, 2026-02-01 NULL 115 NULL, 2026-04-01 51 166 NULL")

	d.Columns = append(d.Columns, Column{Field: field("sales", "region")})
	d.Sorts = []Sort{{Column: 4}, {Column: 0}}
	equal(t, "months and regions", flat(answer(t, conn, c, d, nil)),
		"2026-01-01 15 15 NULL n, 2026-04-01 1 16 NULL n, 2026-01-01 100 100 NULL s, 2026-02-01 NULL 100 NULL s, 2026-04-01 50 150 NULL s")

	d.Columns = []Column{{Field: field("sales", "region")}, sum(PercentOfTotal)}
	d.Sorts, d.RowLimit = []Sort{{Column: 1, Descending: true}}, 1 // The total is not only of this row.
	rows := answer(t, conn, c, d, nil)
	if len(rows) != 1 || rows[0][0] != "s" || !near(t, rows[0][1], big.NewRat(15000, 166)) {
		t.Errorf("percent = %v", rows)
	}

	// No period comes before the rows without a time.
	exec(t, conn, "INSERT INTO sales VALUES (NULL, 'n', 7, NULL)")
	d.Columns, d.Sorts, d.RowLimit = []Column{month, sum(""), sum(RunningTotal), sum(Change), sum(PercentOfTotal)}, []Sort{{}}, 0
	rows = answer(t, conn, c, d, nil)
	last := rows[len(rows)-1]
	equal(t, "no month", last[:4], []string{"NULL", "7", "173", "NULL"})
	if !near(t, last[4], big.NewRat(700, 173)) {
		t.Errorf("percent without a month = %s", last[4])
	}
	exec(t, conn, "DELETE FROM sales WHERE day IS NULL")

	kept := Column{Field: field("sales", "kept"), Aggregate: Sum, WindowFunction: RunningTotal}
	d = Definition{Source: d.Source, Columns: []Column{month, kept}, Sorts: []Sort{{}}}
	equal(t, "intervals", flat(answer(t, conn, c, d, nil)), "2026-01-01 02:00:00, 2026-02-01 02:00:00, 2026-04-01 05:00:00")

	d = Definition{Source: Source{Alias: "zero", Schema: "public", Table: "zero"}, Columns: []Column{
		{Field: field("zero", "day")}, {Field: field("zero", "amount"), Aggregate: Sum, WindowFunction: PercentOfTotal}}}
	equal(t, "total of zero", flat(sorted(answer(t, conn, c, d, nil))), "2026-01-01 NULL, 2026-02-01 NULL")

	d.Columns = []Column{{Aggregate: Count}, {Field: field("zero", "amount"), Aggregate: Sum}, {Field: field("zero", "amount"), Aggregate: Average}}
	d.Filters = []Filter{{Field: field("zero", "amount"), Operator: Greater, Operands: []string{"100"}}}
	equal(t, "no rows", flat(answer(t, conn, c, d, nil)), "0 NULL NULL")
}

// TestNullsDespiteNotNull has tables whose rows can break the NOT NULL of a column.
func TestNullsDespiteNotNull(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, "")
	child := `CREATE TABLE sales (day date NOT NULL); CREATE TABLE old_sales () INHERITS (sales);
		ALTER TABLE old_sales ALTER day DROP NOT NULL;`
	if version := mustRun(t, conn, "SHOW server_version_num")[0][0]; version >= "180000" {
		child = `CREATE TABLE sales (day date, NOT NULL day NO INHERIT); CREATE TABLE old_sales () INHERITS (sales);`
	}
	conn, c := database(t, child+`INSERT INTO sales VALUES ('2026-01-01'), ('2026-01-02'), ('2026-02-01'); INSERT INTO old_sales VALUES (NULL)`)
	d := Definition{
		Source:  Source{Alias: "sales", Schema: "public", Table: "sales"},
		Columns: []Column{{Field: field("sales", "day"), TimeBucket: Month}, {Aggregate: Count, WindowFunction: Change}},
		Sorts:   []Sort{{Descending: true}},
	}
	want := "2026-02-01 -1, 2026-01-01 NULL, NULL NULL"
	equal(t, "changes", flat(answer(t, conn, c, d, nil)), want)

	// A partition in another database, which here is the same one.
	exec(t, conn, `
		CREATE EXTENSION postgres_fdw;
		DO $$ BEGIN EXECUTE format('CREATE SERVER here FOREIGN DATA WRAPPER postgres_fdw OPTIONS (dbname %L)', current_database()); END $$;
		CREATE USER MAPPING FOR CURRENT_USER SERVER here OPTIONS (user `+quoteLiteral(conn.Config().User)+`);
		CREATE TABLE parts (day date NOT NULL, place text) PARTITION BY LIST (place);
		CREATE TABLE remote AS SELECT day, 'far' AS place FROM sales;
		CREATE FOREIGN TABLE far PARTITION OF parts FOR VALUES IN ('far') SERVER here OPTIONS (table_name 'remote');`)
	c, err := catalog.Load(t.Context(), conn.PgConn())
	if err != nil {
		t.Fatal(err)
	}
	d.Source = Source{Alias: "sales", Schema: "public", Table: "parts"}
	equal(t, "changes with a foreign partition", flat(answer(t, conn, c, d, nil)), want)
}

// TestPercentOfHugeSums has sums that a double can hold, but not a hundred times.
func TestPercentOfHugeSums(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE TABLE facts (kind text, double double precision, exact numeric, real real);
		INSERT INTO facts VALUES ('a', 1.2e308, 1, 3), ('b', 0.4e308, 2, 1)`)
	percent := func(column string) Column {
		return Column{Field: field("facts", column), Aggregate: Sum, WindowFunction: PercentOfTotal}
	}
	d := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Sorts: []Sort{{}},
		Columns: []Column{{Field: field("facts", "kind")}, percent("double"), percent("exact"), percent("real")}}
	equal(t, "percents", flat(answer(t, conn, c, d, nil)), "a 75 33.3333333333333333 75, b 25 66.6666666666666667 25")
}

// TestNarrowTypes has results that do not fit the type of the column.
func TestNarrowTypes(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE TABLE facts (day date, small smallint, big bigint, real real);
		INSERT INTO facts VALUES ('2026-01-01', 30000, 9223372036854775807, 16777216), ('2026-02-01', -30000, -5, 1), ('2026-02-01', -30001, -6, 1), ('2026-02-02', -30001, -6, 1)`)
	change := func(column string) Column {
		return Column{Field: field("facts", column), Aggregate: Maximum, WindowFunction: Change}
	}
	d := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Sorts: []Sort{{}},
		Columns: []Column{{Field: field("facts", "day"), TimeBucket: Month}, change("small"), change("big")}}
	equal(t, "changes", flat(answer(t, conn, c, d, nil)), "2026-01-01 NULL NULL, 2026-02-01 -60000 -9223372036854775812")
	d.Sorts, d.Columns = nil, []Column{{Field: field("facts", "real"), Aggregate: Sum}}
	equal(t, "sum of reals", flat(answer(t, conn, c, d, nil)), "16777219")
}

func TestBucketTypes(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE TABLE moments (day date, plain timestamp, instant timestamptz, doc jsonb);
		SET TimeZone = 'America/New_York';
		INSERT INTO moments VALUES ('2026-03-08', '2026-03-08 03:30', '2026-03-08 03:30', '{"at": "2026-03-08T03:30:00Z"}')`)
	columns := func(bucket TimeBucket) []Column {
		return []Column{
			{Field: field("moments", "day"), TimeBucket: bucket},
			{Field: field("moments", "plain"), TimeBucket: bucket},
			{Field: field("moments", "instant"), TimeBucket: bucket},
			{Field: Field{Alias: "moments", Column: "doc", JSONPath: []string{"at"}, JSONType: JSONTimestamp}, TimeBucket: bucket},
		}
	}
	// The offset changes at two o'clock on that day.
	for bucket, want := range map[TimeBucket]string{
		Day:     "2026-03-08 2026-03-08 00:00:00 2026-03-08 00:00:00-05 2026-03-07 00:00:00-05",
		Week:    "2026-03-02 2026-03-02 00:00:00 2026-03-02 00:00:00-05 2026-03-02 00:00:00-05",
		Month:   "2026-03-01 2026-03-01 00:00:00 2026-03-01 00:00:00-05 2026-03-01 00:00:00-05",
		Quarter: "2026-01-01 2026-01-01 00:00:00 2026-01-01 00:00:00-05 2026-01-01 00:00:00-05",
		Year:    "2026-01-01 2026-01-01 00:00:00 2026-01-01 00:00:00-05 2026-01-01 00:00:00-05",
	} {
		d := Definition{Source: Source{Alias: "moments", Schema: "public", Table: "moments"}, Columns: columns(bucket)}
		equal(t, string(bucket), flat(answer(t, conn, c, d, nil)), want)
	}
	d := Definition{Source: Source{Alias: "moments", Schema: "public", Table: "moments"}, Columns: columns(Hour)[1:3]}
	equal(t, "hour", flat(answer(t, conn, c, d, nil)), "2026-03-08 03:00:00 2026-03-08 03:00:00-04")
}

// TestDatesInASkippedDay has a time zone that went from 29 to 31 December 2011. A date
// has no time zone, so all three days stay different.
func TestDatesInASkippedDay(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE TABLE facts (day date, plain timestamp, days date[], span daterange, doc jsonb);
		SET TimeZone = 'Pacific/Apia';
		INSERT INTO facts SELECT day, day + time '12:00', ARRAY[day], daterange(day, day, '[]'), jsonb_build_object('day', day)
			FROM (VALUES (date '2011-12-29'), ('2011-12-30'), ('2011-12-31')) days(day)`)
	inJSON := Field{Alias: "facts", Column: "doc", JSONPath: []string{"day"}, JSONType: JSONDate}
	for _, f := range []Field{field("facts", "day"), inJSON} {
		d := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Sorts: []Sort{{}},
			Columns: []Column{{Field: f, TimeBucket: Day}, {Aggregate: Count}}}
		equal(t, "days of "+f.Column, flat(answer(t, conn, c, d, nil)), "2011-12-29 1, 2011-12-30 1, 2011-12-31 1")
	}
	for _, f := range []Filter{
		{Field: field("facts", "day"), Operator: Equals}, {Field: inJSON, Operator: Equals},
		{Field: field("facts", "plain"), Operator: Equals}, {Field: field("facts", "days"), Operator: Includes},
		{Field: field("facts", "span"), Operator: Includes},
	} {
		d := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Columns: []Column{{Field: field("facts", "day")}}}
		f.Operands = []string{"2011-12-30"}
		d.Filters = []Filter{f}
		equal(t, "fixed day in "+f.Column, flat(answer(t, conn, c, d, nil)), "2011-12-30")
		f.Operands, f.Parameter = nil, "day"
		d.Filters, d.Parameters = []Filter{f}, []Parameter{{Name: "day", Type: ParameterDate}}
		equal(t, "parameter in "+f.Column, flat(answer(t, conn, c, d, map[string]string{"day": "2011-12-30"})), "2011-12-30")
	}
}

// TestJoinedSums compares the warnings with what happens to the sums.
func TestJoinedSums(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE TABLE customers (id integer PRIMARY KEY, name text NOT NULL, credit integer, referred_by integer REFERENCES customers);
		CREATE TABLE orders (id integer PRIMARY KEY, customer_id integer REFERENCES customers, total integer);
		CREATE TABLE items (order_id integer REFERENCES orders, line integer, quantity integer, PRIMARY KEY (order_id, line));
		CREATE TABLE places (id integer PRIMARY KEY); CREATE TABLE cities () INHERITS (places);
		CREATE TABLE visits (place_id integer REFERENCES places, spent integer);
		INSERT INTO customers VALUES (1, 'a', 100, NULL), (2, 'b', 200, 1), (3, 'c', 300, 1);
		INSERT INTO orders VALUES (1, 1, 10), (2, 1, 20), (3, 2, 40), (4, NULL, 80);
		INSERT INTO items VALUES (1, 1, 1), (1, 2, 2), (3, 1, 4);
		INSERT INTO places VALUES (1); INSERT INTO cities VALUES (1); INSERT INTO visits VALUES (1, 7)`)
	total := func(table, column string) string {
		return mustRun(t, conn, "SELECT sum("+column+") FROM "+table)[0][0]
	}
	checked := 0
	for _, source := range []struct{ table, column string }{
		{"customers", "credit"}, {"orders", "total"}, {"items", "quantity"}, {"visits", "spent"},
	} {
		d := Definition{
			Source:  Source{Alias: source.table, Schema: "public", Table: source.table},
			Columns: []Column{{Field: field(source.table, source.column), Aggregate: Sum}},
		}
		for _, suggestion := range SuggestJoins(c, d) {
			d.Joins = []Join{suggestion.Join}
			changed := flat(answer(t, conn, c, d, nil)) != total(source.table, source.column)
			equal(t, source.table+" to "+suggestion.Join.Table+" multiplies", suggestion.MultipliesRows, changed)
			equal(t, source.table+" to "+suggestion.Join.Table+" warns", len(mustCompile(t, c, d).Warnings) > 0, changed)
			checked++
		}
	}
	equal(t, "number of suggestions", checked, 7)

	// Joins that lose or keep rows, by two pairs of columns, and twice the same table.
	d := Definition{
		Source: Source{Alias: "o", Schema: "public", Table: "orders"},
		Joins: []Join{
			{JoinLeft, "o", "c", "public", "customers", []string{"customer_id"}, []string{"id"}, ""},
			{JoinLeft, "c", "r", "public", "customers", []string{"referred_by"}, []string{"id"}, ""},
			{JoinLeft, "o", "i", "public", "items", []string{"id", "id"}, []string{"order_id", "line"}, ""},
		},
		Columns: []Column{{Field: field("o", "id")}, {Field: field("c", "name")}, {Field: field("r", "name")}, {Field: field("i", "quantity")}},
		Sorts:   []Sort{{Column: 1, Descending: true}, {Column: 0}},
	}
	equal(t, "left joins", flat(answer(t, conn, c, d, nil)), "3 b a NULL, 1 a NULL 1, 2 a NULL NULL, 4 NULL NULL NULL")
	d.Joins[0].Type = JoinInner
	equal(t, "inner join", flat(answer(t, conn, c, d, nil)), "3 b a NULL, 1 a NULL 1, 2 a NULL NULL")
}
