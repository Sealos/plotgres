//go:build integration

package query

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func TestTypesKeepTheirValue(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.exec("CREATE TYPE mood AS ENUM ('sad', 'so happy')", "CREATE DOMAIN score AS numeric CHECK (VALUE > 0)",
		"CREATE TYPE pair AS (a integer, b text)")
	// The role's settings must not change results.
	d.exec("ALTER ROLE "+d.reader+" SET DateStyle = 'German'", "ALTER ROLE "+d.reader+" SET IntervalStyle = 'iso_8601'",
		"ALTER ROLE "+d.reader+" SET bytea_output = 'escape'", "ALTER ROLE "+d.reader+" SET extra_float_digits = -5",
		"ALTER ROLE "+d.reader+" SET TimeZone = 'Asia/Tokyo'", "ALTER ROLE "+d.reader+" SET default_transaction_isolation = 'serializable'",
		"ALTER ROLE "+d.reader+" SET client_encoding = 'LATIN1'")
	m := newManager(t, nil)
	for _, test := range []struct{ sql, want, typeName string }{
		{"9223372036854775807::int8", "9223372036854775807", "bigint"},
		{"(-9223372036854775808)::int8", "-9223372036854775808", "bigint"},
		{"(-32768)::int2", "-32768", "smallint"},
		{"1::int4", "1", "integer"},
		{"123456789012345678901234567890.123456789012345678901234567890", "123456789012345678901234567890.123456789012345678901234567890", "numeric"},
		{"1.10::numeric(10,2)", "1.10", "numeric"},
		{"'NaN'::numeric", "NaN", "numeric"},
		{"'-Infinity'::numeric", "-Infinity", "numeric"},
		{"0.1::float8 + 0.2::float8", "0.30000000000000004", "double precision"},
		{"'NaN'::float8", "NaN", "double precision"},
		{"'Infinity'::float8", "Infinity", "double precision"},
		{"1.1::float4", "1.1", "real"},
		{"1e308::float8", "1e+308", "double precision"},
		{"true", "t", "boolean"},
		{"'é 🐘'::text", "é 🐘", "text"},
		{"''::text", "", "text"},
		{"'ab'::char(4)", "ab  ", "character"},
		{"'ab'::varchar(4)", "ab", "character varying"},
		{"date '2024-02-29'", "2024-02-29", "date"},
		{"'infinity'::date", "infinity", "date"},
		{"'0044-03-15 BC'::date", "0044-03-15 BC", "date"},
		{"'2024-01-02 03:04:05.123456'::timestamp", "2024-01-02 03:04:05.123456", "timestamp without time zone"},
		{"'2024-01-02 03:04:05.123456+02'::timestamptz", "2024-01-02 01:04:05.123456+00", "timestamp with time zone"},
		{"'-infinity'::timestamptz", "-infinity", "timestamp with time zone"},
		{"'03:04:05'::time", "03:04:05", "time without time zone"},
		{"'1 mon 2 days 03:04:05'::interval", "1 mon 2 days 03:04:05", "interval"},
		{"ARRAY[1, NULL, 3]", "{1,NULL,3}", "integer[]"},
		{"ARRAY['a b', 'NULL', '\"', NULL]", `{"a b","NULL","\"",NULL}`, "text[]"},
		{"'{{1,2},{3,4}}'::int8[]", "{{1,2},{3,4}}", "bigint[]"},
		{"int4range(1, 5)", "[1,5)", "int4range"},
		{"'empty'::numrange", "empty", "numrange"},
		{"tstzrange('2024-01-01+00', NULL)", `["2024-01-01 00:00:00+00",)`, "tstzrange"},
		{"'{[1,3),[5,7)}'::int4multirange", "{[1,3),[5,7)}", "int4multirange"},
		{`'{"b": 12345678901234567890.10, "a": null}'::jsonb`, `{"a": null, "b": 12345678901234567890.10}`, "jsonb"},
		{`'{"b":1,  "b":2}'::json`, `{"b":1,  "b":2}`, "json"},
		{"'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11'::uuid", "a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11", "uuid"},
		{`'\x00ff41'::bytea`, `\x00ff41`, "bytea"},
		{"'192.168.0.1/24'::inet", "192.168.0.1/24", "inet"},
		{"B'101'", "101", "bit"},
		{"point(1.5, 2)", "(1.5,2)", "point"},
		{"'so happy'::mood", "so happy", "mood"},
		{"ARRAY['sad']::mood[]", "{sad}", "mood[]"},
		{"5::score", "5", "numeric"},
		{"ROW(1, 'x y')::pair", `(1,"x y")`, "pair"},
		{"ROW(1, NULL)", "(1,)", "record"},
		{"NULL", "NULL", "text"},
		{"NULL::int8", "NULL", "bigint"},
	} {
		result, summary, err := execute(t, m, d.request("SELECT "+test.sql))
		if err != nil {
			t.Errorf("%s: %v", test.sql, err)
			continue
		}
		if got := result.rows[0][0]; got != test.want {
			t.Errorf("%s = %q, want %q", test.sql, got, test.want)
		}
		if got := result.columns[0]; got.Type != test.typeName || got.TypeOID == 0 {
			t.Errorf("%s has type %q, want %q", test.sql, got.Type, test.typeName)
		}
		if summary.Rows != 1 || summary.Truncation != Complete {
			t.Errorf("%s: summary %+v", test.sql, summary)
		}
	}

	tokyo := d.request("SELECT '2024-01-02 00:00+00'::timestamptz")
	tokyo.Connection.TimeZone = "Asia/Tokyo"
	if got := value(t, m, tokyo); got != "2024-01-02 09:00:00+09" {
		t.Errorf("in Tokyo: %s", got)
	}
	tokyo.ID, tokyo.Connection.TimeZone = "invalid", "Mars/Olympus"
	if _, _, err := execute(t, m, tokyo); err == nil {
		t.Error("an invalid time zone is accepted")
	}
}

