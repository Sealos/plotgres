package store

import (
	"context"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type contextKey int

const (
	visitorKey contextKey = iota
	placeKey
)

// ForVisitor marks what is done for someone with a public link. All of it together uses at most
// half of the connections to the metadata database, and waits for each other. So the people who
// are signed in never wait behind strangers.
func ForVisitor(ctx context.Context) context.Context {
	return context.WithValue(ctx, visitorKey, true)
}

// ForEverybody takes the mark away, for work that a visitor started and others wait for too.
func ForEverybody(ctx context.Context) context.Context {
	return context.WithValue(ctx, visitorKey, false)
}

// visitorShare keeps the visitors to their part of the pool. The pool calls it for every
// connection that it gives away and gets back, so nothing that uses the pool can forget it.
type visitorShare struct {
	places chan struct{}

	mu   sync.Mutex
	held map[*pgx.Conn]bool // those that visitors have
}

func newVisitorShare(connections int32) *visitorShare {
	return &visitorShare{places: make(chan struct{}, max(1, connections/2)), held: map[*pgx.Conn]bool{}}
}

// TraceAcquireStart implements pgxpool.AcquireTracer. The pool goes on with the context that this
// returns, so when the request ended meanwhile, it gives no connection.
func (s *visitorShare) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	if ctx.Value(visitorKey) != true {
		return ctx
	}
	select {
	case s.places <- struct{}{}:
		return context.WithValue(ctx, placeKey, true)
	case <-ctx.Done():
		return ctx
	}
}

// TraceAcquireEnd implements pgxpool.AcquireTracer.
func (s *visitorShare) TraceAcquireEnd(ctx context.Context, _ *pgxpool.Pool, data pgxpool.TraceAcquireEndData) {
	if ctx.Value(placeKey) == nil {
		return
	}
	if data.Err != nil || data.Conn == nil {
		<-s.places
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.held[data.Conn] = true
}

// TraceRelease implements pgxpool.ReleaseTracer.
func (s *visitorShare) TraceRelease(_ *pgxpool.Pool, data pgxpool.TraceReleaseData) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.held[data.Conn] {
		delete(s.held, data.Conn)
		<-s.places
	}
}

// TraceQueryStart implements pgx.QueryTracer, which pgx needs to take this for a tracer.
func (*visitorShare) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

// TraceQueryEnd implements pgx.QueryTracer.
func (*visitorShare) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
