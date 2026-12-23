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
	kept map[string]keptValues
	// reading has a channel for each person who reads values now, which closes at the end.
	reading map[string]chan struct{}
	now     func() time.Time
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
	return &valuesCache{kept: map[string]keptValues{}, reading: map[string]chan struct{}{}, now: time.Now}
}

// get returns what is kept, or reads it. A reader reads one column after the other. key has to
// contain everything that can change the values or who may see them, so also the reader.
func (c *valuesCache) get(ctx context.Context, reader, key string, read func() (*ColumnValues, error)) (*ColumnValues, error) {
	for {
		c.mu.Lock()
		if known, ok := c.kept[key]; ok && !known.isOver(c.now()) {
			c.mu.Unlock()
			return known.values, nil
		}
		other := c.reading[reader]
		if other == nil {
			done := make(chan struct{})
			c.reading[reader] = done
			c.mu.Unlock()
			return c.readNow(reader, key, done, read)
		}
		c.mu.Unlock()
		select {
		case <-other:
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}
}

func (c *valuesCache) readNow(reader, key string, done chan struct{}, read func() (*ColumnValues, error)) (values *ColumnValues, err error) {
	defer func() { // Also after a panic.
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.reading, reader)
		close(done)
		if values != nil && err == nil {
			c.keep(key, values)
		}
	}()
	return read()
}

// keep makes room first: what is too old goes, and then the oldest.
func (c *valuesCache) keep(key string, values *ColumnValues) {
	now, oldest := c.now(), ""
	for other, each := range c.kept {
		if each.isOver(now) {
			delete(c.kept, other)
		} else if oldest == "" || each.at.Before(c.kept[oldest].at) {
			oldest = other
		}
	}
	if len(c.kept) >= maxKeptValues {
		delete(c.kept, oldest)
	}
	c.kept[key] = keptValues{values, now}
}
