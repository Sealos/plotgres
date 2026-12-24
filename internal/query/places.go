package query

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/parameters"
	"github.com/Sealos/plotgres/internal/pgdial"
)

const (
	// simplifiedPoints is how many points a shape can have before it is simplified.
	simplifiedPoints = 200
	// shapeSteps is how fine a simplified shape stays: it moves by at most this part of its own width or height.
	// So it looks the same on any screen that shows all of it.
	shapeSteps = 2000
	// failedInternally is the code of PostGIS for what it cannot do, such as converting a place outside of the
	// area of a reference system.
	failedInternally = "XX000"
	// notAllowed is the code for a missing right, such as that to run a function.
	notAllowed = "42501"

	// maxHeld is how much of a result with places waits in memory, see holder. Most results are smaller.
	maxHeld = 2 << 20
	// heldValueOverhead is about what a value takes in memory besides its bytes.
	heldValueOverhead = 32
)

// IsPlace reports whether a column has places of PostGIS. ConvertPlaces makes them GeoJSON.
func (c Column) IsPlace() bool {
	return c.postgis != "" || c.Type == "geometry" || c.Type == "geography"
}

// placeFunctions are the functions of PostGIS that convertingSQL calls, with exactly the arguments that it gives them.
// So nothing is left to the rules by which PostgreSQL chooses between functions with the same name, which can prefer
// one that somebody else made in the schema of PostGIS.
var placeFunctions = []string{
	"st_asgeojson(geometry,int4,int4)", "st_curvetoline(geometry,float8,int4,int4)", "st_force2d(geometry)", "st_geometrytype(geometry)",
	"st_hasarc(geometry)", "st_npoints(geometry)", "st_simplify(geometry,float8,bool)", "st_srid(geometry)", "st_transform(geometry,int4)",
	"st_xmax(box3d)", "st_xmin(box3d)", "st_ymax(box3d)", "st_ymin(box3d)",
}

// referenceSystems is the table of PostGIS from which ST_Transform reads, with the rights of the role.
const referenceSystems = "spatial_ref_sys"

// postgisSQL returns which of placeFunctions are in the schema and belong to the extension, and the name of
// referenceSystems if ST_Transform can read it: the role needs the right to, and pg_catalog has to come first in its
// search path. ST_Transform asks with a statement of its own, whose operator would otherwise be anybody's.
const postgisSQL = `WITH owned AS (
		SELECT d.classid, d.objid FROM pg_catalog.pg_depend d JOIN pg_catalog.pg_extension e ON e.oid OPERATOR(pg_catalog.=) d.refobjid
		WHERE d.refclassid OPERATOR(pg_catalog.=) 'pg_catalog.pg_extension'::pg_catalog.regclass
			AND d.deptype OPERATOR(pg_catalog.=) 'e' AND e.extname OPERATOR(pg_catalog.=) 'postgis')
	SELECT f.signature FROM (
		SELECT pg_catalog.concat(p.proname, '(', pg_catalog.array_to_string(ARRAY(
			SELECT t.typname FROM pg_catalog.unnest(p.proargtypes::pg_catalog.oid[]) WITH ORDINALITY a (argument, place)
			JOIN pg_catalog.pg_type t ON t.oid OPERATOR(pg_catalog.=) a.argument ORDER BY a.place), ','), ')') AS signature
		FROM owned JOIN pg_catalog.pg_proc p ON p.oid OPERATOR(pg_catalog.=) owned.objid
		JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) p.pronamespace
		WHERE owned.classid OPERATOR(pg_catalog.=) 'pg_catalog.pg_proc'::pg_catalog.regclass AND n.nspname OPERATOR(pg_catalog.=) $1::pg_catalog.name
	) f WHERE f.signature OPERATOR(pg_catalog.=) ANY ($2::pg_catalog.text[])
	UNION ALL SELECT c.relname::pg_catalog.text
	FROM owned JOIN pg_catalog.pg_class c ON c.oid OPERATOR(pg_catalog.=) owned.objid
	JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) c.relnamespace
	WHERE owned.classid OPERATOR(pg_catalog.=) 'pg_catalog.pg_class'::pg_catalog.regclass AND n.nspname OPERATOR(pg_catalog.=) $1::pg_catalog.name
		AND c.relname OPERATOR(pg_catalog.=) '` + referenceSystems + `' AND pg_catalog.has_table_privilege(c.oid, 'SELECT')
		AND 'pg_catalog' OPERATOR(pg_catalog.=) (SELECT s.name FROM pg_catalog.unnest(pg_catalog.current_schemas(true)) WITH ORDINALITY s (name, place)
			WHERE NOT pg_catalog.starts_with(s.name::pg_catalog.text, 'pg_temp_') ORDER BY s.place LIMIT 1)`

