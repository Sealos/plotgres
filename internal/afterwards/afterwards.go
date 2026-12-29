// Package afterwards counts what goes on after the answer to the request that caused it, such as an email. A process
// that runs all the time needs nobody to count. But some hosts stop a process between two requests, and it has to tell
// them when it is done.
package afterwards

import (
	"context"
	"sync"
	"time"
)

// Work is the work that goes on. The zero value is ready to use.
type Work struct {
	mu sync.Mutex
	// going has a channel for each piece of work, which is closed at its end.
	going map[chan struct{}]struct{}
	// moved is closed at the next step, or nil if nobody waits for one.
	moved chan struct{}
}

// Begin counts a piece of work until end is called. Only the first call of end counts.
func (w *Work) Begin() (end func()) {
	ended := make(chan struct{})
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.going == nil {
		w.going = map[chan struct{}]struct{}{}
	}
	w.going[ended] = struct{}{}
	return sync.OnceFunc(func() {
		w.mu.Lock()
		delete(w.going, ended)
		w.mu.Unlock()
		close(ended)
		w.Moved()
	})
}

// Moved says that work which goes on made a step, such as one of many messages.
func (w *Work) Moved() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.moved != nil {
		close(w.moved)
		w.moved = nil
	}
}

// WaitForPresent returns when everything has ended that goes on now, or when ctx ends. What begins later does not count.
func (w *Work) WaitForPresent(ctx context.Context) {
	w.mu.Lock()
	present := make([]chan struct{}, 0, len(w.going))
	for ended := range w.going {
		present = append(present, ended)
	}
	w.mu.Unlock()
	for _, ended := range present {
		select {
		case <-ended:
		case <-ctx.Done():
			return
		}
	}
}

// Wait returns when nothing goes on, when ctx ends, or when nothing has made a step for as long as patience.
func (w *Work) Wait(ctx context.Context, patience time.Duration) {
	for {
		w.mu.Lock()
		if len(w.going) == 0 {
			w.mu.Unlock()
			return
		}
		if w.moved == nil {
			w.moved = make(chan struct{})
		}
		moved := w.moved
		w.mu.Unlock()
		timer := time.NewTimer(patience)
		select {
		case <-moved:
			timer.Stop()
		case <-timer.C:
			return
		case <-ctx.Done():
			timer.Stop()
			return
		}
	}
}
