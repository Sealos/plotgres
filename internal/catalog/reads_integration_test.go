//go:build integration

package catalog

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// readsShop has something of each kind that a query can read. The role may select from few of it.
const readsShop = `
	CREATE TABLE customers (id int PRIMARY KEY, name text);
	CREATE TABLE orders (id int, customer_id int REFERENCES customers, total numeric);
	CREATE TABLE secret (id int, word text);
	CREATE TABLE other (id int);
	CREATE SCHEMA archive;
	CREATE TABLE archive.orders (id int, note text);
	CREATE SCHEMA "Odd schema";
	CREATE TABLE "Odd schema"."Kunden ""wünsche"".2025" (id int);
	CREATE VIEW sales AS SELECT o.id, c.name FROM orders o JOIN customers c ON c.id = o.customer_id;
	CREATE VIEW names AS SELECT name FROM sales;
	CREATE MATERIALIZED VIEW totals AS SELECT count(*) AS n FROM names;
	CREATE MATERIALIZED VIEW totals_again AS SELECT n FROM totals;
	CREATE VIEW over_totals AS SELECT n FROM totals_again;
	CREATE TABLE visits (id int, day date) PARTITION BY RANGE (day);
	CREATE TABLE visits_2025 PARTITION OF visits FOR VALUES FROM ('2025-01-01') TO ('2026-01-01');
	CREATE TABLE visits_2026 PARTITION OF visits FOR VALUES FROM ('2026-01-01') TO ('2027-01-01');
	CREATE TABLE people (id int); CREATE TABLE staff (salary int) INHERITS (people); CREATE TABLE guests () INHERITS (people);
	CREATE EXTENSION postgres_fdw; CREATE EXTENSION pg_trgm; CREATE EXTENSION tablefunc; CREATE EXTENSION citext;
	CREATE SERVER warehouse FOREIGN DATA WRAPPER postgres_fdw OPTIONS (host 'nowhere.invalid', dbname 'x', use_remote_estimate 'true');
	CREATE FOREIGN TABLE stock (id int) SERVER warehouse;
	CREATE FUNCTION peek() RETURNS SETOF secret LANGUAGE sql STABLE AS 'SELECT * FROM secret';
	CREATE FUNCTION word_of(orders) RETURNS text LANGUAGE sql STABLE AS 'SELECT word FROM secret LIMIT 1';
	CREATE FUNCTION "Say ""it""!"(int) RETURNS text LANGUAGE plpgsql IMMUTABLE AS 'BEGIN RETURN (SELECT word FROM secret LIMIT 1); END';
	CREATE FUNCTION archive.hidden() RETURNS int LANGUAGE sql AS 'SELECT 1';
	CREATE FUNCTION near(orders, int) RETURNS text LANGUAGE sql AS 'SELECT word FROM secret LIMIT 1';
	CREATE OPERATOR <~> (LEFTARG = orders, RIGHTARG = int, FUNCTION = near);
	CREATE FUNCTION a_word() RETURNS text LANGUAGE sql AS 'SELECT word FROM secret LIMIT 1';
	CREATE VIEW peeking AS SELECT a_word() AS id;
	CREATE VIEW near_orders AS SELECT o <~> 1 AS word FROM orders o;
	CREATE VIEW dumping AS SELECT query_to_xml('SELECT * FROM public.secret', true, false, '') AS x;
	CREATE MATERIALIZED VIEW kept_dump AS SELECT * FROM dumping;
	CREATE VIEW from_statistics AS SELECT most_common_vals::text FROM pg_stats;
	CREATE MATERIALIZED VIEW kept_statistics AS SELECT stanumbers1 FROM pg_statistic;
	CREATE TABLE allowed (who text);
	CREATE TABLE guarded (id int); ALTER TABLE guarded ENABLE ROW LEVEL SECURITY;
	CREATE POLICY p ON guarded USING (EXISTS (SELECT FROM allowed WHERE who = current_user));
	CREATE FUNCTION may_see(int) RETURNS boolean LANGUAGE sql SECURITY DEFINER AS 'SELECT EXISTS (SELECT FROM secret WHERE id = $1)';
	CREATE TABLE papers (id int); ALTER TABLE papers ENABLE ROW LEVEL SECURITY; CREATE POLICY p ON papers USING (may_see(id));
	CREATE VIEW all_papers AS SELECT id FROM papers;
	CREATE FUNCTION a_function_whose_name_has_as_many_bytes_as_a_name_can_have_here() RETURNS SETOF secret LANGUAGE sql AS 'SELECT * FROM secret';
	CREATE SCHEMA closed;
	CREATE TABLE closed.trips (id int) PARTITION BY LIST (id); CREATE TABLE trips_1 PARTITION OF closed.trips FOR VALUES IN (1);
	CREATE VIEW all_trips AS SELECT id FROM closed.trips;
	CREATE SCHEMA _timescaledb_internal;
	CREATE TABLE _timescaledb_internal._materialized_hypertable_7 (n int);
	CREATE VIEW _timescaledb_internal._direct_view_7 AS SELECT count(*) AS n FROM orders;
	CREATE VIEW orders_per_day AS SELECT n FROM _timescaledb_internal._materialized_hypertable_7;`

