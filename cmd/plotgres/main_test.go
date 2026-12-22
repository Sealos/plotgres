package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/server"
)

func TestInvalidConfigurationStopsStartup(t *testing.T) {
	err := run(t.Context(), nil, func(string) string { return "" }, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL is required") {
		t.Errorf("error = %v", err)
	}
}

func TestUnknownCommandShowsUsage(t *testing.T) {
	err := run(t.Context(), []string{"migrate"}, func(string) string { return "" }, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "usage:") {
		t.Errorf("error = %v", err)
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
		}, io.Discard)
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
	finished := false
	err = serveWhileStarting(ctx, srv, listener, func(context.Context) error { return nil }, func(ctx context.Context) {
		stop()
		<-ctx.Done()
		time.Sleep(100 * time.Millisecond) // Such as giving back the jobs in progress.
		finished = true
	})
	if err != nil || !finished {
		t.Errorf("finished = %t, error = %v", finished, err)
	}
}
