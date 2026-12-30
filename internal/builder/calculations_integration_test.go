//go:build integration

package builder

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/catalog"
)

// TestPeriodsWithoutRows compares the periods with those that some moment between the
// first and the last row is in. The zones change their clocks at midnight, by half an
// hour, and by leaving out a whole day.
func TestPeriodsWithoutRows(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE TABLE visits (at timestamptz, plain timestamp, day date, pages integer);`)
	source := Source{Alias: "visits", Schema: "public", Table: "visits"}
	for _, zone := range []struct{ name, from, to string }{
		{"UTC", "2024-01-30 10:00", "2025-03-02 10:00"},
		{"Europe/Rome", "2025-10-20 23:30", "2026-04-02 02:30"},
		{"America/Havana", "2025-10-30 00:30", "2026-03-20 01:30"},
		{"America/Santiago", "2025-03-30 00:00", "2025-09-12 03:00"},
		{"Australia/Lord_Howe", "2026-04-02 01:45", "2026-10-06 02:15"},
		{"Pacific/Apia", "2011-12-20 05:00", "2012-01-20 05:00"},
	} {
		exec(t, conn, fmt.Sprintf(`SET TimeZone = '%s'; TRUNCATE visits;
			INSERT INTO visits SELECT at, at, at, n FROM (VALUES (timestamptz '%s', 1), (timestamptz '%[2]s' + interval '40 hours', 2), (timestamptz '%[3]s', 3)) v(at, n);
			-- No gap is longer than 1,000 hours.
			INSERT INTO visits SELECT at, at, at, 5 FROM generate_series(timestamptz '%[2]s', '%[3]s', interval '30 days') at;
			INSERT INTO visits VALUES (NULL, NULL, NULL, 4)`, zone.name, zone.from, zone.to))
		for _, column := range []string{"at", "plain", "day"} {
			for _, bucket := range []TimeBucket{Hour, Day, Week, Month, Quarter, Year} {
				if column == "day" && bucket == Hour {
					continue
				}
				d := Definition{Source: source, FillPeriods: true, Sorts: []Sort{{}},
					Columns: []Column{{Field: field("visits", column), TimeBucket: bucket}, {Aggregate: Count}, {Field: field("visits", "pages"), Aggregate: Sum}, {Field: field("visits", "pages"), Aggregate: Maximum}}}
				cast := map[string]string{"at": "", "plain": "", "day": "::date"}[column]
				typed := map[string]string{"at": "", "plain": "", "day": "::timestamp"}[column]
				start := fmt.Sprintf("date_trunc('%s', %%s%s)%s", bucket, typed, cast)
				byHand := mustRun(t, conn, fmt.Sprintf(`
					SELECT p.period, coalesce(n, 0), CASE WHEN n IS NULL THEN 0 ELSE pages END, most
					FROM (SELECT DISTINCT %s AS period FROM (SELECT min(%[2]s) AS a, max(%[2]s) AS b FROM visits) s,
						generate_series(a%[3]s, b%[3]s, interval '15 minutes') moment UNION SELECT NULL) p
					LEFT JOIN (SELECT %[4]s AS period, count(*) AS n, sum(pages) AS pages, max(pages) AS most FROM visits GROUP BY 1) r
						ON r.period IS NOT DISTINCT FROM p.period
					ORDER BY p.period`, fmt.Sprintf(start, "moment"), column, typed, fmt.Sprintf(start, column)))
				got := strings.Split(flat(answer(t, conn, c, d, nil)), ", ")
				want := strings.Split(flat(byHand), ", ")
				for _, row := range got {
					if !slices.Contains(want, row) {
						t.Errorf("%s by %s in %s: %s is too much", column, bucket, zone.name, row)
					}
				}
				for _, row := range want {
					if !slices.Contains(got, row) {
						t.Errorf("%s by %s in %s: %s is missing", column, bucket, zone.name, row)
					}
				}
				equal(t, "number of rows", len(got), len(want))
			}
		}
	}

	exec(t, conn, "SET TimeZone = 'UTC'; TRUNCATE visits; INSERT INTO visits VALUES ('infinity', '-infinity', 'infinity', 1)")
	for _, column := range []string{"at", "plain", "day"} {
		d := Definition{Source: source, FillPeriods: true, Columns: []Column{{Field: field("visits", column), TimeBucket: Day}, {Aggregate: Count}}}
		equal(t, "only infinity", len(answer(t, conn, c, d, nil)), 1)
	}
	exec(t, conn, "TRUNCATE visits")
	d := Definition{Source: source, FillPeriods: true, Columns: []Column{{Field: field("visits", "at"), TimeBucket: Hour}, {Aggregate: Count}}}
	equal(t, "no rows", answer(t, conn, c, d, nil), [][]string{})
}

// TestCalculationsByHand compares every calculation, with and without other groups and
// missing periods, with SQL that a person would write.
func TestCalculationsByHand(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE SCHEMA "My shop";
		CREATE TABLE "My shop"."Sales" (day date, "Region" text, amount numeric, score double precision, level smallint);
		INSERT INTO "My shop"."Sales" VALUES
			('2026-01-05', 'n', 10, 1.5, -32768), ('2026-01-20', 'n', 5, 2, 5), ('2026-01-31', 's', 100, -4, 7),
			('2026-02-01', 's', NULL, NULL, NULL), ('2026-04-01', 'n', 1, 0, 3), ('2026-04-02', 's', 50, 3, 32767),
			('2026-05-02', NULL, -20, 3, 1), ('2026-05-03', 's', 1, 3, 1), ('2026-05-03', 'n', 1, 2, 1), (NULL, 'n', 7, 1, 2);`)
	source := Source{Alias: "Sales", Schema: "My shop", Table: "Sales"}
	month := Column{Field: field("Sales", "day"), TimeBucket: Month}
	region := Column{Field: field("Sales", "Region")}
	for _, value := range []struct {
		column Column
		sql    string
		zero   bool // in a period without rows
	}{
		{Column{Aggregate: Count}, "count(*)", true},
		{Column{Field: field("Sales", "amount"), Aggregate: Sum}, "sum(amount)", true},
		{Column{Field: field("Sales", "score"), Aggregate: Sum}, "sum(score)", true},
		{Column{Field: field("Sales", "amount"), Aggregate: Average}, "avg(amount)", false},
		{Column{Field: field("Sales", "level"), Aggregate: Minimum}, "min(level)", false},
	} {
		for _, groups := range [][]Column{{month}, {month, region}, {region}} {
			for _, fill := range []bool{false, true} {
				hasMonth := groups[0].TimeBucket != ""
				if fill && !hasMonth {
					continue
				}
				of := "1"
				if len(groups) == 2 || !hasMonth {
					of = `"Region"`
				}
				at := "NULL::date"
				if hasMonth {
					at = "date_trunc('month', day)::date"
				}
				base := fmt.Sprintf(`SELECT %s AS at, %s::text AS region, (%s)::numeric AS v FROM "My shop"."Sales" GROUP BY 1, 2`, at, of, value.sql)
				if fill {
					empty := "NULL::numeric"
					if value.zero {
						empty = "0"
					}
					base = fmt.Sprintf(`WITH b AS (%s) SELECT * FROM b UNION ALL SELECT m::date, r.region, %s
						FROM generate_series(date '2026-01-01', date '2026-05-01', '1 month') m, (SELECT DISTINCT region FROM b) r
						WHERE NOT EXISTS (SELECT FROM b WHERE b.at = m::date AND b.region IS NOT DISTINCT FROM r.region)`, base, empty)
				}
				// Correlated subqueries, and no window function.
				before := `(SELECT p.v FROM base p WHERE p.region IS NOT DISTINCT FROM b.region AND p.at = (b.at - interval '1 month')::date)`
				peers := "true"
				if len(groups) == 2 {
					peers = "p.at IS NOT DISTINCT FROM b.at"
				}
				byHand := map[WindowFunction]string{
					"":              "v",
					RunningTotal:    "(SELECT sum(p.v) FROM base p WHERE p.region IS NOT DISTINCT FROM b.region AND (p.at <= b.at OR b.at IS NULL))",
					Change:          "v - " + before,
					ChangePercent:   "100 * (v - " + before + ") / nullif(abs(" + before + "), 0)",
					PercentOfTotal:  "100 * v / nullif((SELECT sum(v) FROM base), 0)",
					PercentOfPeriod: "100 * v / nullif((SELECT sum(p.v) FROM base p WHERE p.at IS NOT DISTINCT FROM b.at), 0)",
					Rank:            "CASE WHEN v IS NOT NULL THEN 1 + (SELECT count(*) FROM base p WHERE p.v > b.v AND " + peers + ") END",
				}
				options := OptionsForRows()
				if value.column.Column != "" {
					column, _ := findColumn(findTable(c, "My shop", "Sales"), value.column.Column)
					options = OptionsForColumn(c, column).Aggregates
				}
				offered := options[slices.IndexFunc(options, func(o AggregateOption) bool { return o.Aggregate == value.column.Aggregate })].WindowFunctions
				for _, window := range append([]WindowFunction{""}, offered...) {
					if !hasMonth && (window == RunningTotal || window == Change || window == ChangePercent) || window == PercentOfPeriod && len(groups) < 2 {
						continue
					}
					column := value.column
					column.WindowFunction = window
					d := Definition{Source: source, Columns: append(slices.Clone(groups), column), FillPeriods: fill}
					rows := answer(t, conn, c, d, nil)
					keys := []string{}
					if hasMonth {
						keys = append(keys, "at")
					}
					if len(groups) == 2 || !hasMonth {
						keys = append(keys, "region")
					}
					// Numbers as fractions, because each way of writing it rounds at another digit.
					want := mustRun(t, conn, fmt.Sprintf("WITH base AS (%s) SELECT %s, %s FROM base b", base, strings.Join(keys, ", "), byHand[window]))
					rows, want = sorted(rows), sorted(want)
					name := fmt.Sprintf("%s %s for %d groups, filled %t", value.sql, window, len(groups), fill)
					if len(rows) != len(want) {
						t.Errorf("%s: %v, want %v", name, rows, want)
						continue
					}
					for i := range rows {
						last := len(rows[i]) - 1
						equal(t, name, rows[i][:last], want[i][:last])
						if want[i][last] == "NULL" && rows[i][last] != "NULL" || want[i][last] != "NULL" && !near(t, rows[i][last], number(t, want[i][last])) {
							t.Errorf("%s: %v, want %v", name, rows[i], want[i])
						}
					}
				}
			}
		}
	}
}

