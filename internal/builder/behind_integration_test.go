//go:build integration

package builder

import (
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/catalog"
)

var countRows = Column{Aggregate: Count, Label: "rows"}

func group(alias, column string) Column { return Column{Field: Field{Alias: alias, Column: column}} }

func bucket(alias, column string, b TimeBucket) Column {
	return Column{Field: Field{Alias: alias, Column: column}, TimeBucket: b}
}

// idsBehind returns the values of the column id of the rows behind a part, sorted. What runs and what people see have to agree.
func idsBehind(t *testing.T, conn *pgx.Conn, c *catalog.Catalog, d Definition, part Part, values map[string]string) []string {
	t.Helper()
	d.Behind = &Behind{Part: part}
	query, err := Compile(c, d)
	if err != nil {
		t.Fatalf("compile the rows behind %+v: %v", part, err)
	}
	statement, err := query.Bind(values)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.Index(query.Columns, "id")
	ids := func(sql string, bound []string) []string {
		rows, err := run(t, conn, sql, bound)
		if err != nil {
			t.Fatalf("%v\n%s\n%q", err, sql, bound)
		}
		found := []string{}
		for _, row := range rows {
			found = append(found, row[at])
		}
		slices.Sort(found)
		return found
	}
	bound := ids(statement.SQL, statement.Values)
	if len(values) == len(d.Parameters) {
		all := maps.Clone(values)
		if all == nil {
			all = map[string]string{}
		}
		for _, g := range part.Groups {
			for _, value := range g.Values {
				all[fmt.Sprintf("clicked_%d", len(all)-len(values)+1)] = value
			}
		}
		sql, texts := question(t, query.SQL(), all)
		if shown := ids(sql, texts); !slices.Equal(shown, bound) {
			t.Errorf("the SQL that people see gives %v, and what runs %v:\n%s", shown, bound, query.SQL())
		}
	}
	for _, g := range part.Groups {
		for _, value := range g.Values {
			if len(value) > 4 && strings.Contains(statement.SQL+query.SQL(), value) {
				t.Errorf("%q is a part of the SQL: %s", value, statement.SQL)
			}
		}
	}
	return bound
}

func parseMoment(t *testing.T, text string) time.Time {
	t.Helper()
	for _, layout := range []string{"2006-01-02 15:04:05-07", "2006-01-02 15:04:05-07:00"} {
		if at, err := time.Parse(layout, text); err == nil {
			return at
		}
	}
	t.Fatalf("%q is no moment", text)
	return time.Time{}
}

func partOf(row []string, groups ...int) (part Part) {
	for _, i := range groups {
		g := PartGroup{Column: i}
		if row[i] == "NULL" {
			g.Empty = true
		} else {
			g.Values = []string{row[i]}
		}
		part.Groups = append(part.Groups, g)
	}
	return part
}

// isSameValue takes 1.0 and 1.00 for one value, as a group does.
func isSameValue(a, b string) bool {
	if a == b {
		return true
	}
	x, isNumber := new(big.Rat).SetString(a)
	y, isOther := new(big.Rat).SetString(b)
	return isNumber && isOther && x.Cmp(y) == 0
}

