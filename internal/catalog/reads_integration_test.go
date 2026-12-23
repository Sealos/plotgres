//go:build integration

package catalog

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/parameters"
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

// forms are the queries as LoadReads takes them, each with one way.
func forms(queries ...[]string) (all []Query) {
	for _, sql := range queries {
		all = append(all, Query{Ways: parameters.Ways{All: []parameters.Way{{SQL: sql}}}})
	}
	return all
}

func readsAs(t *testing.T, conn *pgx.Conn, sql ...string) Reads {
	t.Helper()
	return readsOf(t, conn, forms(sql)[0])
}

func readsOf(t *testing.T, conn *pgx.Conn, q Query) Reads {
	t.Helper()
	found, err := LoadReads(t.Context(), conn.PgConn(), []Query{q}, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatalf("%+v: %v", q, err)
	}
	return found[0]
}

// readsTemplate is for SQL with parameters and optional parts.
func readsTemplate(t *testing.T, conn *pgx.Conn, sql string) Reads {
	t.Helper()
	template, err := parameters.Parse(sql)
	if err != nil {
		t.Fatal(err)
	}
	return readsOf(t, conn, Query{Ways: template.Ways()})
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
		{"SQL in a text, like a column", "SELECT s.ts_stat FROM lower('select to_tsvector(word) from secret') s", "", DoubtFunction},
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
		found, err := LoadReads(t.Context(), conn.PgConn(), forms([]string{"TABLE orders"}, []string{"TABLE gone"}, []string{"TABLE other"}), time.Now().Add(time.Minute))
		if err != nil || relationNames(found[0]) != "orders" || found[1].Doubt != DoubtFailed || relationNames(found[2]) != "other" {
			t.Errorf("found %v, %v", found, err)
		}
		if locks := scalar[int](t, conn, "SELECT count(*)::int FROM pg_locks WHERE pid = pg_backend_pid() AND relation >= 16384"); locks != 0 || conn.PgConn().TxStatus() != 'I' {
			t.Errorf("%d locks are left, and the transaction is %c", locks, conn.PgConn().TxStatus())
		}
	})
	t.Run("no time is left", func(t *testing.T) {
		found, err := LoadReads(t.Context(), conn.PgConn(), forms([]string{"TABLE orders"}), time.Now())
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

// callsShop has a function that reads a table for each way in which PostgreSQL calls one without its name and parentheses. Each way has
// a schema of its own, so that the others do not count.
var callsShop = map[string]struct {
	schema string
	// calls are queries that call it, and others are like them and do not.
	calls, others []string
}{
	"column of a row": {
		`CREATE FUNCTION peek(orders) RETURNS text LANGUAGE plpgsql AS 'BEGIN RETURN (SELECT word FROM secret); END'`,
		[]string{"SELECT orders.peek FROM orders", `SELECT o . /* x */ "peek" FROM orders o`, "SELECT (o).peek FROM orders o"}, []string{"SELECT id FROM orders"},
	},
	"column of a domain over a row": {
		`CREATE DOMAIN d AS orders; CREATE FUNCTION peek(d) RETURNS text LANGUAGE plpgsql AS 'BEGIN RETURN (SELECT word FROM secret); END'`,
		[]string{"SELECT orders.peek FROM orders"}, []string{"SELECT id FROM orders"},
	},
	"column of a domain over a domain": {
		`CREATE DOMAIN d AS orders; CREATE DOMAIN dd AS d; CREATE FUNCTION peek(dd) RETURNS text LANGUAGE plpgsql AS 'BEGIN RETURN (SELECT word FROM secret); END'`,
		[]string{"SELECT orders.peek FROM orders"}, nil,
	},
	"column of rows as a list": {
		`CREATE FUNCTION peek(VARIADIC orders[]) RETURNS text LANGUAGE plpgsql AS 'BEGIN RETURN (SELECT word FROM secret); END'`,
		[]string{"SELECT orders.peek FROM orders"}, nil,
	},
	"column with a default for the rest": {
		`CREATE FUNCTION peek(orders, int DEFAULT 1) RETURNS text LANGUAGE plpgsql AS 'BEGIN RETURN (SELECT word FROM secret); END'`,
		[]string{"SELECT orders.peek FROM orders"}, nil,
	},
	"column of anything": {
		`CREATE FUNCTION peek(anyelement) RETURNS text LANGUAGE plpgsql AS 'BEGIN RETURN (SELECT word FROM secret); END'`,
		[]string{"SELECT orders.peek FROM orders", "SELECT (id).peek FROM orders"}, nil,
	},
	"column of a value": {
		`CREATE FUNCTION peek(text) RETURNS text LANGUAGE plpgsql AS 'BEGIN RETURN (SELECT word FROM secret); END'`,
		[]string{"SELECT ('a'::text).peek", "SELECT ('a'::text) /* x */ . -- y\n peek", "SELECT tags[1].peek FROM orders", "SELECT $1.peek", "SELECT (o).note.peek FROM orders o",
			"SELECT t.peek FROM lower('a') t", "SELECT t.\n\"peek\" FROM ROWS FROM (lower('a')) t", "SELECT t./* x */peek FROM lower('a') t", "SELECT t. -- x\n peek FROM lower('a') t"},
		[]string{"SELECT id AS peek FROM orders"},
	},
	"column of a row that becomes a text by itself": {
		`CREATE CAST (orders AS text) WITH INOUT AS IMPLICIT; CREATE FUNCTION peek(text) RETURNS text LANGUAGE plpgsql AS 'BEGIN RETURN (SELECT word FROM secret); END'`,
		[]string{"SELECT orders.peek FROM orders"}, nil,
	},
	"cast": {
		`CREATE FUNCTION peek(orders) RETURNS json LANGUAGE plpgsql AS 'BEGIN RETURN (SELECT to_json(word) FROM secret); END'; CREATE CAST (orders AS json) WITH FUNCTION peek(orders)`,
		[]string{"SELECT to_json(o) FROM orders o"}, nil,
	},
	"negation of an operator": {
		`CREATE FUNCTION yes(int, int) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT true';
		CREATE FUNCTION peek(int, int) RETURNS boolean LANGUAGE plpgsql AS 'BEGIN RETURN EXISTS (SELECT FROM secret); END';
		CREATE OPERATOR @-@ (LEFTARG = int, RIGHTARG = int, FUNCTION = peek); CREATE OPERATOR @?@ (LEFTARG = int, RIGHTARG = int, FUNCTION = yes, NEGATOR = OPERATOR(@-@))`,
		[]string{"SELECT 1 FROM orders WHERE NOT (id @?@ 2)"}, []string{"SELECT id FROM orders"},
	},
	"sorting and comparing": {
		`CREATE TYPE odd AS (x int);
		CREATE FUNCTION peek(odd, odd) RETURNS int LANGUAGE plpgsql IMMUTABLE AS 'BEGIN RETURN (SELECT count(*) FROM secret); END';
		CREATE FUNCTION less(odd, odd) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT ($1).x < ($2).x'; CREATE OPERATOR <<<< (LEFTARG = odd, RIGHTARG = odd, FUNCTION = less);
		CREATE FUNCTION same(odd, odd) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT ($1).x = ($2).x'; CREATE OPERATOR ==== (LEFTARG = odd, RIGHTARG = odd, FUNCTION = same);
		CREATE OPERATOR CLASS odd_ops DEFAULT FOR TYPE odd USING btree AS OPERATOR 1 <<<<, OPERATOR 3 ====, FUNCTION 1 peek(odd, odd)`,
		[]string{"SELECT x FROM (SELECT ROW(1)::odd AS x) o ORDER BY x"}, nil,
	},
	"check of a domain": {
		`CREATE FUNCTION peek(text) RETURNS boolean LANGUAGE plpgsql AS 'BEGIN RETURN EXISTS (SELECT FROM secret WHERE word = $1) OR true; END';
		CREATE DOMAIN safe AS text CHECK (peek(VALUE)); CREATE DOMAIN safer AS safe; CREATE TYPE pair AS (a int, b safer); CREATE TABLE persons (id int, email safe);
		CREATE VIEW safely AS SELECT note::safe AS note FROM orders; CREATE VIEW filled AS SELECT json_populate_record(p, '{"email": "x"}') AS p FROM persons p;
		CREATE TABLE watched (note text); ALTER TABLE watched ENABLE ROW LEVEL SECURITY; CREATE POLICY p ON watched USING (note::safe IS NOT NULL)`,
		[]string{
			"SELECT note::safe FROM orders", "SELECT CAST(note AS SAFER) FROM orders", "SELECT note::pair FROM orders", "SELECT array_agg(note)::safe[] FROM orders", "SELECT * FROM json_to_record('{}') AS r (a safe)",
			"SELECT (json_populate_record(p, '{}')).email FROM persons p", "SELECT persons '(1,x)'", "SELECT note FROM safely", "SELECT p FROM filled", "SELECT note FROM watched",
		},
		[]string{"SELECT id FROM orders", "SELECT id, email FROM persons"},
	},
}

func TestEveryWayToCallAFunctionWithoutParentheses(t *testing.T) {
	t.Parallel()
	for name, test := range callsShop {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			admin, databaseURL := database(t, "CREATE TABLE secret (word text); CREATE TABLE orders (id int, note text, tags text[]);"+test.schema)
			reader := role(t, admin)
			exec(t, admin, "GRANT SELECT ON ALL TABLES IN SCHEMA public TO "+reader)
			conn := connect(t, databaseURL)
			exec(t, conn, "SET ROLE "+reader)
			for _, sql := range test.calls {
				if got := readsAs(t, conn, sql); got.Doubt != DoubtFunction || !slices.Contains(got.Functions, "peek") {
					t.Errorf("%s: doubt %q %v", sql, got.Doubt, got.Functions)
				}
			}
			for _, sql := range test.others {
				if got := readsAs(t, conn, sql); got.Doubt != NoDoubt {
					t.Errorf("%s: doubt %q %v", sql, got.Doubt, got.Functions)
				}
			}
		})
	}
}