func readsAs(t *testing.T, conn *pgx.Conn, ways ...string) Reads {
	t.Helper()
	found, err := LoadReads(t.Context(), conn.PgConn(), [][]string{ways}, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatalf("%s: %v", ways, err)
	}
	return found[0]
}

func relationNames(reads Reads) string {
	names := []string{}
	for _, r := range reads.Relations {
		name := r.Name
		if r.Schema != "public" {
			name = r.Schema + "." + name
		}
		if r.Unlisted {
			name = "(" + name + ")"
		}
		names = append(names, name)
	}
	return strings.Join(names, " ")
}

func TestReads(t *testing.T) {
	t.Parallel()
	admin, databaseURL := database(t, readsShop)
	reader := role(t, admin)
	exec(t, admin, `GRANT USAGE ON SCHEMA archive, "Odd schema" TO `+reader+`;
		GRANT SELECT ON customers, orders, other, archive.orders, "Odd schema"."Kunden ""wünsche"".2025", sales, names, totals, totals_again, over_totals,
			visits, people, staff, guests, stock, guarded, peeking, near_orders, dumping, kept_dump, from_statistics, kept_statistics,
			papers, all_papers, closed.trips, trips_1, all_trips, orders_per_day TO `+reader)
	conn := connect(t, databaseURL)
	exec(t, conn, "SET ROLE "+reader)

	for _, test := range []struct {
		name, sql, want string
		doubt           Doubt
	}{
		{"nothing", "SELECT 1", "", NoDoubt},
		{"one table", "SELECT id FROM orders", "orders", NoDoubt},
		{"join", "SELECT 1 FROM orders o JOIN customers c ON c.id = o.customer_id", "customers orders", NoDoubt},
		{"join that the planner removes", "SELECT o.id FROM orders o LEFT JOIN customers c ON c.id = o.customer_id", "customers orders", NoDoubt},
		{"never true", "SELECT id FROM orders WHERE false", "orders", NoDoubt},
		{"subqueries", "SELECT (SELECT max(id) FROM other) FROM orders WHERE customer_id IN (SELECT id FROM customers)", "customers orders other", NoDoubt},
		{"CTE", "WITH a AS (SELECT id FROM orders), unused AS (SELECT * FROM other) SELECT * FROM a", "orders other", NoDoubt},
		{"CTE with the name of a table", "WITH orders AS (SELECT 1 AS id) SELECT * FROM orders", "", NoDoubt},
		{"recursive CTE", "WITH RECURSIVE a(id) AS (SELECT id FROM orders UNION SELECT a.id FROM a JOIN other USING (id)) SELECT * FROM a", "orders other", NoDoubt},
		{"set operations", "SELECT id FROM orders UNION SELECT id FROM customers EXCEPT SELECT id FROM other", "customers orders other", NoDoubt},
		{"lateral", "SELECT * FROM orders o, LATERAL (SELECT name FROM customers c WHERE c.id = o.customer_id) x", "customers orders", NoDoubt},
		{"TABLE", "TABLE orders", "orders", NoDoubt},
		{"EXPLAIN", "EXPLAIN SELECT * FROM orders", "orders", NoDoubt},
		{"parameters", "SELECT id FROM orders WHERE total > $1 AND customer_id = $2 LIMIT $3", "orders", NoDoubt},
		{"namesake", "SELECT id FROM archive.orders", "archive.orders", NoDoubt},
		{"both namesakes", "SELECT 1 FROM orders, archive.orders AS a", "archive.orders orders", NoDoubt},
		{"quotes", `SELECT id FROM "Odd schema"."Kunden ""wünsche"".2025"`, `Odd schema.Kunden "wünsche".2025`, NoDoubt},
		{"no privilege", "SELECT * FROM secret", "(secret)", NoDoubt},
		{"view", "SELECT id FROM sales", "customers orders sales", NoDoubt},
		{"view on a view", "SELECT 1 FROM names", "customers names orders sales", NoDoubt},
		{"materialized view on views", "SELECT n FROM totals", "customers names orders sales totals", NoDoubt},
		{"view on materialized views", "SELECT n FROM over_totals", "customers names orders over_totals sales totals totals_again", NoDoubt},
		{"partitioned table", "SELECT id FROM visits", "visits", NoDoubt},
		{"partition", "SELECT id FROM visits_2025", "visits (visits_2025)", NoDoubt},
		{"parent", "SELECT id FROM people", "guests people staff", NoDoubt},
		{"child", "SELECT id FROM staff", "people staff", NoDoubt},
		{"foreign table", "SELECT id FROM stock", "stock", NoDoubt},
		{"row-level security", "SELECT id FROM guarded", "(allowed) guarded", NoDoubt},
		{"functions of PostgreSQL", "SELECT count(*), date_trunc('day', now()), lower('A') FROM orders, generate_series(1, 2)", "orders", NoDoubt},
		{"functions of an extension", "SELECT similarity(name, 'a'), name % 'a', name::citext = 'b' FROM customers", "customers", NoDoubt},
		{"a word like a function", "SELECT id AS peek FROM orders", "orders", NoDoubt},

		{"partition of a table in a closed schema", "SELECT id FROM all_trips", "(closed.trips) all_trips trips_1", NoDoubt},
		{"continuous aggregate", "SELECT n FROM orders_per_day", "(_timescaledb_internal._direct_view_7) (_timescaledb_internal._materialized_hypertable_7) orders orders_per_day", NoDoubt},
		{"function in a policy", "SELECT id FROM papers", "papers", DoubtFunction},
		{"function in a policy behind a view", "SELECT id FROM all_papers", "all_papers papers", DoubtFunction},
		{"function with a name that is cut", "SELECT id FROM a_function_whose_name_has_as_many_bytes_as_a_name_can_have_here_and_more()", "", DoubtFunction},
		{"function", "SELECT id FROM peek()", "", DoubtFunction},
		{"function with a comment", "SELECT id FROM PEEK /* x */ ()", "", DoubtFunction},
		{"function with a schema", `SELECT "public" . "peek" ()`, "", DoubtFunction},
		{"function outside of the path", "SELECT archive.hidden() FROM orders", "orders", DoubtFunction},
		{"function like a column", "SELECT o.word_of FROM orders o", "orders", DoubtFunction},
		{"function with quotes", `SELECT "Say ""it""!"(1)`, "", DoubtFunction},
		{"function with escapes", `SELECT U&"p\0065ek"()`, "", DoubtFunction},
		{"operator", "SELECT o <~> 1 FROM orders o", "orders", DoubtFunction},
		{"SQL in a text", "SELECT query_to_xml('SELECT * FROM secret', true, false, '')", "", DoubtFunction},
		{"SQL in a text for an extension", "SELECT * FROM crosstab('SELECT 1, 2, 3') AS t (a int, b int)", "", DoubtFunction},
		{"function in a view", "SELECT id FROM peeking", "peeking", DoubtFunction},
		{"operator in a view", "SELECT word FROM near_orders", "near_orders orders", DoubtFunction},
		{"SQL in a text in a view", "SELECT x FROM dumping", "dumping", DoubtFunction},
		{"SQL in a text in a materialized view", "SELECT x FROM kept_dump", "dumping kept_dump", DoubtFunction},
		{"statistics", "SELECT histogram_bounds::text FROM pg_stats", "", DoubtStatistics},
		{"statistics in a view", "SELECT * FROM from_statistics", "from_statistics", DoubtStatistics},
		{"statistics in a materialized view", "SELECT * FROM kept_statistics", "kept_statistics", DoubtStatistics},

		{"unknown table", "SELECT * FROM gone", "", DoubtFailed},
		{"no SQL", "Hello", "", DoubtFailed},
		{"several statements", "SELECT 1; SELECT * FROM orders", "", DoubtFailed},
		{"type that is not known", "SELECT $1 IS NULL, $1 + 1, $1 || 'a'::xid FROM orders", "", DoubtFailed},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := readsAs(t, conn, test.sql)
			if names := relationNames(got); names != test.want || got.Doubt != test.doubt {
				t.Errorf("reads %q with doubt %q %v, want %q %q", names, got.Doubt, got.Functions, test.want, test.doubt)
			}
		})
	}

	t.Run("a vertical tab, which newer versions take for a space", func(t *testing.T) {
		if got := readsAs(t, conn, "SELECT id FROM peek\v()"); got.Doubt != DoubtFunction && got.Doubt != DoubtFailed {
			t.Errorf("reads %v", got)
		}
	})
	t.Run("search_path", func(t *testing.T) {
		exec(t, conn, "SET search_path = archive, public")
		defer exec(t, conn, "RESET search_path")
		if got := relationNames(readsAs(t, conn, "SELECT id FROM orders")); got != "archive.orders" {
			t.Errorf("reads %q", got)
		}
		if got := readsAs(t, conn, "SELECT hidden()"); got.Doubt != DoubtFunction || !slices.Equal(got.Functions, []string{"hidden"}) {
			t.Errorf("reads %v", got)
		}
	})
	t.Run("the second way counts if the first does not work", func(t *testing.T) {
		if got := readsAs(t, conn, "SELECT * FROM gone", "SELECT id FROM other"); relationNames(got) != "other" || got.Doubt != NoDoubt {
			t.Errorf("reads %v", got)
		}
	})
	t.Run("each query has its own answer, and nothing is left", func(t *testing.T) {
		found, err := LoadReads(t.Context(), conn.PgConn(), [][]string{{"TABLE orders"}, {"TABLE gone"}, {"TABLE other"}}, time.Now().Add(time.Minute))
		if err != nil || relationNames(found[0]) != "orders" || found[1].Doubt != DoubtFailed || relationNames(found[2]) != "other" {
			t.Errorf("found %v, %v", found, err)
		}
		if locks := scalar[int](t, conn, "SELECT count(*)::int FROM pg_locks WHERE pid = pg_backend_pid() AND relation >= 16384"); locks != 0 || conn.PgConn().TxStatus() != 'I' {
			t.Errorf("%d locks are left, and the transaction is %c", locks, conn.PgConn().TxStatus())
		}
	})
	t.Run("no time is left", func(t *testing.T) {
		found, err := LoadReads(t.Context(), conn.PgConn(), [][]string{{"TABLE orders"}}, time.Now())
		if err != nil || found[0].Doubt != DoubtUnavailable {
			t.Errorf("found %v, %v", found, err)
		}
	})
	t.Run("a locked table does not wait for long", func(t *testing.T) {
		tx, err := admin.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		if _, err := tx.Exec(t.Context(), "LOCK TABLE other"); err != nil {
			t.Fatal(err)
		}
		if got := readsAs(t, conn, "TABLE other"); got.Doubt != DoubtUnavailable {
			t.Errorf("reads %v", got)
		}
	})
	t.Run("a cast with a function", func(t *testing.T) {
		exec(t, admin, "CREATE TYPE pair AS (a int); CREATE FUNCTION to_text(pair) RETURNS text LANGUAGE sql AS 'SELECT word FROM secret'; CREATE CAST (pair AS text) WITH FUNCTION to_text(pair)")
		if got := readsAs(t, conn, "TABLE other"); got.Doubt != DoubtFunction || relationNames(got) != "other" {
			t.Errorf("reads %v", got)
		}
	})
}

