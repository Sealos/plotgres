package query

import (
	"cmp"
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
	// LimitVisitors is the same for everyone with a public link.
	LimitVisitors Limit = "visitors"
	// LimitWaiting is how many requests of one principal can wait.
	LimitWaiting Limit = "waiting"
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
	mu   sync.Mutex
	used map[limitKey]int
	// own is the part of used that one principal has.
	own map[ownKey]int
	// waiting is in the order of the turns.
	waiting  []*waiter
	lastTurn uint64
	// joined counts the requests of each principal that wait without asking for a slot.
	joined map[string]int
}

type ownKey struct {
	limitKey
	principal string
}

// claim is what an execution asks for.
type claim struct {
	principal string // empty if nobody in particular asks
	demands   []demand
	// background waits until nobody else could use the slot.
	background bool
	// turn is the position in the queue: a lower one goes first. Zero is behind everyone.
	// Whoever had a slot can ask again with the same turn.
	turn uint64
}

type waiter struct {
	claim
	// othersSince is when something else than the queries of the same principal began to
	// hold it back. It is zero while only those do.
	othersSince time.Time
	// changed says that it was admitted, or that othersSince is new.
	changed chan struct{}
}

func (w *waiter) wake() {
	select {
	case w.changed <- struct{}{}:
	default: // It did not look at the last change yet.
	}
}

// patience is how long an execution waits for a slot.
type patience struct {
	// others is for slots that others hold, own for those of the same principal. Nobody
	// else is in the way then, so there is no reason to give up soon.
	others, own time.Duration
	// most is how many requests of one principal can wait.
	most int
}

func newLimiter() *limiter {
	return &limiter{used: map[limitKey]int{}, own: map[ownKey]int{}, joined: map[string]int{}}
}

// place is a slot that must be released once.
type place struct {
	limiter *limiter
	claim
}

func (p *place) release() {
	p.limiter.mu.Lock()
	defer p.limiter.mu.Unlock()
	p.limiter.giveBack(p.claim)
}

// acquire waits for a slot. Everyone who waits goes before background work. If it has to
// wait, it calls waiting, which can be nil, at once and whenever it changes whether only
// the principal's own queries are in the way.
func (l *limiter) acquire(ctx context.Context, p patience, c claim, waiting func(own bool)) (*place, error) {
	started := time.Now()
	l.mu.Lock()
	again := c.turn != 0
	if !again {
		l.lastTurn++
		c.turn = l.lastTurn
	}
	if _, full := l.blocking(c.demands); !full {
		l.take(c)
		l.noteOthers()
		l.mu.Unlock()
		return &place{l, c}, nil
	}
	if !again && c.principal != "" && l.waitingFor(c.principal) >= p.most {
		l.mu.Unlock()
		return nil, &BusyError{Limit: LimitWaiting}
	}
	w := &waiter{claim: c, changed: make(chan struct{}, 1)}
	index, _ := slices.BinarySearchFunc(l.waiting, c.turn, func(w *waiter, turn uint64) int { return cmp.Compare(w.turn, turn) })
	l.waiting = slices.Insert(l.waiting, index, w)
	l.noteOthers()

	timer := time.NewTimer(p.own)
	defer timer.Stop()
	var err error
	for told, toldOwn := false, false; ; l.mu.Lock() {
		index := slices.Index(l.waiting, w)
		if index < 0 { // Admitted, perhaps at the last moment.
			if err != nil {
				l.giveBack(c)
				l.mu.Unlock()
				return nil, err
			}
			l.mu.Unlock()
			return &place{l, c}, nil
		}
		own, left := w.othersSince.IsZero(), p.own-time.Since(started)
		if !own {
			left = min(left, p.others-time.Since(w.othersSince))
		}
		if err == nil && left <= 0 {
			limit, _ := l.blocking(c.demands)
			err = &BusyError{Limit: limit}
		}
		if err != nil {
			l.waiting = slices.Delete(l.waiting, index, index+1)
			l.mu.Unlock()
			return nil, err
		}
		l.mu.Unlock()

		if waiting != nil && (!told || own != toldOwn) {
			told, toldOwn = true, own
			waiting(own)
		}
		timer.Reset(left)
		select {
		case <-w.changed:
		case <-timer.C:
		case <-ctx.Done():
			err = context.Cause(ctx)
		}
	}
}

// join counts a request that waits for the slot or the rows of another one. If it is one
// too many, it returns false.
func (l *limiter) join(principal string, most int) (leave func(), ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.waitingFor(principal) >= most {
		return nil, false
	}
	l.joined[principal]++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		decrement(l.joined, principal)
	}, true
}

func (l *limiter) waitingFor(principal string) int {
	count := l.joined[principal]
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
		// Background work can come again later, so it never waits for long.
		own := !w.background && l.waitsForOwn(w.claim)
		if own == w.othersSince.IsZero() {
			continue
		}
		w.othersSince = time.Time{}
		if !own {
			w.othersSince = time.Now()
		}
		w.wake()
	}
}

// waitsForOwn reports whether one of the limits is reached by the queries of the same
// principal alone. Then nobody else can make room.
func (l *limiter) waitsForOwn(c claim) bool {
	return c.principal != "" && slices.ContainsFunc(c.demands, func(d demand) bool {
		used := l.used[d.limitKey]
		return used >= d.max && l.own[ownKey{d.limitKey, c.principal}] == used
	})
}

func (l *limiter) blocking(demands []demand) (Limit, bool) {
	for _, d := range demands {
		if l.used[d.limitKey] >= d.max {
			return d.limit, true
		}
	}
	return "", false
}

func (l *limiter) take(c claim) {
	for _, d := range c.demands {
		l.used[d.limitKey]++
		l.own[ownKey{d.limitKey, c.principal}]++
	}
}

// giveBack also admits those that fit now, in the order of their turns, and background
// work after everyone else.
func (l *limiter) giveBack(c claim) {
	for _, d := range c.demands {
		decrement(l.used, d.limitKey)
		decrement(l.own, ownKey{d.limitKey, c.principal})
	}
	for _, background := range []bool{false, true} {
		l.waiting = slices.DeleteFunc(l.waiting, func(w *waiter) bool {
			if w.background != background {
				return false
			}
			if _, full := l.blocking(w.demands); full {
				return false
			}
			l.take(w.claim)
			w.wake()
			return true
		})
	}
	l.noteOthers()
}

func decrement[K comparable](counts map[K]int, key K) {
	if counts[key]--; counts[key] == 0 {
		delete(counts, key)
	}
}