// checkEveryPart compares the rows behind each group of a summary with the rows that have the values of the group, and does the
// same for the filters of every next step. The groups come first in the columns. It returns how many steps there were.
func checkEveryPart(t *testing.T, conn *pgx.Conn, c *catalog.Catalog, d Definition, values map[string]string) map[StepKind]int {
	t.Helper()
	var groups []int
	list := d
	list.Columns, list.Sorts, list.RowLimit, list.FillPeriods = []Column{group(d.Source.Alias, "id")}, nil, 0, false
	for i, column := range d.Columns {
		if column.Aggregate == "" {
			groups = append(groups, i)
			column.Label = fmt.Sprint("group ", i)
			list.Columns = append(list.Columns, column)
		}
	}
	all := answer(t, conn, c, list, values)
	having := func(part Part) []string {
		ids := []string{}
		for _, row := range all {
			if !slices.ContainsFunc(part.Groups, func(g PartGroup) bool {
				value := row[1+g.Column]
				return !(value == "NULL" && g.Empty || value != "NULL" && slices.ContainsFunc(g.Values, func(other string) bool { return isSameValue(value, other) }))
			}) {
				ids = append(ids, row[0])
			}
		}
		slices.Sort(ids)
		return ids
	}
	steps := map[StepKind]int{}
	check := func(part Part) {
		t.Helper()
		want := having(part)
		if got := idsBehind(t, conn, c, d, part, values); !slices.Equal(got, want) {
			t.Errorf("behind %+v are %v, want %v", part, got, want)
		}
		found, err := Steps(c, d, part)
		if err != nil {
			t.Fatalf("steps of %+v: %v", part, err)
		}
		for _, s := range found {
			steps[s.Kind]++
			expected := want
			if s.Kind == StepOnly {
				at := slices.IndexFunc(part.Groups, func(g PartGroup) bool { return g.Column == s.Column })
				expected = having(Part{Groups: part.Groups[at : at+1]})
			}
			rows := s.Definition
			rows.Columns, rows.Sorts, rows.RowLimit, rows.FillPeriods = []Column{group(d.Source.Alias, "id")}, nil, 0, false
			got := []string{}
			for _, row := range answer(t, conn, c, rows, values) {
				got = append(got, row[0])
			}
			slices.Sort(got)
			if !slices.Equal(got, expected) {
				t.Errorf("the step %s of %+v has the rows %v, want %v; filters: %+v", s, part, got, expected, s.Definition.Filters)
			}
			answer(t, conn, c, s.Definition, values) // It runs.
		}
	}
	rows := answer(t, conn, c, d, values)
	// Each is a few queries, so of many groups some are enough. Where periods without rows are filled in, those are by far the
	// most, so both kinds are chosen on their own.
	var filled, empty []Part
	for _, row := range rows {
		if part := partOf(row, groups...); len(having(part)) > 0 {
			filled = append(filled, part)
		} else {
			empty = append(empty, part)
		}
	}
	if len(filled) == 0 {
		t.Error("no group has any rows")
	}
	for i := 0; i < len(filled); i += 1 + len(filled)/15 {
		check(filled[i])
	}
	for i := 0; i < len(empty); i += 1 + len(empty)/3 {
		check(empty[i])
	}
	// Several values of one group, as in "Other".
	if len(rows) > 2 {
		several := PartGroup{Column: groups[len(groups)-1]}
		for _, row := range rows[:min(len(rows), 9)] {
			if value := row[several.Column]; value == "NULL" {
				several.Empty = true
			} else if !slices.Contains(several.Values, value) {
				several.Values = append(several.Values, value)
			}
		}
		check(Part{Groups: []PartGroup{several}})
	}
	check(Part{})
	return steps
}

const facts = `
	CREATE TYPE mood AS ENUM ('sad', 'it''s ok');
	CREATE DOMAIN feeling AS mood;
	CREATE TABLE facts (id integer PRIMARY KEY, word text, fixed char(4), enum mood, domain feeling, truth boolean, whole bigint, exact numeric, rough real,
		day date, local timestamp, moment timestamptz, clock time, span interval, code uuid, net inet, numbers int4range, days daterange, tags text[], moods mood[], document jsonb,
		state text CHECK (state IN ('new', 'paid')), city text);
	INSERT INTO facts
	SELECT i,
		(ARRAY['', ' ', 'null', 'a''b', '{a,b}', NULL, 'É', 'x'';--'])[1 + i % 8],
		(ARRAY['a', 'ab', NULL, ''])[1 + i % 4],
		(ARRAY['sad', 'it''s ok', NULL]::mood[])[1 + i % 3], (ARRAY['sad', 'it''s ok', NULL]::mood[])[1 + i % 3],
		(ARRAY[true, false, NULL])[1 + i % 3],
		(ARRAY[9223372036854775807, -9223372036854775808, 0, NULL])[1 + i % 4],
		(ARRAY[1.0, 1.00, 0.1, 'NaN', NULL, 123456789012345678901234567890.5])[1 + i % 6],
		(ARRAY[0.1, 'NaN', 'Infinity', NULL, 1e-30, 16777217])[1 + i % 6],
		(ARRAY['2026-01-31', 'infinity', NULL, '0044-03-15 BC', '12026-01-01', '2024-02-29'])[1 + i % 6]::date,
		(ARRAY['2026-01-31 23:59:59.999999', 'infinity', NULL, '2024-02-29 00:00:00', '0044-03-15 10:00:00 BC'])[1 + i % 5]::timestamp,
		timestamptz '2026-03-28 22:30:00.5+00' + i * interval '37 minutes',
		(ARRAY['00:00', '23:59:59.5', NULL])[1 + i % 3]::time,
		(ARRAY['3 days', '1 month 2 days 03:04:05', '-1 year', NULL])[1 + i % 4]::interval,
		(ARRAY['aaaaaaaa-0000-0000-0000-00000000000a', NULL])[1 + i % 2]::uuid,
		(ARRAY['10.0.0.1', '10.0.0.0/8', '::1', NULL])[1 + i % 4]::inet,
		(ARRAY['[1,5)', 'empty', '(,3)', NULL])[1 + i % 4]::int4range, (ARRAY['[2026-01-01,2026-02-01)', NULL])[1 + i % 2]::daterange,
		(ARRAY['{}', '{a,a,NULL}', '{"null",b}', NULL, '{{a,b},{c,NULL}}'])[1 + i % 5]::text[],
		(ARRAY['{sad,NULL}', '{it''s ok,sad}', NULL])[1 + i % 3]::mood[],
		(ARRAY['{"n": 1.50, "s": "", "b": true, "d": "2026-01-31", "t": "2026-01-31T10:00:00Z"}', '{"n": "n/a", "s": null, "d": "?"}', NULL])[1 + i % 3]::jsonb,
		(ARRAY['new', 'paid', NULL])[1 + i % 3], (ARRAY['Rome', 'Oslo'])[1 + i % 2]
	FROM generate_series(1, 60) i`