func TestResultShapes(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	for name, test := range map[string]struct {
		sql     string
		columns []string
		rows    [][]string
	}{
		"duplicate names": {`SELECT 1 AS a, 2 AS a, 3 AS "A b"`, []string{"a", "a", "A b"}, [][]string{{"1", "2", "3"}}},
		"no columns":      {"SELECT FROM generate_series(1, 2)", []string{}, [][]string{{}, {}}},
		"no rows":         {"SELECT 1 AS a WHERE false", []string{"a"}, nil},
		"no result":       {"SET LOCAL work_mem = '1MB'", []string{}, nil},
		"empty statement": {"-- nothing", []string{}, nil},
		"nulls":           {"SELECT NULL AS a, '' AS b", []string{"a", "b"}, [][]string{{"NULL", ""}}},
		"show":            {"SHOW transaction_read_only", []string{"transaction_read_only"}, [][]string{{"on"}}},
		"explain":         {"EXPLAIN (COSTS OFF) SELECT 1", []string{"QUERY PLAN"}, [][]string{{"Result"}}},
	} {
		t.Run(name, func(t *testing.T) {
			result, _, err := execute(t, m, d.request(test.sql))
			if err != nil {
				t.Fatal(err)
			}
			names := []string{}
			for _, column := range result.columns {
				names = append(names, column.Name)
			}
			if result.calls != 1 || !reflect.DeepEqual(names, test.columns) || !reflect.DeepEqual(result.rows, test.rows) {
				t.Errorf("columns %q (%d calls), rows %q", names, result.calls, result.rows)
			}
		})
	}
}

