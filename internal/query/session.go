package query

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/readable"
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

// settingsSQL pins what changes the text of a value, bounds the execution, or decides
// where strings end, on which package parameters relies. As
// it is a query, it also takes the transaction's snapshot, after which PostgreSQL
// no longer lets the statement make the transaction writable.
const settingsSQL = `SELECT ` + backendSQL + `,
	pg_catalog.set_config('statement_timeout', $1, true),
	pg_catalog.set_config('lock_timeout', $2, true),
	pg_catalog.set_config('idle_in_transaction_session_timeout', '30s', true),
	pg_catalog.set_config('application_name', $3, true),
	pg_catalog.set_config('TimeZone', $4, true),
	pg_catalog.set_config('client_encoding', 'UTF8', true),
	pg_catalog.set_config('DateStyle', 'ISO, YMD', true),
	pg_catalog.set_config('IntervalStyle', 'postgres', true),
	pg_catalog.set_config('bytea_output', 'hex', true),
	pg_catalog.set_config('extra_float_digits', '1', true),
	pg_catalog.set_config('standard_conforming_strings', 'on', true)`

const plainSettingSQL = `,
	pg_catalog.set_config('` + IdentitySetting + `', $5, true)`

// clockSQL is another statement than the settings, because its answer needs their time zone.
const clockSQL = "SELECT pg_catalog.clock_timestamp()"

// typesSQL returns the names of types. Those of PostGIS have the schema of the extension in a column of their own,
// because it can be any, and an extension can only be recognised by what belongs to it.
const typesSQL = `SELECT t.oid, CASE WHEN places.nspname IS NULL THEN pg_catalog.format_type(t.oid, NULL) ELSE t.typname::pg_catalog.text END, places.nspname
	FROM pg_catalog.pg_type t LEFT JOIN (
		SELECT d.objid, n.nspname FROM pg_catalog.pg_depend d
		JOIN pg_catalog.pg_extension e ON e.oid OPERATOR(pg_catalog.=) d.refobjid
		JOIN pg_catalog.pg_type p ON p.oid OPERATOR(pg_catalog.=) d.objid
		JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) p.typnamespace
		WHERE d.classid OPERATOR(pg_catalog.=) 'pg_catalog.pg_type'::pg_catalog.regclass
			AND d.refclassid OPERATOR(pg_catalog.=) 'pg_catalog.pg_extension'::pg_catalog.regclass
			AND d.deptype OPERATOR(pg_catalog.=) 'e' AND e.extname OPERATOR(pg_catalog.=) 'postgis'
			AND p.typname OPERATOR(pg_catalog.=) ANY (ARRAY['geometry', 'geography']::pg_catalog.name[])
	) places ON places.objid OPERATOR(pg_catalog.=) t.oid
	WHERE t.oid OPERATOR(pg_catalog.=) ANY ($1::pg_catalog.oid[])`

// typeName is what typesSQL returns.
type typeName struct{ name, postgis string }

// settings returns the statement that prepares a transaction, and its values.
func (c Connection) settings(applicationName, identity string) (sql string, values [][]byte) {
	sql, values = settingsSQL, [][]byte{
		milliseconds(c.StatementTimeout),
		milliseconds(min(lockTimeout, c.StatementTimeout)),
		[]byte(applicationName),
		[]byte(c.TimeZone),
	}
	switch {
	case c.signs():
		sql += ",\n\t" + challengeSQL
	case c.ExposeUserIdentity:
		sql += plainSettingSQL
		values = append(values, []byte(identity))
	}
	return sql, values
}

// challenge is the last column of settings for a connection that signs.
func challenge(row [][]byte) string {
	if len(row) == 0 {
		return ""
	}
	return string(row[len(row)-1])
}

// ApplySettings gives the open transaction of a borrowed session the settings that
// the queries of a person have. A statement of Plotgres that reads rows for somebody
// needs them, because row-level security can depend on each of them. identity is that
// of Request.UserIdentity.
func (c Connection) ApplySettings(ctx context.Context, pg *pgconn.PgConn, identity string) error {
	if c.ExposeUserIdentity && identity == "" {
		return ErrNoIdentity
	}
	sql, values := c.settings("plotgres", identity)
	result := pg.ExecParams(ctx, sql, values, nil, nil, nil).Read()
	if result.Err != nil || !c.signs() {
		return result.Err
	}
	if len(result.Rows) != 1 {
		return errUnwanted
	}
	signed := c.IdentityKey.sign(challenge(result.Rows[0]), identity)
	if err := pg.ExecParams(ctx, signedIdentitySQL, [][]byte{signed}, nil, nil, nil).Read().Err; err != nil {
		return err
	}
	return accepted(pg.ExecParams(ctx, acceptedIdentitySQL, nil, nil, nil, nil), identity)
}

