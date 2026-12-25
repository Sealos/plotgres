//go:build integration

package main

import (
	"bytes"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testdb"
)

func TestConnectionShowsOnlyWhatIsAllowed(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	created := a.admin.send("POST", "/api/connections", with(a.settings, "name", " Shop ")).want(http.StatusCreated)
	id := created.id()
	want := with(a.settings, "id", id, "access", "sql", "has_password", true)
	delete(want, "password")
	got := a.admin.send("GET", "/api/connections/"+id, nil).want(http.StatusOK).decode()
	for key, value := range want {
		if number, ok := value.(int); ok {
			value = float64(number)
		}
		if got[key] != value {
			t.Errorf("%s = %v, want %v", key, got[key], value)
		}
	}
	if _, ok := got["password"]; ok || strings.Contains(created.body, readerPassword) {
		t.Error("the answer contains the password")
	}
	if a.modules.close(); strings.Contains(a.logs.String(), readerPassword) {
		t.Error("the log contains the password")
	}
	stored := scan[[]byte](t, a.metadata, "SELECT password_ciphertext FROM plotgres.connections WHERE id = $1", id)
	if len(stored) == 0 || bytes.Contains(stored, []byte(readerPassword)) {
		t.Error("the password is not stored encrypted")
	}

	for _, role := range []server.Role{server.RoleEditor, server.RoleViewer} {
		user := a.person("User", role)
		a.grant(id, user, access.View)
		listed := user.send("GET", "/api/connections", nil).want(http.StatusOK).decode()["connections"].([]any)
		if len(listed) != 1 {
			t.Fatalf("the %s sees %v", role, listed)
		}
		for _, shown := range []object{listed[0].(object), user.send("GET", "/api/connections/"+id, nil).want(http.StatusOK).decode()} {
			if !maps.Equal(shown, object{"id": id, "name": "Shop", "access": "view"}) {
				t.Errorf("the %s sees %v", role, shown)
			}
		}
	}
}

func TestPasswordRules(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	keep := func(changes ...any) object { return with(with(a.settings, "password", nil), changes...) }
	certificate := testCertificate
	bound := map[string]object{
		"host": keep("host", "127.0.0.2"),
		"port": keep("port", 1), "user": keep("username", "other"),
		"TLS mode":    keep("tls_mode", "verify-full"),
		"certificate": keep("tls_mode", "verify-ca", "ca_certificate", certificate),
	}

	id := a.connection()
	path := "/api/connections/" + id
	for name, changed := range bound {
		a.admin.send("PUT", path, changed).wantError(http.StatusUnprocessableEntity, "password_required")
		a.admin.send("POST", path+"/test", changed).wantError(http.StatusUnprocessableEntity, "password_required")
		a.admin.send("PUT", path, with(changed, "password", "new")).want(http.StatusOK)
		a.admin.send("PUT", path, a.settings).want(http.StatusOK)
		if t.Failed() {
			t.Fatalf("after changing the %s", name)
		}
	}
	// The rest can change, and the stored password still works.
	a.admin.send("PUT", path, keep("name", "Renamed", "row_limit", 5)).want(http.StatusOK)
	a.admin.send("POST", path+"/test", object{}).want(http.StatusOK)
	if got := a.admin.value(id, "SELECT 'works'"); got != "works" {
		t.Error(got)
	}
	a.admin.send("POST", path+"/test", object{"password": "wrong"}).wantError(http.StatusUnprocessableEntity, "data_server_authentication")

	// Without a stored password there is nothing to protect.
	if got := a.admin.send("PUT", path, with(a.settings, "password", "")).want(http.StatusOK).decode()["has_password"]; got != false {
		t.Errorf("has_password = %v after removing it", got)
	}
	for _, changed := range bound {
		a.admin.send("PUT", path, changed).want(http.StatusOK)
	}
}

