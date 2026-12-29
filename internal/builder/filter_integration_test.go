//go:build integration

package builder

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/catalog"
)

// hostileTexts could end a literal, a pattern, a placeholder or a comment.
var hostileTexts = []string{
	"", " ", "'", "''", `"`, `\`, `\\`, `\'`, "%", "_", `\%`, "100%", "100x", "a_b", "axb", "$1", "{{p}}", "}}", "--", "/*", "*/",
	";", "' OR true --", `\' OR true --`, "$$", "E'", "NULL", "null", "{a,b}", "a\nb", "a\tb", "É", "é", "İ", "ß", "SS", "日本語", "🐘",
	"Robert'); DROP TABLE facts; --",
}

// TestTextFilters compares every operator with its meaning, for every pair of a
// stored and a searched text.
func TestTextFilters(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE TABLE facts (id integer PRIMARY KEY, text text, varchar varchar(50), document jsonb)`)
	for i, text := range hostileTexts {
		if _, err := conn.Exec(t.Context(), `INSERT INTO facts VALUES ($1, $2::text, $2::text, jsonb_build_object('it''s "\ {{p}}', $2::text))`, i, text); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, conn, "INSERT INTO facts VALUES (-1)")
	// The database decides what lower case is, but not what contains means.
	lowerRows, err := run(t, conn, "SELECT lower(text) FROM facts WHERE id >= 0 ORDER BY id", nil)
	if err != nil {
		t.Fatal(err)
	}
	lower := func(i int) string { return lowerRows[i][0] }
	matches := map[Operator]func(stored, searched int) bool{
		Equals:      func(a, b int) bool { return hostileTexts[a] == hostileTexts[b] },
		NotEquals:   func(a, b int) bool { return hostileTexts[a] != hostileTexts[b] },
		In:          func(a, b int) bool { return hostileTexts[a] == hostileTexts[b] },
		NotIn:       func(a, b int) bool { return hostileTexts[a] != hostileTexts[b] },
		Contains:    func(a, b int) bool { return strings.Contains(lower(a), lower(b)) },
		NotContains: func(a, b int) bool { return !strings.Contains(lower(a), lower(b)) },
		StartsWith:  func(a, b int) bool { return strings.HasPrefix(lower(a), lower(b)) },
		EndsWith:    func(a, b int) bool { return strings.HasSuffix(lower(a), lower(b)) },
	}
	ways := []string{"SET standard_conforming_strings = on"}
	if mustRun(t, conn, "SHOW server_version_num")[0][0] < "190000" { // Later versions know no other way.
		ways = append(ways, "SET standard_conforming_strings = off; SET backslash_quote = off; SET escape_string_warning = off")
	}
	for _, way := range ways {
		exec(t, conn, way)
		for _, f := range []Field{field("facts", "text"), field("facts", "varchar"), field("facts", "document", `it's "\ {{p}}`)} {
			for operator, match := range matches {
				for searched, text := range hostileTexts {
					want := ""
					if operator == NotEquals || operator == NotIn || operator == NotContains {
						want = "-1"
					}
					for stored := range hostileTexts {
						if match(stored, searched) {
							want += " " + itoa(stored)
						}
					}
					d := Definition{
						Source:  Source{Alias: "facts", Schema: "public", Table: "facts"},
						Columns: []Column{{Field: field("facts", "id")}},
						Filters: []Filter{{Field: f, Operator: operator, Operands: []string{text}}},
						Sorts:   []Sort{{}},
					}
					check := func(values map[string]string) {
						t.Helper()
						got := strings.ReplaceAll(flat(answer(t, conn, c, d, values)), ",", "")
						if got != strings.TrimSpace(want) {
							t.Errorf("%s %s %q (%v): got %s, want %s", f.Column, operator, text, values, got, want)
						}
					}
					check(nil)
					if operator != In && operator != NotIn {
						d.Filters[0].Operands, d.Filters[0].Parameter = nil, "p"
						d.Parameters = []Parameter{{Name: "p", Type: ParameterText}}
						check(map[string]string{"p": text})
					}
				}
			}
		}
	}
}