// postgis is what a role can use of PostGIS.
type postgis struct {
	// exact is whether every one of placeFunctions belongs to the extension.
	exact bool
	// transforms is whether PostGIS can read the reference systems for the role. Without that, only places that have
	// longitude and latitude already become GeoJSON.
	transforms bool
}

// postgisIn looks at the PostGIS in a schema. As for the names of types, the answer is kept for a while.
func (p *pools) postgisIn(ctx context.Context, c *conn, schema string) (postgis, error) {
	p.mu.Lock()
	known, found := c.pool.postgis[schema]
	p.mu.Unlock()
	if found {
		return known, nil
	}
	rows, err := ownQuery(ctx, c.pg, postgisSQL, 1, len(placeFunctions)+1, schema, `{"`+strings.Join(placeFunctions, `","`)+`"}`)
	if err != nil {
		return postgis{}, err
	}
	functions := 0
	for _, row := range rows {
		if row[0] == referenceSystems {
			known.transforms = true
		} else {
			functions++
		}
	}
	known.exact = functions == len(placeFunctions)
	p.mu.Lock()
	defer p.mu.Unlock()
	if c.pool.postgis == nil {
		c.pool.postgis = make(map[string]postgis)
	}
	c.pool.postgis[schema] = known
	return known, nil
}

// convertPlaces prepares a statement around that of the request, which makes GeoJSON of its values of PostGIS.
//
// PostgreSQL has accepted and described the statement of the person before, by itself. So its errors, the names of its
// columns and the types of its parameters are not changed by what is around it. If PostgreSQL does not
// accept the one around it, for example because the role may not use the schema of PostGIS, the statement
// runs as it is, and the values stay those of PostGIS.
func (r *run) convertPlaces(ctx context.Context, columns []Column, original *pgconn.StatementDescription) (*pgconn.StatementDescription, error) {
	first := slices.IndexFunc(columns, func(c Column) bool { return c.postgis != "" })
	if first < 0 {
		return original, nil
	}
	ctx, cancel := context.WithTimeoutCause(ctx, setupTimeout, errDeadline)
	defer cancel()
	// A database has PostGIS only once.
	found, err := r.manager.pools.postgisIn(ctx, r.conn, columns[first].postgis)
	if err != nil {
		return nil, r.conn.setupResult(ctx, &setupError{err})
	}
	if !found.exact {
		// The query above replaced the unnamed statement.
		description, err := r.conn.pg.Prepare(ctx, "", r.request.SQL, nil)
		return description, r.conn.setupResult(ctx, err)
	}
	sql, before := convertingSQL(r.request.SQL, columns, found.transforms)
	description, err := r.conn.prepareInSavepoint(ctx, sql, original.ParamOIDs)
	if err == nil {
		r.before = before
		return description, r.conn.setupResult(ctx, nil)
	}
	if server := new(pgconn.PgError); !errors.As(err, &server) || server.Code == queryCanceled || r.conn.pg.IsClosed() {
		return nil, r.conn.setupResult(ctx, &setupError{err})
	}
	return r.withoutConverting(ctx, r.request.Connection.StatementTimeout)
}

