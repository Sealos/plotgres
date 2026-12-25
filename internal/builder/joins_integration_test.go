//go:build integration

package builder

import (
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/catalog"
)

// TestJoinsOfDifferentTypes joins every pair of types that can be compared, by a unique
// column on both sides. The columns have values that are easy to confuse, so that what
// the warnings say can be compared with what PostgreSQL finds.
func TestJoinsOfDifferentTypes(t *testing.T) {
	t.Parallel()
	large := []string{"9007199254740992", "9007199254740993", "16777216", "16777217", "1"}
	texts := []string{"a", "a ", "A", "b"}
	folded := []string{"a", "a ", "b", "\u00e9"} // The last can also be written as two characters.
	types := []struct {
		sql    string
		values []string
	}{
		{"smallint", []string{"1", "2", "32767"}}, {"integer", []string{"1", "16777216", "16777217"}}, {"bigint", large},
		{"numeric", append([]string{"0.1", "0.10000000000000001"}, large...)}, {"numeric(20,2)", large},
		{"real", []string{"0.1", "1", "16777216", "9007199254740992"}}, {"double precision", []string{"0.1", "1", "16777216", "16777217", "9007199254740992"}},
		{"nested_big", large}, {"nested_int", []string{"1", "16777216", "16777217"}},
		{"text", texts}, {"varchar", texts}, {"varchar(5)", texts}, {"nested_varchar", texts},
		{"char(5)", []string{"a", "A", "b"}}, {"bpchar", []string{"a", "A", "b"}}, {"name", texts}, {"citext", []string{"a", "a ", "b", "\u00e9", "e\u0301"}},
		{`text COLLATE "C"`, texts}, {`text COLLATE any_case`, folded}, {`varchar(5) COLLATE any_case`, folded},
		{`char(5) COLLATE any_case`, []string{"a", "b", "\u00e9"}}, {`text COLLATE any_accent`, []string{"a", "b", "\u00e9"}},
		{"date", []string{"2026-03-08", "2026-03-09"}},
		// The clocks went from two to three, so the first two are the same time.
		{"timestamp", []string{"2026-03-08 02:30", "2026-03-08 03:30", "2026-11-01 01:30"}},
		{"timestamptz", []string{"2026-03-08 03:30", "2026-11-01 01:30-04", "2026-11-01 01:30-05"}},
		{"time", []string{"08:30", "09:30"}}, {"timetz", []string{"08:30-05", "09:30-04"}},
		{"interval", []string{"1 day", "2 days"}}, {"uuid", []string{"00000000-0000-0000-0000-000000000001"}}, {"boolean", []string{"true", "false"}},
		{"inet", []string{"10.0.0.0/8", "10.0.0.1"}}, {"cidr", []string{"10.0.0.0/8", "10.0.0.1/32"}},
		{"integer[]", []string{"{1}", "{2}"}}, {"int4range", []string{"[1,3)", "[1,4)"}}, {"mood", []string{"sad", "happy"}},
	}
	var setup strings.Builder
	setup.WriteString(`
		CREATE EXTENSION citext; CREATE TYPE mood AS ENUM ('sad', 'happy');
		CREATE COLLATION any_case (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
		CREATE COLLATION any_accent (provider = icu, locale = 'und-u-ks-level1', deterministic = false);
		CREATE DOMAIN big AS bigint; CREATE DOMAIN nested_big AS big; CREATE DOMAIN int1 AS integer; CREATE DOMAIN nested_int AS int1;
		CREATE DOMAIN varchar1 AS varchar; CREATE DOMAIN nested_varchar AS varchar1;
		SET TimeZone = 'America/New_York';`)
	for i, typ := range types {
		table := "t" + itoa(i)
		setup.WriteString("CREATE TABLE " + table + " (v " + typ.sql + " UNIQUE, n integer DEFAULT 1);")
		for _, value := range typ.values {
			setup.WriteString("INSERT INTO " + table + " VALUES (" + quoteLiteral(value) + ");")
		}
	}
	conn, c := database(t, setup.String())

	joined, multiplied, refused := 0, 0, 0
	for i, left := range types {
		for j, right := range types {
			l, r := "t"+itoa(i), "t"+itoa(j)
			lc, _ := findColumn(findTable(c, "public", l), "v")
			rc, _ := findColumn(findTable(c, "public", r), "v")
			lt, rt := columnType(c, lc), columnType(c, rc)
			if lt.category != rt.category || lt.category == catalog.CategoryTime && lt.name != rt.name {
				continue // PostgreSQL may compare them, but the builder does not.
			}
			// IS TRUE keeps PostgreSQL from using the indexes, which miss some of the times that
			// are equal. Whether a question misses them depends on the plan.
			rows, err := run(t, conn, "SELECT coalesce(max(n), 0) FROM (SELECT count(*) AS n FROM "+l+" l JOIN "+r+" r ON (l.v = r.v) IS TRUE GROUP BY l.ctid) matches", nil)
			d := Definition{
				Source:  Source{Alias: "l", Schema: "public", Table: l},
				Joins:   []Join{{JoinLeft, "l", "r", "public", r, []string{"v"}, []string{"v"}, ""}},
				Columns: []Column{{Field: field("l", "n"), Aggregate: Sum}},
			}
			query, compileErr := Compile(c, d)
			if (err == nil) != (compileErr == nil) {
				t.Errorf("%s = %s: PostgreSQL: %v, Compile: %v", left.sql, right.sql, err, compileErr)
				continue
			}
			if err != nil {
				refused++
				continue
			}
			joined++
			many := rows[0][0] != "0" && rows[0][0] != "1"
			if many {
				multiplied++
			}
			if warned := len(query.Warnings) > 0; warned != many {
				t.Errorf("%s = %s: warned = %v, but a row matches up to %s", left.sql, right.sql, warned, rows[0][0])
			}
			// The same join, seen from the other side.
			d.Source, d.Joins[0] = Source{Alias: "r", Schema: "public", Table: r}, Join{JoinLeft, "r", "l", "public", l, []string{"v"}, []string{"v"}, ""}
			d.Columns[0].Alias = "l"
			if warned := len(mustCompile(t, c, d).Warnings) > 0; warned != many {
				t.Errorf("%s = %s, from the right: warned = %v, but a row matches up to %s", left.sql, right.sql, warned, rows[0][0])
			}
		}
	}
	t.Logf("%d joins, %d multiply rows, %d refused", joined, multiplied, refused)
	if multiplied < 10 || refused < 5 {
		t.Error("the values are too easy")
	}
}

