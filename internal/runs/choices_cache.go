package runs

import (
	"crypto/sha256"
	"fmt"
	"sync"
	"time"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	// listTime is how long a list is kept. It is there for somebody who opens a list again, or types
	// in its search.
	listTime     = 2 * time.Minute
	maxListBytes = 16 << 20 // of all lists together
	listOverhead = 512
)

// listCache keeps lists for a short time, each for the person who loaded it.
type listCache struct {
	mu    sync.Mutex
	bytes int
	byKey map[string]*keptList
	now   func() time.Time
}

type keptList struct {
	list *loadedList
	at   time.Time
}

func newListCache() *listCache {
	return &listCache{byKey: map[string]*keptList{}, now: time.Now}
}

// listKey is the same only for the same person or public link, who runs the same query with the
// same values and the same settings of the connection. The type decides which values fit.
func listKey(user server.User, c query.Connection, j job, l *loadedList, p parameters.Parameter) string {
	hash := sha256.New()
	password := c.Target.Password.Reveal()
	c.Target.Password = config.Secret{}
	_, _ = fmt.Fprintf(hash, "%q %q %#v %q %q %q %q %q %d %t", user.Principal(), identityOf(user), c, password, j.kind, l.value, l.label, p.Type, l.limit, l.byPlace)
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

func (c *listCache) find(key string) *loadedList {
	c.mu.Lock()
	defer c.mu.Unlock()
	known := c.byKey[key]
	if known == nil || c.now().Sub(known.at) >= listTime {
		return nil
	}
	return known.list
}

func (c *listCache) keep(key string, l *loadedList) {
	l.seen, l.fits = nil, nil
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
