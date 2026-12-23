package runs

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

const (
	batchSize = 32 << 10
	// pieceSize is how much of a long value is encoded at a time. Encoding can
	// make it six times as long.
	pieceSize = 8 << 10
	// batchDelay is how long a row can wait for others.
	batchDelay = 50 * time.Millisecond
	// partingTime is how long a query can still deliver after it was cancelled.
	partingTime = time.Second
)

// batches sends output in pieces that are large enough to be efficient, but
// never keeps a row for long while the database looks for the next one.
type batches struct {
	w          http.ResponseWriter
	controller *http.ResponseController
	ended      atomic.Bool // the query has ended

	mu      sync.Mutex
	pending []byte
	sent    bool        // something was sent
	timer   *time.Timer // nil unless it is going to flush
	err     error
}

func newBatches(w http.ResponseWriter) *batches {
	return &batches{w: w, controller: http.NewResponseController(w)}
}

// watch makes writes fail when the query should have ended but has not. Otherwise
// a client that stopped reading would keep the slot of the query.
func (b *batches) watch(ctx context.Context) {
	context.AfterFunc(ctx, func() {
		// ctx also ends when the query succeeds. Then ended is set long before this.
		time.Sleep(partingTime)
		for !b.ended.Load() {
			// Repeated, because each write starts by extending the deadline.
			_ = b.controller.SetWriteDeadline(time.Now())
			time.Sleep(partingTime / 10)
		}
	})
}

// spill sends what appendTo has so far if it is enough, and returns the rest.
type spill func([]byte) []byte

// add appends to the output. The first call with now sends it at once. appendTo
// calls spill between the pieces of long output.
func (b *batches) add(now bool, appendTo func([]byte, spill) []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return b.err
	}
	b.pending = appendTo(b.pending, func(pending []byte) []byte {
		if b.pending = pending; len(pending) >= batchSize {
			b.flush()
		}
		return b.pending
	})
	switch {
	case len(b.pending) >= batchSize, now && !b.sent:
		b.flush()
	case b.timer == nil:
		b.timer = time.AfterFunc(batchDelay, func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			if b.timer != nil {
				b.flush()
			}
		})
	}
	return b.err
}

// flush needs the mutex.
func (b *batches) flush() {
	b.stopTimer()
	if b.err == nil && len(b.pending) > 0 {
		b.sent = true
		if _, b.err = b.w.Write(b.pending); b.err == nil { //nolint:gosec // NDJSON or CSV, which no browser shows as a page.
			b.err = b.controller.Flush()
		}
	}
	b.pending = b.pending[:0]
}

func (b *batches) stopTimer() {
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
}

// end is called when the query has ended. The response belongs to the caller
// from then on, except for what finish still sends.
func (b *batches) end() {
	b.ended.Store(true)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopTimer()
}

// finish sends the rest.
func (b *batches) finish() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.flush()
}
