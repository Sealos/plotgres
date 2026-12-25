package query

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	// endTimeout is how long Plotgres tries to end a statement that ignored a cancel
	// request, for example while the server cannot be reached.
	endTimeout = time.Minute
	endAttempt = 10 * time.Second
	endPoll    = 20 * time.Millisecond
	// maxEndPause is the longest pause between two attempts.
	maxEndPause = 5 * time.Second
)

// backend is where a transaction runs. PostgreSQL gives the identifier of a process
// that ended to another one, and behind a pooler the next transaction of somebody else
// can have the same process. So only both together say which one is meant.
type backend struct {
	pid         string
	transaction string // when it began, in seconds
}

// backendSQL are the columns that fill a backend, for the transaction that runs it.
const backendSQL = `pg_catalog.pg_backend_pid(), EXTRACT(epoch FROM pg_catalog.transaction_timestamp())`

// endSQL ends that transaction with its process, which a statement cannot prevent. It
// returns when the process began. A role may end its own processes. The function must not be
// a condition: PostgreSQL could then call it for other rows too.
const endSQL = `SELECT EXTRACT(epoch FROM backend_start), pg_catalog.pg_terminate_backend(pid) FROM pg_catalog.pg_stat_activity
	WHERE pid OPERATOR(pg_catalog.=) $1::pg_catalog.int4
		AND EXTRACT(epoch FROM xact_start)::pg_catalog.text OPERATOR(pg_catalog.=) $2::pg_catalog.text`

// goneSQL returns a row until that process is gone, which is a moment after its transaction ended.
const goneSQL = `SELECT '' FROM pg_catalog.pg_stat_activity
	WHERE pid OPERATOR(pg_catalog.=) $1::pg_catalog.int4
		AND EXTRACT(epoch FROM backend_start)::pg_catalog.text OPERATOR(pg_catalog.=) $2::pg_catalog.text`

// backendOf reads the first two columns of settings. It is empty if they are not there.
func backendOf(row [][]byte) backend {
	if len(row) < 2 {
		return backend{}
	}
	return backend{pid: string(row[0]), transaction: string(row[1])}
}

// end makes sure that the server does not run b any more, after its connection was given
// up. PostgreSQL does not notice a closed socket while it calculates or waits, and PL/pgSQL
// can catch a cancel request. The caller keeps its slot until then.
func (m *Manager) end(c Connection, b backend) {
	if b.pid == "" {
		return // It did not get as far as the statement of the user.
	}
	ctx, cancel := context.WithTimeout(context.Background(), endTimeout)
	defer cancel()
	for pause := 100 * time.Millisecond; m.tryEnd(ctx, c, b) != nil; pause = min(2*pause, maxEndPause) {
		select {
		case <-time.After(pause):
		case <-ctx.Done():
			return
		case <-m.stop: // One attempt has to be enough then.
			return
		}
	}
}

func (m *Manager) tryEnd(ctx context.Context, c Connection, b backend) error {
	ctx, cancel := context.WithTimeout(ctx, endAttempt)
	defer cancel()
	leave, err := m.pools.reserve(c.ID, c.MaxConnections)
	if err != nil {
		return err
	}
	defer leave()
	// Without the checks of an ordinary session, because it runs nothing else, and has to
	// work also if the role may do too much by now.
	config, err := m.options.Dialer.Config(c.Target)
	if err != nil {
		return err
	}
	session, err := pgconn.ConnectConfig(ctx, config)
	if err != nil {
		return err
	}
	defer closeSession(session)
	ended, err := ownQuery(ctx, session, endSQL, 2, 1, b.pid, b.transaction)
	if err != nil || len(ended) == 0 {
		return err
	}
	for {
		rows, err := ownQuery(ctx, session, goneSQL, 1, 1, b.pid, ended[0][0])
		if err != nil || len(rows) == 0 {
			return err
		}
		select {
		case <-time.After(endPoll):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
