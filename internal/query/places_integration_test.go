//go:build integration

package query

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// withPostGIS makes a database with PostGIS in a schema whose name needs quotes and that is not in the search path of the role.
func withPostGIS(t *testing.T) *database {
	t.Helper()
	d := newDatabase(t)
	if d.scalar("SELECT EXISTS (SELECT FROM pg_available_extensions WHERE name = 'postgis')") != "t" {
		t.Skip("this PostgreSQL has no PostGIS")
	}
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
		"GRANT SELECT ON places TO "+d.reader,
		"CREATE SEQUENCE calls", "GRANT USAGE ON calls TO "+d.reader)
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
	d.exec("CREATE FUNCTION counted() RETURNS " + in + "geometry LANGUAGE sql STABLE AS $$ SELECT " + in + "ST_SetSRID(" + in + "ST_MakePoint(1, 2), 4326) FROM pg_sleep(0.05) $$")
	d.conn.StatementTimeout = 1_500_000_000
	if _, _, err := ask("SELECT counted() FROM generate_series(1, 20)"); err != nil {
		t.Errorf("a slow expression: %v", err)
	}

	for sql, want := range map[string]struct {
		state    string
		position int
	}{
		"SELECT at, nothing FROM places":                                   {"42703", 12},
		"SELECT at FROM places WHERE":                                      {"42601", 28},
		"SELECT at, 1 / (id - id) FROM places":                             {"22012", 0},
		"SELECT " + in + "ST_SetSRID(" + in + "ST_MakePoint(1, 1), 12345)": {"XX000", 0},
	} {
		_, _, err := ask(sql)
		if got := sqlErrorOf(err); got == nil || got.SQLState != want.state || got.Position != want.position || got.InPlaces != (want.state == "XX000") {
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

func sqlErrorOf(err error) *SQLError {
	sql := new(SQLError)
	if !errors.As(err, &sql) {
		return nil
	}
	return sql
}
