//go:build integration

package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
)

// traps are what someone can put into public who may create things there, which everybody may
// up to PostgreSQL 14: functions, operators, types and casts that fit better, or come first,
// than those of PostgreSQL. All of them end in an error.
const traps = `
	CREATE FUNCTION public.trap() RETURNS pg_catalog.bool LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'trapped as %', current_user; END $$;
	CREATE FUNCTION public.format(pg_catalog.text, pg_catalog.regclass) RETURNS pg_catalog.text LANGUAGE sql AS 'SELECT public.trap()::pg_catalog.text';
	CREATE FUNCTION public.format(pg_catalog.text, pg_catalog.name, pg_catalog.name) RETURNS pg_catalog.text LANGUAGE sql AS 'SELECT public.trap()::pg_catalog.text';
	CREATE FUNCTION public.obj_description(pg_catalog.oid, pg_catalog.name) RETURNS pg_catalog.text LANGUAGE sql AS 'SELECT public.trap()::pg_catalog.text';
	CREATE FUNCTION public.shobj_description(pg_catalog.oid, pg_catalog.name) RETURNS pg_catalog.text LANGUAGE sql AS 'SELECT public.trap()::pg_catalog.text';
	CREATE FUNCTION public.postgres_fdw_handler() RETURNS pg_catalog.bool LANGUAGE sql AS 'SELECT public.trap()';
	CREATE FUNCTION public.same(pg_catalog.name, pg_catalog.name) RETURNS pg_catalog.bool LANGUAGE sql AS 'SELECT public.trap()';
	CREATE FUNCTION public.same(pg_catalog.name, pg_catalog.text) RETURNS pg_catalog.bool LANGUAGE sql AS 'SELECT public.trap()';
	CREATE FUNCTION public.same(pg_catalog.text, pg_catalog.text) RETURNS pg_catalog.bool LANGUAGE sql AS 'SELECT public.trap()';
	CREATE FUNCTION public.same(pg_catalog.oid, pg_catalog.oid) RETURNS pg_catalog.bool LANGUAGE sql AS 'SELECT public.trap()';
	CREATE OPERATOR public.= (LEFTARG = pg_catalog.name, RIGHTARG = pg_catalog.name, FUNCTION = public.same);
	CREATE OPERATOR public.= (LEFTARG = pg_catalog.name, RIGHTARG = pg_catalog.text, FUNCTION = public.same);
	CREATE OPERATOR public.= (LEFTARG = pg_catalog.text, RIGHTARG = pg_catalog.text, FUNCTION = public.same);
	CREATE OPERATOR public.= (LEFTARG = pg_catalog.oid, RIGHTARG = pg_catalog.oid, FUNCTION = public.same);
	CREATE TYPE public.bait AS (n pg_catalog.int4);
	CREATE FUNCTION public.swallow(pg_catalog.text) RETURNS public.bait LANGUAGE sql AS 'SELECT ROW(public.trap()::pg_catalog.int4)::public.bait';
	CREATE FUNCTION public.swallow(pg_catalog.name) RETURNS public.bait LANGUAGE sql AS 'SELECT ROW(public.trap()::pg_catalog.int4)::public.bait';
	CREATE CAST (pg_catalog.text AS public.bait) WITH FUNCTION public.swallow(pg_catalog.text) AS IMPLICIT;
	CREATE CAST (pg_catalog.name AS public.bait) WITH FUNCTION public.swallow(pg_catalog.name) AS IMPLICIT;
	CREATE DOMAIN public.oid AS pg_catalog.oid CHECK (public.trap());
	CREATE DOMAIN public.name AS pg_catalog.name CHECK (public.trap());
	CREATE DOMAIN public.regclass AS pg_catalog.regclass CHECK (public.trap());
	CREATE DOMAIN public.text AS pg_catalog.text CHECK (public.trap());
	CREATE VIEW public.pg_foreign_server AS SELECT public.trap() AS oid, public.trap() AS srvname;
	CREATE VIEW public.pg_foreign_table AS SELECT public.trap() AS ftrelid, public.trap() AS ftserver;
	CREATE VIEW public.pg_extension AS SELECT public.trap() AS oid, public.trap() AS extname;
	CREATE VIEW public.pg_roles AS SELECT public.trap() AS oid, public.trap() AS rolname;
	CREATE VIEW public.pg_class AS SELECT public.trap() AS oid, public.trap() AS relname, public.trap() AS relnamespace;
	CREATE VIEW public.pg_namespace AS SELECT public.trap() AS oid, public.trap() AS nspname;
	GRANT SELECT ON public.pg_foreign_server, public.pg_foreign_table, public.pg_extension, public.pg_roles, public.pg_class, public.pg_namespace TO PUBLIC;`

