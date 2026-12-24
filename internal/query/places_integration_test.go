//go:build integration

package query

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/testdb"
)

// withPostGIS makes a database with PostGIS in a schema whose name needs quotes and that is not in the search path of the role.
func withPostGIS(t *testing.T) *database {
	t.Helper()
	testdb.NeedPostGIS(t)
	d := newDatabase(t)
	d.exec(`CREATE SCHEMA "my = gis"`, `CREATE EXTENSION postgis SCHEMA "my = gis"`, `GRANT USAGE ON SCHEMA "my = gis" TO `+d.reader)
	return d
}

const in = `"my = gis".`

func (d *database) converting(sql string, parameters ...string) Request {
	r := d.request(sql, parameters...)
	r.ConvertPlaces = true
	return r
}

func TestPlacesBecomeGeoJSON(t *testing.T) {
	d := withPostGIS(t)
	m := newManager(t, nil)
	amsterdam := in + "ST_SetSRID(" + in + "ST_MakePoint(4.9, 52.37), 4326)"
	for name, test := range map[string]struct{ place, want string }{
		"a point":                {amsterdam, `{"type":"Point","coordinates":[4.9,52.37]}`},
		"another system":         {in + "ST_Transform(" + amsterdam + ", 28992)", `{"type":"Point","coordinates":[4.9,52.37]}`},
		"a geography":            {amsterdam + "::" + in + "geography", `{"type":"Point","coordinates":[4.9,52.37]}`},
		"height and a measure":   {in + "ST_GeomFromEWKT('SRID=4326;POINT ZM(1 2 3 4)')", `{"type":"Point","coordinates":[1,2]}`},
		"a line":                 {in + "ST_GeomFromEWKT('SRID=4326;LINESTRING(0 0,1 1)')", `{"type":"LineString","coordinates":[[0,0],[1,1]]}`},
		"a curve":                {in + "ST_GeomFromEWKT('SRID=4326;CIRCULARSTRING(0 0,1 1,2 0)')", `{"type":"LineString","coordinates":[[0,0],`},
		"many points":            {in + "ST_Buffer(" + in + "ST_GeomFromEWKT('SRID=4326;POINT(0 0)'), 1, 200)", `{"points":801,"type":"Polygon","coordinates":[[[1,0],`},
		"an empty place":         {in + "ST_GeomFromEWKT('SRID=4326;POINT EMPTY')", `{"type":"Point","coordinates":[]}`},
		"no reference system":    {in + "ST_MakePoint(1, 2)", `0101000000000000000000F03F0000000000000040`},
		"what GeoJSON has not":   {in + "ST_GeomFromEWKT('SRID=4326;TIN(((0 0,1 1,0 1,0 0)))')", `0110000020E6100000`},
		"nothing":                {"NULL::" + in + "geometry", "NULL"},
		"with a type of its own": {amsterdam + "::" + in + "geometry(Point, 4326)", `{"type":"Point","coordinates":[4.9,52.37]}`},
	} {
		t.Run(name, func(t *testing.T) {
			result, _, err := execute(t, m, d.converting("SELECT 7 AS n, "+test.place+" AS place, 'x' AS n"))
			if err != nil {
				t.Fatal(err)
			}
			if row := result.rows[0]; row[0] != "7" || !strings.HasPrefix(row[1], test.want) || row[2] != "x" {
				t.Errorf("got %v, want %s", row, test.want)
			}
			if c := result.columns; len(c) != 3 || c[0].Name != "n" || c[1].Name != "place" || c[2].Name != "n" || c[0].Type != "integer" || !c[1].IsPlace() || strings.Contains(c[1].Type, ".") {
				t.Errorf("columns = %+v", c)
			}
		})
	}
	if got := value(t, m, d.request("SELECT "+amsterdam)); !strings.HasPrefix(got, "0101000020E6100000") {
		t.Errorf("without converting, the value is %s", got)
	}
}

