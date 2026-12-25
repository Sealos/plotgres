//go:build integration

package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/ssh"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testdb"
	"github.com/Sealos/plotgres/internal/testssh"
)

// newClientPair returns a certificate that signs itself, and its key.
func newClientPair(t *testing.T) (certificate, key string) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "reader"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	made, err := x509.CreateCertificate(rand.Reader, template, template, private.Public(), private)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: made})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded}))
}

func TestClientKeyRules(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	certificate, key := newClientPair(t)
	otherCertificate, otherKey := newClientPair(t)
	settings := with(a.settings, "tls_mode", "require", "client_certificate", certificate, "client_key", key)

	a.admin.send("POST", "/api/connections", with(settings, "client_key", nil)).wantError(http.StatusUnprocessableEntity, "client_key_required")
	a.admin.send("POST", "/api/connections", with(settings, "client_key", otherKey)).wantError(http.StatusUnprocessableEntity, "invalid_connection")
	a.admin.send("POST", "/api/connections", with(settings, "tls_mode", "disable")).wantError(http.StatusUnprocessableEntity, "invalid_connection")
	for _, path := range []string{"/api/connections", "/api/connections/test"} {
		refused := a.admin.send("POST", path, with(settings, "client_certificate", certificate+key))
		refused.wantError(http.StatusUnprocessableEntity, "invalid_client_certificate")
		if !strings.Contains(refused.body, "the field for the key") {
			t.Error(refused.body)
		}
		a.admin.send("POST", path, with(settings, "tls_mode", "verify-ca", "ca_certificate", testCertificate+key)).wantError(http.StatusUnprocessableEntity, "invalid_ca_certificate")
	}
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.connections"); n != 0 {
		t.Fatal("a connection with a key in the wrong field was stored")
	}
	created := a.admin.send("POST", "/api/connections", settings).want(http.StatusCreated)
	id := created.id()
	path := "/api/connections/" + id
	shown := a.admin.send("GET", path, nil).want(http.StatusOK)
	if body := shown.decode(); body["client_certificate"] != certificate || body["client_certificate_expires_at"] == nil {
		t.Errorf("shown: %v", body)
	}
	secretPart := strings.Split(key, "\n")[1]
	for name, text := range map[string]string{"creating": created.body, "reading": shown.body, "the log": a.logs.String()} {
		if strings.Contains(text, secretPart) || strings.Contains(text, "client_key\"") {
			t.Errorf("%s shows the key", name)
		}
	}
	stored := func() []byte {
		return scan[[]byte](t, a.metadata, "SELECT client_key_ciphertext FROM plotgres.connections WHERE id = $1", id)
	}
	first := stored()
	if len(first) == 0 || bytes.Contains(first, []byte(secretPart)) {
		t.Error("the key is not stored encrypted")
	}

	keep := func(changes ...any) object { return with(with(settings, "client_key", nil), changes...) }
	for name, changed := range map[string]object{
		"host": keep("host", "127.0.0.2"), "user": keep("username", "other"), "certificate": keep("client_certificate", otherCertificate),
	} {
		a.admin.send("PUT", path, changed).wantError(http.StatusUnprocessableEntity, "client_key_required")
		a.admin.send("POST", path+"/test", changed).wantError(http.StatusUnprocessableEntity, "client_key_required")
		if t.Failed() {
			t.Fatalf("after changing the %s", name)
		}
	}
	// The rest can change. The test server has no TLS, which is found only with a key that could be read.
	a.admin.send("PUT", path, keep("name", "Renamed")).want(http.StatusOK)
	a.admin.send("POST", path+"/test", object{}).wantError(http.StatusUnprocessableEntity, "data_server_tls")

	// Without the certificate, the stored key is not tried either.
	a.admin.send("POST", path+"/test", object{"client_certificate": ""}).wantError(http.StatusUnprocessableEntity, "data_server_tls")

	// Nobody who can write to the metadata can use the key with another certificate or elsewhere.
	if _, err := a.metadata.Exec(t.Context(), "UPDATE plotgres.connections SET client_certificate = $2 WHERE id = $1", id, otherCertificate); err != nil {
		t.Fatal(err)
	}
	a.admin.send("POST", path+"/test", object{}).wantError(http.StatusConflict, "client_key_unreadable")
	a.admin.send("PUT", path, with(settings, "client_certificate", otherCertificate, "client_key", otherKey)).want(http.StatusOK)

	a.admin.send("PUT", path, with(a.settings, "tls_mode", "disable")).want(http.StatusOK)
	if stored() != nil {
		t.Error("the key stayed without its certificate")
	}
	a.admin.value(id, "SELECT 1")
}

