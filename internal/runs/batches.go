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
	// batchDelay is how long a row can wait for others.
	batchDelay = 50 * time.Millisecond
	// partingTime is how long a write can still take when its query has ended.
	partingTime = time.Second
)

// batches sends output in pieces that are large enough to be efficient, but
// never keeps a row for long while the database looks for the next one.
type batches struct {
	w          http.ResponseWriter
	controller *http.ResponseController
	ended      atomic.Bool

	mu      sync.Mutex
	pending []byte
	sent    bool        // something was sent
	timer   *time.Timer // nil unless it is going to flush
	err     error
}

func newBatches(w http.ResponseWriter) *batches {
	return &batches{w: w, controller: http.NewResponseController(w)}
}

// watch makes writes give up soon after ctx ends. Otherwise a client that stopped
// reading would keep the slot of the query.
func (b *batches) watch(ctx context.Context) {
	context.AfterFunc(ctx, func() {
		if !b.ended.Load() {
			_ = b.controller.SetWriteDeadline(time.Now().Add(partingTime))
		}
	})
}

// add appends to the output. The first call with now sends it at once.
func (b *batches) add(now bool, appendTo func([]byte) []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return b.err
	}
	b.pending = appendTo(b.pending)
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
	if b.err != nil || len(b.pending) == 0 {
		return
	}
	b.sent = true
	if _, b.err = b.w.Write(b.pending); b.err == nil {
		b.err = b.controller.Flush()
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