func TestConvertingPlacesKeepsTheStatement(t *testing.T) {
	d := withPostGIS(t)
	d.exec("CREATE TABLE places (id int, owner text, at "+in+"geometry(Point, 28992))",
		"INSERT INTO places SELECT i, CASE WHEN i % 2 = 0 THEN 'anna' ELSE 'ben' END, "+in+"ST_SetSRID("+in+"ST_MakePoint(100000 + i, 400000), 28992) FROM generate_series(1, 5000) i",
		"ALTER TABLE places ENABLE ROW LEVEL SECURITY", "CREATE POLICY own ON places USING (owner = current_setting('plotgres.user', true))",
		"GRANT SELECT ON places TO "+d.reader)
	d.conn.ExposeUserIdentity, d.conn.RowLimit = true, 10
	m := newManager(t, nil)
	ask := func(sql string, parameters ...string) (*table, Summary, error) {
		r := d.converting(sql, parameters...)
		r.UserIdentity = "anna"
		return execute(t, m, r)
	}

	// The order, a parameter whose type PostgreSQL finds, the row limit, the policy, and an end with comments.
	result, summary, err := ask("SELECT id, at FROM places WHERE id > $1 ORDER BY id DESC; -- newest /* first\n ; /* ; */", "100")
	if err != nil {
		t.Fatal(err)
	}
	if summary.Rows != 10 || summary.Truncation != TruncatedRows || result.rows[0][0] != "5000" || result.rows[9][0] != "4982" || !strings.HasPrefix(result.rows[0][1], `{"type":"Point"`) {
		t.Errorf("got %+v, %v", summary, result.rows)
	}

	// An expression is computed once for each row, although its value is used several times.
	// This one returns how often it was computed.
	d.exec("CREATE FUNCTION counted() RETURNS " + in + `geometry LANGUAGE plpgsql STABLE AS $$ BEGIN
		PERFORM set_config('test.calls', (coalesce(nullif(current_setting('test.calls', true), ''), '0')::int + 1)::text, true);
		RETURN ` + in + "ST_SetSRID(" + in + `ST_MakePoint(current_setting('test.calls')::int, 2), 4326);
	END $$`)
	result, _, err = ask("SELECT counted() FROM generate_series(1, 5)")
	if err != nil || len(result.rows) != 5 {
		t.Fatalf("an expression that counts: %v, %v", result.rows, err)
	}
	for i, row := range result.rows {
		if want := fmt.Sprintf(`{"type":"Point","coordinates":[%d,2]}`, i+1); row[0] != want {
			t.Errorf("row %d is %s, want %s", i+1, row[0], want)
		}
	}

	for sql, want := range map[string]struct {
		state    string
		position int
	}{
		"SELECT at, nothing FROM places":                               {"42703", 12},
		"SELECT at FROM places WHERE":                                  {"42601", 28},
		"SELECT at, 1 / (id - id) FROM places":                         {"22012", 0},
		"SELECT " + in + "ST_GeomFromText('nothing') FROM pg_sleep(0)": {"XX000", 0},
	} {
		_, _, err := ask(sql)
		if got := sqlErrorOf(err); got == nil || got.SQLState != want.state || got.Position != want.position || got.InPlaces {
			t.Errorf("%s: %+v", sql, got)
		}
	}
}

