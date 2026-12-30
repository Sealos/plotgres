//go:build integration

package catalog

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// What PostgreSQL makes of each condition is part of the test, so the conditions are those of real tables.
func TestValuesOfChecks(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE SCHEMA "My types";
		CREATE EXTENSION citext;
		CREATE COLLATION ignores_case (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
		CREATE TYPE mood AS ENUM ('sad', 'ok', 'happy');
		CREATE TYPE "My types"."The mood" AS ENUM ('it''s bad', 'good');
		CREATE DOMAIN country AS text CHECK (VALUE IN ('ch', 'de', 'it'));
		CREATE DOMAIN near AS country CHECK (VALUE <> 'it') CHECK (VALUE IS NOT NULL);
		CREATE DOMAIN grade AS integer CONSTRAINT b CHECK (VALUE BETWEEN 1 AND 6) CONSTRAINT a CHECK (VALUE = 1 OR VALUE = 2);
		CREATE DOMAIN good AS mood CHECK (VALUE IN ('happy', 'ok'));
		CREATE DOMAIN code AS varchar(3) CHECK (VALUE IN ('a', 'b'));
		CREATE DOMAIN free AS text CHECK (length(VALUE) < 5);
		CREATE DOMAIN later AS text;
		ALTER DOMAIN later ADD CHECK (VALUE IN ('a')) NOT VALID;
		CREATE FUNCTION same(text) RETURNS text IMMUTABLE LANGUAGE sql AS 'SELECT $1';
		CREATE FUNCTION public.never(text, text) RETURNS boolean IMMUTABLE LANGUAGE sql AS 'SELECT true';
		CREATE OPERATOR public.= (LEFTARG = text, RIGHTARG = text, FUNCTION = public.never);`)
	ab := []string{"a", "b"}
	for i, test := range []struct {
		column, checks string
		want           []string
	}{
		// One value, several, and other ways to write them.
		{"text", "x IN ('a', 'b')", ab},
		{"text", "x IN ('b', 'a')", []string{"b", "a"}},
		{"text", "x = ANY (ARRAY['a', 'b'])", ab},
		{"text", "x = 'a'", []string{"a"}},
		{"text", "'a' = x OR 'b' = x", ab},
		{"text", "x = 'a' OR x = 'b' OR x = 'a'", ab},
		{"text", "x = 'a' OR (x IN ('b', 'c') OR x = 'd')", []string{"a", "b", "c", "d"}},
		{"text", "x IS NULL OR x IN ('a', 'b')", ab},
		{"text NOT NULL", "x IN ('a', 'b')", ab},
		// Every type of text.
		{"varchar", "x IN ('a', 'b')", ab},
		{"varchar(10)", "x IN ('a', 'b')", ab},
		{"varchar(10)", "x = 'a' OR x = 'b'", ab},
		{"varchar(10)", "x::text = ANY (ARRAY['a'::varchar::text, 'b'::varchar::text])", ab},
		{"char(3)", "x IN ('a', 'b')", ab},
		{"text", "x = 'a  '::bpchar::text OR x = 'b '::text", []string{"a", "b "}},
		{"text COLLATE \"C\"", "x IN ('a', 'b')", ab},
		{"citext", "x::text IN ('a', 'b')", ab},
		// Characters that mean something in SQL.
		{"text", `x IN ('it''s', 'a, b', '(c', ']', 'd::text', 'x OR y', '"e"', 'f\g', '', ' ', 'ü 🙂', '$1', '--')`,
			[]string{"it's", "a, b", "(c", "]", "d::text", "x OR y", `"e"`, `f\g`, "", " ", "ü 🙂", "$1", "--"}},
		{"text", "x IN (E'a\\nb', E'c\\td')", []string{"a\nb", "c\td"}},
		// Numbers.
		{"integer", "x IN (3, 1, -2)", []string{"3", "1", "-2"}},
		{"smallint", "x IN (1, 2)", []string{"1", "2"}},
		{"smallint", "x = 1::smallint OR x = 2", []string{"1", "2"}},
		{"bigint", "x IN (1, 20000000000)", []string{"1", "20000000000"}},
		{"numeric", "x IN (1, 1.50, -2.5, 100)", []string{"1", "1.5", "-2.5", "100"}},
		{"numeric(5, 2)", "x IN (0, 7.7, 19.00)", []string{"0", "7.7", "19"}},
		{"double precision", "x IN (1, 0.5)", []string{"1", "0.5"}},
		{"integer", "x::numeric IN (1, 2)", []string{"1", "2"}},
		// Enums keep their order.
		{"mood", "x IN ('happy', 'sad')", []string{"sad", "happy"}},
		{`"My types"."The mood"`, "x = 'it''s bad'", []string{"it's bad"}},
		// Several conditions, which all hold.
		{"text", "x IS NOT NULL AND x IN ('a', 'b') AND length(x) > 0", ab},
		{"text", "x IN ('a', 'b', 'c') AND x IN ('b', 'c', 'd')", []string{"b", "c"}},
		{"text", "x IN ('a', 'b', 'c') AND x <> 'c'", ab},
		{"text", "(x, 1) IN (('a', 1))", []string{"a"}}, // To PostgreSQL this is x = 'a' AND 1 = 1.
		{"text", "x NOT IN ('c', 'd') AND x IN ('a', 'b', 'c')", ab},
		{"text", "(x IN ('a', 'c') AND length(x) = 1) OR x = 'b'", []string{"a", "c", "b"}},
		{"text", "x IN ('a', 'b', 'c')), CHECK (x IN ('d', 'b', 'a')", ab},
		{"text", "x IN ('a', 'b')), CHECK (length(x) = 1", ab},
		{"text", "x IN ('a', 'b', 'c')), CHECK (x <> 'c'", ab},
		// Domains. Their own lists are with the type.
		{"country", "x IN ('ch', 'fr')", []string{"ch"}},
		{"near", "x IN ('it', 'de')", []string{"de"}},
		{"near", "x <> 'ch'", []string{"de"}},
		{"good", "x::mood <> 'sad' AND x::mood IN ('ok', 'sad')", []string{"ok"}},
		{"code", "x IN ('a', 'c')", []string{"a"}},
		{"grade", "x IN (2, 3)", []string{"2"}},

		// No list, or one that is not certain.
		{"text", "x NOT IN ('a', 'b')", nil},
		{"text", "x <> 'a'", nil},
		{"text", "NOT (x = 'a')", nil},
		{"text", "x IN ('a', NULL)", nil}, // It is null for every other value, which lets it in.
		{"text", "x = 'a' OR NULL", nil},
		{"text", "x = NULL", nil},
		{"text", "x = 'a' OR length(x) = 1", nil},
		{"text", "x = 'a' OR x LIKE 'b%'", nil},
		{"text", "x = 'a' OR x <> 'b'", nil},
		{"text", "x IS NULL", nil},
		{"text", "x IN ('a') AND x IN ('b')", nil},
		{"text", "upper(x) IN ('A', 'B')", nil},
		{"text", "x IN (upper('a'), 'b')", nil},
		{"text", "x = same('a')", nil},
		{"text", "x || 'c' IN ('ac', 'bc')", nil},
		{"text", "x ~ '^(a|b)$'", nil},
		{"text", "x > 'a'", nil},
		{"text", "x >= ANY (ARRAY['a', 'b'])", nil},
		{"text", "x = ALL (ARRAY['a', 'b'])", nil},
		{"text", "x <> ANY (ARRAY['a', 'b'])", nil},
		{"text", "x = ANY ('{a,b}')", nil},
		{"text", "x = ANY (string_to_array('a,b', ','))", nil},
		{"text", "(x IN ('a', 'b')) IS NOT FALSE", nil},
		{"text", "(x IN ('a', 'b')) = false", nil},
		{"text", "CASE WHEN x = 'a' THEN true ELSE x = 'b' END", nil},
		{"text", "coalesce(x, 'a') IN ('a', 'b')", nil},
		{"text", "x COLLATE \"C\" IN ('a', 'b')", nil},
		{"text", "x OPERATOR(public.=) 'a'", nil},
		{"text", "x::char(1) IN ('a', 'b')", nil},
		{"text", "x::varchar(1) IN ('a', 'b')", nil},
		{"text", "x::\"char\" IN ('a', 'b')", nil},
		{"varchar(3)", "x = 'abc'::varchar(2)", nil},
		{"text", "x IN ('a', 'b') OR y = 1", nil},
		{"text", "x IN ('a', 'b') AND y = 1", nil},
		{"text", "x = 'a' OR tableoid = 1", nil},
		{"text", "x IN ('a', 'b')) NO INHERIT, CHECK (length(x) = 1", ab}, // Without child tables it is as good.
		{"citext", "x IN ('a', 'b')", nil},
		{"text COLLATE ignores_case", "x IN ('a', 'b')", nil},
		{"numeric", "x::integer IN (1, 2)", nil},
		{"integer", "x::text IN ('1', '2')", nil},
		{"integer", "x::numeric IN (1.5, 2)", nil},
		{"integer", "x % 2 = 1", nil},
		{"integer", "x IN (1, 1 + 1)", nil},
		{"numeric", "x IN (1, 'NaN')", nil},
		{"real", "x IN (0.1, 0.5)", nil},
		{"boolean", "x = true", nil},
		{"date", "x IN ('2026-01-01')", nil},
		{"uuid", "x = '00000000-0000-0000-0000-000000000000'", nil},
		{"text[]", "x = ARRAY['a']", nil},
		{"mood[]", "'ok' = ANY (x)", nil},
		{"jsonb", "x = '\"a\"'", nil},
		{"text", "x IN ('" + strings.Repeat("a", maxAllowedBytes+1) + "', 'b')", nil},
	} {
		// The column has a name that needs quotes, and is not where the names are taken from.
		table := fmt.Sprintf("t%d", i)
		exec(t, conn, fmt.Sprintf(`CREATE TABLE %s (y integer, gone text, x %s, CHECK (%s))`, table, test.column, test.checks))
		exec(t, conn, fmt.Sprintf(`ALTER TABLE %s DROP gone; ALTER TABLE %[1]s RENAME x TO "It's ""x"""`, table))
		if got := find(t, mustLoad(t, conn), "public", table).Columns[1].Allowed; !slices.Equal(got, test.want) {
			t.Errorf("%s CHECK (%s): %q, want %q", test.column, test.checks, got, test.want)
		}
	}
}

func TestValuesOfDomains(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE TYPE mood AS ENUM ('sad', 'ok', 'happy');
		CREATE DOMAIN country AS text CHECK (VALUE IN ('ch', 'de', 'it'));
		CREATE DOMAIN near AS country CHECK (VALUE <> 'it' AND VALUE IN ('it', 'ch', 'de'));
		CREATE DOMAIN nearer AS near;
		CREATE DOMAIN nearest AS near CHECK (VALUE <> 'de');
		CREATE DOMAIN grade AS integer CONSTRAINT b CHECK (VALUE BETWEEN 1 AND 6) CONSTRAINT a CHECK (VALUE = 1 OR VALUE = 2);
		CREATE DOMAIN good AS mood CHECK (VALUE IN ('happy', 'ok'));
		CREATE DOMAIN code AS varchar(3) CHECK (VALUE IN ('a', 'b'));
		CREATE DOMAIN free AS text CHECK (length(VALUE) < 5);
		CREATE DOMAIN later AS text;
		ALTER DOMAIN later ADD CHECK (VALUE IN ('a')) NOT VALID;
		CREATE COLLATION ignores_case (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
		CREATE DOMAIN loose AS text COLLATE ignores_case CHECK (VALUE IN ('a'));
		CREATE DOMAIN several AS country[] CHECK (cardinality(VALUE) > 1);
		CREATE DOMAIN lists AS text[] CHECK (VALUE = ARRAY['a']);
		CREATE TABLE t (country country, near near, nearer nearer, nearest nearest, grade grade, good good, code code, free free, later later,
			countries country[], loose loose, looses loose[], several several, lists lists, moods mood[], plain text);
		CREATE VIEW v AS SELECT * FROM t;`)
	c := mustLoad(t, conn)
	want := map[string][]string{
		"country": {"ch", "de", "it"}, "near": {"ch", "de"}, "nearer": {"ch", "de"}, "nearest": {"ch"}, "grade": {"1", "2"},
		"good": {"ok", "happy"}, "code": {"a", "b"}, "countries": {"ch", "de", "it"}, "several": {"ch", "de", "it"},
	}
	for _, table := range []string{"t", "v"} {
		for _, column := range find(t, c, "public", table).Columns {
			equal(t, table+"."+column.Name, c.Types[column.TypeOID].Allowed, want[column.Name])
			equal(t, "conditions of "+table+"."+column.Name, len(column.Allowed), 0)
		}
	}
}

