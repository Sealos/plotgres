//go:build integration

package retention

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/testdb"
)

// things returns a database with a table of one record for each day until now, the
// newest one first. Every third one is odd.
func things(t *testing.T, days int) *pgxpool.Pool {
	t.Helper()
	db, err := pgxpool.New(t.Context(), testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	exec(t, db, `CREATE TABLE things (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), age integer, at timestamptz, odd boolean, text text NOT NULL DEFAULT 'ten bytes')`)
	exec(t, db, `CREATE INDEX ON things (at)`)
	exec(t, db, `INSERT INTO things (age, at, odd) SELECT i, now() - i * interval '1 day', i % 3 = 0 FROM generate_series(0, $1 - 1) i`, days)
	return db
}

func exec(t *testing.T, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, sql string, args ...any) {
	t.Helper()
	rows, _ := db.Query(t.Context(), sql, args...)
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// left describes the ages that are still there, such as "0-8 20".
func left(t *testing.T, db *pgxpool.Pool) (ages string) {
	t.Helper()
	err := db.QueryRow(t.Context(), `
		SELECT coalesce(string_agg(CASE WHEN a = b THEN a::text ELSE a || '-' || b END, ' ' ORDER BY a), '')
		FROM (SELECT min(age) a, max(age) b FROM (SELECT age, age - row_number() OVER (ORDER BY age) AS run FROM things) r GROUP BY run) s`).Scan(&ages)
	if err != nil {
		t.Fatal(err)
	}
	return ages
}

func job(db *pgxpool.Pool, rules ...Rule) *Job {
	j := New(db, slog.New(slog.DiscardHandler), rules...)
	j.batchSize, j.pause = 10, 0
	return j
}

func TestLimits(t *testing.T) {
	t.Parallel()
	rule := Rule{Name: "things", Table: "things", Time: "at"}
	for name, test := range map[string]struct {
		change  func(*Rule)
		deleted int64
		left    string
	}{
		"no limit":              {func(*Rule) {}, 0, "0-94"},
		"days":                  {func(r *Rule) { r.Days = 30 }, 65, "0-29"},
		"rows":                  {func(r *Rule) { r.Rows = 25 }, 70, "0-24"},
		"fewer rows than limit": {func(r *Rule) { r.Rows = 95 }, 0, "0-94"},
		"days are stricter":     {func(r *Rule) { r.Days, r.Rows = 20, 25 }, 75, "0-19"},
		"rows are stricter":     {func(r *Rule) { r.Days, r.Rows = 30, 25 }, 70, "0-24"},
		// Each has 10 bytes with the one for its length, so 25 fit.
		"bytes":                   {func(r *Rule) { r.Size, r.Bytes = "pg_column_size(text)", 255 }, 70, "0-24"},
		"bytes are stricter":      {func(r *Rule) { r.Rows, r.Size, r.Bytes = 30, "pg_column_size(text)", 255 }, 70, "0-24"},
		"fewer bytes":             {func(r *Rule) { r.Size, r.Bytes = "pg_column_size(text)", 950 }, 0, "0-94"},
		"more bytes than 32 bits": {func(r *Rule) { r.Size, r.Bytes = "pg_column_size(text)", 4_000_000_000 }, 0, "0-94"},
		"100 years":               {func(r *Rule) { r.Days = 36_500 }, 0, "0-94"},
		"exception":               {func(r *Rule) { r.Days, r.Except = 30, "age IN (40, 41, 94)" }, 62, "0-29 40-41 94"},
		// The two newest odd ones are 0 and 3, and the others stay.
		"only some": {func(r *Rule) { r.Rows, r.Where = 30, "odd" }, 2, "0-89 91-92 94"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db, changed := things(t, 95), rule
			test.change(&changed)
			deleted, err := job(db).apply(t.Context(), changed)
			if err != nil || deleted != test.deleted {
				t.Errorf("deleted %d, %v; want %d", deleted, err, test.deleted)
			}
			if got := left(t, db); got != test.left {
				t.Errorf("left %s, want %s", got, test.left)
			}
			if deleted, err := job(db).apply(t.Context(), changed); err != nil || deleted != 0 {
				t.Errorf("a second time deleted %d, %v", deleted, err)
			}
		})
	}
}

func TestInstancesShareTheWork(t *testing.T) {
	t.Parallel()
	const instances, total, kept = 4, 5000, 100
	db := things(t, total)
	rule := Rule{Name: "things", Table: "things", Time: "at", Rows: kept}
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		deleted int64
	)
	for range instances {
		wg.Go(func() {
			n, err := job(db).apply(t.Context(), rule)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			defer mu.Unlock()
			deleted += n
		})
	}
	wg.Wait()
	// Whoever was refused the lock left the rest to the one who had it.
	if got := left(t, db); deleted != total-kept || got != "0-99" {
		t.Errorf("deleted %d and left %s", deleted, got)
	}
}

func TestNobodyWaits(t *testing.T) {
	t.Parallel()
	db := things(t, 50)
	rule := Rule{Name: "things", Table: "things", Time: "at", Days: 10}
	tx, err := db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Someone changes an old record, and takes long.
	exec(t, tx, "UPDATE things SET odd = NOT odd WHERE age = 45")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if _, err := job(db).apply(ctx, rule); err != nil {
		t.Fatal(err)
	}
	if got := left(t, db); got != "0-9 45" {
		t.Errorf("left %s", got)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}

	// A batch that is not committed yet does not stop anyone from writing, and
	// another instance goes on to something else.
	exec(t, db, "INSERT INTO things (age, at) SELECT 60, now() - interval '60 days'")
	tx, err = db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	exec(t, tx, "SELECT pg_advisory_xact_lock(hashtextextended('plotgres retention: things', 0))")
	exec(t, tx, "DELETE FROM things WHERE age = 45")
	exec(t, db, "INSERT INTO things (age, at) VALUES (-1, now())")
	exec(t, db, "UPDATE things SET odd = true WHERE age = 60")
	if deleted, err := job(db).apply(ctx, rule); err != nil || deleted != 0 {
		t.Errorf("deleted %d, %v while another instance works", deleted, err)
	}
	// It dies, and what it did not commit is done by the next one.
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if deleted, err := job(db).apply(ctx, rule); err != nil || deleted != 2 {
		t.Errorf("deleted %d, %v afterwards", deleted, err)
	}
}

func TestRunStartsAtOnceAndGoesOnAfterAFailure(t *testing.T) {
	t.Parallel()
	db := things(t, 95)
	var logs lines
	j := New(db, slog.New(slog.NewJSONHandler(&logs, nil)),
		Rule{Name: "nothing", Table: "missing", Time: "at", Days: 1}, Rule{Name: "things", Table: "things", Time: "at", Days: 5})
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		j.Run(ctx)
	}()
	// The line comes after the deletion. Stopping between the two would leave it out.
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(logs.String(), `"records":"things","deleted":90`); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("left %s, log = %s", left(t, db), logs.String())
		}
	}
	stop()
	<-done
	if got := left(t, db); got != "0-4" {
		t.Errorf("left %s", got)
	}
	if got := logs.String(); !strings.Contains(got, `"records":"nothing"`) {
		t.Errorf("log = %s", got)
	}
}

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
