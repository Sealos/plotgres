package catalog

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// maxCatalogBytes is about six times what 1,000 tables with 20,000 columns need.
const maxCatalogBytes = 16 << 20

// usableSchemas selects the schemas n that the catalog may show. PostgreSQL
// reserves the prefix pg_ for itself.
const usableSchemas = `
	n.nspname !~ '^pg_' AND n.nspname NOT IN ('information_schema', 'plotgres')
	AND has_schema_privilege(n.oid, 'USAGE')`

// readableRelations selects from pg_class c what the catalog may show. The
// privilege functions return null, not an error, for an object that was dropped.
const readableRelations = `
	c.relkind IN ('r', 'p', 'v', 'm', 'f')
	AND has_any_column_privilege(c.oid, 'SELECT')
	AND NOT EXISTS (
		SELECT FROM pg_depend d
		WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e'
	)`

// relationsSQL returns one row per relation with its columns as arrays, so that
// both come from the same snapshot. A schema without relations has one row too.
//
// The CTE tree pairs each partitioned table that is readable with itself and all
// partitions below it. A partition is therefore listed only if the role can read
// none of the tables above it.
//
// PostgreSQL rarely analyzes a partitioned table itself, so its estimate is the
// sum of its partitions. It is unknown if one of them was never analyzed, even if
// that one is empty: asking for its size would wait for locks, and the statistics
// system says zero after a crash and on standby servers.
const relationsSQL = `
WITH RECURSIVE tree(root, oid) AS (
	SELECT c.oid, c.oid
	FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
	WHERE c.relkind = 'p' AND ` + readableRelations + ` AND ` + usableSchemas + `
	UNION ALL
	SELECT tree.root, i.inhrelid FROM tree JOIN pg_inherits i ON i.inhparent = tree.oid
), partitioned AS (
	SELECT tree.root, CASE
		WHEN bool_or(leaf.reltuples < 0) THEN NULL
		ELSE sum(leaf.reltuples::double precision)
	END AS estimate
	FROM tree JOIN pg_class leaf ON leaf.oid = tree.oid AND leaf.relkind <> 'p'
	GROUP BY tree.root
)
SELECT n.nspname::text, coalesce(left(nd.description, 1000), ''),
	coalesce(r.oid, 0), coalesce(r.relname::text, ''), coalesce(r.relkind::text, ''),
	coalesce(left(rd.description, 1000), ''),
	CASE
		WHEN r.relkind IN ('r', 'm', 'f') AND r.reltuples >= 0 THEN r.reltuples::bigint
		WHEN r.relkind = 'p' THEN partitioned.estimate::bigint
	END,
	columns.*
FROM pg_namespace n
LEFT JOIN pg_description nd ON nd.objoid = n.oid
	AND nd.classoid = 'pg_namespace'::regclass AND nd.objsubid = 0
LEFT JOIN (
	SELECT c.oid, c.relnamespace, c.relname, c.relkind, c.reltuples,
		has_table_privilege(c.oid, 'SELECT') AS every_column
	FROM pg_class c
	WHERE ` + readableRelations + `
		AND NOT EXISTS (SELECT FROM tree WHERE tree.oid = c.oid AND tree.oid <> tree.root)
) r ON r.relnamespace = n.oid
LEFT JOIN partitioned ON partitioned.root = r.oid
LEFT JOIN pg_description rd ON rd.objoid = r.oid
	AND rd.classoid = 'pg_class'::regclass AND rd.objsubid = 0
CROSS JOIN LATERAL (
	SELECT array_agg(a.attnum), array_agg(a.attname::text),
		array_agg(a.type), array_agg(a.atttypid),
		array_agg(a.attnotnull), array_agg(a.comment)
	FROM (
		SELECT a.attnum, a.attname, a.atttypid, a.attnotnull,
			format_type(a.atttypid, a.atttypmod) AS type,
			coalesce(left(ad.description, 1000), '') AS comment
		FROM pg_attribute a
		LEFT JOIN pg_description ad ON ad.objoid = a.attrelid
			AND ad.classoid = 'pg_class'::regclass AND ad.objsubid = a.attnum
		WHERE a.attrelid = r.oid AND a.attnum > 0 AND NOT a.attisdropped
			AND (r.every_column OR has_column_privilege(r.oid, a.attnum, 'SELECT'))
		ORDER BY a.attnum
	) a
) columns
WHERE ` + usableSchemas + `
ORDER BY n.nspname, r.relname`