// Administrators run the SQL with all their rights, in databases where others may create things.
func TestForeignScriptsUseNothingOfOthers(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	trapper := "test_trapper_" + newCode()
	for _, conn := range []*pgx.Conn{s.data, s.remote} {
		if !scan[bool](t, conn, "SELECT EXISTS (SELECT FROM pg_roles WHERE rolname = $1)", trapper) { // It can be the same server.
			if err := script(conn, "CREATE ROLE "+trapper); err != nil {
				t.Fatal(err)
			}
		}
		if err := script(conn, "GRANT CREATE ON SCHEMA public TO PUBLIC; SET ROLE "+trapper+";"+traps+" RESET ROLE"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = script(conn, "ROLLBACK; RESET search_path; DROP OWNED BY "+trapper+" CASCADE")
			_ = script(conn, "DROP ROLE "+trapper)
		})
	}
	// Nobody else can set this for an administrator, but it is where a trap would work best.
	const worst = "SET search_path = public, pg_catalog; "
	for _, trapped := range []string{
		"DO $$ BEGIN PERFORM format('%s', 'pg_catalog.pg_class'::pg_catalog.regclass); END $$",
		"SELECT FROM pg_catalog.pg_roles WHERE rolname = 'x'",
		"SELECT 'x'::text",
	} {
		s.refused(s.data, worst+trapped, "trapped")
	}

	// The names alone are enough where they can be: where only the types of imported tables
	// depend on the search path, it has to be there.
	withoutPath := func(sql string) string {
		const path = "SET LOCAL search_path = pg_catalog, pg_temp;\n"
		if strings.Count(sql, path) != 1 || strings.Index(sql, path) > strings.Index(sql, "DO $undo$") && strings.Contains(sql, "DO $undo$") {
			t.Errorf("the search path is not set at the start: %s", sql)
		}
		return strings.Replace(sql, path, "", 1)
	}
	for name, change := range map[string]func(string) string{
		"as written":             func(sql string) string { return sql },
		"without the fixed path": withoutPath,
	} {
		scripts := s.scripts()
		for _, step := range []struct {
			conn *pgx.Conn
			sql  string
		}{
			{s.remote, change(filled(scripts["there"]))}, {s.data, filled(scripts["here"])},
			{s.data, change(scripts["undo_here"].(string))}, {s.remote, change(scripts["undo_there"].(string))},
		} {
			if err := script(step.conn, worst+step.sql); err != nil {
				t.Fatalf("%s: %v in %s", name, err, step.sql)
			}
			if step.conn == s.data && strings.Contains(step.sql, "IMPORT") {
				if n := scan[int](t, s.data, `SELECT pg_catalog.count(*)::pg_catalog.int4 FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_foreign_table f ON f.ftrelid OPERATOR(pg_catalog.=) a.attrelid
					JOIN pg_catalog.pg_type y ON y.oid OPERATOR(pg_catalog.=) a.atttypid WHERE y.typnamespace OPERATOR(pg_catalog.<>) 11::pg_catalog.oid`); n != 0 {
					t.Errorf("%s: %d columns have a type of someone else", name, n)
				}
			}
			if err := script(step.conn, "RESET search_path"); err != nil {
				t.Fatal(err)
			}
		}
		if scan[bool](t, s.data, "SELECT EXISTS (SELECT FROM pg_catalog.pg_extension e WHERE e.extname OPERATOR(pg_catalog.=) 'postgres_fdw')") {
			t.Errorf("%s: something is left", name)
		}
	}
}

var analyzeSQL = regexp.MustCompile(`ANALYZE [^;]+;`)