// Someone who can write to the metadata cannot send the password elsewhere.
func TestRedirectedPasswordIsNotSent(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	if _, err := a.metadata.Exec(t.Context(), "UPDATE plotgres.connections SET host = '127.0.0.2' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	a.admin.send("POST", "/api/connections/"+id+"/run", object{"sql": "SELECT 1"}).wantError(http.StatusConflict, "password_unreadable")
	a.admin.send("POST", "/api/connections/"+id+"/test", object{}).wantError(http.StatusConflict, "password_unreadable")
}

func TestSavingRenewsAnOldKey(t *testing.T) {
	t.Parallel()
	old := config.NewSecret(bytes.Repeat([]byte{1}, 32))
	a := newAPI(t, func(c *config.Config) { c.PreviousEncryptionKeys = []config.Secret{old} })
	id := a.connection()
	keyring, err := secret.NewKeyring(old)
	if err != nil {
		t.Fatal(err)
	}
	encrypted := keyring.Encrypt(config.NewSecret([]byte(readerPassword)), secret.Binding{
		ConnectionID: id, Host: a.settings["host"].(string), Port: uint16(a.settings["port"].(int)), Username: a.reader, TLSMode: "disable",
	})
	if _, err := a.metadata.Exec(t.Context(), "UPDATE plotgres.connections SET key_id = $2, password_ciphertext = $3 WHERE id = $1",
		id, encrypted.KeyID, encrypted.Ciphertext); err != nil {
		t.Fatal(err)
	}
	a.admin.value(id, "SELECT 1")
	a.admin.send("PUT", "/api/connections/"+id, with(a.settings, "password", nil)).want(http.StatusOK)
	if got := scan[string](t, a.metadata, "SELECT key_id FROM plotgres.connections WHERE id = $1", id); got == encrypted.KeyID {
		t.Error("the password still has the old key")
	}
	a.admin.value(id, "SELECT 1")
}

func TestInvalidConnections(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	for code, changes := range map[string][][]any{
		"invalid_name":                      {{"name", " "}, {"name", "a\nb"}, {"name", strings.Repeat("a", 101)}, {"name", "a\x00"}},
		"invalid_connection":                {{"host", ""}, {"host", "db:5432"}, {"host", "/var/run"}, {"tls_mode", "prefer"}, {"tls_mode", ""}, {"ca_certificate", testCertificate}},
		"invalid_ca_certificate":            {{"tls_mode", "verify-ca", "ca_certificate", "x"}},
		"invalid_port":                      {{"port", 0}, {"port", 65536}, {"port", -1}},
		"invalid_database":                  {{"database", ""}, {"database", "a\x00"}},
		"invalid_username":                  {{"username", ""}, {"username", strings.Repeat("é", 32)}},
		"invalid_password":                  {{"password", "a\x00"}, {"password", strings.Repeat("a", 1001)}},
		"invalid_max_connections":           {{"max_connections", 0}, {"max_connections", 101}},
		"invalid_statement_timeout_seconds": {{"statement_timeout_seconds", 0}, {"statement_timeout_seconds", 86401}},
		"invalid_row_limit":                 {{"row_limit", 0}, {"row_limit", 500_001}},
		"invalid_byte_limit_megabytes":      {{"byte_limit_megabytes", 0}, {"byte_limit_megabytes", 1001}},
		"invalid_time_zone":                 {{"time_zone", ""}, {"time_zone", "Mars/Olympus"}, {"time_zone", "UTC\x00"}},
		"invalid_access":                    {{"default_access", ""}, {"default_access", "all"}},
		"invalid_json":                      {{"port", "5432"}, {"hostname", "typo"}},
	} {
		for _, change := range changes {
			got := a.admin.send("POST", "/api/connections", with(a.settings, change...))
			if got.status < 400 || got.status >= 500 || got.decode()["error"].(object)["code"] != code {
				t.Errorf("%q: %d %s, want %s", change, got.status, got.body, code)
			}
		}
	}
	for _, zone := range []string{"Europe/Rome", "UTC", "+05:30"} {
		id := a.connection("time_zone", zone)
		a.admin.value(id, "SELECT now()::text")
	}
}

func TestDeleteConnection(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	question := a.question(id, "SELECT 1")
	refused := a.admin.send("DELETE", "/api/connections/"+id, nil)
	refused.wantError(http.StatusConflict, "connection_in_use")
	if !strings.Contains(refused.body, "1 question uses") {
		t.Errorf("answer = %s", refused.body)
	}
	a.admin.value(id, "SELECT 1")
	sessions := func() int {
		return scan[int](t, a.data, "SELECT count(*) FROM pg_stat_activity WHERE usename = $1", a.reader)
	}
	a.await("an idle session", func() bool { return sessions() == 1 })
	a.admin.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
	archived := a.admin.send("DELETE", "/api/connections/"+id, nil)
	archived.wantError(http.StatusConflict, "connection_in_use")
	if !strings.Contains(archived.body, "1 question in the archive uses") {
		t.Errorf("answer = %s", archived.body)
	}
	a.admin.send("POST", "/api/library/delete", these(ref("question", question))).want(http.StatusNoContent)
	a.admin.send("DELETE", "/api/connections/"+id, nil).want(http.StatusNoContent)
	a.await("the end of the pool", func() bool { return sessions() == 0 })
	a.admin.send("GET", "/api/connections/"+id, nil).wantError(http.StatusNotFound, "not_found")
	a.admin.send("DELETE", "/api/connections/"+id, nil).wantError(http.StatusNotFound, "not_found")
	if history := a.admin.history("/api/executions/all"); len(history) != 1 || history[0]["connection"] != nil || history[0]["sql"] != "SELECT 1" {
		t.Errorf("history = %v", history)
	}
}

func TestChangedConnectionClosesItsPool(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	// A query that comes before the last one gave its session back gets another one.
	var before string
	a.await("a session that is used again", func() bool {
		before = a.admin.value(id, "SELECT pg_backend_pid()")
		return a.admin.value(id, "SELECT pg_backend_pid()") == before
	})
	a.admin.send("PUT", "/api/connections/"+id, with(a.settings, "time_zone", "Asia/Tokyo")).want(http.StatusOK)
	a.await("the end of the old session", func() bool {
		return scan[int](t, a.data, "SELECT count(*) FROM pg_stat_activity WHERE pid = $1::text::integer", before) == 0
	})
	if got := a.admin.value(id, "SHOW TimeZone"); got != "Asia/Tokyo" {
		t.Errorf("time zone = %s", got)
	}
}

// A superuser can run programs on the server of the data, so that needs a decision.
func TestRolesThatControlTheServer(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.execData("ALTER ROLE " + a.reader + " SUPERUSER")
	// The metadata is on the same server, where this role is refused in any case. For
	// other servers see TestServerProgramsNeedPermission.
	const code = "refused_reads_metadata_files"
	a.admin.send("POST", "/api/connections/test", a.settings).wantError(http.StatusUnprocessableEntity, code)
	a.admin.send("POST", "/api/connections/test", with(a.settings, "allow_server_programs", true)).wantError(http.StatusUnprocessableEntity, code)

	a.execData("ALTER ROLE " + a.reader + " NOSUPERUSER")
	settings := with(a.settings)
	delete(settings, "allow_server_programs")
	id := a.admin.send("POST", "/api/connections", settings).want(http.StatusCreated).id()
	path := "/api/connections/" + id
	if got := a.admin.send("GET", path, nil).decode()["allow_server_programs"]; got != false {
		t.Errorf("a new connection has %v", got)
	}
	a.admin.send("PUT", path, with(a.settings, "allow_server_programs", true)).want(http.StatusOK)
	if got := a.admin.send("GET", path, nil).decode()["allow_server_programs"]; got != true {
		t.Errorf("after the change it has %v", got)
	}
	a.admin.value(id, "SELECT 1")
}

func TestConnectionTests(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	report := a.admin.send("POST", "/api/connections/test", a.settings).want(http.StatusOK).decode()
	if report["server_version"] == "" || len(report["warnings"].([]any)) != 0 {
		t.Errorf("report = %v", report)
	}
	a.execData("CREATE TABLE writable (id integer); GRANT INSERT ON writable TO " + a.reader)
	report = a.admin.send("POST", "/api/connections/test", a.settings).want(http.StatusOK).decode()
	if warnings := report["warnings"].([]any); len(warnings) != 1 || !maps.Equal(warnings[0].(object), object{"code": "write", "role": a.reader}) {
		t.Errorf("warnings = %v", warnings)
	}
	for code, changes := range map[string][]any{
		"data_server_unreachable":    {"port", 1},
		"data_server_no_database":    {"database", "does_not_exist"},
		"data_server_tls":            {"tls_mode", "require"},
		"data_server_not_allowed":    {"host", "169.254.169.254"},
		"data_server_authentication": {"password", "wrong"},
	} {
		a.admin.send("POST", "/api/connections/test", with(a.settings, changes...)).wantError(http.StatusUnprocessableEntity, code)
	}
	// Whoever sets up a connection learns what to do. Without a tunnel, this machine is the one of Plotgres.
	failed := a.admin.send("POST", "/api/connections/test", with(a.settings, "host", "localhost", "port", 1))
	if got := failed.failure(); !strings.Contains(got, "enter host.docker.internal") {
		t.Errorf("the advice for localhost is %s", got)
	}
	// Tests can probe a network, so they are limited.
	last := 0
	for range 20 {
		last = a.admin.send("POST", "/api/connections/test", with(a.settings, "host", "169.254.169.254")).status
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("status = %d after many tests", last)
	}
	// Saving another host and running a query there would be a test too. A host that was
	// tested just now is no news.
	a.admin.send("POST", "/api/connections", with(a.settings, "host", "192.0.2.1")).wantError(http.StatusTooManyRequests, "too_many_tests")
	id := a.connection()
	path := "/api/connections/" + id
	a.admin.send("PUT", path, with(a.settings, "port", 2)).wantError(http.StatusTooManyRequests, "too_many_tests")
	a.admin.send("PUT", path, with(a.settings, "row_limit", 7)).want(http.StatusOK)
	other := a.person("Admin", server.RoleAdministrator)
	other.send("POST", "/api/connections/test", a.settings).want(http.StatusOK)
	other.send("PUT", path, with(a.settings, "port", 2)).want(http.StatusOK)
}

// What a name leads to is only for administrators, wherever a connection is used.
func TestOnlyAdministratorsLearnWhyAnAddressIsRefused(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	const (
		general = "Plotgres is not allowed to connect to this host."
		address = "169.254.169.254"
	)
	id := a.connection("host", address)
	question := a.question(id, "SELECT 1")
	editor, viewer := a.person("Editor", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.grant(id, editor, access.SQL)
	a.grant(id, viewer, access.View)

	ran := func(p *person) string {
		body := p.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK).body
		return parse(t, body).failure()["message"].(string)
	}
	refused := func(p *person, method, path string, body any) string {
		answer := p.send(method, path, body).want(http.StatusUnprocessableEntity).decode()
		return answer["error"].(object)["message"].(string)
	}
	schema := "/api/connections/" + id + "/schema"
	for what, message := range map[string]string{
		"test": refused(a.admin, "POST", "/api/connections/"+id+"/test", object{}), "run": ran(a.admin), "schema": refused(a.admin, "GET", schema, nil),
	} {
		if !strings.Contains(message, address) || !strings.Contains(message, "link-local") {
			t.Errorf("%s: the administrator gets %q", what, message)
		}
	}
	for what, message := range map[string]string{
		"run of an editor": ran(editor), "run of a viewer": ran(viewer), "schema of an editor": refused(editor, "GET", schema, nil),
	} {
		if message != general {
			t.Errorf("%s: %q", what, message)
		}
	}
}

func TestMetadataCannotBeQueried(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	parsed, err := url.Parse(testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	superuserPassword, _ := parsed.User.Password()
	name := scan[string](t, a.metadata, "SELECT current_database()")
	settings := with(a.settings, "database", name, "username", parsed.User.Username(), "password", superuserPassword)
	a.admin.send("POST", "/api/connections/test", settings).wantError(http.StatusUnprocessableEntity, "refused_reads_metadata")
	id := a.admin.send("POST", "/api/connections", settings).want(http.StatusCreated).id()
	if got := a.admin.run(id, "SELECT password_hash FROM plotgres.users").failure(); got["code"] != "refused_reads_metadata" {
		t.Errorf("failure = %v", got)
	}
	editor := a.person("Editor", server.RoleEditor)
	a.grant(id, editor, access.SQL)
	if got := editor.run(id, "SELECT 1").failure(); got["code"] != "connection_refused" || strings.Contains(got["message"].(string), `"`) {
		t.Errorf("the editor gets %v", got)
	}
}

func TestGrantAdministration(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	id := a.connection()
	user := a.person("User", server.RoleEditor)
	path := "/api/connections/" + id + "/grants"
	a.grant(id, user, access.View)
	a.grant(id, user, access.Explore)
	grants := a.admin.send("GET", path, nil).want(http.StatusOK).decode()["grants"].([]any)
	want := object{"user_id": user.id, "name": "User", "email": user.email, "role": "editor", "access": "explore"}
	if len(grants) != 1 || !maps.Equal(grants[0].(object), want) {
		t.Errorf("grants = %v", grants)
	}
	a.admin.send("PUT", path+"/"+user.id, object{"access": "all"}).wantError(http.StatusUnprocessableEntity, "invalid_access")
	const missing = "00000000-0000-4000-8000-000000000000"
	a.admin.send("PUT", path+"/"+missing, object{"access": "view"}).wantError(http.StatusNotFound, "not_found")
	a.admin.send("PUT", "/api/connections/"+missing+"/grants/"+user.id, object{"access": "view"}).wantError(http.StatusNotFound, "not_found")
	a.admin.send("GET", "/api/connections/"+missing+"/grants", nil).wantError(http.StatusNotFound, "not_found")
	a.admin.send("DELETE", path+"/"+user.id, nil).want(http.StatusNoContent)
	a.admin.send("DELETE", path+"/"+user.id, nil).wantError(http.StatusNotFound, "not_found")
}

func TestUserIdentityForRowLevelSecurity(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	exposed, hidden := a.connection("expose_user_identity", true), a.connection()
	a.execData(`CREATE TABLE orders (owner text); ALTER TABLE orders ENABLE ROW LEVEL SECURITY;
		CREATE POLICY own ON orders USING (owner = current_setting('plotgres.user', true)); GRANT SELECT ON orders TO ` + a.reader)
	question := a.question(exposed, "SELECT owner FROM orders")
	var people []*person
	for _, name := range []string{"Ada", "Bob"} {
		p := a.person(name, server.RoleViewer)
		a.grant(exposed, p, access.View)
		a.execData("INSERT INTO orders VALUES ('" + p.email + "')")
		people = append(people, p)
	}
	for _, p := range slices.Concat(people, people) {
		r := parse(t, p.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK).body)
		if len(r.rows) != 1 || *r.rows[0][0] != p.email {
			t.Errorf("%s sees %v %v", p.email, r.rows, r.last)
		}
	}
	if got := a.admin.value(hidden, "SELECT coalesce(current_setting('plotgres.user', true), '')"); got != "" {
		t.Errorf("the identity is %q where it is not exposed", got)
	}
}

// testCertificate is made for this test. Nobody has its key.
const testCertificate = `-----BEGIN CERTIFICATE-----
MIIBlDCCATmgAwIBAgIQNojryXV6OV9Sx/0kvdLjZzAKBggqhkjOPQQDAjASMRAw
DgYDVQQKEwdBY21lIENvMCAXDTI2MTIyMjEyMzcwMloYDzIxMjYxMTI4MTIzNzAy
WjASMRAwDgYDVQQKEwdBY21lIENvMFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAE
uLguTVbjEV9Z1p5Qs1+iPk9aglHSq5N1CdX/qemdkLQ8M3VKlV0mjDGb+nj0jAS4
Zq0Z3z+x0TWyBCXmkgNtNqNvMG0wDgYDVR0PAQH/BAQDAgKEMBMGA1UdJQQMMAoG
CCsGAQUFBwMBMA8GA1UdEwEB/wQFMAMBAf8wHQYDVR0OBBYEFAm9HmKOmdQvC0vJ
ey/mz6HhChcmMBYGA1UdEQQPMA2CC2V4YW1wbGUuY29tMAoGCCqGSM49BAMCA0kA
MEYCIQDcTwAPzDDwhHDqq2V3ddKEitaermLdiwccYzOlVoz/vAIhAPwzfx3Z3JLy
dHl/HQQob+qy4yBW1UBc9qdTIS1KyxWs
-----END CERTIFICATE-----
`
