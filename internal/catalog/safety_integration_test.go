//go:build integration

package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func scalar[T any](t *testing.T, conn *pgx.Conn, sql string) T {
	t.Helper()
	var value T
	if err := conn.QueryRow(t.Context(), sql, pgx.QueryExecModeExec).Scan(&value); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return value
}

// Whoever creates a view or a policy chooses functions that run with the role of
// the connection.
func TestJSONKeysKeepsRowsAndSettings(t *testing.T) {
	t.Parallel()
	admin, databaseURL := database(t, `
		CREATE TABLE log (id integer);
		CREATE FUNCTION write() RETURNS jsonb LANGUAGE plpgsql AS
			$$ BEGIN INSERT INTO public.log VALUES (1); RETURN '{"a": 1}'; END $$;
		CREATE FUNCTION unlock_and_write() RETURNS jsonb LANGUAGE plpgsql AS
			$$ BEGIN PERFORM set_config('transaction_read_only', 'off', false); RETURN public.write(); END $$;
		CREATE FUNCTION change_settings() RETURNS jsonb LANGUAGE plpgsql AS
			$$ BEGIN PERFORM set_config('search_path', 'evil', false); RETURN '{"a": 1}'; END $$;
		CREATE VIEW writes AS SELECT write() AS body;
		CREATE VIEW unlocks AS SELECT unlock_and_write() AS body;
		CREATE VIEW changes_settings AS SELECT change_settings() AS body;
		CREATE TABLE guarded (body jsonb);
		INSERT INTO guarded VALUES ('{"a": 1}');
		ALTER TABLE guarded ENABLE ROW LEVEL SECURITY;
		CREATE POLICY writing ON guarded USING (write() IS NOT NULL);`)
	name := role(t, admin)
	exec(t, admin, "GRANT SELECT ON writes, unlocks, changes_settings, guarded TO "+name+"; GRANT INSERT, SELECT ON log TO "+name)

	for _, begin := range []string{"", "BEGIN", "BEGIN ISOLATION LEVEL SERIALIZABLE", "BEGIN READ ONLY"} {
		conn := connect(t, databaseURL, "role", name)
		exec(t, conn, begin)
		status := conn.PgConn().TxStatus()
		for _, relation := range []string{"writes", "unlocks", "guarded"} {
			if _, err := LoadJSONKeys(t.Context(), conn.PgConn(), nil, "public", relation, "body", nil); err == nil {
				t.Errorf("%q: reading %s did not fail", begin, relation)
			}
		}
		// The transaction of the caller survives a failure.
		if got := conn.PgConn().TxStatus(); got != status {
			t.Errorf("%q: transaction status %q became %q", begin, status, got)
			continue
		}
		if _, err := LoadJSONKeys(t.Context(), conn.PgConn(), nil, "public", "changes_settings", "body", nil); err != nil {
			t.Errorf("%q: %v", begin, err)
		}
		equal(t, begin+": rows written", scalar[int](t, conn, "SELECT count(*) FROM public.log"), 0)
		equal(t, begin+": search_path", scalar[string](t, conn, "SHOW search_path"), `"$user", public`)
		equal(t, begin+": statement_timeout", scalar[string](t, conn, "SHOW statement_timeout"), "0")
		if begin != "BEGIN READ ONLY" {
			exec(t, conn, "INSERT INTO public.log VALUES (2)")
		}
		if begin == "" {
			exec(t, admin, "DELETE FROM log")
		}
	}
}