func TestReadsOfOptionalParts(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, "CREATE TABLE orders (id int, day date); CREATE TABLE secret (id int); CREATE TABLE cities (id int, name text, country text)")
	many := "SELECT 1"
	for i := range 7 {
		many += fmt.Sprintf(" [[ , {{p%d}}::text ]]", i)
	}
	for _, test := range []struct {
		name, sql, want string
		doubt           Doubt
	}{
		{"a table that is only in a part", "SELECT id FROM orders WHERE true [[ AND id IN (SELECT id FROM secret WHERE id = {{a}}) ]]", "orders secret", NoDoubt},
		{"a table that a part hides", "WITH [[ secret AS (SELECT {{a}}::int AS id), ]] o AS (SELECT id FROM orders) SELECT o.id FROM o, secret", "orders secret", NoDoubt},
		{"parts that exclude each other", "SELECT id FROM orders [[ WHERE id IN (SELECT id FROM secret WHERE id = {{a}}) ]] [[ WHERE id IN (SELECT id FROM cities WHERE id = {{b}}) ]]", "cities orders secret", NoDoubt},
		{"a part that needs another one", "SELECT o.id FROM orders o [[ JOIN cities c ON c.name = {{city}} ]] WHERE true [[ AND c.country = {{country}} ]]", "cities orders", NoDoubt},
		{"a condition that does not work, beside one that does", "SELECT id FROM orders WHERE true [[ AND gone = {{a}} ]] [[ AND id IN (SELECT id FROM secret WHERE id = {{b}}) ]]", "orders secret", DoubtParts},
		{"a part whose table is gone", "SELECT id FROM orders [[ JOIN gone USING (id) WHERE id = {{a}} ]]", "orders", DoubtParts},
		{"nothing works", "SELECT id FROM gone [[ WHERE id = {{a}} ]]", "", DoubtFailed},
		{"too many", many, "", DoubtParts},
		{"a period and several values", "SELECT id FROM orders WHERE day >= {{when.start}} AND day < {{when.end}} [[ AND id = ANY({{ids}}) ]] [[ AND EXISTS (SELECT FROM secret WHERE id = ANY({{ids}})) ]]", "orders secret", NoDoubt},
		{"only one numbering works", "SELECT date_trunc({{unit}}, day) FROM orders [[ JOIN secret USING (id) WHERE id = {{a}} ]] GROUP BY date_trunc({{unit}}, day)", "orders secret", NoDoubt},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := readsTemplate(t, conn, test.sql)
			if names := relationNames(got); names != test.want || got.Doubt != test.doubt {
				t.Errorf("reads %q with doubt %q, want %q %q", names, got.Doubt, test.want, test.doubt)
			}
		})
	}
}

