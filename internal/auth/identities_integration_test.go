//go:build integration

package auth

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/store/schema"
	"github.com/Sealos/plotgres/internal/testdb"
)

const (
	issuer      = "https://issuer.test"
	otherIssuer = "https://other.test"
)

// providers are two that can connect everyone at example.com.
func providers() []Provider {
	return []Provider{
		{ID: "oidc", Name: "Example Inc.", Issuers: []Issuer{{URL: issuer, Domains: []string{"example.com"}}}},
		{ID: "google", Name: "Google", Issuers: []Issuer{{URL: otherIssuer, Domains: []string{"example.com"}}}},
	}
}

// connect does what a sign-in through a provider leaves behind.
func (a *app) connect(user, issuer string) {
	a.t.Helper()
	a.exec("INSERT INTO plotgres.user_identities (user_id, issuer, subject, domain) VALUES ($1, $2, $3, 'example.com')", user, issuer, user)
	a.exec("UPDATE plotgres.users SET connect_by_email = false WHERE id = $1", user)
}

func (a *app) forgetPassword(user string) {
	a.t.Helper()
	a.exec("UPDATE plotgres.users SET password_hash = NULL WHERE id = $1", user)
}

// events are the last actions about a user, by anyone, the oldest first.
func (a *app) events(user string) string {
	a.t.Helper()
	var actions string
	err := a.db.QueryRow(a.t.Context(), `SELECT coalesce(string_agg(action, ' ' ORDER BY occurred_at, id), '') FROM plotgres.audit_events
		WHERE target_id = $1 OR actor_id = $1`, user).Scan(&actions)
	if err != nil {
		a.t.Fatal(err)
	}
	return actions
}

func TestWhoeverHasOnlyAProviderGetsNoLink(t *testing.T) {
	t.Parallel()
	a, mail := mailApp(t)
	admin := a.administrator()
	only := admin.create("only@example.com", server.RoleViewer)
	a.connect(only, issuer)
	a.forgetPassword(only)
	both := admin.create("both@example.com", server.RoleViewer)
	a.connect(both, issuer)
	admin.invite("invited@example.com", server.RoleViewer)
	// This one connects a provider while the message waits.
	later, _ := admin.invite("later@example.com", server.RoleViewer)
	a.sendResetLink(t.Context(), forgottenPassword{t.Context(), "later@example.com", func() {}})
	a.connect(later, issuer)

	unknown := a.client().forgot("nobody@example.com").want(http.StatusNoContent)
	for _, email := range []string{"only@example.com", "both@example.com", "invited@example.com"} {
		answer := a.client().forgot(email).want(http.StatusNoContent)
		if answer.Body.Len() != 0 || len(answer.Header()) != len(unknown.Header()) {
			t.Errorf("%s gets %v %s", email, answer.Header(), answer.Body)
		}
	}
	a.work()
	eventually(t, "every request is done", func() bool { return strings.Count(a.logs.String(), "new password requested") == 5 })
	eventually(t, "nothing waits", func() bool { return a.count("deliveries WHERE status = 'waiting'") == 0 })
	got := map[string]bool{}
	for _, message := range mail.all() {
		got[message.to] = true
	}
	if len(got) != 2 || !got["both@example.com"] || !got["invited@example.com"] {
		t.Errorf("messages went to %v", got)
	}
	// Nothing is even tried for someone who had a provider before.
	if n := a.count("deliveries WHERE recipient = 'only@example.com'"); n != 0 {
		t.Errorf("%d messages were stored", n)
	}
	if n := a.count("password_reset_links"); n != 2 {
		t.Errorf("%d links", n)
	}
}