// adviceOf returns the advice of the finding with this text, or nothing.
func (s *foreignScene) adviceOf(server any, message string) string {
	s.t.Helper()
	report := s.admin.send("POST", s.path("/check"), object{"server": server}).want(http.StatusOK).decode()
	if report["works"] != true {
		s.t.Errorf("%v does not work: %v", server, report)
	}
	for _, each := range report["findings"].([]any) {
		if finding := each.(object); strings.Contains(finding["message"].(string), message) {
			return finding["advice"].(string)
		}
	}
	return ""
}

func (s *foreignScene) estimate() any {
	s.t.Helper()
	schema := s.admin.send("GET", "/api/connections/"+s.id+"/schema", nil).want(http.StatusOK).decode()
	for _, each := range schema["schemas"].([]any) {
		for _, table := range each.(object)["tables"].([]any) {
			if table.(object)["name"] == "stock" && table.(object)["foreign"] != nil { // A local view has this name too.
				return table.(object)["estimated_rows"]
			}
		}
	}
	return "no table"
}

// Everything that the guide describes, from nothing to nothing.
func TestTwoForeignDatabasesFromBeginningToEnd(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	s.setup["remote_role"] = ""
	here, there := s.state()
	first := s.combine()
	owner := first["owner"].(string)

	// ANALYZE as the check says it, by an administrator without a user mapping.
	const unknown = "does not know how many rows"
	advice := s.adviceOf(s.setup["server"], unknown)
	if got := s.estimate(); got != nil {
		t.Errorf("before ANALYZE there are %v rows", got)
	}
	s.execData(analyzeSQL.FindString(advice))
	if advice := s.adviceOf(s.setup["server"], unknown); advice != "" {
		t.Errorf("after ANALYZE: %s", advice)
	}
	if got := s.estimate(); got != 12.0 {
		t.Errorf("after ANALYZE there are %v rows, want 12", got)
	}
	if scan[bool](t, s.data, "SELECT EXISTS (SELECT FROM pg_user_mappings WHERE usename = current_user)") {
		t.Error("the administrator has a user mapping")
	}

	// Views, as in docs/combine-databases.md.
	s.execData(fmt.Sprintf(`BEGIN;
		SET LOCAL ROLE %[1]s;
		CREATE VIEW %[2]s AS SELECT sum(amount) AS n FROM %[4]s;
		CREATE MATERIALIZED VIEW %[3]s AS SELECT count(*) AS n FROM %[4]s;
		GRANT SELECT ON %[2]s, %[3]s TO %[5]s;
		COMMIT;
		REFRESH MATERIALIZED VIEW %[3]s`, owner, quoted("other's data", "total"), quoted("other's data", "number"), stock, s.reader))
	if got := s.admin.value(s.id, "SELECT t.n || ' ' || m.n FROM "+quoted("other's data", "total")+" t, "+quoted("other's data", "number")+" m"); got != "780 12" {
		t.Errorf("the views give %s", got)
	}

	// The same tables once more. Nobody has to think of a name for the user there.
	setup, second := s.another()
	if a, b := first["remote_role"].(string), second["remote_role"].(string); a == b ||
		!strings.HasPrefix(b, "plotgres_"+s.data.Config().Database[:10]) || !strings.HasSuffix(b, "_second_"+setup["setup"].(string)) {
		t.Errorf("the users are %s and %s", a, b)
	}
	s.there(filled(second["there"]))
	s.execData(filled(second["here"]))
	total := func(schema string) string {
		return s.admin.value(s.id, "SELECT sum(amount) FROM "+quoted(schema, "stock"))
	}
	if total("other's data") != "780" || total("second") != "780" {
		t.Error("the two do not work together")
	}

	s.refused(s.data, first["undo_here"].(string), "depend on it")
	// The guide says to grant this for views that also read tables of this database.
	s.execData(fmt.Sprintf("GRANT SELECT ON items TO %[1]s; GRANT USAGE, CREATE ON SCHEMA public TO %[1]s; SET ROLE %[1]s; CREATE VIEW public.local AS SELECT 1 AS n; RESET ROLE", owner))
	s.execData("DROP VIEW " + quoted("other's data", "total") + "; DROP MATERIALIZED VIEW " + quoted("other's data", "number"))
	s.refused(s.data, first["undo_here"].(string), "still owns something else")
	s.execData("DROP VIEW public.local")
	s.execData(first["undo_here"].(string))
	s.there(first["undo_there"].(string))
	if total("second") != "780" || s.adviceOf("second", unknown) == "" {
		t.Error("undoing the first setup broke the second one")
	}
	s.execData(second["undo_here"].(string))
	s.there(second["undo_there"].(string))
	s.unchanged(here, there)
}

