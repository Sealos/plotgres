//go:build integration

package store

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/store/schema"
	"github.com/Sealos/plotgres/internal/testdb"
)

const otherName = `My "BI" data`

// start does what a server does first, and returns the store and its log.
func start(t *testing.T, databaseURL, name string) (*Store, string) {
	t.Helper()
	s, err := Open(t.Context(), databaseURL, name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	logs := &strings.Builder{}
	if err := s.Migrate(t.Context(), slog.New(slog.NewTextHandler(logs, nil))); err != nil {
		t.Fatal(err)
	}
	return s, logs.String()
}

func addUser(t *testing.T, s *Store, name string) {
	t.Helper()
	if _, err := s.pool.Exec(t.Context(), "INSERT INTO plotgres.users (email, name, role) VALUES ($1 || '@example.com', $1, 'viewer')", name); err != nil {
		t.Fatal(err)
	}
}

func TestInstallationsShareADatabase(t *testing.T) {
	t.Parallel()
	databaseURL := testdb.New(t)
	names := []string{schema.Default, otherName, "bi"}
	stores := make([]*Store, 2*len(names)) // Two instances of each.
	errs := make([]error, len(stores))
	var wg sync.WaitGroup
	for i := range stores {
		s, err := Open(t.Context(), databaseURL, names[i%len(names)])
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		stores[i] = s
		wg.Go(func() { errs[i] = s.Migrate(t.Context(), slog.New(slog.DiscardHandler)) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("instance %d: %v", i, err)
		}
	}
	for i, name := range names {
		addUser(t, stores[i], strings.ToLower(strings.Map(func(r rune) rune {
			if strings.ContainsRune(` "`, r) {
				return -1
			}
			return r
		}, name)))
	}
	conn := testdb.Connect(t, databaseURL, schema.Default)
	for i, name := range names {
		if got := scalar[int](t, stores[i+len(names)].pool, "SELECT count(*) FROM plotgres.users"); got != 1 {
			t.Errorf("%s has %d users", name, got)
		}
		var users int
		if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM "+pgx.Identifier{name, "users"}.Sanitize()).Scan(&users); err != nil || users != 1 {
			t.Errorf("the schema %s has %d users, %v", name, users, err)
		}
	}
	rows, _ := conn.Query(t.Context(), "SELECT nspname::text FROM pg_namespace WHERE oid IN ("+schema.Installations+") ORDER BY nspname")
	if found, err := pgx.CollectRows(rows, pgx.RowTo[string]); err != nil || strings.Join(found, ",") != otherName+",bi,plotgres" {
		t.Errorf("recognised %q, %v", found, err)
	}
}

// One installation that holds its locks does not make another one wait.
func TestInstallationsHaveTheirOwnLocks(t *testing.T) {
	t.Parallel()
	databaseURL := testdb.New(t)
	const lock = "SELECT pg_try_advisory_lock(hashtextextended('plotgres retention: ' || $1, 0))"
	for _, name := range []string{schema.Default, otherName} {
		conn := testdb.Connect(t, databaseURL, name)
		var locked bool
		if err := conn.QueryRow(t.Context(), lock, "x").Scan(&locked); err != nil || !locked {
			t.Errorf("%s: %t, %v", name, locked, err)
		}
		if err := conn.QueryRow(t.Context(), "SELECT pg_try_advisory_lock(7203684113)").Scan(&locked); err != nil || !locked {
			t.Errorf("%s: %t, %v", name, locked, err)
		}
		if err := conn.QueryRow(t.Context(), "SELECT pg_try_advisory_lock($1)", schema.LockKey(name)).Scan(&locked); err != nil || !locked {
			t.Errorf("%s: %t, %v", name, locked, err)
		}
	}
}

// The role may use one schema that belongs to someone else, and nothing more.
func TestSchemaWhereTheRoleMayOnlyCreateTables(t *testing.T) {
	t.Parallel()
	databaseURL := testdb.New(t)
	for _, name := range []string{schema.Default, otherName} {
		admin := testdb.Connect(t, databaseURL, name)
		exec := func(sql string) {
			t.Helper()
			if _, err := admin.PgConn().Exec(context.Background(), sql).ReadAll(); err != nil {
				t.Errorf("%s: %v", sql, err)
			}
		}
		var role string
		if err := admin.QueryRow(t.Context(), "SELECT 'plotgres_role_' || replace(gen_random_uuid()::text, '-', '')").Scan(&role); err != nil {
			t.Fatal(err)
		}
		exec("CREATE ROLE " + role + "; CREATE SCHEMA plotgres; GRANT USAGE, CREATE ON SCHEMA plotgres TO " + role +
			"; REVOKE ALL ON SCHEMA public FROM PUBLIC; REVOKE TEMPORARY ON DATABASE " + admin.Config().Database + " FROM PUBLIC")
		t.Cleanup(func() {
			conn, err := pgx.Connect(context.Background(), databaseURL)
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = conn.Close(context.Background()) }()
			if _, err := conn.PgConn().Exec(context.Background(), "DROP OWNED BY "+role+"; DROP ROLE "+role).ReadAll(); err != nil {
				t.Error(err)
			}
		})
		s, _ := start(t, testdb.WithParameters(t, databaseURL, map[string][]string{"role": {role}}), name)
		addUser(t, s, "ada")
		var owners string
		err := admin.QueryRow(t.Context(), "SELECT coalesce(string_agg(DISTINCT tableowner::text, ','), '') FROM pg_tables WHERE schemaname = $1", name).Scan(&owners)
		if err != nil || owners != role {
			t.Errorf("the tables in %s belong to %q, %v", name, owners, err)
		}
	}
}

