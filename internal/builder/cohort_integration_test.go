//go:build integration

package builder

import (
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// visit is a row of the table, as Go knows it. at is nil for NULL.
type visit struct {
	who     string // Empty for NULL.
	at      *time.Time
	country string
	items   int // How many rows a join finds for it.
}

// cohortStart is the first day of a week or a month, or the day itself, in UTC so that days can be counted.
func cohortStart(day time.Time, period TimeBucket) time.Time {
	day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	switch period { //nolint:exhaustive // Cohorts have no others.
	case Month:
		return day.AddDate(0, 0, 1-day.Day())
	case Week:
		return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	default:
		return day
	}
}

func cohortAfter(start time.Time, period TimeBucket, count int) time.Time {
	if period == Month {
		return start.AddDate(0, count, 0)
	}
	return start.AddDate(0, 0, 7*count)
}

// cohortsByHand calculates the result from all rows. chosen is the filter on the first time.
func cohortsByHand(visits []visit, c Cohort, zone *time.Location, today time.Time, keep func(visit) bool, chosen func(time.Time) bool) [][]string {
	type person struct {
		first   time.Time
		periods map[time.Time]bool
	}
	people := map[string]*person{}
	for _, v := range visits {
		if v.who == "" || v.at == nil || !keep(v) || cohortStart(v.at.In(zone), Day).After(today) {
			continue
		}
		p := people[v.who]
		if p == nil {
			p = &person{first: *v.at, periods: map[time.Time]bool{}}
			people[v.who] = p
		}
		if v.at.Before(p.first) {
			p.first = *v.at
		}
		p.periods[cohortStart(v.at.In(zone), c.Period)] = true
	}
	members, isChosen := map[time.Time][]*person{}, map[time.Time]bool{}
	for _, p := range people {
		start := cohortStart(p.first.In(zone), c.Period)
		members[start] = append(members[start], p)
		isChosen[start] = isChosen[start] || chosen(p.first)
	}
	var starts []time.Time
	for start := range members {
		if isChosen[start] {
			starts = append(starts, start)
		}
	}
	slices.SortFunc(starts, time.Time.Compare)
	starts = starts[max(0, len(starts)-c.Periods):]
	rows := [][]string{}
	for _, start := range starts {
		for later := range c.Periods {
			period := cohortAfter(start, c.Period, later)
			if period.After(today) {
				break
			}
			came := 0
			for _, p := range members[start] {
				if p.periods[period] {
					came++
				}
			}
			isOver := "t"
			if cohortAfter(start, c.Period, later+1).After(today) {
				isOver = "f"
			}
			size := len(members[start])
			rows = append(rows, []string{start.Format(time.DateOnly), strconv.Itoa(size), strconv.Itoa(later), strconv.Itoa(came),
				big.NewRat(int64(100*came), int64(size)).FloatString(2), isOver})
		}
	}
	return rows
}

// TestRandomCohorts compares cohorts with those that Go calculates from every row: around today, at the turns of years with 52
// and 53 weeks, and where clocks change, also at midnight.
func TestRandomCohorts(t *testing.T) {
	t.Parallel()
	r, rounds := random(t, 150)
	conn, c := database(t, `
		CREATE TABLE visits (id integer PRIMARY KEY, person text, at timestamptz, plain timestamp, day date, country text);
		CREATE TABLE items (visit_id integer NOT NULL REFERENCES visits, name text)`)
	// Governments change when clocks do, and Go and PostgreSQL do not learn it on the same day. So what is near today has a zone
	// where they never change.
	zones := []struct{ name, near string }{
		{"UTC", "2020-12-28 00:00"}, {"UTC", "2026-01-01 00:00"}, {"Europe/Rome", "2025-03-30 02:30"}, {"Europe/Rome", "2024-12-30 00:30"},
		{"America/Havana", "2025-03-09 00:30"}, {"America/Havana", "2025-11-02 00:30"}, {"Australia/Lord_Howe", "2026-04-05 01:45"}, {"Asia/Kolkata", ""}, {"Asia/Tokyo", ""}, {"UTC", ""},
	}
	cells, returned, unfinished := 0, 0, 0
	for round := range rounds {
		z := pick(r, zones)
		zone, err := time.LoadLocation(z.name)
		if err != nil {
			t.Fatal(err)
		}
		exec(t, conn, "SET TimeZone = '"+z.name+"'; TRUNCATE visits, items")
		today, err := time.Parse(time.DateOnly, mustRun(t, conn, "SELECT current_date")[0][0])
		if err != nil {
			t.Fatal(err)
		}
		near := time.Date(today.Year(), today.Month(), today.Day(), 9, 0, 0, 0, zone)
		if z.near != "" {
			if near, err = time.ParseInLocation("2006-01-02 15:04", z.near, zone); err != nil {
				t.Fatal(err)
			}
		}
		cohort := Cohort{Who: CohortColumn{"visits", "person"}, Time: CohortColumn{"visits", pick(r, []string{"at", "at", "plain", "day"})}, Period: pick(r, []TimeBucket{Week, Month}), Periods: 2 + r.IntN(13)}
		width := map[TimeBucket]int{Week: 7, Month: 30}[cohort.Period]

		// Text for the columns without a zone, which is what a clock there shows.
		visits, values, items := []visit{}, []string{}, []string{}
		for id := range 1 + r.IntN(120) {
			v := visit{who: pick(r, []string{"a", "b", "c", "d", "e", "f", "g", "h", "é", "B", "i", "j", ""}), country: pick(r, []string{"IT", "IT", "DE"}), items: r.IntN(4)}
			moment := near.AddDate(0, 0, (r.IntN(16)-13)*width+r.IntN(3)-1).Add(time.Duration(r.IntN(180)-90) * time.Minute).Truncate(time.Minute)
			at, plain, day := "NULL", "NULL", "NULL"
			if r.IntN(12) > 0 {
				at, plain, day = quoteLiteral(moment.UTC().Format(time.RFC3339)), quoteLiteral(moment.Format(time.DateTime)), quoteLiteral(moment.Format(time.DateOnly))
				switch cohort.Time.Column {
				case "plain":
					moment = time.Date(moment.Year(), moment.Month(), moment.Day(), moment.Hour(), moment.Minute(), 0, 0, time.UTC)
				case "day":
					moment = time.Date(moment.Year(), moment.Month(), moment.Day(), 0, 0, 0, 0, time.UTC)
				}
				v.at = &moment
			} else if r.IntN(3) == 0 { // It is no time either.
				at = pick(r, []string{"'infinity'", "'-infinity'"})
				plain, day = at, at
			}
			visits = append(visits, v)
			values = append(values, fmt.Sprintf("(%d, nullif('%s', ''), %s, %s, %s, '%s')", id, v.who, at, plain, day, v.country))
			for range v.items {
				items = append(items, fmt.Sprintf("(%d, 'x')", id))
			}
		}
		exec(t, conn, "INSERT INTO visits VALUES "+strings.Join(values, ", "))
		if len(items) > 0 {
			exec(t, conn, "INSERT INTO items VALUES "+strings.Join(items, ", "))
		}

		d := Definition{Source: Source{Alias: "visits", Schema: "public", Table: "visits"}, Cohort: &cohort}
		of := zone // The columns without a zone say what a clock shows.
		if cohort.Time.Column != "at" {
			of = time.UTC
		}
		chosen := func(time.Time) bool { return true }
		joined := r.IntN(3)
		if joined > 0 { // Several rows for each, or none.
			d.Joins = []Join{{Type: []JoinType{JoinLeft, JoinInner}[joined-1], LeftAlias: "visits", Alias: "items", Schema: "public", Table: "items", LeftColumns: []string{"id"}, RightColumns: []string{"visit_id"}}}
		}
		country := r.IntN(2) == 0
		if country {
			d.Filters = append(d.Filters, Filter{Field: field("visits", "country"), Operator: Equals, Operands: []string{"IT"}})
		}
		keep := func(v visit) bool { return (joined != 2 || v.items > 0) && (!country || v.country == "IT") }
		given := map[string]string{}
		if r.IntN(2) == 0 {
			from := cohortStart(near.AddDate(0, 0, -r.IntN(8*width)), Day)
			to := from.AddDate(0, 0, r.IntN(4*width))
			d.Filters = append(d.Filters, Filter{Field: field("visits", cohort.Time.Column), Operator: InPeriod, Parameter: "days"})
			d.Parameters = []Parameter{{Name: "days", Type: ParameterPeriod}}
			if r.IntN(4) > 0 { // Otherwise it has no value.
				given["days"] = from.Format(time.DateOnly) + ".." + to.Format(time.DateOnly)
				chosen = func(first time.Time) bool {
					day := cohortStart(first.In(of), Day)
					return !day.Before(from) && !day.After(to)
				}
			}
		}
		want := cohortsByHand(visits, cohort, of, today, keep, chosen)
		statement, err := mustCompile(t, c, d).Bind(given)
		if err != nil {
			t.Fatal(err)
		}
		got, err := run(t, conn, statement.SQL, statement.Values)
		if err != nil {
			t.Fatalf("round %d: %v\n%s", round, err, statement.SQL)
		}
		if !slices.EqualFunc(got, want, slices.Equal) {
			t.Fatalf("round %d in %s: %+v\n%s\n%v\ngot  %v\nwant %v", round, z.name, cohort, statement.SQL, statement.Values, got, want)
		}
		for _, row := range got {
			cells++
			if row[2] != "0" && row[3] != "0" {
				returned++
			}
			if row[5] == "f" {
				unfinished++
			}
		}
	}
	t.Logf("%d cells, %d with people who came back, %d in a period that is not over", cells, returned, unfinished)
	if returned == 0 || unfinished == 0 {
		t.Error("the rows are too few to say something")
	}
}

// TestCohortAsASource reads the result of a cohort in another question, and says its types.
func TestCohortAsASource(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE TABLE visits (person integer, at timestamp);
		INSERT INTO visits VALUES (1, '2024-01-31 23:59'), (1, '2024-02-01'), (1, '2024-04-05'), (2, '2024-01-01'), (3, '2024-02-29'), (NULL, '2023-01-01'), (4, NULL)`)
	inner := Definition{Source: Source{Alias: "visits", Schema: "public", Table: "visits"},
		Cohort: &Cohort{Who: CohortColumn{"visits", "person"}, Time: CohortColumn{"visits", "at"}, Period: Month, Periods: 4}}
	equal(t, "cohorts", mustRun(t, conn, mustCompile(t, c, inner).SQL()), [][]string{
		{"2024-01-01", "2", "0", "2", "100.00", "t"}, {"2024-01-01", "2", "1", "1", "50.00", "t"}, {"2024-01-01", "2", "2", "0", "0.00", "t"}, {"2024-01-01", "2", "3", "1", "50.00", "t"},
		{"2024-02-01", "1", "0", "1", "100.00", "t"}, {"2024-02-01", "1", "1", "0", "0.00", "t"}, {"2024-02-01", "1", "2", "0", "0.00", "t"}, {"2024-02-01", "1", "3", "0", "0.00", "t"},
	})
	outer := Definition{Source: Source{Alias: "cohorts", QuestionID: "q", Nested: &Nested{Name: "Cohorts", Definition: inner}},
		Columns: []Column{{Field: field("cohorts", CohortLater)}, {Field: field("cohorts", CohortPercent), Aggregate: Average, Label: "average"}},
		Filters: []Filter{{Field: field("cohorts", CohortIsOver), Operator: Equals, Operands: []string{"true"}}}, Sorts: []Sort{{Column: 0}}}
	rows := mustRun(t, conn, mustCompile(t, c, outer).SQL())
	if len(rows) != 4 || rows[1][0] != "1" || !strings.HasPrefix(rows[1][1], "25.0") {
		t.Errorf("read by another question: %v", rows)
	}
	types := mustRun(t, conn, "SELECT pg_typeof(cohort), pg_typeof(people_in_cohort), pg_typeof(periods_later), pg_typeof(people), pg_typeof(percent), pg_typeof(is_over) FROM ("+mustCompile(t, c, inner).SQL()+") q LIMIT 1")
	for i, column := range mustCompile(t, c, inner).results {
		equal(t, column.Name, types[0][i], column.Type)
	}
}

// TestCohortOfCitext has people whose names differ in case, in a type whose "=" PostgreSQL does not find through the search_path.
func TestCohortOfCitext(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE SCHEMA extensions; CREATE EXTENSION citext SCHEMA extensions;
		CREATE TABLE visits (email extensions.citext, day date);
		INSERT INTO visits VALUES ('ann@example.com', '2025-01-05'), ('Ann@example.com', '2025-02-05'), ('ANN@example.com', '2025-03-05')`)
	d := Definition{Source: Source{Alias: "visits", Schema: "public", Table: "visits"},
		Cohort: &Cohort{Who: CohortColumn{"visits", "email"}, Time: CohortColumn{"visits", "day"}, Period: Month, Periods: 3}}
	equal(t, "cohorts", mustRun(t, conn, mustCompile(t, c, d).SQL()), [][]string{
		{"2025-01-01", "1", "0", "1", "100.00", "t"}, {"2025-01-01", "1", "1", "1", "100.00", "t"}, {"2025-01-01", "1", "2", "1", "100.00", "t"},
	})
}