// TestTextFiltersWithCollations has columns whose lower case is not that of the
// database. A fixed value and a parameter must find the same rows.
func TestTextFiltersWithCollations(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE COLLATION any_accent (provider = icu, locale = 'und-u-ks-level1', deterministic = false);
		CREATE DOMAIN turkish AS text COLLATE "tr-x-icu";
		CREATE TABLE facts (id integer PRIMARY KEY, tr text COLLATE "tr-x-icu", el varchar(20) COLLATE "el-x-icu",
			ascii text COLLATE "C", domain turkish, code char(5) COLLATE "tr-x-icu", loose text COLLATE any_accent)`)
	words := []string{"I", "ı", "İ", "i", "DIŞ", "dış", "diş", "É", "é", "ΟΔΟΣ", "οδος", "οδοσ", "Σ", `0%_\!`, "!", `\`}
	for i, word := range words {
		if _, err := conn.Exec(t.Context(), "INSERT INTO facts SELECT $1, w, w, w, w, w, w FROM (SELECT $2::text) w(w)", i, word); err != nil {
			t.Fatal(err)
		}
	}
	for _, column := range []string{"tr", "el", "ascii", "domain", "code", "loose"} {
		for _, operator := range []Operator{Contains, NotContains, StartsWith, EndsWith} {
			for _, word := range words {
				d := Definition{
					Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Columns: []Column{{Field: field("facts", "id")}}, Sorts: []Sort{{}},
					Filters: []Filter{{Field: field("facts", column), Operator: operator, Operands: []string{word}}},
				}
				fixed := flat(answer(t, conn, c, d, nil))
				d.Filters[0].Operands, d.Filters[0].Parameter = nil, "p"
				d.Parameters = []Parameter{{Name: "p", Type: ParameterText}}
				equal(t, column+" "+string(operator)+" "+word, flat(answer(t, conn, c, d, map[string]string{"p": word})), fixed)
				if column == "tr" && operator == Contains && word == "I" {
					equal(t, "Turkish I", fixed, "0, 1, 4, 5")
				}
				if column == "loose" && operator == EndsWith && word == "é" {
					equal(t, "case is ignored, accents are not", fixed, "7, 8")
				}
			}
		}
	}
}

// TestIntervalsLikePostgreSQL compares which durations are accepted.
func TestIntervalsLikePostgreSQL(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, "")
	units := []string{"second", "seconds", "minute", "minutes", "hour", "hours", "day", "days", "week", "weeks", "month", "months", "year", "years"}
	interval := valueType{category: catalog.CategoryInterval, name: "interval"}
	for _, first := range units {
		for _, second := range units {
			for _, format := range []string{"1 %s 2 %s", "1.5 %s -2.5 %s"} {
				value := fmt.Sprintf(format, first, second)
				_, err := run(t, conn, "SELECT $1::interval", []string{value})
				accepted := interval.check(value) == nil
				if accepted != (err == nil) {
					t.Errorf("%q: accepted = %v, PostgreSQL: %v", value, accepted, err)
				}
			}
		}
	}
	for _, value := range []string{"1 year 2 months 3 weeks 4 days 5 hours 6 minutes 7.5 seconds", "1 day 2 hours 3 days"} {
		_, err := run(t, conn, "SELECT $1::interval", []string{value})
		equal(t, value, interval.check(value) == nil, err == nil)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

// TestTypedFilters covers what is special about each type. Rows are named by letters,
// and the last one has no values.
func TestTypedFilters(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE EXTENSION citext;
		CREATE TYPE mood AS ENUM ('sad', 'it''s ok', 'happy');
		CREATE DOMAIN feeling AS mood;
		CREATE DOMAIN positive AS integer CHECK (VALUE > 0);
		CREATE DOMAIN labels AS text[];
		CREATE DOMAIN stay AS daterange;
		CREATE TABLE facts (
			id text PRIMARY KEY, small smallint, int integer, big bigint, num numeric(10,2), real real, double double precision,
			mood mood, feeling feeling, feelings feeling[], positive positive, ci citext, code character(5), name name, uuid uuid, inet inet, cidr cidr,
			tags text[], labels labels, ints integer[], reals real[], days date[], stay stay, seats int4range, during tstzrange, spans datemultirange,
			at time, attz timetz, took interval, yes boolean, day date, plain timestamp, instant timestamptz, doc jsonb, old json
		);
		SET TimeZone = 'America/New_York';
		INSERT INTO facts VALUES
		('a', 1, 1, 1, 1.5, 0.1, 0.1, 'sad', 'sad', '{sad,NULL}', 1, 'Ann', 'ab', 'Ann', '00000000-0000-0000-0000-00000000000a', '10.0.0.1', '10.0.0.0/8',
			'{x,"a,b"}', '{x}', '{1,2}', '{0.1}', '{2026-01-31}', '[2026-01-01,2026-02-01)', '[1,5)', '[2026-03-08 01:00,2026-03-08 03:00)', '{[2026-01-01,2026-02-01)}',
			'08:30', '08:30-05', '1 day', true, '2026-03-08', '2026-03-08 23:59:59.999', '2026-03-08 23:59:59.999', '{"n": 5, "s": "7.5", "b": true, "d": "2026-03-08", "t": "2026-03-09T03:30:00Z", "l": [{"k": "v"}]}', '{"n": 5}'),
		('b', 2, 2, 2, 2.5, 0.2, 0.2, 'it''s ok', 'it''s ok', '{"it''s ok"}', 2, 'aNN', 'ab  x', 'bob', '00000000-0000-0000-0000-00000000000b', '10.0.0.2', '192.168.0.0/16',
			'{x,NULL}', '{}', '{}', '{}', '{}', '[2026-02-01,)', '[5,9)', '(,)', '{}',
			'17:00', '17:00+00', '24 hours', false, '2026-03-09', '2026-03-09', '2026-03-09', '{"n": null, "s": "-1", "l": []}', '{"n": 6}'),
		('c', -32768, -2147483648, -9223372036854775808, -3, 'NaN', 'Infinity', 'happy', 'happy', '{}', 3, '', '', '', NULL, '::1', '::/0',
			NULL, NULL, NULL, NULL, NULL, 'empty', 'empty', 'empty', '{}',
			'00:00', '00:00+00', '-3 days', NULL, 'infinity', 'infinity', '2026-03-08', '{"s": null}', NULL);
		INSERT INTO facts VALUES ('z')`)
	at := func(column string, jsonType JSONType, path ...string) Field {
		return Field{Alias: "facts", Column: column, JSONPath: path, JSONType: jsonType}
	}
	col := func(column string) Field { return field("facts", column) }
	check := func(f Filter, parameter ParameterType, want string) {
		t.Helper()
		d := Definition{
			Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Columns: []Column{{Field: col("id")}}, Sorts: []Sort{{}},
			Filters: []Filter{f},
		}
		if got := strings.ReplaceAll(flat(answer(t, conn, c, d, nil)), ", ", ""); got != want {
			t.Errorf("%s %v %s %q: got %q, want %q", f.Column, f.JSONPath, f.Operator, f.Operands, got, want)
		}
		if parameter == "" {
			return
		}
		value := f.Operands[0]
		d.Filters[0].Operands, d.Filters[0].Parameter = nil, "p"
		d.Parameters = []Parameter{{Name: "p", Type: parameter}}
		if got := strings.ReplaceAll(flat(answer(t, conn, c, d, map[string]string{"p": value})), ", ", ""); got != want {
			t.Errorf("%s %v %s parameter %q: got %q, want %q", f.Column, f.JSONPath, f.Operator, value, got, want)
		}
	}
	for _, test := range []struct {
		field     Field
		operator  Operator
		operands  string // Separated by |.
		parameter ParameterType
		want      string
	}{
		{col("int"), Equals, "1", ParameterNumber, "a"},
		{col("int"), NotEquals, "1", ParameterNumber, "bcz"},
		{col("int"), Greater, "1.5", "", "b"},
		{col("int"), In, "1|2.0|7", "", "ab"},
		{col("int"), NotIn, "1|2.5", "", "bcz"},
		{col("int"), Between, "-2147483648|1", "", "ac"},
		{col("int"), Less, "99999999999", "", "abc"},
		{col("small"), LessOrEqual, "-32768", ParameterNumber, "c"},
		{col("small"), Less, "40000", "", "abc"},
		{col("big"), Equals, "-9223372036854775808", ParameterNumber, "c"},
		{col("positive"), In, "1|2.5|3", "", "ac"},
		{col("num"), Equals, "2.50", ParameterNumber, "b"},
		{col("num"), GreaterOrEqual, "-3e0", ParameterNumber, "abc"},
		{col("real"), Equals, "0.1", ParameterNumber, "a"},
		{col("real"), In, "0.1|0.2", "", "ab"},
		{col("real"), NotEquals, "0.1", ParameterNumber, "bcz"},
		{col("real"), Between, "0.1|0.2", "", "ab"},
		{col("double"), Equals, "0.1", ParameterNumber, "a"},
		{col("mood"), Equals, "it's ok", ParameterText, "b"},
		{col("mood"), NotIn, "sad|happy", "", "bz"},
		{col("feeling"), Equals, "sad", ParameterText, "a"},
		{col("feeling"), NotEquals, "sad", ParameterText, "bcz"},
		{col("feeling"), In, "sad|happy", "", "ac"},
		{col("feelings"), Includes, "it's ok", ParameterText, "b"},
		{col("feelings"), NotIncludes, "happy", ParameterText, "abcz"},
		{col("ci"), Equals, "ANN", ParameterText, "ab"},
		{col("ci"), In, "ANN|", "", "abc"},
		{col("ci"), StartsWith, "an", ParameterText, "ab"},
		{col("code"), Equals, "ab", ParameterText, "a"},
		{col("code"), EndsWith, "B", ParameterText, "a"},
		{col("code"), Contains, "b ", ParameterText, "b"},
		{col("code"), NotContains, "x", ParameterText, "acz"},
		{col("name"), Contains, "NN", ParameterText, "a"},
		{col("name"), Equals, "bob", ParameterText, "b"},
		{col("uuid"), Equals, "00000000-0000-0000-0000-00000000000A", ParameterText, "a"},
		{col("uuid"), NotEquals, "00000000-0000-0000-0000-00000000000a", ParameterText, "bcz"},
		{col("uuid"), In, "00000000-0000-0000-0000-00000000000a|00000000-0000-0000-0000-00000000000b", "", "ab"},
		{col("inet"), Equals, "10.0.0.1", ParameterText, "a"},
		{col("cidr"), In, "10.0.0.0/8|::/0", "", "ac"},
		{col("tags"), Includes, "a,b", ParameterText, "a"},
		{col("tags"), NotIncludes, "a,b", ParameterText, "bcz"},
		{col("labels"), Includes, "x", ParameterText, "a"},
		{col("ints"), Includes, "2", ParameterNumber, "a"},
		{col("ints"), NotIncludes, "2.5", "", "abcz"},
		{col("reals"), Includes, "0.1", ParameterNumber, "a"},
		{col("days"), Includes, "2026-01-31", ParameterDate, "a"},
		{col("stay"), Includes, "2026-02-01", ParameterDate, "b"},
		{col("stay"), NotIncludes, "2026-02-01", ParameterDate, "acz"},
		{col("seats"), Includes, "4", ParameterNumber, "a"},
		{col("seats"), NotIncludes, "-2147483648", ParameterNumber, "abcz"},
		{col("during"), Includes, "2026-03-08T06:30Z", ParameterTimestamp, "ab"},
		{col("spans"), Includes, "2026-01-31", ParameterDate, "a"},
		{col("at"), Less, "17:00", ParameterText, "ac"},
		{col("attz"), Equals, "13:30:00+00", ParameterText, ""}, // PostgreSQL compares the offset too.
		{col("attz"), Equals, "08:30-05", ParameterText, "a"},
		{col("took"), Equals, "1 day", ParameterText, "ab"}, // As PostgreSQL does.
		{col("took"), In, "-3 days|2 hours", "", "c"},
		{col("took"), Less, "0 days", ParameterText, "c"},
		{col("yes"), Equals, "true", ParameterBoolean, "a"},
		{col("yes"), NotEquals, "true", ParameterBoolean, "bcz"},
		{col("day"), Equals, "2026-03-08", ParameterDate, "a"},
		{col("day"), Greater, "2026-03-08", ParameterDate, "bc"},
		{col("day"), Between, "2026-03-08|2026-03-09", "", "ab"},
		{col("day"), Less, "9999-12-31", ParameterDate, "ab"},
		{col("day"), IsEmpty, "", "", "z"},
		{col("day"), IsNotEmpty, "", "", "abc"},
		// The day of a and c has only 23 hours.
		{col("instant"), Equals, "2026-03-08", ParameterDate, "ac"},
		{col("instant"), NotEquals, "2026-03-08", ParameterDate, "bz"},
		{col("instant"), Less, "2026-03-08", ParameterDate, ""},
		{col("instant"), LessOrEqual, "2026-03-08", ParameterDate, "ac"},
		{col("instant"), Greater, "2026-03-08", ParameterDate, "b"},
		{col("instant"), GreaterOrEqual, "2026-03-08", ParameterDate, "abc"},
		{col("instant"), Between, "2026-03-08|2026-03-08", "", "ac"},
		{col("instant"), Between, "2026-03-08T00:00|2026-03-09T00:00", "", "abc"},
		{col("instant"), Between, "2026-03-08T00:01|2026-03-08", "", "a"},
		{col("instant"), Equals, "2026-03-08T05:00:00Z", ParameterTimestamp, "c"},
		{col("instant"), NotEquals, "2026-03-08T00:00", ParameterTimestamp, "abz"},
		{col("instant"), Greater, "2026-03-08 23:59:59.998", ParameterTimestamp, "ab"},
		{col("instant"), LessOrEqual, "9999-12-31", ParameterDate, "abc"},
		{col("plain"), Equals, "2026-03-08", ParameterDate, "a"},
		{col("plain"), Greater, "2026-03-08", ParameterDate, "bc"},
		{col("plain"), Equals, "2026-03-09T00:00", ParameterTimestamp, "b"},
		// Numbers in jsonb that are stored as text, and JSON nulls.
		{at("doc", JSONNumber, "n"), Equals, "5", ParameterNumber, "a"},
		{at("doc", JSONNumber, "s"), Greater, "-1.5", ParameterNumber, "ab"},
		{at("doc", JSONNumber, "s"), NotEquals, "7.5", ParameterNumber, "bcz"},
		{at("doc", JSONText, "s"), Equals, "7.5", ParameterText, "a"},
		{at("doc", JSONText, "n"), IsEmpty, "", "", "bcz"},
		{at("doc", JSONBoolean, "b"), Equals, "true", ParameterBoolean, "a"},
		{at("doc", JSONDate, "d"), LessOrEqual, "2026-03-08", ParameterDate, "a"},
		{at("doc", JSONTimestamp, "t"), Equals, "2026-03-08", ParameterDate, "a"},
		{at("doc", JSONText, "l", "0", "k"), Contains, "V", ParameterText, "a"},
		{at("old", JSONNumber, "n"), Greater, "5", ParameterNumber, "b"},
	} {
		var operands []string
		if test.operator != IsEmpty && test.operator != IsNotEmpty {
			operands = strings.Split(test.operands, "|")
		}
		check(Filter{Field: test.field, Operator: test.operator, Operands: operands}, test.parameter, test.want)
	}
}

