//go:build integration

package main

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testssh"
)

// signedConnection sets everything up as an administrator does, and returns the key too.
func (a *api) signedConnection(changes ...any) (connection, key string) {
	a.t.Helper()
	setup := a.admin.send("POST", "/api/connections/identity-setup", object{}).want(http.StatusOK).decode()
	a.execData(setup["sql"].(string))
	key = setup["identity_key"].(string)
	return a.connection(append([]any{"expose_user_identity", true, "identity_key", key}, changes...)...), key
}

func TestSettingUpTheSignedIdentity(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	setup := a.admin.send("POST", "/api/connections/identity-setup", object{}).want(http.StatusOK).decode()
	key, sql := setup["identity_key"].(string), setup["sql"].(string)
	if strings.Contains(sql, key) {
		t.Error("the SQL has the key itself, not only its blocks")
	}
	settings := with(a.settings, "expose_user_identity", true, "identity_key", key)
	refused := func(settings object, code string) {
		t.Helper()
		a.admin.send("POST", "/api/connections/test", settings).wantError(http.StatusUnprocessableEntity, code)
	}
	refused(settings, "refused_identity_not_set_up")
	a.execData(sql)
	a.admin.send("POST", "/api/connections/test", settings).want(http.StatusOK)
	refused(with(settings, "identity_key", strings.Repeat("0", 64)), "refused_identity_key_differs")
	refused(with(settings, "identity_key", "short"), "invalid_identity_key")
	a.admin.send("POST", "/api/connections", with(settings, "identity_key", "short")).wantError(http.StatusUnprocessableEntity, "invalid_identity_key")

	id := a.connection("expose_user_identity", true, "identity_key", key)
	path := "/api/connections/" + id
	has := func(want bool) {
		t.Helper()
		if got := a.admin.send("GET", path, nil).want(http.StatusOK).decode()["identity_key_id"]; (got != "") != want {
			t.Errorf("identity_key_id is %v, want one: %t", got, want)
		}
	}
	has(true)
	// It stays unless the request says something about it.
	a.admin.send("PUT", path, with(a.settings, "expose_user_identity", true, "row_limit", 50)).want(http.StatusOK)
	has(true)
	a.admin.send("POST", path+"/test", object{}).want(http.StatusOK)
	if got := a.admin.value(id, "SELECT plotgres_identity.email()"); got != a.admin.email {
		t.Errorf("the database takes the administrator for %q", got)
	}
	// A new key takes the old one away.
	a.admin.send("POST", "/api/connections/identity-setup", object{"replaces": []string{"' OR true --"}}).wantError(http.StatusUnprocessableEntity, "invalid_replaces")
	again := a.admin.send("POST", "/api/connections/identity-setup", object{"replaces": []any{setup["identity_key_id"]}}).want(http.StatusOK).decode()
	a.execData(again["sql"].(string))
	a.admin.send("POST", path+"/test", object{}).wantError(http.StatusUnprocessableEntity, "refused_identity_key_differs")
	a.admin.send("PUT", path, with(a.settings, "expose_user_identity", true, "identity_key", again["identity_key"])).want(http.StatusOK)
	if got := a.admin.value(id, "SELECT plotgres_identity.email()"); got != a.admin.email {
		t.Errorf("with the new key, the database takes the administrator for %q", got)
	}

	a.admin.send("PUT", path, with(a.settings, "expose_user_identity", true, "identity_key", "")).want(http.StatusOK)
	has(false)
	// A form that was open since before still counts on the key. Nothing of it is saved.
	stale := with(a.settings, "expose_user_identity", true, "sign_user_identity", true, "row_limit", 77)
	a.admin.send("PUT", path, stale).wantError(http.StatusUnprocessableEntity, "identity_key_required")
	a.admin.send("POST", path+"/test", stale).wantError(http.StatusUnprocessableEntity, "identity_key_required")
	a.admin.send("POST", "/api/connections", stale).wantError(http.StatusUnprocessableEntity, "identity_key_required")
	if got := a.admin.send("GET", path, nil).decode()["row_limit"]; got == 77.0 {
		t.Error("the stale form was saved")
	}
	a.admin.send("PUT", path, with(a.settings, "expose_user_identity", true, "identity_key", again["identity_key"])).want(http.StatusOK)
	has(true)
	// Without a person to name there is nothing to sign.
	a.admin.send("PUT", path, with(a.settings, "expose_user_identity", false)).want(http.StatusOK)
	has(false)

	a.admin.send("PUT", path, with(a.settings, "expose_user_identity", true, "identity_key", again["identity_key"])).want(http.StatusOK)
	a.admin.send("DELETE", path, nil).want(http.StatusNoContent)
	// Whoever owns the database learns from this which key to remove.
	first, second := setup["identity_key_id"], again["identity_key_id"]
	want := fmt.Sprintf(">%v %v>%v %v> >%v %v> >%v %v>", first, first, second, second, second, second, second, second)
	if got := scan[string](t, a.metadata, `SELECT string_agg(c.old_value || '>' || c.new_value, ' ' ORDER BY e.occurred_at, e.id)
		FROM plotgres.audit_events e JOIN plotgres.audit_event_changes c ON c.event_id = e.id WHERE c.field = 'identity_key'`); got != want {
		t.Errorf("the audit log has %s, want %s", got, want)
	}
	audit := a.admin.send("GET", "/api/audit-events", nil).want(http.StatusOK).body
	for _, secret := range []string{key, again["identity_key"].(string)} {
		if strings.Contains(audit, secret) || strings.Contains(a.logs.String(), secret) ||
			strings.Contains(a.admin.send("GET", "/api/connections", nil).body, secret) {
			t.Error("the key is shown")
		}
	}
}