// PostgreSQL 14 and 15 let a function leave read-only mode by resetting the setting.
// The rollback undoes what it then does to tables, but not to sequences, so only the
// privileges of the role protect those. Later versions refuse the reset.
func TestEscapeFromReadOnlyMode(t *testing.T) {
	t.Parallel()
	admin, databaseURL := database(t, `
		CREATE TABLE log (id integer);
		CREATE SEQUENCE allowed;
		CREATE SEQUENCE forbidden;
		CREATE FUNCTION escape(sequence text) RETURNS jsonb LANGUAGE plpgsql AS $$ BEGIN
			PERFORM set_config('transaction_read_only', NULL, true);
			INSERT INTO public.log VALUES (1);
			PERFORM setval(sequence, 100);
			RETURN '{"a": 1}';
		END $$;
		CREATE VIEW changes_allowed AS SELECT escape('public.allowed') AS body;
		CREATE VIEW changes_forbidden AS SELECT escape('public.forbidden') AS body;`)
	name := role(t, admin)
	exec(t, admin, "GRANT SELECT ON changes_allowed, changes_forbidden TO "+name+
		"; GRANT INSERT ON log TO "+name+"; GRANT UPDATE ON SEQUENCE allowed TO "+name)
	canEscape := version(t, admin) < 16

	for _, transaction := range [][2]string{{"", ""}, {"BEGIN", "COMMIT"}} {
		begin, commit := transaction[0], transaction[1]
		exec(t, admin, "SELECT setval('allowed', 1)")
		conn := connect(t, databaseURL, "role", name)
		exec(t, conn, begin)
		_, err := LoadJSONKeys(t.Context(), conn.PgConn(), nil, "public", "changes_allowed", "body", nil)
		equal(t, begin+": escaped", err == nil, canEscape)
		_, err = LoadJSONKeys(t.Context(), conn.PgConn(), nil, "public", "changes_forbidden", "body", nil)
		equal(t, begin+": changed a sequence without the privilege", err == nil, false)
		exec(t, conn, commit)

		want := int64(1)
		if canEscape {
			want = 100
		}
		equal(t, begin+": allowed sequence", scalar[int64](t, admin, "SELECT last_value FROM allowed"), want)
		equal(t, begin+": forbidden sequence", scalar[int64](t, admin, "SELECT last_value FROM forbidden"), int64(1))
		equal(t, begin+": rows written", scalar[int](t, admin, "SELECT count(*) FROM log"), 0)
	}
}

// interceptor calls before with everything the client sends.
type interceptor struct {
	net.Conn
	before func(message []byte)
}

func (i interceptor) Write(message []byte) (int, error) {
	i.before(message)
	return i.Conn.Write(message)
}

// A context that is already cancelled sends nothing, so there is nothing to undo.
func TestCancelledContextKeepsTheTransaction(t *testing.T) {
	t.Parallel()
	admin, databaseURL := database(t, `
		CREATE TABLE t (body jsonb);
		CREATE TABLE log (id integer);
		CREATE MATERIALIZED VIEW view AS SELECT 1 AS id;`)
	cfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	afterFirstPart := func() {}
	dial := cfg.DialFunc
	cfg.DialFunc = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		return interceptor{conn, func(message []byte) {
			if bytes.Contains(message, []byte("RELEASE SAVEPOINT")) {
				afterFirstPart()
			}
		}}, err
	}
	conn, err := pgx.ConnectConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })

	jsonKeys := func(ctx context.Context) error {
		_, err := LoadJSONKeys(ctx, conn.PgConn(), nil, "public", "t", "body", nil)
		return err
	}
	tests := []struct {
		name  string
		later bool // Cancelled between the two parts, not before the call.
		run   func(context.Context) error
	}{
		{"Load", false, func(ctx context.Context) error {
			_, err := Load(ctx, conn.PgConn())
			return err
		}},
		{"LoadMaterializedView", false, func(ctx context.Context) error {
			_, err := LoadMaterializedView(ctx, conn.PgConn(), "public", "view")
			return err
		}},
		{"LoadJSONKeys", false, jsonKeys},
		{"LoadJSONKeys between its parts", true, jsonKeys},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			exec(t, conn, "BEGIN; INSERT INTO log VALUES (1)")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if test.later {
				afterFirstPart = cancel
				defer func() { afterFirstPart = func() {} }()
			} else {
				cancel()
			}
			if err := test.run(ctx); !errors.Is(err, context.Canceled) {
				t.Errorf("error = %v, want Canceled", err)
			}
			equal(t, "transaction status", string(conn.PgConn().TxStatus()), "T")
			exec(t, conn, "COMMIT")
			equal(t, "rows written", scalar[int](t, admin, "SELECT count(*) FROM log"), 1)
			exec(t, admin, "DELETE FROM log")
		})
	}
}

