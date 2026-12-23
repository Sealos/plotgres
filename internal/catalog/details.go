package catalog

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// materializedViewTime is how long to wait for a view that is being refreshed.
const materializedViewTime = 5 * time.Second

// Limits of LoadJSONKeys. The rows are the first ones PostgreSQL finds, so the
// answer is a suggestion: keys that are rare or only in newer rows can be missing.
const (
	jsonKeyRows = "1000"
	// jsonKeyValues is how many values of each key are compared with the types.
	jsonKeyValues = "100"
	maxJSONKeys   = 500
	jsonKeysTime  = 5 * time.Second
)

// ErrNotJSON means that LoadJSONKeys was asked about a column of another type.
var ErrNotJSON = errors.New("the column is not of type json or jsonb")

// MaterializedView holds what is too slow to read for every view at once.
type MaterializedView struct {
	// SizeBytes includes indexes.
	SizeBytes int64 `json:"size_bytes"`
	// Populated is false until the view is refreshed for the first time. PostgreSQL then
	// refuses to read it.
	Populated bool `json:"populated"`
	// AnalyzedAt is when PostgreSQL last made its statistics, or nil if it does not know.
	AnalyzedAt *time.Time `json:"analyzed_at,omitempty"`
	Definition string     `json:"definition,omitempty"`
}

const materializedViewSQL = `
SELECT pg_total_relation_size(c.oid), c.relispopulated, pg_get_viewdef(c.oid),
	greatest(pg_stat_get_last_analyze_time(c.oid), pg_stat_get_last_autoanalyze_time(c.oid))
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relname = $2 AND c.relkind = 'm' AND ` + usableSchemas + ` AND ` + readableRelations

// LoadMaterializedView describes one materialized view, or returns ErrNotFound.
// While the view is being refreshed without CONCURRENTLY it waits, for about five seconds,
// and then returns context.DeadlineExceeded.
func LoadMaterializedView(ctx context.Context, conn *pgconn.PgConn, schema, name string) (*MaterializedView, error) {
	// Null when the view was dropped after it was found.
	var size *int64
	var definition *string
	var view MaterializedView
	read := func() error {
		return readOne(ctx, conn, materializedViewSQL, []any{&size, &view.Populated, &definition, &view.AnalyzedAt}, schema, name)
	}
	settings := catalogSettings + "; " + timeLimit(materializedViewTime)
	err := readOnly(ctx, conn, settings, read)
	// PostgreSQL reports an internal error if the view is dropped while it is being
	// described. Looking again then finds nothing, or a new view with that name.
	for range 3 {
		if sqlState(err) != internalError {
			break
		}
		err = readOnly(ctx, conn, settings, read)
	}
	if sqlState(err) == queryCanceled && ctx.Err() == nil {
		err = context.DeadlineExceeded
	}
	if err != nil {
		return nil, fmt.Errorf("read the materialized view: %w", err)
	}
	if size == nil || definition == nil {
		return nil, fmt.Errorf("read the materialized view: %w", ErrNotFound)
	}
	view.SizeBytes, view.Definition = *size, *definition
	return &view, nil
}

// JSONKeys lists the keys of the objects in a json or jsonb column, the most frequent
// first. Rows is how many were looked at.
type JSONKeys struct {
	Rows      int64     `json:"rows"`
	Keys      []JSONKey `json:"keys"`
	Truncated bool      `json:"truncated,omitempty"`
}

// JSONKey has the types its values were seen with: object, array, string, number,
// boolean or null. Rows is how many of the rows have it.
type JSONKey struct {
	Key   string   `json:"key"`
	Types []string `json:"types"`
	Rows  int64    `json:"rows"`
	// ReadAs is the type of the query builder that fits: text, number, boolean, date or
	// timestamp. At least 95 of 100 values can be read as it.
	ReadAs string `json:"read_as"`
	// Values is how many of its values were compared with the types, which are the first 100
	// that are not null. Unfit is how many of them would be empty as each type.
	Values int64     `json:"values"`
	Unfit  JSONUnfit `json:"unfit"`
}

// JSONUnfit counts the values that are not of a type.
type JSONUnfit struct {
	Number    int64 `json:"number"`
	Boolean   int64 `json:"boolean"`
	Date      int64 `json:"date"`
	Timestamp int64 `json:"timestamp"`
}

// jsonKeyRow is a row of jsonKeysSQL. After Values it has how many of them fit each type, how
// many of the dates have a time, and how many are numbers, or true and false, in JSON.
type jsonKeyRow struct {
	Key                                            string
	Types                                          []string
	Rows                                           int64
	Values, Numbers, Booleans, Dates, Times, Timed int64
	JSONNumbers, JSONBooleans                      int64
}

