package auth

import (
	"container/list"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/Sealos/plotgres/internal/server"
)

const (
	// parallelAttempts is below the number of connections, so that waiting
	// attempts cannot take all of them.
	parallelAttempts = 1000
	// parallelPerAddress lets many people behind one address sign in at once.
	parallelPerAddress = 100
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
	// running is used by start only.
	running int
}

func newLimiter(free int, base, longest time.Duration) *limiter {
	return &limiter{
		free: free, base: base, longest: longest, forget: 15 * time.Minute, capacity: 10_000,
		entries: map[string]*list.Element{}, recent: list.New(),
	}
}

// start begins an attempt, or refuses it while a delay runs. Attempts in
// progress are not failures, but they are limited too: to parallel at first, and
// to one at a time after too many failures, so that a delay cannot be followed by
// a burst. The caller passes the outcome to finish.
func (l *limiter) start(key string, parallel int) (finish func(failed bool), retryAfter time.Duration, refusal *server.APIError) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.find(key)
	if wait := l.remaining(a); wait > 0 {
		return nil, wait, errTooManyAttempts
	}
	if a.failed >= l.free {
		parallel = 1
	}
	if a.running >= parallel {
		return nil, time.Second, errTooManyParallel
	}
	a.running++
	return func(failed bool) {
		l.mu.Lock()
		defer l.mu.Unlock()
		a.running--
		if failed {
			a.failed++
			a.last = time.Now()
		}
	}, 0, nil
}

// reservation is an attempt counted by take.
type reservation struct {
	limiter  *limiter
	key      string
	at       time.Time
	previous time.Time
}

// take counts an attempt as failed, until it is refunded, and returns how long
// it must wait. The wait is measured from the previous attempt and never exceeds
// longest, so it slows down guesses that follow each other. Guesses made at the
// same time all wait about as long and then run together. That is intended: only
// refusing attempts would prevent it, and that would lock the account.
func (l *limiter) take(key string) (reservation, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.find(key)
	wait := l.remaining(a)
	// The next delay starts when this one ends.
	r := reservation{l, a.key, time.Now().Add(wait), a.last}
	a.failed++
	a.last = r.at
	return r, wait
}

// refund forgets an attempt that turned out not to be a failure, including the
// delay it started. Earlier failures stay, so signing in to one's own account
// does not reset the count.
func (r reservation) refund() {
	r.limiter.mu.Lock()
	defer r.limiter.mu.Unlock()
	element, ok := r.limiter.entries[r.key]
	if !ok {
		return
	}
	a := element.Value.(*attempts)
	if a.failed > 0 {
		a.failed--
	}
	if a.last.Equal(r.at) {
		a.last = r.previous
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
	// The last attempt can still be waiting, which puts its time in the future.
	return min(delay, max(0, delay-time.Since(a.last)))
}

// attempt is one check of a secret. It holds places in the limits until end,
// which must be deferred so that a panic cannot keep them.
type attempt struct {
	places        chan struct{} // of all addresses together
	finishAddress func(failed bool)
	account       reservation // Its limiter is nil if there is no account.
	succeeded     bool
}

// outcome records how the attempt went. Without it, it counts as failed.
func (a *attempt) outcome(ctx context.Context, err error) { a.succeeded = !countsAsFailure(ctx, err) }

func (a *attempt) end() {
	<-a.places
	a.finishAddress(!a.succeeded)
	if a.succeeded && a.account.limiter != nil {
		a.account.refund()
	}
}

// throttle slows down password guessing, before any hashing. Failures from one
// address make further attempts from it be refused for a while. Failures on one
// account, from anywhere, only make attempts on it wait: refusing them would let
// an attacker lock its owner out.
//
// If it returns false, the request has been answered.
func (s *Service) throttle(w http.ResponseWriter, r *http.Request, email string) (*attempt, bool) {
	a, ok := s.throttleAddress(w, r)
	if !ok {
		return nil, false
	}
	// Hashed because the client chooses its length.
	digest := sha256.Sum256([]byte(email))
	var wait time.Duration
	a.account, wait = s.accounts.take(string(digest[:]))
	if err := sleep(r.Context(), wait); err != nil {
		a.end()
		s.fail(w, r, err)
		return nil, false
	}
	return a, true
}

// throttleAddress is throttle for secrets that belong to no account. It also
// bounds the attempts in progress in total, because each keeps its request in
// memory while it waits.
func (s *Service) throttleAddress(w http.ResponseWriter, r *http.Request) (*attempt, bool) {
	return s.throttleWithin(w, r, s.attempts)
}

func (s *Service) throttleWithin(w http.ResponseWriter, r *http.Request, places chan struct{}) (*attempt, bool) {
	select {
	case places <- struct{}{}:
	default:
		s.warn(r, "attempt refused", slog.String("reason", errBusy.Code))
		w.Header().Set("Retry-After", "1")
		s.fail(w, r, errBusy)
		return nil, false
	}
	finish, retryAfter, refusal := s.addresses.start(AddressKey(server.ClientIP(r.Context())), parallelPerAddress)
	if refusal != nil {
		<-places
		s.warn(r, "attempt refused", slog.String("reason", refusal.Code))
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retryAfter.Seconds()))))
		s.fail(w, r, refusal)
		return nil, false
	}
	return &attempt{places: places, finishAddress: finish}, true
}

// ReadPublic is server.ReadJSON for a route that needs no session. The limits for the address
// apply before anything is read, and while it is. A body that does not arrive in time, or is too
// large, counts as a failed attempt, so nobody can keep places with one after the other. What the request asks for is
// another attempt. Its places are others, so slow bodies do not keep out those who sent theirs.
func (s *Service) ReadPublic(w http.ResponseWriter, r *http.Request, target any) bool {
	return s.readPublic(w, r, func() bool { return server.ReadJSON(w, r, target) })
}

// ReadPublicForm is ReadPublic for server.ReadForm.
func (s *Service) ReadPublicForm(w http.ResponseWriter, r *http.Request) (form url.Values, ok bool) {
	ok = s.readPublic(w, r, func() (ok bool) {
		form, ok = server.ReadForm(w, r)
		return ok
	})
	return form, ok
}

func (s *Service) readPublic(w http.ResponseWriter, r *http.Request, read func() bool) bool {
	attempt, ok := s.throttleWithin(w, r, s.bodies)
	if !ok {
		return false
	}
	defer attempt.end()
	body := &watchedBody{ReadCloser: r.Body}
	r.Body = body
	ok = read()
	attempt.succeeded = !body.failed
	return ok
}

// watchedBody remembers whether a body could not be read to its end.
type watchedBody struct {
	io.ReadCloser
	failed bool
}

func (b *watchedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.failed = b.failed || err != nil && !errors.Is(err, io.EOF)
	return n, err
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

// AddressKey groups IPv6 addresses by /64, the smallest network one customer
// usually gets.
func AddressKey(clientIP string) string {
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

// WrongSecret answers a request whose secret for a program is missing or wrong. It counts as a failed attempt of its
// address. The caller lets a right one through without asking here, so that nobody can keep a program out with wrong ones.
func (s *Service) WrongSecret(w http.ResponseWriter, r *http.Request) {
	attempt, ok := s.throttleAddress(w, r)
	if !ok {
		return
	}
	attempt.end()
	s.warn(r, "a request had no secret, or a wrong one")
	w.Header().Set("WWW-Authenticate", "Bearer")
	server.WriteError(w, r, http.StatusUnauthorized, "wrong_secret", "The secret is missing or wrong. Send it in the header Authorization, after the word Bearer.")
}
