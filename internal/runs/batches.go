package runs

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Sealos/plotgres/internal/guard"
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
	// signOfLife is how often a line is repeated. Proxies often give up after a minute
	// without any data.
	signOfLife = 15 * time.Second
)

// batches sends output in pieces that are large enough to be efficient, but
// never keeps a row for long while the database looks for the next one.
type batches struct {
	guard      *guard.Guard
	w          http.ResponseWriter
	controller *http.ResponseController
	ended      atomic.Bool // the query has ended
	// giving is held while watch uses the writer, which nobody may do after end. mu would not do: a write that waits holds it.
	giving sync.Mutex

	mu       sync.Mutex
	pending  []byte
	hasRow   bool        // whether add was called with now
	timer    *time.Timer // nil unless it is going to flush
	repeated []byte
	life     *time.Timer // sends what is repeated, nil until there is something
	err      error
}

func newBatches(w http.ResponseWriter) *batches {
	return &batches{w: w, controller: http.NewResponseController(w)}
}

// within lets a panic at a later time be one of the instance that ctx belongs to.
func (b *batches) within(ctx context.Context) *batches {
	b.guard = guard.Of(ctx)
	return b
}

// watch makes writes fail when the query should have ended but has not. Otherwise
// a client that stopped reading would keep the slot of the query.
func (b *batches) watch(ctx context.Context) {
	context.AfterFunc(ctx, b.guard.Wrap(func() {
		// ctx also ends when the query succeeds. Then ended is set long before this.
		time.Sleep(partingTime)
		// Repeated, because each write starts by extending the deadline.
		for b.giveUp() {
			time.Sleep(partingTime / 10)
		}
	}))
}

// giveUp ends a write that waits, and returns false once nobody writes any more.
func (b *batches) giveUp() bool {
	b.giving.Lock()
	defer b.giving.Unlock()
	if b.ended.Load() {
		return false
	}
	_ = b.controller.SetWriteDeadline(time.Now())
	return true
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
	case len(b.pending) >= batchSize, now && !b.hasRow:
		b.hasRow = b.hasRow || now
		b.flush()
	case b.timer == nil:
		b.timer = time.AfterFunc(batchDelay, b.guard.Wrap(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			if b.timer != nil {
				b.flush()
			}
		}))
	}
	return b.err
}

// repeat sends a line at once, and again every while until the end, or until it is called
// with another one.
func (b *batches) repeat(line []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.repeated = line
	b.sendRepeated()
}

// start sends the headers, if nothing did yet.
func (b *batches) start() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.ended.Load() && b.err == nil {
		b.err = b.controller.Flush()
	}
}

// sendRepeated needs the mutex.
func (b *batches) sendRepeated() {
	if b.ended.Load() || b.err != nil {
		return
	}
	b.pending = append(b.pending, b.repeated...)
	b.flush()
	if b.life != nil {
		b.life.Reset(signOfLife)
		return
	}
	b.life = time.AfterFunc(signOfLife, b.guard.Wrap(func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.sendRepeated()
	}))
}

// flush needs the mutex.
func (b *batches) flush() {
	b.stopTimer()
	if b.err == nil && len(b.pending) > 0 {
		if _, b.err = b.w.Write(b.pending); b.err == nil { //nolint:gosec // The type of the content is NDJSON or CSV, which no browser takes for a page.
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
	b.giving.Lock()
	b.ended.Store(true)
	b.giving.Unlock()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopTimer()
	if b.life != nil {
		b.life.Stop()
	}
}

// complete is whether everything could be sent, after finish.
func (b *batches) complete() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.err == nil
}

// finish sends the rest.
func (b *batches) finish() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.flush()
}