func through(bastion *testssh.Server) []any {
	return []any{"ssh_host", "127.0.0.1", "ssh_port", int(bastion.Port), "ssh_username", "tunnel",
		"ssh_host_key", testssh.PublicLine(bastion.HostKey.PublicKey()), "ssh_key", string(bastion.UserKey.Reveal())}
}

func TestQueriesThroughAnSSHTunnel(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	bastion := testssh.New(t)
	settings := with(a.settings, through(bastion)...)
	created := a.admin.send("POST", "/api/connections", settings).want(http.StatusCreated)
	id := created.id()
	path := "/api/connections/" + id
	if got := a.admin.value(id, "SELECT 'works'"); got != "works" {
		t.Error(got)
	}
	// A cancelled query stops on the server, for which a request takes the same tunnel.
	run := a.admin.start(t.Context(), "POST", path+"/run", object{"sql": "SELECT pg_sleep(60)"})
	a.awaitActive(1)
	_ = run.Body.Close()
	a.awaitActive(0)
	if signedIn, asked := bastion.Seen(); signedIn == 0 || len(asked) < 2 {
		t.Errorf("%d sign-ins, for %v", signedIn, asked)
	}
	bastion.Drop()
	if got := a.admin.value(id, "SELECT 'again'"); got != "again" {
		t.Error(got)
	}
	a.admin.send("POST", path+"/test", object{}).want(http.StatusOK)

	shown := a.admin.send("GET", path, nil).want(http.StatusOK)
	if got := shown.decode(); got["ssh_host_key_fingerprint"] != ssh.FingerprintSHA256(bastion.HostKey.PublicKey()) || got["ssh_username"] != "tunnel" {
		t.Errorf("shown: %v", got)
	}
	secretPart := strings.Split(string(bastion.UserKey.Reveal()), "\n")[1]
	stored := scan[[]byte](t, a.metadata, "SELECT ssh_key_ciphertext FROM plotgres.connections WHERE id = $1", id)
	if len(stored) == 0 || bytes.Contains(stored, []byte(secretPart)) {
		t.Error("the key is not stored encrypted")
	}
	for name, text := range map[string]string{"creating": created.body, "reading": shown.body, "the log": a.logs.String()} {
		if strings.Contains(text, secretPart) {
			t.Errorf("%s shows the key", name)
		}
	}

	bastion.Behave(testssh.Behavior{Refuse: ssh.Prohibited})
	a.admin.send("POST", path+"/test", object{}).wantError(http.StatusUnprocessableEntity, "data_server_ssh_forwarding")
}