// setupError is a failure before the user's statement was looked at.
type setupError struct{ err error }

func (e *setupError) Error() string { return "prepare the transaction: " + e.err.Error() }
func (e *setupError) Unwrap() error { return e.err }

// begin opens the transaction and prepares the statement, in one round trip, or in two if the identity is signed:
// what is signed names the transaction.
// Nothing has run yet if it fails, so it can be repeated on another session. now is what
// Request.Began needs, if that is there.
func (c *conn) begin(ctx context.Context, r Request) (description *pgconn.StatementDescription, now time.Time, err error) {
	ctx, cancel := context.WithTimeoutCause(ctx, setupTimeout, errDeadline)
	defer cancel()
	c.input.statusBytes, c.backend = 0, backend{}
	c.pg.Frontend().SetMaxBodyLen(int(min(r.Connection.ByteLimit, maxRowSize)) + messageOverhead)

	settings, values := r.Connection.settings("plotgres "+r.ID, r.UserIdentity)
	pipeline := c.pg.StartPipeline(ctx)
	pipeline.SendQueryParams(beginSQL, nil, nil, nil, nil)
	pipeline.SendQueryParams(settings, values, nil, nil, nil)
	before := 2 // statements of Plotgres before that of the user
	var identity *string
	if r.Connection.signs() {
		row, err := readSettings(pipeline)
		if closeErr := pipeline.Close(); err == nil {
			err = closeErr
		}
		if err = c.setupResult(ctx, err); err != nil {
			return nil, now, &setupError{err}
		}
		c.backend = backendOf(row)
		pipeline = c.pg.StartPipeline(ctx)
		pipeline.SendQueryParams(signedIdentitySQL, [][]byte{r.Connection.IdentityKey.sign(challenge(row), r.UserIdentity)}, nil, nil, nil)
		pipeline.SendQueryParams(acceptedIdentitySQL, nil, nil, nil, nil)
		before, identity = 1, &r.UserIdentity
	}
	if r.Began != nil {
		pipeline.SendQueryParams(clockSQL, nil, nil, nil, nil)
	}
	pipeline.SendPrepare("", r.SQL, nil)
	if err := pipeline.Sync(); err != nil {
		return nil, now, errors.Join(&setupError{err}, pipeline.Close())
	}
	row, description, now, err := readSetup(pipeline, before, identity, r.Began != nil)
	if !r.Connection.signs() {
		c.backend = backendOf(row)
	}
	if closeErr := pipeline.Close(); err == nil {
		err = closeErr
	}
	if refused := new(RefusedError); errors.As(err, &refused) {
		if c.canceled.Load() {
			return nil, now, &setupError{ctx.Err()} // The deadline stopped it, which says nothing about the signature.
		}
		// The next execution gets another session, and with it the reason of the whole check.
		c.refused = true
	}
	return description, now, c.setupResult(ctx, err)
}

// setupResult is err, unless the deadline of ctx sent a cancel request. That
// either stopped a statement of the setup, or is still on its way and would stop
// the next one.
func (c *conn) setupResult(ctx context.Context, err error) error {
	server := new(pgconn.PgError)
	if c.canceled.Load() && (err == nil || errors.As(err, &server) && server.Code == queryCanceled) {
		return &setupError{ctx.Err()}
	}
	return err
}

// readSettings sends what the pipeline has, which begins the transaction, and returns the row of its settings.
func readSettings(pipeline *pgconn.Pipeline) (row [][]byte, err error) {
	if err := pipeline.Sync(); err != nil {
		return nil, err
	}
	return lastRow(pipeline, 2)
}

// lastRow reads the answers to this many statements, and returns the first row of the last one that has any.
func lastRow(pipeline *pgconn.Pipeline, statements int) (row [][]byte, err error) {
	for range statements {
		result, err := pipeline.GetResults()
		if reader, ok := result.(*pgconn.ResultReader); ok && err == nil {
			if reader.NextRow() {
				row = nil
				for _, value := range reader.Values() {
					row = append(row, bytes.Clone(value)) // The next message replaces it.
				}
			}
			_, err = reader.Close()
		}
		if err != nil {
			return nil, err
		}
	}
	return row, nil
}