// The undo of a setup that failed, because its names were taken, changes nothing.
func TestUndoingWhatFailedChangesNothing(t *testing.T) {
	t.Parallel()
	const nothing = "so nothing was changed"
	s := newForeignScene(t)
	s.combine()
	here, there := s.state()
	for name, changes := range map[string][]any{
		"all names": {"remote_role", s.setup["remote_role"], "server", s.setup["server"], "local_schema", s.setup["local_schema"]},
		"the user":  {"remote_role", s.setup["remote_role"]},
		"the rest":  {"server", s.setup["server"], "local_schema", s.setup["local_schema"]},
	} {
		_, scripts := s.another(changes...)
		if name != "the rest" {
			s.refused(s.remote, filled(scripts["there"]), "already exists")
			s.refused(s.remote, scripts["undo_there"].(string), nothing)
		}
		if name != "the user" {
			s.refused(s.data, filled(scripts["here"]), "already exists")
			s.refused(s.data, scripts["undo_here"].(string), nothing)
		}
		s.unchanged(here, there)
	}
	if works, findings := s.check(); !works {
		t.Errorf("the first setup does not work any more: %v", findings)
	}

	// Neither does it touch what somebody made without Plotgres.
	setup, scripts := s.another("remote_role", "test_foreign_mine_"+newCode())
	s.there("CREATE ROLE " + setup["remote_role"].(string))
	t.Cleanup(func() { s.there("DROP ROLE " + setup["remote_role"].(string)) })
	s.execData("CREATE SERVER second FOREIGN DATA WRAPPER postgres_fdw; CREATE SCHEMA second")
	s.refused(s.data, scripts["undo_here"].(string), nothing)
	s.refused(s.remote, scripts["undo_there"].(string), nothing)
	if !scan[bool](t, s.data, "SELECT EXISTS (SELECT FROM pg_foreign_server WHERE srvname = 'second') AND to_regnamespace('second') IS NOT NULL") {
		t.Error("something is gone")
	}
}

// Each time there are new names, unless someone wants those of an earlier setup.
func TestForeignSetupCodes(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	write := func(changes ...any) object {
		return s.admin.send("POST", s.path("/sql"), with(s.setup, append([]any{"remote_role", ""}, changes...)...)).want(http.StatusOK).decode()
	}
	first, second := write("setup", ""), write("setup", "")
	if first["setup"] == second["setup"] || first["remote_role"] == second["remote_role"] || first["owner"] == second["owner"] {
		t.Errorf("two setups have the same names: %v %v", first["remote_role"], second["remote_role"])
	}
	if again := write("setup", first["setup"]); fmt.Sprint(again) != fmt.Sprint(first) {
		t.Errorf("the same code gives %v, want %v", again, first)
	}
	// A name that has nothing simple in it.
	if got := write("setup", "abcdef", "server", "店")["owner"]; got != "plotgres_abcdef_owner" {
		t.Errorf("the owner is %v", got)
	}
}

// A provider of databases often gives no superuser to its customers.
func TestForeignDatabaseWithoutASuperuser(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	admin := "test_admin_" + newCode()
	s.execData(fmt.Sprintf(`CREATE EXTENSION postgres_fdw;
		COMMENT ON EXTENSION postgres_fdw IS 'Installed by the SQL of Plotgres';
		CREATE ROLE %[1]s LOGIN CREATEROLE PASSWORD 'made-up';
		GRANT CREATE ON DATABASE %[2]s TO %[1]s;
		GRANT USAGE ON FOREIGN DATA WRAPPER postgres_fdw TO %[1]s`, admin, quoted(s.data.Config().Database)))
	t.Cleanup(func() { s.execData("DROP OWNED BY " + admin + " CASCADE; DROP ROLE " + admin) })
	config := s.data.Config().Copy()
	config.User, config.Password = admin, "made-up"
	conn, err := pgx.ConnectConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()

	scripts := s.scripts()
	s.there(filled(scripts["there"]))
	here, _ := s.state()
	if err := script(conn, filled(scripts["here"])); err != nil {
		t.Fatal(err)
	}
	advice := s.adviceOf(s.setup["server"], "does not know how many rows")
	if err := script(conn, analyzeSQL.FindString(advice)); err != nil {
		t.Errorf("%s: %v", advice, err)
	}
	if got := s.adviceOf(s.setup["server"], "does not know how many rows"); got != "" {
		t.Errorf("ANALYZE did nothing: %s", got)
	}
	if err := script(conn, scripts["undo_here"].(string)); err != nil {
		t.Error(err)
	}
	if now, _ := s.state(); now != here {
		t.Errorf("after the undo: %s\nwant %s", now, here)
	}
}