func TestSSHTunnelRules(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	bastion := testssh.New(t)
	settings := with(a.settings, through(bastion)...)
	otherKey, otherSigner := testssh.NewKey(t)
	otherHostKey := testssh.PublicLine(otherSigner.PublicKey())
	for code, change := range map[string][]any{
		"ssh_host_key_required": {"ssh_host_key", " "},
		"invalid_ssh_host_key":  {"ssh_host_key", "ssh-ed25519 AAAA"},
		"ssh_key_required":      {"ssh_key", nil},
		"invalid_ssh_key":       {"ssh_key", "x"},
		"invalid_ssh_username":  {"ssh_username", ""},
		"invalid_ssh_port":      {"ssh_port", -1},
		"invalid_connection":    {"ssh_host", "bastion:22"},
	} {
		for _, path := range []string{"/api/connections", "/api/connections/test"} {
			a.admin.send("POST", path, with(settings, change...)).wantError(http.StatusUnprocessableEntity, code)
		}
	}
	a.admin.send("POST", "/api/connections/test", with(settings, "ssh_host_key", otherHostKey)).wantError(http.StatusUnprocessableEntity, "data_server_ssh_host_key")
	a.admin.send("POST", "/api/connections/test", with(settings, "ssh_key", string(otherKey.Reveal()))).wantError(http.StatusUnprocessableEntity, "data_server_ssh_authentication")

	id := a.admin.send("POST", "/api/connections", settings).want(http.StatusCreated).id()
	path := "/api/connections/" + id
	keep := func(changes ...any) object { return with(with(settings, "ssh_key", nil, "password", nil), changes...) }
	// The tunnel decides where the password goes.
	for name, change := range map[string][]any{
		"host": {"ssh_host", "localhost"}, "port": {"ssh_port", 1}, "user": {"ssh_username", "other"}, "host key": {"ssh_host_key", otherHostKey},
	} {
		a.admin.send("PUT", path, keep(change...)).wantError(http.StatusUnprocessableEntity, "ssh_key_required")
		a.admin.send("POST", path+"/test", keep(change...)).wantError(http.StatusUnprocessableEntity, "ssh_key_required")
		a.admin.send("PUT", path, with(keep(change...), "ssh_key", settings["ssh_key"])).wantError(http.StatusUnprocessableEntity, "password_required")
		if t.Failed() {
			t.Fatalf("after changing the %s", name)
		}
	}
	a.admin.send("PUT", path, keep("ssh_host", "")).wantError(http.StatusUnprocessableEntity, "password_required")
	// The names in front of a key do not make it another one.
	a.admin.send("PUT", path, keep("name", "Renamed", "ssh_host_key", "bastion "+settings["ssh_host_key"].(string))).want(http.StatusOK)
	a.admin.send("POST", path+"/test", object{}).want(http.StatusOK)
	// The key of the tunnel has nothing to do with the user of the database.
	a.admin.send("PUT", path, keep("username", "other", "password", "x")).want(http.StatusOK)
	a.admin.send("PUT", path, settings).want(http.StatusOK)

	for column, code := range map[string]string{"ssh_host": "password_unreadable", "ssh_host_key": "password_unreadable"} {
		if _, err := a.metadata.Exec(t.Context(), "UPDATE plotgres.connections SET "+column+" = 'elsewhere' WHERE id = $1", id); err != nil {
			t.Fatal(err)
		}
		a.admin.send("POST", "/api/connections/"+id+"/run", object{"sql": "SELECT 1"}).wantError(http.StatusConflict, code)
		a.admin.send("PUT", path, settings).want(http.StatusOK)
	}
	a.admin.send("PUT", path, a.settings).want(http.StatusOK)
	if stored := scan[[]byte](t, a.metadata, "SELECT ssh_key_ciphertext FROM plotgres.connections WHERE id = $1", id); stored != nil {
		t.Error("the key stayed without a tunnel")
	}
	a.admin.value(id, "SELECT 1")
}

func TestReadingTheHostKeyOfAnSSHServer(t *testing.T) {
	t.Parallel()
	a := newAPI(t, func(c *config.Config) { c.AllowedHosts = []string{"127.0.0.1"} })
	bastion := testssh.New(t)
	where := object{"host": "127.0.0.1", "port": int(bastion.Port)}
	got := a.admin.send("POST", "/api/connections/ssh-host-key", where).want(http.StatusOK).decode()
	if got["host_key"] != testssh.PublicLine(bastion.HostKey.PublicKey()) || got["fingerprint"] != ssh.FingerprintSHA256(bastion.HostKey.PublicKey()) {
		t.Errorf("got %v", got)
	}
	if signedIn, _ := bastion.Seen(); signedIn != 0 {
		t.Error("somebody signed in")
	}
	a.admin.send("POST", "/api/connections/ssh-host-key", with(where, "host", "localhost")).wantError(http.StatusUnprocessableEntity, "data_server_not_allowed")
	a.admin.send("POST", "/api/connections/ssh-host-key", with(where, "port", 1)).wantError(http.StatusUnprocessableEntity, "data_server_ssh_unreachable")
	a.person("Editor", server.RoleEditor).send("POST", "/api/connections/ssh-host-key", where).want(http.StatusForbidden)
	last := 0
	for range 25 {
		last = a.admin.send("POST", "/api/connections/ssh-host-key", with(where, "port", 1)).status
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("the last of many answered %d", last)
	}
}

