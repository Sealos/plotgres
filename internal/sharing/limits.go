package sharing

import (
	"errors"
	"net/netip"
	"sync"
	"time"

	"github.com/Sealos/plotgres/internal/server"
)

func asAPIError(err error) (*server.APIError, bool) {
	known := new(server.APIError)
	return known, errors.As(err, &known)
}

// What visitors may ask for. Opening a dashboard takes a request for it and one for each card,
// of which there are at most 100. People behind one address share its limits. Every instance
// counts by itself.
const (
	addressBurst    = 300
	addressRate     = 5.0 // each second
	addressParallel = 30

	linkBurst = 3000
	linkRate  = 50.0
	// linkParallel keeps the visitors of one link from holding up those of all others.
	linkParallel = 60

	// allParallel is far below the number of connections that the server accepts.
	allParallel = 200

	// maxBuckets bounds the memory.
	maxBuckets = 10_000
)

// limits are the requests of visitors, by their address and by their link.
type limits struct {
	mu        sync.Mutex
	running   int
	parallel  map[string]int // by address, and by link
	addresses buckets
	links     buckets
	now       func() time.Time
}

func newLimits() *limits {
	return &limits{
		parallel:  map[string]int{},
		addresses: buckets{burst: addressBurst, rate: addressRate, byKey: map[string]bucket{}},
		links:     buckets{burst: linkBurst, rate: linkRate, byKey: map[string]bucket{}},
		now:       time.Now,
	}
}

// enter counts a request from an address until leave is called. If it is one too many, leave is
// nil and retryAfter says in how many seconds it is worth another try.
func (l *limits) enter(clientIP string) (leave func(), retryAfter float64) {
	key := addressKey(clientIP)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running >= allParallel || l.parallel[key] >= addressParallel {
		return nil, 1
	}
	if wait := l.addresses.take(key, l.now()); wait > 0 {
		return nil, wait
	}
	l.running++
	release := l.hold(key)
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.running--
		release()
	}, 0
}

// use is enter for a link that works. Its request was counted by enter too.
func (l *limits) use(linkID string) (leave func(), retryAfter float64) {
	key := "link " + linkID // No address looks like this.
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.parallel[key] >= linkParallel {
		return nil, 1
	}
	if wait := l.links.take(linkID, l.now()); wait > 0 {
		return nil, wait
	}
	release := l.hold(key)
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		release()
	}, 0
}

// hold needs the mutex, and so does what it returns.
func (l *limits) hold(key string) (release func()) {
	l.parallel[key]++
	return func() {
		if l.parallel[key]--; l.parallel[key] == 0 {
			delete(l.parallel, key)
		}
	}
}

// buckets let everyone with a key do burst things at once, and then rate of them each second.
type buckets struct {
	burst, rate float64
	byKey       map[string]bucket
}

type bucket struct {
	left float64
	at   time.Time
}

func (b *buckets) take(key string, now time.Time) (wait float64) {
	current := b.at(key, now)
	if current.left < 1 {
		return (1 - current.left) / b.rate
	}
	if _, known := b.byKey[key]; !known && len(b.byKey) >= maxBuckets {
		b.makeRoom(now)
	}
	current.left--
	b.byKey[key] = current
	return 0
}

func (b *buckets) at(key string, now time.Time) bucket {
	current, known := b.byKey[key]
	if !known {
		return bucket{b.burst, now}
	}
	return bucket{min(b.burst, current.left+b.rate*now.Sub(current.at).Seconds()), now}
}

// makeRoom forgets those that are full again. If there are none, it forgets some others: with so
// many addresses, a limit for each of them helps no more.
func (b *buckets) makeRoom(now time.Time) {
	for key := range b.byKey {
		if b.at(key, now).left >= b.burst {
			delete(b.byKey, key)
		}
	}
	for key := range b.byKey {
		if len(b.byKey) < maxBuckets*9/10 {
			return
		}
		delete(b.byKey, key)
	}
}

// addressKey groups IPv6 addresses by /64, the smallest network that one customer usually gets.
func addressKey(clientIP string) string {
	address, err := netip.ParseAddr(clientIP)
	if err != nil || address.Is4() {
		return clientIP
	}
	prefix, err := address.WithZone("").Prefix(64)
	if err != nil {
		return clientIP
	}
	return prefix.String()
}
