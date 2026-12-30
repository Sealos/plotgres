//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testdb"
)

const (
	foreignPassword = "made-up 'secret' \\ for the other side"
	oddSchema       = `Lager "Süd"`
	oddTable        = `Wünsche's "2025"`
	oddColumn       = `wie\viel "Stück"?`
)

// foreignScene is a connection and another database, which are combined with the SQL that
// Plotgres writes. The two servers can have different versions.
type foreignScene struct {
	*api
	id     string // of the connection
	other  testdb.Foreign
	remote *pgx.Conn // a superuser there
	setup  object
	more   []string // the codes of other setups
}

func newForeignScene(t *testing.T, changes ...any) *foreignScene {
	t.Helper()
	a := newAPI(t)
	a.createItems()
	s := &foreignScene{api: a, other: testdb.NewForeign(t)}
	s.remote = connect(t, s.other.URL)
	s.there(`
		CREATE TABLE stock (item_id int PRIMARY KEY, amount int NOT NULL);
		INSERT INTO stock SELECT n, n * 10 FROM generate_series(1, 12) n;
		CREATE TABLE salaries (amount int);
		CREATE SCHEMA ` + quoted(oddSchema) + `;
		CREATE TABLE ` + quoted(oddSchema, oddTable) + ` (item_id bigint, ` + quoted(oddColumn) + ` text);
		INSERT INTO ` + quoted(oddSchema, oddTable) + ` VALUES (3, 'drei')`)
	s.id = a.connection(changes...)
	code := newCode()
	role := "test_foreign_" + code
	s.setup = object{
		"setup": code,
		"host":  s.other.Host, "port": s.other.Port, "database": s.other.Name, "tls_mode": "disable", "certificate_file": "",
		"remote_role": role, "server": `The "other" one`, "local_schema": `other's data`,
		"schemas": []object{{"name": "public", "tables": []string{"stock"}}, {"name": oddSchema, "tables": []string{}}},
	}
	t.Cleanup(func() {
		a.execData("DROP SERVER IF EXISTS " + quoted(`The "other" one`) + " CASCADE")
		s.forget(code)
	})
	return s
}

func newCode() string { return strings.ToLower(rand.Text())[:10] }

// forget removes the users of a setup, whatever a test left of it.
func (s *foreignScene) forget(code string) {
	s.t.Helper()
	each := func(statement string) string {
		return `ROLLBACK; RESET search_path; DO $$ DECLARE r record; BEGIN
			FOR r IN SELECT rolname FROM pg_roles WHERE rolname ~ '_` + code + `(_owner)?$' LOOP
				EXECUTE format('` + statement + `', r.rolname);
			END LOOP;
		END $$`
	}
	// Both databases can be on the same server, and then a user can own something in each.
	for _, statement := range []string{"DROP OWNED BY %I CASCADE", "DROP ROLE %I"} {
		s.execData(each(statement))
		s.there(each(statement))
	}
}

// another writes the SQL for a second setup with the same other database.
func (s *foreignScene) another(changes ...any) (setup, scripts object) {
	s.t.Helper()
	code := newCode()
	setup = with(s.setup, append([]any{"setup", code, "remote_role", "", "server", "second", "local_schema", "second"}, changes...)...)
	s.more = append(s.more, code)
	s.t.Cleanup(func() { s.forget(code) })
	return setup, s.admin.send("POST", s.path("/sql"), setup).want(http.StatusOK).decode()
}

// refused runs SQL that has to fail, and ends its transaction.
func (s *foreignScene) refused(conn *pgx.Conn, sql, why string) {
	s.t.Helper()
	if err := script(conn, sql); err == nil || !strings.Contains(err.Error(), why) {
		s.t.Errorf("%v, want %q", err, why)
	}
	if err := script(conn, "ROLLBACK"); err != nil {
		s.t.Error(err)
	}
}

func quoted(names ...string) string { return pgx.Identifier(names).Sanitize() }

func script(conn *pgx.Conn, sql string) error {
	_, err := conn.PgConn().Exec(context.Background(), sql).ReadAll()
	return err
}

func (s *foreignScene) there(sql string) {
	s.t.Helper()
	if err := script(s.remote, sql); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *foreignScene) path(rest string) string {
	return "/api/connections/" + s.id + "/foreign-servers" + rest
}