// A list is for all rows that a query can find, and for everybody who can read the column.
func TestWhereChecksHold(t *testing.T) {
	t.Parallel()
	admin, databaseURL := database(t, `
		CREATE TABLE later (x text);
		INSERT INTO later VALUES ('old');
		ALTER TABLE later ADD CHECK (x IN ('a', 'b')) NOT VALID;
		CREATE TABLE only_parent (x text CHECK (x IN ('a', 'b')) NO INHERIT);
		CREATE TABLE child_of_it () INHERITS (only_parent);
		CREATE TABLE parent (x text CHECK (x IN ('a', 'b')));
		CREATE TABLE child () INHERITS (parent);
		CREATE TABLE parts (x text CHECK (x IN ('a', 'b'))) PARTITION BY LIST (x);
		CREATE TABLE part PARTITION OF parts DEFAULT;
		CREATE VIEW view AS SELECT x FROM parent;
		CREATE FOREIGN DATA WRAPPER nothing;
		CREATE SERVER nowhere FOREIGN DATA WRAPPER nothing;
		CREATE FOREIGN TABLE elsewhere (x text CHECK (x IN ('a', 'b'))) SERVER nowhere;
		CREATE TABLE with_foreign (x text CHECK (x IN ('a', 'b'))) PARTITION BY LIST (x);
		CREATE TABLE middle PARTITION OF with_foreign DEFAULT PARTITION BY LIST (x);
		CREATE FOREIGN TABLE foreign_part PARTITION OF middle DEFAULT SERVER nowhere;
		CREATE TABLE with_foreign_child (x text CHECK (x IN ('a', 'b')));
		CREATE FOREIGN TABLE foreign_child () INHERITS (with_foreign_child) SERVER nowhere;
		CREATE TABLE secret (x text CHECK (x IN ('a', 'b')), hidden text CHECK (hidden IN ('very', 'secret')),
			CHECK (x = 'a' OR hidden = 'secret'));
		CREATE TABLE secret2 (x text CHECK (x IN ('c')));`)
	if version(t, admin) >= 18 {
		exec(t, admin, "CREATE TABLE not_enforced (x text CHECK (x IN ('a', 'b')) NOT ENFORCED)")
	}
	name := role(t, admin)
	exec(t, admin, "GRANT SELECT ON ALL TABLES IN SCHEMA public TO "+name+"; REVOKE ALL ON secret, secret2 FROM "+name+"; GRANT SELECT (x) ON secret TO "+name)

	c := mustLoad(t, connect(t, databaseURL, "role", name))
	for _, table := range c.Schemas[slices.IndexFunc(c.Schemas, func(s Schema) bool { return s.Name == "public" })].Tables {
		want := []string{"a", "b"}
		if slices.Contains([]string{"later", "only_parent", "child_of_it", "view", "elsewhere", "not_enforced", "with_foreign", "with_foreign_child", "foreign_child"}, table.Name) {
			want = nil
		}
		equal(t, table.Name, len(table.Columns), 1)
		equal(t, table.Name, table.Columns[0].Allowed, want)
	}
	find(t, c, "public", "secret")
	if strings.Contains(fmt.Sprintf("%+v", c), "very") {
		t.Error("the catalog has values of a column that the role cannot read")
	}
}

