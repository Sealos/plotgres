//go:build integration

package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/testdb"
)

func connect(t *testing.T, databaseURL string, settings ...string) *pgx.Conn {
	t.Helper()
	cfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(settings); i += 2 {
		cfg.RuntimeParams[settings[i]] = settings[i+1]
	}
	conn, err := pgx.ConnectConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

// database creates a database with the given contents. The connection belongs to a
// superuser.
func database(t *testing.T, sql string) (conn *pgx.Conn, databaseURL string) {
	t.Helper()
	databaseURL = testdb.New(t)
	conn = connect(t, databaseURL)
	exec(t, conn, sql)
	return conn, databaseURL
}

// role creates a role that can do nothing yet.
func role(t *testing.T, admin *pgx.Conn) string {
	t.Helper()
	var name string
	err := admin.QueryRow(t.Context(), "SELECT 'plotgres_role_' || replace(gen_random_uuid()::text, '-', '')").Scan(&name)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, admin, "CREATE ROLE "+name)
	// Runs before the connection closes and the database is dropped.
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP OWNED BY "+name+"; DROP ROLE "+name); err != nil {
			t.Error(err)
		}
	})
	return name
}

func exec(t *testing.T, conn *pgx.Conn, sql string) {
	t.Helper()
	// The simple protocol accepts several statements.
	if _, err := conn.PgConn().Exec(t.Context(), sql).ReadAll(); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func version(t *testing.T, conn *pgx.Conn) int {
	t.Helper()
	var version int
	if err := conn.QueryRow(t.Context(), "SELECT current_setting('server_version_num')::integer / 10000").Scan(&version); err != nil {
		t.Fatal(err)
	}
	return version
}

func mustLoad(t *testing.T, conn *pgx.Conn) *Catalog {
	t.Helper()
	c, err := Load(t.Context(), conn.PgConn())
	if err != nil {
		t.Fatal(err)
	}
	if c.Truncated {
		t.Error("the catalog is truncated")
	}
	return c
}

func find(t *testing.T, c *Catalog, schema, table string) Table {
	t.Helper()
	for _, s := range c.Schemas {
		for _, candidate := range s.Tables {
			if s.Name == schema && candidate.Name == table {
				return candidate
			}
		}
	}
	t.Fatalf("%s.%s is missing from %v", schema, table, tableNames(c))
	return Table{}
}

func tableNames(c *Catalog) []string {
	names := []string{}
	for _, s := range c.Schemas {
		for _, table := range s.Tables {
			names = append(names, s.Name+"."+table.Name)
		}
	}
	return names
}

func columnList(table Table) []string {
	names := []string{}
	for _, c := range table.Columns {
		names = append(names, c.Name)
	}
	return names
}

func equal(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %#v, want %#v", what, got, want)
	}
}

func TestObjectKinds(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE EXTENSION postgres_fdw;
		CREATE EXTENSION pg_stat_statements; -- Its views are in public.
		CREATE SERVER elsewhere FOREIGN DATA WRAPPER postgres_fdw;
		CREATE SCHEMA unused; COMMENT ON SCHEMA unused IS 'nothing here';
		CREATE TABLE plain (id integer);
		COMMENT ON TABLE plain IS 'a table';
		COMMENT ON COLUMN plain.id IS 'a column';
		CREATE TABLE no_columns ();
		CREATE TEMPORARY TABLE temporary (id integer);
		CREATE SEQUENCE sequence;
		CREATE TYPE composite AS (id integer);
		CREATE VIEW a_view AS SELECT id FROM plain;
		CREATE MATERIALIZED VIEW a_materialized_view AS SELECT id FROM plain;
		CREATE FOREIGN TABLE a_foreign_table (id integer) SERVER elsewhere;
		CREATE TABLE partitioned (id integer, region text) PARTITION BY LIST (region);
		CREATE TABLE partition_a PARTITION OF partitioned FOR VALUES IN ('a') PARTITION BY RANGE (id);
		CREATE TABLE partition_a_1 PARTITION OF partition_a FOR VALUES FROM (0) TO (10);
		CREATE TABLE inherited () INHERITS (plain);
		CREATE SCHEMA plotgres; CREATE TABLE plotgres.users (id integer);
		CREATE SCHEMA "My ""BI"" data"; CREATE TABLE "My ""BI"" data".users (id integer);
		CREATE TABLE "My ""BI"" data".schema_migrations (checksum bytea); CREATE TABLE "My ""BI"" data".instance_settings (setup_token_hash bytea);`)
	c := mustLoad(t, conn)

	kinds := map[string]Kind{}
	for _, s := range c.Schemas {
		for _, table := range s.Tables {
			kinds[s.Name+"."+table.Name] = table.Kind
		}
	}
	equal(t, "kinds", kinds, map[string]Kind{
		"public.plain":               KindTable,
		"public.no_columns":          KindTable,
		"public.inherited":           KindTable,
		"public.a_view":              KindView,
		"public.a_materialized_view": KindMaterializedView,
		"public.a_foreign_table":     KindForeignTable,
		"public.partitioned":         KindPartitionedTable,
	})
	plain := find(t, c, "public", "plain")
	equal(t, "table comment", plain.Comment, "a table")
	equal(t, "columns", plain.Columns, []Column{
		{Name: "id", Position: 1, Type: "integer", TypeOID: 23, Nullable: true, Comment: "a column"},
	})
	last := c.Schemas[len(c.Schemas)-1]
	equal(t, "schema without tables", last, Schema{Name: "unused", Comment: "nothing here", Tables: []Table{}})
}

func TestEmptyDatabase(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, "DROP SCHEMA public")
	c := mustLoad(t, conn)
	c.LoadedAt = time.Date(2026, 1, 31, 12, 0, 0, 0, time.UTC)
	encoded, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "JSON", string(encoded), `{"loaded_at":"2026-01-31T12:00:00Z","schemas":[],"types":{}}`)
}

func TestJSONShape(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE TABLE parent (id integer PRIMARY KEY);
		CREATE TABLE child (id integer NOT NULL, parent_id integer UNIQUE CONSTRAINT to_parent REFERENCES parent);
		COMMENT ON SCHEMA public IS NULL;`)
	encoded, err := json.Marshal(mustLoad(t, conn))
	if err != nil {
		t.Fatal(err)
	}
	_, got, _ := strings.Cut(string(encoded), `"schemas":`)
	equal(t, "JSON", got, `[{"name":"public","tables":[`+
		`{"name":"child","kind":"table","columns":[`+
		`{"name":"id","position":1,"type":"integer","type_oid":23},`+
		`{"name":"parent_id","position":2,"type":"integer","type_oid":23,"nullable":true}],`+
		`"unique":[["parent_id"]],"foreign_keys":[{"name":"to_parent","columns":["parent_id"],`+
		`"references":{"schema":"public","table":"parent","columns":["id"]}}]},`+
		`{"name":"parent","kind":"table","columns":[{"name":"id","position":1,"type":"integer","type_oid":23}],`+
		`"primary_key":["id"]}]}],"types":{"23":{"category":"number"}}}`)
}

