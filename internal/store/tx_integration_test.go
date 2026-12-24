//go:build integration

package store

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/testdb"
)

// everyMode runs a test with each way in which pgx can send a statement, because an operator can choose one in the URL
// for a connection pooler.
func everyMode(t *testing.T, test func(t *testing.T, pool *pgxpool.Pool)) {
	databaseURL := testdb.New(t)
	setUp := poolFor(t, databaseURL)
	if _, err := setUp.Exec(t.Context(), "CREATE TABLE public.notes (note text UNIQUE)"); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"cache_statement", "cache_describe", "describe_exec", "exec", "simple_protocol"} {
		t.Run(mode, func(t *testing.T) {
			if _, err := setUp.Exec(t.Context(), "TRUNCATE public.notes"); err != nil {
				t.Fatal(err)
			}
			// One connection, as the demo has, and other defaults than Plotgres needs.
			test(t, poolFor(t, testdb.WithParameters(t, databaseURL, url.Values{
				"default_query_exec_mode": {mode}, "pool_max_conns": {"1"}, "default_transaction_read_only": {"on"}, "default_transaction_isolation": {"serializable"},
			})))
		})
	}
}

func notes(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	return scalar[int](t, pool, "SELECT count(*)::integer FROM public.notes")
}

func batchOf(statements ...string) *pgx.Batch {
	batch := &pgx.Batch{}
	for _, sql := range statements {
		batch.Queue(sql)
	}
	return batch
}

func TestTransactionBeginsAndEndsWithABatch(t *testing.T) {
	t.Parallel()
	everyMode(t, func(t *testing.T, pool *pgxpool.Pool) {
		ctx := t.Context()
		for range 2 { // The second time, the statements are known.
			var isolation, readOnly string
			err := InTx(ctx, pool, func(tx pgx.Tx) error {
				batch := batchOf("INSERT INTO public.notes VALUES (gen_random_uuid()::text)")
				batch.Queue("SELECT current_setting('transaction_isolation'), current_setting('transaction_read_only')").QueryRow(func(row pgx.Row) error {
					return row.Scan(&isolation, &readOnly)
				})
				return SendLast(ctx, tx, batch)
			})
			if err != nil || isolation != "read committed" || readOnly != "off" {
				t.Fatalf("%v, %s, read only %s", err, isolation, readOnly)
			}
		}
		if err := Change(ctx, pool, "INSERT INTO public.notes VALUES ($1)", "one"); err != nil {
			t.Fatal(err)
		}
		if got := notes(t, pool); got != 3 {
			t.Errorf("%d notes instead of 3", got)
		}
	})
}

