//go:build integration

package query

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// A foreign table can lead to the data of a Plotgres. Nothing here connects to the other
// server: only what this one knows counts.
func TestForeignTablesOfMetadata(t *testing.T) {
	t.Parallel()
	const (
		same      = "host 'Meta.example.com', dbname 'plotgres'"
		elsewhere = "host 'other.example.com', dbname 'plotgres'"
		own       = "CREATE FOREIGN TABLE t (name text) SERVER s OPTIONS (schema_name 'My bi', table_name 'sessions')"
		harmless  = "CREATE FOREIGN TABLE t (name text) SERVER s OPTIONS (schema_name 'public')"
	)
	for name, test := range map[string]struct {
		server  string
		setup   string
		ungrant bool
		refused bool
		warned  bool
	}{
		"default schema":        {elsewhere, "CREATE FOREIGN TABLE t (name text) SERVER s OPTIONS (schema_name 'plotgres', table_name 'users')", false, true, false},
		"by the name here":      {elsewhere, "CREATE SCHEMA plotgres; CREATE FOREIGN TABLE plotgres.t (name text) SERVER s", false, true, false},
		"no access":             {elsewhere, "CREATE FOREIGN TABLE t (name text) SERVER s OPTIONS (schema_name 'plotgres', table_name 'users')", true, false, false},
		"view":                  {elsewhere, "CREATE FOREIGN TABLE f (name text) SERVER s OPTIONS (schema_name 'plotgres', table_name 'users'); CREATE VIEW t AS SELECT * FROM f", false, true, false},
		"own schema":            {same, "CREATE FOREIGN TABLE t (name text) SERVER s OPTIONS (schema_name 'My bi', table_name 'users')", false, true, false},
		"own schema by address": {"hostaddr '192.0.2.1', host 'meta.example.com', port '5432', dbname 'plotgres'", "CREATE FOREIGN TABLE t (name text) SERVER s OPTIONS (schema_name 'My bi')", false, true, false},
		"other port":            {same + ", port '5433'", "CREATE FOREIGN TABLE t (name text) SERVER s OPTIONS (schema_name 'public')", false, false, false},
		"same database":         {same, "CREATE FOREIGN TABLE t (name text) SERVER s OPTIONS (schema_name 'public')", false, false, true},
		"no database":           {"host 'meta.example.com'", "CREATE FOREIGN TABLE t (name text) SERVER s OPTIONS (schema_name 'public')", false, false, true},
		"same schema elsewhere": {elsewhere, "CREATE FOREIGN TABLE t (name text) SERVER s OPTIONS (schema_name 'My bi', table_name 'users')", false, false, true},
		"columns":               {elsewhere, "CREATE FOREIGN TABLE t (id uuid, password_ciphertext bytea, key_id text) SERVER s OPTIONS (schema_name 'bi', table_name 'connections')", false, true, false},
		"renamed columns": {elsewhere, `CREATE FOREIGN TABLE t (a text OPTIONS (column_name 'password_hash'), b bool OPTIONS (column_name 'connect_by_email'))
			SERVER s OPTIONS (schema_name 'bi', table_name 'users')`, false, true, false},
		"beside such a table": {elsewhere, `CREATE FOREIGN TABLE hidden (setup_token_hash bytea) SERVER s OPTIONS (schema_name 'bi', table_name 'instance_settings');
			CREATE FOREIGN TABLE t (sql text) SERVER s OPTIONS (schema_name 'bi', table_name 'questions')`, false, true, false},
		"users of another program": {elsewhere, "CREATE FOREIGN TABLE t (id int, email text, password_hash text) SERVER s OPTIONS (schema_name 'public', table_name 'users')", false, false, false},
		// Another program can have these too.
		"share links":              {elsewhere, "CREATE FOREIGN TABLE t (token_hash text, dashboard_id int) SERVER s OPTIONS (schema_name 'public', table_name 'share_links')", false, false, true},
		"one column of a secret":   {elsewhere, "CREATE FOREIGN TABLE t (password_ciphertext text) SERVER s OPTIONS (schema_name 'public', table_name 'connections')", false, false, true},
		"beside share links":       {elsewhere, "CREATE FOREIGN TABLE l (token_hash text, dashboard_id int) SERVER s OPTIONS (schema_name 'public', table_name 'share_links'); CREATE FOREIGN TABLE t (id int) SERVER s", false, false, false},
		"one of several addresses": {"hostaddr '192.0.2.1, 192.0.2.2', dbname 'plotgres'", "CREATE FOREIGN TABLE t (name text) SERVER s OPTIONS (schema_name 'My bi')", false, true, false},
		"service":                  {"service 'x'", "CREATE FOREIGN TABLE t (name text) SERVER s OPTIONS (schema_name 'public')", false, false, true},
		// {here} is a database of this server.
		"socket":                    {"dbname '{here}'", own, false, true, false},
		"directory of the socket":   {"host '/run/postgresql', dbname '{here}'", own, false, true, false},
		"this machine":              {"host 'localhost', dbname '{here}'", own, false, true, false},
		"address of this machine":   {"hostaddr '127.0.0.1', dbname '{here}'", own, false, true, false},
		"second host is the socket": {"host 'other.example.com,', dbname '{here}'", own, false, true, false},
		"all addresses":             {"hostaddr '0.0.0.0', dbname '{here}'", own, false, true, false},
		"long loopback address":     {"host '0:0:0:0:0:0:0:1', dbname '{here}'", own, false, true, false},
		"socket of another server":  {"dbname '{here}'", own, false, false, true},
		"socket, other schema":      {"dbname '{here}'", harmless, false, false, true},
		"socket, no database":       {"host 'localhost'", harmless, false, false, true},
		"socket, other database":    {"dbname 'postgres'", harmless, false, false, false},
		"another server there":      {"host 'localhost', port '6000', dbname '{here}'", harmless, false, false, false},
		"perhaps ours there":        {"host 'localhost', port '7000', dbname '{here}'", harmless, false, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := newDatabase(t)
			metadata := Metadata{"meta.example.com", "5432", "plotgres", "My bi"}
			switch {
			case strings.Contains(test.server, "192.0.2.2"):
				metadata.Host = "192.0.2.2"
			case strings.Contains(test.server, "{here}"), strings.HasPrefix(name, "socket"):
				metadata.Database, metadata.Port = d.name, "7000"
			}
			test.server = strings.ReplaceAll(test.server, "{here}", metadata.Database)
			d.exec("CREATE EXTENSION postgres_fdw", "CREATE SERVER s FOREIGN DATA WRAPPER postgres_fdw OPTIONS ("+test.server+")", test.setup)
			if !test.ungrant {
				d.exec("SET search_path = public, plotgres", "GRANT SELECT ON t TO "+d.reader)
			}
			m := newManager(t, func(o *Options) {
				o.Metadata = metadata
				if name != "socket of another server" {
					o.MetadataSystem = func(context.Context) (string, error) {
						return d.scalar("SELECT system_identifier::text FROM pg_control_system()"), nil
					}
				}
			})
			report, err := d.check(m, false)
			if test.refused {
				if refusal(err) != RefusedMetadata {
					t.Errorf("not refused: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(codes(report), WarnMetadataServer); got != test.warned {
				t.Errorf("warnings: %v, want %t", codes(report), test.warned)
			}
		})
	}
}

// Options can hold secrets, so no error may quote them.
func TestForeignFailuresAreRecognised(t *testing.T) {
	t.Parallel()
	d := newDatabase(t)
	d.exec("CREATE EXTENSION postgres_fdw", "CREATE SERVER s FOREIGN DATA WRAPPER postgres_fdw OPTIONS (host '127.0.0.1', port '1', dbname 'x')",
		"CREATE FOREIGN TABLE t (id int) SERVER s", "CREATE FOREIGN TABLE local (id int) SERVER s", "GRANT SELECT ON t TO "+d.reader)
	m := newManager(t, nil)
	failure := func() ForeignFailure {
		_, _, err := execute(t, m, d.request("SELECT * FROM t"))
		sql := new(SQLError)
		if !errors.As(err, &sql) || strings.Contains(sql.Message+sql.Detail, "hunter3") {
			t.Fatalf("%v", err)
		}
		return sql.Foreign
	}
	if got := failure(); got != ForeignNoMapping {
		t.Errorf("without a mapping: %q", got)
	}
	d.exec("CREATE USER MAPPING FOR " + d.reader + " SERVER s OPTIONS (user 'x', password 'hunter3')")
	if got := failure(); got != ForeignUnreachable {
		t.Errorf("with a closed port: %q", got)
	}
	// Errors of this server stay what they are.
	for _, sql := range []string{"SELECT * FROM local", "SELECT * FROM missing", "SELECT 1 / 0"} {
		_, _, err := execute(t, m, d.request(sql))
		if found := new(SQLError); !errors.As(err, &found) || found.Foreign != "" {
			t.Errorf("%s: %v", sql, err)
		}
	}
}
