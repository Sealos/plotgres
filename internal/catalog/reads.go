package catalog

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Relation is a table, a view or a foreign table that a query reads.
type Relation struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
	Kind   Kind   `json:"kind"`
	// Unlisted means that the catalog does not have it, because the role of the connection may not read it itself. It
	// reads it through a view, for example.
	Unlisted bool `json:"-"`
}

// Doubt is why nobody can say that a query reads nothing else than what was found.
type Doubt string

// The doubts. No doubt means that the relations are all of them.
const (
	NoDoubt Doubt = ""
	// DoubtFunction means that it calls something whose code can read any table.
	DoubtFunction Doubt = "function"
	// DoubtStatistics means that it reads statistics of PostgreSQL, which have values of all tables.
	DoubtStatistics Doubt = "statistics"
	// DoubtFailed means that PostgreSQL does not accept it now, for example because a table is missing.
	DoubtFailed Doubt = "failed"
	// DoubtUnavailable means that the database could not be asked, or did not answer in time.
	DoubtUnavailable Doubt = "unavailable"
	// DoubtTooMany means that there are more than maxRelations.
	DoubtTooMany Doubt = "too_many"
)

// Reads is what a query reads. It is shared between callers, so it must not be changed.
type Reads struct {
	Relations []Relation
	Doubt     Doubt
	// Functions are the names behind DoubtFunction, as far as they have one.
	Functions []string

	// asked is whether the database was asked about this query, however it answered.
	asked bool
}

const (
	// maxRelations bounds the memory for one query. Only tables with very many children that inherit have more.
	maxRelations = 2000
	readsTime    = 5 * time.Second
	readsLock    = time.Second
)

// trustedExtensions are those whose functions read no tables of others, or only in PL/pgSQL, which is never trusted.
// Only somebody with access to the files of the server can add one, so nobody can use these names for something else.
// Before you add another, look for functions that take the name of a table or SQL as a text, as in dblink and tablefunc.
var trustedExtensions = []string{
	"btree_gin", "btree_gist", "citext", "cube", "earthdistance", "fuzzystrmatch", "hstore", "intarray", "isn", "ltree",
	"pg_trgm", "pgcrypto", "postgis", "postgis_raster", "postgis_sfcgal", "seg", "timescaledb", "unaccent", "uuid-ossp", "vector",
}

// readingFunctions are those of PostgreSQL and PostGIS that run SQL from a text, or read tables or files whose name
// is a value.
var readingFunctions = []string{
	"query_to_xml", "query_to_xml_and_xmlschema", "cursor_to_xml", "table_to_xml", "table_to_xml_and_xmlschema",
	"schema_to_xml", "schema_to_xml_and_xmlschema", "database_to_xml", "database_to_xml_and_xmlschema",
	"ts_stat", "ts_rewrite", "pg_read_file", "pg_read_binary_file",
	"pg_logical_slot_get_changes", "pg_logical_slot_peek_changes", "pg_logical_slot_get_binary_changes", "pg_logical_slot_peek_binary_changes",
	"st_estimatedextent", "st_estimated_extent", "_postgis_stats",
}

// opaque is whether the code of a function p can read tables that nobody sees from outside. A function in C that says
// that it is immutable does not: only an administrator of the server can create one.
const opaque = `(p.proname = ANY ($4::text[]) OR p.oid >= 16384
	AND NOT (p.prokind = 'f' AND p.provolatile = 'i' AND p.prolang = (SELECT oid FROM pg_language WHERE lanname = 'c'))
	AND NOT (p.prolang IN (SELECT oid FROM pg_language WHERE lanname IN ('c', 'internal', 'sql')) AND EXISTS (
		SELECT FROM pg_depend d JOIN pg_extension e ON e.oid = d.refobjid
		WHERE d.classid = 'pg_proc'::regclass AND d.objid = p.oid AND d.deptype = 'e'
			AND d.refclassid = 'pg_extension'::regclass AND e.extname = ANY ($3::text[]))))`

