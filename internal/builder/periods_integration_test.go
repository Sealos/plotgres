//go:build integration

package builder

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"
)

// periodsByHand are the periods that a table has rows in, and those between them.
type periodsByHand struct {
	// before is the period right before another one, if the way between both was looked at.
	before map[string]string
	// between are the periods without rows that belong in the result.
	between []string
	hasGaps bool
}

// TestRandomPeriods compares periods and changes with those that are found in another way: the
// start of the period is asked for one moment after the other. The rows have gaps of all
// lengths, wrong dates and rows without a time, in zones that change their clocks at midnight, by
// half an hour and by a whole day.
func TestRandomPeriods(t *testing.T) {
	t.Parallel()
	r, rounds := random(t, 60)
	conn, c := database(t, `CREATE TABLE visits (at timestamptz, plain timestamp, day date, place text, pages integer)`)
	// How to visit every period between two times, and how long 1,100 of them are at least.
	walk := map[TimeBucket]struct{ step, far string }{
		Hour: {"15 minutes", "1100 hours"}, Day: {"15 minutes", "1100 days"}, Week: {"6 hours", "7700 days"},
		Month: {"1 day", "34000 days"}, Quarter: {"1 day", "102000 days"}, Year: {"20 days", "402000 days"},
	}
	zones := []struct{ name, near string }{
		{"UTC", "2024-02-28 10:00"}, {"Europe/Rome", "2025-10-26 00:30"}, {"America/Havana", "2025-11-02 00:30"}, {"America/Havana", "2026-03-08 03:30"},
		{"America/Santiago", "2025-09-07 03:00"}, {"Australia/Lord_Howe", "2026-04-05 01:45"}, {"Australia/Lord_Howe", "2026-10-04 02:45"}, {"Pacific/Apia", "2011-12-29 23:30"},
	}
	filled, gaps, changes := 0, 0, 0
	for round := range rounds {
		zone, column := pick(r, zones), pick(r, []string{"at", "at", "plain", "day"})
		bucket := pick(r, []TimeBucket{Hour, Day, Week, Month, Quarter, Year})
		if column == "day" && bucket == Hour {
			bucket = Day
		}
		interval := intervals[bucket]
		exec(t, conn, fmt.Sprintf("SET TimeZone = '%s'; TRUNCATE visits", zone.name))
		position := 0
		add := func(at string) {
			exec(t, conn, fmt.Sprintf(`INSERT INTO visits SELECT v, v, v, %s, %d FROM (SELECT %s) t(v)`,
				pick(r, []string{"'a'", "'b'", "NULL"}), r.IntN(20)-5, at))
		}
		for range 1 + r.IntN(12) {
			position += pick(r, []int{0, 0, 1, 1, 2, 3, 7, 40})
			if r.IntN(12) == 0 {
				position += 998 + r.IntN(5) // Around the longest gap that is filled.
			}
			add(fmt.Sprintf("timestamptz '%s' + %d * interval '%s' + interval '%d minutes'", zone.near, position, interval, r.IntN(90)))
		}
		for _, wrong := range []string{"0001-01-01", "1900-01-01", "9999-12-31", "infinity", "-infinity", ""} {
			if r.IntN(5) == 0 {
				add("nullif('" + wrong + "', '')::timestamptz")
			}
		}

		start, moment := "date_trunc('"+string(bucket)+"', %s)", ""
		if column == "day" {
			start, moment = "date_trunc('"+string(bucket)+"', %s::timestamp)::date", "::timestamp"
		}
		of := func(sql string) string { return fmt.Sprintf(start, sql) }
		known := periodsByHand{before: map[string]string{}}
		starts := mustRun(t, conn, fmt.Sprintf("SELECT DISTINCT %s FROM visits WHERE isfinite(%s) ORDER BY 1", of(column), column))
		for i := 1; i < len(starts); i++ {
			from, to := quoteLiteral(starts[i-1][0]), quoteLiteral(starts[i][0])
			typed := map[string]string{"at": "timestamptz ", "plain": "timestamp ", "day": "date "}[column]
			from, to = typed+from, typed+to
			if mustRun(t, conn, fmt.Sprintf("SELECT %s%s - %s%s > interval '%s'", to, moment, from, moment, walk[bucket].far))[0][0] == "t" {
				known.hasGaps = true
				continue
			}
			way := mustRun(t, conn, fmt.Sprintf("SELECT p FROM (SELECT DISTINCT %s FROM generate_series(%s%s, %s%s, interval '%s') m) t(p) WHERE p > %s AND p < %s ORDER BY p",
				of("m"), from, moment, to, moment, walk[bucket].step, from, to))
			last := starts[i-1][0]
			for _, row := range way {
				known.before[row[0]] = last
				last = row[0]
			}
			known.before[starts[i][0]] = last
			if len(way)+1 > 1000 {
				known.hasGaps = true
				continue
			}
			for _, row := range way {
				known.between = append(known.between, row[0])
			}
		}

		type cell struct{ at, place string }
		type value struct{ count, sum, most *big.Rat }
		cells := map[cell]value{}
		places := map[string]bool{}
		grouped := r.IntN(3) > 0
		place := "''"
		if grouped {
			place = "place"
		}
		for _, row := range mustRun(t, conn, fmt.Sprintf("SELECT %s, %s, count(*), sum(pages), max(pages) FROM visits GROUP BY 1, 2", of(column), place)) {
			cells[cell{row[0], row[1]}] = value{number(t, row[2]), number(t, row[3]), number(t, row[4])}
			places[row[1]] = true
		}
		fill := r.IntN(4) > 0
		if fill {
			for _, row := range starts {
				known.between = append(known.between, row[0]) // For the groups that do not have it.
			}
			for _, at := range known.between {
				for name := range places {
					if _, exists := cells[cell{at, name}]; !exists {
						cells[cell{at, name}] = value{new(big.Rat), new(big.Rat), nil}
						filled++
					}
				}
			}
		}

		pages := field("visits", "pages")
		d := Definition{Source: Source{Alias: "visits", Schema: "public", Table: "visits"}, FillPeriods: fill, Columns: []Column{
			{Field: field("visits", column), TimeBucket: bucket}, {Aggregate: Count}, {Field: pages, Aggregate: Sum}, {Field: pages, Aggregate: Maximum},
			{Aggregate: Count, WindowFunction: Change}, {Field: pages, Aggregate: Sum, WindowFunction: ChangePercent}, {Field: pages, Aggregate: Maximum, WindowFunction: Change},
		}}
		if grouped {
			d.Columns = append(d.Columns, Column{Field: field("visits", "place")})
		}
		rows := answer(t, conn, c, d, nil)
		problems := []string{}
		if len(rows) != len(cells) {
			problems = append(problems, fmt.Sprintf("%d rows, want %d", len(rows), len(cells)))
		}
		for _, row := range rows {
			key := cell{at: row[0]}
			if grouped {
				key.place = row[7]
			}
			now, exists := cells[key]
			delete(cells, key)
			cells[cell{"seen " + key.at, key.place}] = now
			if !exists {
				problems = append(problems, fmt.Sprintf("%v is too much", row))
				continue
			}
			want := []*big.Rat{now.count, now.sum, now.most, nil, nil, nil}
			previous, isKnown := cells[cell{known.before[row[0]], key.place}]
			if !isKnown {
				previous, isKnown = cells[cell{"seen " + known.before[row[0]], key.place}]
			}
			if isKnown {
				changes++
				want[3] = new(big.Rat).Sub(now.count, previous.count)
				if previous.sum.Sign() != 0 {
					want[4] = new(big.Rat).Sub(now.sum, previous.sum)
					want[4].Mul(want[4].Quo(want[4], new(big.Rat).Abs(previous.sum)), big.NewRat(100, 1))
				}
				if now.most != nil && previous.most != nil {
					want[5] = new(big.Rat).Sub(now.most, previous.most)
				}
			}
			for i := range want {
				if !near(t, row[1+i], want[i]) {
					problems = append(problems, fmt.Sprintf("%v: column %d should be %v", row, 1+i, want[i]))
				}
			}
		}
		if fill {
			if got := tellsGaps(t, conn, c, d); got != known.hasGaps {
				problems = append(problems, fmt.Sprintf("the result says %t about gaps", got))
			}
			if known.hasGaps {
				gaps++
			}
		}
		if len(problems) > 0 {
			t.Fatalf("round %d, %s by %s in %s near %s, filled %t:\n%s\nrows in %v\n%s", round, column, bucket, zone.name, zone.near, fill,
				strings.Join(problems[:min(len(problems), 8)], "\n"), starts, mustCompile(t, c, d).SQL())
		}
	}
	t.Logf("%d filled, %d changes, %d results with gaps", filled, changes, gaps)
	if filled == 0 || changes == 0 || gaps == 0 {
		t.Error("the rows were too simple")
	}
}