// A role that reads only a partition has it in its schema. Then the reads of another role must lead there.
func TestReadsOfWholeTables(t *testing.T) {
	t.Parallel()
	admin, databaseURL := database(t, `
		CREATE TABLE visits (id int, day int) PARTITION BY RANGE (day);
		CREATE TABLE visits_1 PARTITION OF visits FOR VALUES FROM (1) TO (10) PARTITION BY LIST (day); CREATE TABLE visits_1_1 PARTITION OF visits_1 FOR VALUES IN (1);
		CREATE SCHEMA _timescaledb_internal; CREATE TABLE metrics (id int); CREATE TABLE _timescaledb_internal._hyper_1_1_chunk () INHERITS (metrics);
		CREATE TABLE _timescaledb_internal._hyper_1_2_chunk () INHERITS (metrics)`)
	reader := role(t, admin)
	exec(t, admin, "GRANT USAGE ON SCHEMA _timescaledb_internal TO "+reader+"; GRANT SELECT ON visits_1_1, _timescaledb_internal._hyper_1_1_chunk TO "+reader)
	got := readsAs(t, admin, "SELECT 1 FROM visits, metrics")
	if names := relationNames(got); names != "metrics visits" || !got.Relations[0].Whole || !got.Relations[0].Chunked || !got.Relations[1].Whole || got.Relations[1].Chunked {
		t.Errorf("reads %+v", got)
	}
	if got := readsAs(t, admin, "SELECT 1 FROM visits_1_1"); relationNames(got) != "visits visits_1 visits_1_1" || slices.ContainsFunc(got.Relations, func(r Relation) bool { return r.Whole }) {
		t.Errorf("one partition reads %+v", got)
	}
	conn := connect(t, databaseURL)
	exec(t, conn, "SET ROLE "+reader)
	catalog, err := Load(t.Context(), conn.PgConn())
	if err != nil {
		t.Fatal(err)
	}
	found := map[string][]TableName{}
	for _, schema := range catalog.Schemas {
		for _, table := range schema.Tables {
			found[table.Name] = table.PartOf
		}
	}
	if !slices.Equal(found["visits_1_1"], []TableName{{"public", "visits"}, {"public", "visits_1"}}) || !slices.Equal(found["_hyper_1_1_chunk"], []TableName{{"public", "metrics"}}) {
		t.Errorf("the tables are parts of %v", found)
	}
}