// readsSQL describes the query $1 that was parsed right before in this transaction. $2 are the schemas in which its
// names were looked for.
//
// PostgreSQL locks each relation that a query names, until the end of the transaction, and also those behind its views.
// So the locks are the answer of its own parser: joins that the planner would remove are there, and no privilege is
// needed. What a materialized view was made of is not locked, and comes from its dependencies.
//
// A continuous aggregate of TimescaleDB is a view on a table that TimescaleDB fills, and only a view that it keeps beside
// that, with the same number, names the tables that it was made of.
//
// The rows of a table are also those of the tables above it that it is a part of, or inherits from, and those of the tables below. The partitions
// of a table that the role can read are left out, as in Load.
const readsSQL = `
WITH RECURSIVE behind(oid) AS (
	SELECT l.relation FROM pg_locks l
	WHERE l.locktype = 'relation' AND l.pid = pg_backend_pid()
		AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database())
	UNION
	SELECT next.oid
	FROM behind CROSS JOIN LATERAL (
		SELECT d.refobjid
		FROM pg_rewrite r JOIN pg_depend d ON d.classid = 'pg_rewrite'::regclass AND d.objid = r.oid AND d.refclassid = 'pg_class'::regclass
		WHERE r.ev_class = behind.oid AND r.ev_type = '1'
		UNION ALL
		SELECT source.oid
		FROM pg_class kept JOIN pg_namespace n ON n.oid = kept.relnamespace AND n.nspname = '_timescaledb_internal'
		JOIN pg_class source ON source.relnamespace = n.oid AND source.relname = replace(kept.relname, '_materialized_hypertable_', '_direct_view_')
		WHERE kept.oid = behind.oid AND kept.relname ~ '^_materialized_hypertable_[0-9]+$'
	) next(oid)
), below(oid) AS (
	SELECT oid FROM behind
	UNION
	SELECT i.inhrelid
	FROM below
	JOIN pg_class c ON c.oid = below.oid
	JOIN pg_namespace n ON n.oid = c.relnamespace AND NOT (c.relkind = 'p' AND ` + usableSchemas + ` AND ` + readableRelations + `)
	JOIN pg_inherits i ON i.inhparent = below.oid
), family(oid) AS (
	SELECT oid FROM below
	UNION
	SELECT i.inhparent FROM family JOIN pg_inherits i ON i.inhrelid = family.oid
), telling AS (
	SELECT c.oid FROM pg_class c WHERE c.relnamespace = 'pg_catalog'::regnamespace
		AND c.relname IN ('pg_statistic', 'pg_stats', 'pg_statistic_ext_data', 'pg_stats_ext', 'pg_stats_ext_exprs', 'pg_largeobject')
), rules AS (
	SELECT 'pg_rewrite'::regclass AS class, r.oid, r.ev_action::text AS action FROM behind JOIN pg_rewrite r ON r.ev_class = behind.oid AND r.ev_type = '1'
	WHERE behind.oid >= 16384
	UNION ALL
	-- Policies decide which rows are seen. A view reads with the rights of its owner, to whom others can apply.
	SELECT 'pg_policy'::regclass, p.oid, concat(p.polqual, p.polwithcheck) FROM behind JOIN pg_class c ON c.oid = behind.oid AND c.relrowsecurity
	JOIN pg_policy p ON p.polrelid = c.oid
	WHERE row_security_active(c.oid) OR EXISTS (SELECT FROM behind b JOIN pg_class v ON v.oid = b.oid WHERE v.relkind IN ('v', 'm') AND v.oid >= 16384)
)
SELECT 'relation' AS what, n.nspname::text AS schema, c.relname::text AS name, c.relkind::text AS kind, coalesce(` + usableSchemas + ` AND ` + readableRelations + `, false) AS flag
FROM family JOIN pg_class c ON c.oid = family.oid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f') AND n.nspname <> 'information_schema' AND n.nspname !~ '^pg_'
	AND NOT EXISTS (SELECT FROM pg_depend d WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e')
UNION ALL
SELECT 'missing', '', '', '', false FROM behind WHERE NOT EXISTS (SELECT FROM pg_class c WHERE c.oid = behind.oid)
UNION ALL
SELECT 'statistics', '', '', '', false FROM behind
WHERE behind.oid IN (SELECT oid FROM telling) OR behind.oid IN (SELECT c.oid FROM pg_class c WHERE c.relkind = 't')
UNION ALL
SELECT 'statistics', '', '', '', false FROM rules WHERE EXISTS (SELECT FROM telling WHERE strpos(rules.action, ':relid ' || telling.oid || ' ') > 0)
UNION ALL
SELECT 'called', '', p.proname::text, '', false FROM pg_proc p
WHERE ` + opaque + ` AND (
	p.oid IN (SELECT d.refobjid FROM rules JOIN pg_depend d ON d.classid = rules.class AND d.objid = rules.oid AND d.refclassid = 'pg_proc'::regclass)
	OR p.oid IN (SELECT o.oprcode FROM rules JOIN pg_depend d ON d.classid = rules.class AND d.objid = rules.oid AND d.refclassid = 'pg_operator'::regclass
		JOIN pg_operator o ON o.oid = d.refobjid)
	OR p.oid < 16384 AND EXISTS (SELECT FROM rules WHERE strpos(rules.action, ':funcid ' || p.oid || ' ') > 0))
UNION ALL
-- Calls in the query itself are found by their names, because PostgreSQL does not tell them. Namesakes count too.
SELECT 'named', '', p.proname::text, '', p.pronargs > 0 AND p.proargtypes[0] IN (SELECT t.oid FROM pg_type t WHERE t.typtype IN ('c', 'p'))
FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE ` + opaque + ` AND p.prorettype NOT IN ('trigger'::regtype, 'event_trigger'::regtype)
	AND strpos(lower($1), lower(replace(p.proname, '"', '""'))) > 0
	AND (n.nspname::text = ANY ($2::text[]) OR strpos(lower($1), lower(replace(n.nspname, '"', '""'))) > 0)
UNION ALL
-- Words such as LIKE and BETWEEN are operators too.
SELECT 'called', '', p.proname::text, '', false FROM pg_operator o JOIN pg_proc p ON p.oid = o.oprcode
WHERE ` + opaque + ` AND (strpos($1, o.oprname) > 0 OR o.oprname IN ('=', '<>', '<', '<=', '>', '>=', '~~', '!~~', '~~*', '!~~*'))
UNION ALL
-- A cast can happen without a word in the query.
SELECT 'called', '', p.proname::text, '', false FROM pg_cast c JOIN pg_proc p ON p.oid = c.castfunc WHERE ` + opaque