func TestAForgottenPasswordDisconnects(t *testing.T) {
	t.Parallel()
	a, mail := mailApp(t)
	a.methods.Providers = providers()
	a.work()
	admin := a.administrator()
	for i, test := range []struct {
		name   string
		choice any
		left   int
		events string
	}{
		{"nothing", nil, 0, "identity_removed identity_removed password_chosen"},
		{"yes", true, 0, "identity_removed identity_removed password_chosen"},
		{"no", false, 2, "password_forgotten password_chosen"},
	} {
		email := test.name + "@example.com"
		id := admin.create(email, server.RoleViewer)
		a.connect(id, issuer)
		a.connect(id, otherIssuer)
		a.client().forgot(email).want(http.StatusNoContent)
		token, _ := mail.next(t, i+1, email)
		checked := a.client().check(token).want(http.StatusOK)
		if checked.decode()["disconnects_providers"] != true || strings.Contains(checked.Body.String(), "Google") || strings.Contains(checked.Body.String(), "issuer") {
			t.Errorf("%s: the check says %s", test.name, checked.Body)
		}
		body := object{"token": token, "password": chosenPassword}
		if test.choice != nil {
			body["disconnect_providers"] = test.choice
		}
		a.client().send("POST", "/api/password-link", body).want(http.StatusNoContent)
		if n := a.count("user_identities WHERE user_id = '" + id + "'"); n != test.left {
			t.Errorf("%s: %d providers are left, want %d", test.name, n, test.left)
		}
		if events := a.events(id); !strings.HasSuffix(events, test.events) {
			t.Errorf("%s: events = %s", test.name, events)
		}
	}
	if n := a.count("audit_event_changes WHERE field = 'provider' AND old_value IN ('Google', 'Example Inc.')"); n != 4 {
		t.Errorf("%d providers are named", n)
	}

	// Without a provider there is nothing to ask.
	admin.create("without@example.com", server.RoleViewer)
	a.client().forgot("without@example.com").want(http.StatusNoContent)
	token, _ := mail.next(t, 4, "without@example.com")
	if checked := a.client().check(token).want(http.StatusOK).decode(); checked["disconnects_providers"] != false {
		t.Errorf("the check says %v", checked)
	}
	// With a link from an administrator, who has decided about the providers, they stay.
	kept := admin.create("kept@example.com", server.RoleViewer)
	a.connect(kept, issuer)
	given := admin.send("POST", "/api/users/"+kept+"/password-link", object{"has_password": true, "disconnect_providers": false}).want(http.StatusCreated).decode()["token"].(string)
	if checked := a.client().check(given).want(http.StatusOK).decode(); checked["disconnects_providers"] != false {
		t.Errorf("the check says %v", checked)
	}
	a.client().choose(given, chosenPassword).want(http.StatusNoContent)
	if n := a.count("user_identities WHERE user_id = '" + kept + "'"); n != 1 {
		t.Errorf("%d providers are left", n)
	}
}

func TestAPasswordFromAnAdministratorDisconnects(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.methods.Providers = providers()
	admin := a.administrator()
	id := admin.create("bo@example.com", server.RoleViewer)
	a.connect(id, issuer)
	path := "/api/users/" + id + "/password"
	admin.send("PUT", path, object{"password": chosenPassword, "disconnect_providers": false}).want(http.StatusNoContent)
	if n := a.count("user_identities"); n != 1 {
		t.Errorf("%d providers are left", n)
	}
	admin.send("PUT", path, object{"password": chosenPassword}).want(http.StatusNoContent)
	if n := a.count("user_identities"); n != 0 {
		t.Errorf("%d providers are left", n)
	}
	if events := a.events(id); !strings.HasSuffix(events, "password_set identity_removed password_set") {
		t.Errorf("events = %s", events)
	}
}

func TestInviteAgain(t *testing.T) {
	t.Parallel()
	a, mail := mailApp(t)
	admin := a.administrator()
	add := func(name string) (path string) {
		return "/api/users/" + admin.create(name+"@example.com", server.RoleViewer)
	}
	bo, signedIn, gone, used := add("bo"), add("signed-in"), add("gone"), add("used")
	a.signedIn("signed-in@example.com", passwordOf("signed-in@example.com"))
	admin.send("PATCH", gone, object{"active": false}).want(http.StatusOK)
	a.exec("UPDATE plotgres.users SET connect_by_email = false WHERE email = 'used@example.com'")
	outside := "/api/users/" + admin.create("outside@example.org", server.RoleViewer)
	admin.send("POST", bo+"/invitation", nil).wantError(http.StatusConflict, "password_sign_in_on")

	a.methods = Methods{PasswordsOff: true, Providers: providers()}
	for path, want := range map[string]string{
		signedIn: "signed_in_before", gone: "user_inactive", used: "email_does_not_connect", outside: "recipient_not_allowed",
		"/api/users/00000000-0000-0000-0000-000000000000": "not_found",
	} {
		if got := admin.send("POST", path+"/invitation", nil).errorCode(); got != want {
			t.Errorf("error = %s, want %s", got, want)
		}
	}
	// The second one replaces the first, which still waits.
	for range 2 {
		admin.send("POST", bo+"/invitation", nil).want(http.StatusNoContent)
	}
	a.work()
	eventually(t, "nothing waits", func() bool { return a.count("deliveries WHERE status = 'waiting'") == 0 })
	sent := mail.all()
	if len(sent) != 1 || sent[0].to != "bo@example.com" || sent[0].Link.URL != home.String() {
		t.Fatalf("messages = %+v", sent)
	}
	if n := a.count("audit_events WHERE action = 'invitation_requested'"); n != 2 {
		t.Errorf("%d events", n)
	}

	for i := range a.methods.Providers {
		a.methods.Providers[i].Issuers[0].Domains = []string{"example.org"}
	}
	admin.send("POST", bo+"/invitation", nil).wantError(http.StatusUnprocessableEntity, "no_provider_for_email")
}

