//go:build integration

package query

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/pgdial"
)

// background runs an execution and returns a channel with its error.
func background(ctx context.Context, m *Manager, r Request, consumer Consumer) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, err := m.Execute(ctx, r, consumer)
		done <- err
	}()
	return done
}

func wait(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(30 * time.Second):
		t.Fatal("the execution does not end")
		return nil
	}
}

const endless = "SELECT i, repeat('x', 1000) FROM generate_series(1, 1000000000) i"

func unlimited(r Request) Request {
	r.Connection.RowLimit, r.Connection.ByteLimit = 1<<40, 1<<40
	// Longer than any test waits, so that the timeout cannot pass for a cancellation.
	r.Connection.StatementTimeout = 5 * time.Minute
	return r
}

func TestDisconnectStopsTheServer(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	pid := value(t, m, d.request("SELECT pg_backend_pid()"))

	t.Run("before the first row", func(t *testing.T) {
		ctx, leave := context.WithCancel(t.Context())
		r := d.request("SELECT pg_sleep(60)")
		done := background(ctx, m, r, new(table))
		d.awaitActive(r.ID)
		leave()
		if err := wait(t, done); !errors.Is(err, ErrCanceled) {
			t.Errorf("error = %v", err)
		}
		d.awaitNoneActive()
	})
	t.Run("while rows arrive", func(t *testing.T) {
		ctx, leave := context.WithCancel(t.Context())
		result := &table{}
		result.onRow = func() error {
			if len(result.rows) == 100 {
				leave()
			}
			return nil
		}
		r := unlimited(d.request("SELECT i, pg_sleep(0.0001) FROM generate_series(1, 1000000) i"))
		if err := wait(t, background(ctx, m, r, result)); !errors.Is(err, ErrCanceled) {
			t.Errorf("error = %v", err)
		}
		d.awaitNoneActive()
	})
	t.Run("while the client does not read", func(t *testing.T) {
		ctx, leave := context.WithCancel(t.Context())
		stuck := &table{onRow: func() error { <-ctx.Done(); return ctx.Err() }}
		r := unlimited(d.request("SELECT repeat('x', 1000000) FROM generate_series(1, 1000)"))
		done := background(ctx, m, r, stuck)
		d.await("backpressure", "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE wait_event = 'ClientWrite' AND usename = '"+d.reader+"')")
		leave()
		if err := wait(t, done); !errors.Is(err, ErrCanceled) {
			t.Errorf("error = %v", err)
		}
		d.awaitNoneActive()
	})
	t.Run("when writing fails", func(t *testing.T) {
		broken := errors.New("broken pipe")
		r := unlimited(d.request("SELECT i, pg_sleep(0.001) FROM generate_series(1, 1000000) i"))
		err := wait(t, background(t.Context(), m, r, &table{onRow: func() error { return broken }}))
		if consumer := new(ConsumerError); !errors.As(err, &consumer) || !errors.Is(err, broken) {
			t.Errorf("error = %v", err)
		}
		d.awaitNoneActive()
	})
	t.Run("when the consumer panics", func(t *testing.T) {
		func() {
			defer func() { _ = recover() }()
			_, _ = m.Execute(t.Context(), unlimited(d.request(endless)), &table{onRow: func() error { panic("abort") }})
		}()
		d.awaitNoneActive()
	})
	if got := value(t, m, d.request("SELECT pg_backend_pid()")); got != pid {
		t.Error("cancelling cost the session")
	}
}

// A consumer that ignores the end of its context keeps its slot, but not the
// server.
func TestStuckConsumerLosesItsSession(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	unblock := make(chan struct{})
	r := unlimited(d.request("SELECT repeat('x', 1000000) FROM generate_series(1, 1000)"))
	done := background(t.Context(), m, r, &table{onRow: func() error { <-unblock; return nil }})
	d.await("backpressure", "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE wait_event = 'ClientWrite' AND usename = '"+d.reader+"')")
	if !m.Cancel(r.ID) {
		t.Error("nothing to cancel")
	}
	d.await("the end of the session", "SELECT NOT EXISTS (SELECT FROM pg_stat_activity WHERE usename = '"+d.reader+"')")
	close(unblock)
	if err := wait(t, done); !errors.Is(err, ErrCanceled) {
		t.Errorf("error = %v", err)
	}
	if got := value(t, m, d.request("SELECT 1")); got != "1" {
		t.Errorf("the next query gives %q", got)
	}
}