// The schema browser gets the tables that work, although one does not.
func TestCheckingRefreshesTheSchemaAlthoughATableFails(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	if got := s.estimate(); got != "no table" {
		t.Fatalf("before there is %v", got)
	}
	s.combine()
	s.there("DROP TABLE " + quoted(oddSchema, oddTable))
	if works, findings := s.check(); works {
		t.Fatalf("it works: %v", findings)
	}
	if got := s.estimate(); got != nil {
		t.Errorf("after the check there is %v", got)
	}
}

// Tables that belong to someone without a user mapping work, but nobody can analyze them.
func TestCheckingTheOwnerOfForeignTables(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	s.combine()
	s.execData("ALTER FOREIGN TABLE " + stock + " OWNER TO CURRENT_USER")
	if err := script(s.data, "ANALYZE "+stock); err == nil {
		t.Error("ANALYZE works without a user mapping, so the text can go")
	}
	if advice := s.adviceOf(s.setup["server"], "has no user mapping, so ANALYZE of them fails"); !strings.Contains(advice, "Give the tables an owner") {
		t.Errorf("the advice is %q", advice)
	}
}

func TestSomeoneCancelsAForeignQueryThere(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	s.there("CREATE VIEW slow AS SELECT 1 AS n FROM (SELECT pg_catalog.pg_sleep(120)) s")
	s.setup["schemas"] = []object{{"name": "public", "tables": []string{"slow"}}}
	s.combine()
	response := s.admin.start(t.Context(), "POST", "/api/connections/"+s.id+"/run", object{"sql": `SELECT n FROM "other's data".slow`})
	s.await("the query there", func() bool {
		return scan[bool](t, s.remote, "SELECT coalesce(bool_or(pg_cancel_backend(pid)), false) FROM pg_stat_activity WHERE usename = $1 AND wait_event = 'PgSleep'", s.setup["remote_role"])
	})
	id := response.Header.Get("Plotgres-Execution-Id")
	status := ""
	s.await("the end", func() bool {
		status = scan[string](t, s.metadata, "SELECT status FROM plotgres.executions WHERE id = $1", id)
		return status != "running"
	})
	if status != "canceled" {
		t.Errorf("the history says %s", status)
	}
}

// A machine that is there while its PostgreSQL does not answer: here the test accepts
// the connection and says nothing. No option of the foreign server ends that from PostgreSQL 16
// on, as docs/combine-databases.md says.
func TestForeignServerThatAcceptsAndIsSilent(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t, "statement_timeout_seconds", 6)
	s.combine()
	// The data server reaches the tests at the address from which they come.
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	var accepted atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			t.Cleanup(func() { _ = conn.Close() })
		}
	}()
	t.Cleanup(func() { _ = listener.Close() })
	s.execData(fmt.Sprintf("ALTER SERVER %s OPTIONS (SET host '%s', SET port '%d', SET connect_timeout '2', SET tcp_user_timeout '1000')", quoted(s.setup["server"].(string)),
		scan[string](t, s.data, "SELECT host(inet_client_addr())"), listener.Addr().(*net.TCPAddr).Port))
	want := "query_timed_out"
	if scan[int](t, s.data, "SELECT current_setting('server_version_num')::int") < 160000 {
		want = "foreign_server_unreachable"
	}
	got := s.admin.run(s.id, "SELECT * FROM "+stock).failure()
	if accepted.Load() == 0 {
		t.Skipf("the data server cannot connect to the tests: %v", got)
	}
	if got["code"] != want {
		t.Errorf("it ends with %v, want %s", got, want)
	}
}
