// Package afterwards counts what goes on after the answer to the request that caused it, such as an email. A process
// that runs all the time needs nobody to count. But some hosts stop a process between two requests, and it has to tell
// them when it is done.
package afterwards

import (
	"context"
	"sync"
)

// Work is the work that goes on. The zero value is ready to use. A sync.WaitGroup does not allow that something begins
// while somebody waits and nothing goes on.
type Work struct {
	mu    sync.Mutex
	count int
	ended chan struct{} // closed when count is 0 again, or nil
}

// Begin counts one more. Each needs one End.
func (w *Work) Begin() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.count++; w.ended == nil {
		w.ended = make(chan struct{})
	}
}

// End counts one less.
func (w *Work) End() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.count--; w.count == 0 {
		close(w.ended)
		w.ended = nil
	}
}

// Wait returns when nothing goes on, or when ctx ends.
func (w *Work) Wait(ctx context.Context) {
	w.mu.Lock()
	ended := w.ended
	w.mu.Unlock()
	if ended == nil {
		return
	}
	select {
	case <-ended:
	case <-ctx.Done():
	}
}
