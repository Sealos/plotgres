//go:build integration

package query

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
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

// A set-returning function in FROM would first be stored on the server's disk.
const endless = "SELECT generate_series(1, 1000000000), repeat('x', 1000)"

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
		result.onRow = func(context.Context) error {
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
		stuck := &table{onRow: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }}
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
		err := wait(t, background(t.Context(), m, r, &table{onRow: func(context.Context) error { return broken }}))
		if consumer := new(ConsumerError); !errors.As(err, &consumer) || !errors.Is(err, broken) {
			t.Errorf("error = %v", err)
		}
		d.awaitNoneActive()
	})
	t.Run("when the consumer panics", func(t *testing.T) {
		func() {
			defer func() { _ = recover() }()
			_, _ = m.Execute(t.Context(), unlimited(d.request(endless)), &table{onRow: func(context.Context) error { panic("abort") }})
		}()
		d.awaitNoneActive()
	})
	if got := value(t, m, d.request("SELECT pg_backend_pid()")); got == pid {
		t.Error("a session survived a cancel request")
	}
}

// The consumer sees cancellations that its caller did not cause.
func TestBlockedConsumerIsToldToStop(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	start := func() (Request, <-chan error) {
		blocked := make(chan struct{})
		var once sync.Once
		r := unlimited(d.request(endless))
		done := background(t.Context(), m, r, &table{onRow: func(ctx context.Context) error {
			once.Do(func() { close(blocked) })
			<-ctx.Done()
			return ctx.Err()
		}})
		<-blocked
		return r, done
	}
	r, done := start()
	m.Cancel(r.ID)
	if err := wait(t, done); !errors.Is(err, ErrCanceled) {
		t.Errorf("Cancel: %v", err)
	}
	_, done = start()
	closed := make(chan struct{})
	go func() { m.Close(); close(closed) }()
	if err := wait(t, done); !errors.Is(err, ErrClosed) {
		t.Errorf("Close: %v", err)
	}
	select {
	case <-closed:
	case <-time.After(20 * time.Second):
		t.Error("Close hangs")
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
	done := background(t.Context(), m, r, &table{onRow: func(context.Context) error { <-unblock; return nil }})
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

// Whoever takes the rows can wait for a client that does nothing. Close ends all sessions meanwhile, also those that nobody uses.
func TestCloseEndsSessionsWhileARowIsStuck(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	other := d.request("SELECT 1")
	other.Connection.ID = "other"
	value(t, m, other)
	stuck, unblock := make(chan struct{}), make(chan struct{})
	done := background(t.Context(), m, d.request("SELECT 1"), &table{onRow: func(context.Context) error {
		close(stuck)
		<-unblock
		return nil
	}})
	<-stuck
	if open := d.sessions(); open != "2" {
		t.Errorf("%s sessions are open, want that of each connection", open)
	}
	closed := make(chan struct{})
	go func() { m.Close(); close(closed) }()
	d.await("the end of all sessions", "SELECT NOT EXISTS (SELECT FROM pg_stat_activity WHERE usename = '"+d.reader+"')")
	close(unblock)
	_ = wait(t, done)
	<-closed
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

// heldCancels forwards connections to the test server. It accepts cancel requests
// at once, as a connection pooler may, but hands them to the test, which delivers
// them by calling them. They return once the server has acted on the request.
func (d *database) heldCancels() (port uint16, requests <-chan func()) {
	d.t.Helper()
	server := net.JoinHostPort(d.conn.Target.Host, fmt.Sprint(d.conn.Target.Port))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		d.t.Fatal(err)
	}
	d.t.Cleanup(func() { _ = listener.Close() })
	held := make(chan func(), 10)
	forward := func(client net.Conn) {
		defer func() { _ = client.Close() }()
		start := make([]byte, 8)
		if _, err := io.ReadFull(client, start); err != nil {
			return
		}
		if binary.BigEndian.Uint32(start[4:]) == 80877102 { // CancelRequest
			rest := make([]byte, binary.BigEndian.Uint32(start)-8)
			if _, err := io.ReadFull(client, rest); err != nil {
				return
			}
			held <- func() {
				d.t.Helper()
				upstream, err := net.Dial("tcp", server)
				if err != nil {
					d.t.Fatal(err)
				}
				defer func() { _ = upstream.Close() }()
				if _, err := upstream.Write(append(start, rest...)); err != nil {
					d.t.Fatal(err)
				}
				// The server closes the connection after it signalled the session.
				_, _ = io.Copy(io.Discard, upstream)
			}
			return
		}
		upstream, err := net.Dial("tcp", server)
		if err != nil {
			return
		}
		defer func() { _ = upstream.Close() }()
		_, _ = upstream.Write(start)
		go func() { _, _ = io.Copy(upstream, client); _ = upstream.Close() }()
		_, _ = io.Copy(client, upstream)
	}
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			go forward(client)
		}
	}()
	return uint16(listener.Addr().(*net.TCPAddr).Port), held
}

