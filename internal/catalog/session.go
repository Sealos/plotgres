package catalog

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// catalogSettings protects statements on the system catalogs. Otherwise a role
// that may create objects in a schema of the search_path could define an operator
// such as !~ (name, name), which PostgreSQL would prefer to its own !~ (name, text)
// and run with our privileges.
const catalogSettings = "SET LOCAL search_path = pg_catalog, pg_temp"

// timeLimit returns the setting that stops each statement after the given time,
// unless the limit is already lower. It works with any search_path, and reads no
// table or view, because it would wait for a lock on the catalogs without a limit.
func timeLimit(limit time.Duration) string {
	return fmt.Sprintf(`
		SELECT pg_catalog.set_config('statement_timeout', '%[1]d', true)
		WHERE pg_catalog.current_setting('statement_timeout')::pg_catalog.interval
				OPERATOR(pg_catalog.=) '0'::pg_catalog.interval
			OR pg_catalog.current_setting('statement_timeout')::pg_catalog.interval
				OPERATOR(pg_catalog.>) '%[1]d ms'::pg_catalog.interval`,
		max(limit.Milliseconds(), 1)) // Zero would mean no limit.
}

// readOnly runs fn in a read-only transaction that is rolled back, with settings
// that end with it. Reading a view or a table with row-level security runs functions
// that other database users chose, with the privileges of the connection's role.
// On PostgreSQL 14 and 15 such a function can leave read-only mode. The rollback then
// undoes its changes to tables, but not to sequences: only the privileges of the role
// prevent those. See docs/adr/0005.
//
// In a transaction of the caller it uses a savepoint: rolling back to it restores
// every setting, and the transaction survives an error. Without a transaction it uses
// its own, with one snapshot for all statements.
func readOnly(ctx context.Context, conn *pgconn.PgConn, settings string, fn func() error) (err error) {
	begin, end := "BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY", "ROLLBACK"
	if conn.TxStatus() != 'I' {
		begin = "SAVEPOINT plotgres_catalog; SET LOCAL transaction_read_only = on"
		end = "ROLLBACK TO SAVEPOINT plotgres_catalog; RELEASE SAVEPOINT plotgres_catalog"
	}
	results, beginErr := conn.Exec(ctx, begin+"; "+settings).ReadAll()
	// Without a result, the first statement did not run: nothing is sent if the context
	// is already cancelled. Rolling back to a savepoint that does not exist would abort
	// the transaction of the caller.
	if len(results) > 0 {
		defer func() {
			if conn.IsClosed() {
				return
			}
			// Also when the caller has given up: the transaction must not stay open.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if _, endErr := conn.Exec(ctx, end).ReadAll(); endErr != nil && err == nil {
				err = fmt.Errorf("end the read-only transaction: %w", endErr)
			}
		}()
	}
	if beginErr != nil {
		return fmt.Errorf("begin a read-only transaction: %w", beginErr)
	}
	return fn()
}

// readCatalog runs a statement and calls fn after scanning each row into targets.
func readCatalog(
	ctx context.Context, conn *pgconn.PgConn, sql string, targets []any, fn func() error, args ...any,
) error {
	rows, err := query(ctx, conn, sql, args...)
	if err != nil {
		return err
	}
	_, err = pgx.ForEachRow(rows, targets, fn)
	return err
}

// query runs a statement without naming it, as docs/adr/0005 requires.
func query(ctx context.Context, conn *pgconn.PgConn, sql string, args ...any) (pgx.Rows, error) {
	types := pgtype.NewMap()
	values := make([][]byte, len(args))
	for i, arg := range args {
		oid := uint32(pgtype.TextOID)
		switch arg.(type) {
		case []uint32:
			oid = pgtype.OIDArrayOID
		case []string:
			oid = pgtype.TextArrayOID
		}
		value, err := types.Encode(oid, pgx.TextFormatCode, arg, nil)
		if err != nil {
			return nil, fmt.Errorf("encode a query argument: %w", err)
		}
		values[i] = value
	}
	result := conn.ExecParams(ctx, sql, values, nil, nil, []int16{pgx.BinaryFormatCode})
	return pgx.RowsFromResultReader(types, result), nil
}