func TestANewWayInNeedsTheSecondFactorToo(t *testing.T) {
	t.Parallel()
	a, app := withApplications(t, withGroups)
	ada := a.person("Ada", server.RoleAdministrator)
	needs := func(what string, answer answer, code bool) {
		t.Helper()
		if got := answer.want(http.StatusOK).decode(); got["needs_password"] != true || got["needs_code"] != code {
			t.Errorf("%s: needs_password is %v and needs_code %v", what, got["needs_password"], got["needs_code"])
		}
	}
	forms := func(code bool) {
		t.Helper()
		for _, path := range []string{"/api/account/tokens", "/api/api-settings", "/api/embedding"} {
			needs(path, ada.send("GET", path, nil), code)
		}
		needs("an application", ada.send("POST", "/api/oauth/check", object{"query": app.query()}), code)
	}
	a.admin.send("PUT", "/api/users/"+ada.id+"/password", object{"password": latePassword}).want(http.StatusNoContent)
	*ada = *ada.again("another session")
	forms(false)
	ada.send("POST", "/api/embedding/keys", object{"name": "Portal"}).wantError(http.StatusForbidden, "wrong_password")
	begun := ada.send("POST", "/api/account/second-factor", object{"password": latePassword}).want(http.StatusOK).decode()
	secret := begun["secret"].(string)
	recovery := ada.send("PUT", "/api/account/second-factor", object{"ticket": begun["ticket"], "code": appCode(t, secret, 0)}).want(http.StatusOK).decode()["recovery_codes"].([]any)
	forms(true)
	token := object{"name": "Program", "scopes": []string{"library:read"}, "expires_in_days": 30, "password": latePassword}
	for i, way := range []struct {
		path   string
		body   object
		status int
	}{
		{"/api/account/tokens", token, http.StatusCreated},
		{"/api/tokens", with(token, "role", "viewer"), http.StatusCreated},
		{"/api/embedding/keys", object{"name": "Portal", "password": latePassword}, http.StatusCreated},
		{"/api/oauth/agree", with(app.agreement("library:read"), "password", latePassword), http.StatusOK},
	} {
		ada.send("POST", way.path, way.body).wantError(http.StatusForbidden, "second_factor_required")
		ada.send("POST", way.path, with(way.body, "code", "aaaa-aaaa-aaaa-aaaa")).wantError(http.StatusForbidden, "wrong_code")
		ada.send("POST", way.path, with(way.body, "code", recovery[i])).want(way.status)
	}
	// The way to a provider begins only after that.
	ada.send("POST", "/api/account/identities/oidc", object{"password": latePassword}).wantError(http.StatusForbidden, "second_factor_required")
	// Nothing was left behind by those that were refused.
	for table, want := range map[string]int{"api_tokens": 3, "api_token_applications": 1, "embed_keys": 1} {
		if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres."+table); n != want {
			t.Errorf("%d rows in %s, want %d", n, table, want)
		}
	}
	// The log tells it from a change of the second factor.
	if logs := a.logs.String(); !strings.Contains(logs, "a new way in, such as a token or a provider, was refused") || strings.Contains(logs, "a change of the second factor was refused") {
		t.Error("the log does not say what was refused")
	}
}

// Requiring a second factor ends the sessions that began without one. What an application holds is like every token: it
// goes on, and connecting again needs a new sign-in.
func TestApplicationsWhenASecondFactorIsRequired(t *testing.T) {
	t.Parallel()
	a, app := withApplications(t)
	ada := a.person("Ada", server.RoleEditor)
	held := app.connect(ada, "library:read")
	a.exec("UPDATE plotgres.sessions SET password_only = user_id = $1", ada.id)
	a.admin.send("PUT", "/api/sign-in/settings", object{"second_factor_required": true}).want(http.StatusOK)
	ada.send("POST", "/api/oauth/check", object{"query": app.query()}).wantError(http.StatusUnauthorized, "sign_in_required")
	ada.send("POST", "/api/oauth/agree", app.agreement("library:read")).wantError(http.StatusUnauthorized, "sign_in_required")
	if !held.works() {
		t.Error("the application stopped")
	}
	next := app.hold(app.fetch(app.refreshForm(held.refresh)))
	if !next.works() {
		t.Error("the application cannot go on")
	}
}