// constraintsSQL also returns NOT NULL constraints that existing rows may break,
// which PostgreSQL 18 allows.
//
// It leaves out two kinds of foreign keys that would make wrong joins. Those over
// periods (also 18) compare by overlap; the column that marks them does not exist
// in older versions. And a key to a partitioned table has an internal copy for each
// partition, although not every row refers to that partition.
const constraintsSQL = `
SELECT con.conrelid, con.contype::text, con.conname::text, con.conkey,
	con.confrelid, coalesce(con.confkey, '{}')
FROM pg_constraint con
WHERE con.conrelid = ANY ($1::oid[]) AND (
	con.contype IN ('p', 'u')
	OR con.contype = 'n' AND NOT con.convalidated
	OR con.contype = 'f' AND con.confrelid = ANY ($1::oid[])
		AND to_jsonb(con) ->> 'conperiod' IS DISTINCT FROM 'true'
		AND NOT EXISTS (
			SELECT FROM pg_constraint original
			WHERE original.oid = con.conparentid AND original.conrelid = con.conrelid
		)
)
ORDER BY con.conrelid, con.conname`

// Load reads what the role of the connection can read. A catalog above about
// 16 MiB is cut and marked as truncated. Views are listed if the role can select
// from them, although PostgreSQL may still refuse a view whose own access to the
// tables below it is missing.
//
// It uses unnamed statements, so the connection may be inside a transaction and
// may be reset afterwards.
func Load(ctx context.Context, conn *pgconn.PgConn) (*Catalog, error) {
	return load(ctx, conn, maxCatalogBytes)
}

func load(ctx context.Context, conn *pgconn.PgConn, limit int) (*Catalog, error) {
	l := loader{
		conn:      conn,
		limit:     limit,
		catalog:   &Catalog{LoadedAt: time.Now().UTC(), Schemas: []Schema{}, Types: map[uint32]Type{}},
		locations: map[uint32]location{},
		strings:   map[string]string{},
	}
	for _, step := range []func(context.Context) error{l.relations, l.types, l.constraints} {
		if err := step(ctx); err != nil {
			return nil, fmt.Errorf("load the catalog: %w", err)
		}
	}
	return l.catalog, nil
}

type loader struct {
	conn      *pgconn.PgConn
	limit     int
	catalog   *Catalog
	locations map[uint32]location
	// strings holds one copy of each name, since most repeat many times.
	strings map[string]string
}

// location finds a table by index, because appending moves them.
type location struct{ schema, table int }

func (l *loader) table(at location) *Table { return &l.catalog.Schemas[at.schema].Tables[at.table] }

func (l *loader) intern(s string) string {
	if known, ok := l.strings[s]; ok {
		return known
	}
	l.strings[s] = s
	return s
}

// reserve reports whether the catalog may grow, and marks it truncated if not.
func (l *loader) reserve(bytes int) bool {
	if l.catalog.size+bytes > l.limit {
		l.catalog.Truncated = true
		return false
	}
	l.catalog.size += bytes
	return true
}

// Approximate sizes of the structs, with their share of allocation overhead.
const (
	tableBytes  = 256
	columnBytes = 80
	stringBytes = 16
)

var kinds = map[string]Kind{
	"r": KindTable,
	"p": KindPartitionedTable,
	"v": KindView,
	"m": KindMaterializedView,
	"f": KindForeignTable,
}

func (l *loader) relations(ctx context.Context) error {
	var (
		schema, schemaComment, name, kind, comment string
		oid                                        uint32
		estimate                                   *int64
		positions                                  []int16
		names, types, comments                     []string
		typeOIDs                                   []uint32
		notNull                                    []bool
	)
	_, err := readCatalog(ctx, l.conn, relationsSQL, []any{
		&schema, &schemaComment, &oid, &name, &kind, &comment, &estimate,
		&positions, &names, &types, &typeOIDs, &notNull, &comments,
	}, func() error {
		// Once something did not fit, skip the rest: a cut at one place is easier
		// to understand than gaps.
		if l.catalog.Truncated {
			return nil
		}
		schemas := &l.catalog.Schemas
		if len(*schemas) == 0 || (*schemas)[len(*schemas)-1].Name != schema {
			if !l.reserve(tableBytes + len(schema) + len(schemaComment)) {
				return nil
			}
			*schemas = append(*schemas, Schema{Name: schema, Comment: schemaComment, Tables: []Table{}})
		}
		if oid == 0 {
			return nil
		}

		bytes := tableBytes + len(name) + len(comment)
		for i := range names {
			bytes += columnBytes + len(comments[i])
			if _, known := l.strings[names[i]]; !known {
				bytes += len(names[i])
			}
		}
		if !l.reserve(bytes) {
			return nil
		}
		columns := make([]Column, len(names))
		for i := range columns {
			columns[i] = Column{
				Name:     l.intern(names[i]),
				Position: positions[i],
				Type:     l.intern(types[i]),
				TypeOID:  typeOIDs[i],
				Nullable: !notNull[i],
				Comment:  comments[i],
			}
			l.catalog.Types[typeOIDs[i]] = Type{}
		}
		current := &(*schemas)[len(*schemas)-1]
		l.locations[oid] = location{len(*schemas) - 1, len(current.Tables)}
		current.Tables = append(current.Tables, Table{
			Name: name, Kind: kinds[kind], Comment: comment, EstimatedRows: estimate, Columns: columns,
		})
		return nil
	})
	if err != nil {
		return fmt.Errorf("read tables: %w", err)
	}
	return nil
}