// LoadReads tells what each query reads, in the same order. A query is a list of ways to write it, of which the first
// that PostgreSQL accepts counts, as when it runs. Parameters are $1, $2 and so on.
//
// Queries are SQL that people wrote, so PostgreSQL only parses them: nothing of them is planned or runs, and no foreign
// server is asked. Only constants are read, such as '{1}'::positive[]. If their type is made of a domain, its check runs, which can be a
// function of the customer. It does so each time that the question runs too, and also in a transaction that only reads. The connection must not be inside a transaction. After the time
// until, what is left is unavailable, and so is all that follows an error.
func LoadReads(ctx context.Context, conn *pgconn.PgConn, queries [][]string, until time.Time) ([]Reads, error) {
	found := make([]Reads, len(queries))
	for i := range found {
		found[i].Doubt = DoubtUnavailable
	}
	begin := fmt.Sprintf("BEGIN ISOLATION LEVEL READ COMMITTED READ ONLY; SET LOCAL lock_timeout = %d", readsLock.Milliseconds())
	if err := conn.Exec(ctx, begin).Close(); err != nil {
		return found, fmt.Errorf("begin to look for tables: %w", err)
	}
	defer func() {
		if !conn.IsClosed() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readsTime)
			defer cancel()
			_ = conn.Exec(ctx, "ROLLBACK").Close() // The session is reset after this too.
		}
	}()
	if err := conn.Exec(ctx, timeLimit(readsTime)).Close(); err != nil {
		return found, fmt.Errorf("limit the time to look for tables: %w", err)
	}
	var path []string
	if err := readCatalog(ctx, conn, "SELECT pg_catalog.current_schemas(true)::pg_catalog.text[]", []any{&path}, func() error { return nil }); err != nil {
		return found, fmt.Errorf("find the search path: %w", err)
	}
	for i, ways := range queries {
		if time.Now().After(until) {
			break
		}
		for _, sql := range ways {
			reads, err := loadReads(ctx, conn, sql, path)
			if err != nil {
				if conn.IsClosed() || ctx.Err() != nil {
					return found, fmt.Errorf("look for tables: %w", err)
				}
				if err := conn.Exec(ctx, "ROLLBACK TO SAVEPOINT plotgres_reads").Close(); err != nil {
					return found, fmt.Errorf("look for the next tables: %w", err)
				}
			}
			reads.asked = true
			found[i] = reads
			if err == nil {
				break
			}
		}
	}
	return found, nil
}

