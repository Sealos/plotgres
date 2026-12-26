package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const maxAttempts = 3

const (
	beginChange   = "BEGIN ISOLATION LEVEL READ COMMITTED READ WRITE"
	beginSnapshot = "BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY"
)

// InTx runs f in a transaction. It overrides the database's default isolation:
// code that locks rows relies on each statement seeing what was committed while
// the previous one waited, and a stricter level would fail instead.
//
// f runs again if PostgreSQL ended its transaction to resolve a deadlock, so it
// must not have effects elsewhere that cannot be repeated.
//
// If f begins with a batch, the transaction begins in the same round trip. With SendLast it also ends in one.
func InTx(ctx context.Context, pool *pgxpool.Pool, f func(pgx.Tx) error) error {
	for attempt := 1; ; attempt++ {
		err := inTransaction(ctx, pool, beginChange, f)
		deadlock := new(pgconn.PgError)
		if attempt == maxAttempts || !errors.As(err, &deadlock) || deadlock.Code != "40P01" { // deadlock_detected
			return err
		}
	}
}

// InSnapshot runs f in a transaction where every statement sees the same state
// of the database. It is for reading something that is spread over tables.
func InSnapshot(ctx context.Context, pool *pgxpool.Pool, f func(pgx.Tx) error) error {
	return inTransaction(ctx, pool, beginSnapshot, f)
}

// Change runs one statement that changes something, as InTx would, in one round trip.
func Change(ctx context.Context, pool *pgxpool.Pool, sql string, args ...any) error {
	return InTx(ctx, pool, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		batch.Queue(sql, args...)
		return SendLast(ctx, tx, batch)
	})
}

// Unhurried queues that the transaction does not wait until the disk has it. Everybody sees it at once, also the other
// instances. Only if PostgreSQL crashes, what was committed in the last moment can be gone, as a whole and never in part. It
// is for records that nobody relies on after a crash, such as that a query runs.
func Unhurried(batch *pgx.Batch) { batch.Queue("SET LOCAL synchronous_commit = off") }

// SendLast sends what is last in a transaction of InTx or InSnapshot, and ends the transaction in the same round
// trip. Nothing can use tx afterwards. The functions of the queued statements have run when it returns. If one of
// the statements fails, none of the transaction stays. An error that f finds in the answers is too late to undo a
// change, so for changes the statements themselves have to know.
func SendLast(ctx context.Context, tx pgx.Tx, batch *pgx.Batch) error {
	t, ok := tx.(*transaction)
	if ok {
		batch.Queue("COMMIT")
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return err
	}
	if ok {
		t.ended = true
	}
	return nil
}

func inTransaction(ctx context.Context, pool *pgxpool.Pool, begin string, f func(pgx.Tx) error) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	t := &transaction{conn: conn.Conn(), begin: begin}
	defer func() { _ = t.Rollback(ctx) }() // It does nothing after a commit. After a panic it is needed.
	if err := f(t); err != nil {
		return err
	}
	if t.failed != nil {
		return t.failed
	}
	if t.ended {
		return nil
	}
	return t.Commit(ctx)
}

// transaction is a pgx.Tx that begins only with its first statement.
type transaction struct {
	conn  *pgx.Conn
	begin string
	begun bool
	ended bool
	// failed is why it could not begin. The next statement then finds the connection closed, so that nothing runs
	// outside of a transaction.
	failed     error
	savepoints int
}

// start is called before every statement.
func (t *transaction) start(ctx context.Context) {
	if !t.begun {
		t.begun = true
		if _, err := t.conn.Exec(ctx, t.begin); err != nil {
			t.failed = fmt.Errorf("begin a transaction: %w", err)
		}
	}
	if t.failed != nil {
		_ = t.conn.Close(ctx)
	}
}