func TestCancelByIdentifier(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	running := d.request("SELECT pg_sleep(60)")
	done := background(t.Context(), m, running, new(table))
	d.awaitActive(running.ID)
	queued := d.request("SELECT 1")
	queuedDone := background(t.Context(), m, queued, new(table))
	for !m.CancelOwn("user", queued.ID) {
		time.Sleep(time.Millisecond)
	}
	if err := wait(t, queuedDone); !errors.Is(err, ErrCanceled) {
		t.Errorf("queued: %v", err)
	}

	if m.CancelOwn("someone else", running.ID) || m.Cancel("unknown") {
		t.Error("cancelled the wrong execution")
	}
	if _, _, err := execute(t, m, running); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Errorf("the same identifier twice: %v", err)
	}
	if !m.CancelOwn("user", running.ID) {
		t.Error("the owner cannot cancel")
	}
	if err := wait(t, done); !errors.Is(err, ErrCanceled) {
		t.Errorf("running: %v", err)
	}
	d.awaitNoneActive()
	if m.Cancel(running.ID) {
		t.Error("a finished execution can be cancelled")
	}
}

// A cancel request that arrives late must not hit the next query.
func TestCancelDoesNotHitTheNextQuery(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	for i := range 30 {
		ctx, cancel := context.WithTimeout(t.Context(), time.Duration(i)*200*time.Microsecond)
		_, _ = m.Execute(ctx, d.request("SELECT i FROM generate_series(1, 500) i"), new(table))
		cancel()
		if got := value(t, m, d.request("SELECT pg_sleep(0.01)::text")); got != "" {
			t.Fatal(got)
		}
	}
}

func TestLimitsOnConcurrency(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, func(o *Options) {
		o.MaxTotal, o.MaxPerPrincipal, o.MaxPerDashboard, o.Wait = 4, 3, 2, 100*time.Millisecond
	})
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	start := func(principal, dashboard, connection string, most int) (Request, <-chan error) {
		r := d.request("SELECT pg_sleep(60)")
		r.Principal, r.Dashboard, r.Connection.ID, r.Connection.MaxConnections = principal, dashboard, connection, most
		return r, background(ctx, m, r, new(table))
	}
	busy := func(done <-chan error, want Limit) {
		t.Helper()
		var got *BusyError
		if err := wait(t, done); !errors.As(err, &got) || got.Limit != want {
			t.Errorf("error = %v, want the limit %s", err, want)
		}
	}
	first, firstDone := start("a", "x", "one", 1)
	d.awaitActive(first.ID)
	_, done := start("b", "", "one", 1)
	busy(done, LimitConnection)
	second, _ := start("a", "x", "two", 10)
	d.awaitActive(second.ID)
	_, done = start("b", "x", "two", 10)
	busy(done, LimitDashboard)
	third, _ := start("a", "", "two", 10)
	d.awaitActive(third.ID)
	_, done = start("a", "", "two", 10)
	busy(done, LimitPrincipal)
	fourth, _ := start("b", "", "two", 10)
	d.awaitActive(fourth.ID)
	_, done = start("c", "", "three", 10)
	busy(done, LimitTotal)

	m.Cancel(first.ID)
	_ = wait(t, firstDone)
	fifth := d.request("SELECT 1")
	fifth.Principal, fifth.Connection.ID = "c", "three"
	var err error
	for range 50 { // The slot is free once the session is reset.
		if _, _, err = execute(t, m, fifth); err == nil {
			break
		}
	}
	if err != nil {
		t.Errorf("after a slot became free: %v", err)
	}
}

func TestQueriesWaitForTheirTurn(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	r := d.request("SELECT pg_sleep(0.05)")
	r.Connection.MaxConnections = 2
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			r := r
			r.ID, r.Principal = fmt.Sprint(i), fmt.Sprint(i)
			if _, _, err := execute(t, m, r); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := d.sessions(); got != "2" && got != "1" {
		t.Errorf("%s sessions for a limit of 2", got)
	}
}

func TestIdleSessionsAreClosed(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, func(o *Options) { o.IdleTimeout = 200 * time.Millisecond })
	if d.sessions() != "0" {
		t.Error("a session exists before the first query")
	}
	value(t, m, d.request("SELECT 1"))
	d.await("the end of the idle session", "SELECT NOT EXISTS (SELECT FROM pg_stat_activity WHERE usename = '"+d.reader+"')")
	for forgotten := false; !forgotten; time.Sleep(time.Millisecond) {
		m.pools.mu.Lock()
		forgotten = len(m.pools.byID) == 0 && m.pools.open == 0
		m.pools.mu.Unlock()
	}
	if got := value(t, m, d.request("SELECT 1")); got != "1" {
		t.Error(got)
	}
}

func TestTotalIncludesIdleSessions(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, func(o *Options) { o.MaxTotal = 3 })
	for i := range 8 {
		r := d.request("SELECT 1")
		r.Connection.ID = fmt.Sprint(i)
		value(t, m, r)
	}
	d.await("the end of the oldest sessions", "SELECT count(*) = 3 FROM pg_stat_activity WHERE usename = '"+d.reader+"'")
}

