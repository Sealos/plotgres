package catalog

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/store/schema"
)

// maxCatalogBytes leaves room for about five times what 1,000 tables with 20,000 columns take.
const maxCatalogBytes = 16 << 20

// checkShare is the part of the limit that the values in conditions can have on top of it. With space of
// their own, they take none from keys and labels, however many there are.
const checkShare = 8

// usableSchemas selects the schemas n that the catalog may show. PostgreSQL
// reserves the prefix pg_ for itself. The data of a Plotgres is hidden whatever the name of
// its schema. The subquery does not depend on n, so it runs once.
const usableSchemas = `
	n.nspname !~ '^pg_' AND n.nspname NOT IN ('information_schema', 'plotgres')
	AND n.oid NOT IN (` + schema.Installations + `)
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
// system says zero after a crash and on standby servers. The estimate of a table
// with inheritance children leaves out their rows, so it is not used.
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
	coalesce(left(rd.description, 1000), ''), coalesce(r.has_children, false),
	CASE
		WHEN r.has_children THEN NULL
		WHEN r.relkind IN ('r', 'm', 'f') AND r.reltuples >= 0 THEN r.reltuples::bigint
		WHEN r.relkind = 'p' THEN partitioned.estimate::bigint
	END,
	coalesce(NOT r.every_column, false),
	columns.*
FROM pg_namespace n
LEFT JOIN pg_description nd ON nd.objoid = n.oid
	AND nd.classoid = 'pg_namespace'::regclass AND nd.objsubid = 0
LEFT JOIN (
	SELECT c.oid, c.relnamespace, c.relname, c.relkind, c.reltuples,
		has_table_privilege(c.oid, 'SELECT') AS every_column,
		c.relkind <> 'p' AND EXISTS (SELECT FROM pg_inherits i WHERE i.inhparent = c.oid) AS has_children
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
		array_agg(a.attnotnull), array_agg(a.collation), array_agg(a.nondeterministic), array_agg(a.comment)
	FROM (
		SELECT a.attnum, a.attname, a.atttypid, a.attnotnull,
			format_type(a.atttypid, a.atttypmod) AS type,
			CASE WHEN co.collprovider <> 'd' THEN co.oid::regcollation::text ELSE '' END AS collation,
			coalesce(NOT co.collisdeterministic, false) AS nondeterministic,
			coalesce(left(ad.description, 1000), '') AS comment
		FROM pg_attribute a
		LEFT JOIN pg_collation co ON co.oid = a.attcollation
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
//
// Unique indexes without a constraint count as unique keys if they cover whole rows
// and plain columns. They do not if the column has a nondeterministic collation, in
// which different strings are equal, and the index another one. NULLS NOT DISTINCT is
// not reported: comparing with = never matches nulls, so it makes no difference to a
// join.
//
// A row of kind "c" is a condition on one column, with the name that the condition has for it. See
// tableChecksSQL.
//
// The names let the loader notice columns that were renamed since it read them. A row
// of kind "replaced" means that another table now has the name of one it read.
var constraintsSQL = `
WITH keys AS (
	SELECT 0::oid AS relation, 'replaced' AS kind, '' AS name, '{}'::int2[] AS columns,
		0::oid AS target, NULL::int2[] AS target_columns, NULL AS condition
	WHERE EXISTS (
		SELECT FROM unnest($1::oid[], $2::text[], $3::text[]) loaded(oid, schema, name)
		JOIN pg_namespace n ON n.nspname = loaded.schema::name
		JOIN pg_class c ON c.relnamespace = n.oid AND c.relname = loaded.name::name
		WHERE c.oid <> loaded.oid
	)
	UNION ALL
	SELECT con.conrelid, con.contype::text, con.conname, con.conkey, con.confrelid, con.confkey, NULL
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
	UNION ALL
	SELECT i.indrelid, 'u', c.relname, (i.indkey::int2[])[0:i.indnkeyatts - 1], 0, NULL, NULL
	FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
	WHERE i.indrelid = ANY ($1::oid[]) AND i.indisunique AND i.indisvalid AND i.indimmediate
		AND i.indpred IS NULL AND i.indexprs IS NULL
		AND NOT EXISTS (
			-- A foreign key of the table to itself also names the index, but does not own it.
			SELECT FROM pg_constraint con
			WHERE con.conrelid = i.indrelid AND con.conindid = i.indexrelid AND con.contype IN ('p', 'u', 'x')
		)
		AND NOT EXISTS (
			SELECT FROM unnest(i.indkey::int2[], i.indcollation::oid[]) k(position, used)
			JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.position
			JOIN pg_collation c ON c.oid = a.attcollation
			WHERE NOT c.collisdeterministic AND k.used <> a.attcollation
		)
	UNION ALL` + tableChecksSQL + `
)
SELECT relation, kind, name::text, columns, CASE kind
		-- The same, but quicker, because there can be very many.
		WHEN 'c' THEN ARRAY(SELECT a.attname::text FROM pg_attribute a WHERE a.attrelid = relation AND a.attnum = columns[1])
		ELSE ` + namesOf("relation", "columns") + `
	END,
	target, coalesce(target_columns, '{}'), ` + namesOf("target", "target_columns") + `,
	coalesce(condition, '')