func (r jsonKeyRow) key() JSONKey {
	return JSONKey{r.Key, r.Types, r.Rows, r.readAs(), r.Values, JSONUnfit{r.Values - r.Numbers, r.Values - r.Booleans, r.Values - r.Dates, r.Values - r.Times}}
}

// readAs suggests a number only if nearly all values are numbers in JSON: a text of digits can
// be a postcode, which would lose its zeros. The same holds for true and false.
func (r jsonKeyRow) readAs() string {
	nearlyAll := func(count int64) bool { return count > 0 && 100*count >= 95*r.Values }
	switch {
	case nearlyAll(r.JSONNumbers) && nearlyAll(r.Numbers):
		return "number"
	case nearlyAll(r.JSONBooleans) && nearlyAll(r.Booleans):
		return "boolean"
	case r.Timed == 0 && nearlyAll(r.Dates):
		return "date"
	case r.Timed > 0 && nearlyAll(r.Times): // As a date, the time would be lost.
		return "timestamp"
	}
	return "text"
}

const columnTypeSQL = `
SELECT a.atttypid
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = c.oid
WHERE n.nspname = $1 AND c.relname = $2 AND a.attname = $3 AND a.attnum > 0 AND NOT a.attisdropped
	AND has_column_privilege(c.oid, a.attnum, 'SELECT')
	AND ` + usableSchemas + ` AND ` + readableRelations

// jsonKeysSQL leaves out keys above 1,000 bytes, which are data and not names.
// The column, the table and the type are put in place of %s. It keeps the search_path, on
// which the functions in a view can depend, so every name and operator is qualified. A
// json column can have a key twice in one row. The patterns are those with which the query
// builder reads values, and the start of a text is enough for them, unless something else follows a thousand
// spaces. They are slow, so only some values of each key are compared with them, and only those
// that a quick look does not decide. A json document
// with \u0000 fails the statement, because PostgreSQL can take nothing out of it. The first row
// of the answer, without a key, has the number of rows.
const jsonKeysSQL = `
WITH document AS MATERIALIZED (
	SELECT pg_catalog.row_number() OVER () AS row, sample.value
	FROM (SELECT %[1]s::pg_catalog.%[3]s OPERATOR(pg_catalog.#>) $1::pg_catalog.text[] AS value FROM %[2]s LIMIT ` + jsonKeyRows + `) sample
), entry AS (
	SELECT document.row, each.key COLLATE "C" AS key, pg_catalog.%[3]s_typeof(each.value) AS type,
		pg_catalog.left(each.value OPERATOR(pg_catalog.#>>) '{}'::pg_catalog.text[], 1000) AS value
	FROM document
	CROSS JOIN LATERAL pg_catalog.%[3]s_each(
		CASE WHEN pg_catalog.%[3]s_typeof(document.value) OPERATOR(pg_catalog.=) 'object' THEN document.value END
	) each
	WHERE pg_catalog.octet_length(each.key) OPERATOR(pg_catalog.<=) 1000
), chosen AS (
	SELECT entry.row, entry.key, entry.type,
		CASE WHEN pg_catalog.row_number() OVER (PARTITION BY entry.key, entry.value IS NULL ORDER BY entry.row) OPERATOR(pg_catalog.<=) ` + jsonKeyValues + `
			THEN entry.value END AS value
	FROM entry
), compared AS (
	SELECT chosen.*,
		CASE WHEN chosen.type OPERATOR(pg_catalog.=) 'number' AND pg_catalog.length(chosen.value) OPERATOR(pg_catalog.<=) 255
				AND pg_catalog.strpos(pg_catalog.lower(chosen.value), 'e') OPERATOR(pg_catalog.=) 0 THEN true
			WHEN pg_catalog.translate(chosen.value, '0123456789+-.eE ', '') OPERATOR(pg_catalog.=) ''
				THEN chosen.value OPERATOR(pg_catalog.~) '` + NumberPattern + `' END AS is_number,
		CASE WHEN pg_catalog.length(pg_catalog.btrim(chosen.value)) OPERATOR(pg_catalog.<=) 5
			THEN chosen.value OPERATOR(pg_catalog.~) '` + BooleanPattern + `' END AS is_boolean,
		CASE WHEN chosen.value OPERATOR(pg_catalog.~~) '%%____-__-__%%'
			THEN chosen.value OPERATOR(pg_catalog.~) '` + DatePattern + `' END AS is_date,
		CASE WHEN chosen.value OPERATOR(pg_catalog.~~) '%%____-__-__%%'
			THEN chosen.value OPERATOR(pg_catalog.~) '` + TimestampPattern + `' END AS is_time
	FROM chosen
)
SELECT '' AS key, '{}'::pg_catalog.text[] AS types, pg_catalog.count(*) AS rows, 0, 0, 0, 0, 0, 0, 0, 0 FROM document
UNION ALL
(SELECT key, pg_catalog.array_agg(DISTINCT type), pg_catalog.count(DISTINCT row),
	pg_catalog.count(value),
	pg_catalog.count(*) FILTER (WHERE is_number),
	pg_catalog.count(*) FILTER (WHERE is_boolean),
	pg_catalog.count(*) FILTER (WHERE is_date),
	pg_catalog.count(*) FILTER (WHERE is_time),
	pg_catalog.count(*) FILTER (WHERE is_date AND pg_catalog.length(pg_catalog.btrim(value)) OPERATOR(pg_catalog.>) 10),
	pg_catalog.count(value) FILTER (WHERE type OPERATOR(pg_catalog.=) 'number'),
	pg_catalog.count(value) FILTER (WHERE type OPERATOR(pg_catalog.=) 'boolean')
FROM compared
GROUP BY key
ORDER BY 3 DESC, key COLLATE "C"
LIMIT $2::pg_catalog.int8)`

