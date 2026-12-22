package query

import (
	"context"
	"slices"
	"sync"
	"time"
)

// Limit names a bound on concurrent executions.
type Limit string

// Limits.
const (
	LimitTotal      Limit = "total"
	LimitConnection Limit = "connection"
	LimitPrincipal  Limit = "principal"
	LimitDashboard  Limit = "dashboard"
	// LimitBackground is what background work may use of the slots of a connection,
	// and of all of them together.
	LimitBackground Limit = "background"
)

type limitKey struct {
	limit Limit
	id    string
}

// demand asks for one of max slots shared by everyone with the same key.
type demand struct {
	limitKey
	max int
}

// limiter admits an execution when it fits within all of its limits at once, so
// that one waiting for a busy connection does not hold a slot of its user.
type limiter struct {
	mu      sync.Mutex
	used    map[limitKey]int
	waiting []*waiter
}

type waiter struct {
	demands []demand
	// background waits until nobody else could use the slot.
	background bool
	admitted   chan struct{}
}

func newLimiter() *limiter { return &limiter{used: make(map[limitKey]int)} }

// acquire waits for a slot, at most for wait. Every successful call must be
// followed by one call of release. If background is true, everyone else who waits
// goes first.
func (l *limiter) acquire(ctx context.Context, wait time.Duration, demands []demand, background bool) (release func(), err error) {
	release = func() { l.release(demands) }
	l.mu.Lock()
	if _, full := l.blocking(demands); !full {
		l.take(demands)
		l.mu.Unlock()
		return release, nil
	}
	w := &waiter{demands, background, make(chan struct{})}
	l.waiting = append(l.waiting, w)
	l.mu.Unlock()

	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-w.admitted:
		return release, nil
	case <-ctx.Done():
		err = context.Cause(ctx)
	case <-timer.C:
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	index := slices.Index(l.waiting, w)
	if index < 0 { // Admitted at the last moment.
		if err == nil {
			return release, nil
		}
		l.giveBack(demands)
		return nil, err
	}
	l.waiting = slices.Delete(l.waiting, index, index+1)
	if err == nil {
		limit, _ := l.blocking(demands)
		err = &BusyError{Limit: limit}
	}
	return nil, err
}

func (l *limiter) release(demands []demand) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.giveBack(demands)
}

func (l *limiter) blocking(demands []demand) (Limit, bool) {
	for _, d := range demands {
		if l.used[d.limitKey] >= d.max {
			return d.limit, true
		}
	}
	return "", false
}

func (l *limiter) take(demands []demand) {
	for _, d := range demands {
		l.used[d.limitKey]++
	}
}

// giveBack also admits those that fit now, in order of arrival, and background work
// after everyone else.
func (l *limiter) giveBack(demands []demand) {
	for _, d := range demands {
		if l.used[d.limitKey]--; l.used[d.limitKey] == 0 {
			delete(l.used, d.limitKey)
		}
	}
	for _, background := range []bool{false, true} {
		l.waiting = slices.DeleteFunc(l.waiting, func(w *waiter) bool {
			if w.background != background {
				return false
			}
			if _, full := l.blocking(w.demands); full {
				return false
			}
			l.take(w.demands)
			close(w.admitted)
			return true
		})
	}
}
