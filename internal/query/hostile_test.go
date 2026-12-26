package query

import (
	"context"
	"errors"
	"net"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"

	"github.com/Sealos/plotgres/internal/pgdial"
)

// What answer is asked besides the text of statements.
const (
	onCancel  = "a cancel request"
	onPrepare = "the description of a prepared statement"
)

// Parts of the statements that look at the server and the role. Each is in only one.
const (
	versionPart = "SELECT current_setting("
	refusalPart = "r.rolbypassrls OR"
	warningPart = "pg_write_all_data"
)

// obeyed is sent in place of a row to end the statement as a cancel request does.
const obeyed = "SQLSTATE 57014"

// hostileServer accepts anyone and answers each statement with the rows that
// answer sends. Without an answer it behaves like a server without findings.
func hostileServer(t *testing.T, answer func(sql string, send func(...string) error) bool) Connection {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveHostile(conn, answer)
		}
	}()
	return Connection{
		ID: "hostile",
		Target: pgdial.Target{
			Host: "127.0.0.1", Port: uint16(listener.Addr().(*net.TCPAddr).Port), Database: "x", Username: "x", TLSMode: pgdial.TLSDisable,
		},
		MaxConnections: 1, StatementTimeout: time.Minute, RowLimit: 10, ByteLimit: 1 << 20, TimeZone: "UTC",
	}
}

func serveHostile(conn net.Conn, answer func(string, func(...string) error) bool) {
	defer func() { _ = conn.Close() }()
	backend := pgproto3.NewBackend(conn, conn)
	message, err := backend.ReceiveStartupMessage()
	if err != nil {
		return
	}
	switch message.(type) {
	case *pgproto3.StartupMessage:
	case *pgproto3.CancelRequest:
		answer(onCancel, nil)
		return
	default:
		return
	}
	backend.Send(&pgproto3.AuthenticationOk{})
	backend.Send(&pgproto3.BackendKeyData{ProcessID: 1, SecretKey: []byte{1, 2, 3, 4}})
	backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
	send := func(values ...string) error {
		if len(values) == 1 && values[0] == obeyed {
			backend.Send(&pgproto3.ErrorResponse{Severity: "ERROR", SeverityUnlocalized: "ERROR", Code: queryCanceled, Message: "canceled"})
			return backend.Flush()
		}
		row := make([][]byte, len(values))
		for i, value := range values {
			if value != "NULL" {
				row[i] = []byte(value)
			}
		}
		backend.Send(&pgproto3.DataRow{Values: row})
		return backend.Flush()
	}
	sql := ""
	for {
		if err := backend.Flush(); err != nil {
			return
		}
		message, err := backend.Receive()
		if err != nil {
			return
		}
		switch message := message.(type) {
		case *pgproto3.Query:
			answer(message.String, send)
			backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("OK")})
			backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
		case *pgproto3.Parse:
			sql = message.Query
			backend.Send(&pgproto3.ParseComplete{})
		case *pgproto3.Bind:
			backend.Send(&pgproto3.BindComplete{})
		case *pgproto3.Describe:
			if message.ObjectType == 'S' {
				if answer(onPrepare, send) {
					continue
				}
				backend.Send(&pgproto3.ParameterDescription{})
			}
			backend.Send(&pgproto3.RowDescription{Fields: []pgproto3.FieldDescription{{Name: []byte("x"), DataTypeOID: 23}}})
		case *pgproto3.Execute:
			if !answer(sql, send) {
				switch {
				case strings.Contains(sql, versionPart):
					_ = send("180000")
				case strings.Contains(sql, warningPart):
					_ = send(slices.Repeat([]string{"NULL"}, len(warningCodes))...)
				case strings.Contains(sql, refusalPart):
					_ = send("NULL", "NULL", "NULL", "NULL")
				case strings.Contains(sql, "format_type"):
					_ = send("23", "integer", "")
				case strings.Contains(sql, "setseed"):
					_ = send("", "f")
				}
			}
			backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")})
		case *pgproto3.Sync:
			backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
		case *pgproto3.Terminate:
			return
		}
	}
}