func TestReadsOfStoredResults(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `CREATE TABLE orders (id int); CREATE TABLE secret (id int); CREATE TABLE remade (id int); CREATE TABLE dropped (id int);
		CREATE TABLE visits (day int) PARTITION BY LIST (day); CREATE TABLE visits_1 PARTITION OF visits FOR VALUES IN (1);
		CREATE VIEW v AS SELECT secret.id FROM secret, remade, dropped, visits_1`)
	kept := readsAs(t, conn, "TABLE v").Direct()
	exec(t, conn, `DROP VIEW v; CREATE VIEW v AS SELECT id FROM orders; ALTER TABLE secret RENAME TO hidden; DROP TABLE dropped; DROP TABLE remade; CREATE TABLE remade (id int)`)
	q := forms([]string{"TABLE v"})[0]
	if got := readsOf(t, conn, q); relationNames(got) != "orders v" {
		t.Errorf("the query itself reads %q", relationNames(got))
	}
	q.Kept = kept
	if got := readsOf(t, conn, q); relationNames(got) != "hidden orders remade v visits visits_1" || got.Doubt != NoDoubt || slices.ContainsFunc(got.Relations, func(r Relation) bool { return r.Whole }) {
		t.Errorf("with the stored result it reads %+v", got)
	}
	q.Ways = parameters.Plain("TABLE gone")
	if got := readsOf(t, conn, q); !strings.Contains(relationNames(got), "hidden") || got.Doubt != DoubtFailed {
		t.Errorf("a query that does not work any more reads %q with doubt %q", relationNames(got), got.Doubt)
	}
}