// withoutConverting prepares the statement of the person as it is, after the one around it failed. It can
// take as long as timeout, which is less than usual if the other one ran.
func (r *run) withoutConverting(ctx context.Context, timeout time.Duration) (*pgconn.StatementDescription, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, setupTimeout, errDeadline)
	defer cancel()
	r.before = -1
	sql := fmt.Sprintf("ROLLBACK TO SAVEPOINT plotgres_places; SET LOCAL statement_timeout = %d", timeout.Milliseconds())
	if err := r.conn.pg.Exec(ctx, sql).Close(); err != nil {
		return nil, r.conn.setupResult(ctx, &setupError{err})
	}
	description, err := r.conn.pg.Prepare(ctx, "", r.request.SQL, nil)
	return description, r.conn.setupResult(ctx, err)
}

// prepareInSavepoint keeps the transaction usable if the statement is refused, or fails later.
func (c *conn) prepareInSavepoint(ctx context.Context, sql string, types []uint32) (*pgconn.StatementDescription, error) {
	if err := c.pg.Exec(ctx, "SAVEPOINT plotgres_places").Close(); err != nil {
		return nil, err
	}
	return c.pg.Prepare(ctx, "", sql, types)
}

// canGoWithoutConverting reports whether PostGIS may be the reason for an error, so that the statement can work as it is.
// An error of the statement itself then comes again.
func (r *run) canGoWithoutConverting(ctx context.Context, err error) bool {
	server := new(pgconn.PgError)
	return r.before >= 0 && ctx.Err() == nil && !r.conn.pg.IsClosed() && errors.As(err, &server) && !pgdial.Fatal(server) &&
		(server.Code == failedInternally || server.Code == notAllowed)
}

// holder keeps the beginning of a result with places back, because PostGIS can fail at any of them. As long as nobody
// got anything, the statement can run again without converting. It is a Consumer.
type holder struct {
	to      Consumer
	columns []Column
	rows    [][][]byte
	bytes   int64
	enough  Enough
	taken   int  // the bytes that count for enough
	passes  bool // whether everything goes on at once
}

// isEnough reports whether the consumer ends the execution with this row. It can be true a little early, which only means
// that the statement cannot run again.
func (h *holder) isEnough(values [][]byte) bool {
	for _, value := range values {
		size := len(value)
		if h.enough.Value > 0 {
			size = min(size, h.enough.Value)
		}
		h.taken += size + len("null")
	}
	return h.enough.Rows > 0 && len(h.rows) >= h.enough.Rows || h.enough.Bytes > 0 && h.taken > h.enough.Bytes
}

// Columns implements Consumer.
func (h *holder) Columns(ctx context.Context, columns []Column) error {
	if h.passes {
		return h.to.Columns(ctx, columns)
	}
	h.columns = columns
	return nil
}

// Row implements Consumer.
func (h *holder) Row(ctx context.Context, values [][]byte) error {
	if !h.passes {
		size := rowSize(values) + heldValueOverhead*int64(len(values))
		if !h.isEnough(values) && h.bytes+size <= maxHeld {
			row := make([][]byte, len(values))
			for i, value := range values {
				row[i] = bytes.Clone(value) // nil stays nil.
			}
			h.rows, h.bytes = append(h.rows, row), h.bytes+size
			return nil
		}
		if err := h.pass(ctx); err != nil {
			return err
		}
	}
	return h.to.Row(ctx, values)
}

// pass gives away what it has.
func (h *holder) pass(ctx context.Context) error {
	if h.passes {
		return nil
	}
	h.passes = true
	rows := h.rows
	h.rows = nil
	if err := h.to.Columns(ctx, h.columns); err != nil {
		return err
	}
	for _, row := range rows {
		if err := h.to.Row(ctx, row); err != nil {
			return err
		}
	}
	return nil
}

