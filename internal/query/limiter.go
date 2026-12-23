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
	// LimitPrincipalConnection is what one principal can have of a connection.
	LimitPrincipalConnection Limit = "principal_connection"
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

// claim is what an execution asks for.
type claim struct {
	principal string // empty if nobody in particular asks
	demands   []demand
	// background waits until nobody else could use the slot.
	background bool
}

type waiter struct {
	claim
	// othersSince is when something else than the queries of the same principal began to
	// hold it back. It is zero while only those do.
	othersSince time.Time
	admitted    chan struct{}
}

// patience is how long an execution waits for a slot.
type patience struct {
	// others is for slots that others hold, own for those of the same principal. Nobody
	// else is in the way then, so there is no reason to give up soon.
	others, own time.Duration
	// most is how many executions of one principal can wait.
	most int
}

func newLimiter() *limiter { return &limiter{used: make(map[limitKey]int)} }

// acquire waits for a slot. Every successful call must be followed by one call of
// release. Everyone who waits goes before background work.
func (l *limiter) acquire(ctx context.Context, p patience, c claim) (release func(), err error) {
	release = func() { l.release(c.demands) }
	started := time.Now()
	l.mu.Lock()
	limit, full := l.blocking(c.demands)
	if !full {
		l.take(c.demands)
		l.mu.Unlock()
		return release, nil
	}
	if c.principal != "" && l.waitingFor(c.principal) >= p.most {
		l.mu.Unlock()
		return nil, &BusyError{Limit: limit}
	}
	w := &waiter{claim: c, admitted: make(chan struct{})}
	l.waiting = append(l.waiting, w)
	l.noteOthers()
	l.mu.Unlock()

	timer := time.NewTimer(p.others)
	defer timer.Stop()
	for {
		select {
		case <-w.admitted:
			return release, nil
		case <-ctx.Done():
			err = context.Cause(ctx)
		case <-timer.C:
		}

		l.mu.Lock()
		index := slices.Index(l.waiting, w)
		if index < 0 { // Admitted at the last moment.
			if err != nil {
				l.giveBack(c.demands)
				release = nil
			}
			l.mu.Unlock()
			return release, err
		}
		if err == nil {
			left := p.own - time.Since(started)
			if w.othersSince.IsZero() {
				// Others can come in the way later.
				left = min(left, p.others)
			} else {
				left = min(left, p.others-time.Since(w.othersSince))
			}
			if left > 0 {
				l.mu.Unlock()
				timer.Reset(left)
				continue
			}
			limit, _ := l.blocking(c.demands)
			err = &BusyError{Limit: limit}
		}
		l.waiting = slices.Delete(l.waiting, index, index+1)
		l.mu.Unlock()
		return nil, err
	}
}

func (l *limiter) waitingFor(principal string) (count int) {
	for _, w := range l.waiting {
		if w.principal == principal {
			count++
		}
	}
	return count
}

// noteOthers updates othersSince of everyone who waits, after anything changed.
func (l *limiter) noteOthers() {
	for _, w := range l.waiting {
		switch {
		case !w.background && l.isOwn(w.demands):
			w.othersSince = time.Time{}
		case w.othersSince.IsZero():
			w.othersSince = time.Now()
		}
	}
}

// isOwn reports whether only the queries of the same principal are in the way.
func (l *limiter) isOwn(demands []demand) bool {
	limit, _ := l.blocking(demands)
	if limit != LimitConnection {
		return limit == LimitPrincipal || limit == LimitPrincipalConnection
	}
	own, all := 0, 0
	for _, d := range demands {
		if d.limit == LimitPrincipalConnection {
			own = l.used[d.limitKey]
		} else if d.limit == LimitConnection {
			all = l.used[d.limitKey]
		}
	}
	return own >= all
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
	l.noteOthers()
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
	l.noteOthers()
}