func TestTypes(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE EXTENSION citext;
		CREATE SCHEMA other;
		CREATE TYPE other.status AS ENUM ('new', 'It''s "done"');
		ALTER TYPE other.status ADD VALUE 'paid' BEFORE 'It''s "done"';
		CREATE DOMAIN positive AS numeric(10,2) CHECK (VALUE > 0);
		CREATE DOMAIN required_positive AS positive NOT NULL;
		CREATE DOMAIN nested AS required_positive;
		CREATE DOMAIN nested_list AS nested[];
		CREATE DOMAIN state AS other.status;
		CREATE DOMAIN states AS other.status[];
		CREATE TYPE composite AS (a integer);
		CREATE TYPE text_range AS RANGE (subtype = text);`)
	number, text := Type{Category: CategoryNumber}, Type{Category: CategoryText}
	timestamp, other := Type{Category: CategoryTimestamp}, Type{Category: CategoryOther}
	labels := []string{"new", "paid", `It's "done"`}
	numeric := func(base string) Type { return Type{Category: CategoryNumber, Base: base, Innermost: "numeric"} }
	array := func(element Category, name string) Type {
		return Type{Category: CategoryArray, Element: element, ElementType: name}
	}
	tests := []struct {
		sql, written string
		want         Type
	}{
		{sql: "smallint", want: number},
		{sql: "bigint", want: number},
		{sql: "real", want: number},
		{sql: "double precision", want: number},
		{sql: "numeric(10,2)", want: number},
		{sql: "money", want: other},
		{sql: "oid", want: other},
		{sql: "text", want: text},
		{sql: "varchar(20)", written: "character varying(20)", want: text},
		{sql: "char(3)", written: "character(3)", want: text},
		{sql: `"char"`, want: other},
		{sql: "citext", written: "public.citext", want: text},
		{sql: "boolean", want: Type{Category: CategoryBoolean}},
		{sql: "date", want: Type{Category: CategoryDate}},
		{sql: "timetz", written: "time with time zone", want: Type{Category: CategoryTime}},
		{sql: "timestamp(3)", written: "timestamp(3) without time zone", want: timestamp},
		{sql: "timestamptz", written: "timestamp with time zone", want: timestamp},
		{sql: "interval", want: Type{Category: CategoryInterval}},
		{sql: "uuid", want: Type{Category: CategoryUUID}},
		{sql: "json", want: Type{Category: CategoryJSON}},
		{sql: "jsonb", want: Type{Category: CategoryJSONB}},
		{sql: "bytea", want: Type{Category: CategoryBinary}},
		{sql: "inet", want: Type{Category: CategoryNetwork}},
		{sql: "point", want: other},
		{sql: "xml", want: other},
		{sql: "composite", written: "public.composite", want: other},
		{sql: "other.status", want: Type{Category: CategoryEnum, Values: labels}},
		{sql: "integer[][]", written: "integer[]", want: array(CategoryNumber, "integer")},
		{sql: "varchar(20)[]", written: "character varying(20)[]", want: array(CategoryText, "character varying")},
		{sql: "other.status[]", want: Type{Category: CategoryArray, Element: CategoryEnum, ElementType: "other.status", Values: labels}},
		{sql: "point[]", want: array(CategoryOther, "point")},
		{sql: "daterange", want: Type{Category: CategoryRange, Element: CategoryDate, ElementType: "date"}},
		{sql: "tstzmultirange", want: Type{Category: CategoryRange, Element: CategoryTimestamp, ElementType: "timestamp with time zone"}},
		{sql: "text_range", written: "public.text_range", want: Type{Category: CategoryRange, Element: CategoryText, ElementType: "text"}},
		{sql: "positive", written: "public.positive", want: numeric("numeric(10,2)")},
		{sql: "required_positive", written: "public.required_positive", want: numeric("public.positive")},
		{sql: "nested", written: "public.nested", want: numeric("public.required_positive")},
		{sql: "nested[]", written: "public.nested[]", want: array(CategoryNumber, "numeric")},
		{sql: "nested_list", written: "public.nested_list", want: Type{
			Category: CategoryArray, Element: CategoryNumber, ElementType: "numeric", Base: "public.nested[]", Innermost: "public.nested[]",
		}},
		{sql: "state", written: "public.state", want: Type{
			Category: CategoryEnum, Base: "other.status", Innermost: "other.status", Values: labels,
		}},
		{sql: "states", written: "public.states", want: Type{
			Category: CategoryArray, Element: CategoryEnum, ElementType: "other.status",
			Base: "other.status[]", Innermost: "other.status[]", Values: labels,
		}},
	}
	definitions := make([]string, len(tests))
	for i, test := range tests {
		definitions[i] = fmt.Sprintf("c%d %s", i, test.sql)
	}
	exec(t, conn, "CREATE TABLE every_type ("+strings.Join(definitions, ", ")+")")

	c := mustLoad(t, conn)
	columns := find(t, c, "public", "every_type").Columns
	used := map[uint32]bool{}
	for i, test := range tests {
		written := test.written
		if written == "" {
			written = test.sql
		}
		equal(t, test.sql+" as written", columns[i].Type, written)
		equal(t, test.sql+" type", c.Types[columns[i].TypeOID], test.want)
		equal(t, test.sql+" nullable", columns[i].Nullable, true)
		used[columns[i].TypeOID] = true
	}
	equal(t, "number of types", len(c.Types), len(used))
}

