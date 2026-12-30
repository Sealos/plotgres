package server

import (
	"errors"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"
)

// responseWriter records what was sent and gives each write its own deadline.
// A deadline for the whole response would cut long streams; this one only
// drops clients that stop reading. FinishBy adds the other one where it is wanted.
type responseWriter struct {
	http.ResponseWriter
	status int
	// head is set for HEAD requests, whose body net/http discards.
	head    bool
	bytes   int64
	timeout time.Duration
	// until is when all of the response ends, or nil.
	until atomic.Pointer[time.Time]
}

func (w *responseWriter) WriteHeader(status int) {
	// 1xx responses are followed by the real one.
	if w.status == 0 && status >= http.StatusOK {
		w.status = status
	}
	w.extendDeadline() // Middleware of an application can send it at once.
	w.ResponseWriter.WriteHeader(status)
	w.pause()
}

func (w *responseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	w.extendDeadline()
	n, err := w.ResponseWriter.Write(p)
	w.pause()
	if !w.head {
		w.bytes += int64(n)
	}
	return n, err
}

// FlushError is what http.ResponseController calls.
func (w *responseWriter) FlushError() error {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	w.extendDeadline()
	err := http.NewResponseController(w.ResponseWriter).Flush()
	w.pause()
	if errors.Is(err, http.ErrNotSupported) {
		return nil // Middleware of an application holds the answer back, and passes it on at the end.
	}
	return err
}

func (w *responseWriter) extendDeadline() {
	deadline := time.Now().Add(w.timeout)
	if until := w.until.Load(); until != nil && until.Before(deadline) {
		deadline = *until
	}
	// Test recorders do not support deadlines.
	_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(deadline)
}

// pause is for the time until the next write, which can be long while a query runs. HTTP/1 looks at a deadline only when it
// writes, but HTTP/2 ends the answer at it.
func (w *responseWriter) pause() {
	if w.until.Load() == nil {
		_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(time.Time{})
	}
}

// FinishBy is what the function of this name calls.
func (w *responseWriter) FinishBy(at time.Time) {
	w.until.Store(&at)
	w.extendDeadline()
}

// FinishBy gives the whole rest of a response a deadline. After it, nothing more can be written,
// however fast the client was until then. It is for responses that keep something from others.
func FinishBy(w http.ResponseWriter, at time.Time) {
	for {
		switch current := w.(type) {
		case interface{ FinishBy(at time.Time) }:
			current.FinishBy(at)
			return
		case interface{ Unwrap() http.ResponseWriter }:
			w = current.Unwrap()
		default:
			return
		}
	}
}

// complete reports whether everything the handler announced was written. Without
// a length only the end of the handler tells.
func (w *responseWriter) complete() bool {
	return w.head && w.status != 0 || w.Header().Get("Content-Length") == strconv.FormatInt(w.bytes, 10)
}

// Unwrap lets http.ResponseController reach the connection.
func (w *responseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