// TestJoinsWithSeveralColumns needs only one comparison that is strict enough for each
// column of the key.
func TestJoinsWithSeveralColumns(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE COLLATION any_case (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
		CREATE TABLE l (loose text COLLATE any_case, plain text, amount double precision, id integer, n integer);
		CREATE TABLE r (code text, id bigint, PRIMARY KEY (code, id));
		INSERT INTO l VALUES ('a', 'a', 1, 1, 1); INSERT INTO r VALUES ('a', 1), ('A', 1)`)
	for _, test := range []struct {
		left, right string
		want        string
	}{
		{"plain id", "code id", "1"},
		{"loose id", "code id", "2"},
		{"loose plain id", "code code id", "1"},
		{"plain loose id", "code code id", "1"},
		{"loose amount", "code id", "2"},
		{"id", "id", "2"},
	} {
		d := Definition{
			Source:  Source{Alias: "l", Schema: "public", Table: "l"},
			Joins:   []Join{{JoinInner, "l", "r", "public", "r", strings.Fields(test.left), strings.Fields(test.right), ""}},
			Columns: []Column{{Field: field("l", "n"), Aggregate: Sum}},
		}
		equal(t, test.left, flat(answer(t, conn, c, d, nil)), test.want)
		equal(t, test.left+": warned", len(mustCompile(t, c, d).Warnings) > 0, test.want != "1")
	}
}

// TestSuggestedForeignKeysOfDifferentTypes has keys that PostgreSQL accepts although the
// join compares in another way than the key.
func TestSuggestedForeignKeysOfDifferentTypes(t *testing.T) {
	t.Parallel()
	conn, c := database(t, `
		CREATE TABLE prices (code varchar(5) PRIMARY KEY); CREATE TABLE sales (code character(5) REFERENCES prices, n integer);
		INSERT INTO prices VALUES ('a'), ('a '); INSERT INTO sales VALUES ('a', 1)`)
	d := Definition{Source: Source{Alias: "sales", Schema: "public", Table: "sales"}, Columns: []Column{{Field: field("sales", "n"), Aggregate: Sum}}}
	suggestions := SuggestJoins(c, d)
	equal(t, "number of suggestions", len(suggestions), 1)
	equal(t, "multiplies", suggestions[0].MultipliesRows, true)
	d.Joins = []Join{suggestions[0].Join}
	equal(t, "sum", flat(answer(t, conn, c, d, nil)), "2")
	equal(t, "warnings", len(mustCompile(t, c, d).Warnings), 1)

	// The suggested joins are those that are left.
	equal(t, "after the join", SuggestJoins(c, d), []JoinSuggestion{})
}