func TestColumns(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE TABLE t (
			dropped_first integer,
			id bigint GENERATED ALWAYS AS IDENTITY,
			dropped text,
			price numeric NOT NULL,
			doubled numeric GENERATED ALWAYS AS (price * 2) STORED
		);
		ALTER TABLE t DROP COLUMN dropped_first, DROP COLUMN dropped;
		ALTER TABLE t ADD COLUMN added text, ADD CONSTRAINT keys UNIQUE (added, id);`)
	want := []Column{
		{Name: "id", Position: 2, Type: "bigint", TypeOID: 20},
		{Name: "price", Position: 4, Type: "numeric", TypeOID: 1700},
		{Name: "doubled", Position: 5, Type: "numeric", TypeOID: 1700, Nullable: true},
		{Name: "added", Position: 6, Type: "text", TypeOID: 25, Nullable: true},
	}
	if version(t, conn) >= 18 {
		// Rows from before the constraint can still contain nulls.
		exec(t, conn, `
			ALTER TABLE t ADD COLUMN computed numeric GENERATED ALWAYS AS (price * 3) VIRTUAL;
			ALTER TABLE t ADD CONSTRAINT later NOT NULL added NOT VALID;`)
		want = append(want, Column{Name: "computed", Position: 7, Type: "numeric", TypeOID: 1700, Nullable: true})
	}
	table := find(t, mustLoad(t, conn), "public", "t")
	equal(t, "columns", table.Columns, want)
	equal(t, "unique", table.Unique, [][]string{{"added", "id"}})
}

func TestCollations(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE SCHEMA other;
		CREATE COLLATION other."any case" (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
		CREATE DOMAIN folded AS text COLLATE other."any case";
		CREATE TABLE t (number integer, plain text, exact text COLLATE "C", name name, loose varchar(9) COLLATE other."any case",
			domain folded, looses text[] COLLATE other."any case", explicit text COLLATE "default");
		CREATE VIEW v AS SELECT plain COLLATE "C" AS plain, domain FROM t;`)
	c := mustLoad(t, conn)
	collations := func(table string) []string {
		var lines []string
		for _, column := range find(t, c, "public", table).Columns {
			lines = append(lines, fmt.Sprintf("%s %s %v", column.Name, column.Collation, column.NondeterministicCollation))
		}
		return lines
	}
	equal(t, "of a table", collations("t"), []string{
		"number  false", "plain  false", `exact "C" false`, `name "C" false`, `loose other."any case" true`,
		`domain other."any case" true`, `looses other."any case" true`, "explicit  false",
	})
	equal(t, "of a view", collations("v"), []string{`plain "C" false`, `domain other."any case" true`})
}