// readSetup returns the row of lastRow for the statements before.
func readSetup(pipeline *pgconn.Pipeline, before int, identity *string, hasClock bool) (row [][]byte, description *pgconn.StatementDescription, now time.Time, err error) {
	if row, err = lastRow(pipeline, before); err != nil {
		return nil, nil, now, &setupError{err}
	}
	if identity != nil {
		result, err := pipeline.GetResults()
		if err == nil {
			reader, ok := result.(*pgconn.ResultReader)
			if !ok {
				return row, nil, now, fmt.Errorf("unexpected answer %T", result)
			}
			err = accepted(reader, *identity)
		}
		if err != nil {
			return row, nil, now, &setupError{refusedFunction(err)}
		}
	}
	if hasClock {
		result, err := pipeline.GetResults()
		if err == nil {
			now, err = readClock(result)
		}
		if err != nil {
			return row, nil, now, &setupError{err}
		}
	}
	result, err := pipeline.GetResults()
	if err != nil {
		return row, nil, now, err
	}
	description, ok := result.(*pgconn.StatementDescription)
	if !ok {
		return row, nil, now, fmt.Errorf("unexpected answer %T", result)
	}
	return row, description, now, nil
}

// readClock reads the answer to clockSQL. The offset of the time is that of the time zone.
func readClock(result any) (time.Time, error) {
	reader, ok := result.(*pgconn.ResultReader)
	if !ok {
		return time.Time{}, fmt.Errorf("unexpected answer %T", result)
	}
	var text string
	if reader.NextRow() && len(reader.Values()) == 1 {
		text = string(reader.Values()[0])
	}
	if _, err := reader.Close(); err != nil {
		return time.Time{}, err
	}
	now, ok := readable.Parse(text)
	if !ok || !now.HasOffset {
		return time.Time{}, errUnwanted
	}
	return now.At, nil
}

func milliseconds(d time.Duration) []byte { return strconv.AppendInt(nil, d.Milliseconds(), 10) }

// columns describes the result. The server only sends the OIDs of the types, so
// the first use of each type needs another query.
func (p *pools) columns(ctx context.Context, c *conn, description *pgconn.StatementDescription, sql string) ([]Column, error) {
	columns := make([]Column, len(description.Fields))
	var missing []string
	p.mu.Lock()
	if time.Since(c.pool.typesSince) > p.typeLifetime {
		c.pool.types, c.pool.typesSince, c.pool.postgis = make(map[uint32]typeName), time.Now(), nil
	}
	for i, field := range description.Fields {
		known, found := c.pool.types[field.DataTypeOID]
		columns[i] = Column{Name: field.Name, TypeOID: field.DataTypeOID, Type: known.name, postgis: known.postgis}
		if !found {
			missing = append(missing, strconv.FormatUint(uint64(field.DataTypeOID), 10))
		}
	}
	p.mu.Unlock()
	if missing == nil {
		return columns, nil
	}

	ctx, cancel := context.WithTimeoutCause(ctx, setupTimeout, errDeadline)
	defer cancel()
	rows, err := ownQuery(ctx, c.pg, typesSQL, 3, len(missing), "{"+strings.Join(missing, ",")+"}")
	if err != nil {
		return nil, c.setupResult(ctx, &setupError{err})
	}
	names := make(map[uint32]typeName, len(rows))
	for _, row := range rows {
		oid, err := strconv.ParseUint(row[0], 10, 32)
		if err != nil {
			return nil, &setupError{err}
		}
		names[uint32(oid)] = typeName{row[1], row[2]}
	}
	p.mu.Lock()
	for oid, name := range names {
		c.pool.types[oid] = name
	}
	p.mu.Unlock()
	for i := range columns {
		if columns[i].Type == "" {
			found := names[columns[i].TypeOID]
			columns[i].Type, columns[i].postgis = found.name, found.postgis
		}
	}
	// That query replaced the unnamed statement.
	_, err = c.pg.Prepare(ctx, "", sql, nil)
	return columns, c.setupResult(ctx, err)
}

// ownQuery runs a statement of Plotgres itself, which must give rows of exactly
// this many columns. NULL becomes an empty string. The server is not trusted: a
// result of another shape is an error, after which the session must be closed.
func ownQuery(ctx context.Context, pg *pgconn.PgConn, sql string, columns, maxRows int, parameters ...string) ([][]string, error) {
	values := make([][]byte, len(parameters))
	for i, parameter := range parameters {
		values[i] = []byte(parameter)
	}
	reader := pg.ExecParams(ctx, sql, values, nil, nil, nil)
	var rows [][]string
	for reader.NextRow() {
		// The reader stays open, because closing it would read the rest.
		if len(reader.Values()) != columns || len(rows) == maxRows {
			return nil, errUnwanted
		}
		row := make([]string, columns)
		for i, value := range reader.Values() {
			row[i] = string(value)
		}
		rows = append(rows, row)
	}
	_, err := reader.Close()
	return rows, err
}