func TestChangedNameWarnsAboutOldData(t *testing.T) {
	t.Parallel()
	const warning = "the data of another Plotgres"
	databaseURL := testdb.New(t)
	old, logs := start(t, databaseURL, schema.Default)
	if strings.Contains(logs, warning) {
		t.Errorf("the first installation warns: %s", logs)
	}
	addUser(t, old, "ada")
	// At each start, until somebody uses the new one.
	for range 2 {
		if _, logs = start(t, databaseURL, otherName); !strings.Contains(logs, warning) || !strings.Contains(logs, "level=WARN") || !strings.Contains(logs, "other_schemas=[plotgres]") {
			t.Errorf("no warning about the old data: %s", logs)
		}
	}
	if _, logs = start(t, databaseURL, schema.Default); strings.Contains(logs, warning) {
		t.Errorf("the old installation warns: %s", logs)
	}

	// The way of the guide, on a database without the new schema.
	databaseURL = testdb.New(t)
	old, _ = start(t, databaseURL, schema.Default)
	addUser(t, old, "ada")
	old.Close()
	if _, err := testdb.Connect(t, databaseURL, schema.Default).Exec(t.Context(), "ALTER SCHEMA plotgres RENAME TO "+pgx.Identifier{otherName}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	renamed, logs := start(t, databaseURL, otherName)
	if got := scalar[int](t, renamed.pool, "SELECT count(*) FROM plotgres.users"); got != 1 || logs != "" {
		t.Errorf("%d users after the schema was renamed, log %q", got, logs)
	}
	// And back to the default.
	if _, logs = start(t, databaseURL, schema.Default); !strings.Contains(logs, warning) {
		t.Errorf("no warning about the other name: %s", logs)
	}
}

func TestSchemaOfAnotherProgram(t *testing.T) {
	t.Parallel()
	databaseURL := testdb.New(t)
	if _, err := testdb.Connect(t, databaseURL, schema.Default).Exec(t.Context(), "CREATE SCHEMA shop CREATE TABLE schema_migrations (version text)"); err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.Context(), databaseURL, "shop")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Migrate(t.Context(), slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "choose another with PLOTGRES_DATABASE_SCHEMA") {
		t.Errorf("error = %v", err)
	}
}
