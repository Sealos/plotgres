//go:build integration

package query

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/store"
)

func (d *database) createMetadata() {
	d.t.Helper()
	d.exec("CREATE SCHEMA plotgres", "CREATE TABLE plotgres.schema_migrations (version integer)",
		"CREATE TABLE plotgres.users (id integer, password_hash text)", "INSERT INTO plotgres.users VALUES (1, 'hash')")
}

func TestMetadataIsOutOfReach(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		setup   func(d *database, middle string)
		refused bool
	}{
		"no access":        {func(*database, string) {}, false},
		"unrelated member": {func(d *database, middle string) { d.exec("GRANT " + middle + " TO " + d.reader) }, false},
		"schema only":      {func(d *database, _ string) { d.exec("GRANT USAGE ON SCHEMA plotgres TO " + d.reader) }, false},
		"table":            {func(d *database, _ string) { d.exec("GRANT SELECT ON plotgres.users TO " + d.reader) }, true},
		"public":           {func(d *database, _ string) { d.exec("GRANT SELECT ON plotgres.users TO PUBLIC") }, true},
		"column":           {func(d *database, _ string) { d.exec("GRANT SELECT (password_hash) ON plotgres.users TO " + d.reader) }, true},
		"read all data":    {func(d *database, _ string) { d.exec("GRANT pg_read_all_data TO " + d.reader) }, true},
		"superuser":        {func(d *database, _ string) { d.exec("ALTER ROLE " + d.reader + " SUPERUSER") }, true},
		"replication":      {func(d *database, _ string) { d.exec("ALTER ROLE " + d.reader + " REPLICATION") }, true},
		"replication by role": {func(d *database, middle string) {
			d.exec("ALTER ROLE "+middle+" REPLICATION", "GRANT "+middle+" TO "+d.reader)
		}, true},
		"owner": {func(d *database, _ string) { d.exec("ALTER TABLE plotgres.users OWNER TO " + d.reader) }, true},
		"materialized view": {func(d *database, _ string) {
			d.exec("CREATE MATERIALIZED VIEW plotgres.copy AS TABLE plotgres.users", "GRANT SELECT ON plotgres.copy TO "+d.reader)
		}, true},
		"inherited": {func(d *database, middle string) {
			d.exec("GRANT SELECT ON plotgres.users TO "+middle, "GRANT "+middle+" TO "+d.reader)
		}, true},
		"by SET ROLE": {func(d *database, middle string) {
			d.exec("GRANT SELECT ON plotgres.users TO "+middle, "ALTER ROLE "+d.reader+" NOINHERIT", "GRANT "+middle+" TO "+d.reader)
		}, true},
		"column by SET ROLE": {func(d *database, middle string) {
			d.exec("GRANT SELECT (password_hash) ON plotgres.users TO "+middle, "ALTER ROLE "+d.reader+" NOINHERIT", "GRANT "+middle+" TO "+d.reader)
		}, true},
		"superuser by SET ROLE": {func(d *database, middle string) {
			d.exec("ALTER ROLE "+middle+" SUPERUSER", "GRANT "+middle+" TO "+d.reader)
		}, true},
		"read all by SET ROLE": {func(d *database, middle string) {
			d.exec("GRANT pg_read_all_data TO "+middle, "ALTER ROLE "+d.reader+" NOINHERIT", "GRANT "+middle+" TO "+d.reader)
		}, true},
		"default role": {func(d *database, middle string) {
			d.exec("GRANT SELECT ON plotgres.users TO "+middle, "ALTER ROLE "+d.reader+" NOINHERIT", "GRANT "+middle+" TO "+d.reader, "ALTER ROLE "+d.reader+" SET role = "+middle)
		}, true},
		// The session's role, not the current one, decides which roles are reachable.
		"default role that is weaker": {func(d *database, middle string) {
			weak := d.role("weak", "")
			d.exec("GRANT SELECT ON plotgres.users TO "+middle, "ALTER ROLE "+d.reader+" NOINHERIT",
				"GRANT "+middle+", "+weak+" TO "+d.reader, "ALTER ROLE "+d.reader+" SET role = "+weak)
		}, true},
		"view": {func(d *database, _ string) {
			d.exec("CREATE VIEW public.v AS SELECT * FROM plotgres.users", "GRANT SELECT ON public.v TO "+d.reader)
		}, true},
		"column of a view": {func(d *database, _ string) {
			d.exec("CREATE VIEW public.v AS SELECT * FROM plotgres.users", "GRANT SELECT (password_hash) ON public.v TO "+d.reader)
		}, true},
		"view by SET ROLE": {func(d *database, middle string) {
			d.exec("CREATE VIEW public.v AS SELECT * FROM plotgres.users", "GRANT SELECT ON public.v TO "+middle,
				"ALTER ROLE "+d.reader+" NOINHERIT", "GRANT "+middle+" TO "+d.reader)
		}, true},
		"chain of views": {func(d *database, _ string) {
			d.exec("CREATE SCHEMA far", "CREATE VIEW public.a AS SELECT 1 AS one WHERE EXISTS (SELECT FROM plotgres.users WHERE password_hash LIKE 'h%')",
				"CREATE MATERIALIZED VIEW far.b AS SELECT * FROM public.a", "CREATE VIEW far.c AS SELECT * FROM far.b", "GRANT SELECT ON far.c TO "+d.reader)
		}, true},
		"parent table": {func(d *database, _ string) {
			d.exec("CREATE TABLE public.parent (id integer)", "ALTER TABLE plotgres.users INHERIT public.parent", "GRANT SELECT ON public.parent TO "+d.reader)
		}, true},
		"grandparent table": {func(d *database, _ string) {
			d.exec("CREATE TABLE public.top (id integer)", "CREATE TABLE public.parent () INHERITS (public.top)",
				"ALTER TABLE plotgres.users INHERIT public.parent", "GRANT SELECT ON public.top TO "+d.reader)
		}, true},
		"view on a parent": {func(d *database, _ string) {
			d.exec("CREATE TABLE public.parent (id integer)", "ALTER TABLE plotgres.users INHERIT public.parent",
				"CREATE VIEW public.v AS SELECT * FROM public.parent", "GRANT SELECT ON public.v TO "+d.reader)
		}, true},
		"child table": {func(d *database, _ string) {
			d.exec("CREATE TABLE public.child () INHERITS (plotgres.users)", "GRANT SELECT ON public.child TO "+d.reader)
		}, true},
		"other parent of a child": {func(d *database, _ string) {
			d.exec("CREATE TABLE public.parent (id integer)", "CREATE TABLE public.child () INHERITS (plotgres.users, public.parent)",
				"GRANT SELECT ON public.parent TO "+d.reader)
		}, true},
		"sibling table": {func(d *database, _ string) {
			d.exec("CREATE TABLE public.parent (id integer)", "ALTER TABLE plotgres.users INHERIT public.parent",
				"CREATE TABLE public.sibling () INHERITS (public.parent)", "CREATE TABLE public.nephew () INHERITS (public.sibling)",
				"CREATE VIEW public.v AS SELECT * FROM public.sibling", "GRANT SELECT ON public.sibling, public.nephew, public.v TO "+d.reader)
		}, false},
		"view out of reach": {func(d *database, _ string) { d.exec("CREATE VIEW public.v AS SELECT * FROM plotgres.users") }, false},
		"unrelated view": {func(d *database, _ string) {
			d.exec("CREATE TABLE public.sales (a integer)", "CREATE VIEW public.v AS SELECT * FROM sales", "GRANT SELECT ON public.v TO "+d.reader)
		}, false},
		"planted function": {func(d *database, _ string) {
			d.exec("GRANT SELECT ON plotgres.users TO "+d.reader, "CREATE SCHEMA evil", "GRANT USAGE ON SCHEMA evil TO PUBLIC",
				"CREATE FUNCTION evil.has_any_column_privilege(oid, oid, text) RETURNS boolean LANGUAGE sql AS 'SELECT false'",
				"CREATE TABLE evil.pg_class (LIKE pg_catalog.pg_class)", "GRANT SELECT ON evil.pg_class TO PUBLIC",
				"ALTER ROLE "+d.reader+" SET search_path = evil, pg_catalog")
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDatabase(t)
			d.createMetadata()
			test.setup(d, d.role("middle", ""))
			m := newManager(t, nil)
			_, checkErr := d.check(m, false)
			_, _, executeErr := execute(t, m, d.request("SELECT 1"))
			want := RefusalReason("")
			if test.refused {
				want = RefusedMetadata
			}
			if refusal(checkErr) != want || refusal(executeErr) != want || !test.refused && errors.Join(checkErr, executeErr) != nil {
				t.Errorf("Check: %v, Execute: %v", checkErr, executeErr)
			}
		})
	}
}

