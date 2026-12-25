package events

import (
	"math"
	"sync"
	"time"
)

// bucket is a limit for requests: so many at once, and then so many each second.
type bucket struct {
	burst, rate float64
}

// What one place and one address can send, in each instance. Many programs can share the place, such as those of a company.
var (
	ofPlace   = bucket{burst: 120, rate: 2}
	ofAddress = bucket{burst: 60, rate: 1}
)

// maxKnown is how many are remembered. The others share one bucket while there are more, so that nobody
// can make this grow, or gets around the limit by coming from many places.
const maxKnown = 10_000

// limits count requests in memory.
type limits struct {
	of    bucket
	mu    sync.Mutex
	known map[string]*level
	now   func() time.Time
}

type level struct {
	left float64
	at   time.Time
}

func newLimits(of bucket) *limits {
	return &limits{of: of, known: map[string]*level{}, now: time.Now}
}

// take counts a request. If it is one too many, it returns after how many whole seconds the next one is allowed.
func (l *limits) take(key string) (retryAfter int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	found := l.known[key]
	if found == nil {
		if len(l.known) >= maxKnown {
			l.forget(now)
		}
		if len(l.known) >= maxKnown {
			key = "others"
			found = l.known[key]
		}
		if found == nil {
			found = &level{left: l.of.burst, at: now}
			l.known[key] = found
		}
	}
	found.left, found.at = l.leftAt(found, now), now
	if found.left < 1 {
		return int(math.Ceil((1 - found.left) / l.of.rate))
	}
	found.left--
	return 0
}

func (l *limits) leftAt(found *level, now time.Time) float64 {
	return min(l.of.burst, found.left+l.of.rate*now.Sub(found.at).Seconds())
}

// forget removes those that nothing is known about any more. It needs the mutex.
func (l *limits) forget(now time.Time) {
	for key, found := range l.known {
		if l.leftAt(found, now) >= l.of.burst {
			delete(l.known, key)
		}
	}
}
