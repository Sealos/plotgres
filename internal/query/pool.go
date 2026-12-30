package query

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"
	"github.com/jackc/pgx/v5/pgproto3"

	"github.com/Sealos/plotgres/internal/guard"
	"github.com/Sealos/plotgres/internal/pgdial"
)

const (
	openTimeout  = 15 * time.Second
	closeTimeout = 2 * time.Second
	resetTimeout = 5 * time.Second
	// cancelTimeout is how long a server may take to obey a cancel request
	// before its connection is given up.
	cancelTimeout = 5 * time.Second
)

// conn is one session on a data server, used by one execution at a time.
type conn struct {
	pg    *pgconn.PgConn
	input *messageTracker
	// canceled is set when a cancel request for this session was sent.
	canceled *atomic.Bool
	pool     *pool
	opened   time.Time
	idle     time.Time // when it was last returned
	reused   bool
	// refused is set when the database does not accept the signature of an identity any more.
	refused bool
	// backend is where the last execution ran.
	backend backend
}

// pool holds the idle connections of one connection record and one version of
// its settings.
type pool struct {
	id       string
	target   pgdial.Target
	identity bool
	key      string // the ID of the IdentityKey
	programs bool
	idle     []*conn // the most recently used is last
	inUse    int
	max      int
	retired  bool

	// types caches the names of data types by their OID, since typesSince.
	types      map[uint32]typeName
	typesSince time.Time
	// postgis is what the role can use of PostGIS, by its schema. It is as old as types.
	postgis map[string]postgis
}

func (p *pool) serves(c Connection) bool {
	return p.identity == c.ExposeUserIdentity && p.key == c.IdentityKey.id && p.programs == c.AllowServerPrograms && p.target.Equal(c.Target)
}

// pools does not limit how many connections are in use, because the limiter
// admits no more executions than there may be connections. It only has to close
// idle ones to stay within the total.
type pools struct {
	dialer         *pgdial.Dialer
	metadataSystem func(context.Context) (string, error)
	metadata       Metadata
	guard          *guard.Guard
	max            int
	idleTimeout    time.Duration
	// maxLifetime makes the access check happen again, because privileges change.
	maxLifetime time.Duration
	// typeLifetime is how long a renamed type can have its old name.
	typeLifetime time.Duration

	mu     sync.Mutex
	byID   map[string]*pool
	used   map[string]int // sessions in use by the ID of their connection
	open   int            // sessions in use or idle
	closed bool
}

// get returns an idle connection, or opens one. With fresh it always opens one.
func (p *pools) get(ctx context.Context, c Connection, fresh bool) (*conn, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, ErrClosed
	}
	var discarded []*conn
	current := p.byID[c.ID]
	if current == nil || !current.serves(c) {
		discarded = p.retire(c.ID)
		current = &pool{id: c.ID, target: c.Target, identity: c.ExposeUserIdentity, key: c.IdentityKey.id, programs: c.AllowServerPrograms}
		p.byID[c.ID] = current
	}
	current.max = c.MaxConnections
	current.inUse++
	p.used[c.ID]++
	if fresh {
		// The caller found a dead connection, so the others are suspect.
		discarded = append(discarded, current.idle...)
		current.idle = nil
	}
	for len(current.idle) > 0 {
		last := len(current.idle) - 1
		found := current.idle[last]
		current.idle = current.idle[:last]
		// closeExpired is late if the host stopped the program in the meantime.
		if time.Since(found.opened) >= p.maxLifetime || time.Since(found.idle) >= p.idleTimeout {
			discarded = append(discarded, found)
			continue
		}
		discarded = append(discarded, p.takeExcess(current, current.max)...)
		p.mu.Unlock()
		p.close(discarded)
		found.reused = true
		return found, nil
	}
	p.open++
	discarded = append(discarded, p.takeExcess(current, current.max)...)
	if p.open-len(discarded) > p.max {
		discarded = append(discarded, p.takeOldestIdle()...)
	}
	p.mu.Unlock()
	p.close(discarded)

	var opened *conn
	defer func() {
		if opened == nil {
			p.mu.Lock()
			p.open--
			p.leave(current)
			p.mu.Unlock()
		}
	}()
	opened, err := p.connect(ctx, c)
	if err != nil {
		return nil, err
	}
	opened.pool = current
	return opened, nil
}

