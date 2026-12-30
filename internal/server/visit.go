package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// Visit is one request on an http.Server of somebody else. Plotgres works on it in a goroutine of its own, and the one of the
// application only passes on what is written. So a time limit counts, and Plotgres can end, whatever the application puts around
// it: many writers of middleware hide the deadlines of the connection. Where those can be reached, they are set too, because only
// they free the goroutine of the application and the connection.
type Visit struct {
	to         http.ResponseWriter
	controller *http.ResponseController
	request    *http.Request
	bodyTime   time.Duration

	header      http.Header // What Plotgres works with. That of to belongs to the other goroutine.
	isCommitted bool        // Whether the status is on its way.
	// bodyEnded is whether all of the body was read. Until then, HTTP/1 waits for the rest before it sends an answer.
	bodyEnded atomic.Bool
	writes    chan func()
	// isBroken is whether something is missing in the answer. Nobody may take it for all of it.
	isBroken atomic.Bool

	read, write limit

	mu     sync.Mutex
	isCut  bool
	isOver bool // The application has its writer back.
	// hasDeadlines is whether those of the connection can be reached.
	hasDeadlines bool
}

// Visit begins one. Until Serve or Refuse, it only keeps the limits of the application from ending the request.
func (s *Server) Visit(w http.ResponseWriter, r *http.Request) *Visit {
	v := &Visit{to: w, controller: http.NewResponseController(w), request: r, bodyTime: s.http.ReadTimeout, writes: make(chan func())}
	v.read.init()
	v.write.init()
	v.bodyEnded.Store(r.ContentLength == 0 || r.Body == nil || r.Body == http.NoBody) // The length is -1 if it is not known.
	// Every write gets a limit of its own. One for the whole answer would cut long queries, and HTTP/2 does not take another one
	// once it is over.
	v.hasDeadlines = v.controller.SetWriteDeadline(time.Time{}) == nil
	v.limitBody()
	return v
}

// limitBody begins the time for the body. Without a body, a deadline would end the request: net/http removes it at the end of one.
func (v *Visit) limitBody() {
	if !v.bodyEnded.Load() {
		_ = v.SetReadDeadline(time.Now().Add(v.bodyTime))
	}
}

// Refuse answers without Plotgres.
func (v *Visit) Refuse(status int, code, message string) {
	defer v.leave()
	h := v.to.Header()
	if !v.bodyEnded.Load() {
		// Nobody reads the rest, and nobody waits for it.
		if v.request.ProtoMajor == 1 {
			h.Set("Connection", "close")
		}
		_ = v.controller.SetReadDeadline(time.Now())
	}
	_ = v.controller.SetWriteDeadline(time.Now().Add(writeTimeout))
	h.Set("Cache-Control", "no-store")
	if v.request.Header.Get("Sec-Fetch-Dest") == "document" {
		h.Set("Content-Type", "text/plain; charset=utf-8")
		v.to.WriteHeader(status)
		_, _ = io.WriteString(v.to, message+"\n")
		return
	}
	h.Set("Content-Type", "application/json")
	v.to.WriteHeader(status)
	_ = json.NewEncoder(v.to).Encode(map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// Serve lets handler answer r, which is the request with another context. ended is called when handler has ended, which can be
// long before Serve returns: that waits for the connection, if it can do nothing else.
func (v *Visit) Serve(r *http.Request, handler http.Handler, ended func()) {
	v.header = v.to.Header().Clone()
	if v.header == nil {
		v.header = http.Header{}
	}
	v.limitBody() // Whoever waited for the start has all of the time.
	r = r.WithContext(r.Context())
	if !v.bodyEnded.Load() {
		r.Body = &visitBody{visit: v, from: r.Body, arrived: make(chan arrived, 1)}
	}
	over := make(chan any, 1)
	go func() {
		var reason any
		defer func() {
			if caught := recover(); caught != nil {
				reason = caught
			}
			over <- reason
			ended()
		}()
		handler.ServeHTTP(v, r)
	}()
	defer v.leave()
	for {
		select {
		case write := <-v.writes:
			write()
		case reason := <-over:
			if reason == nil && v.isBroken.Load() {
				reason = http.ErrAbortHandler
			}
			if reason != nil {
				// The server cuts off what was sent only in part. Some frameworks catch this panic, and would end the answer
				// as if it were whole. After this, they cannot.
				_ = v.controller.SetWriteDeadline(time.Unix(1, 0))
				panic(reason)
			}
			return
		}
	}
}

// Cut ends all waiting for the client, from now on.
func (v *Visit) Cut() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.isCut = true
	_ = v.setDeadline(&v.read, v.controller.SetReadDeadline, time.Now())
	_ = v.setDeadline(&v.write, v.controller.SetWriteDeadline, time.Now())
}

// leave gives the writer back. Frameworks use it again for other requests.
func (v *Visit) leave() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.isOver = true
}

// SetReadDeadline is what http.ResponseController calls.
func (v *Visit) SetReadDeadline(at time.Time) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.setDeadline(&v.read, v.controller.SetReadDeadline, at)
}

// SetWriteDeadline is what http.ResponseController calls.
func (v *Visit) SetWriteDeadline(at time.Time) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.setDeadline(&v.write, v.controller.SetWriteDeadline, at)
}

