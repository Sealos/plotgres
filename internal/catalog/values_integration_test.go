//go:build integration

package catalog

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func valuesOf(t *testing.T, conn *pgx.Conn, table, column string) *ColumnValues {
	t.Helper()
	values, err := LoadColumnValues(t.Context(), conn.PgConn(), nil, "public", table, column)
	if err != nil {
		t.Fatalf("%s.%s: %v", table, column, err)
	}
	if status := conn.PgConn().TxStatus(); status != 'I' {
		t.Fatalf("%s.%s: transaction status %q", table, column, status)
	}
	return values
}

func expectValues(t *testing.T, conn *pgx.Conn, table, column, source string, want ...string) {
	t.Helper()
	got := valuesOf(t, conn, table, column)
	slices.Sort(got.Values)
	if got.Source != source || !slices.Equal(got.Values, want) {
		t.Errorf("%s.%s: %q from %q, want %q from %q", table, column, got.Values, got.Source, want, source)
	}
}

// Every type and kind of values, from the statistics and from the rows, which have to agree.
func TestColumnValues(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE TYPE mood AS ENUM ('sad', 'ok');
		CREATE DOMAIN short AS varchar(5);
		CREATE TABLE makers (id integer PRIMARY KEY);
		INSERT INTO makers VALUES (0), (1), (2);
		CREATE TABLE analyzed (id integer PRIMARY KEY, country text, "The ""state""" short, code char(3), quoted text, priority smallint, rate numeric,
			maker integer REFERENCES makers, mostly text, email text, many text, long text, huge text, lines text, empty text, blank text, half text,
			real real, double double precision, day date, at timestamptz, tags text[], mood mood, active boolean, body jsonb, token uuid);
		INSERT INTO analyzed SELECT i, (ARRAY['ch', 'de', NULL])[1 + i % 3], 's' || i % 2, 'c' || i % 2, 'it''s "a", {b}\' || i % 2, i % 4 - 1, (i % 4)::numeric / 2,
			i % 3, CASE WHEN i % 1500 = 0 THEN 'rare' || i ELSE 'm' || i % 5 END, 'user' || i || '@example.org', 'v' || i % 60, repeat('l', 61) || i % 2, repeat('h', 2000) || i % 2, E'a\nb' || i % 2, NULL, ' ',
			'n' || i / 2, i % 2, i % 2, date '2026-01-01' + i % 2, timestamptz '2026-01-01', ARRAY['a'], 'ok', true, '{}', '00000000-0000-0000-0000-000000000000'
			FROM generate_series(1, 6000) i;
		CREATE TABLE never_analyzed WITH (autovacuum_enabled = off) AS SELECT * FROM analyzed;
		CREATE VIEW view AS SELECT * FROM analyzed;
		CREATE MATERIALIZED VIEW stored AS SELECT * FROM analyzed;
		CREATE TABLE nothing (country text);
		ANALYZE analyzed;
		ANALYZE stored;`)
	for table, source := range map[string]string{"analyzed": FromStatistics, "stored": FromStatistics, "never_analyzed": FromRows, "view": FromRows} {
		expectValues(t, conn, table, "country", source, "ch", "de")
		expectValues(t, conn, table, `The "state"`, source, "s0", "s1")
		expectValues(t, conn, table, "quoted", source, `it's "a", {b}\0`, `it's "a", {b}\1`)
		expectValues(t, conn, table, "priority", source, "-1", "0", "1", "2")
		expectValues(t, conn, table, "rate", source, "0", "0.5", "1", "1.5")
		for _, column := range []string{"id", "email", "many", "long", "huge", "lines", "empty", "blank", "half", "real", "double", "day", "at", "tags", "mood", "active", "body", "token", "missing"} {
			expectValues(t, conn, table, column, "")
		}
		expectValues(t, conn, table, "code", source, "c0", "c1")
	}
	// The statistics leave out what is rare.
	expectValues(t, conn, "analyzed", "mostly", FromStatistics, "m0", "m1", "m2", "m3", "m4")
	expectValues(t, conn, "view", "mostly", FromRows, "m0", "m1", "m2", "m3", "m4", "rare1500", "rare3000", "rare4500", "rare6000")
	// The number is the row of another table.
	expectValues(t, conn, "analyzed", "maker", "")
	expectValues(t, conn, "nothing", "country", "")
	expectValues(t, conn, "no_table", "country", "")
	expectValues(t, conn, "pg_class", "relkind", "")

	first := valuesOf(t, conn, "never_analyzed", "mostly").Values[0]
	if first != "m1" && first != "m2" && first != "m3" && first != "m4" {
		t.Errorf("%q comes first", first)
	}
}

// PostgreSQL counts a few rows as a part of all, and does not list every value then.
func TestValuesOfSmallTables(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE TABLE small AS SELECT (ARRAY['open', 'done'])[1 + i % 2] AS status, 'name ' || i AS name, 'team ' || i / 2 AS team FROM generate_series(1, 9) i;
		CREATE TABLE same AS TABLE small;
		ANALYZE small;`)
	for _, table := range []string{"small", "same"} {
		got := valuesOf(t, conn, table, "status").Values
		slices.Sort(got)
		equal(t, table+".status", got, []string{"done", "open"})
		expectValues(t, conn, table, "name", "")
		expectValues(t, conn, table, "team", "")
	}
}