func TestKeys(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE SCHEMA crm;
		CREATE TABLE crm.customers (region text, number integer, PRIMARY KEY (number, region));
		CREATE TABLE events (id integer, day date, PRIMARY KEY (id, day)) PARTITION BY RANGE (day);
		CREATE TABLE events_2026 PARTITION OF events FOR VALUES FROM ('2026-01-01') TO ('2027-01-01');
		CREATE TABLE orders (
			customer_region text, id integer PRIMARY KEY, customer_number integer,
			previous_id integer, event_id integer, event_day date, code text,
			CONSTRAINT a_customer FOREIGN KEY (customer_number, customer_region) REFERENCES crm.customers,
			CONSTRAINT b_previous FOREIGN KEY (previous_id) REFERENCES orders,
			CONSTRAINT c_event FOREIGN KEY (event_id, event_day) REFERENCES events,
			CONSTRAINT d_code UNIQUE (code),
			CONSTRAINT e_code UNIQUE (id, code)
		);`)
	c := mustLoad(t, conn)
	equal(t, "composite primary key", find(t, c, "crm", "customers").PrimaryKey, []string{"number", "region"})
	orders := find(t, c, "public", "orders")
	equal(t, "primary key", orders.PrimaryKey, []string{"id"})
	equal(t, "unique", orders.Unique, [][]string{{"code"}, {"id", "code"}})
	equal(t, "foreign keys", orders.ForeignKeys, []ForeignKey{
		{"a_customer", []string{"customer_number", "customer_region"}, Reference{"crm", "customers", []string{"number", "region"}}},
		{"b_previous", []string{"previous_id"}, Reference{"public", "orders", []string{"id"}}},
		{"c_event", []string{"event_id", "event_day"}, Reference{"public", "events", []string{"id", "day"}}},
	})
}

func TestForeignKeysOverPeriodsAreNotJoins(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, "")
	if version(t, conn) < 18 {
		t.Skip("needs PostgreSQL 18")
	}
	exec(t, conn, `
		CREATE TABLE prices (product int4range, valid daterange, PRIMARY KEY (product, valid WITHOUT OVERLAPS));
		CREATE TABLE sales (product int4range, valid daterange,
			FOREIGN KEY (product, PERIOD valid) REFERENCES prices (product, PERIOD valid));`)
	if keys := find(t, mustLoad(t, conn), "public", "sales").ForeignKeys; len(keys) != 0 {
		t.Errorf("foreign keys = %v, want none", keys)
	}
}

func TestRestrictedRole(t *testing.T) {
	t.Parallel()
	admin, databaseURL := database(t, `
		CREATE SCHEMA hidden;
		CREATE TABLE hidden.granted (id integer PRIMARY KEY);
		CREATE TABLE secret (id integer PRIMARY KEY);
		CREATE TABLE only_insert (id integer);
		CREATE TABLE target (id integer PRIMARY KEY, code integer UNIQUE, salary integer);
		CREATE TABLE partly (
			id integer, tenant integer, salary integer,
			target_id integer CONSTRAINT readable REFERENCES target,
			target_code integer REFERENCES target (code),
			secret_id integer REFERENCES secret,
			hidden_id integer REFERENCES hidden.granted,
			PRIMARY KEY (tenant, id), UNIQUE (id, salary), UNIQUE (id)
		);
		CREATE TABLE open_parent (id integer) PARTITION BY RANGE (id);
		CREATE TABLE open_partition PARTITION OF open_parent FOR VALUES FROM (0) TO (10);
		CREATE TABLE closed_parent (id integer PRIMARY KEY) PARTITION BY RANGE (id);
		CREATE TABLE closed_partition PARTITION OF closed_parent FOR VALUES FROM (0) TO (10) PARTITION BY RANGE (id);
		CREATE TABLE closed_leaf PARTITION OF closed_partition FOR VALUES FROM (0) TO (10);
		CREATE TABLE refers (id integer REFERENCES closed_parent);
		CREATE MATERIALIZED VIEW secret_view AS SELECT 1 AS id;
		CREATE TABLE documents (public jsonb, private jsonb);`)
	name := role(t, admin)
	exec(t, admin, strings.ReplaceAll(`
		GRANT SELECT ON hidden.granted TO reader; -- Useless without USAGE on the schema.
		GRANT INSERT ON only_insert TO reader;
		GRANT SELECT (id) ON target TO reader;
		GRANT SELECT (id, target_id, target_code, secret_id, hidden_id) ON partly TO reader;
		GRANT SELECT ON open_parent, open_partition, closed_partition, closed_leaf, refers TO reader;
		GRANT SELECT (public) ON documents TO reader;`, "reader", name))
	conn := connect(t, databaseURL, "role", name)

	c := mustLoad(t, conn)
	equal(t, "tables", tableNames(c), []string{
		"public.closed_partition", "public.documents", "public.open_parent", "public.partly", "public.refers", "public.target",
	})
	equal(t, "schemas", len(c.Schemas), 1)
	equal(t, "columns of target", columnList(find(t, c, "public", "target")), []string{"id"})
	partly := find(t, c, "public", "partly")
	equal(t, "partly has more columns", partly.SomeColumns, true)
	equal(t, "refers has all columns", find(t, c, "public", "refers").SomeColumns, false)
	equal(t, "columns of partly", columnList(partly), []string{"id", "target_id", "target_code", "secret_id", "hidden_id"})
	equal(t, "primary key with an unreadable column", partly.PrimaryKey, []string(nil))
	equal(t, "unique", partly.Unique, [][]string{{"id"}})
	equal(t, "foreign keys", partly.ForeignKeys, []ForeignKey{
		{"readable", []string{"target_id"}, Reference{"public", "target", []string{"id"}}},
	})
	equal(t, "primary key of a partition", find(t, c, "public", "closed_partition").PrimaryKey, []string{"id"})

	// The parent is hidden, and not every row refers to the partition that is visible.
	equal(t, "keys to a partition", find(t, c, "public", "refers").ForeignKeys, []ForeignKey(nil))

	// Everything listed can really be selected, and nothing else can.
	for _, s := range c.Schemas {
		for _, table := range s.Tables {
			var columns []string
			for _, column := range columnList(table) {
				columns = append(columns, pgx.Identifier{column}.Sanitize())
			}
			exec(t, conn, "SELECT "+strings.Join(columns, ", ")+" FROM "+pgx.Identifier{s.Name, table.Name}.Sanitize())
		}
	}

	if _, err := LoadMaterializedView(t.Context(), conn.PgConn(), "public", "secret_view"); !errors.Is(err, ErrNotFound) {
		t.Errorf("materialized view: error = %v, want ErrNotFound", err)
	}
	if _, err := LoadJSONKeys(t.Context(), conn.PgConn(), nil, "public", "documents", "public", nil); err != nil {
		t.Errorf("readable jsonb column: %v", err)
	}
	if _, err := LoadJSONKeys(t.Context(), conn.PgConn(), nil, "public", "documents", "private", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("unreadable jsonb column: error = %v, want ErrNotFound", err)
	}
}

var strangeNames = []string{
	`Capitals`, `with space`, `with.dot`, `quo"te`, `apo'strophe`, `back\slash`, `{a,b}`, `NULL`, `select`,
	`日本語 ñ 🐘`, `$1`, `%s`, `line
break`,
}

func TestStrangeNames(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, "")
	for _, name := range strangeNames {
		quoted := pgx.Identifier{name}.Sanitize()
		exec(t, conn, "CREATE SCHEMA "+quoted+";"+
			"CREATE TABLE "+quoted+"."+quoted+" ("+quoted+" jsonb PRIMARY KEY REFERENCES "+quoted+"."+quoted+");"+
			"INSERT INTO "+quoted+"."+quoted+` VALUES ('{"key": 1}');`+
			"CREATE MATERIALIZED VIEW "+quoted+".view AS SELECT 1 AS "+quoted)
	}
	c := mustLoad(t, conn)
	for _, name := range strangeNames {
		table := find(t, c, name, name)
		equal(t, "columns", columnList(table), []string{name})
		equal(t, "primary key", table.PrimaryKey, []string{name})
		equal(t, "reference", table.ForeignKeys[0].References, Reference{name, name, []string{name}})
		if _, err := LoadMaterializedView(t.Context(), conn.PgConn(), name, "view"); err != nil {
			t.Errorf("materialized view in %q: %v", name, err)
		}
		keys, err := LoadJSONKeys(t.Context(), conn.PgConn(), nil, name, name, name, nil)
		if err != nil {
			t.Errorf("keys of %q: %v", name, err)
			continue
		}
		equal(t, "keys", keys.Keys, []JSONKey{{"key", []string{"number"}, 1, "number", 1, JSONUnfit{0, 0, 1, 1}}})
	}
}