// TestEachElement counts the rows for each value of a list.
func TestEachElement(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE TYPE mood AS ENUM ('sad', 'good');
		CREATE DOMAIN moods AS mood[];
		CREATE TABLE posts (id integer PRIMARY KEY, tags text[], feels moods, day date);
		CREATE TABLE replies (post integer REFERENCES posts, words integer);
		INSERT INTO posts VALUES (1, '{a,b}', '{good,sad}', '2026-01-01'), (2, '{a,a}', '{sad}', '2026-03-01'), (3, '{}', NULL, '2026-03-01'), (4, '{NULL,b}', '{}', '2026-01-01');
		INSERT INTO replies VALUES (1, 10), (1, 5), (2, 1);
		CREATE TABLE element (day date, tags text[], value integer, value_ integer);
		INSERT INTO element VALUES ('2026-01-01', '{a,b}', 2, 1), ('2027-01-01', '{a}', 3, 1)`)
	source := Source{Alias: "posts", Schema: "public", Table: "posts"}
	tag := Column{Field: field("posts", "tags"), EachElement: true}
	d := Definition{Source: source, Columns: []Column{tag, {Aggregate: Count}, {Field: field("posts", "id"), Aggregate: CountDistinct}}, Sorts: []Sort{{}}}
	equal(t, "tags", flat(answer(t, conn, c, d, nil)), "a 3 2, b 2 2, NULL 1 1")
	equal(t, "by hand", answer(t, conn, c, d, nil),
		mustRun(t, conn, "SELECT tag, count(*), count(DISTINCT id) FROM posts CROSS JOIN LATERAL unnest(tags) tag GROUP BY tag ORDER BY tag"))
	// The order of an enum is that of its type, not of the alphabet.
	d.Columns = []Column{{Field: field("posts", "feels"), EachElement: true}, {Aggregate: Count}}
	equal(t, "domain over a list of an enum", flat(answer(t, conn, c, d, nil)), "sad 2, good 1")
	d = Definition{Source: source, FillPeriods: true, Sorts: []Sort{{Column: 1}, {}}, Columns: []Column{
		{Field: field("posts", "day"), TimeBucket: Month}, tag, {Aggregate: Count}, {Aggregate: Count, WindowFunction: Change}}}
	equal(t, "for each month", flat(answer(t, conn, c, d, nil)), "2026-01-01 a 1 NULL, 2026-02-01 a 0 -1, 2026-03-01 a 2 2, "+
		"2026-01-01 b 2 NULL, 2026-02-01 b 0 -2, 2026-03-01 b 0 0, 2026-01-01 NULL 1 NULL, 2026-02-01 NULL 0 -1, 2026-03-01 NULL 0 0")
	d = Definition{Source: source, Joins: []Join{{JoinInner, "posts", "replies", "public", "replies", []string{"id"}, []string{"post"}, ""}}, Sorts: []Sort{{}},
		Columns: []Column{tag, {Field: field("replies", "words"), Aggregate: Sum}}}
	equal(t, "joined", flat(answer(t, conn, c, d, nil)), "a 17, b 15")
	// Each value of the list is compared with itself in the period before.
	d = Definition{Source: source, Sorts: []Sort{{Column: 1}, {}}, Columns: []Column{
		{Field: field("posts", "day"), TimeBucket: Year}, tag, {Aggregate: Count, WindowFunction: RunningTotal}, {Aggregate: Count, WindowFunction: Change}, {Aggregate: Count, WindowFunction: PercentOfPeriod}}}
	equal(t, "compared", flat(answer(t, conn, c, d, nil)), "2026-01-01 a 3 NULL 50.0000000000000000, 2026-01-01 b 2 NULL 33.3333333333333333, 2026-01-01 NULL 1 NULL 16.6666666666666667")
	// The name that this needs in FROM can be that of a table.
	d.Source.Alias = "element"
	d.Columns = []Column{{Field: field("element", "day"), TimeBucket: Year}, {Field: field("element", "tags"), EachElement: true}, {Aggregate: Count, WindowFunction: RunningTotal}}
	equal(t, "with the name of an alias", flat(answer(t, conn, c, d, nil)), "2026-01-01 a 3, 2026-01-01 b 2, 2026-01-01 NULL 1")
	// So can those of a table and of its columns, also in a question that is read.
	d = Definition{Source: Source{Alias: "e", Schema: "public", Table: "element"}, Sorts: []Sort{{Column: 1}, {}}, Columns: []Column{
		{Field: field("e", "day"), TimeBucket: Year}, {Field: field("e", "tags"), EachElement: true}, {Field: field("e", "value"), Aggregate: Sum, WindowFunction: RunningTotal}},
		Filters: []Filter{{Field: field("e", "value"), Operator: GreaterOrEqual, Operands: []string{"1"}}}}
	const totals = "2026-01-01 a 2, 2027-01-01 a 5, 2026-01-01 b 2"
	equal(t, "with the names of a table", flat(answer(t, conn, c, d, nil)), totals)
	inner := Definition{Source: d.Source, Columns: []Column{{Field: field("e", "day")}, {Field: field("e", "tags")}, {Field: field("e", "value")}}}
	d.Source = Source{Alias: "e", QuestionID: "nested", Nested: &Nested{Name: "Nested", Definition: inner}}
	equal(t, "with the names of a question", flat(answer(t, conn, c, d, nil)), totals)
}

// jsonTexts are read as every type. PostgreSQL itself says which of them are right.
var jsonTexts = []string{
	"12", "-1.5", "+3", "1e3", "1E-5", ".5", "5.", ".", "", " 7 ", "n/a", "NaN", "Infinity", "1,5", "0x10", "1_000", "--3", "1e", "1e9999", "0",
	strings.Repeat("9", 255), strings.Repeat("9", 140_000), "0." + strings.Repeat("1", 20_000), "1e999", "12\n", "12;", "'", `\`,
	"true", "False", "yes", "no", "on", "off", "t", "f", "y", "n", "1", "tr", "2", " TRUE ", "truetrue",
	"2026-01-31", "2026-02-30", "2024-02-29", "2023-02-29", "1900-02-29", "2000-02-29", "0000-01-01", "0001-01-01", "0004-02-29", "9999-12-31", "2026-1-5",
	"12026-01-01", "2026-13-01", "2026-00-10", "2026-01-00", "2026-04-31", "2026-06-30", "2026/01/31", "2026-01-31abc", "2026-01-311", "today", "now", "epoch", "infinity", "allballs",
	"2026-01-31T08:30:00Z", "2026-01-31 08:30", "2026-01-31t08:30z", "2026-01-31T25:00", "2026-01-31T08:60", "2026-01-31T23:59:59.123456+05:30",
	"2026-01-31T08:30:00+0100", "2026-01-31 08:30 -01", "2026-03-29 02:30", "2026-10-25 02:30", "2026-01-31T", "2026-01-31 Europe/Rome", "9999-12-31T23:59:59-14", "0001-01-01T00:00+14",
}

// TestJSONThatDoesNotFit reads everything as every type. Nothing fails, on every version of
// PostgreSQL, and what is not empty is what a cast gives.
func TestJSONThatDoesNotFit(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE TABLE facts (id integer PRIMARY KEY, doc jsonb, old json)`)
	exec(t, conn, "SET TimeZone = 'Europe/Rome'")
	for i, text := range jsonTexts {
		if _, err := conn.Exec(t.Context(), `INSERT INTO facts SELECT $1, jsonb_build_object('v', $2::text), json_build_object('v', $2::text)`, i, text); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, conn, `INSERT INTO facts SELECT 1000 + n, v, v FROM unnest(ARRAY['{"v": 1.50}', '{"v": true}', '{"v": null}', '{"v": [1]}', '{"v": {"a": 1}}', '{}', '[]', '1', 'null', '{"v": 1e300}', NULL]::jsonb[]) WITH ORDINALITY u(v, n)`)
	// By hand: a function that catches the error of the cast.
	exec(t, conn, `CREATE FUNCTION cast_or_null(value text, type text) RETURNS text LANGUAGE plpgsql AS $$
		DECLARE result text; BEGIN EXECUTE format('SELECT ($1::%s)::text', type) INTO result USING value; RETURN result; EXCEPTION WHEN OTHERS THEN RETURN NULL; END $$`)
	// The cast reads these, and we do not: words and forms that are no data, and numbers too long.
	stricter := map[JSONType][]string{
		JSONNumber:    {"NaN", "Infinity", "infinity", "0x10", "1_000", "12\n", "1e9999"},
		JSONBoolean:   {"tr"},
		JSONDate:      {"2026-1-5", "12026-01-01", "2026/01/31", "today", "now", "epoch", "infinity", "Infinity", "2026-01-31 Europe/Rome"},
		JSONTimestamp: {"2026-1-5", "12026-01-01", "2026/01/31", "today", "now", "epoch", "infinity", "Infinity", "2026-01-31T", "2026-01-31 Europe/Rome"},
	}
	// Only the day is read, so the time after it can be wrong.
	wrongTimes := []string{"2026-01-31T25:00", "2026-01-31T08:60"}
	types := map[JSONType]string{JSONNumber: "numeric", JSONBoolean: "boolean", JSONDate: "date", JSONTimestamp: "timestamptz"}
	for jsonType, typeName := range types {
		for _, column := range []string{"doc", "old"} {
			f := Field{Alias: "facts", Column: column, JSONPath: []string{"v"}, JSONType: jsonType, JSONLenient: true}
			d := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Columns: []Column{{Field: field("facts", "id")}, {Field: f}}, Sorts: []Sort{{}}}
			got := answer(t, conn, c, d, nil)
			want := mustRun(t, conn, fmt.Sprintf("SELECT id, cast_or_null(%s ->> 'v', '%s'), left(%[1]s ->> 'v', 300) FROM facts ORDER BY id", column, typeName))
			fits := 0
			for i, row := range got {
				if row[1] == "t" || row[1] == "f" { // As a text, a boolean is written in full.
					row[1] = map[string]string{"t": "true", "f": "false"}[row[1]]
				}
				if row[1] != "NULL" {
					fits++
				}
				tooLong := jsonType == JSONNumber && len(want[i][2]) > 255
				if jsonType == JSONDate && slices.Contains(wrongTimes, want[i][2]) {
					want[i][1] = "2026-01-31"
				}
				isStricter := row[1] == "NULL" && (tooLong || slices.Contains(stricter[jsonType], want[i][2]))
				if row[1] != want[i][1] && !isStricter {
					t.Errorf("%s as %s: %.80q, want %.80q", want[i][2], jsonType, row[1], want[i][1])
				}
			}
			if fits < 5 {
				t.Errorf("only %d values are a %s", fits, jsonType)
			}
			d.Columns = []Column{{Field: f, Aggregate: Count}}
			if options := OptionsForJSON(jsonType); len(options.TimeBuckets) > 0 {
				d.Columns = append([]Column{{Field: f, TimeBucket: Year}}, d.Columns...)
			} else if jsonType == JSONNumber {
				d.Columns = append(d.Columns, Column{Field: f, Aggregate: Sum})
			}
			for _, operator := range []Operator{NotEquals, IsEmpty} {
				d.Filters = []Filter{{Field: f, Operator: operator}}
				if operator == NotEquals {
					d.Filters[0].Operands = []string{map[JSONType]string{JSONNumber: "12", JSONBoolean: "true", JSONDate: "2026-01-31", JSONTimestamp: "2026-01-31"}[jsonType]}
				}
				if rows := answer(t, conn, c, d, nil); len(rows) == 0 {
					t.Errorf("%s %s: no rows", jsonType, operator)
				}
			}
		}
	}
	equal(t, "categories", jsonTypes[JSONNumber].category, catalog.CategoryNumber)
}

