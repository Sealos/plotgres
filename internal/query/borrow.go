package query

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5/pgconn"
)

type backgroundKey struct{}

// InBackground marks work that nobody waits for, for Borrow. It has the rules of
// Request.Background.
func InBackground(ctx context.Context) context.Context {
	return context.WithValue(ctx, backgroundKey{}, true)
}

// IsBackground reports whether ctx is one of InBackground.
func IsBackground(ctx context.Context) bool {
	background, _ := ctx.Value(backgroundKey{}).(bool)
	return background
}

// Borrow lends a session to Plotgres itself, for example to describe the
// database. Unlike Execute it does not protect the session: use must run only
// statements of Plotgres, never SQL that a person wrote, which PostgreSQL may only parse, and end its own
// transaction. If it reads rows for somebody and not only the system catalogs, it calls
// Connection.ApplySettings in that transaction. It must only read, because it is called again if a session that
// was idle turns out to be dead.
//
// The session counts within the limits of the connection, and as one of those that the
// principal has there, but it is lent also if they have their share. Several people can
// wait for what it reads. Its statement timeout
// applies to each statement, whatever the role has, and the whole call can take a
// little longer. The error is one of those of Execute.
func (m *Manager) Borrow(ctx context.Context, principal string, c Connection, use func(context.Context, *pgconn.PgConn) error) error {
	if err := c.validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	end, err := m.start("borrow "+rand.Text(), &execution{cancel: cancel})
	if err != nil {
		return err
	}
	defer end()
	within, _ := ctx.Value(executionKey{}).(*Execution)
	background := IsBackground(ctx)
	demands := []demand{
		{principalConnection(principal, c), math.MaxInt},
		{limitKey{LimitConnection, c.ID}, c.MaxConnections},
		{limitKey{LimitTotal, ""}, m.options.MaxTotal},
	}
	if background {
		demands = append(demands, m.backgroundDemands(c)...)
	}
	place, err := m.limits.acquire(ctx, m.patience(), claim{principal, demands, background, within.turn()}, nil)
	if err != nil {
		return waitError(ctx, err)
	}
	defer place.release()

	for fresh := false; ; fresh = true {
		session, err := m.pools.get(ctx, c, fresh)
		if err != nil {
			return classifySetup(ctx, err)
		}
		dead, err := m.lend(ctx, c, session, use)
		// After the time limit the session is lost too, if the server does not react. But then
		// it was not dead from the start, and another attempt would take as long again.
		if err == nil || !session.reused || !dead || ctx.Err() != nil || errors.Is(err, ErrTimedOut) {
			return err
		}
	}
}

// lend calls use with a session and returns the session to its pool. dead means
// that the session was lost.
func (m *Manager) lend(ctx context.Context, c Connection, session *conn, use func(context.Context, *pgconn.PgConn) error) (dead bool, err error) {
	usable := false
	// Also after a panic in use.
	defer func() { m.pools.put(session, usable) }()
	limited, stop := context.WithTimeoutCause(ctx, c.StatementTimeout+deadlineGrace, errDeadline)
	defer stop()
	settle := abandonLater(limited, session.pg)
	settled := false
	defer func() {
		if !settled {
			settle()
		}
	}()

	session.input.statusBytes = 0
	// An earlier query of this session can have left a lower limit.
	session.pg.Frontend().SetMaxBodyLen(maxRowSize + messageOverhead)
	// The end of the call resets it with everything else.
	if err = session.pg.Exec(limited, fmt.Sprintf("SET statement_timeout = %d", c.StatementTimeout.Milliseconds())).Close(); err == nil {
		err = use(limited, session.pg)
	}
	refused := new(RefusedError)
	if signature := refusedSignature(err); signature != nil && c.signs() {
		err = signature
	}
	if errors.As(err, &refused) {
		err = refused
	} else if err != nil {
		err = classify(limited, err)
		if sql := new(SQLError); errors.As(err, &sql) && sql.SQLState == queryCanceled {
			sql.timedOut = true // Nobody else knows of these statements.
		}
	}
	dead = session.pg.IsClosed()
	usable = session.reset() && refused.Reason == ""
	settled = true
	usable = settle() && usable
	return dead, err
}