// TestNestedDomains has domains over domains and arrays of domains, which work like the
// types under them.
func TestNestedDomains(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE DOMAIN int1 AS integer; CREATE DOMAIN int2x AS int1 CHECK (VALUE > 0); CREATE DOMAIN ints AS int2x[];
		CREATE DOMAIN real1 AS real; CREATE DOMAIN real2 AS real1; CREATE DOMAIN at1 AS timestamptz; CREATE DOMAIN at2 AS at1;
		CREATE DOMAIN plain1 AS timestamp; CREATE DOMAIN plain2 AS plain1; CREATE DOMAIN net1 AS cidr; CREATE DOMAIN net2 AS net1;
		CREATE DOMAIN stay1 AS daterange; CREATE DOMAIN stay2 AS stay1; CREATE DOMAIN clock1 AS timetz; CREATE DOMAIN clock2 AS clock1;
		CREATE TABLE facts (id text, int int2x, ints int2x[], list ints, real real2, reals real2[], at at2, plain plain2, net net2, nets net2[],
			stay stay2, clock clock2, clocks clock2[]);
		INSERT INTO facts VALUES
			('a', 1, '{1,2}', '{1,2}', 0.1, '{0.1}', '2026-01-01T00:00Z', '2026-01-01', '10.0.0.0/8', '{10.0.0.0/8}', '[2026-01-01,2026-02-01)', '08:00Z', '{08:00Z}'),
			('b', 2147483647, '{3}', '{3}', 16777216, '{2}', '2026-01-02T00:00Z', '2026-01-02', '::/0', '{}', 'empty', '09:00Z', '{}')`)
	source := Source{Alias: "facts", Schema: "public", Table: "facts"}
	for _, test := range []struct {
		column    string
		operator  Operator
		operand   string
		parameter ParameterType // Or none, if a parameter cannot have this value.
		want      string        // Or empty, if the value must be refused.
	}{
		{"int", Equals, "1", ParameterNumber, "a"},
		{"int", Less, "1.5", "", "a"},
		{"ints", Includes, "2", ParameterNumber, "a"},
		{"ints", NotIncludes, "1.5", "", "a, b"},
		{"list", Includes, "3", ParameterNumber, "b"},
		{"list", NotIncludes, "1.5", "", "a, b"},
		{"real", Equals, "0.1", ParameterNumber, "a"},
		{"real", Equals, "1e39", ParameterNumber, ""},
		{"reals", Includes, "0.1", ParameterNumber, "a"},
		{"at", Less, "2026-01-01T12:00+01:00", ParameterTimestamp, "a"},
		{"plain", Less, "2026-01-01T12:00", ParameterTimestamp, "a"},
		{"plain", Less, "2026-01-01T12:00+01:00", ParameterTimestamp, ""},
		{"net", Equals, "10.0.0.0/8", ParameterText, "a"},
		{"net", Equals, "10.0.0.1/8", ParameterText, ""},
		{"nets", Includes, "10.0.0.0/8", ParameterText, "a"},
		{"nets", Includes, "10.0.0.1/8", ParameterText, ""},
		{"stay", Includes, "2026-01-31", ParameterDate, "a"},
		{"clock", Equals, "08:00+00", ParameterText, "a"},
		{"clocks", Includes, "08:00+00", ParameterText, "a"},
	} {
		name := fmt.Sprintf("%s %s %s", test.column, test.operator, test.operand)
		fixed := Filter{Field: field("facts", test.column), Operator: test.operator, Operands: []string{test.operand}}
		d := Definition{Source: source, Columns: []Column{{Field: field("facts", "id")}}, Sorts: []Sort{{}}, Filters: []Filter{fixed}}
		bound := d
		bound.Filters = []Filter{{Field: fixed.Field, Operator: test.operator, Parameter: "p"}}
		bound.Parameters = []Parameter{{Name: "p", Type: cmp.Or(test.parameter, ParameterNumber)}}
		values := map[string]string{"p": test.operand}
		if test.want == "" {
			if _, err := Compile(c, d); err == nil {
				t.Errorf("%s was accepted", name)
			}
		} else {
			equal(t, name, flat(answer(t, conn, c, d, nil)), test.want)
		}
		if test.want == "" || test.parameter == "" {
			if _, err := mustCompile(t, c, bound).Bind(values); err == nil {
				t.Errorf("%s was accepted as a parameter", name)
			}
		} else {
			equal(t, name+" as a parameter", flat(answer(t, conn, c, bound, values)), test.want)
		}
	}

	// Results that do not fit the types of the columns.
	month := Column{Field: field("facts", "at"), TimeBucket: Day}
	d := Definition{Source: source, Sorts: []Sort{{}}, Columns: []Column{month, {Field: field("facts", "int"), Aggregate: Maximum, WindowFunction: Change}}}
	exec(t, conn, "INSERT INTO facts (id, at, real) VALUES ('c', '2026-01-03T00:00Z', 1), ('d', '2026-01-03T00:00Z', 1); SET TimeZone = 'UTC'")
	equal(t, "change", flat(answer(t, conn, c, d, nil)), "2026-01-01 00:00:00+00 NULL, 2026-01-02 00:00:00+00 2147483646, 2026-01-03 00:00:00+00 NULL")
	d = Definition{Source: source, Columns: []Column{{Field: field("facts", "real"), Aggregate: Sum}},
		Filters: []Filter{{Field: field("facts", "real"), Operator: GreaterOrEqual, Operands: []string{"1"}}}}
	equal(t, "sum of reals", flat(answer(t, conn, c, d, nil)), "16777218")
}

// TestCompositeValues has a value that is neither IS NULL nor IS NOT NULL.
func TestCompositeValues(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE TYPE pair AS (a integer, b integer); CREATE TABLE facts (id integer, pair pair);
		INSERT INTO facts VALUES (1, '(1,)'), (2, NULL), (3, '(,)'), (4, '(1,2)')`)
	for operator, want := range map[Operator]string{IsEmpty: "2", IsNotEmpty: "1, 3, 4"} {
		d := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Columns: []Column{{Field: field("facts", "id")}},
			Filters: []Filter{{Field: field("facts", "pair"), Operator: operator}}, Sorts: []Sort{{}}}
		equal(t, string(operator), flat(answer(t, conn, c, d, nil)), want)
	}
}

