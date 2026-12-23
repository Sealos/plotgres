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
	// waiting is in the order in which they came, see inTurn.
	waiting []*waiter
	arrived uint64
	// rounds has the highest round of those that got a slot of each connection, while it is in use.
	rounds map[string]uint64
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
	turn       turn
}

// turn is the position in the queue. Whoever had a slot can ask again with the same turn. The zero value is for
// somebody new.
//
// Of the people who wait for a connection, each one gets a slot before anyone gets a second one. So somebody new
// waits behind at most one query of each of the others, however many those asked for. The first query of a person that
// waits is in the next round, and each further one in the round after that.
type turn struct{ round, arrival uint64 }

// connection is the one whose slots the execution needs. It is empty if that is not saved.
func (c claim) connection() string {
	for _, d := range c.demands {
		if d.limit == LimitConnection {
			return d.id
		}
	}
	return ""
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
	return &limiter{used: map[limitKey]int{}, own: map[ownKey]int{}, rounds: map[string]uint64{}, joined: map[string]int{}}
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
	again := c.turn != turn{}
	if !again {
		l.arrived++
		c.turn = turn{l.nextRound(c), l.arrived}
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
	index, _ := slices.BinarySearchFunc(l.waiting, c.turn.arrival, func(w *waiter, arrival uint64) int { return cmp.Compare(w.turn.arrival, arrival) })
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
			l.forgetRounds(c)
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

// nextRound is the one of somebody new. Background work has rounds of its own.
func (l *limiter) nextRound(c claim) uint64 {
	last := l.rounds[c.connection()]
	for _, w := range l.waiting {
		if c.principal != "" && w.principal == c.principal && w.background == c.background && w.connection() == c.connection() {
			last = max(last, w.turn.round)
		}
	}
	return last + 1
}

// forgetRounds is called after somebody left. The rounds begin again once nobody needs the connection.
func (l *limiter) forgetRounds(c claim) {
	connection := c.connection()
	if l.used[limitKey{LimitConnection, connection}] == 0 && !slices.ContainsFunc(l.waiting, func(w *waiter) bool { return w.connection() == connection }) {
		delete(l.rounds, connection)
	}
}

// inTurn returns those that wait, with the next one first. The rounds of different connections cannot be compared, and
// only few limits are for all of them. So each connection keeps the places in the queue in which its executions
// came, and gives them away in the order of its rounds.
func (l *limiter) inTurn() []*waiter {
	of := map[string][]*waiter{}
	for _, w := range l.waiting {
		of[w.connection()] = append(of[w.connection()], w)
	}
	for _, waiting := range of {
		slices.SortStableFunc(waiting, func(a, b *waiter) int { return cmp.Compare(a.turn.round, b.turn.round) })
	}
	ordered := make([]*waiter, len(l.waiting))
	for i, w := range l.waiting {
		waiting := of[w.connection()]
		ordered[i], of[w.connection()] = waiting[0], waiting[1:]
	}
	return ordered
}

func (l *limiter) take(c claim) {
	l.rounds[c.connection()] = max(l.rounds[c.connection()], c.turn.round)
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
	waiting := l.inTurn()
	for _, background := range []bool{false, true} {
		for _, w := range waiting {
			if w.background != background {
				continue
			}
			if _, full := l.blocking(w.demands); full {
				continue
			}
			l.take(w.claim)
			l.waiting = slices.DeleteFunc(l.waiting, func(other *waiter) bool { return other == w })
			w.wake()
		}
	}
	l.forgetRounds(c)
	l.noteOthers()
}

func decrement[K comparable](counts map[K]int, key K) {
	if counts[key]--; counts[key] == 0 {
		delete(counts, key)
	}
}