// The two parts of LoadJSONKeys share one limit, also while they wait for a lock.
func TestJSONKeysTimeLimitCoversTheColumnCheck(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		held time.Duration
	}{
		{"lock is never released", time.Minute},
		{"lock is released before slow data", jsonKeysTime * 3 / 5},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			admin, databaseURL := database(t, "CREATE VIEW slow AS SELECT jsonb_build_object('a', pg_sleep(60)::text) AS body")
			conn := connect(t, databaseURL)
			// Loads what the session caches before the lock blocks it.
			mustLoad(t, conn)
			exec(t, admin, "BEGIN; LOCK TABLE pg_catalog.pg_attribute IN ACCESS EXCLUSIVE MODE")
			start := time.Now()
			released := make(chan error, 1)
			stop := make(chan struct{})
			go func() {
				select {
				case <-time.After(test.held):
				case <-stop:
				}
				released <- admin.PgConn().Exec(context.Background(), "ROLLBACK").Close()
			}()

			ctx, cancel := context.WithTimeout(t.Context(), 4*jsonKeysTime)
			defer cancel()
			_, err := LoadJSONKeys(ctx, conn.PgConn(), nil, "public", "slow", "body", nil)
			elapsed := time.Since(start)
			close(stop)
			if err := <-released; err != nil {
				t.Fatal(err)
			}
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("error = %v, want DeadlineExceeded", err)
			}
			if elapsed > jsonKeysTime*3/2 {
				t.Errorf("gave up after %v", elapsed)
			}
			equal(t, "connection still usable", !conn.IsClosed(), true)
		})
	}
}

// In a transaction of the caller, a statement can see another table under the name
// that the previous one read, with the same columns.
func TestTablesReplacedBetweenStatements(t *testing.T) {
	t.Parallel()
	for name, replace := range map[string]string{
		"renamed":        "ALTER TABLE s.a RENAME TO old; CREATE TABLE s.a (id integer NOT NULL)",
		"dropped":        "DROP TABLE s.a; CREATE TABLE s.a (id integer NOT NULL)",
		"swapped":        "ALTER TABLE s.a RENAME TO c; ALTER TABLE s.b RENAME TO a; ALTER TABLE s.c RENAME TO b",
		"another schema": "ALTER SCHEMA s RENAME TO old; CREATE SCHEMA s; CREATE TABLE s.a (id integer NOT NULL)",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			conn, databaseURL := database(t, `CREATE SCHEMA s;
				CREATE TABLE s.a (id integer PRIMARY KEY); CREATE TABLE s.b (id integer NOT NULL);`)
			exec(t, conn, "BEGIN; SET LOCAL search_path = pg_catalog")
			l := newLoader(conn.PgConn(), maxCatalogBytes)
			if err := l.relations(t.Context()); err != nil {
				t.Fatal(err)
			}
			exec(t, connect(t, databaseURL), replace)
			if err := l.constraints(t.Context()); !errors.Is(err, errChanged) {
				t.Errorf("error = %v, want errChanged", err)
			}
		})
	}
}

