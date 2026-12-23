package catalog

import (
	"context"
	"fmt"
	"sync"

	engine "github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	maxCacheBytes = 48 << 20
	// entryBytes is what even an empty catalog costs, set high enough to also keep
	// the number of entries, which store walks through, below 1,000.
	entryBytes = 64 << 10
)

// LoadFunc loads the catalog of one connection, usually by borrowing a database
// session and calling Load. Its context is cancelled when nobody waits any more.
//
// It must look up the settings of the connection when it runs, not when it is
// created. Otherwise a caller that was waiting during Forget could cache what the
// previous role can read.
type LoadFunc func(ctx context.Context) (*Catalog, error)

// Cache keeps one catalog per connection until it is refreshed or forgotten, or
// until more recently used ones need its memory.
type Cache struct {
	limit int

	mu      sync.Mutex
	clock   uint64 // Orders loads, refreshes and uses.
	entries map[string]*entry
	loads   map[loadKey]*sharedLoad
}

// loadKey keeps the loads of background work apart: people have a better chance of a place
// and more patience. What either one loads is for both.
type loadKey struct {
	connectionID string
	background   bool
}

type entry struct {
	catalog *Catalog
	started uint64
	used    uint64
}

// sharedLoad is a load in progress. catalog and err are set before done closes.
type sharedLoad struct {
	started uint64
	waiting int
	cancel  context.CancelFunc
	done    chan struct{}
	catalog *Catalog
	err     error
}

// NewCache returns an empty cache.
func NewCache() *Cache {
	return &Cache{limit: maxCacheBytes, entries: map[string]*entry{}, loads: map[loadKey]*sharedLoad{}}
}

// Get returns the cached catalog of a connection, or loads it. Concurrent callers
// share one load, which continues as long as one of them waits.
func (c *Cache) Get(ctx context.Context, connectionID string, load LoadFunc) (*Catalog, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.get(ctx, connectionID, load, 0)
}

// Refresh loads the catalog again. It does not settle for a load that was already
// running, because that one can miss a change made just before the refresh. If it
// fails, Get still returns the previous catalog.
func (c *Cache) Refresh(ctx context.Context, connectionID string, load LoadFunc) (*Catalog, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clock++
	return c.get(ctx, connectionID, load, c.clock)
}

// Forget drops the catalog of a connection. Call it after the connection was deleted
// or its settings changed, since another role can read other tables. The result of
// a load in progress is not kept.
func (c *Cache) Forget(connectionID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, connectionID)
	delete(c.loads, loadKey{connectionID, false})
	delete(c.loads, loadKey{connectionID, true})
}

// get returns a catalog whose load started at since or later. The caller holds
// the lock, which is released while waiting.
func (c *Cache) get(ctx context.Context, id string, load LoadFunc, since uint64) (*Catalog, error) {
	key := loadKey{id, engine.IsBackground(ctx)}
	for {
		if e := c.entries[id]; e != nil && e.started >= since {
			c.clock++
			e.used = c.clock
			return e.catalog, nil
		}
		l := c.loads[key]
		if l == nil {
			l = c.start(ctx, key, load)
		}
		if err := c.wait(ctx, key, l); err != nil {
			return nil, err
		}
		if l.started >= since {
			return l.catalog, l.err
		}
	}
}

func (c *Cache) wait(ctx context.Context, key loadKey, l *sharedLoad) error {
	l.waiting++
	c.mu.Unlock()
	var err error
	select {
	case <-l.done:
	case <-ctx.Done():
		err = ctx.Err()
	}
	c.mu.Lock()
	l.waiting--
	if l.waiting == 0 {
		l.cancel()
		// The next caller must not join a load that is being cancelled.
		if c.loads[key] == l {
			delete(c.loads, key)
		}
	}
	return err
}

func (c *Cache) start(ctx context.Context, key loadKey, load LoadFunc) *sharedLoad {
	ctx, cancel := context.WithCancel(store.ForEverybody(context.WithoutCancel(ctx)))
	c.clock++
	l := &sharedLoad{started: c.clock, cancel: cancel, done: make(chan struct{})}
	c.loads[key] = l
	go func() {
		defer cancel()
		catalog, err := safely(ctx, load)

		c.mu.Lock()
		defer c.mu.Unlock()
		l.catalog, l.err = catalog, err
		if c.loads[key] == l {
			delete(c.loads, key)
			// The other kind of load can have started later and ended before.
			if known := c.entries[key.connectionID]; err == nil && (known == nil || known.started < l.started) {
				c.clock++
				c.store(key.connectionID, &entry{catalog: catalog, started: l.started, used: c.clock})
			}
		}
		close(l.done)
	}()
	return l
}

// safely turns a panic into an error: outside a request handler it would stop the
// whole server.
func safely(ctx context.Context, load LoadFunc) (catalog *Catalog, err error) {
	defer func() {
		if cause := recover(); cause != nil {
			catalog, err = nil, fmt.Errorf("loading the catalog panicked: %v", cause)
		}
	}()
	return load(ctx)
}

// store adds an entry and evicts the least recently used others until all fit.
func (c *Cache) store(id string, added *entry) {
	c.entries[id] = added
	for {
		total, oldest, found := 0, "", false
		for other, e := range c.entries {
			total += entryBytes + e.catalog.size
			if other != id && (!found || e.used < c.entries[oldest].used) {
				oldest, found = other, true
			}
		}
		if total <= c.limit || !found {
			return
		}
		delete(c.entries, oldest)
	}
}