// PostgreSQL opens a table to write one of its conditions as SQL. Whoever changes the table must
// not hold up everybody who opens the editor.
func TestChecksWaitForNobody(t *testing.T) {
	t.Parallel()
	conn, databaseURL := database(t, `CREATE TABLE t (x text CHECK (x IN ('a', 'b')))`)
	other := connect(t, databaseURL)
	exec(t, other, "BEGIN; LOCK TABLE t IN ACCESS EXCLUSIVE MODE")
	exec(t, conn, "SET lock_timeout = '1s'")
	equal(t, "values", find(t, mustLoad(t, conn), "public", "t").Columns[0].Allowed, []string{"a", "b"})
}

func TestChecksOfWideTables(t *testing.T) {
	t.Parallel()
	columns := make([]string, 100)
	for i := range columns {
		columns[i] = fmt.Sprintf(`c%d varchar CHECK (c%[1]d IN ('a', 'b'))`, i+1)
	}
	admin, databaseURL := database(t, "CREATE TABLE t ("+strings.Join(columns, ", ")+"); REVOKE USAGE ON SCHEMA information_schema FROM PUBLIC")
	name := role(t, admin)
	exec(t, admin, "GRANT SELECT ON t TO "+name)
	conn := connect(t, databaseURL, "role", name)
	for i, column := range find(t, mustLoad(t, conn), "public", "t").Columns {
		want := []string{"a", "b"}
		if i >= 80 {
			want = nil
		}
		equal(t, column.Name, column.Allowed, want)
	}
}