func TestWithoutEmailAndPasswords(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	input := object{"email": "bo@example.com", "name": "Bo", "role": "viewer", "send_email": true}
	answer := admin.send("POST", "/api/users", input)
	answer.wantError(http.StatusConflict, "email_not_configured")
	if !strings.Contains(answer.Body.String(), "link") {
		t.Errorf("the answer is %s", answer.Body)
	}
	a.methods = Methods{PasswordsOff: true, Providers: providers()}
	answer = admin.send("POST", "/api/users", input)
	answer.wantError(http.StatusConflict, "email_not_configured")
	if strings.Contains(answer.Body.String(), "link") {
		t.Errorf("the answer suggests a link: %s", answer.Body)
	}
}

func TestAnAdministratorKeepsAWayIn(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.methods.Providers = providers()
	admin := a.administrator()
	id := admin.create("second@example.com", server.RoleAdministrator)
	second := a.signedIn("second@example.com", passwordOf("second@example.com"))
	a.connect(id, issuer)
	a.connect(id, otherIssuer)
	a.forgetPassword(id)
	identity := func(issuer string) string {
		t.Helper()
		var found string
		if err := a.db.QueryRow(t.Context(), "SELECT id::text FROM plotgres.user_identities WHERE issuer = $1", issuer).Scan(&found); err != nil {
			t.Fatal(err)
		}
		return "/api/users/" + id + "/identities/" + found
	}
	// One of two is not the last way in. It ends the sessions.
	second.send("DELETE", identity(otherIssuer), nil).want(http.StatusNoContent)
	second.send("GET", "/api/account", nil).want(http.StatusUnauthorized)

	hash := hashToken("token")
	a.exec("INSERT INTO plotgres.sessions (token_hash, user_id, expires_at) VALUES ($1, $2, now() + interval '1 day')", hash, id)
	second.cookie = &http.Cookie{Name: a.public.CookieName(sessionCookie), Value: "token"}
	second.send("DELETE", identity(issuer), nil).wantError(http.StatusConflict, "only_way_in")
	second.send("GET", "/api/account", nil).want(http.StatusOK)
	// Somebody else may do it.
	admin.send("DELETE", identity(issuer), nil).want(http.StatusNoContent)
}

// A sign-in that waits for a user must hold the lock for identities already. If it took that
// one later, it and someone who connects a provider could wait for each other.
func TestIdentitiesAreLockedBeforeTheUser(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	id := a.administrator().create("bo@example.com", server.RoleViewer)
	a.connect(id, issuer)
	done := make(chan error, 1)
	err := store.InTx(t.Context(), a.db, func(tx pgx.Tx) error {
		if err := lockUser(t.Context(), tx, id); err != nil {
			return err
		}
		go func() {
			done <- store.InTx(t.Context(), a.db, func(tx pgx.Tx) error {
				_, err := a.findPerson(t.Context(), tx, Person{Issuer: issuer, Subject: id}, "Example Inc.", false)
				return err
			})
		}()
		const here = "database = (SELECT oid FROM pg_database WHERE datname = current_database())"
		countLocks := func(sql string, args ...any) (n int) {
			if err := a.db.QueryRow(t.Context(), "SELECT count(*) FROM "+sql, args...).Scan(&n); err != nil {
				t.Error(err)
			}
			return n
		}
		eventually(t, "the sign-in waits for the user", func() bool {
			return countLocks("pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") == 1
		})
		// The number must stay as it is: version 0.2.0 has it, and can run at the same time.
		key := "7203684113"
		if testdb.Schema() != schema.Default {
			key = "hashtextextended('plotgres lock 7203684113', 0)"
		}
		if n := countLocks("pg_locks WHERE locktype = 'advisory' AND granted AND " + here + " AND (classid::bigint << 32) + objid::bigint = " + key); n != 1 {
			t.Errorf("%d locks for identities are held", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