// loadReads takes one round trip. After an error, the caller goes back to the savepoint.
func loadReads(ctx context.Context, conn *pgconn.PgConn, sql string, path []string) (Reads, error) {
	arguments, err := textArguments(sql, path, trustedExtensions, readingFunctions)
	if err != nil {
		return Reads{Doubt: DoubtFailed}, err
	}
	pipeline := conn.StartPipeline(ctx)
	pipeline.SendQueryParams("SAVEPOINT plotgres_reads", nil, nil, nil, nil)
	pipeline.SendPrepare("", sql, nil)
	pipeline.SendQueryParams(catalogSettings, nil, nil, nil, nil)
	pipeline.SendQueryParams(readsSQL, arguments, nil, nil, nil)
	pipeline.SendQueryParams("ROLLBACK TO SAVEPOINT plotgres_reads", nil, nil, nil, nil)
	err = pipeline.Sync()
	var rows [][]string
	for err == nil {
		var result any
		if result, err = pipeline.GetResults(); err != nil {
			break
		}
		if _, isEnd := result.(*pgconn.PipelineSync); isEnd {
			break
		}
		if reader, ok := result.(*pgconn.ResultReader); ok {
			for reader.NextRow() {
				if len(rows) > maxRelations {
					continue
				}
				row := make([]string, len(reader.Values()))
				for i, value := range reader.Values() {
					row[i] = string(value)
				}
				rows = append(rows, row)
			}
			_, err = reader.Close()
		}
	}
	if closeErr := pipeline.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return Reads{Doubt: doubtAfter(err)}, err
	}
	return describe(sql, rows), nil
}

// doubtAfter tells what is wrong with the query from what is wrong with the moment, such as a table that is locked.
func doubtAfter(err error) Doubt {
	failed := new(pgconn.PgError)
	if errors.As(err, &failed) && failed.Code != queryCanceled && failed.Code != lockNotAvailable {
		switch failed.Code[:min(len(failed.Code), 2)] {
		case "53", "57", "58", "XX": // Too few resources, an intervention, or an error of the system.
		default:
			return DoubtFailed
		}
	}
	return DoubtUnavailable
}

const lockNotAvailable = "55P03"

func textArguments(sql string, lists ...[]string) ([][]byte, error) {
	types := pgtype.NewMap()
	arguments := [][]byte{[]byte(sql)}
	for _, list := range lists {
		encoded, err := types.Encode(pgtype.TextArrayOID, pgtype.TextFormatCode, list, nil)
		if err != nil {
			return nil, fmt.Errorf("encode names: %w", err)
		}
		arguments = append(arguments, encoded)
	}
	return arguments, nil
}

// describe reads the rows of readsSQL about a query.
func describe(sql string, rows [][]string) Reads {
	reads := Reads{Relations: []Relation{}}
	doubt := func(why Doubt) {
		if reads.Doubt == NoDoubt {
			reads.Doubt = why
		}
	}
	if escapedName.MatchString(sql) {
		doubt(DoubtFunction) // The name of a function can be written in many ways then.
	}
	for i, row := range rows {
		if i == maxRelations {
			doubt(DoubtTooMany)
			break
		}
		if len(row) != 5 {
			doubt(DoubtFailed) // The server is not trusted.
			break
		}
		switch what, name, flag := row[0], row[2], row[4] == "t"; what {
		case "relation":
			reads.Relations = append(reads.Relations, Relation{Schema: row[1], Name: name, Kind: kinds[row[3]], Unlisted: !flag})
		case "missing": // It was dropped since.
			doubt(DoubtFailed)
		case "statistics":
			doubt(DoubtStatistics)
		case "called", "named":
			if what == "named" && !mayCall(sql, name, flag) {
				continue
			}
			doubt(DoubtFunction)
			if !slices.Contains(reads.Functions, name) {
				reads.Functions = append(reads.Functions, name)
			}
		}
	}
	slices.SortFunc(reads.Relations, func(a, b Relation) int {
		return strings.Compare(a.Schema+"\x00"+a.Name, b.Schema+"\x00"+b.Name)
	})
	slices.Sort(reads.Functions)
	return reads
}

// escapedName matches identifiers such as U&"d\0061ta".
var escapedName = regexp.MustCompile(`(?i)\bu&"`)

// longName is the length in bytes from which a name can be the rest of a longer one. The last character can have four.
const longName = 60

// mayCall reports whether a query can call a function with this name. It looks at all of the text, also at strings and
// comments, because to be wrong about where one ends would hide a call. With takesRow the function can also be written like a
// column of a table: orders.total.
func mayCall(sql, name string, takesRow bool) bool {
	if len(name) >= longName {
		return true // PostgreSQL cuts longer names to this one, so the query can go on after it.
	}
	const before, after = `(?is)(?:^|[^\w$])`, `(?:[^\w$]|$)`
	pattern := before + regexp.QuoteMeta(strings.ReplaceAll(name, `"`, `""`))
	if takesRow {
		pattern += after
	} else {
		pattern += `"?[\s\v]*(?:\(|/\*|--)` // Between the name and the parenthesis there can be a comment.
	}
	expression, err := regexp.Compile(pattern)
	return err != nil || expression.MatchString(sql)
}