func TestChangedSettingsReplaceThePool(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	other := d.role("other", "LOGIN PASSWORD 'hunter2'")
	m := newManager(t, nil)
	who := "SELECT current_user"
	if got := value(t, m, d.request(who)); got != d.reader {
		t.Error(got)
	}
	changed := d.request(who)
	changed.Connection.Target.Username = other
	if got := value(t, m, changed); got != other {
		t.Errorf("after a change of user: %s", got)
	}
	d.await("the end of the old session", "SELECT NOT EXISTS (SELECT FROM pg_stat_activity WHERE usename = '"+d.reader+"')")

	wrong := d.request(who)
	wrong.Connection.Target.Username = other
	wrong.Connection.Target.Password = config.NewSecret([]byte("wrong"))
	if _, _, err := execute(t, m, wrong); category(err) != pgdial.Authentication {
		t.Errorf("a wrong password uses the old session: %v", err)
	}

	// A session in use at the time of the change ends with its query.
	old := d.request("SELECT pg_sleep(60)")
	old.Connection.MaxConnections = 2
	done := background(t.Context(), m, old, new(table))
	d.awaitActive(old.ID)
	m.CloseConnection(d.conn.ID)
	m.Cancel(old.ID)
	_ = wait(t, done)
	d.await("the end of the used session", "SELECT NOT EXISTS (SELECT FROM pg_stat_activity WHERE usename = '"+d.reader+"')")
}

func TestServerRestart(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	r := d.request("SELECT pg_sleep(0.1)")
	r.Connection.MaxConnections = 3
	fill := func() {
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(func() {
				r := r
				r.ID = fmt.Sprint(time.Now().UnixNano())
				_, _, _ = execute(t, m, r)
			})
		}
		wg.Wait()
	}
	kill := "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE usename = '" + d.reader + "'"
	for range 3 {
		fill()
		d.awaitNoneActive()
		d.exec(kill)
		if got := value(t, m, d.request("SELECT 1")); got != "1" {
			t.Error(got)
		}
	}

	r = d.request("SELECT pg_sleep(60)")
	done := background(t.Context(), m, r, new(table))
	d.awaitActive(r.ID)
	d.exec(kill)
	if err := wait(t, done); category(err) != pgdial.Lost {
		t.Errorf("killed while running: %v", err)
	}
}

func TestConnectionFailures(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	for name, test := range map[string]struct {
		change func(*pgdial.Target)
		want   pgdial.Category
	}{
		"password": {func(t *pgdial.Target) { t.Password = config.NewSecret([]byte("wrong")) }, pgdial.Authentication},
		"database": {func(t *pgdial.Target) { t.Database = "missing" }, pgdial.NoDatabase},
		"port":     {func(t *pgdial.Target) { t.Port = 1 }, pgdial.Unreachable},
		"address":  {func(t *pgdial.Target) { t.Host = "169.254.169.254" }, pgdial.NotAllowed},
	} {
		r := d.request("SELECT 1")
		test.change(&r.Connection.Target)
		_, _, err := execute(t, m, r)
		if category(err) != test.want {
			t.Errorf("%s: %v (%v)", name, err, errors.Unwrap(err))
		}
		if err != nil && strings.Contains(fmt.Sprintf("%v %+v %#v %v", err, err, err, errors.Unwrap(err)), "hunter2") {
			t.Errorf("%s: the error reveals the password", name)
		}
	}

	d.exec("ALTER ROLE " + d.reader + " CONNECTION LIMIT 1")
	r := d.request("SELECT pg_sleep(60)")
	done := background(t.Context(), m, r, new(table))
	d.awaitActive(r.ID)
	second := d.request("SELECT 1")
	second.Connection.ID = "second"
	if _, _, err := execute(t, m, second); category(err) != pgdial.TooMany {
		t.Errorf("no free connection: %v", err)
	}
	m.Cancel(r.ID)
	_ = wait(t, done)
	d.awaitNoneActive()
	// Repeated failures must not consume slots.
	m.pools.mu.Lock()
	defer m.pools.mu.Unlock()
	if m.pools.open != 1 {
		t.Errorf("%d open sessions are counted", m.pools.open)
	}
}

func TestCloseEndsEverything(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	running, queued := d.request("SELECT pg_sleep(60)"), d.request("SELECT 1")
	done := []<-chan error{background(t.Context(), m, running, new(table)), background(t.Context(), m, queued, new(table))}
	d.await("a query", "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE state = 'active' AND application_name IN ('plotgres "+running.ID+"', 'plotgres "+queued.ID+"'))")
	started := time.Now()
	m.Close()
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Errorf("closing took %s", elapsed)
	}
	errs := []error{wait(t, done[0]), wait(t, done[1])}
	if !slices.ContainsFunc(errs, func(err error) bool { return errors.Is(err, ErrClosed) }) {
		t.Errorf("errors = %v", errs)
	}
	d.await("the end of every session", "SELECT NOT EXISTS (SELECT FROM pg_stat_activity WHERE usename = '"+d.reader+"')")
	if _, _, err := execute(t, m, d.request("SELECT 1")); !errors.Is(err, ErrClosed) {
		t.Errorf("after closing: %v", err)
	}
}
