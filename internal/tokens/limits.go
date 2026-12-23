package tokens

import (
	"sync"
	"time"
)

// What one token can ask for, in each instance. The places of a connection are limited too, with those
// of its person.
const (
	burst       = 120
	rate        = 5.0 // each second
	maxParallel = 10  // and as many again for requests that inspect the others, see server.Route.InspectsToken
)

// limits count the requests of tokens in memory. Only tokens that work are there, so there cannot be
// very many.
type limits struct {
	mu      sync.Mutex
	byToken map[string]*usage
	now     func() time.Time
}

type usage struct {
	left    float64 // of the burst
	at      time.Time
	running map[bool]int // by whether they inspect the others
}

func newLimits() *limits { return &limits{byToken: map[string]*usage{}, now: time.Now} }

// enter counts a request until leave is called. If it is one too many, leave is nil and retryAfter says
// in how many seconds it is worth another try.
func (l *limits) enter(token string, inspects bool) (leave func(), retryAfter float64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	u := l.byToken[token]
	if u == nil {
		l.forget(now)
		u = &usage{left: burst, at: now, running: map[bool]int{}}
		l.byToken[token] = u
	}
	u.left, u.at = u.leftAt(now), now
	switch {
	case u.running[inspects] >= maxParallel:
		return nil, 1
	case u.left < 1:
		return nil, (1 - u.left) / rate
	}
	u.left--
	u.running[inspects]++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		u.running[inspects]--
	}, 0
}

func (u *usage) leftAt(now time.Time) float64 {
	return min(burst, u.left+rate*now.Sub(u.at).Seconds())
}

// forget removes the tokens that nothing is known about any more. It needs the mutex.
func (l *limits) forget(now time.Time) {
	for token, u := range l.byToken {
		if u.running[true]+u.running[false] == 0 && u.leftAt(now) >= burst {
			delete(l.byToken, token)
		}
	}
}
