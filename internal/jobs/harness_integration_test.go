//go:build integration

package jobs

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/store/schema"
	"github.com/Sealos/plotgres/internal/store/storetest"
	"github.com/Sealos/plotgres/internal/testdb"
)

func TestMain(m *testing.M) { storetest.Main(m) }

// chore is a kind of job as a feature would write it. It has a table for what its
// schedules are about, and does what a test says.
type chore struct {
	run func(ctx context.Context, run *Run) error
}

func (chore) Name() string { return "chore" }

func (chore) Subjects(ctx context.Context, db access.DB, ids []string) (map[string]audit.Target, error) {
	rows, _ := db.Query(ctx, "SELECT schedule_id::text, title FROM chores WHERE schedule_id = ANY ($1)", ids)
	subjects := map[string]audit.Target{}
	var id, title string
	_, err := pgx.ForEachRow(rows, []any{&id, &title}, func() error {
		subjects[id] = audit.Target{Kind: "chore", Named: audit.Named{ID: "1", Name: title}}
		return nil
	})
	return subjects, err
}

func (c chore) Run(ctx context.Context, run *Run) error {
	if c.run == nil {
		return nil
	}
	return c.run(ctx, run)
}

// diary is a chore with a history of its own.
type diary struct{ chore }

func (d diary) Ended(ctx context.Context, tx pgx.Tx, run *Run, reason string, missed bool) error {
	_, err := tx.Exec(ctx, "INSERT INTO diary (run_id, scheduled_for, reason, missed) VALUES ($1, $2, $3, $4)", run.ID, run.ScheduledFor, reason, missed)
	return err
}

// world is a metadata database with an owner of schedules.
type world struct {
	t     *testing.T
	url   string
	db    *pgxpool.Pool
	owner string
	// statements counts what instances sent to the database.
	statements atomic.Int64
	logs       lines
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, url: storetest.New(t)}
	metadata, err := store.Open(t.Context(), w.url, testdb.Schema())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(metadata.Close)
	if err := metadata.Migrate(t.Context(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	w.db = metadata.Pool()
	w.exec("CREATE TABLE chores (schedule_id uuid PRIMARY KEY REFERENCES plotgres.schedules ON DELETE CASCADE, title text)")
	w.owner = w.user("Owner", server.RoleEditor)
	return w
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.db.Exec(context.Background(), sql, args...); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
}

func get[T any](w *world, sql string, args ...any) (value T) {
	w.t.Helper()
	if err := w.db.QueryRow(context.Background(), sql, args...).Scan(&value); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
	return value
}

func (w *world) user(name string, role server.Role) string {
	w.t.Helper()
	return get[string](w, `INSERT INTO plotgres.users (email, name, role, password_hash)
		VALUES ($1, $2, $3, '$argon2id$none') RETURNING id::text`, strings.ToLower(name)+"@example.com", name, role)
}

var hourly = Schedule{Frequency: Interval, IntervalMinutes: 60}

func (w *world) schedule(schedule Schedule) string {
	w.t.Helper()
	var id string
	err := store.InTx(w.t.Context(), w.db, func(tx pgx.Tx) (err error) {
		if id, err = Create(w.t.Context(), tx, "chore", w.owner, schedule); err != nil {
			return err
		}
		_, err = tx.Exec(w.t.Context(), "INSERT INTO chores VALUES ($1, 'Clean up')", id)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return id
}

// pass lets time go by for a schedule.
func (w *world) pass(id, interval string) {
	w.t.Helper()
	w.exec(`UPDATE plotgres.schedules SET due_at = due_at - $2::text::interval, next_run_at = next_run_at - $2::text::interval WHERE id = $1`, id, interval)
}

// instance is a server with a connection pool of its own.
func (w *world) instance(run func(context.Context, *Run) error) *Service {
	w.t.Helper()
	config, err := pgxpool.ParseConfig(w.url)
	if err != nil {
		w.t.Fatal(err)
	}
	config.ConnConfig.Tracer = counter{&w.statements}
	schema.Use(config.ConnConfig, testdb.Schema())
	db, err := pgxpool.NewWithConfig(w.t.Context(), config)
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(db.Close)
	return New(db, slog.New(slog.NewJSONHandler(&w.logs, nil)), func(pgx.Tx, *http.Request) error { return nil }, chore{run})
}

// work runs an instance until stop is called or the test ends.
func (w *world) work(s *Service) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Work(ctx)
	}()
	stop = sync.OnceFunc(func() {
		cancel()
		<-done
	})
	w.t.Cleanup(stop)
	return stop
}

// claim takes the run that is due, or fails.
func (w *world) claim(s *Service) *Run {
	w.t.Helper()
	run, _, err := s.claim(w.t.Context())
	if err != nil || run == nil {
		w.t.Fatalf("nothing to claim: %v", err)
	}
	return run
}

func (w *world) nothingDue(s *Service) {
	w.t.Helper()
	if run, _, err := s.claim(w.t.Context()); err != nil || run != nil {
		w.t.Fatalf("claimed %+v, %v", run, err)
	}
}

func (w *world) await(what string, condition func() bool) {
	w.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !condition(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			w.t.Fatalf("%s did not happen: %s", what, w.logs.String())
		}
	}
}

// runs describes those of a schedule and how often each failed, oldest first, such as
// "failed 5, running 0".
func (w *world) runs(id string) string {
	w.t.Helper()
	return get[string](w, `SELECT coalesce(string_agg(status || ' ' || failures, ', ' ORDER BY started_at, id), '')
		FROM plotgres.schedule_runs WHERE schedule_id = $1`, id)
}

type counter struct{ n *atomic.Int64 }

func (c counter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}
func (counter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

type lines struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}