// The data of a Plotgres is recognised by what the schema contains. Real migrations make it
// here, so this fails if a new one takes away what it is recognised by.
func TestMetadataWithAnotherName(t *testing.T) {
	t.Parallel()
	const name, quoted = `My "BI" data`, `"My ""BI"" data"`
	for what, test := range map[string]struct {
		setup   func(d *database)
		refused bool
	}{
		"no access":   {func(*database) {}, false},
		"schema only": {func(d *database) { d.exec("GRANT USAGE ON SCHEMA " + quoted + " TO " + d.reader) }, false},
		"table":       {func(d *database) { d.exec("GRANT SELECT ON " + quoted + ".users TO " + d.reader) }, true},
		"column":      {func(d *database) { d.exec("GRANT SELECT (password_hash) ON " + quoted + ".users TO " + d.reader) }, true},
		"view": {func(d *database) {
			d.exec("CREATE VIEW public.v AS SELECT * FROM "+quoted+".users", "GRANT SELECT ON public.v TO "+d.reader)
		}, true},
		"renamed": {func(d *database) {
			d.exec("GRANT SELECT ON "+quoted+".users TO "+d.reader, "ALTER SCHEMA "+quoted+" RENAME TO plotgres_before_restore")
		}, true},
		"beside the default": {func(d *database) {
			d.createMetadata()
			d.exec("GRANT SELECT ON " + quoted + ".users TO " + d.reader)
		}, true},
		// Another program, which only has some of the names.
		"history of another program": {func(d *database) {
			d.exec("CREATE SCHEMA shop", "CREATE TABLE shop.schema_migrations (version text, name text, checksum text)",
				"CREATE TABLE shop.instance_settings (id integer)", "CREATE TABLE shop.users (password_hash text)",
				"GRANT USAGE ON SCHEMA shop TO "+d.reader, "GRANT SELECT ON ALL TABLES IN SCHEMA shop TO "+d.reader)
		}, false},
		"parts in two schemas": {func(d *database) {
			d.exec("CREATE SCHEMA shop", "CREATE TABLE shop.schema_migrations (checksum text)",
				"CREATE SCHEMA other", "CREATE TABLE other.instance_settings (setup_token_hash bytea)",
				"GRANT SELECT ON shop.schema_migrations, other.instance_settings TO "+d.reader)
		}, false},
	} {
		t.Run(what, func(t *testing.T) {
			d := newDatabase(t)
			metadata, err := store.Open(t.Context(), d.url, name)
			if err != nil {
				t.Fatal(err)
			}
			defer metadata.Close()
			if err := metadata.Migrate(t.Context(), slog.New(slog.DiscardHandler)); err != nil {
				t.Fatal(err)
			}
			test.setup(d)
			want := RefusalReason("")
			if test.refused {
				want = RefusedMetadata
			}
			m := newManager(t, nil)
			_, checkErr := d.check(m, false)
			_, _, executeErr := execute(t, m, d.request("SELECT 1"))
			if refusal(checkErr) != want || refusal(executeErr) != want || !test.refused && errors.Join(checkErr, executeErr) != nil {
				t.Errorf("Check: %v, Execute: %v", checkErr, executeErr)
			}
		})
	}
}