// blockedBy is an expression that waits, without a limit, until the
// administrator's session releases an advisory lock.
func blockedBy(lock int) string {
	return fmt.Sprintf("set_config('lock_timeout', '0', true) || pg_advisory_xact_lock(%d)::text", lock)
}

// awaitBlocked waits until the execution waits for such a lock.
func (d *database) awaitBlocked(id string, done <-chan error) {
	d.t.Helper()
	blocked := "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE wait_event = 'advisory' AND application_name = 'plotgres " + id + "')"
	for deadline := time.Now().Add(20 * time.Second); d.scalar(blocked) != "t"; {
		select {
		case err := <-done:
			d.t.Fatalf("the query ended before its lock was released: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			d.t.Fatal("the query does not wait for its lock")
		}
	}
}

// A cancel request arrives while the next query runs. The first query either
// ended by itself just after it was cancelled, or was cut at the row limit.
func TestLateCancelDoesNotHitTheNextQuery(t *testing.T) {
	t.Parallel()
	const firstLock, nextLock = 1, 2
	for name, first := range map[string]func(t *testing.T, d *database, m *Manager) (done <-chan error){
		"cancelled": func(t *testing.T, d *database, m *Manager) <-chan error {
			r := unlimited(d.request("SELECT " + blockedBy(firstLock)))
			done := background(t.Context(), m, r, new(table))
			d.awaitBlocked(r.ID, done)
			if !m.Cancel(r.ID) {
				t.Error("nothing was cancelled")
			}
			return done
		},
		"truncated": func(t *testing.T, d *database, m *Manager) <-chan error {
			// It cannot end before it is cut, because its last row waits.
			r := unlimited(d.request("SELECT i, CASE i WHEN 10000 THEN " + blockedBy(firstLock) + " END FROM generate_series(1, 10000) i"))
			r.Connection.RowLimit = 10
			_, summary, err := execute(t, m, r)
			if err != nil || summary.Truncation != TruncatedRows {
				t.Errorf("%+v, %v", summary, err)
			}
			done := make(chan error, 1)
			done <- err
			return done
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDatabase(t)
			port, cancels := d.heldCancels()
			d.conn.Target.Host, d.conn.Target.Port = "127.0.0.1", port
			m := newManager(t, nil)
			value(t, m, d.request("SELECT 1"))
			d.exec(fmt.Sprintf("SELECT pg_advisory_lock(%d), pg_advisory_lock(%d)", firstLock, nextLock))

			done := first(t, d, m)
			var deliver func()
			select {
			case deliver = <-cancels:
			case <-time.After(30 * time.Second):
				t.Fatal("no cancel request was sent")
			}
			d.exec(fmt.Sprintf("SELECT pg_advisory_unlock(%d)", firstLock))
			_ = wait(t, done)

			next := unlimited(d.request("SELECT " + blockedBy(nextLock)))
			nextDone := background(t.Context(), m, next, new(table))
			d.awaitBlocked(next.ID, nextDone)
			deliver()
			d.exec(fmt.Sprintf("SELECT pg_advisory_unlock(%d)", nextLock))
			if err := wait(t, nextDone); err != nil {
				t.Errorf("the next query: %v", err)
			}
		})
	}
}

