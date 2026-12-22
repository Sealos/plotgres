package catalog

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Limits of LoadJSONKeys. The rows are the first ones PostgreSQL finds, so the
// answer is a suggestion: keys that are rare or only in newer rows can be missing.
const (
	jsonKeyRows  = "1000"
	maxJSONKeys  = 500
	jsonKeysTime = 5 * time.Second
)

// ErrNotJSONB means that LoadJSONKeys was asked about a column of another type.
var ErrNotJSONB = errors.New("the column is not of type jsonb")

// MaterializedView holds what is too slow to read for every view at once.
type MaterializedView struct {
	// SizeBytes includes indexes.
	SizeBytes  int64  `json:"size_bytes"`
	Populated  bool   `json:"populated"`
	Definition string `json:"definition"`
}

const materializedViewSQL = `
SELECT pg_total_relation_size(c.oid), c.relispopulated, pg_get_viewdef(c.oid)
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relname = $2 AND c.relkind = 'm' AND ` + usableSchemas + ` AND ` + readableRelations

// LoadMaterializedView describes one materialized view, or returns ErrNotFound.
// It waits while the view is being refreshed without CONCURRENTLY, so the context
// or the connection needs a time limit.
func LoadMaterializedView(ctx context.Context, conn *pgconn.PgConn, schema, name string) (*MaterializedView, error) {
	// Null when the view was dropped after it was found.
	var size *int64
	var definition *string
	var view MaterializedView
	if err := readOne(ctx, conn, materializedViewSQL, []any{&size, &view.Populated, &definition}, schema, name); err != nil {
		return nil, fmt.Errorf("read the materialized view: %w", err)
	}
	if size == nil || definition == nil {
		return nil, fmt.Errorf("read the materialized view: %w", ErrNotFound)
	}
	view.SizeBytes, view.Definition = *size, *definition
	return &view, nil
}

// JSONKeys lists the keys of the objects in a jsonb column, the most frequent first.
type JSONKeys struct {
	Keys      []JSONKey `json:"keys"`
	Truncated bool      `json:"truncated,omitempty"`
}

// JSONKey has the types its values were seen with: object, array, string, number,
// boolean or null.
type JSONKey struct {
	Key   string   `json:"key"`
	Types []string `json:"types"`
}

const columnTypeSQL = `
SELECT a.atttypid
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = c.oid
WHERE n.nspname = $1 AND c.relname = $2 AND a.attname = $3 AND a.attnum > 0 AND NOT a.attisdropped
	AND has_column_privilege(c.oid, a.attnum, 'SELECT')
	AND ` + usableSchemas + ` AND ` + readableRelations

// jsonKeysSQL leaves out keys above 1,000 bytes, which are data and not names.
// The table and column are put in place of %s. It keeps the search_path, on which
// the functions in a view can depend, so every name and operator is qualified.
const jsonKeysSQL = `
SELECT entry.key, pg_catalog.array_agg(DISTINCT pg_catalog.jsonb_typeof(entry.value))
FROM (SELECT %s::pg_catalog.jsonb OPERATOR(pg_catalog.#>) $1::pg_catalog.text[] AS value FROM %s LIMIT ` + jsonKeyRows + `) document
CROSS JOIN LATERAL pg_catalog.jsonb_each(
	CASE WHEN pg_catalog.jsonb_typeof(document.value) OPERATOR(pg_catalog.=) 'object' THEN document.value END
) entry
WHERE pg_catalog.octet_length(entry.key) OPERATOR(pg_catalog.<=) 1000
GROUP BY entry.key
ORDER BY pg_catalog.count(*) DESC, entry.key COLLATE "C"
LIMIT $2::pg_catalog.int8`

// LoadJSONKeys reads up to 1,000 rows to find the keys of the objects at path,
// which is empty for the top level. Unlike Load it reads data, so call it only when
// a user asks. After five seconds it gives up with context.DeadlineExceeded, which
// closes the connection, as any cancelled context does.
func LoadJSONKeys(ctx context.Context, conn *pgconn.PgConn, schema, table, column string, path []string) (*JSONKeys, error) {
	ctx, cancel := context.WithTimeout(ctx, jsonKeysTime)
	defer cancel()

	var oid uint32
	if err := readOne(ctx, conn, columnTypeSQL, []any{&oid}, schema, table, column); err != nil {
		return nil, fmt.Errorf("find the jsonb column: %w", err)
	}
	types, err := loadTypes(ctx, conn, []uint32{oid})
	if err != nil {
		return nil, err
	}
	if types.resolve(oid).Category != CategoryJSONB {
		return nil, ErrNotJSONB
	}

	if path == nil {
		path = []string{} // nil would be sent as null.
	}
	sql := fmt.Sprintf(jsonKeysSQL, pgx.Identifier{column}.Sanitize(), pgx.Identifier{schema, table}.Sanitize())
	codec := pgtype.NewMap()
	values, err := encode(codec, []any{path, strconv.Itoa(maxJSONKeys + 1)})
	if err != nil {
		return nil, err
	}
	rows := pgx.RowsFromResultReader(codec,
		conn.ExecParams(ctx, sql, values, nil, nil, []int16{pgx.BinaryFormatCode}))
	result := &JSONKeys{}
	result.Keys, err = pgx.CollectRows(rows, pgx.RowToStructByPos[JSONKey])
	if err != nil {
		return nil, fmt.Errorf("read jsonb keys: %w", err)
	}
	if len(result.Keys) > maxJSONKeys {
		result.Keys, result.Truncated = result.Keys[:maxJSONKeys], true
	}
	return result, nil
}

func readOne(ctx context.Context, conn *pgconn.PgConn, sql string, targets []any, args ...any) error {
	found, err := readCatalog(ctx, conn, sql, targets, func() error { return nil }, args...)
	if err == nil && found == 0 {
		return ErrNotFound
	}
	return err
}