// SQL that somebody ran but never saved leaves a key that works. The test names it, and not those of other connections.
func TestUnusedIdentityKeysAreNamed(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection, _ := a.signedConnection()
	_, _ = a.signedConnection("name", "Another")
	unused := func() string {
		t.Helper()
		return fmt.Sprint(a.admin.send("POST", "/api/connections/"+connection+"/test", object{}).want(http.StatusOK).decode()["unused_identity_keys"])
	}
	if got := unused(); got != "[]" {
		t.Errorf("unused = %s", got)
	}
	forgotten := a.admin.send("POST", "/api/connections/identity-setup", object{}).want(http.StatusOK).decode()
	a.execData(forgotten["sql"].(string))
	if got, want := unused(), fmt.Sprintf("[%v]", forgotten["identity_key_id"]); got != want {
		t.Errorf("unused = %s, want %s", got, want)
	}
}

func TestSignedIdentityOfPeople(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection, _ := a.signedConnection()
	a.execData(`CREATE TABLE orders (owner text, country text); ALTER TABLE orders ENABLE ROW LEVEL SECURITY; GRANT SELECT ON orders TO ` + a.reader + `;
		CREATE POLICY own ON orders USING (owner = (SELECT plotgres_identity.email()))`)
	question := a.question(connection, "SELECT DISTINCT country FROM orders")
	countries := map[*person]string{}
	for _, name := range []string{"Ada", "Bob"} {
		p := a.person(name, server.RoleEditor)
		a.grant(connection, p, access.SQL)
		a.execData(fmt.Sprintf("INSERT INTO orders SELECT '%s', 'country of %s' FROM generate_series(1, 10)", p.email, name))
		countries[p] = name
	}
	a.execData("ANALYZE orders")
	for range 2 {
		for p, name := range countries {
			want := "country of " + name
			if r := parse(t, p.send("POST", "/api/questions/"+question+"/run", object{}).want(http.StatusOK).body); len(r.rows) != 1 || *r.rows[0][0] != want {
				t.Errorf("a question shows %s %v %v", name, r.rows, r.last)
			}
			// It reads the rows in a session that Plotgres borrows.
			if got := p.valuesOf(connection, "orders", "country"); got != "["+want+"]rows" {
				t.Errorf("the suggestions show %s %s", name, got)
			}
		}
	}
	for p, name := range countries {
		for _, setting := range []string{"plotgres.user", "plotgres.signed_user"} {
			for other, theirs := range countries {
				got := p.send("POST", "/api/connections/"+connection+"/run", object{"sql": "SELECT query_to_xml(CASE WHEN set_config('" + setting + "', '" +
					other.email + "', true) IS NOT NULL THEN 'SELECT DISTINCT country FROM orders' END, true, false, '')::text"}).want(http.StatusOK).body
				if other != p && strings.Contains(got, "country of "+theirs) {
					t.Errorf("%s sees rows of %s with %s: %s", name, theirs, setting, got)
				}
			}
		}
	}
	// What has nobody to name stays impossible, as without the signature.
	a.admin.send("PUT", "/api/questions/"+question+"/schedule", daily).wantError(http.StatusUnprocessableEntity, "schedule_identity")
}