// SendBatch implements pgx.Tx.
func (t *transaction) SendBatch(ctx context.Context, batch *pgx.Batch) pgx.BatchResults {
	if t.begun {
		t.start(ctx)
		return t.conn.SendBatch(ctx, batch)
	}
	t.begun = true
	with := &pgx.Batch{}
	with.Queue(t.begin)
	batch.QueuedQueries = append(with.QueuedQueries, batch.QueuedQueries...)
	results := t.conn.SendBatch(ctx, batch)
	if _, err := results.Exec(); err != nil {
		// Nothing of the batch ran: without the first statement, PostgreSQL skips the others.
		t.failed = fmt.Errorf("begin a transaction: %w", err)
	}
	return results
}

// Exec implements pgx.Tx.
func (t *transaction) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	t.start(ctx)
	return t.conn.Exec(ctx, sql, args...)
}

// Query implements pgx.Tx.
func (t *transaction) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	t.start(ctx)
	return t.conn.Query(ctx, sql, args...)
}

// QueryRow implements pgx.Tx.
func (t *transaction) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	t.start(ctx)
	return t.conn.QueryRow(ctx, sql, args...)
}

// CopyFrom implements pgx.Tx.
func (t *transaction) CopyFrom(ctx context.Context, table pgx.Identifier, columns []string, rows pgx.CopyFromSource) (int64, error) {
	t.start(ctx)
	return t.conn.CopyFrom(ctx, table, columns, rows)
}

// Prepare implements pgx.Tx.
func (t *transaction) Prepare(ctx context.Context, name, sql string) (*pgconn.StatementDescription, error) {
	t.start(ctx)
	return t.conn.Prepare(ctx, name, sql)
}

// LargeObjects implements pgx.Tx. Plotgres has none.
func (*transaction) LargeObjects() pgx.LargeObjects { panic("large objects are not supported") }

// Conn implements pgx.Tx.
func (t *transaction) Conn() *pgx.Conn {
	t.start(context.Background())
	return t.conn
}

// Commit implements pgx.Tx.
func (t *transaction) Commit(ctx context.Context) error {
	if t.ended {
		return pgx.ErrTxClosed
	}
	t.ended = true
	if !t.begun {
		return nil
	}
	tag, err := t.conn.Exec(ctx, "COMMIT")
	if err != nil {
		if t.conn.PgConn().TxStatus() != 'I' {
			_ = t.conn.Close(ctx) // Whether it was committed is not known.
		}
		return err
	}
	if tag.String() == "ROLLBACK" { // A statement had failed, and f did not say so.
		return pgx.ErrTxCommitRollback
	}
	return nil
}

// Rollback implements pgx.Tx.
func (t *transaction) Rollback(ctx context.Context) error {
	if t.ended {
		return pgx.ErrTxClosed
	}
	t.ended = true
	if !t.begun || t.conn.IsClosed() || t.conn.PgConn().TxStatus() == 'I' {
		return nil
	}
	if _, err := t.conn.Exec(ctx, "ROLLBACK"); err != nil {
		_ = t.conn.Close(ctx) // PostgreSQL then does it.
		return err
	}
	return nil
}

// Begin implements pgx.Tx, with a savepoint.
func (t *transaction) Begin(ctx context.Context) (pgx.Tx, error) {
	t.savepoints++
	s := &savepoint{transaction: t, name: fmt.Sprintf("savepoint_%d", t.savepoints)}
	if _, err := t.Exec(ctx, "SAVEPOINT "+s.name); err != nil {
		return nil, err
	}
	return s, nil
}

type savepoint struct {
	*transaction
	name  string
	ended bool
}

func (s *savepoint) end(ctx context.Context, sql string) error {
	if s.ended {
		return pgx.ErrTxClosed
	}
	s.ended = true
	_, err := s.Exec(ctx, sql+s.name)
	return err
}

// Commit implements pgx.Tx.
func (s *savepoint) Commit(ctx context.Context) error { return s.end(ctx, "RELEASE SAVEPOINT ") }

// Rollback implements pgx.Tx.
func (s *savepoint) Rollback(ctx context.Context) error { return s.end(ctx, "ROLLBACK TO SAVEPOINT ") }