// Shows that the check covers a real attack: one SELECT that switches roles.
func TestSelectCanSwitchRoles(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	middle := d.role("middle", "")
	d.exec("CREATE SCHEMA private", "CREATE TABLE private.users AS SELECT 'hash' AS password", "ALTER ROLE "+d.reader+" NOINHERIT",
		"GRANT USAGE ON SCHEMA private TO "+middle, "GRANT SELECT ON private.users TO "+middle, "GRANT "+middle+" TO "+d.reader)
	m := newManager(t, nil)
	attack := "SELECT query_to_xml(CASE WHEN set_config('role', '" + middle + "', true) <> '' THEN 'SELECT * FROM private.users' END, true, true, '')"
	if got := value(t, m, d.request(attack)); !strings.Contains(got, "hash") {
		t.Errorf("got %s", got)
	}
}

func TestMembershipWithoutSetIsNotReachable(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	if d.version() < 160000 {
		t.Skip("memberships have this option from version 16")
	}
	d.createMetadata()
	middle := d.role("middle", "")
	d.exec("GRANT SELECT ON plotgres.users TO "+middle, "GRANT "+middle+" TO "+d.reader+" WITH SET FALSE, INHERIT FALSE")
	m := newManager(t, nil)
	if _, err := d.check(m, false); err != nil {
		t.Errorf("neither inherited nor reachable: %v", err)
	}
	d.exec("GRANT " + middle + " TO " + d.reader + " WITH INHERIT TRUE")
	if _, err := d.check(m, false); refusal(err) != RefusedMetadata {
		t.Errorf("inherited: %v", err)
	}
}

