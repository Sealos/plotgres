//go:build integration

package query

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func selecting(sql string) func(context.Context, *pgconn.PgConn) error {
	return func(ctx context.Context, pg *pgconn.PgConn) error {
		_, err := pg.Exec(ctx, sql).ReadAll()
		return err
	}
}

func TestBorrowSharesTheSessionsOfTheConnection(t *testing.T) {
	t.Parallel()
	d, m := newDatabase(t), newManager(t, nil)
	const pid = "SELECT pg_backend_pid()"
	before := value(t, m, d.request(pid))
	var during string
	// What it leaves behind must not reach the next query.
	err := m.Borrow(t.Context(), "user", d.conn, func(ctx context.Context, pg *pgconn.PgConn) error {
		results, err := pg.Exec(ctx, pid+"; SET work_mem = '99MB'; BEGIN").ReadAll()
		if err == nil {
			during = string(results[0].Rows[0][0])
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if after := value(t, m, d.request(pid)); before != during || during != after {
		t.Errorf("sessions %s, %s, %s; want the same", before, during, after)
	}
	if got := value(t, m, d.request("SELECT current_setting('work_mem')")); got == "99MB" {
		t.Error("a setting survived")
	}
}

func TestBorrowReplacesADeadSession(t *testing.T) {
	t.Parallel()
	d, m := newDatabase(t), newManager(t, nil)
	value(t, m, d.request("SELECT 1"))
	d.await("the session is idle", "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE usename = '"+d.reader+"' AND state = 'idle')")
	d.exec("SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE usename = '" + d.reader + "'")
	d.await("the end of the session", "SELECT NOT EXISTS (SELECT FROM pg_stat_activity WHERE usename = '"+d.reader+"')")
	if err := m.Borrow(t.Context(), "user", d.conn, selecting("SELECT 1")); err != nil {
		t.Fatal(err)
	}
}

func TestBorrowDoesNotStartAgainAfterTheTimeout(t *testing.T) {
	t.Parallel()
	d, m := newDatabase(t), newManager(t, nil)
	// Only with a session that was idle could it be worth another attempt.
	value(t, m, d.request("SELECT 1"))
	d.conn.StatementTimeout = 100 * time.Millisecond
	calls := 0
	err := m.Borrow(t.Context(), "user", d.conn, func(ctx context.Context, pg *pgconn.PgConn) error {
		calls++
		// The session is lost if the server does not even answer the cancel request.
		<-ctx.Done()
		_ = pg.Close(ctx)
		return ctx.Err()
	})
	if !errors.Is(err, ErrTimedOut) || calls != 1 {
		t.Errorf("%d calls, %v; want one that times out", calls, err)
	}
}

func TestBorrowEnds(t *testing.T) {
	t.Parallel()
	d, m := newDatabase(t), newManager(t, func(o *Options) { o.Wait, o.OwnWait = 50*time.Millisecond, 50*time.Millisecond })

	short := d.conn
	short.StatementTimeout = 200 * time.Millisecond
	if err := m.Borrow(t.Context(), "user", short, selecting("SELECT pg_sleep(20)")); !errors.Is(err, ErrTimedOut) {
		t.Errorf("after the timeout: %v", err)
	}
	d.awaitNoneActive()

	// The connection allows one session, and this one is taken.
	err := m.Borrow(t.Context(), "user", d.conn, func(context.Context, *pgconn.PgConn) error {
		return m.Borrow(t.Context(), "user", d.conn, selecting("SELECT 1"))
	})
	// Not just any failure: the data server can refuse a session too.
	if busy := new(BusyError); !errors.As(err, &busy) || busy.Limit != LimitConnection {
		t.Errorf("beyond the limit: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- m.Borrow(ctx, "user", d.conn, selecting("SELECT pg_sleep(20)")) }()
	d.await("the statement", "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE state = 'active' AND usename = '"+d.reader+"')")
	cancel()
	if err := <-ended; !errors.Is(err, ErrCanceled) {
		t.Errorf("after a cancellation: %v", err)
	}
	d.awaitNoneActive()

	if err := m.Borrow(t.Context(), "user", d.conn, selecting("SELECT nonsense")); sqlState(err) != "42703" {
		t.Errorf("a wrong statement: %v", err)
	}
	m.Close()
	if err := m.Borrow(t.Context(), "user", d.conn, selecting("SELECT 1")); !errors.Is(err, ErrClosed) {
		t.Errorf("after Close: %v", err)
	}
}