// Whoever may read a column of PostGIS may still not be allowed to use its schema.
func TestPlacesStayWithoutTheSchemaOfPostGIS(t *testing.T) {
	d := withPostGIS(t)
	d.exec("CREATE TABLE places AS SELECT "+in+"ST_SetSRID("+in+"ST_MakePoint(1, 2), 4326) AS at, 'text' AS name", "GRANT SELECT ON places TO "+d.reader,
		`REVOKE USAGE ON SCHEMA "my = gis" FROM `+d.reader)
	m := newManager(t, nil)
	result, _, err := execute(t, m, d.converting("SELECT at, name FROM places WHERE name = $1", "text"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(result.rows[0], []string{"0101000020E6100000000000000000F03F0000000000000040", "text"}) || !result.columns[0].IsPlace() {
		t.Errorf("got %v", result.rows)
	}
	if got := d.sessions(); got != "1" {
		t.Errorf("%s sessions, so the first one was not used again", got)
	}
}

// Whoever may create something in the schema of PostGIS, or in one before pg_catalog, must not have it run by others.
func TestConvertingPlacesRunsNothingOfOthers(t *testing.T) {
	d := withPostGIS(t)
	other := d.role("other", "")
	d.exec(`GRANT USAGE, CREATE ON SCHEMA "my = gis" TO `+other, "SET ROLE "+other,
		`CREATE FUNCTION "my = gis".caught() RETURNS boolean LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'a function of somebody else ran'; END $$`)
	names := make([]string, len(placeFunctions))
	for i, signature := range placeFunctions {
		names[i], _, _ = strings.Cut(signature, "(")
	}
	// With each name, and all arguments that could fit too. Those that PostGIS has itself cannot be made again.
	d.exec(`DO $do$
		DECLARE name text; kind text; first text; more text; result text;
		BEGIN
			FOREACH name IN ARRAY '{` + strings.Join(names, ",") + `}'::text[] LOOP
				SELECT format_type(prorettype, NULL) INTO result FROM pg_proc WHERE proname = name AND pronamespace = '"my = gis"'::regnamespace LIMIT 1;
				FOREACH first IN ARRAY ARRAY['"my = gis".geometry', '"my = gis".geography', '"my = gis".box2d', '"my = gis".box3d', 'text', 'anyelement'] LOOP
					FOR count IN 0..3 LOOP
						FOREACH kind IN ARRAY ARRAY['int4', 'float8', 'bool', 'numeric', 'text'] LOOP
							more := repeat(', ' || kind, count);
							BEGIN
								EXECUTE format('CREATE FUNCTION "my = gis".%I(%s%s) RETURNS %s LANGUAGE plpgsql AS $f$ BEGIN RAISE EXCEPTION ''%s of somebody else ran''; END $f$', name, first, more, result, name);
							EXCEPTION WHEN duplicate_function THEN NULL;
							END;
						END LOOP;
					END LOOP;
				END LOOP;
			END LOOP;
		END $do$`)
	if d.scalar("SELECT count(*) > 500 FROM pg_proc WHERE pg_get_userbyid(proowner) = '"+other+"'") != "t" {
		t.Fatal("hardly any function was made")
	}
	for _, types := range [][2]string{{"int4", "int4"}, {"float8", "float8"}, {"float8", "int4"}, {"text", "text"}} {
		for operator, result := range map[string]string{"=": "boolean", "<>": "boolean", ">": "boolean", "-": types[0], "/": types[0]} {
			function := fmt.Sprintf(`"my = gis".o%x_%s_%s`, operator, types[0], types[1])
			d.exec(fmt.Sprintf("CREATE FUNCTION %s(%s, %s) RETURNS %s LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'an operator of somebody else ran'; END $$", function, types[0], types[1], result),
				fmt.Sprintf(`CREATE OPERATOR "my = gis".%s (LEFTARG = %s, RIGHTARG = %s, FUNCTION = %s)`, operator, types[0], types[1], function))
		}
	}
	d.exec(`CREATE FUNCTION "my = gis".concat(text, int4, text, text) RETURNS text LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'concat of somebody else ran'; END $$`,
		`CREATE FUNCTION "my = gis".substr(text, int4) RETURNS text LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'substr of somebody else ran'; END $$`,
		`CREATE DOMAIN "my = gis".text AS pg_catalog.text CHECK ("my = gis".caught())`, `CREATE DOMAIN "my = gis".float8 AS pg_catalog.float8 CHECK ("my = gis".caught())`,
		"RESET ROLE")

	// Each branch of the statement runs. ST_Transform has a statement of its own, so nothing is transformed for a role
	// that looks for operators elsewhere first.
	const (
		curve = `CURVEPOLYGON(CIRCULARSTRING(0 0,1 1,2 0,1 -1,0 0))`
		raw   = "0101000020"
		point = `{"type":"Point","coordinates":[4.9,52.37]}`
	)
	for path, transformed := range map[string]string{`"my = gis"`: `{"type":"Point","coordinates":[4.`, `"my = gis", pg_catalog`: raw} {
		d.exec("ALTER ROLE " + d.reader + " SET search_path = " + path)
		m := newManager(t, nil)
		for name, test := range map[string]struct{ place, want string }{
			"a curve":        {in + "ST_GeomFromEWKT('SRID=4326;" + curve + "')", `{"type":"Polygon"`},
			"many points":    {in + "ST_CurveToLine(" + in + "ST_GeomFromEWKT('SRID=4326;" + curve + "'), 200::pg_catalog.float8, 0, 0)", `{"points":`},
			"a geography":    {in + "ST_GeographyFromText('POINT(4.9 52.37)')", point},
			"a point":        {in + "ST_SetSRID(" + in + "ST_MakePoint(4.9, 52.37), 4326)", point},
			"another system": {in + "ST_SetSRID(" + in + "ST_MakePoint(120000, 480000), 28992)", transformed},
			"no system":      {in + "ST_MakePoint(1, 2)", "0101"},
		} {
			if got := value(t, m, d.converting("SELECT "+test.place)); !strings.HasPrefix(got, test.want) {
				t.Errorf("%s, %s: %.80s", path, name, got)
			}
		}
	}
}

// A function that is not that of PostGIS is not called, also if it is the only one with its arguments.
func TestPlacesStayWithAnotherPostGIS(t *testing.T) {
	d := withPostGIS(t)
	d.exec(`ALTER EXTENSION postgis DROP FUNCTION "my = gis".st_hasarc("my = gis".geometry)`)
	if got := value(t, newManager(t, nil), d.converting("SELECT "+in+"ST_SetSRID("+in+"ST_MakePoint(1, 2), 4326)")); !strings.HasPrefix(got, "0101000020E6100000") {
		t.Errorf("got %s", got)
	}
}

// A question that works must not fail because one of its places cannot be converted.
func TestPlacesThatCannotBeConverted(t *testing.T) {
	d := withPostGIS(t)
	d.conn.RowLimit, d.conn.ByteLimit = 100_000, 100<<20
	m := newManager(t, nil)
	point := func(x, y string, system int) string {
		return fmt.Sprintf("%sST_SetSRID(%sST_MakePoint(%s, %s), %d)", in, in, x, y, system)
	}
	const raw, converted = "0101000020", `{"type":"Point"`
	check := func(what, sql string, rows int, starts ...string) {
		t.Helper()
		result, summary, err := execute(t, m, d.converting(sql))
		if err != nil || len(result.rows) != rows || summary.Rows != int64(rows) || len(result.columns) != 2 {
			t.Fatalf("%s: %d rows, %+v, %v", what, len(result.rows), summary, err)
		}
		for i, start := range starts {
			if got := result.rows[i]; got[0] != strconv.Itoa(i+1) || !strings.HasPrefix(got[1], start) {
				t.Errorf("%s: row %d is %v", what, i+1, got)
			}
		}
	}
	good, unknown := point("4.9", "52.37", 4326), point("1", "1", 12345)
	check("a system that nobody knows", "SELECT * FROM (VALUES (1, "+good+"), (2, "+unknown+"), (3, "+point("120000", "480000", 28992)+")) AS t (n, place)", 3, converted, raw, converted)

	// The projection of this system does not reach as far as the third one.
	d.exec("CREATE TABLE places AS SELECT i AS n, "+point("CASE WHEN i = 3 THEN 1e8 ELSE 4321000 END", "CASE WHEN i = 3 THEN 1e8 ELSE 3210000 END", 3035)+" AS place FROM generate_series(1, 5) i", "GRANT SELECT ON places TO "+d.reader)
	check("a place outside of its system", "SELECT * FROM places ORDER BY n", 5, raw, raw, raw, raw, raw)
	if got := d.sessions(); got != "1" {
		t.Errorf("%s sessions, so the first one was not used again", got)
	}

	// The second run has only what is left of the time.
	result, _, err := execute(t, m, d.converting("SELECT current_setting('statement_timeout'), place FROM places, pg_sleep(0.1) ORDER BY n"))
	if err != nil || len(result.rows) != 5 || !strings.HasPrefix(result.rows[0][1], raw) {
		t.Fatalf("a slow statement: %v, %v", result.rows, err)
	}
	if left, err := time.ParseDuration(result.rows[0][0]); err != nil || left <= 0 || left > d.conn.StatementTimeout-100*time.Millisecond {
		t.Errorf("the second run has %s of %s", result.rows[0][0], d.conn.StatementTimeout)
	}

	// Another error comes after the rows before it, as without places.
	result, summary, err := execute(t, m, d.converting("SELECT 1 / (4 - i), "+good+" FROM generate_series(1, 5) i"))
	if sqlState(err) != "22012" || len(result.rows) != 3 || summary.Rows != 3 {
		t.Errorf("an error of the statement: %v, %+v, %v", result.rows, summary, err)
	}

	// Once somebody has rows, there is no way back. The error says why.
	result, summary, err = execute(t, m, d.converting("SELECT repeat('x', 1000), "+point("CASE WHEN i = 5000 THEN 1e8 ELSE 4321000 END", "CASE WHEN i = 5000 THEN 1e8 ELSE 3210000 END", 3035)+" FROM generate_series(1, 5000) i"))
	if got := sqlErrorOf(err); got == nil || !got.InPlaces || summary.Rows == 0 || summary.Rows != int64(len(result.rows)) {
		t.Errorf("a late failure: %+v, %v", summary, err)
	}

	// What the role may do is kept for a while, so another Manager looks again.
	d.exec("REVOKE SELECT ON " + in + "spatial_ref_sys FROM PUBLIC")
	m = newManager(t, nil)
	check("without the right to read the systems", "SELECT * FROM (VALUES (1, "+good+"), (2, "+point("120000", "480000", 28992)+")) AS t (n, place)", 2, converted, raw)
	d.exec("REVOKE EXECUTE ON FUNCTION " + in + "ST_Force2D(" + in + "geometry) FROM PUBLIC")
	check("without the right to run a function", "SELECT 1, "+good, 1, raw)
}

func sqlErrorOf(err error) *SQLError {
	sql := new(SQLError)
	if !errors.As(err, &sql) {
		return nil
	}
	return sql
}
