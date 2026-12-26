//go:build integration

package store

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/store/schema"
	"github.com/Sealos/plotgres/internal/testdb"
)

func open(t *testing.T, databaseURL string) *Store {
	t.Helper()
	s, err := Open(t.Context(), databaseURL, testdb.Schema())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.Migrate(t.Context(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	return s
}

func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return poolFor(t, testdb.New(t))
}

func poolFor(t *testing.T, databaseURL string) *pgxpool.Pool {
	t.Helper()
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	schema.Use(config.ConnConfig, testdb.Schema())
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func scalar[T any](t *testing.T, pool *pgxpool.Pool, sql string) T {
	t.Helper()
	var value T
	if err := pool.QueryRow(t.Context(), sql).Scan(&value); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return value
}

// fixture builds migrations on top of the real first one, which creates the
// history table.
func fixture(t *testing.T, sql ...string) []migration {
	t.Helper()
	first, err := loadMigrations(embeddedMigrations)
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{"0001_create_schema.sql": {Data: []byte(first[0].sql)}}
	for i, content := range sql {
		files["000"+string(rune('2'+i))+"_step.sql"] = &fstest.MapFile{Data: []byte(content)}
	}
	migrations, err := loadMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	return migrations
}

func TestOpenMigratesOnce(t *testing.T) {
	t.Parallel()
	databaseURL := testdb.New(t)

	first := open(t, databaseURL)
	const history = "SELECT string_agg(version || ' ' || applied_at, ',') FROM plotgres.schema_migrations"
	before := scalar[string](t, first.pool, history)

	second := open(t, databaseURL)
	if after := scalar[string](t, second.pool, history); after != before {
		t.Errorf("history changed from %q to %q", before, after)
	}
}

func TestConcurrentInstancesMigrateSafely(t *testing.T) {
	t.Parallel()
	// An existing database can have a different default, and the stricter levels
	// would read the history as it was before waiting for the lock.
	for _, isolation := range []string{"read committed", "serializable"} {
		t.Run(isolation, func(t *testing.T) {
			t.Parallel()
			databaseURL := testdb.WithParameters(t, testdb.New(t), url.Values{"default_transaction_isolation": {isolation}})
			testConcurrentMigration(t, databaseURL, 300*time.Millisecond)
		})
	}
}

func TestMigrationIgnoresTimeoutsOfTheRole(t *testing.T) {
	t.Parallel()
	databaseURL := testdb.New(t)
	settings := []string{"statement_timeout", "lock_timeout", "idle_in_transaction_session_timeout"}
	pool := poolFor(t, databaseURL)
	if scalar[bool](t, pool, "SELECT current_setting('server_version_num')::integer >= 170000") {
		settings = append(settings, "transaction_timeout")
	}
	for _, setting := range settings {
		// Shorter than each migration, and than the wait for another instance. Yet
		// long enough for a busy machine to reach the statement that lifts it.
		databaseURL = testdb.WithParameters(t, databaseURL, url.Values{setting: {"3000"}})
	}
	testConcurrentMigration(t, databaseURL, 3500*time.Millisecond)
}

func testConcurrentMigration(t *testing.T, databaseURL string, step time.Duration) {
	t.Helper()
	// Each step fails if it runs twice; the sleep makes the instances overlap.
	sleep := fmt.Sprintf("SELECT pg_sleep(%f); ", step.Seconds())
	migrations := fixture(t,
		sleep+"CREATE TABLE plotgres.a (id integer);",
		sleep+"CREATE TABLE plotgres.b (id integer);",
	)

	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		// Separate pools, as separate processes would have.
		pool := poolFor(t, databaseURL)
		wg.Go(func() {
			errs[i] = migrate(t.Context(), pool, testdb.Schema(), migrations, slog.New(slog.DiscardHandler))
		})
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Errorf("instance %d: %v", i, err)
		}
	}
	pool := poolFor(t, databaseURL)
	if got := scalar[int](t, pool, "SELECT count(*) FROM plotgres.schema_migrations"); got != len(migrations) {
		t.Errorf("%d migrations recorded, want %d", got, len(migrations))
	}
}