// Without a cancel request, the rest of the result would be read first.
func TestTruncationStopsTheServer(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	r := unlimited(d.request(endless))
	r.Connection.RowLimit = 10
	started := time.Now()
	if _, summary, err := execute(t, m, r); err != nil || summary.Truncation != TruncatedRows {
		t.Errorf("%+v, %v", summary, err)
	}
	// The connection has one slot, which is free once the first query is over.
	if got := value(t, m, d.request("SELECT 1")); got != "1" {
		t.Error(got)
	}
	if elapsed := time.Since(started); elapsed > 20*time.Second {
		t.Errorf("the next query had to wait %s", elapsed)
	}
}

func TestSlowConnectTakesNothingFromTheQuery(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.exec("GRANT pg_read_server_files TO " + d.reader) // So that the check asks for the metadata system.
	r := d.request("SELECT 1")
	r.Connection.StatementTimeout = 2 * time.Second
	var started time.Time
	m := newManager(t, func(o *Options) {
		o.MetadataSystem = func(context.Context) (string, error) {
			// Until just after all the time that the query may take. What connecting
			// took so far counts, to stay well within openTimeout.
			time.Sleep(time.Until(started.Add(r.Connection.StatementTimeout + deadlineGrace + 100*time.Millisecond)))
			return "another server", nil
		}
	})
	started = time.Now()
	if _, _, err := execute(t, m, r); err != nil {
		t.Errorf("error = %v", err)
	}
}

func TestLimitsOnConcurrency(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, func(o *Options) {
		o.MaxTotal, o.MaxPerPrincipal, o.MaxPerDashboard = 4, 3, 2
		o.Wait, o.OwnWait = 100*time.Millisecond, 100*time.Millisecond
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
	_, done = start("a", "x", "two", 10)
	busy(done, LimitDashboard)
	third, _ := start("a", "", "two", 10)
	d.awaitActive(third.ID)
	_, done = start("a", "", "two", 10)
	busy(done, LimitPrincipal)
	// The cards of one person take nothing from another one with the same dashboard.
	fourth, _ := start("b", "x", "two", 10)
	d.awaitActive(fourth.ID)
	_, done = start("c", "", "three", 10)
	busy(done, LimitTotal)

	m.Cancel(first.ID)
	_ = wait(t, firstDone)
	fifth := d.request("SELECT 1")
	fifth.Principal, fifth.Connection.ID = "c", "three"
	awaitSlots(t, m, 3) // The slot is free once the session is reset.
	if _, _, err := execute(t, m, fifth); err != nil {
		t.Errorf("after a slot became free: %v", err)
	}
}

// One person leaves room for others, however many queries they start.
func TestNobodyTakesAWholeConnection(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, func(o *Options) { o.Wait, o.OwnWait = 50*time.Millisecond, 200*time.Millisecond })
	for most, own := range map[int]int{1: 1, 2: 1, 3: 2, 5: 3} {
		ctx, stop := context.WithCancel(t.Context())
		start := func(principal string) (Request, <-chan error) {
			r := d.request("SELECT pg_sleep(60)")
			r.Principal, r.Connection.ID, r.Connection.MaxConnections = principal, fmt.Sprint(most), most
			return r, background(ctx, m, r, new(table))
		}
		for range own {
			r, _ := start("a")
			d.awaitActive(r.ID)
		}
		_, done := start("a")
		var busy *BusyError
		if err := wait(t, done); !errors.As(err, &busy) || busy.Limit != LimitPrincipalConnection {
			t.Errorf("query %d of %d: %v", own+1, most, err)
		}
		if most > own {
			r, _ := start("b")
			d.awaitActive(r.ID)
		}
		stop()
		awaitSlots(t, m, 0)
	}
}

