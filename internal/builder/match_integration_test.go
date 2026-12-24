//go:build integration

package builder

import (
	"encoding/json"
	"strings"
	"testing"
)

// A list finds the exact text that it showed, for a column of every type.
func TestMatchingTextsOfEveryType(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE EXTENSION IF NOT EXISTS citext;
		CREATE TYPE mood AS ENUM ('good', 'bad'); CREATE DOMAIN tone AS mood;
		CREATE COLLATION any_case (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
		SET TimeZone = 'Asia/Kolkata';
		CREATE TABLE facts (id integer PRIMARY KEY, "text" text, "integer" integer, "numeric" numeric, "real" real, "double" double precision, "boolean" boolean, "date" date,
			"timestamp" timestamp, "timestamptz" timestamptz, "time" time, "interval" interval, "uuid" uuid, "inet" inet, "char" char(5), "citext" citext, "loose" text COLLATE any_case,
			"mood" mood, "tone" tone, "texts" text[], "range" int4range);
		INSERT INTO facts VALUES (1, 'a''b\,"', 5, 5, 0.1, 1e300, true, '2026-01-31', '2026-01-31 09:30:00.123456', '2026-01-31 04:00:00.5+00', '08:30', '1 day 02:03:04', '00000000-0000-0000-0000-00000000000a',
				'10.0.0.1/8', 'ab', 'Rome', 'Rome', 'good', 'bad', '{a,"b c"}', '[1,5)'),
			(2, 'a', 15, 5.0, 0.2, 'NaN', false, 'infinity', '-infinity', 'infinity', '08:30:01', '-1 day', '00000000-0000-0000-0000-00000000000b', '10.0.0.1', 'abc', 'rome', 'rome', 'bad', 'good', '{}', 'empty'),
			(3, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL)`)
	find := func(column string, match Match, operator Operator, texts ...string) string {
		t.Helper()
		d := Definition{
			Source: Source{Alias: "facts", Schema: "public", Table: "facts"}, Columns: []Column{{Field: field("facts", "id")}}, Sorts: []Sort{{}},
			Filters: []Filter{{Field: field("facts", column), Operator: operator, Operands: texts, Match: match}},
		}
		return flat(answer(t, conn, c, d, nil))
	}
	table := findTable(c, "public", "facts")
	for _, column := range table.Columns[1:] {
		for id, want := range map[string]string{"1": "1", "2": "2"} {
			shown, err := run(t, conn, `SELECT "`+column.Name+`" FROM facts WHERE id = $1`, []string{id})
			if err != nil {
				t.Fatal(err)
			}
			text := shown[0][0]
			equal(t, column.Name+" "+text, find(column.Name, MatchText, In, text), want)
			equal(t, column.Name+" with others", find(column.Name, MatchText, In, "nothing", text, "x'; DROP TABLE facts"), want)
			if found := find(column.Name, MatchText, Contains, strings.ToUpper(text[len(text)/2:])); !strings.Contains(found, want) {
				t.Errorf("%s contains a part of %s: %q", column.Name, text, found)
			}
		}
		equal(t, column.Name+" of something else", find(column.Name, MatchText, In, "nothing"), "")
		equal(t, column.Name+", loosely, of something else", find(column.Name, MatchLoosely, In, "nothing"), "")
	}
	// Loosely, a value counts and not how it is written.
	for _, test := range []struct{ column, first, second, want string }{
		{"numeric", "5.00", "7", "1, 2"},
		{"timestamp", "2026-01-31 09:30:00.123456", "2030-01-01", "1"},
		{"timestamp", "2026-01-31", "-infinity", "1, 2"},
		{"timestamptz", "2026-01-31T04:00:00.5Z", "infinity", "1, 2"},
		{"date", "2026-01-31", "infinity", "1, 2"},
		{"integer", "5", "five", "1"},
		{"boolean", "true", "f", "1, 2"},
		{"texts", `{a,"b c"}`, "a", "1"},
	} {
		equal(t, test.column+" "+test.first, find(test.column, MatchLoosely, In, test.first, test.second), test.want)
	}
}

// Only this server chooses how a filter compares.
func TestNoDefinitionFromOutsideHasAMatch(t *testing.T) {
	t.Parallel()
	d := Definition{}
	if err := json.Unmarshal([]byte(`{"filters": [{"alias": "a", "column": "b", "operator": "in", "Match": "text", "match": "text"}]}`), &d); err != nil {
		t.Fatal(err)
	}
	if d.Filters[0].Match != "" {
		t.Error("a definition from outside chose how a filter compares")
	}
}