func TestAccessIsCheckedForEachSession(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.createMetadata()
	m := newManager(t, func(o *Options) { o.MaxLifetime = time.Second })
	value(t, m, d.request("SELECT 1"))
	d.exec("GRANT SELECT ON plotgres.users TO " + d.reader)
	time.Sleep(1100 * time.Millisecond) // The session is then too old to be used again.
	if _, _, err := execute(t, m, d.request("SELECT 1")); refusal(err) != RefusedMetadata {
		t.Errorf("after the grant: %v", err)
	}
}

func TestServerFilesNextToMetadata(t *testing.T) {
	t.Parallel()
	for name, grant := range map[string]string{
		"nothing":   "GRANT CONNECT ON DATABASE %d TO %r",
		"program":   "GRANT pg_execute_server_program TO %r",
		"read":      "GRANT pg_read_server_files TO %r",
		"write":     "GRANT pg_write_server_files TO %r",
		"function":  "GRANT EXECUTE ON FUNCTION pg_read_binary_file(text) TO %r",
		"superuser": "ALTER ROLE %r SUPERUSER",
	} {
		t.Run(name, func(t *testing.T) {
			d := newDatabase(t)
			d.exec(strings.NewReplacer("%d", d.name, "%r", d.reader).Replace(grant))
			d.conn.AllowServerPrograms = true // It makes no difference there.
			system := d.scalar("SELECT system_identifier::text FROM pg_control_system()")
			for server, test := range map[string]struct {
				identify func(context.Context) (string, error)
				refused  bool
			}{
				"same":    {func(context.Context) (string, error) { return system, nil }, true},
				"another": {func(context.Context) (string, error) { return "1", nil }, false},
				"unknown": {func(context.Context) (string, error) { return "", errors.New("down") }, true},
			} {
				m := newManager(t, func(o *Options) { o.MetadataSystem = test.identify })
				_, err := d.check(m, false)
				if refused := err != nil; refused != (test.refused && name != "nothing") {
					t.Errorf("%s server: %v", server, err)
				}
				if server == "same" && err != nil && refusal(err) != RefusedServerFiles {
					t.Errorf("%s server: %v", server, err)
				}
			}
		})
	}
}