func TestPeopleGoBeforeBackgroundWork(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, func(o *Options) { o.MaxTotal, o.Wait = 100, time.Minute })
	start := func(connection string, most int, unattended bool) (id string, done <-chan error) {
		r := d.request("SELECT pg_sleep(60)")
		r.Principal, r.Connection.ID, r.Connection.MaxConnections, r.Background = r.ID, connection, most, unattended
		return r.ID, background(t.Context(), m, r, new(table))
	}
	// Background work waits first, and gets the only slot last.
	person, _ := start("one", 1, false)
	d.awaitActive(person)
	job, _ := start("one", 1, true)
	awaitWaiting(t, m, 1)
	next, _ := start("one", 1, false)
	awaitWaiting(t, m, 2)
	m.Cancel(person)
	d.awaitActive(next)
	awaitWaiting(t, m, 1)
	m.Cancel(next)
	d.awaitActive(job)

	// It leaves half of the slots to people, also if nobody else is there.
	for range 2 {
		id, _ := start("five", 5, true)
		d.awaitActive(id)
	}
	third, done := start("five", 5, true)
	awaitWaiting(t, m, 1)
	for range 3 {
		id, _ := start("five", 5, false)
		d.awaitActive(id)
	}
	awaitWaiting(t, m, 1)
	m.Cancel(third)
	if err := wait(t, done); !errors.Is(err, ErrCanceled) {
		t.Errorf("error = %v", err)
	}
}

func TestBackgroundWorkIsToldThatItIsBusy(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, func(o *Options) { o.MaxTotal, o.Wait = 3, 50*time.Millisecond })
	r := d.request("SELECT pg_sleep(60)")
	r.Background = true
	background(t.Context(), m, r, new(table))
	d.awaitActive(r.ID)
	// Half of the total, whatever the connection.
	second := d.request("SELECT 1")
	second.Background, second.Connection.ID = true, "other"
	if _, _, err := execute(t, m, second); !errors.As(err, new(*BusyError)) {
		t.Errorf("error = %v", err)
	}
	second.Background = false
	if _, _, err := execute(t, m, second); err != nil {
		t.Errorf("a person: %v", err)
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
		awaitSlots(t, m, 0) // The sessions are then back in the pool.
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

	invalid := d.request("SELECT 1")
	invalid.Connection.Target.TLSMode, invalid.Connection.Target.CACertificate = pgdial.TLSVerifyFull, "not PEM"
	want := invalid.Connection.Target.Validate()
	if _, _, err := execute(t, m, invalid); want == nil || err == nil || err.Error() != want.Error() {
		t.Errorf("invalid settings: Execute: %v, want %v", err, want)
	}
	if _, err := m.Check(t.Context(), invalid.Connection); err == nil || err.Error() != want.Error() {
		t.Errorf("invalid settings: Check: %v, want %v", err, want)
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
	m.Close() // Waits until the cancelled session is gone.
	if m.pools.open != 0 || len(m.pools.used) != 0 {
		t.Errorf("%d open sessions are counted, %v in use", m.pools.open, m.pools.used)
	}
}

func TestCheckCountsItsSession(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.exec("GRANT pg_read_server_files TO " + d.reader) // So that the check asks for the metadata system.
	var m *Manager
	var open, used []int
	var idle []string
	m = newManager(t, func(o *Options) {
		o.MaxTotal, o.Wait = 3, 100*time.Millisecond
		o.MetadataSystem = func(context.Context) (string, error) {
			m.pools.mu.Lock()
			defer m.pools.mu.Unlock()
			open, used = append(open, m.pools.open), append(used, m.pools.used[d.conn.ID])
			idle = nil
			for id, p := range m.pools.byID {
				if len(p.idle) > 0 {
					idle = append(idle, id)
				}
			}
			return "another server", nil
		}
	})
	// The other connection has the oldest session, which is the one that goes when
	// only the total matters.
	other := d.request("SELECT 1")
	other.Connection.ID = "other"
	value(t, m, other)
	awaitSlots(t, m, 0)
	value(t, m, d.request("SELECT 1"))
	awaitSlots(t, m, 0)

	open, used = nil, nil
	if _, err := m.Check(t.Context(), d.conn); err != nil {
		t.Fatal(err)
	}
	// The connection allows one session, so its idle one had to go.
	if !slices.Equal(open, []int{2}) || !slices.Equal(used, []int{1}) {
		t.Errorf("during the check: %v open, %v used", open, used)
	}
	if !slices.Equal(idle, []string{"other"}) {
		t.Errorf("idle during the check: %v", idle)
	}
	value(t, m, d.request("SELECT 1"))
	third := d.request("SELECT 1")
	third.Connection.ID = "third"
	value(t, m, third)
	awaitSlots(t, m, 0)
	open = nil // Three sessions are idle, which is the total.
	if _, err := m.Check(t.Context(), Connection{Target: d.conn.Target}); err != nil || !slices.Equal(open, []int{3}) {
		t.Errorf("during the check of a new connection: %v open, %v", open, err)
	}

	r := d.request("SELECT pg_sleep(60)")
	done := background(t.Context(), m, r, new(table))
	d.awaitActive(r.ID)
	var busy *BusyError
	if _, err := m.Check(t.Context(), d.conn); !errors.As(err, &busy) || busy.Limit != LimitConnection {
		t.Errorf("check of a busy connection: %v", err)
	}
	m.Cancel(r.ID)
	_ = wait(t, done)
}

func TestCloseEndsChecks(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.exec("GRANT pg_read_server_files TO " + d.reader)
	checking := make(chan struct{})
	m := newManager(t, func(o *Options) {
		o.MetadataSystem = func(ctx context.Context) (string, error) {
			close(checking)
			<-ctx.Done()
			return "", ctx.Err()
		}
	})
	done := make(chan error, 1)
	go func() {
		_, err := d.check(m, false)
		done <- err
	}()
	<-checking
	started := time.Now()
	m.Close()
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Errorf("closing took %s", elapsed)
	}
	if err := wait(t, done); !errors.Is(err, ErrClosed) {
		t.Errorf("the check: %v", err)
	}
	if _, err := d.check(m, false); !errors.Is(err, ErrClosed) {
		t.Errorf("a check after closing: %v", err)
	}
}