// TestHostileNames gives every name in the database, and every label and alias, to
// texts that could change the meaning of the SQL.
func TestHostileNames(t *testing.T) {
	t.Parallel()
	names := []string{"Capital", "with.dot", `with"quote`, "with'apostrophe", "with space", "日本語", "ünï", "select", "user", "{{p}}",
		"$1", `back\slash`, `\"`, "new\nline", "--", "/*", "a; DROP TABLE x", " ", "1st", `"; DROP TABLE x; --`, "count", "sum", "id", "rows", "nulls"}
	quote := func(parts ...string) string { return pgx.Identifier(parts).Sanitize() }
	var setup strings.Builder
	for i, name := range names {
		other := names[(i+1)%len(names)]
		setup.WriteString("CREATE SCHEMA " + quote(name) + ";")
		setup.WriteString("CREATE TABLE " + quote(name, name) + " (" + quote(name) + " integer PRIMARY KEY, " + quote(other) + " jsonb);")
		setup.WriteString("INSERT INTO " + quote(name, name) + " SELECT n, jsonb_build_object(" + quoteLiteral(name) + ", n * 10) FROM generate_series(1, 3) n;")
	}
	conn, c := database(t, setup.String())
	for i, name := range names {
		other := names[(i+1)%len(names)]
		amount := Field{Alias: other, Column: other, JSONPath: []string{name}, JSONType: JSONNumber}
		d := Definition{
			Source: Source{Alias: name, Schema: name, Table: name},
			Joins:  []Join{{JoinInner, name, other, name, name, []string{name}, []string{name}, ""}},
			Columns: []Column{
				{Field: field(name, name), Label: other},
				{Field: amount, Aggregate: Sum, Label: name},
				{Field: amount, Aggregate: Maximum},
			},
			Filters: []Filter{{Field: field(other, name), Operator: Greater, Operands: []string{"1"}}},
			Sorts:   []Sort{{Column: 1, Descending: true}},
		}
		equal(t, name, flat(answer(t, conn, c, d, nil)), "3 30 30, 2 20 20")
		equal(t, name+": number of tables", flat(mustRun(t, conn, "SELECT count(*) FROM pg_tables WHERE schemaname = tablename")), itoa(len(names)))

		query := mustCompile(t, c, d)
		result := conn.PgConn().ExecParams(t.Context(), query.SQL(), nil, nil, nil, nil).Read()
		for i, description := range result.FieldDescriptions {
			equal(t, "name of the column", description.Name, query.Columns[i])
		}
	}
}