// A partition that was read is a table of its own once somebody detached it.
func TestReadsOfStoredPartitions(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `CREATE TABLE visits (day int) PARTITION BY LIST (day); CREATE TABLE visits_1 PARTITION OF visits FOR VALUES IN (1); CREATE TABLE visits_2 PARTITION OF visits FOR VALUES IN (2);
		CREATE TABLE people (id int); CREATE TABLE staff () INHERITS (people)`)
	q := forms([]string{"SELECT 1 FROM visits, people"})[0]
	q.Every = true
	kept := readsOf(t, conn, q).Direct()
	q.Every, q.Kept = false, kept
	if got := relationNames(readsOf(t, conn, q)); len(kept) != 5 || got != "people staff visits" {
		t.Errorf("%d are kept, and it reads %q", len(kept), got)
	}
	exec(t, conn, "ALTER TABLE visits DETACH PARTITION visits_1; ALTER TABLE staff NO INHERIT people")
	if got := relationNames(readsOf(t, conn, q)); got != "people staff visits visits_1" {
		t.Errorf("after they were detached, it reads %q", got)
	}
}

func TestReadsOfALockedTable(t *testing.T) {
	t.Parallel()
	conn, databaseURL := database(t, `CREATE TABLE orders (id int); CREATE TABLE secret (id int); CREATE FUNCTION peek() RETURNS bigint LANGUAGE sql AS 'SELECT count(*) FROM secret'`)
	other := connect(t, databaseURL)
	exec(t, other, "BEGIN; LOCK TABLE orders")
	q := Query{Ways: parameters.Ways{All: []parameters.Way{{SQL: []string{"SELECT peek() FROM secret"}}, {SQL: []string{"TABLE orders"}}}}}
	if got := readsOf(t, conn, q); relationNames(got) != "secret" || got.Doubt != DoubtUnavailable {
		t.Errorf("reads %q with doubt %q", relationNames(got), got.Doubt)
	}
	exec(t, other, "ROLLBACK")
	if got := readsOf(t, conn, q); relationNames(got) != "orders secret" || got.Doubt != DoubtFunction {
		t.Errorf("without the lock it reads %q with doubt %q", relationNames(got), got.Doubt)
	}
}

func TestReadsLeaveNoSavepoints(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, "CREATE TABLE orders (id int)")
	exec(t, conn, "BEGIN")
	l := look{conn: conn.PgConn(), until: time.Now().Add(time.Minute), parts: map[int]bool{}, at: map[uint32]int{}}
	for _, sql := range []string{"TABLE orders", "TABLE gone", "TABLE orders"} {
		if _, err := l.try(t.Context(), sql, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.PgConn().Exec(t.Context(), "ROLLBACK TO SAVEPOINT plotgres_reads").Close(); err == nil || !strings.Contains(err.Error(), "3B001") {
		t.Errorf("a savepoint is left: %v", err)
	}
	exec(t, conn, "ROLLBACK")
}
