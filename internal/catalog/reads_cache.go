package catalog

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/server"
)

const (
	// readsKept is how long the answer about a query counts, unless somebody reads the schema again. A view that was
	// changed in the database is noticed after that.
	readsKept = 5 * time.Minute
	// readsRetried is the same for an answer that can be another one in a moment.
	readsRetried = 30 * time.Second
	// readsAtOnce is how long one request asks the database. Others go on where it stopped.
	readsAtOnce = 10 * time.Second
	// maxKeptRelations are those of all queries together, about 5 MB.
	maxKeptRelations = 50_000
)

// readsCache keeps what queries read, by the connection as cacheKey names it.
type readsCache struct {
	mu    sync.Mutex
	known map[string]*knownReads
}

type knownReads struct {
	// asking has room for one request, so that others wait and then find its answers.
	asking  chan struct{}
	answers map[[sha256.Size]byte]readsAnswer
}

type readsAnswer struct {
	reads Reads
	until time.Time
}

func newReadsCache() *readsCache { return &readsCache{known: map[string]*knownReads{}} }

// forget also keeps the answers of a request that is asking now from being used.
func (c *readsCache) forget(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.known, key)
}

func (c *readsCache) of(key string) *knownReads {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := c.known[key]
	if k == nil {
		k = &knownReads{asking: make(chan struct{}, 1), answers: map[[sha256.Size]byte]readsAnswer{}}
		c.known[key] = k
	}
	return k
}

// find fills in what is known, and returns the indexes of the rest.
func (c *readsCache) find(k *knownReads, hashes [][sha256.Size]byte, found []Reads) (missing []int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, hash := range hashes {
		if answer, ok := k.answers[hash]; ok && time.Now().Before(answer.until) {
			found[i] = answer.reads
		} else {
			missing = append(missing, i)
		}
	}
	return missing
}

// store keeps the answers. What the time was too short for is not kept, so that the next request asks about it, unless
// the database failed.
func (c *readsCache) store(k *knownReads, hashes [][sha256.Size]byte, missing []int, answers []Reads, failed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for i, reads := range answers {
		if !reads.asked && !failed {
			continue
		}
		kept := readsKept
		if reads.Doubt == DoubtUnavailable || reads.Doubt == DoubtFailed {
			kept = readsRetried
		}
		k.answers[hashes[missing[i]]] = readsAnswer{reads, now.Add(kept)}
	}
	total := 0
	for key, other := range c.known {
		for hash, answer := range other.answers {
			if now.After(answer.until) {
				delete(other.answers, hash)
				continue
			}
			total += 1 + len(answer.reads.Relations)
		}
		if len(other.answers) == 0 && len(other.asking) == 0 {
			delete(c.known, key)
		}
	}
	if total > maxKeptRelations { // Rare, and the next request asks again.
		c.known = map[string]*knownReads{}
	}
}

// Reads tells what queries on a connection read, see LoadReads. It asks the database only about those that nobody asked about in the
// last minutes. What it cannot find out is a Doubt and not an error. The caller checks the access of the user, and
// that they may see the names of tables.
func (s *Service) Reads(r *http.Request, connectionID string, queries [][]string) ([]Reads, error) {
	if len(queries) == 0 {
		return nil, nil
	}
	ctx := r.Context()
	connection, err := s.connections.Load(ctx, connectionID)
	if err != nil {
		return nil, err
	}
	hashes := make([][sha256.Size]byte, len(queries))
	for i, ways := range queries {
		hashes[i] = sha256.Sum256(fmt.Appendf(nil, "%q", ways))
	}
	found := make([]Reads, len(queries))
	known := s.reads.of(cacheKey(connection))
	if len(s.reads.find(known, hashes, found)) == 0 {
		return found, nil
	}
	select {
	case known.asking <- struct{}{}:
		defer func() { <-known.asking }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	missing := s.reads.find(known, hashes, found)
	if len(missing) == 0 {
		return found, nil
	}
	asked := make([][]string, len(missing))
	answers := make([]Reads, len(missing))
	for i, at := range missing {
		asked[i], answers[i].Doubt = queries[at], DoubtUnavailable
	}
	err = s.queries.Borrow(ctx, server.CurrentUser(ctx).Principal(), connection, func(ctx context.Context, pg *pgconn.PgConn) error {
		loaded, err := LoadReads(ctx, pg, asked, time.Now().Add(readsAtOnce))
		answers = loaded
		return err
	})
	if ctx.Err() != nil {
		return nil, ctx.Err() // Nobody is left to read it.
	}
	if err != nil {
		s.logger.LogAttrs(ctx, slog.LevelWarn, "tables of queries not found", append(server.RequestAttrs(ctx),
			slog.String("connection_id", connectionID), slog.Any("error", err))...)
	}
	s.reads.store(known, hashes, missing, answers, err != nil)
	for i, at := range missing {
		found[at] = answers[i]
	}
	return found, nil
}