func TestParametersAreBound(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	for _, test := range []struct {
		sql        string
		parameters []string
		want       string
	}{
		{"SELECT $1", []string{"'; DROP TABLE x; --"}, "'; DROP TABLE x; --"},
		{"SELECT count(*) FROM (VALUES ('a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11'::uuid)) v (id) WHERE id = $1", []string{"A0EEBC99-9C0B-4EF8-BB6D-6BB9BD380A11"}, "1"},
		{"SELECT pg_typeof($1 + 1::int8)", []string{"1"}, "bigint"},
		{"SELECT $1::int8 + $2", []string{"9223372036854775800", "7"}, "9223372036854775807"},
		{"SELECT cardinality($1::text[])", []string{`{a,"b,c",NULL}`}, "3"},
	} {
		if got := value(t, m, d.request(test.sql, test.parameters...)); got != test.want {
			t.Errorf("%s = %q, want %q", test.sql, got, test.want)
		}
	}

	null := d.request("SELECT $1::int8 IS NULL")
	null.Parameters = []*string{nil}
	if got := value(t, m, null); got != "t" {
		t.Errorf("NULL parameter: %s", got)
	}

	for name, test := range map[string]struct{ request, state string }{
		"wrong type": {"SELECT $1::int8", "22P02"},
		"too few":    {"SELECT $1::int8 + $2::int8", "08P01"},
	} {
		if _, _, err := execute(t, m, d.request(test.request, "x")); sqlState(err) != test.state {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, r := range map[string]Request{
		"null in SQL":       d.request("SELECT 1\x00\x00\x01\x00\x00\x00\x17"),
		"null in parameter": d.request("SELECT $1", "a\x00b"),
		"invalid UTF-8":     d.request("SELECT '\xff'"),
	} {
		if _, _, err := execute(t, m, r); sqlState(err) != "22021" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	for name, test := range map[string]struct {
		sql        string
		rows       int64
		bytes      int64
		want       int64
		truncation Truncation
	}{
		"below":                {"SELECT i FROM generate_series(1, 9) i", 10, 1000, 9, Complete},
		"exactly the rows":     {"SELECT i FROM generate_series(1, 10) i", 10, 1000, 10, Complete},
		"one row more":         {"SELECT i FROM generate_series(1, 11) i", 10, 1000, 10, TruncatedRows},
		"far more rows":        {"SELECT generate_series(1, 100000000)", 10, 1000, 10, TruncatedRows},
		"exactly the bytes":    {"SELECT 'abcdef' FROM generate_series(1, 10) i", 100, 170, 10, Complete},
		"one byte more":        {"SELECT 'abcdef' FROM generate_series(1, 10) i", 100, 169, 9, TruncatedBytes},
		"nulls have a size":    {"SELECT NULL, NULL FROM generate_series(1, 100) i", 1000, 150, 10, TruncatedBytes},
		"rows have a size":     {"SELECT FROM generate_series(1, 100)", 1000, 70, 10, TruncatedBytes},
		"large value":          {"SELECT repeat('x', 200) FROM generate_series(1, 2)", 10, 100, 0, TruncatedLargeRow},
		"huge value":           {"SELECT repeat('x', 200000000)", 10, 1000, 0, TruncatedLargeRow},
		"huge, then small":     {"SELECT repeat('x', CASE i WHEN 3 THEN 200000000 ELSE 1 END) FROM generate_series(1, 5) i", 10, 1000, 2, TruncatedLargeRow},
		"above the fixed size": {"SELECT repeat('x', 5000000)", 10, 1 << 40, 0, TruncatedLargeRow},
		"below the fixed size": {"SELECT repeat('x', 4000000)", 10, 1 << 40, 1, Complete},
	} {
		t.Run(name, func(t *testing.T) {
			r := d.request(test.sql)
			r.Connection.RowLimit, r.Connection.ByteLimit = test.rows, test.bytes
			result, summary, err := execute(t, m, r)
			if err != nil {
				t.Fatal(err)
			}
			if summary.Rows != test.want || summary.Truncation != test.truncation || int64(len(result.rows)) != test.want || result.calls != 1 {
				t.Errorf("%+v with %d rows and %d calls of Columns", summary, len(result.rows), result.calls)
			}
			if summary.Bytes > test.bytes {
				t.Errorf("%d bytes delivered", summary.Bytes)
			}
			if got := value(t, m, d.request("SELECT 1")); got != "1" {
				t.Errorf("the next query gives %q", got)
			}
		})
	}
	d.awaitNoneActive()
}

func TestSQLErrorsKeepTheirFields(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.exec("CREATE TABLE visits (id integer)", "GRANT SELECT ON visits TO "+d.reader)
	m := newManager(t, nil)

	var got *SQLError
	_, _, err := execute(t, m, d.request("SELECT 'é', ids FROM visits"))
	if !errors.As(err, &got) || got.SQLState != "42703" || got.Position != 13 || !strings.Contains(got.Hint, "visits.id") {
		t.Errorf("unknown column: %#v", err)
	}
	_, _, err = execute(t, m, d.request("DO $$ BEGIN RAISE 'message' USING DETAIL = 'detail', HINT = 'hint', ERRCODE = 'P1234'; END $$"))
	if !errors.As(err, &got) || *got != (SQLError{SQLState: "P1234", Message: "message", Detail: "detail", Hint: "hint"}) {
		t.Errorf("raised error: %#v", err)
	}

	result, summary, err := execute(t, m, d.request("SELECT 1 / (3 - i) FROM generate_series(1, 5) i"))
	if sqlState(err) != "22012" || summary.Rows != 2 || len(result.rows) != 2 {
		t.Errorf("error after rows: %+v, %v", summary, err)
	}
	result, _, err = execute(t, m, d.request("SELECT 1 / 0"))
	if sqlState(err) != "22012" || result.calls != 0 {
		t.Errorf("error before rows: %d calls of Columns, %v", result.calls, err)
	}
	if got := value(t, m, d.request("SELECT 1")); got != "1" || d.sessions() != "1" {
		t.Errorf("after errors: %q with %s sessions", got, d.sessions())
	}
}

// A row that is too long only shortens the result. Anything else that is too long
// must not look like success.
func TestLongMessagesAreNotRows(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	for name, test := range map[string]struct{ sql, state string }{
		"error":            {"SELECT repeat('x', 2000000)::integer", "22P02"},
		"raised":           {"DO $$ BEGIN RAISE EXCEPTION '%', repeat('x', 2000000); END $$", "P0001"},
		"notice":           {"DO $$ BEGIN RAISE NOTICE '%', repeat('x', 2000000); END $$", ""},
		"error after rows": {"SELECT CASE i WHEN 3 THEN repeat('x', 2000000)::integer ELSE i END FROM generate_series(1, 5) i", "22P02"},
	} {
		_, summary, err := execute(t, m, d.request(test.sql))
		if sql := new(SQLError); !errors.As(err, &sql) || sql.SQLState != test.state || summary.Truncation != Complete {
			t.Errorf("%s: %+v, %v", name, summary, err)
		}
	}
	if got := value(t, m, d.request("SELECT 1")); got != "1" {
		t.Errorf("the next query gives %q", got)
	}
}

func TestRenamedTypeGetsItsNewName(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.exec("CREATE TYPE mood AS ENUM ('sad')", "CREATE TABLE days (mood mood)", "GRANT SELECT ON days TO "+d.reader)
	m := newManager(t, nil)
	name := func() string {
		result, _, err := execute(t, m, d.request("SELECT mood FROM days"))
		if err != nil {
			t.Fatal(err)
		}
		return result.columns[0].Type
	}
	if m.pools.typeLifetime > time.Minute {
		t.Errorf("names are kept for %s", m.pools.typeLifetime)
	}
	m.pools.typeLifetime = 200 * time.Millisecond
	if got := name(); got != "mood" {
		t.Error(got)
	}
	d.exec("ALTER TYPE mood RENAME TO feeling")
	time.Sleep(250 * time.Millisecond)
	if got := name(); got != "feeling" {
		t.Errorf("the type is still called %s", got)
	}
}

type counter struct{ rows, bytes int64 }

func (*counter) Columns(context.Context, []Column) error { return nil }
func (c *counter) Row(_ context.Context, values [][]byte) error {
	c.rows++
	for _, value := range values {
		c.bytes += int64(len(value))
	}
	return nil
}

// Not parallel, because it measures the heap of the process.
func TestMemoryDoesNotGrowWithTheResult(t *testing.T) {
	d := newDatabase(t)
	m := newManager(t, nil)
	for name, sql := range map[string]string{
		"1M rows": "SELECT i, i::numeric / 7, md5(i::text), now(), jsonb_build_object('i', i) FROM generate_series(1, 1000000) i",
		"wide":    "SELECT " + strings.Repeat("repeat('x', 1000), ", 1599) + "i FROM generate_series(1, 500) i",
		"huge":    "SELECT repeat('x', 400000000)",
		"large":   "SELECT repeat('x', 3000000 + i) FROM generate_series(1, 200) i",
	} {
		t.Run(name, func(t *testing.T) {
			runtime.GC()
			var before runtime.MemStats
			runtime.ReadMemStats(&before)
			var peak atomic.Uint64
			ctx, stop := context.WithCancel(t.Context())
			sampled := make(chan struct{})
			go func() {
				defer close(sampled)
				for ctx.Err() == nil {
					var now runtime.MemStats
					runtime.ReadMemStats(&now)
					peak.Store(max(peak.Load(), now.HeapInuse))
					time.Sleep(2 * time.Millisecond)
				}
			}()

			r := d.request(sql)
			r.Connection.RowLimit, r.Connection.ByteLimit, r.Connection.StatementTimeout = 1<<40, 1<<40, time.Minute
			received := new(counter)
			summary, err := m.Execute(t.Context(), r, received)
			stop()
			<-sampled
			if err != nil || (summary.Truncation != Complete) != (name == "huge") || summary.Rows != received.rows {
				t.Fatalf("%+v, %v", summary, err)
			}
			growth := (int64(peak.Load()) - int64(before.HeapInuse)) >> 20
			t.Logf("%d rows, %d MiB, %s: heap grew by at most %d MiB", received.rows, received.bytes>>20, summary.Duration.Round(time.Millisecond), growth)
			if growth > 64 {
				t.Errorf("the heap grew by %d MiB", growth)
			}
		})
	}
}

func TestErrorTextsAreShortened(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.conn.ByteLimit = 10 << 20
	m := newManager(t, nil)
	const sql = "DO $$ BEGIN RAISE '%', repeat('é', 500000) USING DETAIL = repeat('é', 500000), HINT = 'x' || repeat('é', 500000); END $$"
	_, _, err := execute(t, m, d.request(sql))
	got := new(SQLError)
	if !errors.As(err, &got) || got.SQLState != "P0001" {
		t.Fatalf("error = %v", err)
	}
	for _, text := range []string{got.Message, got.Detail, got.Hint} {
		if len(text) > maxErrorText+len("…") || len(text) < maxErrorText || !utf8.ValidString(text) || !strings.HasSuffix(text, "é…") {
			t.Errorf("%d bytes that end with %q", len(text), text[len(text)-10:])
		}
	}
}

// The clock is that of the data server, once the query has its place.
func TestTheClockOfTheServer(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	first := d.request("SELECT pg_sleep(20)")
	running := make(chan struct{})
	go func() {
		defer close(running)
		_, _, _ = execute(t, m, first)
	}()
	d.awaitActive(first.ID)

	var (
		began []time.Time
		calls int
		got   = &table{}
	)
	second := d.request("SELECT now(), clock_timestamp()")
	second.Connection.TimeZone = "Pacific/Kiritimati"
	second.Began = func(now time.Time) { began, calls = append(began, now), got.calls }
	done := make(chan error)
	go func() {
		_, err := m.Execute(t.Context(), second, got)
		done <- err
	}()
	awaitWaiting(t, m, 1)
	arrived := d.scalar("SELECT clock_timestamp()") // A row that comes while the query waits.
	m.Cancel(first.ID)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	<-running
	if len(began) != 1 || calls != 0 {
		t.Fatalf("the clock came %d times, after %d calls of Columns", len(began), calls)
	}
	text := began[0].Format("2006-01-02 15:04:05.999999-07")
	if _, offset := began[0].Zone(); offset != 14*3600 {
		t.Errorf("the clock shows %s", text)
	}
	if d.scalar(fmt.Sprintf("SELECT timestamptz '%s' < timestamptz '%s' AND timestamptz '%[2]s' BETWEEN '%s' AND '%s'", arrived, text, got.rows[0][0], got.rows[0][1])) != "t" {
		t.Errorf("a row arrived at %s, and the query began at %s: %v", arrived, text, got.rows)
	}
}