func hostileManager(t *testing.T) *Manager {
	t.Helper()
	m, err := NewManager(Options{Dialer: pgdial.NewDialer(nil, nil), MetadataSystem: func(context.Context) (string, error) { return "1", nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

type nothing struct{}

func (nothing) Columns(context.Context, []Column) error { return nil }
func (nothing) Row(_ context.Context, values [][]byte) error {
	_ = values[0]
	return nil
}

func TestHostileServer(t *testing.T) {
	endless := func(send func(...string) error, columns ...string) {
		columns[0] = strings.Repeat("x", 500_000)
		for send(columns...) == nil {
		}
	}
	// Each part of the text of a statement of Plotgres, and how many columns it has.
	statements := map[string]int{versionPart: 1, refusalPart: 4, warningPart: len(warningCodes), "format_type": 3, "DISCARD ALL": 1, "setseed": 2, "user's own": 1}
	for part, columns := range statements {
		for name, answer := range map[string]func(func(...string) error){
			"honest":        nil,
			"no columns":    func(send func(...string) error) { _ = send() },
			"extra columns": func(send func(...string) error) { _ = send(make([]string, columns+1)...) },
			"no rows":       func(func(...string) error) {},
			"endless rows":  func(send func(...string) error) { endless(send, make([]string, columns)...) },
			"endless short": func(send func(...string) error) { endless(send, "x") },
		} {
			t.Run(part+", "+name, func(t *testing.T) {
				var sessions atomic.Int32
				connection := hostileServer(t, func(sql string, send func(...string) error) bool {
					if strings.Contains(sql, refusalPart) {
						sessions.Add(1)
					}
					if answer == nil || !strings.Contains(sql, part) {
						return false
					}
					answer(send)
					return true
				})
				m := hostileManager(t)
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				started := time.Now()
				_, checkErr := m.Check(t.Context(), connection)
				_, executeErr := m.Execute(t.Context(), Request{ID: "1", Principal: "x", SQL: "SELECT 'user''s own', 'user's own'", Connection: connection}, nothing{})
				_, _ = m.Execute(t.Context(), Request{ID: "2", Principal: "x", SQL: "SELECT 1", Connection: connection}, nothing{})
				runtime.ReadMemStats(&after)
				if name == "honest" && (checkErr != nil || executeErr != nil) {
					t.Errorf("Check: %v, Execute: %v", checkErr, executeErr)
				}
				if part == "setseed" || part == "DISCARD ALL" {
					// Nobody sees the outcome of cleaning a session, except that the next
					// query gets another one. The check has its own.
					want := int32(3)
					if name == "honest" || name == "no rows" && part != "setseed" { // It has none.
						want = 2
					}
					if got := sessions.Load(); got != want {
						t.Errorf("%d sessions, want %d", got, want)
					}
				} else if strings.HasSuffix(name, " columns") && checkErr == nil && executeErr == nil {
					t.Error("a row of another shape is accepted")
				}
				if elapsed := time.Since(started); elapsed > 15*time.Second {
					t.Errorf("took %s", elapsed)
				}
				// The rest of a truncated result is read and dropped until the server
				// obeys, or for five seconds. Here the server allocates it too.
				if allocated := (after.TotalAlloc - before.TotalAlloc) >> 20; allocated > 64 && part != "user's own" {
					t.Errorf("allocated %d MiB", allocated)
				}
				m.Close()
				if m.pools.open != 0 || len(m.pools.used) != 0 || len(m.limits.used) != 0 {
					t.Errorf("left: %d open, %v used, %v slots", m.pools.open, m.pools.used, m.limits.used)
				}
			})
		}
	}
}

// A server that stops answering must not hold a slot forever.
func TestSilentServer(t *testing.T) {
	for _, part := range []string{versionPart, refusalPart, warningPart} {
		t.Run(part, func(t *testing.T) {
			t.Parallel()
			connection := hostileServer(t, func(sql string, _ func(...string) error) bool {
				if strings.Contains(sql, part) {
					<-t.Context().Done()
				}
				return false
			})
			m := hostileManager(t)
			done := make(chan error, 1)
			go func() {
				_, err := m.Check(context.WithoutCancel(t.Context()), connection)
				done <- err
			}()
			select {
			case err := <-done:
				if failure := new(pgdial.Error); !errors.As(err, &failure) || failure.Category != pgdial.TimedOut {
					t.Errorf("error = %v", err)
				}
			case <-time.After(openTimeout + cancelTimeout + 15*time.Second):
				t.Error("the check does not end")
				return
			}
			if len(m.limits.used) != 0 || m.pools.open != 0 {
				t.Errorf("left: %v slots, %d open", m.limits.used, m.pools.open)
			}
		})
	}
}

// A server may accept a cancel request and never close its connection. pgconn
// waits 15 seconds for that.
func TestSilentServerDoesNotDelayClosing(t *testing.T) {
	t.Parallel()
	running := make(chan struct{})
	connection := hostileServer(t, func(sql string, _ func(...string) error) bool {
		switch sql {
		case "SELECT 1":
			close(running)
			<-t.Context().Done()
		case onCancel:
			<-t.Context().Done()
		}
		return false
	})
	m := hostileManager(t)
	done := make(chan error, 1)
	go func() {
		_, err := m.Execute(context.WithoutCancel(t.Context()), Request{ID: "1", Principal: "x", SQL: "SELECT 1", Connection: connection}, nothing{})
		done <- err
	}()
	<-running
	started := time.Now()
	m.Close()
	if elapsed := time.Since(started); elapsed > cancelTimeout+closeTimeout+3*time.Second {
		t.Errorf("closing took %s", elapsed)
	}
	if err := <-done; !errors.Is(err, ErrClosed) {
		t.Errorf("error = %v", err)
	}
	if m.pools.open != 0 || len(m.limits.used) != 0 {
		t.Errorf("left: %d open, %v slots", m.pools.open, m.limits.used)
	}
}

// lateServer answers one statement only once it is told to cancel it.
func lateServer(t *testing.T, part string, row ...string) Connection {
	t.Helper()
	canceled := make(chan struct{})
	var once sync.Once
	return hostileServer(t, func(sql string, send func(...string) error) bool {
		if sql == onCancel {
			once.Do(func() { close(canceled) })
		}
		if !strings.Contains(sql, part) {
			return false
		}
		select {
		case <-canceled:
		case <-t.Context().Done():
			return false
		}
		if row == nil {
			return false
		}
		_ = send(row...)
		return true
	})
}

// The deadline of the reset passes just as its last statement succeeds.
func TestSessionIsNotReusedAfterALateReset(t *testing.T) {
	t.Parallel()
	m := hostileManager(t)
	c, err := m.pools.get(t.Context(), lateServer(t, "setseed"), false)
	if err != nil {
		t.Fatal(err)
	}
	usable := c.reset()
	if !c.canceled.Load() {
		t.Error("no cancel request was sent, so this proves nothing")
	}
	if usable {
		t.Error("a session with a cancel request on its way is reused")
	}
	m.pools.put(c, false)
}

func TestSlowSetupIsATimeout(t *testing.T) {
	t.Parallel()
	for name, connection := range map[string]Connection{
		"access check, finished": lateServer(t, "ROLLBACK"),
		"settings, stopped":      lateServer(t, "'statement_timeout'", obeyed),
		"settings, finished":     lateServer(t, "'statement_timeout'"),
		"statement, stopped":     lateServer(t, onPrepare, obeyed),
		"statement, finished":    lateServer(t, onPrepare),
		"type names, stopped":    lateServer(t, "format_type", obeyed),
		"type names, finished":   lateServer(t, "format_type"),
		"type names, by a server": hostileServer(t, func(sql string, send func(...string) error) bool {
			return strings.Contains(sql, "format_type") && send(obeyed) == nil
		}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := hostileManager(t)
			_, err := m.Execute(t.Context(), Request{ID: "1", Principal: "x", SQL: "SELECT 1", Connection: connection}, nothing{})
			if failure := new(pgdial.Error); !errors.As(err, &failure) || failure.Category != pgdial.TimedOut {
				t.Errorf("error = %v (%v)", err, errors.Unwrap(err))
			}
		})
	}
}

// callbacks is a consumer that accepts everything.
type callbacks struct{ onColumns, onRow func() }

func (c callbacks) Columns(context.Context, []Column) error { c.onColumns(); return nil }
func (c callbacks) Row(context.Context, [][]byte) error     { c.onRow(); return nil }

// Whoever cancels is told that it worked, so the execution must not succeed.
func TestCancelAfterTheLastRowIsReported(t *testing.T) {
	for name, rows := range map[string]int{"empty": 0, "one row": 1, "truncated": 11} {
		t.Run(name, func(t *testing.T) {
			connection := hostileServer(t, func(sql string, send func(...string) error) bool {
				if sql != "SELECT 1" {
					return false
				}
				for range rows {
					_ = send("1")
				}
				return true
			})
			m := hostileManager(t)
			seen := 0
			cancel := func() {
				if seen == min(rows, int(connection.RowLimit)) && !m.Cancel("1") {
					t.Error("nothing to cancel")
				}
				seen++
			}
			_, err := m.Execute(t.Context(), Request{ID: "1", Principal: "x", SQL: "SELECT 1", Connection: connection}, callbacks{cancel, cancel})
			if !errors.Is(err, ErrCanceled) {
				t.Errorf("error = %v", err)
			}
		})
	}
}

func TestLowerLimitClosesIdleSessions(t *testing.T) {
	var m *Manager
	var during atomic.Int32
	connection := hostileServer(t, func(sql string, _ func(...string) error) bool {
		if strings.Contains(sql, "pg_write_all_data") { // Only a check asks this.
			m.pools.mu.Lock()
			during.Store(int32(m.pools.open))
			m.pools.mu.Unlock()
		}
		return false
	})
	m = hostileManager(t)
	take := func(most int) *conn {
		t.Helper()
		connection.MaxConnections = most
		c, err := m.pools.get(t.Context(), connection, false)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	fill := func() []*conn { return []*conn{take(3), take(3), take(3)} }
	giveBack := func(sessions ...*conn) {
		for _, c := range sessions {
			m.pools.put(c, true)
		}
	}

	giveBack(fill()...)
	connection.MaxConnections = 1
	if _, err := m.Check(t.Context(), connection); err != nil || during.Load() != 1 {
		t.Errorf("%d sessions during a check, %v", during.Load(), err)
	}

	giveBack(fill()...)
	one := take(1)
	if m.pools.open != 1 {
		t.Errorf("%d sessions during a query", m.pools.open)
	}
	giveBack(one)

	sessions := fill()
	giveBack(sessions[0])
	giveBack(take(2)) // Two are in use from before the change, so this one must go.
	if m.pools.open != 2 {
		t.Errorf("%d sessions after a query beside two that began with a higher limit", m.pools.open)
	}
	giveBack(sessions[1:]...)
}

func TestEndlessStatusIsRefused(t *testing.T) {
	tracker := &messageTracker{source: endlessStatus{}}
	buffer := make([]byte, 4096)
	for range 100_000 {
		if _, err := tracker.Read(buffer); err != nil {
			return
		}
	}
	t.Error("endless settings are accepted")
}

// endlessStatus repeats a ParameterStatus message.
type endlessStatus struct{}

func (endlessStatus) Read(p []byte) (int, error) {
	message, err := (&pgproto3.ParameterStatus{Name: "name", Value: "value"}).Encode(nil)
	if err != nil {
		return 0, err
	}
	return copy(p, message), nil
}

// A session is used again only if the server said that all three statements of the reset worked, in their order.
func TestASessionWhoseResetFailsIsClosed(t *testing.T) {
	refuse := func(send func(...string) error) bool { return send(obeyed) == nil }
	for name, test := range map[string]struct {
		part   string
		answer func(send func(...string) error) bool
		usable bool
	}{
		"honest":                              {"", nil, true},
		"ROLLBACK fails":                      {"ROLLBACK", refuse, false},
		"DISCARD ALL fails":                   {"DISCARD ALL", refuse, false},
		"the check of what is left fails":     {"setseed", refuse, false},
		"something is left":                   {"setseed", func(send func(...string) error) bool { return send("", "t") == nil }, false},
		"nothing says whether something is":   {"setseed", func(send func(...string) error) bool { return send("", "NULL") == nil }, false},
		"the answer of the check comes first": {"ROLLBACK", func(send func(...string) error) bool { return send("", "f") == nil }, false},
		"the answer of the check comes early": {"DISCARD ALL", func(send func(...string) error) bool { return send("", "f") == nil }, false},
	} {
		t.Run(name, func(t *testing.T) {
			var resetting atomic.Bool // The check of a new session has a ROLLBACK too.
			connection := hostileServer(t, func(sql string, send func(...string) error) bool {
				return resetting.Load() && test.part != "" && strings.Contains(sql, test.part) && test.answer(send)
			})
			m := hostileManager(t)
			c, err := m.pools.get(t.Context(), connection, false)
			if err != nil {
				t.Fatal(err)
			}
			resetting.Store(true)
			usable := c.reset()
			if usable != test.usable {
				t.Errorf("usable = %t", usable)
			}
			m.pools.put(c, usable)
			want := 0
			if test.usable {
				want = 1
			}
			if m.pools.open != want {
				t.Errorf("%d sessions stay open, want %d", m.pools.open, want)
			}
		})
	}
}