// LoadJSONKeys reads up to 1,000 rows to find the keys of the objects at path,
// which is empty for the top level. Unlike Load it reads data, so call it only when
// a user asks. After about five seconds, which include waiting for locks, it returns
// context.DeadlineExceeded.
//
// It can run functions that other database users put in a view or a policy. Their
// changes to tables are undone, whether or not the caller has a transaction. On
// PostgreSQL 14 and 15 they can change sequences, if the role may.
//
// prepare runs in the transaction that reads the rows. It says for whom they are read,
// see query.Connection.ApplySettings, because policies can depend on it. It can be nil.
func LoadJSONKeys(ctx context.Context, conn *pgconn.PgConn, prepare func(context.Context, *pgconn.PgConn) error, schema, table, column string, path []string) (*JSONKeys, error) {
	// PostgreSQL stops a statement first, which keeps the connection usable. But a
	// function can catch that, and the limit applies to each statement separately.
	deadline := time.Now().Add(jsonKeysTime)
	limited, cancel := context.WithDeadline(ctx, deadline.Add(2*time.Second))
	defer cancel()
	timedOut := func(err error) error {
		if sqlState(err) == queryCanceled && ctx.Err() == nil {
			return context.DeadlineExceeded
		}
		return err
	}

	var category Category // Also the name of the type and of its functions.
	err := readOnly(limited, conn, catalogSettings+"; "+timeLimit(time.Until(deadline)), func() (err error) {
		category, err = requireJSON(limited, conn, schema, table, column)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("find the json column: %w", timedOut(err))
	}

	if path == nil {
		path = []string{} // nil would be sent as null.
	}
	sql := fmt.Sprintf(jsonKeysSQL, pgx.Identifier{column}.Sanitize(), pgx.Identifier{schema, table}.Sanitize(), category)
	result := &JSONKeys{}
	// The search_path stays, because functions in a view can depend on it.
	err = readOnly(limited, conn, timeLimit(time.Until(deadline)), func() error {
		if prepare != nil {
			if err := prepare(limited, conn); err != nil {
				return err
			}
			// It can have set a longer limit.
			if err := conn.Exec(limited, timeLimit(time.Until(deadline))).Close(); err != nil {
				return err
			}
		}
		rows, err := query(limited, conn, sql, path, strconv.Itoa(maxJSONKeys+1))
		if err != nil {
			return err
		}
		found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[jsonKeyRow])
		if len(found) > 0 {
			result.Rows, result.Keys = found[0].Rows, make([]JSONKey, 0, len(found)-1)
			for _, row := range found[1:] {
				result.Keys = append(result.Keys, row.key())
			}
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read json keys: %w", timedOut(err))
	}
	if len(result.Keys) > maxJSONKeys {
		result.Keys, result.Truncated = result.Keys[:maxJSONKeys], true
	}
	return result, nil
}

const (
	queryCanceled = "57014" // Also when a statement reaches its time limit.
	internalError = "XX000"
)

func sqlState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func requireJSON(ctx context.Context, conn *pgconn.PgConn, schema, table, column string) (Category, error) {
	var oid uint32
	if err := readOne(ctx, conn, columnTypeSQL, []any{&oid}, schema, table, column); err != nil {
		return "", err
	}
	types, err := loadTypes(ctx, conn, []uint32{oid}, 0, &space{})
	if err != nil {
		return "", err
	}
	category := types.resolve(oid).Category
	if category != CategoryJSON && category != CategoryJSONB {
		return "", ErrNotJSON
	}
	return category, nil
}

func readOne(ctx context.Context, conn *pgconn.PgConn, sql string, targets []any, args ...any) error {
	found := false
	err := readCatalog(ctx, conn, sql, targets, func() error { found = true; return nil }, args...)
	if err == nil && !found {
		return ErrNotFound
	}
	return err
}
