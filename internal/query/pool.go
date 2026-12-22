package query

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"
	"github.com/jackc/pgx/v5/pgproto3"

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
	pg     *pgconn.PgConn
	input  *messageTracker
	pool   *pool
	opened time.Time
	idle   time.Time // when it was last returned
	reused bool
}

// pool holds the idle connections of one connection record and one version of
// its settings.
type pool struct {
	id       string
	target   pgdial.Target
	identity bool
	idle     []*conn // the most recently used is last
	inUse    int
	max      int
	retired  bool

	// types caches the names of data types by their OID.
	types map[uint32]string
}

func (p *pool) serves(c Connection) bool {
	return p.identity == c.ExposeUserIdentity && p.target.Equal(c.Target)
}

// pools does not limit how many connections are in use, because the limiter
// admits no more executions than there may be connections. It only has to close
// idle ones to stay within the total.
type pools struct {
	dialer         *pgdial.Dialer
	metadataSystem func(context.Context) (string, error)
	max            int
	idleTimeout    time.Duration
	// maxLifetime makes the access check happen again, because privileges change.
	maxLifetime time.Duration

	mu     sync.Mutex
	byID   map[string]*pool
	open   int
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
		current = &pool{id: c.ID, target: c.Target, identity: c.ExposeUserIdentity, types: make(map[uint32]string)}
		p.byID[c.ID] = current
	}
	current.max = c.MaxConnections
	current.inUse++
	if fresh {
		// The caller found a dead connection, so the others are suspect.
		discarded = append(discarded, current.idle...)
		current.idle = nil
	}
	for len(current.idle) > 0 {
		last := len(current.idle) - 1
		found := current.idle[last]
		current.idle = current.idle[:last]
		if time.Since(found.opened) >= p.maxLifetime {
			discarded = append(discarded, found)
			continue
		}
		p.mu.Unlock()
		p.close(discarded)
		found.reused = true
		return found, nil
	}
	p.open++
	if p.open-len(discarded) > p.max {
		discarded = append(discarded, p.takeOldestIdle()...)
	}
	p.mu.Unlock()
	p.close(discarded)

	opened, err := p.connect(ctx, c.Target, c.ExposeUserIdentity)
	if err != nil {
		p.mu.Lock()
		p.open--
		p.leave(current)
		p.mu.Unlock()
		return nil, err
	}
	opened.pool = current
	return opened, nil
}

// put returns a connection after use. One that is not usable is closed.
func (p *pools) put(c *conn, usable bool) {
	p.mu.Lock()
	keep := usable && !p.closed && !c.pool.retired && time.Since(c.opened) < p.maxLifetime && len(c.pool.idle) < c.pool.max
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
	taken := oldest.idle[0]
	oldest.idle = oldest.idle[1:]
	p.forgetIfEmpty(oldest)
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
		wg.Go(func() { closeSession(c.pg) })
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
	// After a failure pgconn is already closing it in the background, for at most
	// 15 seconds.
	<-pg.CleanupDone()
}

// connect opens a session and refuses it if its role can do too much.
func (p *pools) connect(ctx context.Context, target pgdial.Target, exposesIdentity bool) (*conn, error) {
	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()
	cfg, err := p.dialer.Config(target)
	if err != nil {
		return nil, err
	}
	cfg.BuildContextWatcherHandler = func(pg *pgconn.PgConn) ctxwatch.Handler {
		return &pgconn.CancelRequestContextWatcherHandler{Conn: pg, DeadlineDelay: cancelTimeout}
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
	err = inspect(ctx, pg, func(in inspector) error { return in.refusal(ctx, exposesIdentity, p.metadataSystem) })
	if err != nil {
		closeSession(pg)
		return nil, accessError(err)
	}
	return &conn{pg: pg, input: input, opened: time.Now()}, nil
}

// accessError keeps a refusal and turns other failures of the access check into
// connection errors, because they are not about anyone's SQL.
func accessError(err error) error {
	if refused, ok := err.(*RefusedError); ok { //nolint:errorlint // Never wrapped.
		return refused
	}
	if errors.As(err, new(*pgconn.PgError)) {
		return pgdial.NewError(pgdial.Unchecked, err)
	}
	return pgdial.Categorize(err)
}