// cleanSQL removes what DISCARD ALL leaves in the server process, and reports
// whether more is left that only the end of the session removes: the connections
// of dblink, the variables and buffers of some extensions, the global variables
// of languages such as PL/Perl and PL/Python, and temporary replication slots.
//
// The first column replaces the state of random(), which setseed() makes
// predictable.
const cleanSQL = `SELECT pg_catalog.setseed($1::pg_catalog.float8),
	EXISTS (SELECT FROM pg_catalog.pg_extension
		WHERE extname OPERATOR(pg_catalog.=) ANY (ARRAY['dblink', 'orafce', 'pg_variables', 'session_variable']::pg_catalog.name[]))
	OR EXISTS (SELECT FROM pg_catalog.pg_language
		WHERE lanname OPERATOR(pg_catalog.<>) ALL (ARRAY['internal', 'c', 'sql', 'plpgsql']::pg_catalog.name[]))
	OR EXISTS (SELECT FROM pg_catalog.pg_replication_slots
		WHERE temporary AND active_pid OPERATOR(pg_catalog.=) pg_catalog.pg_backend_pid())`

// randomSeed returns a number from -1 to 1, as setseed() takes.
func randomSeed() string {
	var b [8]byte
	_, _ = rand.Read(b[:]) // Never fails.
	return strconv.FormatFloat(float64(binary.BigEndian.Uint64(b[:])>>11)/(1<<52)-1, 'g', -1, 64)
}

// reset removes every trace of an execution and reports whether the session can
// be used again.
func (c *conn) reset() bool {
	// A cancel request can reach the server after the query ended. It would then
	// stop the next one, so a session never outlives a cancel request. The deadline
	// below can send one too, even if every statement succeeds.
	if c.pg.IsClosed() || c.canceled.Load() || c.input.copying || c.refused {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), resetTimeout)
	defer cancel()
	left, err := c.clean(ctx)
	return err == nil && !left && c.pg.TxStatus() == 'I' && !c.canceled.Load()
}

// clean ends the transaction, discards the state of the session and reports whether something is left. It takes one round
// trip, because the slot of the execution is not free before. Each statement has a Sync of its own: DISCARD ALL refuses to
// run together with others. After an error, the session must be closed: closing the pipeline would read the rest.
func (c *conn) clean(ctx context.Context) (left bool, err error) {
	pipeline := c.pg.StartPipeline(ctx)
	pipeline.SendQueryParams("ROLLBACK", nil, nil, nil, nil)
	pipeline.SendPipelineSync()
	pipeline.SendQueryParams("DISCARD ALL", nil, nil, nil, nil)
	pipeline.SendPipelineSync()
	pipeline.SendQueryParams(cleanSQL, [][]byte{[]byte(randomSeed())}, nil, nil, nil)
	if err := pipeline.Sync(); err != nil {
		return false, err
	}
	var row [][]byte
	for _, columns := range []int{0, 0, 2} {
		if row, err = readOnly(pipeline, columns); err != nil {
			return false, err
		}
	}
	return string(row[1]) != "f", pipeline.Close()
}

// readOnly reads the answer to a statement and to the Sync after it. The answer must be one row of this many columns, or
// none for 0. The server is not trusted, see ownQuery.
func readOnly(pipeline *pgconn.Pipeline, columns int) (row [][]byte, err error) {
	result, err := pipeline.GetResults()
	if err != nil {
		return nil, err
	}
	reader, ok := result.(*pgconn.ResultReader)
	if !ok {
		return nil, errUnwanted
	}
	for reader.NextRow() {
		// The reader stays open, because closing it would read the rest.
		if row != nil || columns == 0 || len(reader.Values()) != columns {
			return nil, errUnwanted
		}
		for _, value := range reader.Values() {
			row = append(row, bytes.Clone(value))
		}
	}
	if _, err := reader.Close(); err != nil {
		return nil, err
	}
	if len(row) != columns {
		return nil, errUnwanted
	}
	if result, err = pipeline.GetResults(); err != nil {
		return nil, err
	}
	if _, ok := result.(*pgconn.PipelineSync); !ok {
		return nil, errUnwanted
	}
	return row, nil
}