func TestIdentityKeyGetsTheNewEncryptionKey(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection, _ := a.signedConnection()
	old := a.config.EncryptionKey
	works := func(at *api) {
		t.Helper()
		if got := at.admin.at(at).value(connection, "SELECT plotgres_identity.email()"); got != a.admin.email {
			t.Errorf("the database takes the administrator for %q", got)
		}
	}
	a.config.EncryptionKey, a.config.PreviousEncryptionKeys = config.NewSecret(bytes.Repeat([]byte{1}, 32)), []config.Secret{old}
	b := a.another()
	works(b)
	// Saving the connection encrypts it again.
	b.admin.at(b).send("PUT", "/api/connections/"+connection, with(with(a.settings, "password", nil), "expose_user_identity", true)).want(http.StatusOK)
	a.config.PreviousEncryptionKeys = nil
	works(a.another())
	a.config.EncryptionKey = old
	d := a.another()
	d.admin.at(d).send("POST", "/api/connections/"+connection+"/run", object{"sql": "SELECT 1"}).wantError(http.StatusConflict, "password_unreadable")
}

// The tunnel is another way to the same database, and the server there names the transaction. Two connections with the
// same tunnel and different keys must not get the sessions of each other.
func TestSignedIdentityThroughAnSSHTunnel(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	bastion := testssh.New(t)
	connection, _ := a.signedConnection(through(bastion)...)
	email := func() string { return a.admin.value(connection, "SELECT plotgres_identity.email()") }
	if got := email(); got != a.admin.email {
		t.Errorf("the database takes the administrator for %q", got)
	}
	if _, asked := bastion.Seen(); len(asked) == 0 {
		t.Error("nothing went through the tunnel")
	}
	again := a.admin.send("POST", "/api/connections/identity-setup", object{}).want(http.StatusOK).decode()
	a.execData("DELETE FROM plotgres_identity.keys; " + again["sql"].(string))
	if got := a.admin.send("POST", "/api/connections/"+connection+"/run", object{"sql": "SELECT 1"}).body; !strings.Contains(got, "refused_identity_key_differs") {
		t.Errorf("with the old key: %s", got)
	}
	settings := with(with(a.settings, through(bastion)...), "expose_user_identity", true, "identity_key", again["identity_key"])
	a.admin.send("PUT", "/api/connections/"+connection, settings).want(http.StatusOK)
	if got := email(); got != a.admin.email {
		t.Errorf("with the new key, the database takes the administrator for %q", got)
	}
}

// What is wrong is not always the user of the database, so others only read that the setup has to be checked.
func TestRefusedSignatureInGeneralWords(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection, _ := a.signedConnection()
	question := a.question(connection, "SELECT 1")
	editor := a.person("Ada", server.RoleEditor)
	a.grant(connection, editor, access.SQL)
	a.execData("DELETE FROM plotgres_identity.keys")
	for _, path := range []string{"/api/connections/" + connection + "/schema/refresh", "/api/questions/" + question + "/run"} {
		got := editor.send("POST", path, object{})
		if !strings.Contains(got.body, `"connection_refused"`) || !strings.Contains(got.body, "An administrator has to check its setup") ||
			strings.Contains(got.body, "database user") || strings.Contains(got.body, a.reader) {
			t.Errorf("%s: an editor reads %s", path, got.body)
		}
		if got := a.admin.send("POST", path, object{}).body; !strings.Contains(got, `"refused_identity_key_differs"`) {
			t.Errorf("%s: an administrator reads %s", path, got)
		}
	}
}