// The settings of a role change how PostgreSQL writes a condition.
func TestChecksWithOtherSettings(t *testing.T) {
	t.Parallel()
	admin, databaseURL := database(t, `CREATE TABLE t (x text CHECK (x IN ('a\b', 'it''s')))`)
	all := [][]string{{"quote_all_identifiers", "on"}, {"search_path", "public"}}
	if scalar[int](t, admin, "SELECT current_setting('server_version_num')::int") < 190000 { // Later versions have no other value than on.
		all = append(all, []string{"standard_conforming_strings", "off"})
	}
	for _, settings := range all {
		conn := connect(t, databaseURL, settings...)
		equal(t, settings[0], find(t, mustLoad(t, conn), "public", "t").Columns[0].Allowed, []string{`a\b`, "it's"})
		equal(t, settings[0]+" afterwards", scalar[string](t, conn, "SHOW "+settings[0]), settings[1])
	}
}

func TestLongChecks(t *testing.T) {
	t.Parallel()
	list := func(count int) string {
		values := make([]string, count)
		for i := range values {
			values[i] = fmt.Sprintf("'v%d'", i)
		}
		return strings.Join(values, ", ")
	}
	conn, _ := database(t, `
		CREATE TABLE t (most text CHECK (most IN (`+list(maxAllowed)+`)), more text CHECK (more IN (`+list(maxAllowed+1)+`)),
			huge text CHECK (huge IN (`+list(20000)+`)));
		CREATE DOMAIN huge AS text CHECK (VALUE IN (`+list(20000)+`));
		CREATE TABLE of_domain (x huge);`)
	c := mustLoad(t, conn)
	columns := find(t, c, "public", "t").Columns
	equal(t, "values", []int{len(columns[0].Allowed), len(columns[1].Allowed), len(columns[2].Allowed)}, []int{maxAllowed, 0, 0})
	equal(t, "values of the domain", len(c.Types[find(t, c, "public", "of_domain").Columns[0].TypeOID].Allowed), 0)
	equal(t, "truncated", c.Truncated, false)
}

