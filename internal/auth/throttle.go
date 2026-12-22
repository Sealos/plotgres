package auth

import (
	"container/list"
	"context"
	"crypto/sha256"
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/Sealos/plotgres/internal/server"
)

// limiter turns repeated failures into a delay that doubles from base to
// longest. It remembers at most capacity keys and drops the least recently
// used, so an attacker cannot make it grow.
type limiter struct {
	free          int
	base, longest time.Duration
	forget        time.Duration
	capacity      int

	mu      sync.Mutex
	entries map[string]*list.Element
	recent  *list.List // of *attempts, most recently used first
}

type attempts struct {
	key    string
	failed int
	last   time.Time
}

func newLimiter(free int, base, longest time.Duration) *limiter {
	return &limiter{
		free: free, base: base, longest: longest, forget: 15 * time.Minute, capacity: 10_000,
		entries: map[string]*list.Element{}, recent: list.New(),
	}
}

// take counts an attempt and returns how long it must wait. Attempts count as
// failed until refunded, so parallel ones cannot all pass before the first
// fails.
func (l *limiter) take(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.find(key)
	wait := l.remaining(a)
	a.failed++
	a.last = time.Now()
	return wait
}

// takeNow is take for attempts that are refused instead of made to wait. A
// refused attempt is not counted.
func (l *limiter) takeNow(key string) (retryAfter time.Duration, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.find(key)
	if wait := l.remaining(a); wait > 0 {
		return wait, false
	}
	a.failed++
	a.last = time.Now()
	return 0, true
}

// refund forgets one attempt that turned out not to be a failure. The others
// stay, so signing in to one's own account does not reset the count.
func (l *limiter) refund(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if element, ok := l.entries[key]; ok {
		if a := element.Value.(*attempts); a.failed > 0 {
			a.failed--
		}
	}
}

func (l *limiter) find(key string) *attempts {
	if element, ok := l.entries[key]; ok {
		l.recent.MoveToFront(element)
		a := element.Value.(*attempts)
		if time.Since(a.last) > l.forget {
			a.failed = 0
		}
		return a
	}
	if len(l.entries) >= l.capacity {
		oldest := l.recent.Back()
		delete(l.entries, l.recent.Remove(oldest).(*attempts).key)
	}
	a := &attempts{key: key}
	l.entries[key] = l.recent.PushFront(a)
	return a
}

func (l *limiter) remaining(a *attempts) time.Duration {
	over := a.failed - l.free
	if over < 0 {
		return 0
	}
	delay := l.longest
	if over < 30 { // Beyond that the shift could overflow.
		delay = min(l.base<<over, l.longest)
	}
	return max(0, delay-time.Since(a.last))
}

// throttle slows down password guessing, before any hashing. Failures from one
// address make further attempts from it be refused for a while. Failures on one
// account, from anywhere, only make attempts on it wait: refusing them would let
// an attacker lock its owner out.
//
// If it returns false, the request has been answered. Otherwise the caller must
// pass the outcome of the attempt to done.
func (s *Service) throttle(w http.ResponseWriter, r *http.Request, email string) (done func(error), ok bool) {
	ctx := r.Context()
	address := addressKey(server.ClientIP(ctx))
	if !s.throttleAddress(w, r, address) {
		return nil, false
	}
	// Hashed because the client chooses its length.
	digest := sha256.Sum256([]byte(email))
	account := string(digest[:])
	if err := sleep(ctx, s.accounts.take(account)); err != nil {
		s.fail(w, r, err)
		return nil, false
	}
	return func(err error) {
		if !countsAsFailure(ctx, err) {
			s.addresses.refund(address)
			s.accounts.refund(account)
		}
	}, true
}

func (s *Service) throttleAddress(w http.ResponseWriter, r *http.Request, address string) bool {
	retryAfter, ok := s.addresses.takeNow(address)
	if !ok {
		s.warn(r, "too many attempts")
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retryAfter.Seconds()))))
		s.fail(w, r, errTooManyAttempts)
	}
	return ok
}

// countsAsFailure includes abandoned attempts, because otherwise disconnecting
// early would avoid the limits.
func countsAsFailure(ctx context.Context, err error) bool {
	return ctx.Err() != nil || isRejection(err)
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// addressKey groups IPv6 addresses by /64, the smallest network one customer
// usually gets.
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