// TestWrongDates shows that one wrong date changes nothing for the others, on both sides.
func TestWrongDates(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE TABLE visits (day date, at timestamptz); SET TimeZone = 'Europe/Rome'`)
	for _, column := range []string{"day", "at"} {
		for _, wrong := range []string{"0001-01-01", "1900-01-01", "9999-12-31"} {
			exec(t, conn, "TRUNCATE visits; INSERT INTO visits SELECT d, d FROM unnest('{2026-01-05,2026-01-06,2026-03-01,"+wrong+"}'::date[]) d")
			d := Definition{Source: Source{Alias: "visits", Schema: "public", Table: "visits"}, FillPeriods: true, Columns: []Column{
				{Field: field("visits", column), TimeBucket: Month}, {Aggregate: Count}, {Aggregate: Count, WindowFunction: Change}}}
			rows := answer(t, conn, c, d, nil)
			rows = slices.DeleteFunc(rows, func(row []string) bool {
				if strings.HasPrefix(row[0], wrong[:4]) {
					equal(t, "the wrong date", row[1:], []string{"1", "NULL"})
					return true
				}
				return false
			})
			for i := range rows {
				rows[i][0] = rows[i][0][:7]
			}
			equal(t, column+" with "+wrong, flat(rows), "2026-01 2 NULL, 2026-02 0 -2, 2026-03 1 1")
			equal(t, "says so", tellsGaps(t, conn, c, d), true)
			// Not filled, March has nothing to be compared with.
			d.FillPeriods = false
			for _, row := range answer(t, conn, c, d, nil) {
				equal(t, "not filled", row[2], "NULL")
			}
		}
	}
}

// TestTooManyPeriods has groups and periods that make more rows than are added.
func TestTooManyPeriods(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE TABLE visits (day date, place integer);
		INSERT INTO visits SELECT '2026-01-01', n FROM generate_series(1, 1000) n; INSERT INTO visits VALUES ('2028-09-26', 1), ('2026-01-02', 1)`)
	d := Definition{Source: Source{Alias: "visits", Schema: "public", Table: "visits"}, FillPeriods: true, Columns: []Column{
		{Field: field("visits", "day"), TimeBucket: Day}, {Field: field("visits", "place")}, {Aggregate: Count}, {Aggregate: Count, WindowFunction: Change}}}
	// From 1 January, 1,000 days with 1,000 places are exactly a million rows.
	equal(t, "at the limit", []any{len(answer(t, conn, c, d, nil)), tellsGaps(t, conn, c, d)}, []any{1_000_000, false})
	exec(t, conn, "INSERT INTO visits VALUES ('2026-01-02', 1001)")
	rows := answer(t, conn, c, d, nil)
	equal(t, "above it", []any{len(rows), tellsGaps(t, conn, c, d)}, []any{1003, true})
	for _, row := range rows {
		want := "NULL"
		if row[0] == "2026-01-02" && row[1] == "1" {
			want = "0"
		}
		equal(t, "change of "+row[0], row[3], want)
	}
	// With a row for each day and place nothing is missing, however many there are.
	exec(t, conn, "TRUNCATE visits; INSERT INTO visits SELECT date '2026-01-01' + n / 1001, n % 1001 FROM generate_series(0, 1001 * 1000 - 1) n")
	equal(t, "gaps in many rows", tellsGaps(t, conn, c, d), false)
}