func (s *foreignScene) scripts() object {
	s.t.Helper()
	return s.admin.send("POST", s.path("/sql"), s.setup).want(http.StatusOK).decode()
}

// filled is a script after someone put the password into it.
func filled(sql any) string {
	return strings.ReplaceAll(sql.(string), "<password>", "E'"+strings.NewReplacer("'", "''", `\`, `\\`).Replace(foreignPassword)+"'")
}

// combine runs the SQL as an administrator of the databases would.
func (s *foreignScene) combine() object {
	s.t.Helper()
	scripts := s.scripts()
	s.there(filled(scripts["there"]))
	s.execData(filled(scripts["here"]))
	return scripts
}

func (s *foreignScene) check() (works bool, findings []string) {
	s.t.Helper()
	report := s.admin.send("POST", s.path("/check"), object{"server": s.setup["server"]}).want(http.StatusOK).decode()
	for _, each := range report["findings"].([]any) {
		finding := each.(object)
		findings = append(findings, fmt.Sprint(finding["state"], ": ", finding["message"]))
	}
	return report["works"].(bool), findings
}

const stock = `"other's data".stock`

// sessionsThere counts what the queries of the connection do on the other server now.
func (s *foreignScene) sessionsThere() int {
	s.t.Helper()
	return scan[int](s.t, s.remote, "SELECT count(*) FROM pg_stat_activity WHERE usename = $1", s.setup["remote_role"])
}

func TestForeignDatabase(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	if works, findings := s.check(); works || len(findings) != 1 || !strings.Contains(findings[0], "not installed") {
		t.Errorf("before: %v %v", works, findings)
	}

	scripts := s.scripts()
	// Without a password they are refused as a whole, so that nobody gets a user with a
	// password that everyone can read here.
	if script(s.remote, scripts["there"].(string)) == nil || script(s.data, scripts["here"].(string)) == nil {
		t.Error("PostgreSQL accepts the placeholder")
	}
	_, _ = script(s.remote, "ROLLBACK"), script(s.data, "ROLLBACK")
	if scan[bool](t, s.remote, "SELECT EXISTS (SELECT FROM pg_roles WHERE rolname = $1)", s.setup["remote_role"]) ||
		scan[bool](t, s.data, "SELECT EXISTS (SELECT FROM pg_foreign_server)") {
		t.Error("the refused SQL left something behind")
	}

	s.combine()
	works, findings := s.check()
	if !works || slices.ContainsFunc(findings, func(f string) bool { return strings.HasPrefix(f, "failed") }) ||
		!slices.Contains(findings, "ok: One row was read from 2 tables.") {
		t.Errorf("after: %v %v", works, findings)
	}

	// SQL that joins both databases, also names that need quotes.
	if got := s.admin.value(s.id, "SELECT string_agg(i.id || ' ' || s.amount, ', ' ORDER BY i.id) FROM items i JOIN "+stock+" s ON s.item_id = i.id WHERE i.id < 3"); got != "1 10, 2 20" {
		t.Errorf("the join gives %q", got)
	}
	if got := s.admin.value(s.id, "SELECT "+quoted(oddColumn)+" FROM "+quoted("other's data", oddTable)+" JOIN items ON items.id = item_id"); got != "drei" {
		t.Errorf("odd names give %q", got)
	}
	// Tables that nobody chose stay away, on both sides.
	if r := s.admin.run(s.id, `SELECT * FROM "other's data".salaries`); r.failure() == nil {
		t.Error("the table that was not chosen is there")
	}
	if scan[bool](t, s.remote, "SELECT has_table_privilege($1, 'salaries', 'SELECT')", s.setup["remote_role"]) {
		t.Error("the user there can read more than what was chosen")
	}
	// Nothing stays open on the other server.
	s.await("the end of the sessions there", func() bool { return s.sessionsThere() == 0 })
}

func TestForeignTablesInTheSchemaAndBuilder(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	s.combine()
	editor := s.person("Editor", server.RoleEditor)
	s.grant(s.id, editor, access.Explore)

	path := "/api/connections/" + s.id + "/schema"
	schema := s.admin.send("GET", path, nil).want(http.StatusOK).decode()
	want := object{"server": s.setup["server"], "schema": "public", "table": "stock"}
	source := func(schema object) (found any) {
		for _, each := range schema["schemas"].([]any) {
			for _, table := range each.(object)["tables"].([]any) {
				if table.(object)["name"] == "stock" && table.(object)["foreign"] != nil { // A local view has this name too.
					found = table.(object)["foreign"]
				}
			}
		}
		return found
	}
	if got := source(schema); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the source is %v, want %v", got, want)
	}
	servers, _ := json.Marshal(schema["foreign_servers"])
	if got := string(servers); got != fmt.Sprintf(`[{"database":"%s","host":"%s","name":"The \"other\" one","port":"%d"}]`, s.other.Name, s.other.Host, s.other.Port) {
		t.Errorf("the servers are %s", got)
	}
	// Someone who may only explore learns no address, and nobody a password or a user.
	for _, method := range []string{"GET " + path, "POST " + path + "/refresh"} {
		method, path, _ := strings.Cut(method, " ")
		answer := editor.send(method, path, nil).want(http.StatusOK)
		if fmt.Sprint(source(answer.decode())) != fmt.Sprint(want) || strings.Contains(answer.body, s.other.Host) || strings.Contains(answer.body, "foreign_servers") {
			t.Errorf("%s shows %s", method, answer.body)
		}
	}
	all, _ := json.Marshal(schema)
	if strings.Contains(string(all), "made-up") || strings.Contains(string(all), s.setup["remote_role"].(string)) {
		t.Errorf("the schema has the user mapping: %s", all)
	}

	// The builder suggests the join by its names, and it works.
	definition := object{"source": items, "columns": []object{column("items", "id")}}
	choices := editor.send("POST", "/api/connections/"+s.id+"/builder/choices", object{"definition": definition}).want(http.StatusOK).decode()
	var guess object
	for _, each := range choices["joins"].([]any) {
		if join := each.(object); join["join"].(object)["table"] == "stock" {
			guess = join
		}
	}
	if guess == nil || guess["foreign_key"] != "" || guess["multiplies_rows"] != true {
		t.Fatalf("the suggestion is %v among %v", guess, choices["joins"])
	}
	definition["joins"] = []any{guess["join"]}
	definition["columns"] = []object{column("stock", "amount", "aggregate", "sum")}
	r := parse(t, editor.send("POST", "/api/connections/"+s.id+"/builder/run", object{"definition": definition}).want(http.StatusOK).body)
	if r.failure() != nil || len(r.rows) != 1 || *r.rows[0][0] != "780" {
		t.Errorf("the built question gives %v %v", r.rows, r.last)
	}
}

// state is what both databases have, and the users of setups. An empty list of privileges and
// that of the owner mean the same.
func (s *foreignScene) state() (here, there string) {
	s.t.Helper()
	const state = `SELECT concat_ws(' | ',
		(SELECT string_agg(extname, ',' ORDER BY extname) FROM pg_extension),
		(SELECT string_agg(nspname || coalesce(nullif(nspacl, acldefault('n', nspowner))::text, ''), ',' ORDER BY nspname) FROM pg_namespace WHERE nspname !~ '^pg_'),
		(SELECT string_agg(relname || coalesce(nullif(relacl, acldefault('r', relowner))::text, ''), ',' ORDER BY relname) FROM pg_class WHERE relnamespace::regnamespace::text !~ '^(pg_|information_schema)'),
		(SELECT string_agg(srvname, ',') FROM pg_foreign_server), (SELECT count(*) FROM pg_user_mappings),
		(SELECT string_agg(proname, ',' ORDER BY proname) FROM pg_proc WHERE pronamespace = 'public'::regnamespace),
		(SELECT count(*) FROM pg_proc WHERE proname ~ '^postgres_fdw'),
		(SELECT string_agg(rolname, ',' ORDER BY rolname) FROM pg_roles WHERE rolname ~ ('_(' || $1 || ')(_owner)?$')))`
	return scan[string](s.t, s.data, state, s.codes()), scan[string](s.t, s.remote, state, s.codes())
}

func (s *foreignScene) codes() string {
	return strings.Join(append(s.more, s.setup["setup"].(string)), "|")
}

func (s *foreignScene) unchanged(here, there string) {
	s.t.Helper()
	nowHere, nowThere := s.state()
	if nowHere != here {
		s.t.Errorf("here: %s\nwant %s", nowHere, here)
	}
	if nowThere != there {
		s.t.Errorf("there: %s\nwant %s", nowThere, there)
	}
}

func TestUndoingForeignDatabase(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	s.execData("CREATE SCHEMA mine")
	here, there := s.state()
	scripts := s.combine()
	if a, b := s.state(); a == here || b == there {
		t.Fatal("the comparison sees no difference")
	}

	// A view that somebody made later must not disappear without a word.
	s.execData("CREATE VIEW mine.stock AS SELECT * FROM " + stock)
	if err := script(s.data, scripts["undo_here"].(string)); err == nil || !strings.Contains(err.Error(), "depend on it") {
		t.Errorf("undoing with a view: %v", err)
	}
	s.execData("ROLLBACK")
	s.execData("DROP VIEW mine.stock")
	// Nor may a database that was added later keep this one from being undone.
	s.execData("BEGIN; CREATE SERVER later FOREIGN DATA WRAPPER postgres_fdw")
	s.execData(strings.NewReplacer("BEGIN;\n", "", "COMMIT;", "").Replace(scripts["undo_here"].(string)))
	if !scan[bool](t, s.data, "SELECT EXISTS (SELECT FROM pg_extension WHERE extname = 'postgres_fdw') AND count(*) = 1 FROM pg_foreign_server") {
		t.Error("undoing one database changed another")
	}
	s.execData("ROLLBACK")
	s.execData(scripts["undo_here"].(string))
	s.there(scripts["undo_there"].(string))
	s.unchanged(here, there)
	// It can be done again, and a present extension stays.
	s.execData("CREATE EXTENSION postgres_fdw")
	scripts = s.combine()
	s.execData(scripts["undo_here"].(string))
	if !scan[bool](t, s.data, "SELECT EXISTS (SELECT FROM pg_extension WHERE extname = 'postgres_fdw')") {
		t.Error("undoing removed an extension that was there before")
	}
}

// A read-only transaction here makes the one on the other server read-only only from PostgreSQL 19 on.
// The user that Plotgres writes for the other server does it with every version.
func TestForeignDatabaseStaysAsItIs(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	s.there(`
		CREATE SEQUENCE counter;
		CREATE FUNCTION count_up() RETURNS bigint LANGUAGE sql SECURITY DEFINER AS $$ SELECT pg_catalog.nextval('public.counter') $$;
		CREATE VIEW counted AS SELECT public.count_up() AS n;`)
	s.setup["schemas"] = []object{{"name": "public", "tables": []string{"stock", "counted"}}}
	s.combine()
	used := func() bool { return scan[bool](t, s.remote, "SELECT is_called FROM counter") }
	read := func() object { return s.admin.run(s.id, `SELECT n FROM "other's data".counted`).failure() }

	if f := read(); f == nil || f["code"] != "foreign_server_failed" || f["sqlstate"] != "25006" || used() {
		t.Errorf("with the user of Plotgres: %v, changed: %t", f, used())
	}
	for _, sql := range []string{"INSERT INTO " + stock + " VALUES (99, 1)", "UPDATE " + stock + " SET amount = 0", "DELETE FROM " + stock} {
		if s.admin.run(s.id, sql).failure() == nil {
			t.Errorf("%s works", sql)
		}
	}
	s.there("ALTER ROLE " + s.setup["remote_role"].(string) + " RESET default_transaction_read_only")
	crosses := scan[int](t, s.data, "SELECT current_setting('server_version_num')::int") >= 190000
	if f := read(); (f != nil) != crosses || used() == crosses {
		t.Errorf("without the setting: %v, changed: %t", f, used())
	}
}

func TestStoppingForeignQueries(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t, "statement_timeout_seconds", 3)
	s.there(`
		CREATE FUNCTION wait() RETURNS int LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_catalog.pg_sleep(120); RETURN 1; END $$;
		CREATE VIEW slow AS SELECT public.wait() AS n;`)
	s.setup["schemas"] = []object{{"name": "public", "tables": []string{}}}
	s.combine()
	// It stops the query itself, not only the wait for it.
	const slow = `SELECT n FROM "other's data".slow`
	if f := s.admin.run(s.id, slow).failure(); f == nil || f["code"] != "query_timed_out" {
		t.Errorf("at the time limit: %v", f)
	}
	s.await("the end of the query there after the time limit", func() bool { return s.sessionsThere() == 0 })

	patient := s.connection("statement_timeout_seconds", 100)
	for how, stop := range map[string]func(incoming, context.CancelFunc){
		"cancelled": func(r incoming, _ context.CancelFunc) {
			s.admin.send("POST", "/api/executions/"+r.Header.Get("Plotgres-Execution-Id")+"/cancel", object{}).want(http.StatusNoContent)
		},
		"left": func(_ incoming, leave context.CancelFunc) { leave() },
	} {
		ctx, leave := context.WithCancel(t.Context())
		// The limit of the other side is for the first connection.
		s.there("ALTER ROLE " + s.setup["remote_role"].(string) + " SET statement_timeout = '100s'")
		response := s.admin.start(ctx, "POST", "/api/connections/"+patient+"/run", object{"sql": slow})
		s.await("the query there", func() bool {
			return scan[bool](t, s.remote, "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE usename = $1 AND wait_event = 'PgSleep')", s.setup["remote_role"])
		})
		stop(response, leave)
		s.await("the end of the query there after it was "+how, func() bool { return s.sessionsThere() == 0 })
		leave()
	}

	// The limit there works alone too, for when nobody can tell it to stop.
	s.there("ALTER ROLE " + s.setup["remote_role"].(string) + " SET statement_timeout = '1s'")
	if f := s.admin.run(patient, slow).failure(); f == nil || f["code"] != "foreign_server_timed_out" {
		t.Errorf("at the limit there: %v", f)
	}
	if works, findings := s.check(); works || !strings.Contains(strings.Join(findings, "\n"), "other's data.slow: The other database stopped the query") {
		t.Errorf("the check says %v %v", works, findings)
	}
}

func TestForeignFailures(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	s.combine()
	writer, viewer := s.person("Writer", server.RoleEditor), s.person("Viewer", server.RoleViewer)
	s.grant(s.id, writer, access.SQL)
	s.grant(s.id, viewer, access.View)
	const sql = "SELECT sum(amount) FROM " + stock
	question := s.question(s.id, sql)
	role, name := s.setup["remote_role"].(string), quoted(s.setup["server"].(string))
	mapping := "USER MAPPING FOR " + s.reader + " SERVER " + name
	option := func(action string) string { return "ALTER SERVER " + name + " OPTIONS (" + action + ")" }

	for _, test := range []struct {
		name         string
		break_       func()
		code, advice string
		repair       func()
	}{
		{"port", func() { s.execData(option("SET port '1'")) }, "unreachable", "firewall", func() { s.execData(option(fmt.Sprintf("SET port '%d'", s.other.Port))) }},
		{"host", func() { s.execData(option("SET host 'nowhere.invalid'")) }, "unreachable", "firewall", func() { s.execData(option("SET host '" + s.other.Host + "'")) }},
		{"database", func() { s.execData(option("SET dbname 'nowhere'")) }, "no_database", "dbname", func() { s.execData(option("SET dbname '" + s.other.Name + "'")) }},
		{"encryption", func() { s.execData(option("SET sslmode 'require'")) }, "tls", "sslrootcert", func() { s.execData(option("SET sslmode 'disable'")) }},
		{"password", func() { s.there("ALTER ROLE " + role + " PASSWORD 'another'") }, "authentication", "pg_hba.conf", func() {
			s.there("ALTER ROLE " + role + " PASSWORD E'" + strings.NewReplacer("'", "''", `\`, `\\`).Replace(foreignPassword) + "'")
		}},
		{"connections", func() { s.there("ALTER ROLE " + role + " CONNECTION LIMIT 0") }, "too_many_connections", "CONNECTION LIMIT", func() { s.there("ALTER ROLE " + role + " CONNECTION LIMIT 10") }},
		{"column", func() { s.there("ALTER TABLE stock RENAME amount TO pieces") }, "table_changed", "DROP FOREIGN TABLE", func() { s.there("ALTER TABLE stock RENAME pieces TO amount") }},
		{"type", func() { s.there("ALTER TABLE stock ALTER amount TYPE text USING 'many'") }, "table_changed", "DROP FOREIGN TABLE", func() { s.there("ALTER TABLE stock ALTER amount TYPE int USING 1") }},
		{"table", func() { s.there("ALTER TABLE stock RENAME TO goods") }, "table_changed", "DROP FOREIGN TABLE", func() { s.there("ALTER TABLE goods RENAME TO stock") }},
		{"privilege", func() { s.there("REVOKE SELECT ON stock FROM " + role) }, "forbidden", "GRANT SELECT", func() { s.there("GRANT SELECT ON stock TO " + role) }},
		{"no password", func() { s.execData("ALTER " + mapping + " OPTIONS (DROP password)") }, "no_password", "password_required", func() {}},
		{"mapping", func() { s.execData("DROP " + mapping) }, "no_user_mapping", "", func() {}},
	} {
		test.break_()
		// The sum of a text is another error, so this one reads the values.
		query := sql
		if test.name == "type" {
			query = "SELECT amount FROM " + stock
		}
		f := s.admin.run(s.id, query).failure()
		if f == nil || f["code"] != "foreign_server_"+test.code || f["detail"] == nil {
			t.Errorf("%s: an administrator gets %v", test.name, f)
		}
		for _, p := range []*person{writer, viewer} {
			answer := p.send("POST", "/api/questions/"+question+"/run", object{})
			f := parse(t, answer.body).failure()
			if test.name != "type" && (f == nil || f["code"] != "foreign_server_"+test.code) {
				t.Errorf("%s: %s gets %v", test.name, p.email, f)
			}
			for _, detail := range []string{s.other.Host, role, s.reader, fmt.Sprint(s.other.Port)} {
				if strings.Contains(fmt.Sprint(f), detail) {
					t.Errorf("%s: %s learns %q: %v", test.name, p.email, detail, f)
				}
			}
		}
		report := s.admin.send("POST", s.path("/check"), object{"server": s.setup["server"]}).want(http.StatusOK)
		if report.decode()["works"] != false || !strings.Contains(report.body, test.advice) {
			t.Errorf("%s: the check says %s", test.name, report.body)
		}
		test.repair()
	}
	if logs := s.logs.String(); strings.Contains(logs, "made-up") {
		t.Error("the password is in the log")
	}
}

func TestForeignServerWarnings(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	s.combine()
	name := quoted(s.setup["server"].(string))
	s.execData("GRANT USAGE ON FOREIGN SERVER " + name + " TO " + s.reader + "; GRANT INSERT ON " + stock + " TO " + s.reader + `;
		ALTER SERVER ` + name + ` OPTIONS (DROP connect_timeout, DROP tcp_user_timeout, DROP keep_connections, DROP use_remote_estimate);
		CREATE USER MAPPING FOR PUBLIC SERVER ` + name)
	works, findings := s.check()
	all := strings.Join(findings, "\n")
	if !works {
		t.Errorf("it does not work: %s", all)
	}
	for _, want := range []string{"can read the password", "for PUBLIC", "may change the foreign tables", "is not verified", "_timeout", "keeps its connections", "joins can be slow"} {
		if !strings.Contains(all, "warning: ") || !strings.Contains(all, want) {
			t.Errorf("nothing says %q: %s", want, all)
		}
	}
	list := s.admin.send("GET", s.path(""), nil).want(http.StatusOK)
	servers := list.decode()["servers"].([]any)
	if len(servers) != 1 || servers[0].(object)["host"] != s.other.Host || servers[0].(object)["tables"] != 2.0 || strings.Contains(list.body, "made-up") {
		t.Errorf("the list is %s", list.body)
	}
}

// The check answers soon, also if the other server never does.
func TestCheckingAForeignServerThatIsSilent(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	s.combine()
	// An address for documentation, which leads nowhere. Some networks refuse it at once.
	s.execData("ALTER SERVER " + quoted(s.setup["server"].(string)) + " OPTIONS (SET host '192.0.2.1', SET connect_timeout '3', SET tcp_user_timeout '3000')")
	started := time.Now()
	works, findings := s.check()
	if works || !strings.Contains(strings.Join(findings, "\n"), "failed: The database server cannot reach the other database.") {
		t.Errorf("%v %v", works, findings)
	}
	if took := time.Since(started); took > 30*time.Second {
		t.Errorf("it took %s", took)
	}
}

func TestForeignSetupIsChecked(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	metadata := s.metadata.Config()
	for name, test := range map[string]struct {
		changes []any
		code    string
	}{
		"nothing chosen":         {[]any{"schemas", []object{}}, "invalid_schemas"},
		"same name twice":        {[]any{"schemas", []object{{"name": "a", "tables": []string{"t"}}, {"name": "b", "tables": []string{"t"}}}}, "invalid_schemas"},
		"line break":             {[]any{"schemas", []object{{"name": "a", "tables": []string{"t\nDROP TABLE x; --"}}}}, "invalid_schemas"},
		"line break in database": {[]any{"database", "x\nDROP TABLE x; --"}, "invalid_database"},
		"hidden direction":       {[]any{"server", "a\u202eb"}, "invalid_server"},
		"invisible character":    {[]any{"schemas", []object{{"name": "public", "tables": []string{"stock\u200b"}}}}, "invalid_schemas"},
		"table twice":            {[]any{"schemas", []object{{"name": "a", "tables": []string{"t", "t"}}}}, "invalid_schemas"},
		"code":                   {[]any{"setup", "x'; --"}, "invalid_setup"},
		"end of the other block": {[]any{"remote_role", "$undo$; DROP"}, "invalid_server"},
		"options in the host":    {[]any{"host", "db' , password 'x"}, "invalid_host"},
		"port":                   {[]any{"port", 0}, "invalid_port"},
		"tls":                    {[]any{"tls_mode", "prefer"}, "invalid_host"},
		"everyone":               {[]any{"remote_role", "public"}, "invalid_remote_role"},
		"end of the block":       {[]any{"local_schema", "$undo$; DROP"}, "invalid_server"},
		"system schema":          {[]any{"local_schema", "pg_temp"}, "invalid_local_schema"},
		"a Plotgres":             {[]any{"schemas", []object{{"name": "plotgres"}}}, "foreign_metadata"},
		"this Plotgres": {[]any{"host", metadata.Host, "port", metadata.Port, "database", metadata.Database,
			"schemas", []object{{"name": testdb.Schema()}}}, "foreign_metadata"},
	} {
		s.t.Run(name, func(t *testing.T) {
			s.admin.send("POST", s.path("/sql"), with(s.setup, test.changes...)).wantError(http.StatusUnprocessableEntity, test.code)
		})
	}
	notices := func(changes ...any) string {
		return fmt.Sprint(s.admin.send("POST", s.path("/sql"), with(s.setup, changes...)).want(http.StatusOK).decode()["notices"])
	}
	if got := notices("host", metadata.Host, "port", metadata.Port, "database", metadata.Database); !strings.Contains(got, "stores its own data") {
		t.Errorf("the database of the metadata gives %s", got)
	}
	if got := notices("host", "localhost", "database", metadata.Database); !strings.Contains(got, "is also that of Plotgres") {
		t.Errorf("this machine and the name of the database give %s", got)
	}
	s.combine()
	if got := notices(); !strings.Contains(got, "already has a foreign server") || !strings.Contains(got, "already has a schema") || !strings.Contains(got, "without encryption") {
		t.Errorf("a second time gives %s", got)
	}
	// Without a path, PostgreSQL refuses the SQL too.
	written := s.admin.send("POST", s.path("/sql"), with(s.setup, "tls_mode", "verify-full")).want(http.StatusOK).decode()["here"].(string)
	if !strings.Contains(written, "sslmode 'verify-full',\n    sslrootcert <path of the certificate>") {
		t.Errorf("the certificate is missing: %s", written)
	}
	s.admin.send("POST", "/api/connections/00000000-0000-0000-0000-000000000000/foreign-servers/sql", s.setup).want(http.StatusNotFound)
}

// The way through another database to the data of Plotgres is closed, as the direct one is.
func TestForeignTablesOfPlotgresAreRefused(t *testing.T) {
	t.Parallel()
	s := newForeignScene(t)
	metadata := s.metadata.Config()
	s.execData(fmt.Sprintf(`
		CREATE EXTENSION postgres_fdw;
		CREATE SERVER %[1]s FOREIGN DATA WRAPPER postgres_fdw OPTIONS (host '%[2]s', port '%[3]d', dbname '%[4]s');
		CREATE FOREIGN TABLE people (name text) SERVER %[1]s OPTIONS (schema_name '%[5]s', table_name 'users');
		GRANT SELECT ON people TO %[6]s`, quoted(s.setup["server"].(string)), metadata.Host, metadata.Port, metadata.Database, testdb.Schema(), s.reader))
	s.admin.send("POST", "/api/connections/test", s.settings).wantError(http.StatusUnprocessableEntity, "refused_reads_metadata")
}