// setDeadline needs the mutex.
func (v *Visit) setDeadline(own *limit, ofConnection func(time.Time) error, at time.Time) error {
	if v.isOver {
		return nil
	}
	if v.isCut {
		at = time.Now()
	}
	own.set(at)
	if v.hasDeadlines {
		return ofConnection(at)
	}
	return nil
}

// Header implements http.ResponseWriter.
func (v *Visit) Header() http.Header { return v.header }

// WriteHeader implements http.ResponseWriter.
func (v *Visit) WriteHeader(status int) {
	if status >= http.StatusOK { // Nothing here sends any other.
		_ = v.pass(status, func() error { return nil })
	}
}

func (v *Visit) Write(p []byte) (n int, err error) {
	// If this does not wait for the end of the write, p already has something else then.
	content := slices.Clone(p)
	written := make(chan int, 1)
	if err := v.pass(http.StatusOK, func() error {
		n, err := v.to.Write(content)
		written <- n
		return err
	}); err != nil {
		return 0, err
	}
	return <-written, nil
}

// FlushError is what http.ResponseController calls.
func (v *Visit) FlushError() error { return v.pass(http.StatusOK, v.controller.Flush) }

// pass lets the goroutine of the application do something with its writer, after it has sent the status and the headers. It
// waits until that is done, or the time for it is over.
func (v *Visit) pass(status int, f func() error) error {
	if v.isBroken.Load() {
		return os.ErrDeadlineExceeded
	}
	var header http.Header
	if !v.isCommitted {
		v.isCommitted, header = true, v.header.Clone()
	}
	done := make(chan error, 1)
	tooLate := v.write.over()
	select {
	case <-tooLate:
		v.isBroken.Store(true)
		return os.ErrDeadlineExceeded
	default:
	}
	write := func() {
		if header != nil {
			v.commit(status, header)
		}
		done <- f()
	}
	select {
	case v.writes <- write:
	case <-tooLate:
		v.isBroken.Store(true)
		return os.ErrDeadlineExceeded
	}
	select {
	case err := <-done:
		if err != nil && !errors.Is(err, http.ErrNotSupported) {
			v.isBroken.Store(true)
		}
		return err
	case <-tooLate:
		v.isBroken.Store(true)
		return os.ErrDeadlineExceeded
	}
}

func (v *Visit) commit(status int, header http.Header) {
	if !v.bodyEnded.Load() && !v.hasDeadlines && v.request.ProtoMajor == 1 {
		header.Set("Connection", "close") // Otherwise net/http would wait for the rest of the body, without a limit.
	}
	h := v.to.Header()
	clear(h)
	maps.Copy(h, header)
	v.to.WriteHeader(status)
}

// visitBody gives up on time, also if the read below it does not.
type visitBody struct {
	visit *Visit
	from  io.ReadCloser

	isReading bool
	arrived   chan arrived
	rest      []byte
	err       error
}

type arrived struct {
	content []byte
	err     error
}

func (b *visitBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if len(b.rest) == 0 && b.err == nil {
		tooLate := b.visit.read.over()
		select {
		case <-tooLate:
			return 0, os.ErrDeadlineExceeded
		default:
		}
		if !b.isReading {
			b.isReading = true
			go b.readOnce(min(len(p), 32<<10))
		}
		select {
		case a := <-b.arrived:
			b.isReading, b.rest, b.err = false, a.content, a.err
			if errors.Is(b.err, io.EOF) {
				b.visit.bodyEnded.Store(true)
			}
		case <-tooLate:
			return 0, os.ErrDeadlineExceeded
		case <-b.visit.request.Context().Done():
			return 0, b.visit.request.Context().Err()
		}
	}
	n := copy(p, b.rest)
	b.rest = b.rest[n:]
	if len(b.rest) == 0 {
		return n, b.err
	}
	return n, nil
}

// readOnce can outlast the request, if the connection has no deadline: until the client sends something or goes away.
func (b *visitBody) readOnce(size int) {
	content := make([]byte, size)
	n, err := 0, error(nil)
	defer func() {
		if reason := recover(); reason != nil { // Of a body that middleware made.
			n, err = 0, fmt.Errorf("reading the body panicked: %v", reason)
		}
		b.arrived <- arrived{content[:n], err}
	}()
	n, err = b.from.Read(content)
}

// Close leaves the body to net/http, which closes it after the request.
func (b *visitBody) Close() error { return nil }

// limit is a deadline that can move while somebody waits for it.
type limit struct {
	mu    sync.Mutex
	timer *time.Timer
	ended chan struct{}
}

func (l *limit) init() { l.ended = make(chan struct{}) }

// over returns a channel that is closed at the deadline. A later one does not bring back what is closed.
func (l *limit) over() <-chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.ended
}

// set moves the deadline. The zero time is none.
func (l *limit) set(at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.timer != nil && !l.timer.Stop() {
		<-l.ended // Its function runs, or has.
	}
	l.timer = nil
	select {
	case <-l.ended:
		l.ended = make(chan struct{})
	default:
	}
	if at.IsZero() {
		return
	}
	ended := l.ended
	if left := time.Until(at); left > 0 {
		l.timer = time.AfterFunc(left, func() { close(ended) })
		return
	}
	close(ended)
}