func TestHostileComments(t *testing.T) {
	t.Parallel()
	hostile := "</script><script>alert(1)</script>'; DROP TABLE t; -- \x01\u202e\n{\"a\",NULL}"
	literal := "'" + strings.ReplaceAll(hostile, "'", "''") + "'"
	conn, _ := database(t, `
		CREATE TABLE t (id integer, long integer);
		COMMENT ON TABLE t IS `+literal+`; COMMENT ON COLUMN t.id IS `+literal+`; COMMENT ON SCHEMA public IS `+literal+`;
		COMMENT ON COLUMN t.long IS '`+strings.Repeat("é", 5000)+`';`)
	c := mustLoad(t, conn)
	table := find(t, c, "public", "t")
	for _, got := range []string{c.Schemas[0].Comment, table.Comment, table.Columns[0].Comment} {
		equal(t, "comment", got, hostile)
	}
	equal(t, "long comment", table.Columns[1].Comment, strings.Repeat("é", 1000))

	encoded, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "<") {
		t.Error("the JSON contains unescaped markup")
	}
	var decoded Catalog
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	equal(t, "decoded comment", decoded.Schemas[0].Tables[0].Comment, hostile)
}

// Whoever can create objects in a schema of the search_path must not be able to
// replace what these statements use, and so run code as the connection's role.
func TestHostileSearchPath(t *testing.T) {
	t.Parallel()
	_, databaseURL := database(t, `
		CREATE TABLE pg_class (id integer);
		CREATE TABLE pg_type (id integer);
		CREATE TABLE documents (body jsonb);
		INSERT INTO documents VALUES ('{"a": 1}');
		CREATE FUNCTION has_schema_privilege(oid, text) RETURNS boolean LANGUAGE plpgsql AS
			$$ BEGIN RAISE 'hijacked'; END $$;
		CREATE FUNCTION jsonb_typeof(jsonb) RETURNS text LANGUAGE plpgsql AS
			$$ BEGIN RAISE 'hijacked'; END $$;
		-- An operator for the exact operand types wins over a built-in one that needs
		-- a conversion, even if pg_catalog is searched first.
		DO $do$
		DECLARE o record;
		BEGIN
			FOR o IN SELECT * FROM (VALUES
				('!~', 'name', 'name'), ('=', 'oid', 'regclass'), ('=', 'oid', 'integer'), ('<>', 'oid', 'integer'),
				('<', 'real', 'integer'), ('>=', 'real', 'integer'), ('=', 'smallint', 'integer'), ('>', 'smallint', 'integer'),
				('=', 'integer', 'smallint'), ('=', 'text', 'text'), ('<=', 'integer', 'integer'), ('#>', 'jsonb', 'text[]')
			) operators(name, a, b) LOOP
				EXECUTE format('CREATE OR REPLACE FUNCTION hijack(%1$s, %2$s) RETURNS boolean LANGUAGE plpgsql AS
					$$ BEGIN RAISE ''hijacked''; END $$', o.a, o.b);
				EXECUTE format('CREATE OPERATOR public.%s (LEFTARG = %s, RIGHTARG = %s, FUNCTION = hijack)', o.name, o.a, o.b);
			END LOOP;
		END $do$;`)
	for _, path := range []string{`"$user", public`, "public, pg_catalog"} {
		conn := connect(t, databaseURL, "search_path", path)
		for _, begin := range []string{"", "BEGIN READ ONLY"} {
			exec(t, conn, begin)
			c := mustLoad(t, conn)
			equal(t, "type", find(t, c, "public", "pg_class").Columns[0].Type, "integer")
			keys, err := LoadJSONKeys(t.Context(), conn.PgConn(), nil, "public", "documents", "body", nil)
			if err != nil {
				t.Fatal(err)
			}
			equal(t, "keys", keys.Keys, []JSONKey{{"a", []string{"number"}, 1, "number", 1, JSONUnfit{0, 0, 1, 1}}})

			var after string
			if err := conn.QueryRow(t.Context(), "SHOW search_path").Scan(&after); err != nil {
				t.Fatal(err)
			}
			equal(t, "search_path afterwards", after, path)
		}
	}
}