// However many values the conditions list, and wherever a catalog is cut, it has the same tables, keys and
// labels as without them.
func TestChecksTakeNothingAway(t *testing.T) {
	t.Parallel()
	list := func(name string) string {
		values := make([]string, 30)
		for i := range values {
			values[i] = fmt.Sprintf("'%s %d'", name, i)
		}
		return strings.Join(values, ", ")
	}
	conn, _ := database(t, `
		CREATE DOMAIN d0 AS text CONSTRAINT listed CHECK (VALUE IN (`+list("d0")+`));
		CREATE TYPE mood AS ENUM ('sad', 'ok', 'happy');
		CREATE DOMAIN d1 AS text CONSTRAINT listed CHECK (VALUE IN (`+list("d1")+`));
		CREATE TYPE size AS ENUM ('small', 'large');
		CREATE TABLE a (id integer PRIMARY KEY, x text CONSTRAINT a_listed CHECK (x IN (`+list("a")+`)), d d0, mood mood);
		CREATE TABLE b (id integer PRIMARY KEY REFERENCES a, x text UNIQUE CONSTRAINT a_listed CHECK (x IN (`+list("b")+`)), d d1, size size);
		CREATE TABLE c (id integer PRIMARY KEY REFERENCES b, x text REFERENCES b (x));`)
	const step = 200
	var with []*Catalog
	full := mustLoad(t, conn)
	for limit := 0; limit < 12*full.size; limit += step {
		c, err := load(t.Context(), conn.PgConn(), limit)
		if err != nil {
			t.Fatal(err)
		}
		if c.size > limit+limit/checkShare {
			t.Errorf("limit %d: size = %d", limit, c.size)
		}
		with = append(with, c)
	}
	exec(t, conn, `ALTER TABLE a DROP CONSTRAINT a_listed; ALTER TABLE b DROP CONSTRAINT a_listed;
		ALTER DOMAIN d0 DROP CONSTRAINT listed; ALTER DOMAIN d1 DROP CONSTRAINT listed`)
	lists := map[int]bool{}
	for i, c := range with {
		without, err := load(t.Context(), conn.PgConn(), i*step)
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		count := func(allowed []string) {
			if len(allowed) != 0 && len(allowed) != 30 {
				t.Errorf("limit %d: %d values of 30", i*step, len(allowed))
			}
			found += len(allowed) / 30
		}
		for _, schema := range c.Schemas {
			for _, table := range schema.Tables {
				for at := range table.Columns {
					count(table.Columns[at].Allowed)
					table.Columns[at].Allowed = nil
				}
			}
		}
		for oid, known := range c.Types {
			count(known.Allowed)
			known.Allowed = nil
			c.Types[oid] = known
		}
		if !without.Truncated {
			lists[found] = true
		}
		c.LoadedAt, c.size, without.LoadedAt, without.size = time.Time{}, 0, time.Time{}, 0
		if !reflect.DeepEqual(c, without) {
			t.Fatalf("limit %d:\n%+v\nwithout conditions:\n%+v", i*step, c, without)
		}
	}
	// The schema was complete with some of the lists, and with all of them.
	if !lists[1] || !lists[4] {
		t.Errorf("complete catalogs had these numbers of lists: %v", lists)
	}
}

// No text can stop the reader, or keep it busy.
func TestReadCheckWithAnything(t *testing.T) {
	t.Parallel()
	valid := `((x IS NULL) OR ((x)::text = ANY ((ARRAY['a'::character varying, 'b''c'::character varying])::text[])))`
	for from := range valid {
		for to := from; to <= len(valid); to++ {
			readCheck(valid[from:to], "x")
			readCheck(valid[:from]+valid[to:], "x")
		}
	}
	for _, part := range []string{"(", ")", "((x = 'a') OR ", "x::", "[", "'", "''", "ARRAY[", "(x)::text = ", " AND "} {
		started := time.Now()
		readCheck(strings.Repeat(part, 20000/len(part)), "x")
		readCheck(strings.Repeat("(", 9000)+part+strings.Repeat(")", 9000), "x")
		if took := time.Since(started); took > 5*time.Second {
			t.Errorf("%q took %s", part, took)
		}
	}
	if !readCheck(valid, "x").isList {
		t.Error("the valid one has no list")
	}
}
