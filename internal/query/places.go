package query

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/parameters"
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
)

// IsPlace reports whether a column has places of PostGIS. ConvertPlaces makes them GeoJSON.
func (c Column) IsPlace() bool {
	return c.postgis != "" || c.Type == "geometry" || c.Type == "geography"
}

// convertPlaces prepares a statement around that of the request, which makes GeoJSON of its values of PostGIS.
//
// PostgreSQL has accepted and described the statement of the person before, by itself. So its errors, the names of its
// columns and the types of its parameters are not changed by what is around it. If PostgreSQL does not
// accept the one around it, for example because the role may not use the schema of PostGIS, the statement
// runs as it is, and the values stay those of PostGIS.
func (r *run) convertPlaces(ctx context.Context, columns []Column, original *pgconn.StatementDescription) (*pgconn.StatementDescription, error) {
	if !slices.ContainsFunc(columns, func(c Column) bool { return c.postgis != "" }) {
		return original, nil
	}
	ctx, cancel := context.WithTimeoutCause(ctx, setupTimeout, errDeadline)
	defer cancel()
	sql, before := convertingSQL(r.request.SQL, columns)
	description, err := r.conn.prepareInSavepoint(ctx, sql, original.ParamOIDs)
	if err == nil {
		r.before = before
		return description, r.conn.setupResult(ctx, nil)
	}
	if server := new(pgconn.PgError); !errors.As(err, &server) || server.Code == queryCanceled || r.conn.pg.IsClosed() {
		return nil, r.conn.setupResult(ctx, &setupError{err})
	}
	if err := r.conn.pg.Exec(ctx, "ROLLBACK TO SAVEPOINT plotgres_places").Close(); err != nil {
		return nil, r.conn.setupResult(ctx, &setupError{err})
	}
	description, err = r.conn.pg.Prepare(ctx, "", r.request.SQL, nil)
	return description, r.conn.setupResult(ctx, err)
}

// prepareInSavepoint keeps the transaction usable if the statement is refused.
func (c *conn) prepareInSavepoint(ctx context.Context, sql string, types []uint32) (*pgconn.StatementDescription, error) {
	if err := c.pg.Exec(ctx, "SAVEPOINT plotgres_places").Close(); err != nil {
		return nil, err
	}
	return c.pg.Prepare(ctx, "", sql, types)
}

// convertingSQL returns the statement, and how many characters are before that of the person.
//
// Each step is a subquery with OFFSET 0, which PostgreSQL does not merge with the next one. Otherwise it would compute an
// expression of the person once for each place where the steps name its column. The order of the rows stays, and rows are
// still read only as far as somebody asks for them. The steps:
//
//  1. curves become lines, and a third dimension goes
//  2. coordinates become longitude and latitude, if PostGIS knows what they are now
//  3. shapes with many points get simpler, and all become GeoJSON. What has no reference system, or no form in
//     GeoJSON, stays as PostGIS writes it. A shape that was simplified says how many points it had
func convertingSQL(sql string, columns []Column) (converted string, before int) {
	names := make([]string, len(columns))
	flat, moved, written := make([]string, len(columns)), make([]string, len(columns)), make([]string, len(columns))
	for i, column := range columns {
		c := fmt.Sprintf("c%d", i+1)
		names[i], flat[i], moved[i], written[i] = c, c, c, c
		if column.postgis == "" {
			continue
		}
		// {st} is the schema of PostGIS with the beginning of its functions, {c} the column, and {place} the
		// same as a geometry. Operators are
		// qualified, because the search path is that of the role.
		place := c
		if column.Type == "geography" {
			place = "(" + c + "::" + pgx.Identifier{column.postgis, "geometry"}.Sanitize() + ")"
		}
		fill := func(text string) string {
			return strings.NewReplacer("{place}", place, "{st}", pgx.Identifier{column.postgis}.Sanitize()+".ST_", "{c}", c,
				"=", "OPERATOR(pg_catalog.=)", "<>", "OPERATOR(pg_catalog.<>)", ">", "OPERATOR(pg_catalog.>)",
				" - ", " OPERATOR(pg_catalog.-) ", " / ", " OPERATOR(pg_catalog./) ").Replace(text)
		}
		flat[i] = fill("{st}Force2D(CASE WHEN {st}HasArc({place}) THEN {st}CurveToLine({place}) ELSE {place} END)")
		moved[i] = fill("CASE WHEN {st}SRID({c}) = ANY (ARRAY[0, 4326]) THEN {c} ELSE {st}Transform({c}, 4326) END")
		written[i] = fill(fmt.Sprintf(`CASE WHEN {c} IS NULL THEN NULL
WHEN {st}SRID({c}) <> 4326 OR {st}GeometryType({c}) = ANY (ARRAY['ST_Tin', 'ST_Triangle', 'ST_PolyhedralSurface']) THEN {c}::pg_catalog.text
WHEN {st}NPoints({c}) > %d THEN pg_catalog.concat('{"points":', {st}NPoints({c}), ',', pg_catalog.substr({st}AsGeoJSON({st}Simplify({c},
	GREATEST({st}XMax({c}) - {st}XMin({c}), {st}YMax({c}) - {st}YMin({c})) / %d, true), 6), 2))
ELSE {st}AsGeoJSON({c}, 6) END`, simplifiedPoints, shapeSteps))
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