FROM keys
ORDER BY relation, name, condition`

func namesOf(relation, columns string) string {
	return `ARRAY(
		SELECT a.attname::text
		FROM unnest(keys.` + columns + `) WITH ORDINALITY k(position, n)
		JOIN pg_attribute a ON a.attrelid = keys.` + relation + ` AND a.attnum = k.position
		ORDER BY k.n
	)`
}

// Load reads what the role of the connection can read. A catalog above about
// 16 MiB is cut and marked as truncated. If only values of conditions do not fit, it is not. Views are listed if the role can select
// from them, although PostgreSQL may still refuse a view whose own access to the
// tables below it is missing.
//
// The connection may be inside a transaction, which is left as it was. Otherwise Load
// uses its own, so that everything comes from one snapshot.
func Load(ctx context.Context, conn *pgconn.PgConn) (*Catalog, error) {
	return load(ctx, conn, maxCatalogBytes)
}

// errChanged can only happen in a transaction of the caller where every statement
// sees a new snapshot.
var errChanged = errors.New("the schema keeps changing")

func load(ctx context.Context, conn *pgconn.PgConn, limit int) (catalog *Catalog, err error) {
	err = readOnly(ctx, conn, catalogSettings+plainText, func() error {
		for range 5 {
			l := newLoader(conn, limit)
			catalog = l.catalog
			err := l.run(ctx)
			if !errors.Is(err, errChanged) {
				return err
			}
		}
		return errChanged
	})
	if err != nil {
		return nil, fmt.Errorf("load the catalog: %w", err)
	}
	return catalog, nil
}

func newLoader(conn *pgconn.PgConn, limit int) *loader {
	return &loader{
		conn:      conn,
		limit:     limit,
		catalog:   &Catalog{LoadedAt: time.Now().UTC(), Schemas: []Schema{}, Types: map[uint32]Type{}},
		locations: map[uint32]location{},
		strings:   map[string]string{},
		checks:    map[*Column]check{},

		checkSpace: space{left: limit / checkShare},
	}
}

// run stops each step at the first thing that does not fit: a cut at one place is
// easier to understand than gaps. Tables leave a quarter of the space to their keys
// and to the labels of enums.
func (l *loader) run(ctx context.Context) error {
	if err := l.relations(ctx); err != nil {
		return err
	}
	if err := l.foreign(ctx); err != nil {
		return err
	}
	if err := l.parents(ctx); err != nil {
		return err
	}
	if err := l.constraints(ctx); err != nil {
		return err
	}
	return l.types(ctx)
}

type loader struct {
	conn      *pgconn.PgConn
	limit     int
	catalog   *Catalog
	locations map[uint32]location
	// strings holds one copy of each name, since most repeat many times.
	strings map[string]string
	// checks has what the conditions of tables say about a column.
	checks map[*Column]check
	// checkSpace is what is left for the values in conditions.
	checkSpace space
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

// reserve reports whether the catalog may grow up to limit, and marks it truncated
// if not.
func (l *loader) reserve(bytes, limit int) bool {
	if l.catalog.size+bytes > limit {
		l.catalog.Truncated = true
		return false
	}
	l.catalog.size += bytes
	return true
}

// space ends with the first thing that does not fit, so that smaller ones do not fill gaps.
type space struct {
	used, left int
	full       bool
}

func (s *space) take(bytes int) bool {
	s.full = s.full || bytes > s.left
	if !s.full {
		s.used, s.left = s.used+bytes, s.left-bytes
	}
	return !s.full
}

// Approximate sizes of the structs, with their share of allocation overhead.
const (
	tableBytes  = 256
	columnBytes = 96
	typeBytes   = 192
	keyBytes    = 256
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
		names, types, collations, comments         []string
		typeOIDs                                   []uint32
		notNull, nondeterministic                  []bool
		hasChildren, someColumns                   bool
	)
	limit := l.limit / 4 * 3
	err := readCatalog(ctx, l.conn, relationsSQL, []any{
		&schema, &schemaComment, &oid, &name, &kind, &comment, &hasChildren, &estimate, &someColumns,
		&positions, &names, &types, &typeOIDs, &notNull, &collations, &nondeterministic, &comments,
	}, func() error {
		if l.catalog.Truncated {
			return nil
		}
		schemas := &l.catalog.Schemas
		if len(*schemas) == 0 || (*schemas)[len(*schemas)-1].Name != schema {
			if !l.reserve(tableBytes+len(schema)+len(schemaComment), limit) {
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
			if _, known := l.strings[collations[i]]; !known {
				bytes += len(collations[i])
			}
			if _, known := l.catalog.Types[typeOIDs[i]]; !known {
				bytes += typeBytes
			}
		}
		if !l.reserve(bytes, limit) {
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

				Collation:                 l.intern(collations[i]),
				NondeterministicCollation: nondeterministic[i],
			}
			l.catalog.Types[typeOIDs[i]] = Type{}
		}
		current := &(*schemas)[len(*schemas)-1]
		l.locations[oid] = location{len(*schemas) - 1, len(current.Tables)}
		current.Tables = append(current.Tables, Table{
			Name: name, Kind: kinds[kind], Comment: comment, EstimatedRows: estimate, Columns: columns,
			HasChildren: hasChildren, SomeColumns: someColumns,
		})
		return nil
	})
	if err != nil {
		return fmt.Errorf("read tables: %w", err)
	}
	return nil
}

const parentsSQL = `
WITH RECURSIVE above(oid, parent) AS (
	SELECT inhrelid, inhparent FROM pg_inherits WHERE inhrelid = ANY ($1::oid[])
	UNION
	SELECT above.oid, i.inhparent FROM above JOIN pg_inherits i ON i.inhrelid = above.parent
)
SELECT above.oid, n.nspname::text, c.relname::text
FROM above JOIN pg_class c ON c.oid = above.parent JOIN pg_namespace n ON n.oid = c.relnamespace
ORDER BY above.oid, n.nspname, c.relname`

// parents adds to each table those that it is a part of, or inherits from.
func (l *loader) parents(ctx context.Context) error {
	var (
		oid    uint32
		parent TableName
	)
	err := readCatalog(ctx, l.conn, parentsSQL, []any{&oid, &parent.Schema, &parent.Name}, func() error {
		if l.reserve(4*stringBytes, l.limit) {
			table := l.table(l.locations[oid])
			table.PartOf = append(table.PartOf, TableName{l.intern(parent.Schema), l.intern(parent.Name)})
		}
		return nil
	}, slices.Collect(maps.Keys(l.locations)))
	if err != nil {
		return fmt.Errorf("read what tables are a part of: %w", err)
	}
	return nil
}

func (l *loader) types(ctx context.Context) error {
	set, err := loadTypes(ctx, l.conn, slices.Collect(maps.Keys(l.catalog.Types)), l.limit-l.catalog.size, &l.checkSpace)
	if err != nil {
		return err
	}
	l.catalog.size += set.labelBytes + l.checkSpace.used
	l.catalog.Truncated = l.catalog.Truncated || set.truncated
	for oid := range l.catalog.Types {
		l.catalog.Types[oid] = set.resolve(oid)
	}
	for column, found := range l.checks {
		column.Allowed = found.and(set.checksOf(column.TypeOID)).allowed(l.catalog.Types[column.TypeOID], set.innermost(column.TypeOID))
	}
	return nil
}

func (l *loader) constraints(ctx context.Context) error {
	var (
		oid, targetOID             uint32
		kind, name, condition      string
		positions, targetPositions []int16
		names, targetNames         []string
		full, changed              bool
	)
	oids := make([]uint32, 0, len(l.locations))
	schemas := make([]string, 0, len(l.locations))
	tables := make([]string, 0, len(l.locations))
	for oid, at := range l.locations {
		oids = append(oids, oid)
		schemas = append(schemas, l.catalog.Schemas[at.schema].Name)
		tables = append(tables, l.table(at).Name)
	}
	err := readCatalog(ctx, l.conn, constraintsSQL, []any{
		&oid, &kind, &name, &positions, &names, &targetOID, &targetPositions, &targetNames, &condition,
	}, func() error {
		if kind == "replaced" {
			changed = true
		}
		if changed {
			return nil // The caller starts again.
		}
		table := l.table(l.locations[oid])
		if kind == "n" {
			for i := range table.Columns {
				if slices.Contains(positions, table.Columns[i].Position) {
					table.Columns[i].Nullable = true
				}
			}
			return nil
		}
		if kind == "c" {
			if _, ok := columnsOf(table, positions, names, &changed); ok {
				l.addCheck(table, positions[0], readCheck(condition, name))
			}
			return nil
		}
		if full {
			return nil
		}

		// A key with a column that the role cannot read is not reported.
		columns, ok := columnsOf(table, positions, names, &changed)
		if !ok || kind == "u" && slices.ContainsFunc(table.Unique, func(known []string) bool {
			return slices.Equal(known, columns)
		}) {
			return nil
		}
		var reference Reference
		if kind == "f" {
			at := l.locations[targetOID]
			target := l.table(at)
			referenced, ok := columnsOf(target, targetPositions, targetNames, &changed)
			if !ok {
				return nil
			}
			reference = Reference{Schema: l.catalog.Schemas[at.schema].Name, Table: target.Name, Columns: referenced}
		}
		if !l.reserve(keyBytes+len(name)+stringBytes*(len(columns)+len(reference.Columns)), l.limit) {
			full = true
			return nil
		}
		switch kind {
		case "p":
			table.PrimaryKey = columns
		case "u":
			table.Unique = append(table.Unique, columns)
		case "f":
			table.ForeignKeys = append(table.ForeignKeys, ForeignKey{Name: name, Columns: columns, References: reference})
		}
		return nil
	}, oids, schemas, tables)
	if err != nil {
		return fmt.Errorf("read keys: %w", err)
	}
	if changed {
		return errChanged
	}
	return nil
}

// addCheck adds what a condition says about a column, if there is space for it.
func (l *loader) addCheck(table *Table, position int16, found check) {
	if !found.isList && len(found.not) == 0 || !l.checkSpace.take(found.size()) {
		return
	}
	at := slices.IndexFunc(table.Columns, func(c Column) bool { return c.Position == position })
	column := &table.Columns[at]
	if !column.NondeterministicCollation { // Other values can be equal to those in the list.
		l.checks[column] = l.checks[column].and(found)
	}
}

// columnsOf returns the columns of a key, or false if one of them is not in the catalog.
// It sets changed if one has another name than when the tables were read.
func columnsOf(table *Table, positions []int16, names []string, changed *bool) ([]string, bool) {
	if len(names) != len(positions) {
		*changed = true
		return nil, false
	}
	columns := make([]string, len(positions))
	for i, position := range positions {
		at, found := slices.BinarySearchFunc(table.Columns, position,
			func(c Column, position int16) int { return int(c.Position) - int(position) })
		if !found {
			return nil, false
		}
		columns[i] = table.Columns[at].Name
		if columns[i] != names[i] {
			*changed = true
			return nil, false
		}
	}
	return columns, true
}