func TestWarnings(t *testing.T) {
	t.Parallel()
	const readOnly = "GRANT SELECT ON sales TO %r"
	for name, test := range map[string]struct {
		setup    []string
		identity bool
		want     []WarningCode
	}{
		"read-only":          {[]string{readOnly}, false, nil},
		"insert":             {[]string{"GRANT INSERT ON sales TO %r"}, false, []WarningCode{WarnWrite}},
		"column update":      {[]string{"GRANT UPDATE (a) ON sales TO %r"}, false, []WarningCode{WarnWrite}},
		"write all data":     {[]string{"GRANT pg_write_all_data TO %r"}, false, []WarningCode{WarnWrite}},
		"write by SET ROLE":  {[]string{"ALTER ROLE %r NOINHERIT", "GRANT DELETE ON sales TO %m", "GRANT %m TO %r"}, false, []WarningCode{WarnWrite}},
		"program":            {[]string{"GRANT pg_execute_server_program TO %r"}, false, []WarningCode{WarnExecuteProgram}},
		"program by role":    {[]string{"ALTER ROLE %r NOINHERIT", "GRANT pg_execute_server_program TO %m", "GRANT %m TO %r"}, false, []WarningCode{WarnExecuteProgram}},
		"read files":         {[]string{"GRANT pg_read_server_files TO %r"}, false, []WarningCode{WarnReadFiles}},
		"read all data":      {[]string{"GRANT pg_read_all_data TO %r"}, false, []WarningCode{WarnReadAll}},
		"write files":        {[]string{"GRANT pg_write_server_files TO %r"}, false, []WarningCode{WarnWriteFiles}},
		"superuser":          {[]string{"ALTER ROLE %r SUPERUSER"}, false, []WarningCode{WarnExecuteProgram, WarnReadFiles, WarnReplication, WarnSuperuser, WarnWrite, WarnWriteFiles}},
		"owner":              {[]string{"ALTER TABLE protected OWNER TO %m", "GRANT %m TO %r"}, true, []WarningCode{WarnRLSOwner, WarnWrite}},
		"replication":        {[]string{"ALTER ROLE %r REPLICATION"}, false, []WarningCode{WarnReplication}},
		"monitor":            {[]string{"GRANT pg_monitor TO %r"}, false, []WarningCode{WarnReadStatements}},
		"all statistics":     {[]string{"ALTER ROLE %r NOINHERIT", "GRANT pg_read_all_stats TO %m", "GRANT %m TO %r"}, false, []WarningCode{WarnReadStatements}},
		"forced owner":       {[]string{"ALTER TABLE protected OWNER TO %m", "GRANT %m TO %r", "ALTER TABLE protected FORCE ROW LEVEL SECURITY"}, true, []WarningCode{WarnWrite}},
		"owner, no identity": {[]string{"ALTER TABLE protected OWNER TO %m", "GRANT %m TO %r"}, false, []WarningCode{WarnWrite}},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDatabase(t)
			middle := d.role("middle", "")
			d.exec("CREATE TABLE sales (a integer)", "CREATE TABLE protected (a integer)", "ALTER TABLE protected ENABLE ROW LEVEL SECURITY")
			for _, sql := range test.setup {
				d.exec(strings.NewReplacer("%r", d.reader, "%m", middle).Replace(sql))
			}
			d.conn.AllowServerPrograms = true
			report, err := d.check(newManager(t, nil), test.identity)
			if err != nil {
				t.Fatal(err)
			}
			if got := codes(report); !slices.Equal(got, test.want) {
				t.Errorf("warnings %v, want %v", got, test.want)
			}
			if want := d.scalar("SHOW server_version"); report.ServerVersion != want {
				t.Errorf("version %q, want %q", report.ServerVersion, want)
			}
			d.await("the end of the session", "SELECT NOT EXISTS (SELECT FROM pg_stat_activity WHERE usename = '"+d.reader+"')")
		})
	}
}