// Every type that can form a group, with the values that are easy to get wrong: nothing, an empty text, a text that says null,
// infinite and very old times, numbers with other digits for the same value, and quotes.
func TestRowsBehindValuesOfEveryType(t *testing.T) {
	t.Parallel()
	conn, c := database(t, facts)
	exec(t, conn, "SET TIME ZONE 'Europe/Rome'")
	source := Source{Alias: "facts", Schema: "public", Table: "facts"}
	var columns []Column
	for _, name := range []string{"word", "fixed", "enum", "domain", "truth", "whole", "exact", "rough", "day", "local", "moment", "clock", "span", "code", "net", "numbers", "days", "tags", "moods"} {
		columns = append(columns, group("facts", name))
	}
	for _, name := range []string{"day", "local", "moment"} {
		for _, b := range []TimeBucket{Hour, Day, Week, Month, Quarter, Year} {
			if name != "day" || b != Hour {
				columns = append(columns, bucket("facts", name, b))
			}
		}
	}
	for path, kind := range map[string]JSONType{"n": JSONNumber, "s": JSONText, "b": JSONBoolean, "d": JSONDate, "t": JSONTimestamp} {
		columns = append(columns, Column{Field: Field{Alias: "facts", Column: "document", JSONPath: []string{path}, JSONType: kind, JSONLenient: true}})
	}
	steps := map[StepKind]int{}
	for _, column := range columns {
		t.Run(column.Column+" "+string(column.TimeBucket)+strings.Join(column.JSONPath, "."), func(t *testing.T) {
			for kind, count := range checkEveryPart(t, conn, c, Definition{Source: source, Columns: []Column{column, countRows}}, nil) {
				steps[kind] += count
			}
			for kind, count := range checkEveryPart(t, conn, c, Definition{Source: source, Columns: []Column{group("facts", "word"), column, countRows}}, nil) {
				steps[kind] += count
			}
		})
	}
	if steps[StepFiner] == 0 || steps[StepSplit] == 0 || steps[StepOnly] == 0 {
		t.Errorf("steps = %v", steps)
	}
}

