package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/server"
)

// ownClient is for tests in place of http.DefaultClient: each httptest.Server that closes also ends the idle connections of that
// one, and with it sometimes a request of another test that runs beside it.
var ownClient = &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone()}

func TestInvalidConfigurationStopsStartup(t *testing.T) {
	err := run(t.Context(), nil, func(string) string { return "" }, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "PLOTGRES_DATABASE_URL is required") {
		t.Errorf("error = %v", err)
	}
}

func TestUnknownCommandShowsUsage(t *testing.T) {
	err := run(t.Context(), []string{"migrate"}, func(string) string { return "" }, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "usage:") {
		t.Errorf("error = %v", err)
	}
}

func TestVersionNeedsNoConfiguration(t *testing.T) {
	var output strings.Builder
	if err := run(t.Context(), []string{"version"}, func(string) string { return "" }, &output, io.Discard); err != nil {
		t.Fatal(err)
	}
	if output.String() != "development\n" {
		t.Errorf("output = %q", output.String())
	}
}

func TestHealthcheck(t *testing.T) {
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/healthz" {
			t.Errorf("request = %s %s, want GET /healthz", r.Method, r.URL.Path)
		}
		w.WriteHeader(status)
	}))
	address := strings.TrimPrefix(server.URL, "http://")
	check := func() error {
		return run(t.Context(), []string{"healthcheck"}, func(name string) string {
			return map[string]string{"PLOTGRES_LISTEN_ADDRESS": address}[name]
		}, io.Discard, io.Discard)
	}

	if err := check(); err != nil {
		t.Errorf("healthy server: %v", err)
	}
	status = http.StatusInternalServerError
	if err := check(); err == nil {
		t.Error("no error from a failing server")
	}
	server.Close()
	if err := check(); err == nil {
		t.Error("no error without a server")
	}
}

func TestLocalAddress(t *testing.T) {
	tests := map[string]string{
		":8080":          "127.0.0.1:8080",
		"0.0.0.0:8080":   "127.0.0.1:8080",
		"[::]:8080":      "[::1]:8080",
		"10.0.0.5:8080":  "10.0.0.5:8080",
		"localhost:8080": "localhost:8080",
	}
	for listen, want := range tests {
		if got := localAddress(listen); got != want {
			t.Errorf("localAddress(%q) = %q, want %q", listen, got, want)
		}
	}
}

// Requests still run while the server stops, so what ends them has to work until then.
func TestWhatEndsRequestsOutlivesThem(t *testing.T) {
	started, finish := make(chan struct{}), make(chan struct{})
	srv, err := server.New(server.Options{Logger: slog.New(slog.DiscardHandler), Routes: []server.Route{{
		Method: http.MethodGet, Path: "/api/slow", Access: server.Public, Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			close(started)
			<-finish
		}),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	background, stopped, stoppedFirst := make(chan context.Context, 1), make(chan error, 1), make(chan bool, 1)
	go func() {
		stopped <- serveWhileStarting(ctx, srv, listener, func(context.Context) error { return nil }, func(stopping, drained context.Context) {
			background <- drained
			<-stopping.Done()
			stoppedFirst <- drained.Err() == nil
		}, func() {})
	}()
	answered := make(chan error, 1)
	go func() {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+listener.Addr().String()+"/api/slow", nil)
		if err == nil {
			var response *http.Response
			if response, err = ownClient.Do(r); err == nil {
				err = response.Body.Close()
			}
		}
		answered <- err
	}()
	<-started
	working := <-background
	stop()
	if !<-stoppedFirst || working.Err() != nil {
		t.Error("what ends requests stopped before the request")
	}
	close(finish)
	if err := <-answered; err != nil {
		t.Error(err)
	}
	if err := <-stopped; err != nil {
		t.Error(err)
	}
	<-working.Done()
}

func TestStoppingWaitsForTheBackground(t *testing.T) {
	srv, err := server.New(server.Options{Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	closed, finished := make(chan struct{}), false
	err = serveWhileStarting(ctx, srv, listener, func(context.Context) error { return nil }, func(_, drained context.Context) {
		stop()
		<-drained.Done()
		select {
		case <-closed: // A slow job does not keep the queries of people open.
		case <-time.After(20 * time.Second):
			t.Error("the queries of people are still open")
		}
		time.Sleep(100 * time.Millisecond) // Such as giving back the jobs in progress.
		finished = true
	}, func() { close(closed) })
	if err != nil || !finished {
		t.Errorf("finished = %t, error = %v", finished, err)
	}
}

// Only a Node process can use it, so nobody else learns that it is there, and nothing starts without a pipe.
func TestInNodeNeedsAPipe(t *testing.T) {
	t.Parallel()
	if about, err := os.Stdin.Stat(); err != nil || about.Mode()&os.ModeCharDevice == 0 {
		t.Skip("the standard input of the tests is not /dev/null")
	}
	err := run(t.Context(), []string{inNode}, func(string) string { return "" }, io.Discard, io.Discard)
	if err == nil || err.Error() != usage {
		t.Errorf("the error is %v", err)
	}
	if strings.Contains(usage, inNode) {
		t.Error("it is in the usage")
	}
}