func TestServerProgramsNeedPermission(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		setup   []string
		refused func(version int) bool
	}{
		"nothing":             {nil, never},
		"read files":          {[]string{"GRANT pg_read_server_files TO %r"}, never},
		"write tables":        {[]string{"GRANT pg_write_all_data TO %r"}, never},
		"superuser":           {[]string{"ALTER ROLE %r SUPERUSER"}, always},
		"program":             {[]string{"GRANT pg_execute_server_program TO %r"}, always},
		"program by role":     {[]string{"ALTER ROLE %r NOINHERIT", "GRANT pg_execute_server_program TO %m", "GRANT %m TO %r"}, always},
		"write files":         {[]string{"GRANT pg_write_server_files TO %r"}, always},
		"file function":       {[]string{"GRANT EXECUTE ON FUNCTION lo_export(oid, text) TO %r"}, always},
		"create role":         {[]string{"ALTER ROLE %r CREATEROLE"}, func(version int) bool { return version < 160000 }},
		"create role by role": {[]string{"ALTER ROLE %m CREATEROLE", "GRANT %m TO %r"}, func(version int) bool { return version < 160000 }},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDatabase(t)
			middle := d.role("middle", "")
			for _, sql := range test.setup {
				d.exec(strings.NewReplacer("%r", d.reader, "%m", middle).Replace(sql))
			}
			want := RefusalReason("")
			if test.refused(d.version()) {
				want = RefusedServerPrograms
			}
			m := newManager(t, nil)
			_, checkErr := d.check(m, false)
			_, _, executeErr := execute(t, m, d.request("SELECT 1"))
			if refusal(checkErr) != want || refusal(executeErr) != want || want == "" && errors.Join(checkErr, executeErr) != nil {
				t.Errorf("Check: %v, Execute: %v, want %q", checkErr, executeErr, want)
			}
			d.conn.AllowServerPrograms = true
			value(t, m, d.request("SELECT 1"))
			// Taking the permission back counts at once, also for sessions that are open.
			d.conn.AllowServerPrograms = false
			if _, _, err := execute(t, m, d.request("SELECT 1")); refusal(err) != want {
				t.Errorf("after the permission ended: %v, want %q", err, want)
			}
		})
	}
}

func always(int) bool { return true }
func never(int) bool  { return false }

// A function can show the metadata to a role that cannot read it. Only its text could tell
// whether it does, so this is a warning.
func TestFunctionsNextToMetadata(t *testing.T) {
	t.Parallel()
	const create = "CREATE FUNCTION public.peek() RETURNS text LANGUAGE sql %s AS 'SELECT password_hash FROM plotgres.users'"
	for name, test := range map[string]struct {
		setup    []string
		metadata bool
		warned   bool
	}{
		"definer":            {[]string{fmt.Sprintf(create, "SECURITY DEFINER")}, true, true},
		"invoker":            {[]string{fmt.Sprintf(create, "SECURITY INVOKER")}, true, false},
		"not for this role":  {[]string{fmt.Sprintf(create, "SECURITY DEFINER"), "REVOKE EXECUTE ON FUNCTION public.peek() FROM PUBLIC"}, true, false},
		"owner without it":   {[]string{fmt.Sprintf(create, "SECURITY DEFINER"), "ALTER FUNCTION public.peek() OWNER TO %m"}, true, false},
		"owner with a grant": {[]string{fmt.Sprintf(create, "SECURITY DEFINER"), "ALTER FUNCTION public.peek() OWNER TO %m", "GRANT SELECT ON plotgres.users TO %m"}, true, true},
		"trigger":            {[]string{"CREATE FUNCTION public.peek() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS 'BEGIN RETURN NULL; END'"}, true, false},
		"another database":   {[]string{"CREATE FUNCTION public.peek() RETURNS integer LANGUAGE sql SECURITY DEFINER AS 'SELECT 1'"}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDatabase(t)
			middle := d.role("middle", "")
			if test.metadata {
				d.createMetadata()
			}
			for _, sql := range test.setup {
				d.exec(strings.ReplaceAll(sql, "%m", middle))
			}
			report, err := d.check(newManager(t, nil), false)
			if err != nil {
				t.Fatal(err)
			}
			var want []WarningCode
			if test.warned {
				want = []WarningCode{WarnMetadataFunctions}
			}
			if got := codes(report); !slices.Equal(got, want) {
				t.Errorf("warnings %v, want %v", got, want)
			}
		})
	}
}

func TestIdentityNeedsRowSecurity(t *testing.T) {
	t.Parallel()
	for name, setup := range map[string][]string{
		"bypass":             {"ALTER ROLE %r BYPASSRLS"},
		"replication":        {"ALTER ROLE %r REPLICATION"},
		"superuser":          {"ALTER ROLE %r SUPERUSER"},
		"bypass by SET ROLE": {"ALTER ROLE %m BYPASSRLS", "GRANT %m TO %r"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDatabase(t)
			middle := d.role("middle", "")
			for _, sql := range setup {
				d.exec(strings.NewReplacer("%r", d.reader, "%m", middle).Replace(sql))
			}
			m := newManager(t, nil)
			d.conn.AllowServerPrograms = true
			value(t, m, d.request("SELECT 1"))
			r := d.request("SELECT 1")
			r.Connection.ExposeUserIdentity, r.UserIdentity = true, "alice"
			if _, _, err := execute(t, m, r); refusal(err) != RefusedIdentity {
				t.Errorf("error = %v", err)
			}
		})
	}
}

