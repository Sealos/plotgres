package runs

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Sealos/plotgres/internal/query"
)

const (
	// recentTime is how long the answer for one visitor is good for the next ones with the
	// same link, and recentBytes how much of these answers is kept.
	recentTime  = time.Minute
	recentBytes = 16 << 20
	// answersBytes is what all results for visitors can take in memory at a time: those that
	// arrive, those that are sent and the recent ones. One link can have half of it, so that
	// whoever has one cannot keep out the visitors of the others.
	answersBytes = 32 << 20
	linkBytes    = answersBytes / 2
	// answerBytes is the limit for one of them. A result with very many small values reaches it
	// before visitorBytes, because each value takes more than its text.
	answerBytes = 10 << 20
)

// errEnough ends a result that has more than a visitor gets, or than Collect keeps.
var errEnough = errors.New("nobody gets more rows of this")

// answers has the results for visitors that are in memory. recent has the last ones by
// flightKey, which names the link, the version of the question, the values and all settings of
// the connection, and stored results by their own key. Whoever gets one was checked just before,
// as for a run. So a page that many people open asks the database once a minute.
type answers struct {
	mu     sync.Mutex
	recent map[string]*answer
	kept   int // bytes of the recent ones
	used   int // bytes of all of them
	byLink map[string]int
	// loading has what load reads now. The channel is closed at its end.
	loading map[string]chan struct{}
}

func newAnswers() *answers {
	return &answers{recent: map[string]*answer{}, byLink: map[string]int{}, loading: map[string]chan struct{}{}}
}

// answer is a result with all of its columns, for everybody who is waiting for it. What each
// visitor gets of it is up to forVisitor. It is a query.Consumer until it is complete.
type answer struct {
	all  *answers
	link string // whose visitors it is for
	result
	summary query.Summary
	values  int // bytes of the values alone

	// Guarded by all.mu.
	taken  int
	users  int // who still need it. The recent ones are used by answers itself.
	key    string
	expiry *time.Timer
}

// start returns an empty answer. The caller uses it, and has to leave it.
func (all *answers) start(link string) *answer {
	return &answer{all: all, link: link, users: 1}
}

// find returns a recent answer, which the caller has to leave, or nil.
func (all *answers) find(key string) *answer {
	all.mu.Lock()
	defer all.mu.Unlock()
	return all.findLocked(key)
}

func (all *answers) findLocked(key string) *answer {
	a := all.recent[key]
	if a != nil {
		a.users++
	}
	return a
}

// load returns the answer with this key, which the caller has to leave. If it is not a recent
// one, read fills it. Whoever asks for the same meanwhile waits, because each of many copies
// would need its memory. If read fails, the next one tries.
func (all *answers) load(ctx context.Context, key, link string, read func(*answer) error) (*answer, error) {
	for {
		all.mu.Lock()
		if known := all.findLocked(key); known != nil {
			all.mu.Unlock()
			return known, nil
		}
		done := all.loading[key]
		if done == nil {
			break
		}
		all.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	done := make(chan struct{})
	all.loading[key] = done
	all.mu.Unlock()
	a, complete := all.start(link), false
	defer func() { // Also after a panic.
		if !complete {
			a.leave()
		}
		all.mu.Lock()
		defer all.mu.Unlock()
		delete(all.loading, key)
		close(done)
	}()
	if err := read(a); err != nil {
		return nil, err
	}
	all.keep(key, a)
	complete = true
	return a, nil
}

// use counts somebody else who needs the answer, while the caller still does.
func (a *answer) use() {
	a.all.mu.Lock()
	defer a.all.mu.Unlock()
	a.users++
}

// leave is for everyone who does not need the answer any more. After the last one its memory
// counts as free.
func (a *answer) leave() {
	a.all.mu.Lock()
	defer a.all.mu.Unlock()
	a.leaveLocked()
}

func (a *answer) leaveLocked() {
	if a.users--; a.users > 0 {
		return
	}
	a.all.used -= a.taken
	if a.all.byLink[a.link] -= a.taken; a.all.byLink[a.link] == 0 {
		delete(a.all.byLink, a.link)
	}
	a.taken = 0
}

// take counts more memory for an answer. If there is not enough, recent ones that nobody is
// reading make room. If that does not help, the visitor has to come again.
func (a *answer) take(size int) error {
	all := a.all
	all.mu.Lock()
	defer all.mu.Unlock()
	isFull := func() bool { return all.used+size > answersBytes }
	isLinkFull := func() bool { return all.byLink[a.link]+size > linkBytes }
	for _, other := range all.recent {
		if !isFull() && !isLinkFull() {
			break
		}
		if other.users == 1 && (isFull() || other.link == a.link) {
			all.forget(other)
		}
	}
	if isFull() || isLinkFull() {
		return ErrBusy
	}
	a.taken += size
	all.used += size
	all.byLink[a.link] += size
	return nil
}

// keep makes a complete answer a recent one for a while. If there is no room, others make some,
// whichever they are.
func (all *answers) keep(key string, a *answer) {
	all.mu.Lock()
	defer all.mu.Unlock()
	all.forget(all.recent[key])
	for _, other := range all.recent {
		if all.kept+a.taken <= recentBytes {
			break
		}
		all.forget(other)
	}
	a.key = key
	a.users++
	all.recent[key] = a
	all.kept += a.taken
	a.expiry = time.AfterFunc(recentTime, func() {
		all.mu.Lock()
		defer all.mu.Unlock()
		all.forget(a)
	})
}

// forget needs the mutex. It does nothing if the answer is not a recent one any more.
func (all *answers) forget(a *answer) {
	if a == nil || all.recent[a.key] != a {
		return
	}
	delete(all.recent, a.key)
	all.kept -= a.taken
	a.expiry.Stop() // Until it fires, it would keep the answer in memory.
	a.leaveLocked()
}

// Columns implements query.Consumer.
func (a *answer) Columns(_ context.Context, columns []query.Column) error {
	size := 1000 // The key and the rest.
	for _, column := range columns {
		size += len(column.Name) + len(column.Type) + valueOverhead
	}
	if err := a.take(size); err != nil {
		return err
	}
	a.described, a.columns, a.bytes = true, append([]query.Column(nil), columns...), size
	return nil
}

// Row implements query.Consumer. It returns errEnough if a visitor does not get this row.
func (a *answer) Row(_ context.Context, values [][]byte) error {
	size := sizeOf(values)
	for _, value := range values {
		a.values += len(value)
	}
	if len(a.rows) == visitorRows || a.values > visitorBytes || a.bytes+size > answerBytes {
		return errEnough
	}
	if err := a.take(size); err != nil {
		return err
	}
	a.add(values, size)
	return nil
}