// What another site shows, and the places of a map, come through a tunnel as they come directly.
func TestEmbedsAndMapsThroughAnSSHTunnel(t *testing.T) {
	t.Parallel()
	testdb.NeedPostGIS(t)
	p := newPortal(t)
	p.execData("CREATE EXTENSION postgis")
	bastion := testssh.New(t)
	p.admin.send("PUT", "/api/connections/"+p.orders, with(p.settings, append(through(bastion), "name", "Orders")...)).want(http.StatusOK)
	if got := p.ada().rows(nil); got != `["a1"] ["a2"]` {
		t.Errorf("Ada sees %s", got)
	}
	place := p.api.question(p.orders, "SELECT ST_SetSRID(ST_MakePoint(4.9, 52.37), 4326) AS place", "visualization", object{"type": "map", "x_column": "place", "series": []object{}})
	isMap := func(what string) {
		t.Helper()
		if got := p.admin.send("POST", "/api/questions/"+place+"/run", object{}).want(http.StatusOK).body; !strings.Contains(got, `{\"type\":\"Point\",\"coordinates\":[4.9,52.37]}`) {
			t.Errorf("%s: %s", what, got)
		}
	}
	isMap("a map")
	if _, asked := bastion.Seen(); len(asked) == 0 {
		t.Error("nothing went through the tunnel")
	}
	bastion.Drop()
	isMap("after the tunnel broke")
}

// The guide has a statement that shows what still needs an earlier key. Every column with the name of a key belongs there.
func TestTheGuideFindsWhatNeedsAnEncryptionKey(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	guide, err := os.ReadFile("../../docs/security.md")
	if err != nil {
		t.Fatal(err)
	}
	_, statement, _ := strings.Cut(string(guide), "SELECT key_id, string_agg")
	statement, _, found := strings.Cut(statement, "```")
	if !found {
		t.Fatal("the statement is not in the guide")
	}
	statement = "SELECT key_id, string_agg" + statement

	certificate, key := newClientPair(t)
	bastion := testssh.New(t)
	id := a.connection("name", "Tunnel")
	a.admin.send("PUT", "/api/connections/"+id, with(a.settings, append(through(bastion), "name", "Tunnel", "tls_mode", "require", "client_certificate", certificate, "client_key", key)...)).want(http.StatusOK)
	a.signedConnection("name", "Signed")
	a.site("Portal")
	a.admin.paste(id, "vip", "1", "private", true)
	ada := a.person("Ada", server.RoleViewer)
	_, setup := (&lateScene{api: a}).beginFactor(ada)
	ada.send("PUT", "/api/account/second-factor", setup).want(http.StatusOK)
	rows, _ := a.metadata.Query(t.Context(), statement)
	type shared struct{ key, names string }
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (s shared, err error) { return s, row.Scan(&s.key, &s.names) })
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatalf("one key, and the rows are %v", all)
	}
	for _, name := range []string{"Tunnel (client key)", "Tunnel (SSH key)", "Signed (key for who runs a query)", "(second factor of " + ada.email + ")", "(key of the site Portal)", "(list vip, private to " + a.admin.email + ")"} {
		if !strings.Contains(all[0].names, name) {
			t.Errorf("%q is not in %q", name, all[0].names)
		}
	}
	rows, _ = a.metadata.Query(t.Context(), "SELECT DISTINCT table_name || '.' || column_name FROM information_schema.columns WHERE column_name LIKE '%key\\_id' AND table_name <> 'question_results' ORDER BY 1")
	columns, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	t.Log(columns)
	for _, column := range columns {
		table, name, _ := strings.Cut(column, ".")
		// The signing secret of a webhook is stored together with its address, always with the same key.
		if column != "webhooks.secret_key_id" && (!strings.Contains(statement, "plotgres."+table) || !strings.Contains(statement, name)) {
			t.Errorf("the guide does not have %s", column)
		}
	}
}
