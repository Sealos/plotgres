package catalog

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Sealos/plotgres/internal/parameters"
)

// Relation is a table, a view or a foreign table that a query reads.
type Relation struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
	Kind   Kind   `json:"kind"`
	// Unlisted means that the catalog does not have it, because the role of the connection may not read it itself. It
	// reads it through a view, for example.
	Unlisted bool `json:"-"`
	// Whole means that its partitions are read too, which are not among the relations, because they can be many. See
	// Table.PartOf. Chunked is the same for the chunks of TimescaleDB, and is there together with Whole.
	Whole, Chunked bool `json:"-"`

	// oid names it also after somebody renamed it.
	oid uint32
	// isDirect is whether the query reads it. The others are above or below such a table, or only above with Query.Every.
	isDirect bool
}

// Query is what LoadReads looks at.
type Query struct {
	Ways parameters.Ways
	// Kept are the relations of a stored result. People see its rows, although the query may read others now.
	Kept []KeptRelation
	// Every looks for each partition too, to keep them all with a result: later one can be a table of its own. Then
	// Direct returns them.
	Every bool
}

// KeptRelation is a relation as it was once.
type KeptRelation struct {
	OID          uint32
	Schema, Name string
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
	// DoubtParts means that some optional parts of its SQL could not be looked at.
	DoubtParts Doubt = "parts"
	// DoubtStored means that it is not known what a stored result has rows of, until the next run.
	DoubtStored Doubt = "stored"
	// DoubtConnection means that it runs on another connection, of which nobody can tell whether it leads to the
	// same database, because of an SSH tunnel.
	DoubtConnection Doubt = "connection"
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

// LoadReads tells what each query reads, in the same order: everything that any of its ways does. Parameters are $1, $2
// and so on.
//
// Queries are SQL that people wrote, so PostgreSQL only parses them: nothing of them is planned or runs, and no foreign
// server is asked. Only constants are read, such as '{1}'::positive[]. If their type is made of a domain, its check runs,
// which can be a function of the customer. It does so each time that the question runs too, and also in a transaction
// that only reads. The connection must not be inside a transaction. After the time until, what is left is unavailable,
// and so is all that follows an error.
func LoadReads(ctx context.Context, conn *pgconn.PgConn, queries []Query, until time.Time) ([]Reads, error) {
	found := make([]Reads, len(queries))
	for i := range found {
		found[i].Doubt = DoubtUnavailable
	}
	// To compile the queries about the catalogs takes longer than to run them.
	begin := fmt.Sprintf("BEGIN ISOLATION LEVEL READ COMMITTED READ ONLY; SET LOCAL standard_conforming_strings = on; SET LOCAL jit = off; SET LOCAL lock_timeout = %d", readsLock.Milliseconds())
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
	unwritten, err := findUnwritten(ctx, conn)
	if err != nil {
		return found, fmt.Errorf("find functions that every query can call: %w", err)
	}
	for i, q := range queries {
		if time.Now().After(until) {
			break
		}
		l := look{conn: conn, path: path, until: until.Add(readsTime), parts: map[int]bool{}, at: map[uint32]int{}}
		if len(unwritten) > 0 {
			l.add(Reads{Doubt: DoubtFunction, Functions: unwritten})
		}
		if err := l.query(ctx, q); err != nil {
			return found, fmt.Errorf("look for tables: %w", err)
		}
		found[i] = l.found
		found[i].asked = true
	}
	return found, nil
}

// findUnwritten leaves the search path of the session as it was, because the queries need it.
func findUnwritten(ctx context.Context, conn *pgconn.PgConn) (functions []string, err error) {
	if err := conn.Exec(ctx, "SAVEPOINT plotgres_reads; "+catalogSettings).Close(); err != nil {
		return nil, fmt.Errorf("begin: %w", err)
	}
	var function string
	err = readCatalog(ctx, conn, unwrittenSQL, []any{&function}, func() error {
		functions = append(functions, function)
		return nil
	}, "-", "-", trustedExtensions, readingFunctions)
	if err != nil {
		return nil, err
	}
	if err := conn.Exec(ctx, "ROLLBACK TO SAVEPOINT plotgres_reads; RELEASE SAVEPOINT plotgres_reads").Close(); err != nil {
		return nil, fmt.Errorf("end: %w", err)
	}
	return functions, nil
}

// look collects what one query reads.
type look struct {
	conn *pgconn.PgConn
	path []string
	// every is Query.Every.
	every bool
	// until ends a query with very many ways.
	until time.Time

	found Reads
	at    map[uint32]int // in found.Relations
	// parts are the optional parts of the ways that PostgreSQL accepted.
	parts      map[int]bool
	isAccepted bool
	// isStopped is whether the database does not answer now.
	isStopped bool
}

// query returns an error only if nothing more can be asked.
func (l *look) query(ctx context.Context, q Query) error {
	l.every = q.Every
	if l.found.Relations == nil {
		l.found.Relations = []Relation{}
	}
	if err := l.ways(ctx, q.Ways.All); err != nil {
		return err
	}
	switch {
	case l.isStopped:
	case !l.isAccepted:
		l.doubt(DoubtFailed)
	case q.Ways.Incomplete || len(l.parts) < q.Ways.Parts:
		// PostgreSQL refuses a part each time, for example because its table is missing now.
		l.doubt(DoubtParts)
	}
	if len(q.Kept) > 0 && !l.isStopped {
		isAccepted, err := l.try(ctx, "SELECT 1", q.Kept)
		if err != nil {
			return err
		}
		if !isAccepted {
			l.doubt(DoubtUnavailable)
		}
	}
	slices.SortFunc(l.found.Relations, func(a, b Relation) int {
		return strings.Compare(a.Schema+"\x00"+a.Name, b.Schema+"\x00"+b.Name)
	})
	slices.Sort(l.found.Functions)
	return nil
}

func (l *look) ways(ctx context.Context, ways []parameters.Way) error {
	for _, w := range ways {
		isAccepted := false
		for _, sql := range w.SQL {
			var err error
			if isAccepted, err = l.try(ctx, sql, nil); err != nil {
				return err
			}
			if isAccepted || l.isStopped {
				break
			}
		}
		switch {
		case l.isStopped:
			return nil
		case isAccepted:
			l.isAccepted = true
			for _, part := range w.Parts {
				l.parts[part] = true
			}
		default:
			if err := l.ways(ctx, w.Otherwise); err != nil {
				return err
			}
		}
	}
	return nil
}

// try adds what one statement reads, and reports whether PostgreSQL accepted it.
func (l *look) try(ctx context.Context, sql string, kept []KeptRelation) (isAccepted bool, err error) {
	if time.Now().After(l.until) {
		l.stop()
		return false, nil
	}
	reads, err := loadReads(ctx, l.conn, sql, l.path, kept, l.every)
	if err == nil {
		l.add(reads)
		return true, nil
	}
	if l.conn.IsClosed() || ctx.Err() != nil {
		return false, err
	}
	if err := l.conn.Exec(ctx, "ROLLBACK TO SAVEPOINT plotgres_reads; RELEASE SAVEPOINT plotgres_reads").Close(); err != nil {
		return false, fmt.Errorf("go on after a query that was refused: %w", err)
	}
	if reads.Doubt == DoubtUnavailable {
		l.stop()
	}
	return false, nil
}

func (l *look) stop() {
	l.isStopped = true
	l.doubt(DoubtUnavailable)
}

// doubt keeps the first one, but nothing hides that the database did not answer: then tables can be missing that it
// would name, and it has to be asked again soon.
func (l *look) doubt(why Doubt) {
	if l.found.Doubt == NoDoubt || why == DoubtUnavailable {
		l.found.Doubt = why
	}
}

func (l *look) add(reads Reads) {
	l.doubt(reads.Doubt)
	for _, name := range reads.Functions {
		if !slices.Contains(l.found.Functions, name) {
			l.found.Functions = append(l.found.Functions, name)
		}
	}
	for _, relation := range reads.Relations {
		if at, known := l.at[relation.oid]; known {
			same := &l.found.Relations[at]
			same.isDirect, same.Whole, same.Chunked = same.isDirect || relation.isDirect, same.Whole || relation.Whole, same.Chunked || relation.Chunked
			continue
		}
		if len(l.found.Relations) == maxRelations {
			l.doubt(DoubtTooMany)
			return
		}
		l.at[relation.oid] = len(l.found.Relations)
		l.found.Relations = append(l.found.Relations, relation)
	}
}

// Direct returns the relations that the query reads itself, to keep them with its result.
func (r Reads) Direct() (direct []KeptRelation) {
	for _, relation := range r.Relations {
		if relation.isDirect {
			direct = append(direct, KeptRelation{relation.oid, relation.Schema, relation.Name})
		}
	}
	return direct
}

// loadReads takes one round trip. After an error, the caller goes back to the savepoint.
func loadReads(ctx context.Context, conn *pgconn.PgConn, sql string, path []string, kept []KeptRelation, every bool) (Reads, error) {
	oids, schemas, names := make([]uint32, len(kept)), make([]string, len(kept)), make([]string, len(kept))
	for i, k := range kept {
		oids[i], schemas[i], names[i] = k.OID, k.Schema, k.Name
	}
	arguments, err := encodeArguments(sql, path, trustedExtensions, readingFunctions, oids, schemas, names)
	if err != nil {
		return Reads{Doubt: DoubtFailed}, err
	}
	arguments = append(arguments, strconv.AppendBool(nil, every))
	pipeline := conn.StartPipeline(ctx)
	pipeline.SendQueryParams("SAVEPOINT plotgres_reads", nil, nil, nil, nil)
	pipeline.SendPrepare("", sql, nil)
	pipeline.SendQueryParams(catalogSettings, nil, nil, nil, nil)
	pipeline.SendQueryParams(readsSQL, arguments, nil, nil, nil)
	pipeline.SendQueryParams("ROLLBACK TO SAVEPOINT plotgres_reads", nil, nil, nil, nil)
	pipeline.SendQueryParams("RELEASE SAVEPOINT plotgres_reads", nil, nil, nil, nil) // Otherwise the next one is inside of it.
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

// encodeArguments takes lists of texts and of OIDs.
func encodeArguments(sql string, lists ...any) ([][]byte, error) {
	types := pgtype.NewMap()
	arguments := [][]byte{[]byte(sql)}
	for _, list := range lists {
		oid := uint32(pgtype.TextArrayOID)
		if _, isOIDs := list.([]uint32); isOIDs {
			oid = pgtype.OIDArrayOID
		}
		encoded, err := types.Encode(oid, pgtype.TextFormatCode, list, nil)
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
		if len(row) != 8 {
			doubt(DoubtFailed) // The server is not trusted.
			break
		}
		switch what, name, flag := row[0], row[2], row[4] == "t"; what {
		case "relation":
			oid, err := strconv.ParseUint(row[5], 10, 32)
			if err != nil {
				doubt(DoubtFailed)
			}
			reads.Relations = append(reads.Relations, Relation{Schema: row[1], Name: name, Kind: kinds[row[3]], Unlisted: !flag,
				Whole: row[7] != "", Chunked: row[7] == "chunks", oid: uint32(oid), isDirect: row[6] == "t"})
		case "missing": // It was dropped since.
			doubt(DoubtFailed)
		case "statistics":
			doubt(DoubtStatistics)
		case "called", "named", "checked":
			if what == "named" && !mayCall(sql, name, row[3]) || what == "checked" && flag && !makesRows(sql, row[1]) {
				continue
			}
			doubt(DoubtFunction)
			if !slices.Contains(reads.Functions, name) {
				reads.Functions = append(reads.Functions, name)
			}
		}
	}
	return reads
}

// escapedName matches identifiers such as U&"d\0061ta".
var escapedName = regexp.MustCompile(`(?i)\bu&"`)

// longName is the length in bytes from which a name can be the rest of a longer one. The last character can have four.
const longName = 60

// before and after are what can stand beside a name.
const before, after = `(?is)(?:^|[^\w$])`, `(?:[^\w$]|$)`

// mayCall reports whether a query can call a function with this name. It looks at all of the text, also at strings and
// comments, because to be wrong about where one ends would hide a call.
//
// PostgreSQL also takes a function with one argument that is written like a column. kind says of what: "row" is a table,
// as in orders.total, and "value" is anything else, as in ('a'::text).peek, tags[1].peek, $1.peek, or t.peek where t is
// a function in FROM. So a column with that name behind a point counts too.
func mayCall(sql, name, kind string) bool {
	if len(name) >= longName {
		return true // PostgreSQL cuts longer names to this one, so the query can go on after it.
	}
	pattern := before + regexp.QuoteMeta(strings.ReplaceAll(name, `"`, `""`))
	if kind == "row" {
		pattern += after
	} else {
		name := pattern[len(before):]
		pattern += `"?[\s\v]*(?:\(|/\*|--)` // Between the name and the parenthesis there can be a comment.
		if kind == "value" {
			// So can there be between the point and the name.
			pattern += `|(?:\.|\*/|--[^\r\n]*[\r\n])[\s\v]*"?` + name + after
		}
	}
	expression, err := regexp.Compile(pattern)
	return err != nil || expression.MatchString(sql)
}

// makingRows matches what can make rows of a table from something else.
var makingRows = regexp.MustCompile(`(?i)::|cast|json|xml|record|#=`)

// makesRows reports whether a query can make a row of the type that a table has, and does not only read the table.
func makesRows(sql, table string) bool {
	if makingRows.MatchString(sql) {
		return true
	}
	expression, err := regexp.Compile(before + regexp.QuoteMeta(strings.ReplaceAll(table, `"`, `""`)) + `"?[\s\v]*(?:'|/\*|--|\$|e'|u&)`)
	return err != nil || expression.MatchString(sql)
}
