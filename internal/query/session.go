package query

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	setupTimeout = 10 * time.Second
	lockTimeout  = 5 * time.Second

	// maxRowSize bounds the memory of one execution, since a row has to be held
	// as a whole. pgconn needs up to twice as much while the buffer grows.
	maxRowSize = 4 << 20
	// messageOverhead leaves room for messages other than rows, such as errors
	// and the description of 1,600 columns.
	messageOverhead = 256 << 10
)

// The statements below run with the search path of the role, because it is also
// that of the user's statement. They qualify every name, operator and type, as
// explained at inspect.

// The transaction needs an explicit isolation level because a serializable
// default could make a query fail that only reads.
const beginSQL = "BEGIN ISOLATION LEVEL READ COMMITTED READ ONLY"

// settingsSQL pins what changes the text of a value or bounds the execution. As
// it is a query, it also takes the transaction's snapshot, after which PostgreSQL
// no longer lets the statement make the transaction writable.
const settingsSQL = `SELECT
	pg_catalog.set_config('statement_timeout', $1, true),
	pg_catalog.set_config('lock_timeout', $2, true),
	pg_catalog.set_config('idle_in_transaction_session_timeout', '30s', true),
	pg_catalog.set_config('application_name', $3, true),
	pg_catalog.set_config('TimeZone', $4, true),
	pg_catalog.set_config('client_encoding', 'UTF8', true),
	pg_catalog.set_config('DateStyle', 'ISO, YMD', true),
	pg_catalog.set_config('IntervalStyle', 'postgres', true),
	pg_catalog.set_config('bytea_output', 'hex', true),
	pg_catalog.set_config('extra_float_digits', '1', true)`

const identitySQL = `,
	pg_catalog.set_config('` + IdentitySetting + `', $5, true)`

const typesSQL = `SELECT oid, pg_catalog.format_type(oid, NULL) FROM pg_catalog.pg_type
	WHERE oid OPERATOR(pg_catalog.=) ANY ($1::pg_catalog.oid[])`

// setupError is a failure before the user's statement was looked at.
type setupError struct{ err error }

func (e *setupError) Error() string { return "prepare the transaction: " + e.err.Error() }
func (e *setupError) Unwrap() error { return e.err }

// begin opens the transaction and prepares the statement, in one round trip.
// Nothing has run yet if it fails, so it can be repeated on another session.
func (c *conn) begin(ctx context.Context, r Request) (*pgconn.StatementDescription, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, setupTimeout, errDeadline)
	defer cancel()
	c.pg.Frontend().SetMaxBodyLen(int(min(r.Connection.ByteLimit, maxRowSize)) + messageOverhead)

	settings, values := settingsSQL, [][]byte{
		milliseconds(r.Connection.StatementTimeout),
		milliseconds(min(lockTimeout, r.Connection.StatementTimeout)),
		[]byte("plotgres " + r.ID),
		[]byte(r.Connection.TimeZone),
	}
	if r.Connection.ExposeUserIdentity {
		settings += identitySQL
		values = append(values, []byte(r.UserIdentity))
	}
	pipeline := c.pg.StartPipeline(ctx)
	pipeline.SendQueryParams(beginSQL, nil, nil, nil, nil)
	pipeline.SendQueryParams(settings, values, nil, nil, nil)
	pipeline.SendPrepare("", r.SQL, nil)
	if err := pipeline.Sync(); err != nil {
		return nil, errors.Join(&setupError{err}, pipeline.Close())
	}
	description, err := readSetup(pipeline)
	if closeErr := pipeline.Close(); err == nil {
		err = closeErr
	}
	return description, err
}

func readSetup(pipeline *pgconn.Pipeline) (*pgconn.StatementDescription, error) {
	for range 2 {
		result, err := pipeline.GetResults()
		if reader, ok := result.(*pgconn.ResultReader); ok && err == nil {
			_, err = reader.Close()
		}
		if err != nil {
			return nil, &setupError{err}
		}
	}
	result, err := pipeline.GetResults()
	if err != nil {
		return nil, err
	}
	description, ok := result.(*pgconn.StatementDescription)
	if !ok {
		return nil, fmt.Errorf("unexpected answer %T", result)
	}
	return description, nil
}

func milliseconds(d time.Duration) []byte { return strconv.AppendInt(nil, d.Milliseconds(), 10) }

// columns describes the result. The server only sends the OIDs of the types, so
// the first use of each type needs another query.
func (p *pools) columns(ctx context.Context, c *conn, description *pgconn.StatementDescription, sql string) ([]Column, error) {
	columns := make([]Column, len(description.Fields))
	var missing []string
	p.mu.Lock()
	for i, field := range description.Fields {
		name, known := c.pool.types[field.DataTypeOID]
		columns[i] = Column{Name: field.Name, TypeOID: field.DataTypeOID, Type: name}
		if !known {
			missing = append(missing, strconv.FormatUint(uint64(field.DataTypeOID), 10))
		}
	}
	p.mu.Unlock()
	if missing == nil {
		return columns, nil
	}

	result := c.pg.ExecParams(ctx, typesSQL, [][]byte{[]byte("{" + strings.Join(missing, ",") + "}")}, nil, nil, nil).Read()
	if result.Err != nil {
		return nil, &setupError{result.Err}
	}
	names := make(map[uint32]string, len(result.Rows))
	for _, row := range result.Rows {
		oid, err := strconv.ParseUint(string(row[0]), 10, 32)
		if err != nil {
			return nil, &setupError{err}
		}
		names[uint32(oid)] = string(row[1])
	}
	p.mu.Lock()
	for oid, name := range names {
		c.pool.types[oid] = name
	}
	p.mu.Unlock()
	for i := range columns {
		if columns[i].Type == "" {
			columns[i].Type = names[columns[i].TypeOID]
		}
	}
	// That query replaced the unnamed statement.
	_, err := c.pg.Prepare(ctx, "", sql, nil)
	return columns, err
}

// keepsStateSQL finds extensions with state in the server process that DISCARD
// ALL does not remove: the open connections of dblink, and the global variables
// of procedural languages such as PL/Perl and PL/Python.
const keepsStateSQL = `SELECT 1 FROM pg_catalog.pg_extension WHERE extname OPERATOR(pg_catalog.=) 'dblink'
	UNION ALL SELECT 1 FROM pg_catalog.pg_language
	WHERE lanname OPERATOR(pg_catalog.<>) ALL (ARRAY['internal', 'c', 'sql', 'plpgsql']::pg_catalog.name[])`

// reset removes every trace of an execution and reports whether the session can
// be used again.
func (c *conn) reset() bool {
	if c.pg.IsClosed() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), resetTimeout)
	defer cancel()
	for _, sql := range []string{"ROLLBACK", "DISCARD ALL"} {
		if err := c.pg.Exec(ctx, sql).Close(); err != nil {
			return false
		}
	}
	stateful := c.pg.ExecParams(ctx, keepsStateSQL, nil, nil, nil, nil).Read()
	return stateful.Err == nil && len(stateful.Rows) == 0 && c.pg.TxStatus() == 'I'
}
