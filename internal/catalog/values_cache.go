package catalog

import (
	"context"
	"sync"
	"time"
)

const (
	// keptValuesTime is long enough for somebody who writes a query.
	keptValuesTime = 5 * time.Minute
	// keptFailureTime is how long what did not work is not tried again.
	keptFailureTime = 30 * time.Second
	maxKeptValues   = 500
)

// valuesCache keeps the values of columns for a short time, each for the person who asked.
type valuesCache struct {
	mu   sync.Mutex
	kept map[valuesKey]keptValues
	// forgotten counts the calls of forget, so that what was read before one is not kept after it.
	forgotten int
	// reading has a channel for each person who reads values now, which closes at the end.
	reading map[string]chan struct{}
	now     func() time.Time
}

// valuesKey has everything that can change the values or who may see them.
type valuesKey struct {
	// connection is its cacheKey.
	connection string
	// reader is who asks on this connection.
	reader string
	place  string
}

type keptValues struct {
	values *ColumnValues
	at     time.Time
}

func (k keptValues) isOver(now time.Time) bool {
	lasts := keptValuesTime
	if k.values.failed {
		lasts = keptFailureTime
	}
	return now.Sub(k.at) >= lasts
}

func newValuesCache() *valuesCache {
	return &valuesCache{kept: map[valuesKey]keptValues{}, reading: map[string]chan struct{}{}, now: time.Now}
}

// forget drops what is known of a connection.
func (c *valuesCache) forget(connection string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.forgotten++
	for key := range c.kept {
		if key.connection == connection {
			delete(c.kept, key)
		}
	}
}

// get returns what is kept, or reads it. A reader reads one column after the other.
func (c *valuesCache) get(ctx context.Context, key valuesKey, read func() (*ColumnValues, error)) (*ColumnValues, error) {
	for {
		c.mu.Lock()
		if known, ok := c.kept[key]; ok && !known.isOver(c.now()) {
			c.mu.Unlock()
			return known.values, nil
		}
		other := c.reading[key.reader]
		if other == nil {
			done := make(chan struct{})
			c.reading[key.reader] = done
			forgotten := c.forgotten
			c.mu.Unlock()
			return c.readNow(key, forgotten, done, read)
		}
		c.mu.Unlock()
		select {
		case <-other:
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}
}

func (c *valuesCache) readNow(key valuesKey, forgotten int, done chan struct{}, read func() (*ColumnValues, error)) (values *ColumnValues, err error) {
	defer func() { // Also after a panic.
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.reading, key.reader)
		close(done)
		if values != nil && err == nil && c.forgotten == forgotten {
			c.keep(key, values)
		}
	}()
	return read()
}

// keep makes room first: what is too old goes, and then the oldest.
func (c *valuesCache) keep(key valuesKey, values *ColumnValues) {
	now, oldest := c.now(), valuesKey{}
	for other, each := range c.kept {
		if each.isOver(now) {
			delete(c.kept, other)
		} else if oldest == (valuesKey{}) || each.at.Before(c.kept[oldest].at) {
			oldest = other
		}
	}
	if len(c.kept) >= maxKeptValues {
		delete(c.kept, oldest)
	}
	c.kept[key] = keptValues{values, now}
}