// Moments at the edges of days where the clocks change, with the rows that a calendar on paper has for them. Years lie between
// some of them, so nearly all of the days that are filled in have no rows.
func TestRowsBehindPeriodsWhereClocksChange(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE TABLE moments (id integer PRIMARY KEY, at timestamptz);
		INSERT INTO moments VALUES
			(1, '2018-02-18 01:30:00Z'), (2, '2018-02-18 02:30:00Z'), (3, '2018-02-18 03:00:00Z'),
			(4, '2018-11-04 02:59:59Z'), (5, '2018-11-04 03:00:00Z'), (6, '2018-11-05 01:59:59.999999Z'), (7, '2018-11-05 02:00:00Z'),
			(8, '2025-03-29 23:00:00Z'), (9, '2025-03-30 21:59:59Z'), (10, '2025-03-30 22:00:00Z'),
			(11, '2025-06-14 18:29:59Z'), (12, '2025-06-14 18:30:00Z'), (13, '2025-06-15 18:29:59Z'),
			(14, '2025-11-02 04:30:00Z'), (15, '2025-11-02 05:30:00Z'), (16, '2025-11-02 06:30:00Z'), (17, '2025-11-03 04:59:59Z'), (18, '2025-11-03 05:00:00Z'),
			(19, NULL)`)
	for _, test := range []struct {
		zone   string
		bucket TimeBucket
		start  string
		ids    string
	}{
		// 23:30 is there twice.
		{"America/Sao_Paulo", Day, "2018-02-17 00:00:00-02", "1 2"},
		{"America/Sao_Paulo", Hour, "2018-02-17 23:00:00-02", "1"},
		{"America/Sao_Paulo", Hour, "2018-02-17 23:00:00-03", "2"},
		{"America/Sao_Paulo", Day, "2018-02-18 00:00:00-03", "3"},
		// This day begins at one o'clock.
		{"America/Sao_Paulo", Day, "2018-11-03 00:00:00-03", "4"},
		{"America/Sao_Paulo", Day, "2018-11-04 01:00:00-02", "5 6"},
		{"America/Sao_Paulo", Day, "2018-11-05 00:00:00-02", "7"},
		{"America/Sao_Paulo", Month, "2018-02-01 00:00:00-02", "1 2 3"},
		{"America/Sao_Paulo", Year, "2018-01-01 00:00:00-02", "1 2 3 4 5 6 7"},
		{"Europe/Rome", Day, "2025-03-30 00:00:00+01", "8 9"},
		{"Europe/Rome", Day, "2025-03-31 00:00:00+02", "10"},
		{"Europe/Rome", Week, "2025-03-24 00:00:00+01", "8 9"},
		{"Asia/Kolkata", Day, "2025-06-14 00:00:00+05:30", "11"},
		{"Asia/Kolkata", Day, "2025-06-15 00:00:00+05:30", "12 13"},
		{"America/New_York", Hour, "2025-11-02 01:00:00-04", "15"},
		{"America/New_York", Hour, "2025-11-02 01:00:00-05", "16"},
		{"America/New_York", Day, "2025-11-02 00:00:00-04", "14 15 16 17"},
		{"America/New_York", Day, "2025-11-03 00:00:00-05", "18"},
		{"America/New_York", Quarter, "2025-10-01 00:00:00-04", "14 15 16 17 18"},
		{"UTC", Day, "2025-11-02 00:00:00+00", "14 15 16"},
		{"UTC", Day, "NULL", "19"},
	} {
		t.Run(test.zone+" "+string(test.bucket)+" "+test.start, func(t *testing.T) {
			exec(t, conn, "SET TIME ZONE '"+test.zone+"'")
			d := Definition{Source: Source{Alias: "moments", Schema: "public", Table: "moments"}, FillPeriods: test.bucket != Hour, Columns: []Column{bucket("moments", "at", test.bucket), countRows}}
			rows := answer(t, conn, c, d, nil)
			at := slices.IndexFunc(rows, func(row []string) bool { return row[0] == test.start })
			if at < 0 {
				t.Fatal("there is no such period")
			}
			want := strings.Fields(test.ids)
			slices.Sort(want)
			if got := idsBehind(t, conn, c, d, partOf(rows[at], 0), nil); !slices.Equal(got, want) || rows[at][1] != fmt.Sprint(len(want)) {
				t.Errorf("the period has %s rows, and behind it are %v, want %v", rows[at][1], got, want)
			}
			checkEveryPart(t, conn, c, d, nil)
		})
	}
}

// Times around the changes of clocks, compared with a calculation in Go.
func TestRowsBehindPeriodsInTimeZones(t *testing.T) {
	t.Parallel()
	r, _ := random(t, 0)
	conn, _, sales := createSales(t, r)
	exec(t, conn, "ALTER TABLE sales ADD id serial")
	c, err := catalog.Load(t.Context(), conn.PgConn())
	if err != nil {
		t.Fatal(err)
	}
	for _, zone := range []string{"UTC", "Europe/Rome", "America/New_York", "America/Sao_Paulo", "Asia/Kolkata"} {
		exec(t, conn, "SET TIME ZONE '"+zone+"'")
		location, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range []TimeBucket{Hour, Day, Week, Month, Quarter, Year} {
			t.Run(zone+" "+string(b), func(t *testing.T) {
				d := Definition{Source: Source{Alias: "sales", Schema: "public", Table: "sales"}, FillPeriods: b != Hour,
					Columns: []Column{bucket("sales", "at", b), group("sales", "region"), countRows, {Field: field("sales", "amount"), Aggregate: Sum, WindowFunction: Change}}}
				if b == Hour {
					d.Columns[3].WindowFunction = ""
				}
				checkEveryPart(t, conn, c, d, nil)

				// The rows of a few periods, without the help of PostgreSQL. The first sale has the id 1.
				want := map[int64][]string{}
				for i, s := range sales {
					if s.at != nil {
						start := startOf(b, *s.at, location).Unix()
						want[start] = append(want[start], fmt.Sprint(i+1))
					}
				}
				d.Columns, d.FillPeriods = []Column{d.Columns[0], countRows}, false
				rows := answer(t, conn, c, d, nil)
				rows = slices.DeleteFunc(rows, func(row []string) bool { return row[0] == "NULL" })
				if len(rows) != len(want) {
					t.Errorf("there are %d periods, want %d", len(rows), len(want))
				}
				for i := 0; i < len(rows); i += 1 + len(rows)/5 {
					ids := want[parseMoment(t, rows[i][0]).Unix()]
					slices.Sort(ids)
					if got := idsBehind(t, conn, c, d, partOf(rows[i], 0), nil); !slices.Equal(got, ids) {
						t.Errorf("behind %s are %v, want %v", rows[i][0], got, ids)
					}
				}
			})
		}
	}
	// Midnight is there twice in Havana. The rows behind a day are still right.
	exec(t, conn, "INSERT INTO sales (at) SELECT timestamptz '2025-11-02 03:30:00Z' + i * interval '20 minutes' FROM generate_series(0, 9) i; SET TIME ZONE 'America/Havana'")
	d := Definition{Source: Source{Alias: "sales", Schema: "public", Table: "sales"}, Columns: []Column{bucket("sales", "at", Day), countRows}}
	for _, row := range answer(t, conn, c, d, nil) {
		if got := idsBehind(t, conn, c, d, partOf(row, 0), nil); fmt.Sprint(len(got)) != row[1] {
			t.Errorf("behind %s are %d rows, want %s", row[0], len(got), row[1])
		}
	}
}

// The filters of the question stay, however they are joined, and with parameters that have a value or none.
func TestRowsBehindKeepTheFilters(t *testing.T) {
	t.Parallel()
	conn, c := database(t, facts)
	state := func(operator Operator, group int, operands ...string) Filter {
		return Filter{Field: field("facts", "state"), Operator: operator, Operands: operands, Group: group}
	}
	city := func(group int) Filter {
		return Filter{Field: field("facts", "city"), Operator: Equals, Parameter: "city", Group: group}
	}
	for name, test := range map[string]struct {
		filters  []Filter
		matchAny bool
		hasSteps bool
	}{
		"all":                    {[]Filter{state(Equals, 0, "new"), city(0)}, false, true},
		"one of them":            {[]Filter{state(Equals, 0, "new"), city(0)}, true, true},
		"a group":                {[]Filter{state(Equals, 1, "new"), state(IsEmpty, 1), city(0)}, false, true},
		"only one group":         {[]Filter{state(Equals, 2, "new"), city(2)}, true, true},
		"one of several groups":  {[]Filter{state(Equals, 1, "new"), city(1), state(IsEmpty, 0)}, true, false},
		"a single one is enough": {[]Filter{city(0)}, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			d := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Parameters: []Parameter{{Name: "city", Type: ParameterText}},
				Columns: []Column{group("facts", "word"), group("facts", "truth"), countRows}, Filters: test.filters, MatchAny: test.matchAny}
			for _, values := range []map[string]string{{"city": "Rome"}, {}} {
				if steps := checkEveryPart(t, conn, c, d, values); (len(steps) > 0) != test.hasSteps {
					t.Errorf("steps = %v", steps)
				}
			}
		})
	}
}

func TestRowsBehindJoinsListsAndSources(t *testing.T) {
	t.Parallel()
	conn, c := database(t, facts+`;
		CREATE TABLE cities (city text PRIMARY KEY, id integer UNIQUE, land text, at date);
		INSERT INTO cities VALUES ('Rome', 1, 'IT', '2026-01-01'), ('Bern', 2, 'CH', '2026-02-01')`)
	joined := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"},
		Joins:    []Join{{Type: JoinLeft, LeftAlias: "facts", Alias: "home", Schema: "public", Table: "cities", LeftColumns: []string{"city"}, RightColumns: []string{"city"}}},
		Formulas: []Formula{{Name: "double", Operands: []FormulaOperand{{Field: field("facts", "id")}, {Operator: Times, Number: "2"}}}},
		Columns:  []Column{group("home", "land"), {Field: Field{Formula: "double"}}, countRows}}
	checkEveryPart(t, conn, c, joined, nil)
	joined.Behind = &Behind{Limit: 7}
	query, err := Compile(c, joined)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(query.Columns[len(query.Columns)-4:], ","); got != "city,home id,land,at" || !strings.HasSuffix(query.SQL(), "LIMIT 7") {
		t.Errorf("columns = %s, SQL = %s", got, query.SQL())
	}

	// A row is in the group of each of its elements, once.
	for _, column := range []string{"tags", "moods"} {
		d := Definition{Source: joined.Source, Columns: []Column{{Field: field("facts", column), EachElement: true}, countRows}}
		for _, row := range answer(t, conn, c, d, nil) {
			value := "= " + quoteLiteral(row[0])
			if row[0] == "NULL" {
				value = "IS NULL"
			}
			rows, err := run(t, conn, "SELECT count(*) FROM facts WHERE (SELECT bool_or(each "+value+") FROM unnest("+column+"::text[]) each)", nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := idsBehind(t, conn, c, d, partOf(row, 0), nil); fmt.Sprint(len(got)) != rows[0][0] {
				t.Errorf("behind %s of %s are %d rows, want %s", row[0], column, len(got), rows[0][0])
			}
		}
	}

	// The rows of another question are what that one returns, also its periods.
	inner := Definition{Source: joined.Source, Columns: []Column{group("facts", "id"), bucket("facts", "moment", Day), group("facts", "word"), countRows}}
	outer := Definition{Source: Source{Alias: "q", QuestionID: "11111111-1111-1111-1111-111111111111", Nested: &Nested{Name: "Inner", Definition: inner}},
		Columns: []Column{bucket("q", "moment_day", Week), group("q", "word"), countRows}}
	checkEveryPart(t, conn, c, outer, nil)
}

func TestPartsThatAreWrong(t *testing.T) {
	t.Parallel()
	_, c := database(t, facts)
	d := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Columns: []Column{group("facts", "word"), countRows}}
	many := make([]string, maxOperands+1)
	for name, part := range map[string]Part{
		"a calculation": {Groups: []PartGroup{{Column: 1, Values: []string{"5"}}}},
		"no column":     {Groups: []PartGroup{{Column: 2, Values: []string{"5"}}}},
		"below zero":    {Groups: []PartGroup{{Column: -1, Empty: true}}},
		"twice":         {Groups: []PartGroup{{Column: 0, Empty: true}, {Column: 0, Values: []string{"a"}}}},
		"nothing":       {Groups: []PartGroup{{Column: 0}}},
		"too many":      {Groups: []PartGroup{{Column: 0, Values: many}}},
		"a zero byte":   {Groups: []PartGroup{{Column: 0, Values: []string{"a\x00"}}}},
	} {
		d.Behind = nil
		if _, err := Steps(c, d, part); err == nil {
			t.Errorf("%s has steps", name)
		}
		d.Behind = &Behind{Part: part}
		if _, err := Compile(c, d); err == nil {
			t.Errorf("%s has rows", name)
		}
	}
	d.Columns, d.Behind = d.Columns[:1], &Behind{}
	if _, err := Compile(c, d); err == nil {
		t.Error("a list of rows has rows behind it")
	}
}

// What is offered is decided by what the schema says of the columns.
func TestStepsAreFewAndUseful(t *testing.T) {
	t.Parallel()
	_, c := database(t, `
		CREATE TYPE size AS ENUM ('s', 'm');
		CREATE TABLE customers (id integer PRIMARY KEY, name text, email text UNIQUE, country text);
		CREATE TABLE orders (id integer PRIMARY KEY, customer_id integer REFERENCES customers, number text, note text, channel text, size size, paid boolean,
			state text CHECK (state IN ('new', 'sent')), total numeric, at timestamptz)`)
	source := Source{Alias: "orders", Schema: "public", Table: "orders"}
	total := Column{Field: field("orders", "total"), Aggregate: Sum, Label: "Revenue"}
	share := total
	share.WindowFunction, share.Label = PercentOfPeriod, "Share"
	say := func(d Definition, part Part) string {
		t.Helper()
		steps, err := Steps(c, d, part)
		if err != nil {
			t.Fatal(err)
		}
		said := make([]string, len(steps))
		for i, s := range steps {
			said[i] = s.String()
		}
		return strings.Join(said, ", ")
	}
	byMonth := Definition{Source: source, Columns: []Column{bucket("orders", "at", Month), group("orders", "channel"), total, share}, RowLimit: 10}
	part := Part{Groups: []PartGroup{{Column: 0, Values: []string{"2026-01-01 00:00:00+00"}}, {Column: 1, Values: []string{"web"}}}}
	if got := say(byMonth, part); got != "finer day, split size, split state, split paid, only, only" {
		t.Errorf("steps = %s", got)
	}
	steps, err := Steps(c, byMonth, part)
	if err != nil {
		t.Fatal(err)
	}
	if d := steps[0].Definition; len(d.Columns) != 2 || d.Columns[0].TimeBucket != Day || d.Columns[1].Label != "Revenue" || d.RowLimit != 0 ||
		fmt.Sprint(d.Filters) != fmt.Sprint([]Filter{{Field: field("orders", "at"), Operator: Between, Operands: []string{"2026-01-01", "2026-01-31"}},
			{Field: field("orders", "channel"), Operator: Equals, Operands: []string{"web"}}}) {
		t.Errorf("the finer period is %+v", d)
	}
	// A step that would do nothing is not there: the filter on the state leaves only one.
	byMonth.Filters = []Filter{{Field: field("orders", "state"), Operator: Equals, Operands: []string{"new"}}}
	byMonth.Joins = []Join{{Type: JoinInner, LeftAlias: "orders", Alias: "customers", Schema: "public", Table: "customers", LeftColumns: []string{"customer_id"}, RightColumns: []string{"id"}}}
	if got := say(byMonth, part); got != "finer day, split size, split paid, split country, only, only" {
		t.Errorf("steps = %s", got)
	}
	// So does one with a single value of several, also if it comes from a parameter. One without a value does nothing.
	for _, test := range []struct {
		name    string
		filter  Filter
		given   []string
		any     bool
		hasSize bool
	}{
		{"one of a list", Filter{Operator: In, Operands: []string{"s"}}, nil, false, false},
		{"two of a list", Filter{Operator: In, Operands: []string{"s", "m"}}, nil, false, true},
		{"one twice", Filter{Operator: In, Parameter: "p"}, []string{"s", "s"}, false, false},
		{"two", Filter{Operator: In, Parameter: "p"}, []string{"s", "m"}, false, true},
		{"none", Filter{Operator: In, Parameter: "p"}, nil, false, true},
		{"no value", Filter{Operator: IsEmpty}, nil, false, false},
		{"all but one", Filter{Operator: NotIn, Operands: []string{"s"}}, nil, false, true},
		{"one, or something else", Filter{Operator: In, Operands: []string{"s"}}, nil, true, true},
	} {
		test.filter.Field = field("orders", "size")
		d := Definition{Source: source, Columns: []Column{group("orders", "channel"), total}, Filters: []Filter{test.filter}, MatchAny: test.any,
			Parameters: []Parameter{{Name: "p", Type: ParameterText, Multiple: true, Values: test.given}}}
		if test.any {
			d.Filters = append(d.Filters, Filter{Field: field("orders", "paid"), Operator: Equals, Operands: []string{"true"}})
		}
		if test.filter.Parameter == "" {
			d.Parameters = nil
		}
		if got := say(d, Part{Groups: []PartGroup{{Column: 0, Values: []string{"web"}}}}); strings.Contains(got, "split size") != test.hasSize {
			t.Errorf("%s: steps = %s", test.name, got)
		}
	}
	// Of a single number, there is nothing to fix.
	if got := say(Definition{Source: source, Columns: []Column{total}}, Part{}); got != "split size, split state, split paid" {
		t.Errorf("steps = %s", got)
	}
	list := Definition{Source: source, Columns: []Column{group("orders", "channel"), group("orders", "note")}}
	if got := say(list, Part{Groups: []PartGroup{{Column: 0, Empty: true}}}); got != "only" {
		t.Errorf("steps = %s", got)
	}
}