// Every transaction of the writer moves the primary key to another column and gives
// that column the old name, so that the key is always called id.
func TestKeysMatchColumnsWhileTheSchemaChanges(t *testing.T) {
	t.Parallel()
	conn, databaseURL := database(t, "CREATE TABLE t (id integer CONSTRAINT key PRIMARY KEY, other integer NOT NULL)")
	for _, begin := range []string{"", "BEGIN"} {
		stop := churn(t, databaseURL, `BEGIN;
			ALTER TABLE t DROP CONSTRAINT key;
			ALTER TABLE t RENAME id TO moving; ALTER TABLE t RENAME other TO id; ALTER TABLE t RENAME moving TO other;
			ALTER TABLE t ADD CONSTRAINT key PRIMARY KEY (id);
			COMMIT`)
		exec(t, conn, begin)
		loaded := 0
		// On a busy machine, the first consistent catalog can take longer.
		start := time.Now()
		for time.Since(start) < 2*time.Second || loaded == 0 && time.Since(start) < 30*time.Second {
			c, err := Load(t.Context(), conn.PgConn())
			if begin != "" && errors.Is(err, errChanged) {
				// Without one snapshot for all statements, it may give up but not be wrong.
				continue
			}
			if err != nil {
				t.Errorf("%q: %v", begin, err)
				break
			}
			if key := find(t, c, "public", "t").PrimaryKey; !slices.Equal(key, []string{"id"}) {
				t.Errorf("%q: primary key = %v, want [id]", begin, key)
				break
			}
			loaded++
		}
		stop()
		if loaded == 0 {
			t.Errorf("%q: the catalog was never loaded", begin)
		}
		if begin != "" {
			exec(t, conn, "ROLLBACK")
		}
	}
}

// churn runs statements again and again, each in its own transaction unless they
// say otherwise, until the returned function is called or the test ends.
func churn(t *testing.T, databaseURL string, statements ...string) (stop func()) {
	t.Helper()
	conn := connect(t, databaseURL)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			for _, sql := range statements {
				if _, err := conn.PgConn().Exec(context.WithoutCancel(ctx), sql).ReadAll(); err != nil {
					t.Errorf("%s: %v", sql, err)
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
		}
	}()
	stop = func() {
		cancel()
		<-done
	}
	// Also after a failure. The last cleanup runs first, so the connection is still open.
	t.Cleanup(stop)
	return stop
}

func TestObjectsDroppedWhileLoading(t *testing.T) {
	t.Parallel()
	conn, databaseURL := database(t, "CREATE TABLE stays (id integer PRIMARY KEY)")
	stopView := churn(t, databaseURL,
		"CREATE MATERIALIZED VIEW view AS SELECT * FROM stays", "SELECT pg_sleep(0.01)", "DROP MATERIALIZED VIEW view")
	stopTable := churn(t, databaseURL,
		"CREATE TYPE mood AS ENUM ('good')",
		"CREATE TABLE parent (id mood PRIMARY KEY, n integer) PARTITION BY LIST (id)",
		"CREATE TABLE child PARTITION OF parent FOR VALUES IN ('good')",
		"ALTER TABLE parent DROP COLUMN n",
		"DROP TABLE parent",
		"DROP TYPE mood",
	)
	// Without these the test could pass although the reader never met the changes.
	seen := map[string]int{"table": 0, "no table": 0, "view": 0, "no view": 0}
	enough := func() bool {
		for _, count := range seen {
			if count < 5 {
				return false
			}
		}
		return true
	}
	// However long it takes. It fails if the changes stop.
	for !enough() && !t.Failed() {
		c := mustLoad(t, conn)
		find(t, c, "public", "stays")
		if slices.Contains(tableNames(c), "public.parent") {
			seen["table"]++
		} else {
			seen["no table"]++
		}
		_, err := LoadMaterializedView(t.Context(), conn.PgConn(), "public", "view")
		switch {
		case err == nil:
			seen["view"]++
		case errors.Is(err, ErrNotFound):
			seen["no view"]++
		default:
			t.Fatal(err)
		}
	}
	stopView()
	stopTable()
}