func TestCloseEndsEverything(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	running, queued := d.request("SELECT pg_sleep(60)"), d.request("SELECT 1")
	runningDone := background(t.Context(), m, running, new(table))
	d.awaitActive(running.ID)
	queuedDone := background(t.Context(), m, queued, new(table))
	awaitWaiting(t, m, 1)
	started := time.Now()
	m.Close()
	// After this time, a server that ignored the cancel request would be given up.
	if elapsed := time.Since(started); elapsed >= cancelTimeout {
		t.Errorf("closing took %s", elapsed)
	}
	if err := wait(t, runningDone); !errors.Is(err, ErrClosed) {
		t.Errorf("the running query: %v", err)
	}
	if err := wait(t, queuedDone); !errors.Is(err, ErrClosed) {
		t.Errorf("the queued query: %v", err)
	}
	d.await("the end of every session", "SELECT NOT EXISTS (SELECT FROM pg_stat_activity WHERE usename = '"+d.reader+"')")
	if _, _, err := execute(t, m, d.request("SELECT 1")); !errors.Is(err, ErrClosed) {
		t.Errorf("after closing: %v", err)
	}
}

// Whoever knows the identifier can cancel at any time until the end.
func TestCancelWhileNothingRuns(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	for name, before := range map[string]int{"before the first run": 0, "between two runs": 1} {
		r := d.request("SELECT 1")
		ctx, e, err := m.Begin(t.Context(), r.ID, r.Principal)
		if err != nil {
			t.Fatal(err)
		}
		for range before {
			if _, err := e.Run(ctx, r, new(table)); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
		if m.CancelOwn("someone else", r.ID) || !m.CancelOwn("user", r.ID) {
			t.Errorf("%s: only the owner should be able to cancel", name)
		}
		result := new(table)
		_, err = e.Run(ctx, r, result)
		if err = e.End(ctx, err); !errors.Is(err, ErrCanceled) || result.calls != 0 {
			t.Errorf("%s: %v with %d results", name, err, result.calls)
		}
		if m.Cancel(r.ID) {
			t.Errorf("%s: it can still be cancelled after the end", name)
		}
		e.Close()
	}
	// Another execution can have the identifier afterwards, and closing twice is fine.
	r := d.request("SELECT 1")
	ctx, first, err := m.Begin(t.Context(), r.ID, r.Principal)
	if err != nil {
		t.Fatal(err)
	}
	_ = first.End(ctx, nil)
	if _, second, err := m.Begin(t.Context(), r.ID, r.Principal); err != nil {
		t.Error(err)
	} else {
		first.Close()
		first.Close()
		if !m.Cancel(r.ID) {
			t.Error("closing the first execution ended the second")
		}
		second.Close()
	}
}