// TestSuggestedTypesKeepTheirPromise compares how many values of a key do not fit a type with how
// many are empty when they are read as it.
func TestSuggestedTypesKeepTheirPromise(t *testing.T) {
	t.Parallel()
	r, _ := random(t, 1)
	conn, c := database(t, `CREATE TABLE facts (doc jsonb, old json)`)
	const keys = 30
	for range 40 {
		document := map[string]any{}
		for i := range keys {
			document[itoa(i)+" of"] = pick(r, []any{nil, 1.5, true, pick(r, jsonTexts), pick(r, jsonTexts), jsonTexts[i], jsonTexts[len(jsonTexts)-1-i], []int{1}})
		}
		if _, err := conn.Exec(t.Context(), "INSERT INTO facts VALUES ($1::jsonb, $1::jsonb::text::json)", document); err != nil {
			t.Fatal(err)
		}
	}
	for _, column := range []string{"doc", "old"} {
		found, err := catalog.LoadJSONKeys(t.Context(), conn.PgConn(), nil, "public", "facts", column, nil)
		if err != nil || len(found.Keys) != keys {
			t.Fatalf("%d keys: %v", len(found.Keys), err)
		}
		for _, key := range found.Keys {
			d := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"}}
			for _, jsonType := range JSONTypes() {
				f := Field{Alias: "facts", Column: column, JSONPath: []string{key.Key}, JSONType: jsonType, JSONLenient: jsonType != JSONText}
				d.Columns = append(d.Columns, Column{Field: f, Aggregate: Count})
			}
			unfit := []int64{0, key.Unfit.Number, key.Unfit.Boolean, key.Unfit.Date, key.Unfit.Timestamp}
			for i, fits := range answer(t, conn, c, d, nil)[0] {
				if fits != itoa(int(key.Values-unfit[i])) {
					t.Errorf("%s in %s: %s of %d values are a %s, but %d should not be", key.Key, column, fits, key.Values, JSONTypes()[i], unfit[i])
				}
			}
		}
	}
}
