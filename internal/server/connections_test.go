package server

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// limited is a server on a real port that keeps at most limit connections.
type limited struct {
	t       *testing.T
	address string
	// started and release control requests to /api/slow.
	started, release chan struct{}
	// idled receives a value when the server has finished with a request, which is
	// slightly after the client has its answer.
	idled chan struct{}
}

func serveLimited(t *testing.T, limit int) *limited {
	t.Helper()
	l := &limited{t: t, started: make(chan struct{}, limit), release: make(chan struct{}), idled: make(chan struct{}, 100)}
	server, err := New(testOptions(
		Route{Method: "GET", Path: "/api/slow", Access: Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			l.started <- struct{}{}
			<-l.release
			ok(w, r)
		})},
		Route{Method: "POST", Path: "/api/x", Access: Public, Handler: http.HandlerFunc(ok)},
	))
	if err != nil {
		t.Fatal(err)
	}
	server.connections = limit
	server.http.ReadHeaderTimeout = 500 * time.Millisecond
	server.http.ConnState = func(conn net.Conn, state http.ConnState) {
		trackIdle(conn, state)
		if state == http.StateIdle {
			l.idled <- struct{}{}
		}
	}
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l.address = listener.Addr().String()
	ctx, stop := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- server.Serve(ctx, listener) }()
	t.Cleanup(func() {
		stop()
		if err := <-served; err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return l
}

type testConn struct {
	net.Conn
	t      *testing.T
	reader *bufio.Reader
}

func (l *limited) dial() *testConn {
	l.t.Helper()
	conn, err := new(net.Dialer).DialContext(l.t.Context(), "tcp", l.address)
	if err != nil {
		l.t.Fatal(err)
	}
	l.t.Cleanup(func() { _ = conn.Close() })
	return &testConn{conn, l.t, bufio.NewReader(conn)}
}

func (c *testConn) send(text string) {
	c.t.Helper()
	if _, err := io.WriteString(c, text); err != nil {
		c.t.Fatal(err)
	}
}

func (c *testConn) get(path string) {
	c.t.Helper()
	c.send("GET " + path + " HTTP/1.1\r\nHost: x\r\n\r\n")
}

func (c *testConn) wantStatus(status int) {
	c.t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
	response, err := http.ReadResponse(c.reader, nil)
	if err != nil {
		c.t.Fatalf("no answer: %v", err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	if response.StatusCode != status {
		c.t.Errorf("status = %d, want %d", response.StatusCode, status)
	}
}

// ask leaves the connection idle.
func (l *limited) ask(conn *testConn) {
	l.t.Helper()
	conn.get("/healthz")
	conn.wantStatus(http.StatusOK)
	<-l.idled
}

func (c *testConn) wantClosed() {
	c.t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
	if _, err := c.reader.ReadByte(); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		c.t.Errorf("the connection is still open: %v", err)
	}
}

func TestIdleConnectionsMakeRoom(t *testing.T) {
	t.Parallel()
	l := serveLimited(t, 3)

	busy := l.dial()
	busy.get("/api/slow")
	<-l.started
	oldest := l.dial()
	l.ask(oldest)
	// Too little to start the time limit of a request.
	oldest.send("G")
	newer := l.dial()
	l.ask(newer)

	client := l.dial()
	l.ask(client)
	oldest.wantClosed()
	l.ask(newer)

	// The one that has just been used is not the next to go.
	another := l.dial()
	l.ask(another)
	client.wantClosed()

	close(l.release)
	busy.wantStatus(http.StatusOK)
}

func TestSilentConnectionsMakeRoom(t *testing.T) {
	t.Parallel()
	l := serveLimited(t, 2)
	silent := l.dial()
	l.dial()
	client := l.dial()
	client.get("/healthz")
	client.wantStatus(http.StatusOK)
	silent.wantClosed()
}

func TestConnectionsWaitWhileAllAreBusy(t *testing.T) {
	t.Parallel()
	l := serveLimited(t, 2)
	var busy []*testConn
	for range 2 {
		conn := l.dial()
		conn.get("/api/slow")
		<-l.started
		busy = append(busy, conn)
	}
	waiting := l.dial()
	waiting.get("/healthz")
	_ = waiting.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if _, err := waiting.reader.Peek(1); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("served beyond the limit: %v", err)
	}
	close(l.release)
	for _, conn := range busy {
		conn.wantStatus(http.StatusOK)
	}
	waiting.wantStatus(http.StatusOK)
}

// A started request keeps its place, but not for long.
func TestUnfinishedHeadersLoseTheirPlace(t *testing.T) {
	t.Parallel()
	l := serveLimited(t, 2)
	first := l.dial()
	first.send("GET /healthz HT")
	kept := l.dial()
	kept.get("/healthz")
	kept.wantStatus(http.StatusOK)
	kept.send("GET /healthz HT")
	client := l.dial()
	client.get("/healthz")
	client.wantStatus(http.StatusOK)
}

func TestShutdownWhileAConnectionWaits(t *testing.T) {
	t.Parallel()
	l := serveLimited(t, 1)
	busy := l.dial()
	busy.get("/api/slow")
	<-l.started
	l.dial().get("/healthz")
	time.Sleep(50 * time.Millisecond)
	// The cleanup of serveLimited checks the shutdown.
	time.AfterFunc(100*time.Millisecond, func() { close(l.release) })
}

// net/http needs CloseWrite to let the client read a refusal before the reset.
func TestRefusedBodiesGetAnAnswer(t *testing.T) {
	t.Parallel()
	l := serveLimited(t, 2)
	conn := l.dial()
	body := strings.Repeat("x", 1<<20)
	go func() {
		_, _ = io.WriteString(conn, "POST /api/x HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 1048576\r\n\r\n"+body)
	}()
	conn.wantStatus(http.StatusRequestEntityTooLarge)

	server, client := net.Pipe()
	defer func() { _, _ = server.Close(), client.Close() }()
	if err := (&limitedConn{Conn: server}).CloseWrite(); err != nil {
		t.Errorf("without support: %v", err)
	}
	recorder := &closeWriteRecorder{Conn: server}
	if err := (&limitedConn{Conn: recorder}).CloseWrite(); err != nil || !recorder.called {
		t.Errorf("not forwarded: %v", err)
	}
}

type closeWriteRecorder struct {
	net.Conn
	called bool
}

func (c *closeWriteRecorder) CloseWrite() error { c.called = true; return nil }

func TestOnlyIdleConnectionsAreChosen(t *testing.T) {
	l := limitConnections(nil, 1).(*limitedListener)
	client, accepted := net.Pipe()
	defer func() { _, _ = client.Close(), accepted.Close() }()
	conn, _ := l.admit(accepted)
	if conn == nil {
		t.Fatal("refused with room")
	}
	receive := func(text string) {
		t.Helper()
		go func() { _, _ = io.WriteString(client, text) }()
		if _, err := io.ReadFull(conn, make([]byte, len(text))); err != nil {
			t.Fatal(err)
		}
	}
	idle := func() bool { return conn.place != nil }

	receive("GET")
	if !idle() {
		t.Error("busy before the time limit of a request starts")
	}
	receive(" /")
	if _, chosen := l.admit(nil); idle() || chosen != nil {
		t.Error("chosen while a header arrives")
	}
	trackIdle(conn, http.StateIdle)
	if !idle() {
		t.Error("busy after the request")
	}
	trackIdle(conn, http.StateActive)
	if _, chosen := l.admit(nil); idle() || chosen != nil {
		t.Error("chosen during a request")
	}
	_ = conn.Close()
	_ = conn.Close()
	trackIdle(conn, http.StateIdle)
	if l.open != 0 || l.idle.Len() != 0 {
		t.Errorf("after closing twice: %d open, %d idle", l.open, l.idle.Len())
	}
}