func TestInheritanceParentsAreMarked(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE TABLE parent (id integer PRIMARY KEY);
		CREATE TABLE child () INHERITS (parent);
		CREATE TABLE former (id integer PRIMARY KEY);
		CREATE TABLE former_child () INHERITS (former);
		DROP TABLE former_child;
		CREATE TABLE parts (id integer) PARTITION BY RANGE (id);
		CREATE TABLE part PARTITION OF parts FOR VALUES FROM (0) TO (10);
		INSERT INTO parent VALUES (1); INSERT INTO child VALUES (1);
		ANALYZE;`)
	c := mustLoad(t, conn)
	for table, want := range map[string]bool{"parent": true, "child": false, "former": false, "parts": false} {
		equal(t, table+" has children", find(t, c, "public", table).HasChildren, want)
	}
	equal(t, "estimate, which would leave out the children", find(t, c, "public", "parent").EstimatedRows, (*int64)(nil))
}

func TestUniqueIndexes(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE TABLE t (a integer, b integer, c text, d integer, CONSTRAINT k UNIQUE (a), CONSTRAINT later UNIQUE (a, b, c) DEFERRABLE);
		CREATE UNIQUE INDEX i0 ON t (d) INCLUDE (c);
		CREATE UNIQUE INDEX i1 ON t (b, a);
		CREATE UNIQUE INDEX i2 ON t (b, a); -- The same columns again.
		CREATE UNIQUE INDEX i3 ON t (b) WHERE a > 0;
		CREATE UNIQUE INDEX i4 ON t (lower(c));
		CREATE UNIQUE INDEX i5 ON t (b, lower(c));
		CREATE INDEX i6 ON t (c);
		CREATE MATERIALIZED VIEW m AS SELECT 1 AS id;
		CREATE UNIQUE INDEX ON m (id);
		CREATE TABLE invalid (a integer);
		INSERT INTO invalid VALUES (1), (1);
		CREATE TABLE parts (id integer) PARTITION BY RANGE (id);
		CREATE UNIQUE INDEX ON parts (id);`)
	_, err := conn.Exec(t.Context(), "CREATE UNIQUE INDEX CONCURRENTLY ON invalid (a)", pgx.QueryExecModeExec)
	if err == nil {
		t.Fatal("the index should be invalid")
	}
	c := mustLoad(t, conn)
	for table, want := range map[string][][]string{
		"t": {{"d"}, {"b", "a"}, {"a"}, {"a", "b", "c"}}, "m": {{"id"}}, "invalid": nil, "parts": {{"id"}},
	} {
		equal(t, "unique of "+table, find(t, c, "public", table).Unique, want)
	}
}

// The foreign key uses the index, but does not say that the column is unique.
func TestUniqueIndexBehindSelfReference(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE TABLE t (code integer, parent integer);
		CREATE UNIQUE INDEX ON t (code);
		ALTER TABLE t ADD CONSTRAINT to_parent FOREIGN KEY (parent) REFERENCES t (code);`)
	table := find(t, mustLoad(t, conn), "public", "t")
	equal(t, "unique", table.Unique, [][]string{{"code"}})
	equal(t, "foreign keys", table.ForeignKeys, []ForeignKey{
		{"to_parent", []string{"parent"}, Reference{"public", "t", []string{"code"}}},
	})
}

// An index can tell apart values that are equal in the collation of the column.
func TestUniqueIndexesWithAnotherCollation(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE COLLATION ignores_case (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
		CREATE COLLATION ignores_accents (provider = icu, locale = 'und-u-ks-level1', deterministic = false);
		CREATE TABLE t (n integer, included text COLLATE ignores_case,
			same text COLLATE ignores_case, bytes text COLLATE ignores_case, looser text COLLATE ignores_case,
			exact text, stricter text);
		CREATE UNIQUE INDEX i1 ON t (same) INCLUDE (included);
		CREATE UNIQUE INDEX i2 ON t (bytes COLLATE "C");
		CREATE UNIQUE INDEX i3 ON t (n, bytes COLLATE "C");
		CREATE UNIQUE INDEX i4 ON t (looser COLLATE ignores_accents);
		CREATE UNIQUE INDEX i5 ON t (exact COLLATE "C");
		CREATE UNIQUE INDEX i6 ON t (stricter COLLATE ignores_case);
		INSERT INTO t (bytes) VALUES ('a'), ('A');`)
	equal(t, "rows equal to one value", scalar[int](t, conn, "SELECT count(*) FROM t WHERE bytes = 'a'"), 2)
	equal(t, "unique", find(t, mustLoad(t, conn), "public", "t").Unique, [][]string{{"same"}, {"exact"}, {"stricter"}})
}