// convertingSQL returns the statement, and how many characters are before that of the person.
//
// Each step is a subquery with OFFSET 0, which PostgreSQL does not merge with the next one. Otherwise it would compute an
// expression of the person once for each place where the steps name its column. The order of the rows stays, and rows are
// still read only as far as somebody asks for them. The steps:
//
//  1. curves become lines, and a third dimension goes
//  2. coordinates become longitude and latitude, if PostGIS knows what they are now. Without transforms, they stay
//  3. shapes with many points get simpler, and all become GeoJSON. What has no reference system, or no form in
//     GeoJSON, stays as PostGIS writes it. A shape that was simplified says how many points it had
func convertingSQL(sql string, columns []Column, transforms bool) (converted string, before int) {
	names := make([]string, len(columns))
	flat, moved, written := make([]string, len(columns)), make([]string, len(columns)), make([]string, len(columns))
	for i, column := range columns {
		c := fmt.Sprintf("c%d", i+1)
		names[i], flat[i], moved[i], written[i] = c, c, c, c
		if column.postgis == "" {
			continue
		}
		// {st} is the schema of PostGIS with the beginning of its functions, {c} the column, and {place} the
		// same as a geometry. Operators are qualified, because the search path is that of the role. Each call has all
		// arguments, with exactly their types: see placeFunctions.
		place := c
		if column.Type == "geography" {
			place = "(" + c + "::" + pgx.Identifier{column.postgis, "geometry"}.Sanitize() + ")"
		}
		fill := func(text string) string {
			return strings.NewReplacer("{place}", place, "{st}", pgx.Identifier{column.postgis}.Sanitize()+".ST_", "{c}", c,
				"{box}", c+"::"+pgx.Identifier{column.postgis, "box3d"}.Sanitize(), "{systems}", pgx.Identifier{column.postgis, referenceSystems}.Sanitize(),
				"=", "OPERATOR(pg_catalog.=)", "<>", "OPERATOR(pg_catalog.<>)", ">", "OPERATOR(pg_catalog.>)",
				" - ", " OPERATOR(pg_catalog.-) ", " / ", " OPERATOR(pg_catalog./) ").Replace(text)
		}
		flat[i] = fill("{st}Force2D(CASE WHEN {st}HasArc({place}) THEN {st}CurveToLine({place}, 32::pg_catalog.float8, 0, 0) ELSE {place} END)")
		if transforms {
			// ST_Transform fails for a system that the table does not have.
			moved[i] = fill(`CASE WHEN {st}SRID({c}) <> ALL (ARRAY[0, 4326]) AND {st}SRID({c}) = ANY (SELECT s.srid FROM {systems} s)
	THEN {st}Transform({c}, 4326) ELSE {c} END`)
		}
		written[i] = fill(fmt.Sprintf(`CASE WHEN {c} IS NULL THEN NULL
WHEN {st}SRID({c}) <> 4326 OR {st}GeometryType({c}) = ANY (ARRAY['ST_Tin', 'ST_Triangle', 'ST_PolyhedralSurface']) THEN {c}::pg_catalog.text
WHEN {st}NPoints({c}) > %d THEN pg_catalog.concat('{"points":', {st}NPoints({c}), ',', pg_catalog.substr({st}AsGeoJSON({st}Simplify({c},
	GREATEST({st}XMax({box}) - {st}XMin({box}), {st}YMax({box}) - {st}YMin({box})) / %d, true), 6, 0), 2))
ELSE {st}AsGeoJSON({c}, 6, 0) END`, simplifiedPoints, shapeSteps))
	}
	list := func(all []string) string { return strings.Join(all, ", ") }
	named := " AS places (" + list(names) + ")"
	start := "SELECT " + list(written) + "\nFROM (SELECT " + list(moved) + " FROM (SELECT " + list(flat) + " FROM (SELECT * FROM (\n"
	// A comment at the end of the statement must not go on.
	end := "\n)" + named + " OFFSET 0)" + named + " OFFSET 0)" + named + " OFFSET 0)" + named
	return start + parameters.WithoutEnd(sql) + end, utf8.RuneCountInString(start)
}

// locate makes the position of an error one in the SQL of the person, if there was something around it.
func (r *run) locate(err error) error {
	sql := new(SQLError)
	if r.before < 0 || !errors.As(err, &sql) {
		return err
	}
	if sql.Position > 0 {
		sql.Position -= r.before
		if sql.Position < 1 || sql.Position > utf8.RuneCountInString(r.request.SQL) {
			sql.Position = 0
		}
	}
	sql.InPlaces = sql.SQLState == failedInternally
	return err
}
