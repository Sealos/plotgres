package app

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/server"
)

// ownClient is for tests in place of http.DefaultClient: each httptest.Server that closes also ends the idle connections of that
// one, and with it sometimes a request of another test that runs beside it.
var ownClient = &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone()}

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