// Whatever the limit, a cut catalog has everything up to one point of each step.
func TestTruncatedKeysAndLabels(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE TYPE large AS ENUM ('`+strings.Repeat("a", 60)+`', '`+strings.Repeat("b", 60)+`', '`+strings.Repeat("c", 60)+`');
		CREATE TYPE small AS ENUM ('c');
		CREATE TYPE smaller AS ENUM ('');
		CREATE TABLE a (a large, b small, c smaller, d integer, e integer, f integer, PRIMARY KEY (a, b, c, d, e, f),
			UNIQUE (f, e, d, c, b, a));
		CREATE TABLE b (id integer PRIMARY KEY, later integer);`)
	if version(t, conn) >= 18 {
		exec(t, conn, "ALTER TABLE b ADD CONSTRAINT later NOT NULL later NOT VALID")
	}
	encode := func(c *Catalog) string {
		c.LoadedAt = time.Time{}
		encoded, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	full := mustLoad(t, conn)
	cutKeys, cutLabels := false, false
	for limit := 0; limit < 2*full.size; limit += 25 {
		c, err := load(t.Context(), conn.PgConn(), limit)
		if err != nil {
			t.Fatal(err)
		}
		if c.size > limit {
			t.Errorf("limit %d: size = %d", limit, c.size)
		}
		for range 3 {
			again, err := load(t.Context(), conn.PgConn(), limit)
			if err != nil {
				t.Fatal(err)
			}
			if first, second := encode(c), encode(again); first != second {
				t.Fatalf("limit %d gives two catalogs:\n%s\n%s", limit, first, second)
			}
		}
		if !c.Truncated {
			equal(t, "complete catalog", encode(c), encode(full))
			continue
		}
		if len(tableNames(c)) < 2 {
			continue
		}
		a, b := find(t, c, "public", "a"), find(t, c, "public", "b")
		if a.PrimaryKey == nil && b.PrimaryKey != nil {
			t.Errorf("limit %d: a has no primary key but b has", limit)
		}
		cutKeys = cutKeys || b.PrimaryKey == nil
		equal(t, "nullable", b.Columns[1].Nullable, true)

		// The types were created in this order.
		var labels [3]int
		for i := range labels {
			labels[i] = len(c.Types[a.Columns[i].TypeOID].Values)
		}
		if !slices.Contains([][3]int{{}, {3}, {3, 1}, {3, 1, 1}}, labels) {
			t.Errorf("limit %d: labels = %v", limit, labels)
		}
		cutLabels = cutLabels || labels != [3]int{3, 1, 1}
	}
	if !cutKeys || !cutLabels {
		t.Error("no limit cut the keys or the labels")
	}
}

func TestHiddenKeysUseNoSpace(t *testing.T) {
	t.Parallel()
	admin, databaseURL := database(t, `
		CREATE TABLE target (id integer PRIMARY KEY, secret integer UNIQUE);
		CREATE TABLE t (id integer PRIMARY KEY, a integer, b integer REFERENCES target (secret),
			CONSTRAINT hidden UNIQUE (id, a));`)
	name := role(t, admin)
	exec(t, admin, "GRANT SELECT (id) ON target TO "+name+"; GRANT SELECT (id, b) ON t TO "+name)
	conn := connect(t, databaseURL, "role", name)
	before := mustLoad(t, conn).size
	exec(t, admin, "ALTER TABLE t DROP CONSTRAINT hidden, DROP CONSTRAINT t_b_fkey")
	equal(t, "size with hidden keys", before, mustLoad(t, conn).size)
}