func (l *loader) types(ctx context.Context) error {
	set, err := loadTypes(ctx, l.conn, slices.Collect(maps.Keys(l.catalog.Types)))
	if err != nil {
		return err
	}
	for oid := range l.catalog.Types {
		resolved := set.resolve(oid)
		bytes := 0
		for _, value := range resolved.Values {
			bytes += stringBytes + len(value)
		}
		if !l.reserve(bytes) {
			resolved.Values = nil
		}
		l.catalog.Types[oid] = resolved
	}
	return nil
}

func (l *loader) constraints(ctx context.Context) error {
	var (
		oid, targetOID       uint32
		kind, name           string
		positions, targetKey []int16
	)
	_, err := readCatalog(ctx, l.conn, constraintsSQL, []any{&oid, &kind, &name, &positions, &targetOID, &targetKey}, func() error {
		table := l.table(l.locations[oid])
		if kind == "n" {
			for i := range table.Columns {
				if slices.Contains(positions, table.Columns[i].Position) {
					table.Columns[i].Nullable = true
				}
			}
			return nil
		}
		columns, readable := columnNames(table, positions)
		if !readable || !l.reserve(tableBytes+len(name)+2*stringBytes*len(columns)) {
			return nil
		}
		switch kind {
		case "p":
			table.PrimaryKey = columns
		case "u":
			table.Unique = append(table.Unique, columns)
		case "f":
			at := l.locations[targetOID]
			target := l.table(at)
			if referenced, readable := columnNames(target, targetKey); readable {
				table.ForeignKeys = append(table.ForeignKeys, ForeignKey{
					Name:    name,
					Columns: columns,
					References: Reference{
						Schema: l.catalog.Schemas[at.schema].Name, Table: target.Name, Columns: referenced,
					},
				})
			}
		}
		return nil
	}, slices.Collect(maps.Keys(l.locations)))
	if err != nil {
		return fmt.Errorf("read keys: %w", err)
	}
	return nil
}

// columnNames reports false if one of the columns is not in the catalog.
func columnNames(table *Table, positions []int16) ([]string, bool) {
	names := make([]string, len(positions))
	for i, position := range positions {
		at, found := slices.BinarySearchFunc(table.Columns, position,
			func(c Column, position int16) int { return int(c.Position) - int(position) })
		if !found {
			return nil, false
		}
		names[i] = table.Columns[at].Name
	}
	return names, true
}

// Every statement on the system catalogs runs between these two, in one round trip.
// Otherwise a role that may create objects in a schema of the search_path could
// define an operator such as !~ (name, name), which PostgreSQL would prefer to its
// own !~ (name, text) and run with our privileges. The settings are local to the
// transaction, or to these statements if there is none. The path is restored because
// later statements of the same transaction may read views that depend on it.
const (
	secureSearchPath = `SELECT
		pg_catalog.set_config('plotgres.search_path', pg_catalog.current_setting('search_path'), true),
		pg_catalog.set_config('search_path', 'pg_catalog, pg_temp', true)`
	restoreSearchPath = `SELECT
		pg_catalog.set_config('search_path', pg_catalog.current_setting('plotgres.search_path'), true)`
)

// readCatalog runs a statement on the system catalogs, calls fn after scanning each
// row into targets, and returns the number of rows. It names no statement, as
// docs/adr/0005 requires.
func readCatalog(
	ctx context.Context, conn *pgconn.PgConn, sql string, targets []any, fn func() error, args ...any,
) (int64, error) {
	types := pgtype.NewMap()
	values, err := encode(types, args)
	if err != nil {
		return 0, err
	}
	batch := &pgconn.Batch{}
	batch.ExecParams(secureSearchPath, nil, nil, nil, nil)
	batch.ExecParams(sql, values, nil, nil, []int16{pgx.BinaryFormatCode})
	batch.ExecParams(restoreSearchPath, nil, nil, nil, nil)

	results := conn.ExecBatch(ctx, batch)
	var tag pgconn.CommandTag
	if results.NextResult() {
		_, err = results.ResultReader().Close()
	}
	if err == nil && results.NextResult() {
		tag, err = pgx.ForEachRow(pgx.RowsFromResultReader(types, results.ResultReader()), targets, fn)
	}
	if closeErr := results.Close(); err == nil {
		err = closeErr
	}
	return tag.RowsAffected(), err
}

func encode(types *pgtype.Map, args []any) ([][]byte, error) {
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
	return values, nil
}