func mustRun(t *testing.T, conn *pgx.Conn, sql string) [][]string {
	t.Helper()
	rows, err := run(t, conn, sql, nil)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return rows
}

func TestQuotesLikePostgreSQL(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, "")
	version := mustRun(t, conn, "SELECT current_setting('server_version_num')::integer / 10000")[0][0]
	for _, row := range mustRun(t, conn, "SELECT word, quote_ident(word) FROM pg_get_keywords()") {
		if got := quoteIdentifier(row[0]); got != row[1] && (version == "18" || got == row[0]) {
			t.Errorf("quoteIdentifier(%q) = %s, PostgreSQL has %s", row[0], got, row[1])
		}
	}
	for _, text := range append(slices.Clone(hostileTexts), "a", "_a1", "a$", "1a", "aB") {
		var identifier, literal string
		if err := conn.QueryRow(t.Context(), "SELECT quote_ident($1), quote_literal($1)", text).Scan(&identifier, &literal); err != nil {
			t.Fatal(err)
		}
		equal(t, "identifier", quoteIdentifier(text), identifier)
		equal(t, "literal", quoteLiteral(text), literal)
	}
}

// TestJSONValueThatCannotBeCast documents that the query fails, instead of giving a
// total without the value.
func TestJSONValueThatCannotBeCast(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `CREATE TABLE facts (doc jsonb); INSERT INTO facts VALUES ('{"n": 1}'), ('{"n": "n/a"}')`)
	d := Definition{Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Columns: []Column{
		{Field: Field{Alias: "facts", Column: "doc", JSONPath: []string{"n"}, JSONType: JSONNumber}, Aggregate: Sum}}}
	_, err := run(t, conn, mustCompile(t, c, d).SQL(), nil)
	if err == nil || !strings.Contains(err.Error(), `"n/a"`) {
		t.Errorf("error = %v", err)
	}
}