func TestNothingStaysOfAFailedTransaction(t *testing.T) {
	t.Parallel()
	errOwn := errors.New("mine")
	const insert, fails = "INSERT INTO public.notes VALUES ('one')", "SELECT 1 / 0 FROM (SELECT count(*) FROM public.notes) n"
	for name, f := range map[string]func(ctx context.Context, tx pgx.Tx) error{
		"in the last batch": func(ctx context.Context, tx pgx.Tx) error { return SendLast(ctx, tx, batchOf(insert, fails)) },
		"in the first batch": func(ctx context.Context, tx pgx.Tx) error {
			return tx.SendBatch(ctx, batchOf(insert, fails)).Close()
		},
		"after a batch": func(ctx context.Context, tx pgx.Tx) error {
			return errors.Join(tx.SendBatch(ctx, batchOf(insert)).Close(), errOwn)
		},
		"an error that nobody returns": func(ctx context.Context, tx pgx.Tx) error {
			_, _ = tx.Exec(ctx, insert)
			_, _ = tx.Exec(ctx, fails)
			return nil
		},
		"the last batch after an error that nobody returns": func(ctx context.Context, tx pgx.Tx) error {
			_, _ = tx.Exec(ctx, insert)
			_, _ = tx.Exec(ctx, fails)
			return SendLast(ctx, tx, batchOf("SELECT 1"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			everyMode(t, func(t *testing.T, pool *pgxpool.Pool) {
				if err := InTx(t.Context(), pool, func(tx pgx.Tx) error { return f(t.Context(), tx) }); err == nil {
					t.Error("it succeeded")
				}
				if got := notes(t, pool); got != 0 {
					t.Errorf("%d notes stayed", got)
				}
			})
		})
	}
}

func TestPanicEndsTheTransaction(t *testing.T) {
	t.Parallel()
	everyMode(t, func(t *testing.T, pool *pgxpool.Pool) {
		func() {
			defer func() { _ = recover() }()
			_ = InTx(t.Context(), pool, func(tx pgx.Tx) error {
				_ = tx.SendBatch(t.Context(), batchOf("INSERT INTO public.notes VALUES ('one')")).Close()
				panic("oops")
			})
		}()
		if got := notes(t, pool); got != 0 {
			t.Errorf("%d notes stayed", got)
		}
	})
}

// A statement that comes after a transaction could not begin must not run on its own.
func TestNothingRunsWithoutATransaction(t *testing.T) {
	t.Parallel()
	everyMode(t, func(t *testing.T, pool *pgxpool.Pool) {
		ctx := t.Context()
		for name, first := range map[string]func(tx pgx.Tx) error{
			"statement": func(tx pgx.Tx) error { _, err := tx.Exec(ctx, "SELECT 1"); return err },
			"batch":     func(tx pgx.Tx) error { return tx.SendBatch(ctx, batchOf("SELECT 1")).Close() },
		} {
			err := inTransaction(ctx, pool, "BEGIN ISOLATION LEVEL READ COMMITTED READ WRITE; nonsense", func(tx pgx.Tx) error {
				if first(tx) == nil {
					t.Errorf("%s: it succeeded", name)
				}
				_, _ = tx.Exec(ctx, "INSERT INTO public.notes VALUES ('one')")
				return nil
			})
			if err == nil {
				t.Errorf("%s: the transaction succeeded", name)
			}
		}
		if got := notes(t, pool); got != 0 {
			t.Errorf("%d notes stayed", got)
		}
	})
}

func TestSnapshotSeesOneState(t *testing.T) {
	t.Parallel()
	databaseURL := testdb.New(t)
	pool, other := poolFor(t, databaseURL), poolFor(t, databaseURL)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, "CREATE TABLE public.notes (note text UNIQUE)"); err != nil {
		t.Fatal(err)
	}
	count := func(tx pgx.Tx, last bool) (found int) {
		batch := &pgx.Batch{}
		batch.Queue("SELECT count(*)::integer FROM public.notes").QueryRow(func(row pgx.Row) error { return row.Scan(&found) })
		var err error
		if last {
			err = SendLast(ctx, tx, batch)
		} else {
			err = tx.SendBatch(ctx, batch).Close()
		}
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	err := InSnapshot(ctx, pool, func(tx pgx.Tx) error {
		before := count(tx, false)
		if err := Change(ctx, other, "INSERT INTO public.notes VALUES ('one')"); err != nil {
			return err
		}
		if after := count(tx, true); before != 0 || after != 0 {
			t.Errorf("the snapshot has %d notes, then %d", before, after)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := InSnapshot(ctx, pool, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, "DELETE FROM public.notes"); return err }); err == nil {
		t.Error("a snapshot changed something")
	}
}

func TestSavepoint(t *testing.T) {
	t.Parallel()
	everyMode(t, func(t *testing.T, pool *pgxpool.Pool) {
		ctx := t.Context()
		err := InTx(ctx, pool, func(tx pgx.Tx) error {
			for note, keep := range map[string]bool{"kept": true, "undone": false} {
				inner, err := tx.Begin(ctx)
				if err != nil {
					return err
				}
				if _, err := inner.Exec(ctx, "INSERT INTO public.notes VALUES ($1)", note); err != nil {
					return err
				}
				end := inner.Rollback
				if keep {
					end = inner.Commit
				}
				if err := end(ctx); err != nil {
					return err
				}
				if err := inner.Rollback(ctx); !errors.Is(err, pgx.ErrTxClosed) {
					t.Errorf("it ended twice: %v", err)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := scalar[string](t, pool, "SELECT string_agg(note, ', ') FROM public.notes"); got != "kept" {
			t.Errorf("%s stayed", got)
		}
	})
}

func TestDeadlockIsTriedAgainAlsoInTheLastBatch(t *testing.T) {
	t.Parallel()
	pool := newPool(t)
	attempts := 0
	err := InTx(t.Context(), pool, func(tx pgx.Tx) error {
		if attempts++; attempts == 1 {
			return SendLast(t.Context(), tx, batchOf("DO $$ BEGIN RAISE EXCEPTION 'made up' USING ERRCODE = '40P01'; END $$"))
		}
		return SendLast(t.Context(), tx, batchOf("SELECT 1"))
	})
	if known := new(pgconn.PgError); err != nil || errors.As(err, &known) || attempts != 2 {
		t.Errorf("%v after %d attempts", err, attempts)
	}
}
