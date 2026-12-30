//go:build integration

package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/testdb"
)

func embed(t *testing.T, failed func(error)) (*Embedded, *lockedBuffer) {
	t.Helper()
	logs := &lockedBuffer{}
	e, err := Embed(config.Config{
		DatabaseURL: config.NewSecret([]byte(testdb.New(t))), DatabaseSchema: testdb.Schema(), EncryptionKey: config.NewSecret(make([]byte, 32)),
		PublicAddress: address.MustParse("http://localhost/analytics"), Getenv: config.Getenv, ExportRows: 1, ExportMegabytes: 1, HistoryDays: 1, HistoryRows: 1,
		AuditDays: 1, ResultMegabytes: 1, ResultTotalMegabytes: 1, ResultDays: 1, VersionDays: 1, VersionCount: 1,
	}, Host{Logger: slog.New(slog.NewJSONHandler(logs, nil)), Failed: failed})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := e.Close(); err != nil && !errors.Is(err, errNotDone) { // Some tests leave something behind.
			t.Error(err)
		}
	})
	if err := e.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	return e, logs
}

func clientOf(version int) *http.Client {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(version == 1)
	protocols.SetUnencryptedHTTP2(version == 2)
	return &http.Client{Transport: &http.Transport{Protocols: protocols}}
}

// startWithBoth starts a server with both protocols and without TLS, whose handshake would count as a part of its limits.
func startWithBoth(web *httptest.Server) {
	web.Config.Protocols = new(http.Protocols)
	web.Config.Protocols.SetHTTP1(true)
	web.Config.Protocols.SetUnencryptedHTTP2(true)
	web.Start()
}

// A panic outside of a request would end the application.
func TestAPanicEndsOnlyPlotgres(t *testing.T) {
	t.Parallel()
	failed := make(chan error, 1)
	e, logs := embed(t, func(err error) { failed <- err })
	other, _ := embed(t, nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.guard.Wrap(func() { panic("a mistake") })()
	}()
	<-done
	if err := <-failed; !strings.Contains(err.Error(), "a mistake") || !errors.Is(e.Ready(t.Context()), err) {
		t.Errorf("the application is told of %v", err)
	}
	if !strings.Contains(logs.String(), "embedded_integration_test.go") {
		t.Errorf("the log does not say where it was: %s", logs)
	}
	for instance, want := range map[*Embedded]int{e: http.StatusServiceUnavailable, other: http.StatusOK} {
		w := httptest.NewRecorder()
		instance.ServeHTTP(w, httptest.NewRequest("GET", "/analytics/readyz", nil))
		if w.Code != want {
			t.Errorf("/readyz = %d, want %d", w.Code, want)
		}
	}
}

// Some frameworks catch every panic, also the one that tells net/http to cut an answer off. Then a part of a file must not look
// like all of it.
func TestAnAnswerThatWasCutOffDoesNotLookWhole(t *testing.T) {
	t.Parallel()
	e, _ := embed(t, nil)
	e.handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "a part")
		_ = http.NewResponseController(w).Flush()
		panic(http.ErrAbortHandler)
	})
	web := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() { _ = recover() }()
		e.ServeHTTP(w, r)
	}))
	startWithBoth(web)
	defer web.Close()
	for _, version := range []int{1, 2} {
		response, err := clientOf(version).Get(web.URL + "/analytics/file")
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err == nil || response.ProtoMajor != version {
			t.Errorf("with %s, %q looks whole", response.Proto, content)
		}
	}
}

// HTTP/2 ends a request at the write timeout of the server, also if nothing was written yet.
func TestTheStartCanTakeLongerThanTheHostWaits(t *testing.T) {
	t.Parallel()
	e, _ := embed(t, nil)
	e.opened = make(chan struct{})
	time.AfterFunc(1500*time.Millisecond, func() { close(e.opened) })
	web := httptest.NewUnstartedServer(e)
	web.Config.WriteTimeout = time.Second
	startWithBoth(web)
	defer web.Close()
	response, err := clientOf(2).Get(web.URL + "/analytics/api/account")
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized || response.ProtoMajor != 2 {
		t.Errorf("%s with %s", response.Status, response.Proto)
	}
}