// TestDateThatBecameATimestamp asks with a schema that is older than the change of a type.
// PostgreSQL then compares a day with moments, and accepts that without an error.
func TestDateThatBecameATimestamp(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		SET TimeZone = 'America/New_York';
		CREATE DOMAIN due AS date;
		CREATE TABLE facts (id text PRIMARY KEY, day date, due due, days date[]);
		INSERT INTO facts SELECT id, day, day, ARRAY[day, NULL] FROM (VALUES
			('a', '2026-03-07'::date), ('b', '2026-03-08'), ('c', '2026-03-09'), ('d', '2026-03-10'), ('z', NULL)) v(id, day)`)
	type asked struct {
		filter    Filter
		parameter ParameterType
	}
	ask := func(q asked) string {
		d := Definition{
			Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Columns: []Column{{Field: field("facts", "id")}}, Sorts: []Sort{{}}, Filters: []Filter{q.filter},
		}
		var values map[string]string
		if q.parameter != "" {
			values = map[string]string{"p": q.filter.Operands[0]}
			d.Filters[0].Operands, d.Filters[0].Parameter = nil, "p"
			d.Parameters = []Parameter{{Name: "p", Type: q.parameter}}
		}
		return strings.ReplaceAll(flat(answer(t, conn, c, d, values)), ", ", "")
	}
	want := map[string]string{}
	each := func(check func(name string, q asked)) {
		for _, name := range []string{"day", "due", "days"} {
			column, ok := findColumn(findTable(c, "public", "facts"), name)
			if !ok {
				t.Fatalf("no column %s", name)
			}
			for _, option := range OptionsForColumn(c, column).Operators {
				operands := map[OperandCount][]string{OneOperand: {"2026-03-08"}, TwoOperands: {"2026-03-08", "2026-03-09"}, AnyOperands: {"2026-03-08", "2026-03-10"}}[option.Operands]
				if option.Operator == InPeriod {
					operands = []string{"2026-03-08..2026-03-09"}
				}
				q := asked{filter: Filter{Field: field("facts", name), Operator: option.Operator, Operands: operands}}
				check(name+" "+string(option.Operator), q)
				if option.Operands == OneOperand {
					q.parameter = option.ParameterTypes[0]
					check(name+" "+string(option.Operator)+" parameter", q)
				}
			}
		}
	}
	each(func(name string, q asked) { want[name] = ask(q) })
	equal(t, "at most the 8th", want["day less_or_equal"], "ab")
	// Every moment stays on its day, near to the end of it.
	exec(t, conn, `
		ALTER TABLE facts ALTER day TYPE timestamptz, ALTER due TYPE timestamptz, ALTER days TYPE timestamptz[];
		UPDATE facts SET day = day + interval '20 hours', due = due + interval '20 hours', days = ARRAY[days[1] + interval '20 hours', NULL]`)
	each(func(name string, q asked) { equal(t, name, ask(q), want[name]) })
}