// reserve makes room for a session outside the pools and counts it. id is empty
// if it does not belong to a connection record.
func (p *pools) reserve(id string, most int) (release func(), err error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, ErrClosed
	}
	p.used[id]++
	p.open++
	var discarded []*conn
	if own := p.byID[id]; own != nil {
		discarded = p.takeExcess(own, most)
	}
	if p.open-len(discarded) > p.max {
		discarded = append(discarded, p.takeOldestIdle()...)
	}
	p.mu.Unlock()
	p.close(discarded)
	return func() {
		p.mu.Lock()
		p.open--
		p.unuse(id)
		p.mu.Unlock()
	}, nil
}

func (p *pools) unuse(id string) {
	if p.used[id]--; p.used[id] == 0 {
		delete(p.used, id)
	}
}

// put returns a connection after use. One that is not usable is closed.
func (p *pools) put(c *conn, usable bool) {
	p.mu.Lock()
	keep := usable && !p.closed && !c.pool.retired && time.Since(c.opened) < p.maxLifetime &&
		p.used[c.pool.id]+len(c.pool.idle) <= c.pool.max // It still counts as used.
	if keep {
		c.idle = time.Now()
		c.pool.idle = append(c.pool.idle, c)
	}
	p.leave(c.pool)
	p.mu.Unlock()
	if !keep {
		p.close([]*conn{c})
	}
}

// leave ends one use of a pool. An empty pool is forgotten, with its password.
func (p *pools) leave(used *pool) {
	used.inUse--
	p.unuse(used.id)
	p.forgetIfEmpty(used)
}

func (p *pools) forgetIfEmpty(empty *pool) {
	if empty.inUse == 0 && len(empty.idle) == 0 && p.byID[empty.id] == empty {
		delete(p.byID, empty.id)
	}
}

// retire makes a pool close its connections as they are returned, and hands
// over the idle ones.
func (p *pools) retire(id string) []*conn {
	old := p.byID[id]
	if old == nil {
		return nil
	}
	delete(p.byID, id)
	old.retired = true
	idle := old.idle
	old.idle = nil
	return idle
}

func (p *pools) takeOldestIdle() []*conn {
	var oldest *pool
	for _, candidate := range p.byID {
		if len(candidate.idle) > 0 && (oldest == nil || candidate.idle[0].idle.Before(oldest.idle[0].idle)) {
			oldest = candidate
		}
	}
	if oldest == nil {
		return nil
	}
	return p.takeOldest(oldest)
}

// takeExcess takes idle connections until those of the record are at most most,
// which can be fewer than when they were opened.
func (p *pools) takeExcess(from *pool, most int) []*conn {
	var taken []*conn
	for len(from.idle) > 0 && p.used[from.id]+len(from.idle) > most {
		taken = append(taken, p.takeOldest(from)...)
	}
	return taken
}

func (p *pools) takeOldest(from *pool) []*conn {
	taken := from.idle[0]
	from.idle = from.idle[1:]
	p.forgetIfEmpty(from)
	return []*conn{taken}
}

// closeExpired closes connections that were idle for long or are old.
func (p *pools) closeExpired(now time.Time) {
	var expired []*conn
	p.mu.Lock()
	for _, candidate := range p.byID {
		var kept []*conn
		for _, c := range candidate.idle {
			if now.Sub(c.idle) >= p.idleTimeout || now.Sub(c.opened) >= p.maxLifetime {
				expired = append(expired, c)
			} else {
				kept = append(kept, c)
			}
		}
		candidate.idle = kept
		p.forgetIfEmpty(candidate)
	}
	p.mu.Unlock()
	p.close(expired)
}