// Whatever a client does: a request gets its answer, and Close ends all of Plotgres, with its connections to the database.
func TestAClientThatStallsKeepsNothing(t *testing.T) {
	t.Parallel()
	const signIn = `{"email": "nobody@example.com", "password": "a made-up password"}`
	for _, when := range []string{"while it starts", "while it refuses", "at Close, with a body", "at Close, with an answer", "at Close, during the start"} {
		for _, version := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/HTTP %d", when, version), func(t *testing.T) {
				t.Parallel()
				e, _ := embed(t, nil)
				e.grace = 100 * time.Millisecond
				web := httptest.NewUnstartedServer(e)
				web.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
				starting := when == "while it starts" || when == "at Close, during the start"
				if starting {
					e.opened = make(chan struct{})
					e.open = sync.OnceFunc(func() { close(e.opened) })
					web.Config.ReadTimeout, web.Config.WriteTimeout = time.Second, time.Second
				}
				if when == "at Close, with an answer" {
					e.handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
						for {
							if _, err := w.Write(make([]byte, 64<<10)); err != nil {
								return
							}
						}
					})
				}
				if when == "while it refuses" {
					e.fail(errors.New("made up"))
				}
				startWithBoth(web)
				defer web.Close()
				defer web.CloseClientConnections()

				ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
				defer cancel()
				body, more := io.Pipe()
				defer func() { _ = more.Close() }()
				go func() {
					_, _ = io.WriteString(more, signIn[:10])
					if when == "at Close, with an answer" { // HTTP/1 waits for the body before it sends one.
						_ = more.Close()
					}
				}()
				r, err := http.NewRequestWithContext(ctx, "POST", web.URL+"/analytics/api/session", body)
				if err != nil {
					t.Fatal(err)
				}
				r.Header.Set("Content-Type", "application/json")
				type answer struct {
					status int
					err    error
				}
				answered := make(chan answer, 1)
				go func() {
					response, err := clientOf(version).Do(r)
					if err != nil {
						answered <- answer{0, err}
						return
					}
					if when != "at Close, with an answer" { // There, the client reads only the status.
						_ = response.Body.Close()
					}
					answered <- answer{response.StatusCode, nil}
				}()
				want := func(status int) {
					t.Helper()
					select {
					case got := <-answered:
						if got.status != status {
							t.Errorf("the client got %d, %v, want %d", got.status, got.err, status)
						}
					case <-time.After(20 * time.Second):
						t.Error("the client gets no answer")
					}
				}

				switch when {
				case "while it starts":
					time.Sleep(1500 * time.Millisecond) // Longer than the limits of the application.
					e.open()
					_, _ = io.WriteString(more, signIn[10:])
					_ = more.Close()
					want(http.StatusUnauthorized)
				case "while it refuses":
					want(http.StatusServiceUnavailable)
				case "at Close, with an answer":
					want(http.StatusOK)
					time.Sleep(200 * time.Millisecond) // Until everything on the way is full.
				default:
					time.Sleep(200 * time.Millisecond)
				}
				began := time.Now()
				if err := e.Close(); err != nil || time.Since(began) > 10*time.Second {
					t.Errorf("Close: %v after %s", err, time.Since(began))
				}
				if left := e.metadata.Pool().Stat().TotalConns(); left != 0 {
					t.Errorf("%d connections to the database are left", left)
				}
				if when == "at Close, during the start" {
					want(http.StatusServiceUnavailable)
				}
			})
		}
	}
}

// hiding is the writer of simple middleware. It has no Unwrap, so nobody reaches the deadlines.
type hiding struct{ http.ResponseWriter }

func (w hiding) Flush() { w.ResponseWriter.(http.Flusher).Flush() }

