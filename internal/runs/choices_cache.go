package runs

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/results"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	// listTime is how long a list is kept. It is there for somebody who opens a list again, or types
	// in its search.
	listTime = 2 * time.Minute
	// failedListTime is how long one that took too long is not tried again. All cards of a dashboard ask for it.
	failedListTime = 30 * time.Second
	maxListBytes   = 16 << 20 // of all lists together
	listOverhead   = 512
)

// listCache keeps lists for a short time, each for the person who loaded it.
type listCache struct {
	mu    sync.Mutex
	bytes int
	byKey map[string]*keptList
	// reading has what is read now, and failed what took too long.
	reading map[string]*listRead
	failed  map[string]failedList
	now     func() time.Time
}

// listRead is a list that is read. What it has is there once done is closed.
type listRead struct {
	done chan struct{}
	list *loadedList
	err  error
	// isFresh is whether it uses nothing that is stored.
	isFresh bool
}

type failedList struct {
	err error
	at  time.Time
}

var errReaderGone = errors.New("the list was not read")

type keptList struct {
	list *loadedList
	at   time.Time
}

func newListCache() *listCache {
	return &listCache{byKey: map[string]*keptList{}, reading: map[string]*listRead{}, failed: map[string]failedList{}, now: time.Now}
}

// listKey is the same only for the same person or public link, who runs the same query with the
// same values and the same settings of the connection. The type decides which values fit.
func listKey(user server.User, c query.Connection, j job, l *loadedList, p parameters.Parameter) string {
	hash := sha256.New()
	target := c.Target.Fingerprint() // It has the secrets, which are not printed.
	c.Target = pgdial.Target{}
	_, _ = fmt.Fprintf(hash, "%q %q %#v %q %q %q %q %q %d %t", user.Principal(), identityOf(user), c, target, j.kind, l.value, l.label, p.Type, l.limit, l.byPlace)
	if l.wanted != nil {
		_, _ = fmt.Fprintf(hash, " wanted %q", l.wanted)
	}
	for _, statement := range j.statements {
		_, _ = fmt.Fprintf(hash, " %q", statement.SQL)
		for _, value := range statement.Values {
			if value == nil {
				_, _ = fmt.Fprint(hash, " NULL")
			} else {
				_, _ = fmt.Fprintf(hash, " %q", *value)
			}
		}
	}
	return string(hash.Sum(nil))
}

// load returns a list that was read a moment ago, or reads it. Whoever asks for the same one meanwhile waits for
// that. A list that took too long is not tried again for a while, also if somebody asks to read it again.
func (c *listCache) load(ctx context.Context, key string, refresh bool, read func() (*loadedList, error)) (*loadedList, error) {
	for {
		c.mu.Lock()
		if failed, ok := c.failed[key]; ok && c.now().Sub(failed.at) < failedListTime {
			c.mu.Unlock()
			return nil, failed.err
		}
		if known := c.byKey[key]; known != nil && !refresh && c.now().Sub(known.at) < listTime {
			c.mu.Unlock()
			return known.list, nil
		}
		other := c.reading[key]
		if other == nil {
			mine := &listRead{done: make(chan struct{}), err: errReaderGone, isFresh: refresh}
			c.reading[key] = mine
			c.mu.Unlock()
			return c.lead(key, mine, read)
		}
		c.mu.Unlock()
		select {
		case <-other.done:
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
		if refresh && !other.isFresh {
			continue
		}
		// Any other error is about whoever asked first: they left, or their access ended.
		if failed := new(results.RunError); other.err == nil || errors.As(other.err, &failed) && !failed.Canceled || errors.Is(other.err, errListBroken) {
			return other.list, other.err
		}
	}
}

// lead reads a list for everybody who waits for it.
func (c *listCache) lead(key string, mine *listRead, read func() (*loadedList, error)) (*loadedList, error) {
	defer func() { // Also after a panic.
		c.mu.Lock()
		delete(c.reading, key)
		c.mu.Unlock()
		close(mine.done)
	}()
	l, err := read()
	if err != nil {
		mine.err = err
		if failed := new(results.RunError); errors.As(err, &failed) && failed.TimedOut {
			c.mu.Lock()
			defer c.mu.Unlock()
			maps.DeleteFunc(c.failed, func(_ string, f failedList) bool { return c.now().Sub(f.at) >= failedListTime })
			c.failed[key] = failedList{err, c.now()}
		}
		return nil, err
	}
	c.keep(key, l)
	mine.list, mine.err = l, nil
	return l, nil
}

func (c *listCache) keep(key string, l *loadedList) {
	l.seen, l.missing, l.fits = nil, nil, nil
	c.mu.Lock()
	defer c.mu.Unlock()
	for other, known := range c.byKey {
		if c.now().Sub(known.at) >= listTime {
			c.drop(other)
		}
	}
	c.drop(key)
	c.byKey[key] = &keptList{l, c.now()}
	c.bytes += l.bytes + listOverhead
	for c.bytes > maxListBytes {
		oldest := key
		for other, known := range c.byKey {
			if known.at.Before(c.byKey[oldest].at) {
				oldest = other
			}
		}
		c.drop(oldest)
	}
}

// drop needs the mutex.
func (c *listCache) drop(key string) {
	if known := c.byKey[key]; known != nil {
		c.bytes -= known.list.bytes + listOverhead
		delete(c.byKey, key)
	}
}