func TestValuesOfPartitionsAndChildren(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE TABLE parts (k integer, country text) PARTITION BY LIST (k);
		CREATE TABLE part1 PARTITION OF parts FOR VALUES IN (1);
		CREATE TABLE part2 PARTITION OF parts FOR VALUES IN (2);
		INSERT INTO parts SELECT 1 + i % 2, (ARRAY['ch', 'de'])[1 + i % 2] FROM generate_series(1, 1000) i;
		ANALYZE part1; ANALYZE part2;
		CREATE TABLE parent (country text);
		CREATE TABLE child () INHERITS (parent);
		INSERT INTO parent SELECT 'ch' FROM generate_series(1, 1000);
		INSERT INTO child SELECT 'de' FROM generate_series(1, 1000);`)
	expectValues(t, conn, "parts", "country", FromRows, "ch", "de")
	expectValues(t, conn, "parent", "country", FromRows, "ch", "de")
	exec(t, conn, "ANALYZE parts; ANALYZE parent")
	expectValues(t, conn, "parts", "country", FromStatistics, "ch", "de")
	expectValues(t, conn, "parent", "country", FromStatistics, "ch", "de")
}

// What the role may not read, and rows that a policy hides, are never suggested.
func TestValuesFollowTheRights(t *testing.T) {
	t.Parallel()
	admin, databaseURL := database(t, `
		CREATE TABLE people (country text, salary text);
		INSERT INTO people SELECT 'c' || i % 2, 'much' FROM generate_series(1, 1000) i;
		CREATE TABLE guarded (owner text, country text);
		INSERT INTO guarded SELECT (ARRAY['ann', 'bo'])[1 + i % 2], (ARRAY['ch', 'de'])[1 + i % 2] FROM generate_series(1, 1000) i;
		ALTER TABLE guarded ENABLE ROW LEVEL SECURITY;
		CREATE POLICY own ON guarded USING (owner = current_setting('test.person', true));
		CREATE VIEW broken AS SELECT salary FROM people;
		CREATE TABLE hidden (country text);
		INSERT INTO hidden SELECT 'secret' FROM generate_series(1, 1000);
		ANALYZE;`)
	name := role(t, admin)
	exec(t, admin, "GRANT SELECT (country) ON people TO "+name+"; GRANT SELECT ON guarded, broken TO "+name+"; ALTER VIEW broken OWNER TO "+name)
	conn := connect(t, databaseURL, "role", name)
	expectValues(t, conn, "people", "country", FromStatistics, "c0", "c1")
	expectValues(t, conn, "people", "salary", "")
	expectValues(t, conn, "broken", "salary", "")
	expectValues(t, conn, "hidden", "country", "")
	expectValues(t, conn, "guarded", "country", "")
	for person, want := range map[string]string{"ann": "ch", "bo": "de"} {
		as := func(ctx context.Context, pg *pgconn.PgConn) error {
			return pg.Exec(ctx, "SET LOCAL test.person = '"+person+"'; SET LOCAL statement_timeout = 0").Close()
		}
		values, err := LoadColumnValues(t.Context(), conn.PgConn(), as, "public", "guarded", "country")
		if err != nil {
			t.Fatal(err)
		}
		equal(t, person, values.Values, []string{want})
	}
}

// Nothing that is slow or large is read, and nobody waits for it.
func TestValuesThatTakeTooLong(t *testing.T) {
	t.Parallel()
	conn, databaseURL := database(t, `
		CREATE TABLE large WITH (autovacuum_enabled = off) AS SELECT 'a' AS country FROM generate_series(1, 150000);
		CREATE TABLE locked (country text);
		CREATE FUNCTION slow(integer) RETURNS text LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(1); RETURN 'a'; END $$;
		CREATE VIEW slow_rows AS SELECT slow(i) AS country FROM generate_series(1, 10) i;
		CREATE FUNCTION fails() RETURNS text LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'secret'; END $$;
		CREATE VIEW failing AS SELECT fails() AS country;
		CREATE FUNCTION writes() RETURNS text LANGUAGE plpgsql AS $$ BEGIN DELETE FROM public.large; RETURN 'a'; END $$;
		CREATE VIEW writing AS SELECT writes() AS country FROM generate_series(1, 10);
		CREATE VIEW cheap_guess AS SELECT 'a' AS country FROM generate_series(1, 100) a, LATERAL generate_series(1, 1010 + a) b;`)
	other := connect(t, databaseURL)
	exec(t, other, "BEGIN; LOCK TABLE locked IN ACCESS EXCLUSIVE MODE")
	for _, table := range []string{"large", "locked", "slow_rows", "failing", "writing", "cheap_guess"} {
		started := time.Now()
		expectValues(t, conn, table, "country", "")
		if took := time.Since(started); took > 15*time.Second {
			t.Errorf("%s took %s", table, took)
		}
	}
	equal(t, "rows", scalar[int](t, conn, "SELECT count(*) FROM large"), 150000)
	// Its statistics need no reading.
	exec(t, conn, "ANALYZE large")
	expectValues(t, conn, "large", "country", FromStatistics, "a")
}

// PostgreSQL knows nothing about a foreign table that was never analyzed, not even that it is large. So
// nobody reads it, also not through something else.
func TestValuesOfForeignTables(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE TABLE far AS SELECT 'ch' AS country, i AS id FROM generate_series(1, 100) i;
		CREATE EXTENSION postgres_fdw;
		DO $$ BEGIN EXECUTE format('CREATE SERVER here FOREIGN DATA WRAPPER postgres_fdw OPTIONS (dbname %L)', current_database()); END $$;`)
	exec(t, conn, "CREATE USER MAPPING FOR CURRENT_USER SERVER here OPTIONS (user '"+conn.Config().User+`');
		CREATE FOREIGN TABLE near (country text, id integer) SERVER here OPTIONS (table_name 'far');
		CREATE FOREIGN TABLE "It's ""other""" (country text, id integer) SERVER here OPTIONS (table_name 'far');
		CREATE VIEW view AS SELECT country FROM near;
		CREATE VIEW joined AS SELECT a.country FROM near a JOIN near b USING (id);
		CREATE VIEW both_kinds AS SELECT country FROM near UNION ALL SELECT country FROM "It's ""other""";
		CREATE TABLE parts (country text, id integer) PARTITION BY LIST (country);
		CREATE FOREIGN TABLE part PARTITION OF parts DEFAULT SERVER here OPTIONS (table_name 'far');`)
	equal(t, "rows", scalar[int](t, conn, "SELECT count(*) FROM parts"), 100)
	for _, table := range []string{"near", `It's "other"`, "view", "joined", "both_kinds", "parts"} {
		expectValues(t, conn, table, "country", "")
	}
	exec(t, conn, "ANALYZE near")
	expectValues(t, conn, "near", "country", FromStatistics, "ch")
	expectValues(t, conn, "view", "country", FromRows, "ch")
	expectValues(t, conn, "both_kinds", "country", "")
	exec(t, conn, `ANALYZE "It's ""other"""; ANALYZE part`)
	expectValues(t, conn, "joined", "country", FromRows, "ch")
	expectValues(t, conn, "both_kinds", "country", FromRows, "ch")
	expectValues(t, conn, "parts", "country", FromRows, "ch")
}