func (p *pools) closeConnection(id string) {
	p.mu.Lock()
	idle := p.retire(id)
	p.mu.Unlock()
	p.close(idle)
}

func (p *pools) closeAll() {
	var idle []*conn
	p.mu.Lock()
	p.closed = true
	for id := range p.byID {
		idle = append(idle, p.retire(id)...)
	}
	p.mu.Unlock()
	p.close(idle)
}

// close ends connections and waits until their sockets are closed.
func (p *pools) close(connections []*conn) {
	var wg sync.WaitGroup
	for _, c := range connections {
		wg.Go(p.guard.Wrap(func() { closeSession(c.pg) }))
	}
	wg.Wait()
	p.mu.Lock()
	p.open -= len(connections)
	p.mu.Unlock()
}

func closeSession(pg *pgconn.PgConn) {
	ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
	defer cancel()
	_ = pg.Close(ctx)
	// After a failure pgconn is already closing it in the background. It can wait
	// 15 seconds for an answer to its own cancel request, which has another socket.
	// Nothing depends on that, so it is left to end by itself.
	select {
	case <-pg.CleanupDone():
	case <-ctx.Done():
		_ = pg.Conn().Close()
	}
}

// connect opens a session and refuses it if its role can do too much.
func (p *pools) connect(ctx context.Context, c Connection) (*conn, error) {
	return p.connectWith(ctx, c, func(ctx context.Context, in inspector) error { return in.refusal(ctx, c, p.metadataSystem) })
}

// connectWith opens a session if examine returns no error. Only Rights uses another one than refusal, for a session
// that nobody gets.
func (p *pools) connectWith(ctx context.Context, c Connection, examine func(context.Context, inspector) error) (*conn, error) {
	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()
	cfg, err := p.dialer.Config(c.Target)
	if err != nil {
		return nil, err
	}
	canceled := new(atomic.Bool)
	cfg.BuildContextWatcherHandler = func(pg *pgconn.PgConn) ctxwatch.Handler {
		return &canceler{pgconn.CancelRequestContextWatcherHandler{Conn: pg, DeadlineDelay: cancelTimeout}, canceled}
	}
	var input *messageTracker
	cfg.BuildFrontend = func(r io.Reader, w io.Writer) *pgproto3.Frontend {
		input = &messageTracker{source: r}
		return pgproto3.NewFrontend(input, w)
	}
	pg, err := pgconn.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, pgdial.Categorize(err)
	}
	accepted := false
	defer func() {
		if !accepted {
			closeSession(pg)
		}
	}()
	err = inspect(ctx, pg, p.metadata, examine)
	if err == nil && canceled.Load() {
		err = ctx.Err() // The request is on its way and would stop the first query.
	}
	if err != nil {
		return nil, accessError(err)
	}
	accepted = true
	return &conn{pg: pg, input: input, canceled: canceled, opened: time.Now()}, nil
}

// canceler sends cancel requests and remembers that it did.
type canceler struct {
	pgconn.CancelRequestContextWatcherHandler
	sent *atomic.Bool
}

func (c *canceler) HandleCancel(ctx context.Context) {
	c.sent.Store(true)
	c.CancelRequestContextWatcherHandler.HandleCancel(ctx)
}

// accessError keeps a refusal and turns other failures of the access check into
// connection errors, because they are not about anyone's SQL.
func accessError(err error) error {
	if refused, ok := err.(*RefusedError); ok { //nolint:errorlint // Never wrapped.
		return refused
	}
	if errors.As(err, new(*pgconn.PgError)) || errors.Is(err, errUnwanted) {
		return pgdial.NewError(pgdial.Unchecked, err)
	}
	return pgdial.Categorize(err)
}