// Then a request is served, but nothing can end it as long as its client stalls. Close does not depend on that.
func TestMiddlewareThatHidesTheConnection(t *testing.T) {
	t.Parallel()
	for _, version := range []int{1, 2} {
		t.Run(fmt.Sprintf("HTTP %d", version), func(t *testing.T) {
			t.Parallel()
			e, logs := embed(t, nil)
			e.grace = 100 * time.Millisecond
			web := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { e.ServeHTTP(hiding{w}, r) }))
			startWithBoth(web)
			defer web.Close()
			defer web.CloseClientConnections()
			for range 2 {
				response, err := clientOf(version).Get(web.URL + "/analytics/readyz")
				if err != nil {
					t.Fatal(err)
				}
				_ = response.Body.Close()
				if response.StatusCode != http.StatusOK {
					t.Errorf("it answers %s", response.Status)
				}
			}
			if count := strings.Count(logs.String(), "needs a method Unwrap"); count != 1 {
				t.Errorf("the log says it %d times", count)
			}

			// It waits for the body, and has a connection to the database.
			waits, over := make(chan struct{}), make(chan error, 1)
			e.handler = http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				conn, err := e.metadata.Pool().Acquire(context.Background())
				if err != nil {
					t.Error(err)
					return
				}
				defer conn.Release()
				close(waits)
				_, _ = io.ReadAll(r.Body)
				_, err = conn.Exec(context.Background(), "SELECT 1")
				over <- err
			})
			body, more := io.Pipe()
			r, err := http.NewRequestWithContext(t.Context(), "POST", web.URL+"/analytics/api/session", body)
			if err != nil {
				t.Fatal(err)
			}
			go func() {
				if response, err := clientOf(version).Do(r); err == nil {
					_ = response.Body.Close()
				}
			}()
			_, _ = io.WriteString(more, "{")
			<-waits
			e.closeWithRest(t)
			_ = more.Close()
			if err := <-over; err == nil {
				t.Error("the request still reaches the database")
			}
		})
	}
}

// Somebody else can have a lock that a query waits for, also one that goes on after its request.
func TestAQueryThatWaitsDoesNotStopClose(t *testing.T) {
	t.Parallel()
	e, _ := embed(t, nil)
	e.grace = 100 * time.Millisecond
	waits := make(chan struct{})
	e.handler = http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(waits)
		_, _ = e.metadata.Pool().Exec(context.Background(), "SELECT pg_sleep(300)")
	})
	go e.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/analytics/", nil))
	<-waits
	e.closeWithRest(t)
}

// closeWithRest closes Plotgres while something in it hangs, and looks whether that keeps a session of the database.
func (e *Embedded) closeWithRest(t *testing.T) {
	t.Helper()
	at := e.metadata.Pool().Config().ConnConfig.Copy()
	began := time.Now()
	if err := e.Close(); !errors.Is(err, errNotDone) || time.Since(began) > longestStop {
		t.Errorf("Close: %v after %s", err, time.Since(began))
	}
	if err := e.metadata.Ping(t.Context()); err == nil {
		t.Error("the pool is still open")
	}
	at.Tracer = nil
	conn, err := pgx.ConnectConfig(t.Context(), at)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	// PostgreSQL notices that a client has gone only when it has something to say.
	const others = "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid() AND query NOT LIKE '%pg_sleep%' AND backend_type = 'client backend'"
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var left int
		if err := conn.QueryRow(t.Context(), others).Scan(&left); err != nil {
			t.Fatal(err)
		}
		if left == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d sessions are left", left)
		}
	}
}

func TestCloseWaitsForTheFunctionForErrors(t *testing.T) {
	t.Parallel()
	called, goOn := make(chan struct{}), make(chan struct{})
	e, logs := embed(t, func(error) {
		close(called)
		<-goOn
		panic("a mistake of the application")
	})
	e.fail(errors.New("made up"))
	<-called
	closed := make(chan error, 1)
	go func() { closed <- e.Close() }()
	select {
	case err := <-closed:
		close(goOn)
		t.Fatalf("Close does not wait, and says %v", err)
	case <-time.After(time.Second):
	}
	close(goOn)
	if err := <-closed; err != nil {
		t.Error(err)
	}
	if !strings.Contains(logs.String(), "a mistake of the application") {
		t.Errorf("the log is %s", logs)
	}
	late, _ := embed(t, func(error) { t.Error("the application is told after Close") })
	if err := late.Close(); err != nil {
		t.Error(err)
	}
	late.tell(errors.New("late"))
}