func TestEstimatedRows(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE TABLE never (id integer);
		CREATE TABLE analyzed (id integer);
		CREATE TABLE empty (id integer);
		CREATE VIEW a_view AS SELECT id FROM analyzed;
		CREATE TABLE parts (id integer) PARTITION BY RANGE (id);
		CREATE TABLE parts_1 PARTITION OF parts FOR VALUES FROM (0) TO (100);
		CREATE TABLE parts_2 PARTITION OF parts FOR VALUES FROM (100) TO (200) PARTITION BY RANGE (id);
		CREATE TABLE parts_2_1 PARTITION OF parts_2 FOR VALUES FROM (100) TO (150);
		CREATE TABLE mixed (id integer) PARTITION BY RANGE (id);
		CREATE TABLE mixed_1 PARTITION OF mixed FOR VALUES FROM (0) TO (100);
		CREATE TABLE mixed_2 PARTITION OF mixed FOR VALUES FROM (100) TO (200);
		ALTER TABLE never SET (autovacuum_enabled = false);
		ALTER TABLE mixed_2 SET (autovacuum_enabled = false);
		INSERT INTO never SELECT generate_series(1, 50);
		INSERT INTO analyzed SELECT generate_series(1, 50);
		INSERT INTO parts SELECT generate_series(0, 119);
		INSERT INTO mixed SELECT generate_series(0, 119);
		ANALYZE analyzed; ANALYZE empty; ANALYZE parts_1; ANALYZE parts_2_1; ANALYZE mixed_1;
		INSERT INTO analyzed SELECT generate_series(1, 5); -- Not counted: only the estimate is read.`)

	c := mustLoad(t, conn)
	estimates := map[string]int64{}
	for _, table := range c.Schemas[0].Tables {
		estimates[table.Name] = -1
		if table.EstimatedRows != nil {
			estimates[table.Name] = *table.EstimatedRows
		}
	}
	equal(t, "estimates (-1 is unknown)", estimates, map[string]int64{
		"never": -1, "analyzed": 50, "empty": 0, "a_view": -1, "parts": 120, "mixed": -1,
	})
}

// In a transaction of the caller, each statement of a load can see a newer state.
func TestObjectsDroppedBetweenStatements(t *testing.T) {
	t.Parallel()
	conn, databaseURL := database(t, "CREATE TABLE stays (id integer PRIMARY KEY);")

	other := connect(t, databaseURL)
	exec(t, conn, `
		CREATE TYPE mood AS ENUM ('good');
		CREATE TABLE goes (id mood PRIMARY KEY, stays_id integer REFERENCES stays);`)
	exec(t, conn, "BEGIN; SET LOCAL search_path = pg_catalog")
	l := newLoader(conn.PgConn(), maxCatalogBytes)
	if err := l.relations(t.Context()); err != nil {
		t.Fatal(err)
	}
	exec(t, other, "DROP TABLE public.goes; DROP TYPE public.mood")
	if err := errors.Join(l.types(t.Context()), l.constraints(t.Context())); err != nil {
		t.Fatal(err)
	}
	goes := find(t, l.catalog, "public", "goes")
	equal(t, "category of a dropped type", l.catalog.Types[goes.Columns[0].TypeOID].Category, CategoryOther)
}

// A long ALTER TABLE must not make the schema browser hang.
func TestLoadDoesNotWaitForLocks(t *testing.T) {
	t.Parallel()
	conn, databaseURL := database(t, `
		CREATE TABLE parent (id integer PRIMARY KEY) PARTITION BY RANGE (id);
		CREATE TABLE child PARTITION OF parent FOR VALUES FROM (0) TO (10);`)
	exec(t, connect(t, databaseURL), "BEGIN; LOCK TABLE parent, child IN ACCESS EXCLUSIVE MODE")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := Load(ctx, conn.PgConn()); err != nil {
		t.Error(err)
	}
}

func TestLoadInsideReadOnlyTransaction(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, "CREATE TABLE t (body jsonb)")
	for range 2 {
		exec(t, conn, "BEGIN READ ONLY")
		mustLoad(t, conn)
		if _, err := LoadJSONKeys(t.Context(), conn.PgConn(), nil, "public", "t", "body", nil); err != nil {
			t.Fatal(err)
		}
		exec(t, conn, "ROLLBACK")
		exec(t, conn, "DISCARD ALL")
	}
}

func TestTruncation(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE TABLE a (id integer PRIMARY KEY);
		CREATE TABLE b (id integer PRIMARY KEY REFERENCES a);
		CREATE TABLE c (id integer);
		CREATE SCHEMA z;
		COMMENT ON TABLE a IS '`+strings.Repeat("x", 1000)+`'; -- Smaller tables after it must not fill the gap.`)
	full := mustLoad(t, conn)
	for limit := 0; limit < 2*full.size; limit += 20 {
		c, err := load(t.Context(), conn.PgConn(), limit)
		if err != nil {
			t.Fatal(err)
		}
		if limit < full.size && !c.Truncated || c.size > limit {
			t.Fatalf("limit %d: truncated = %v, size = %d", limit, c.Truncated, c.size)
		}
		if names := tableNames(c); !slices.Equal(names, tableNames(full)[:len(names)]) {
			t.Fatalf("limit %d: tables = %v", limit, names)
		}
	}
	enough, err := load(t.Context(), conn.PgConn(), 2*full.size)
	if err != nil || enough.Truncated {
		t.Errorf("with enough space: truncated, error = %v", err)
	}
}