func TestFailedMigrationLeavesNoTrace(t *testing.T) {
	t.Parallel()
	pool := newPool(t)
	logger := slog.New(slog.DiscardHandler)

	broken := fixture(t, "CREATE TABLE plotgres.a (id integer);", "CREATE TABLE plotgres.b (id integer); SELECT 1/0;")
	err := migrate(t.Context(), pool, testdb.Schema(), broken, logger)
	if err == nil || !strings.Contains(err.Error(), "0003_step") {
		t.Fatalf("error = %v, want one naming 0003_step", err)
	}
	if got := scalar[int](t, pool, "SELECT max(version) FROM plotgres.schema_migrations"); got != 2 {
		t.Errorf("last recorded version = %d, want 2", got)
	}
	if scalar[bool](t, pool, "SELECT to_regclass('plotgres.b') IS NOT NULL") {
		t.Error("the failed migration was partly applied")
	}

	fixed := fixture(t, "CREATE TABLE plotgres.a (id integer);", "CREATE TABLE plotgres.b (id integer);")
	if err := migrate(t.Context(), pool, testdb.Schema(), fixed, logger); err != nil {
		t.Errorf("a corrected migration did not apply: %v", err)
	}
}

func TestMigrateRejectsForeignHistory(t *testing.T) {
	t.Parallel()
	pool := newPool(t)
	logger := slog.New(slog.DiscardHandler)
	if err := migrate(t.Context(), pool, testdb.Schema(), fixture(t, "SELECT 1;"), logger); err != nil {
		t.Fatal(err)
	}

	tests := map[string]struct {
		migrations []migration
		want       string
	}{
		"edited migration": {fixture(t, "SELECT 2;"), "must not be edited"},
		"older version":    {fixture(t), "does not know"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			err := migrate(t.Context(), pool, testdb.Schema(), test.migrations, logger)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestMigrateIntoExistingSchemaWithoutCreatePrivilege(t *testing.T) {
	t.Parallel()
	pool := newPool(t)
	role := "plotgres_role_" + scalar[string](t, pool, "SELECT replace(gen_random_uuid()::text, '-', '')")
	for _, sql := range []string{
		"CREATE ROLE " + role,
		"CREATE SCHEMA plotgres AUTHORIZATION " + role,
	} {
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, sql := range []string{"DROP OWNED BY " + role, "DROP ROLE " + role} {
			if _, err := pool.Exec(context.Background(), sql); err != nil {
				t.Errorf("%s: %v", sql, err)
			}
		}
	})

	cfg := pool.Config()
	cfg.ConnConfig.RuntimeParams["role"] = role
	restricted, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer restricted.Close()
	if err := migrate(t.Context(), restricted, testdb.Schema(), fixture(t), slog.New(slog.DiscardHandler)); err != nil {
		t.Error(err)
	}
}

func TestPingFailsWhenDatabaseIsGone(t *testing.T) {
	t.Parallel()
	databaseURL := testdb.New(t)
	s := open(t, databaseURL)
	if err := s.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	testdb.Drop(t, databaseURL)
	if err := s.Ping(t.Context()); err == nil {
		t.Error("Ping succeeded without a database")
	}
}

func TestLastSignInComesFromExistingSessions(t *testing.T) {
	t.Parallel()
	pool := newPool(t)
	logger := slog.New(slog.DiscardHandler)
	migrations, err := loadMigrations(embeddedMigrations)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate(t.Context(), pool, testdb.Schema(), migrations[:6], logger); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `
		WITH people AS (
			INSERT INTO plotgres.users (email, name, role, password_hash)
			VALUES ('a@example.com', 'A', 'viewer', '$argon2id$'), ('b@example.com', 'B', 'viewer', '$argon2id$')
			RETURNING id, name)
		INSERT INTO plotgres.sessions (token_hash, user_id, created_at, expires_at)
		SELECT sha256(day::text::bytea), id, day, '2027-01-01'
		FROM people, unnest(ARRAY['2026-01-02', '2026-01-03', '2026-01-01']::timestamptz[]) AS day WHERE name = 'A'`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(t.Context(), pool, testdb.Schema(), migrations, logger); err != nil {
		t.Fatal(err)
	}
	if !scalar[bool](t, pool, "SELECT last_sign_in_at = '2026-01-03'::timestamptz FROM plotgres.users WHERE name = 'A'") {
		t.Error("the newest session was not taken over")
	}
	if !scalar[bool](t, pool, "SELECT last_sign_in_at IS NULL FROM plotgres.users WHERE name = 'B'") {
		t.Error("a sign-in was made up")
	}
}

// The email address of someone who was deactivated can belong to someone else by now.
func TestEmailDoesNotConnectWhoWasDeactivatedBefore(t *testing.T) {
	t.Parallel()
	pool := newPool(t)
	logger := slog.New(slog.DiscardHandler)
	migrations, err := loadMigrations(embeddedMigrations)
	if err != nil {
		t.Fatal(err)
	}
	before := slices.IndexFunc(migrations, func(m migration) bool { return strings.Contains(m.name, "create_user_identities") })
	if err := migrate(t.Context(), pool, testdb.Schema(), migrations[:before], logger); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `
		WITH u AS (
			INSERT INTO plotgres.users (email, name, role, active) VALUES
				('a@example.com', 'always active', 'editor', true), ('b@example.com', 'inactive', 'editor', false),
				('c@example.com', 'active again', 'editor', true), ('d@example.com', 'by themselves', 'administrator', true),
				('e@example.com', 'did it to someone', 'administrator', true)
			RETURNING id, name),
		e AS (
			INSERT INTO plotgres.audit_events (action, actor_id, actor_name, target_kind, target_id, target_name)
			SELECT 'user_changed', a.id, a.name, CASE WHEN a.id <> u.id THEN 'user' END, nullif(u.id, a.id), CASE WHEN a.id <> u.id THEN u.name END
			FROM u JOIN u a ON a.name = CASE u.name WHEN 'by themselves' THEN u.name ELSE 'did it to someone' END
			WHERE u.name IN ('always active', 'active again', 'by themselves')
			RETURNING id, coalesce(target_name, actor_name) AS name)
		INSERT INTO plotgres.audit_event_changes (event_id, position, field, old_value, new_value)
		SELECT id, 1, CASE name WHEN 'always active' THEN 'role' ELSE 'active' END, 'true', 'false' FROM e`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(t.Context(), pool, testdb.Schema(), migrations, logger); err != nil {
		t.Fatal(err)
	}
	const all = "SELECT string_agg(name, ', ' ORDER BY name) FROM plotgres.users WHERE connect_by_email"
	if got := scalar[string](t, pool, all); got != "always active, did it to someone" {
		t.Errorf("the email connects %s", got)
	}
}

// An installation that has questions and a history gets the builder without losing them.
func TestBuilderComesToExistingQuestions(t *testing.T) {
	t.Parallel()
	pool := newPool(t)
	logger := slog.New(slog.DiscardHandler)
	migrations, err := loadMigrations(embeddedMigrations)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate(t.Context(), pool, testdb.Schema(), migrations[:8], logger); err != nil {
		t.Fatal(err)
	}
	const add = `
		WITH author AS (SELECT id FROM plotgres.users), connection AS (SELECT id FROM plotgres.connections),
			question AS (
				INSERT INTO plotgres.questions (connection_id, name, kind, sql, created_by)
				SELECT connection.id, $1::text, $1::text, $2::text, author.id FROM author, connection RETURNING id)
		INSERT INTO plotgres.executions (id, user_id, question_id, kind, sql)
		SELECT gen_random_uuid(), author.id, question.id, $1::text, 'SELECT 1' FROM author, question`
	if _, err := pool.Exec(t.Context(), `
		WITH a AS (INSERT INTO plotgres.users (email, name, role, password_hash) VALUES ('a@example.com', 'A', 'editor', '$argon2id$'))
		INSERT INTO plotgres.connections (name, host, port, database, username, tls_mode, max_connections, statement_timeout_seconds,
			row_limit, byte_limit_megabytes, time_zone, default_access, expose_user_identity)
		VALUES ('C', 'db', 5432, 'd', 'u', 'disable', 1, 1, 1, 1, 'UTC', 'none', false)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), add, "sql", "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), add, "builder", nil); err == nil {
		t.Fatal("there were built questions before")
	}
	if err := migrate(t.Context(), pool, testdb.Schema(), migrations, logger); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), add, "builder", nil); err != nil {
		t.Fatal(err)
	}
	const all = `SELECT string_agg(concat_ws(' ', q.kind, q.sql, e.kind), ', ' ORDER BY q.kind)
		FROM plotgres.questions q JOIN plotgres.executions e ON e.question_id = q.id`
	if got := scalar[string](t, pool, all); got != "builder builder, sql SELECT 1 sql" {
		t.Errorf("questions = %s", got)
	}
	if _, err := pool.Exec(t.Context(), "UPDATE plotgres.questions SET sql = 'SELECT 1'"); err == nil {
		t.Error("a built question can have SQL")
	}
}

// Nobody knows what the roles of older connections can do, so they must go on working.
func TestExistingConnectionsKeepTheirRoles(t *testing.T) {
	t.Parallel()
	migrations, err := loadMigrations(embeddedMigrations)
	if err != nil {
		t.Fatal(err)
	}
	next := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "allow_server_programs" })
	pool, logger := newPool(t), slog.New(slog.DiscardHandler)
	if err := migrate(t.Context(), pool, testdb.Schema(), migrations[:next], logger); err != nil {
		t.Fatal(err)
	}
	const insert = `INSERT INTO plotgres.connections (name, host, port, database, username, tls_mode, max_connections, statement_timeout_seconds,
		row_limit, byte_limit_megabytes, time_zone, default_access, expose_user_identity)
		VALUES ('C', 'db', 5432, 'd', 'u', 'disable', 1, 1, 1, 1, 'UTC', 'none', false)`
	if _, err := pool.Exec(t.Context(), insert); err != nil {
		t.Fatal(err)
	}
	if err := migrate(t.Context(), pool, testdb.Schema(), migrations, logger); err != nil {
		t.Fatal(err)
	}
	if !scalar[bool](t, pool, "SELECT allow_server_programs FROM plotgres.connections") {
		t.Error("an existing connection could stop working")
	}
	// During an update, an instance of the version before does not know the column yet.
	if _, err := pool.Exec(t.Context(), insert); err != nil {
		t.Fatal(err)
	}
	if got := scalar[int](t, pool, "SELECT count(*) FROM plotgres.connections WHERE NOT allow_server_programs"); got != 1 {
		t.Error("a new connection allows it without being asked")
	}
}

// Nobody knows whether somebody saw a dashboard before the update, and the settings stay.
func TestFirstViewIsUnknownAfterAnUpdate(t *testing.T) {
	t.Parallel()
	migrations, err := loadMigrations(embeddedMigrations)
	if err != nil {
		t.Fatal(err)
	}
	next := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "note_first_shared_view" })
	pool, logger := newPool(t), slog.New(slog.DiscardHandler)
	if err := migrate(t.Context(), pool, testdb.Schema(), migrations[:next], logger); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "UPDATE plotgres.instance_settings SET public_links_enabled = true"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(t.Context(), pool, testdb.Schema(), migrations, logger); err != nil {
		t.Fatal(err)
	}
	if !scalar[bool](t, pool, "SELECT public_links_enabled AND dashboard_seen_at IS NULL FROM plotgres.instance_settings") {
		t.Error("the update changed the settings, or made up a time")
	}
}