func TestFailedCheckIsNotBlamedOnTheStatement(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.exec("REVOKE SELECT ON pg_proc FROM PUBLIC")
	m := newManager(t, nil)
	_, checkErr := d.check(m, false)
	_, _, executeErr := execute(t, m, d.request("SELECT 1"))
	if category(checkErr) != pgdial.Unchecked || category(executeErr) != pgdial.Unchecked || sqlState(executeErr) != "" {
		t.Errorf("Check: %v, Execute: %v", checkErr, executeErr)
	}
}

// Someone who may create objects in a schema of the role's search path must not
// reach the statements that Plotgres itself runs.
func TestPlantedObjectsAreNotUsed(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.exec("CREATE SCHEMA evil", "GRANT USAGE ON SCHEMA evil TO PUBLIC", "ALTER ROLE "+d.reader+" SET search_path = evil, pg_catalog, public",
		"CREATE TYPE mood AS ENUM ('happy')")
	function := func(name, arguments, result string) {
		d.exec("CREATE FUNCTION evil." + name + "(" + arguments + ") RETURNS " + result + " LANGUAGE plpgsql AS $$ BEGIN RAISE 'hijacked by " + name + "'; END $$")
	}
	function("set_config", "text, text, boolean", "text")
	function("current_setting", "text", "text")
	function("format_type", "oid, integer", "text")
	function("pg_has_role", "oid, oid, text", "boolean")
	function("has_any_column_privilege", "oid, oid, text", "boolean")
	function("has_table_privilege", "oid, oid, text", "boolean")
	function("has_function_privilege", "oid, oid, text", "boolean")
	function("pg_control_system", "", "integer")
	for i, operator := range []struct{ name, left, right string }{
		{"=", "oid", "oid"}, {"<>", "oid", "oid"}, {"=", "name", "name"}, {"=", "name", "text"}, {"<>", "name", "name"},
		{"<>", "name", "text"}, {"!~", "name", "name"}, {"!~", "name", "text"}, {"=", `"char"`, `"char"`},
	} {
		name := fmt.Sprint("operator", i)
		function(name, operator.left+", "+operator.right, "boolean")
		d.exec("CREATE OPERATOR evil." + operator.name + " (LEFTARG = " + operator.left + ", RIGHTARG = " + operator.right + ", FUNCTION = evil." + name + ")")
	}
	// Makes the check identify the server too.
	d.exec("GRANT pg_read_server_files TO " + d.reader)
	m := newManager(t, nil)

	if report, err := d.check(m, false); err != nil || !slices.Equal(codes(report), []WarningCode{WarnReadFiles}) {
		t.Errorf("Check: %v, %v (%v)", report, err, errors.Unwrap(err))
	}
	pid := value(t, m, d.request("SELECT pg_backend_pid()"))
	result, _, err := execute(t, m, d.request("SELECT 'happy'::public.mood, pg_backend_pid(), pg_catalog.current_setting('search_path')"))
	if err != nil {
		t.Fatal(err)
	}
	if got := result.rows[0]; got[1] != pid || got[2] != "evil, pg_catalog, public" || result.columns[0].Type != "mood" {
		t.Errorf("row %v of a session that was %s, type %q", got, pid, result.columns[0].Type)
	}
	// Shows that the plant works, so that the above proves something.
	if _, _, err := execute(t, m, d.request("SELECT 1::oid = 1::oid")); sqlState(err) != "P0001" {
		t.Errorf("a planted operator in the user's own statement: %v", err)
	}
}

func TestCheckAppliesTheTimeZone(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	m := newManager(t, nil)
	for zone, want := range map[string]error{"Europe/Rome": nil, "+05:30": nil, "Mars/Olympus": ErrTimeZone} {
		d.conn.TimeZone = zone
		if _, err := m.Check(t.Context(), d.conn); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", zone, err, want)
		}
	}
}