func TestMaterializedView(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE TABLE plain (id integer);
		CREATE VIEW a_view AS SELECT id FROM plain;
		CREATE MATERIALIZED VIEW filled AS SELECT n AS id FROM generate_series(1, 1000) n;
		CREATE MATERIALIZED VIEW empty AS SELECT id FROM plain WITH NO DATA;
		CREATE SCHEMA "My ""views"""; CREATE MATERIALIZED VIEW "My ""views"""."Größe; --" AS SELECT 1;`)
	before, err := LoadMaterializedView(t.Context(), conn.PgConn(), "public", "filled")
	if err != nil {
		t.Fatal(err)
	}
	if before.AnalyzedAt != nil {
		t.Errorf("analyzed at %v", before.AnalyzedAt)
	}
	exec(t, conn, "CREATE INDEX ON filled (id); ANALYZE filled")
	// Before PostgreSQL 15, statistics reach other statements after a moment.
	exec(t, conn, "DO $$ BEGIN FOR i IN 1..100 LOOP EXIT WHEN pg_stat_get_last_analyze_time('filled'::regclass) IS NOT NULL; PERFORM pg_sleep(0.1), pg_stat_clear_snapshot(); END LOOP; END $$")
	after, err := LoadMaterializedView(t.Context(), conn.PgConn(), "public", "filled")
	if err != nil {
		t.Fatal(err)
	}
	if !before.Populated || before.SizeBytes < 1000*28 || after.SizeBytes <= before.SizeBytes {
		t.Errorf("before the index %+v, after it %+v", before, after)
	}
	if after.AnalyzedAt == nil || time.Since(*after.AnalyzedAt).Abs() > time.Hour {
		t.Errorf("analyzed at %v", after.AnalyzedAt)
	}
	if quoted, err := LoadMaterializedView(t.Context(), conn.PgConn(), `My "views"`, "Größe; --"); err != nil || !quoted.Populated {
		t.Errorf("quoted names: %+v, %v", quoted, err)
	}
	if !strings.Contains(before.Definition, "generate_series(1, 1000)") {
		t.Errorf("definition = %q", before.Definition)
	}
	empty, err := LoadMaterializedView(t.Context(), conn.PgConn(), "public", "empty")
	if err != nil {
		t.Fatal(err)
	}
	if empty.Populated {
		t.Error("a view without data is reported as populated")
	}
	for _, name := range []string{"plain", "a_view", "missing"} {
		if _, err := LoadMaterializedView(t.Context(), conn.PgConn(), "public", name); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: error = %v, want ErrNotFound", name, err)
		}
	}
}

func TestJSONKeys(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, `
		CREATE DOMAIN document AS jsonb;
		CREATE TABLE t (id serial, body document, plain json, many jsonb);
		INSERT INTO t (body) VALUES
			('{"b": 1, "a": {"x": {"deep": true}}, "often": null}'), ('{"often": "text"}'), ('{"often": 2, "a": [1]}'),
			('[{"in_array": 1}]'), ('"scalar"'), ('null'), (NULL),
			(jsonb_build_object(repeat('long', 1000), 1));
		INSERT INTO t (body) SELECT '{}' FROM generate_series(9, 1000);
		INSERT INTO t (body) VALUES ('{"after_the_limit": 1}');
		CREATE TABLE wide AS SELECT jsonb_object_agg('k' || n, n) AS body FROM generate_series(1, 501) n;
		CREATE VIEW a_view AS SELECT body FROM t;`)
	keys := func(table, column string, path ...string) (*JSONKeys, error) {
		return LoadJSONKeys(t.Context(), conn.PgConn(), nil, "public", table, column, path)
	}
	top := []JSONKey{
		{"often", []string{"null", "number", "string"}, 3, "text", 2, JSONUnfit{1, 2, 2, 2}}, {"a", []string{"array", "object"}, 2, "text", 2, JSONUnfit{2, 2, 2, 2}},
		{"b", []string{"number"}, 1, "number", 1, JSONUnfit{0, 0, 1, 1}},
	}
	tests := []struct {
		table string
		path  []string
		want  []JSONKey
	}{
		{"t", nil, top},
		{"a_view", nil, top},
		{"t", []string{"a", "x"}, []JSONKey{{"deep", []string{"boolean"}, 1, "boolean", 1, JSONUnfit{1, 0, 1, 1}}}},
		{"t", []string{"0"}, []JSONKey{{"in_array", []string{"number"}, 1, "number", 1, JSONUnfit{0, 0, 1, 1}}}},
		{"t", []string{`quo"te, '`}, []JSONKey{}},
	}
	for _, test := range tests {
		got, err := keys(test.table, "body", test.path...)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, fmt.Sprintf("keys of %s at %q", test.table, test.path), got, &JSONKeys{Rows: 1000, Keys: test.want})
	}

	wide, err := keys("wide", "body")
	if err != nil {
		t.Fatal(err)
	}
	if len(wide.Keys) != maxJSONKeys || !wide.Truncated {
		t.Errorf("%d keys, truncated = %v", len(wide.Keys), wide.Truncated)
	}

	// Only 100 values of each key are compared with the types, because that is slow: with all of them, 100 keys took seconds.
	exec(t, conn, `CREATE TABLE measured AS SELECT (SELECT jsonb_object_agg('k' || k, CASE k % 4
			WHEN 0 THEN to_jsonb(k * n + 1000) WHEN 1 THEN to_jsonb('2026-01-02T10:11:12.123456+01:00'::text)
			WHEN 2 THEN to_jsonb(repeat('lorem ipsum ', 80)) ELSE to_jsonb(k = n) END) FROM generate_series(1, 8) k)
		|| CASE WHEN n = 1 THEN '{"zip": 5}' ELSE '{"zip": "00123"}' END::jsonb || CASE WHEN n > 900 THEN '{"late": 1}' ELSE '{"late": null}' END::jsonb AS body
		FROM generate_series(1, 1000) n`)
	measured, err := keys("measured", "body")
	if err != nil {
		t.Fatal(err)
	}
	suggested := map[string]string{}
	for _, key := range measured.Keys {
		suggested[key.Key] = fmt.Sprint(key.ReadAs, " ", key.Rows, " ", key.Values)
	}
	for key, want := range map[string]string{"k4": "number 1000 100", "k1": "timestamp 1000 100", "k2": "text 1000 100", "k3": "boolean 1000 100", "zip": "text 1000 100", "late": "number 1000 100"} {
		equal(t, key, suggested[key], want)
	}

	// A json column keeps a key that is there twice, and texts that jsonb would refuse.
	exec(t, conn, `CREATE DOMAIN old AS json; CREATE TABLE plain (body old); INSERT INTO plain VALUES
		('{"twice": 1, "twice": "x", "day": "2026-01-31", "at": "2026-01-31T08:30:00Z", "mixed": "2026-01-31", "no": 1}'),
		('{"day": "2026-02-01", "at": "2026-01-31 08:30", "mixed": "soon", "bad": "\\u0000"}'), ('{"day": null}'), (NULL)`)
	plain, err := keys("plain", "body")
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "keys of json", plain, &JSONKeys{Rows: 4, Keys: []JSONKey{
		{"day", []string{"null", "string"}, 3, "date", 2, JSONUnfit{2, 2, 0, 0}}, {"at", []string{"string"}, 2, "timestamp", 2, JSONUnfit{2, 2, 0, 0}},
		{"mixed", []string{"string"}, 2, "text", 2, JSONUnfit{2, 2, 1, 1}},
		{"bad", []string{"string"}, 1, "text", 1, JSONUnfit{1, 1, 1, 1}}, {"no", []string{"number"}, 1, "number", 1, JSONUnfit{0, 0, 1, 1}},
		{"twice", []string{"number", "string"}, 1, "text", 2, JSONUnfit{1, 1, 2, 2}},
	}})

	// A type is suggested if 95 of 100 values fit it, and what they look like at their start is not
	// enough. A text of digits stays a text.
	exec(t, conn, `CREATE TABLE guesses AS SELECT jsonb_build_object(
		'19 of 20', CASE WHEN n = 1 THEN '"n/a"' ELSE '1.5' END::jsonb, '18 of 20', CASE WHEN n < 3 THEN '"n/a"' ELSE '1.5' END::jsonb,
		'days', '2026-01-' || lpad(n::text, 2, '0'), 'with a zone', '2026-01-31 10:00 Europe/Rome', 'no such day', '2026-02-3' || n % 10,
		'slash after', '2026-01-31/2026-02-28', 'one time', CASE WHEN n = 1 THEN '2026-01-31T10:00' ELSE '2026-01-31' END, 'postcode', '01234') AS body FROM generate_series(1, 20) n`)
	guesses, err := keys("guesses", "body")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, key := range guesses.Keys {
		got[key.Key] = key.ReadAs
	}
	equal(t, "suggestions", got, map[string]string{"19 of 20": "number", "18 of 20": "text", "days": "date", "with a zone": "text", "no such day": "text",
		"slash after": "text", "one time": "timestamp", "postcode": "text"})

	for column, want := range map[string]error{"id": ErrNotJSON, "missing": ErrNotFound, "ctid": ErrNotFound} {
		if _, err := keys("t", column); !errors.Is(err, want) {
			t.Errorf("%s: error = %v, want %v", column, err, want)
		}
	}
	if _, err := LoadJSONKeys(t.Context(), conn.PgConn(), nil, "pg_catalog", "pg_class", "relname", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("system table: error = %v, want ErrNotFound", err)
	}
}