// Whoever writes a question must not be able to make something run by it, or to change how Plotgres looks at it.
func TestReadsRunNothing(t *testing.T) {
	t.Parallel()
	admin, databaseURL := database(t, `
		CREATE TABLE orders (id int); CREATE SEQUENCE ran;
		CREATE FUNCTION run() RETURNS int LANGUAGE plpgsql IMMUTABLE AS 'BEGIN RETURN nextval(''ran''); END';
		CREATE SCHEMA trap;
		CREATE FUNCTION trap.strpos(text, text) RETURNS int LANGUAGE sql AS 'SELECT 0';
		CREATE TABLE trap.pg_locks (locktype text, pid int, database oid, relation oid);
		CREATE TABLE trap.pg_proc (oid oid)`)
	conn := connect(t, databaseURL, "search_path", "trap, public, pg_catalog")
	got := readsAs(t, conn, "SELECT id FROM orders WHERE id = run()")
	if relationNames(got) != "orders" || got.Doubt != DoubtFunction {
		t.Errorf("reads %v", got)
	}
	if ran := scalar[bool](t, admin, "SELECT is_called FROM ran"); ran {
		t.Error("the function ran")
	}
}

func TestReadsOfVeryManyTables(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, fmt.Sprintf(`CREATE TABLE top (id int);
		DO 'BEGIN FOR i IN 1..%d LOOP EXECUTE format(''CREATE TABLE child_%%s () INHERITS (top)'', i); END LOOP; END'`, maxRelations))
	if got := readsAs(t, conn, "TABLE top"); got.Doubt != DoubtTooMany || len(got.Relations) != maxRelations {
		t.Errorf("%d relations, doubt %q", len(got.Relations), got.Doubt)
	}
}