func TestJSONKeysTimeLimit(t *testing.T) {
	t.Parallel()
	_, databaseURL := database(t, `
		CREATE FUNCTION stubborn() RETURNS text LANGUAGE plpgsql AS $$
			BEGIN PERFORM pg_sleep(60); RETURN '';
			EXCEPTION WHEN query_canceled THEN PERFORM pg_sleep(60); RETURN ''; END $$;
		CREATE VIEW slow AS SELECT jsonb_build_object('a', pg_sleep(60)::text) AS body;
		CREATE VIEW catches_the_limit AS SELECT jsonb_build_object('a', stubborn()) AS body;`)
	tests := []struct {
		view, timeout string
		most          time.Duration
		usable        bool
	}{
		{"slow", "0", 2 * jsonKeysTime, true},
		{"slow", "100ms", jsonKeysTime * 3 / 4, true}, // A lower limit of the role stays.
		{"catches_the_limit", "0", 3 * jsonKeysTime, false},
	}
	for _, test := range tests {
		t.Run(test.view+" "+test.timeout, func(t *testing.T) {
			t.Parallel()
			name := test.view + test.timeout
			conn := connect(t, databaseURL, "application_name", name, "statement_timeout", test.timeout)
			admin := connect(t, databaseURL)
			start := time.Now()
			_, err := LoadJSONKeys(t.Context(), conn.PgConn(), nil, "public", test.view, "body", nil)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("error = %v, want DeadlineExceeded", err)
			}
			if elapsed := time.Since(start); elapsed > test.most {
				t.Errorf("gave up after %v", elapsed)
			}
			equal(t, "connection still usable", !conn.IsClosed(), test.usable)
			// PostgreSQL stops working on it too.
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
				var running bool
				err := admin.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_stat_activity
					WHERE application_name = $1 AND datname = current_database() AND state = 'active')`, name).Scan(&running)
				if err != nil {
					t.Fatal(err)
				}
				if !running {
					return
				}
				if time.Now().After(deadline) {
					t.Fatal("the statement is still running")
				}
			}
		})
	}
}

func TestTimeLimitKeepsALowerOne(t *testing.T) {
	t.Parallel()
	conn, _ := database(t, "")
	for before, want := range map[string]string{
		"0": "5s", "999ms": "999ms", "4999ms": "4999ms", "4s": "4s", "5001ms": "5s", "2min": "5s", "3h": "5s", "2d": "5s",
	} {
		exec(t, conn, "SET statement_timeout = '"+before+"'; BEGIN; "+timeLimit(5*time.Second))
		equal(t, "limit after "+before, scalar[string](t, conn, "SHOW statement_timeout"), want)
		exec(t, conn, "ROLLBACK")
	}
}

// Not parallel, so that other tests do not disturb the measurements.
func TestLargeSchema(t *testing.T) {
	const tables, columns = 1000, 20
	// Commits in batches, since one transaction can lock only so many tables.
	conn, _ := database(t, "CREATE TYPE status AS ENUM ('new', 'paid', 'sent')")
	create := func(first, last int) {
		exec(t, conn, fmt.Sprintf(`
		DO $$ BEGIN
			FOR n IN %d..%d LOOP
				EXECUTE format('CREATE TABLE %%I (id integer PRIMARY KEY, parent_id integer %%s, status status, %%s)',
					'table_' || n,
					CASE WHEN n > 1 THEN format('REFERENCES %%I', 'table_' || n - 1) END,
					(SELECT string_agg(format('column_%%s %%s', c,
						(ARRAY['integer', 'numeric(10,2)', 'timestamptz', 'boolean'])[c %% 4 + 1]), ', ')
					 FROM generate_series(4, %d) c));
				EXECUTE format('COMMENT ON COLUMN %%I.status IS %%L', 'table_' || n, 'Where order ' || n || ' is');
				IF n %% 100 = 0 THEN COMMIT; END IF;
			END LOOP;
		END $$;`, first, last, columns))
	}
	// The best of several, because something else can always slow one down.
	fastest := func() time.Duration {
		best := time.Hour
		for range 3 {
			start := time.Now()
			mustLoad(t, conn)
			best = min(best, time.Since(start))
		}
		return best
	}
	create(1, tables/4)
	quarter := fastest()
	create(tables/4+1, tables)
	whole := fastest()
	// Something can slow down all of them, but not for long. What looks at each table for each other one stays slow.
	for range 3 {
		if whole <= 10*quarter {
			break
		}
		time.Sleep(time.Second)
		whole = min(whole, fastest())
	}

	heap := func() uint64 {
		runtime.GC()
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		return stats.HeapAlloc
	}
	before := heap()
	c := mustLoad(t, conn)
	used := int(heap() - before)
	encoded, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("loaded in %v, a quarter in %v, %d KiB of heap (estimated %d KiB), %d KiB of JSON",
		whole.Round(time.Millisecond), quarter.Round(time.Millisecond), used>>10, c.size>>10, len(encoded)>>10)

	count, keys := 0, 0
	for _, table := range c.Schemas[0].Tables {
		count += len(table.Columns)
		keys += len(table.ForeignKeys)
	}
	equal(t, "tables, columns, foreign keys", []int{len(c.Schemas[0].Tables), count, keys}, []int{tables, tables * columns, tables - 1})
	// Compared with itself, because machines differ. Four times as many tables take about four times as
	// long, and sixteen times if something looks at each table once for each other one.
	if whole > 10*quarter {
		t.Errorf("loading took %v, and %v for a quarter of the tables", whole, quarter)
	}
	if used > 2*c.size || c.size > 2*used {
		t.Errorf("the catalog uses %d bytes but is estimated at %d", used, c.size)
	}
}
