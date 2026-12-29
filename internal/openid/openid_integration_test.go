//go:build integration

package openid

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/signin"
	"github.com/Sealos/plotgres/internal/store/storetest"
)

const (
	tenant      = "11111111-1111-4111-8111-111111111111"
	otherTenant = "22222222-2222-4222-8222-222222222222"
)

func openID(issuer string) config.OpenIDProvider {
	return config.OpenIDProvider{ID: config.OpenID, Issuer: issuer, AllowedDomains: []string{"example.org"}, DefaultRole: "viewer"}
}

func with(providers ...config.OpenIDProvider) config.SignIn {
	return config.SignIn{Providers: providers}
}

// atDex signs in at the real server and returns what it sends back.
func atDex(t *testing.T, address, email string) (code, state string) {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, CheckRedirect: func(r *http.Request, _ []*http.Request) error {
		if strings.HasPrefix(r.URL.String(), home.String()) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	page, err := client.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer page.Body.Close()
	content, _ := io.ReadAll(page.Body)
	if !regexp.MustCompile(`name="password"`).Match(content) {
		t.Fatalf("no form at %s: %d %s", page.Request.URL, page.StatusCode, content)
	}
	answer, err := client.PostForm(page.Request.URL.String(), url.Values{"login": {email}, "password": {"made-up password"}})
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	target, err := answer.Location()
	if err != nil {
		t.Fatalf("%s: %d", err, answer.StatusCode)
	}
	return target.Query().Get("code"), target.Query().Get("state")
}

func TestRealServer(t *testing.T) {
	t.Parallel()
	issuer := os.Getenv("PLOTGRES_TEST_OIDC_ISSUER")
	if issuer == "" {
		t.Fatal("PLOTGRES_TEST_OIDC_ISSUER is not set. Use make test-integration")
	}
	a := newApp(t, with(openID(issuer)), "", "")
	a.user("admin@example.com", "administrator")

	b := a.browser()
	code, state := atDex(t, b.begin("oidc"), "nele@example.org")
	if got := b.complete("oidc", code, state).want(http.StatusOK).body; got["return_to"] != "/questions" {
		t.Errorf("the answer is %v", got)
	}
	who := b.account()
	if who["email"] != "nele@example.org" || who["name"] != "Nele Newcomer" || who["role"] != "viewer" {
		t.Fatalf("signed in as %v", who)
	}
	// The same person again, and not a second account.
	b = a.browser()
	code, state = atDex(t, b.begin("oidc"), "nele@example.org")
	b.complete("oidc", code, state).want(http.StatusOK)
	if again := b.account(); again["id"] != who["id"] {
		t.Errorf("signed in as %v, then as %v", who, again)
	}
	// The code was used.
	b.begin("oidc")
	for email, want := range map[string]string{"ursula@example.org": "provider_account_refused", "oskar@example.net": "provider_account_refused"} {
		b := a.browser()
		code, state := atDex(t, b.begin("oidc"), email)
		b.complete("oidc", code, state).wantError(want)
		if b.account() != nil {
			t.Errorf("%s has a session", email)
		}
	}
	if got := a.text("SELECT count(*) FROM plotgres.users"); got != "2" {
		t.Errorf("%s users", got)
	}
}

func TestStateNonceAndVerifierBelongToTheBrowser(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	google := config.OpenIDProvider{ID: config.Google}
	a := newApp(t, with(openID(i.url), google), i.url+"/google", "")
	a.user("admin@example.com", "administrator")
	good := object{"email": "a@example.org", "email_verified": true}

	victim, attacker := a.browser(), a.browser()
	code, state := i.approve(attacker.begin("oidc"), i.url, good)
	// Someone is made to finish the sign-in of the attacker, or has none.
	victim.complete("oidc", code, state).wantError("sign_in_not_started")
	victim.begin("oidc")
	victim.complete("oidc", code, state).wantError("sign_in_not_started")
	// The attacker has the code of the victim, but not its verifier.
	stolen, _ := i.approve(victim.begin("oidc"), i.url, good)
	_, own := i.approve(attacker.begin("oidc"), i.url, good)
	attacker.complete("oidc", stolen, own).wantError("sign_in_not_confirmed")
	// It ended the sign-in, so even the right answer comes too late.
	attacker.complete("oidc", code, own).wantError("sign_in_not_started")

	// Another provider answers, in the place of the one that was asked.
	b := a.browser()
	code, state = i.approve(b.begin("oidc"), i.url, good)
	b.complete("google", code, state).wantError("sign_in_not_started")
	code, state = i.approve(b.begin("oidc"), i.url, good)
	b.send("POST", "/api/sign-in/oidc/complete", object{"code": code, "state": state, "iss": "https://other.example"}).wantError("sign_in_not_confirmed")
	code, state = i.approve(b.begin("oidc"), i.url, good)
	b.send("POST", "/api/sign-in/oidc/complete", object{"code": code, "state": state, "iss": i.url}).want(http.StatusOK)

	// A cookie that was changed, or that is for something else.
	b = a.browser()
	code, state = i.approve(b.begin("oidc"), i.url, good)
	b.cookies["plotgres_sign_in"] = "A" + b.cookies["plotgres_sign_in"][1:]
	b.complete("oidc", code, state).wantError("sign_in_not_started")

	b.begin("oidc")
	_, state = i.approve(b.begin("oidc"), i.url, good)
	b.send("POST", "/api/sign-in/oidc/complete", object{"state": state, "error": "access_denied"}).wantError("sign_in_cancelled")
	b.send("POST", "/api/sign-in/other", object{}).want(http.StatusNotFound)
}

func TestIssuerMustBeNamedIfTheProviderPromisesIt(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	i.metadata = object{"authorization_response_iss_parameter_supported": true}
	a := newApp(t, with(openID(i.url)), "", "")
	a.user("admin@example.com", "administrator")
	a.browser().signIn(i, "oidc", i.url, object{"email": "a@example.org", "email_verified": true}).wantError("sign_in_not_confirmed")
}

func TestTokensThatAreRefused(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	a := newApp(t, with(openID(i.url)), "", "")
	a.user("admin@example.com", "administrator")
	for name, claims := range map[string]object{
		"other issuer":          {"iss": "https://other.example"},
		"no issuer":             {"iss": nil},
		"other audience":        {"aud": "other"},
		"several audiences":     {"aud": []string{clientID, "other"}},
		"other party":           {"aud": []string{clientID, "other"}, "azp": "other"},
		"expired":               {"exp": time.Now().Add(-time.Minute).Unix()},
		"no expiry":             {"exp": nil},
		"not valid yet":         {"nbf": time.Now().Add(time.Hour).Unix()},
		"other nonce":           {"nonce": "other"},
		"no nonce":              {"nonce": nil},
		"no subject":            {"sub": nil},
		"subject of a novelist": {"sub": strings.Repeat("x", 256)},
	} {
		full := object{"email": "a@example.org", "email_verified": true}
		for claim, value := range claims {
			full[claim] = value
		}
		b := a.browser()
		if got := b.signIn(i, "oidc", i.url, full); got.status != http.StatusForbidden || got.body["error"].(object)["code"] != "sign_in_not_confirmed" {
			t.Errorf("%s: %d %v", name, got.status, got.body)
		}
		if b.account() != nil {
			t.Errorf("%s: there is a session", name)
		}
	}
	if got := a.text("SELECT count(*) FROM plotgres.users"); got != "1" {
		t.Errorf("%s users", got)
	}

	// Signed with a key that the provider does not publish.
	i.set(func() { i.signer = newKey(t) })
	a.browser().signIn(i, "oidc", i.url, object{"email": "a@example.org", "email_verified": true}).wantError("sign_in_not_confirmed")
	// The provider changes its key. Nothing has to be started again.
	i.set(func() { i.key, i.keyID, i.signer = i.signer, "two", nil })
	a.browser().signIn(i, "oidc", i.url, object{"email": "a@example.org", "email_verified": true}).want(http.StatusOK)
}

func TestWhoGetsWhichAccount(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	a := newApp(t, with(openID(i.url)), "", "")
	mail := func(email string, more ...any) object {
		claims := object{"email": email, "email_verified": true, "sub": email}
		for n := 0; n < len(more); n += 2 {
			claims[more[n].(string)] = more[n+1]
		}
		return claims
	}
	signIn := func(claims object) (*browser, reply) {
		b := a.browser()
		return b, b.signIn(i, "oidc", i.url, claims)
	}
	// For the token that does not say whether the email is verified.
	i.info = object{"sub": "editor@example.org"}

	// Nobody can become the first user in this way.
	_, got := signIn(mail("first@example.org"))
	got.wantError("setup_needed")
	a.user("admin@example.com", "administrator")

	// Not verified, or missing, or of another domain.
	editor := a.user("editor@example.org", "editor")
	for _, verified := range []any{false, "false", nil, "yes", 0} {
		_, got = signIn(mail("editor@example.org", "email_verified", verified))
		got.wantError("provider_account_refused")
	}
	for _, email := range []string{"a@example.net", "a@sub.example.org", "a@example.org.example.net", "a@example.net@example.org", ""} {
		if _, got = signIn(mail(email, "sub", "x")); got.status < 400 {
			t.Errorf("%q is accepted", email)
		}
	}

	// The email connects someone to the account that an administrator made, once.
	a.exec("INSERT INTO plotgres.password_links (user_id, token_hash, expires_at) VALUES ($1, sha256('x'), now() + interval '1 day')", editor)
	b, got := signIn(mail("Editor@Example.ORG", "sub", "editor", "email_verified", "true"))
	got.want(http.StatusOK)
	if who := b.account(); who["id"] != editor || who["role"] != "editor" {
		t.Errorf("signed in as %v", who)
	}
	if links := a.text("SELECT count(*) FROM plotgres.password_links"); links != "0" {
		t.Errorf("%s links are left", links)
	}
	// Someone else gets the address of the first one later.
	_, got = signIn(mail("editor@example.org", "sub", "successor"))
	got.wantError("other_identity")
	// The email of someone who is known does not matter, except for its domain.
	b, got = signIn(mail("renamed@example.org", "sub", "editor"))
	got.want(http.StatusOK)
	if who := b.account(); who["id"] != editor || who["email"] != "editor@example.org" {
		t.Errorf("signed in as %v", who)
	}
	_, got = signIn(mail("editor@example.net", "sub", "editor"))
	got.wantError("provider_account_refused")

	// Deactivated, known and unknown to the provider.
	a.exec("UPDATE plotgres.users SET active = false WHERE id = $1", editor)
	b, got = signIn(mail("editor@example.org", "sub", "editor"))
	got.wantError("account_deactivated")
	if b.account() != nil {
		t.Error("a deactivated user has a session")
	}
	a.exec("UPDATE plotgres.users SET active = false WHERE id = $1", a.user("gone@example.org", "editor"))
	_, got = signIn(mail("gone@example.org"))
	got.wantError("account_deactivated")
	// In lower case, the Kelvin sign is a k, and this I with a dot is an i with another dot.
	a.user("kim@example.org", "editor")
	for _, email := range []string{"\u212aim@example.org", "k\u0130m@example.org", "k\u0131m@example.org"} {
		_, got = signIn(mail(email))
		got.wantError("no_account")
	}
	_, got = signIn(mail("kim@example.or\u212a"))
	got.wantError("provider_account_refused")

	// Names that cannot be used as they are.
	for email, name := range map[string][2]string{
		"new-0@example.org": {"", "new-0"}, "new-1@example.org": {"  A\nB\t", "A B"}, "new-2@example.org": {strings.Repeat("ü", 200), strings.Repeat("ü", 100)},
	} {
		b, got = signIn(mail(email, "name", name[0]))
		got.want(http.StatusOK)
		if who := b.account(); who["name"] != name[1] || who["role"] != "viewer" {
			t.Errorf("%q becomes %v", name[0], who)
		}
	}

	events := a.text(`SELECT string_agg(e.action || ':' || coalesce(c.new_value, ''), ' ' ORDER BY e.occurred_at, c.position)
		FROM plotgres.audit_events e JOIN plotgres.audit_event_changes c ON c.event_id = e.id WHERE e.action <> 'sign_in_failed'`)
	if want := "identity_added:oidc signed_in:oidc signed_in:oidc account_started:oidc account_started:viewer signed_in:oidc"; !strings.HasPrefix(events, want) {
		t.Errorf("events: %s", events)
	}
	if strings.Contains(a.logs.String(), "example.org") {
		t.Errorf("the log has an email: %s", a.logs)
	}
}

func TestNobodyIsAddedWithoutADefaultRole(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	closed, open := openID(i.url), openID(i.url)
	closed.DefaultRole, open.DefaultRole, open.AllowedDomains = "", "", nil
	claims := object{"email": "user@example.org", "email_verified": true}

	a := newApp(t, with(closed), "", "")
	a.user("admin@example.com", "administrator")
	a.browser().signIn(i, "oidc", i.url, claims).wantError("no_account")
	a.user("user@example.org", "viewer")
	a.browser().signIn(i, "oidc", i.url, claims).want(http.StatusOK)

	// Without domains, the provider can vouch for nobody.
	a = newApp(t, with(open), "", "")
	a.user("user@example.org", "administrator")
	a.browser().signIn(i, "oidc", i.url, claims).wantError("no_account")
}

func TestFirstSignInsAtTheSameTime(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	a := newApp(t, with(openID(i.url)), "", "")
	a.user("admin@example.com", "administrator")
	var wg sync.WaitGroup
	statuses := make([]int, 8)
	for n := range statuses {
		b := a.browser()
		code, state := i.approve(b.begin("oidc"), i.url, object{"email": "new@example.org", "email_verified": true})
		wg.Go(func() { statuses[n] = b.complete("oidc", code, state).status })
	}
	wg.Wait()
	for _, status := range statuses {
		if status != http.StatusOK {
			t.Errorf("statuses = %v", statuses)
			break
		}
	}
	if got := a.text("SELECT count(*) FROM plotgres.users"); got != "2" {
		t.Errorf("%s users", got)
	}
}

func TestEmailFromTheDetails(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	a := newApp(t, with(openID(i.url)), "", "")
	a.user("admin@example.com", "administrator")
	i.info = object{"sub": "someone else", "email": "a@example.org", "email_verified": true}
	a.browser().signIn(i, "oidc", i.url, nil).wantError("sign_in_not_confirmed")
	i.set(func() {
		i.info = object{"sub": "person", "email": "a@example.org", "email_verified": "true", "name": "Ada"}
	})
	b := a.browser()
	b.signIn(i, "oidc", i.url, nil).want(http.StatusOK)
	if who := b.account(); who["name"] != "Ada" || who["email"] != "a@example.org" {
		t.Errorf("signed in as %v", who)
	}
}

// Some providers put the email into the token, and only the details say that it is verified.
func TestVerificationFromTheDetails(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	a := newApp(t, with(openID(i.url)), "", "")
	a.user("admin@example.com", "administrator")
	for _, test := range []struct {
		info object
		want string
	}{
		{object{"sub": "person", "email": "a@example.org"}, "provider_account_refused"},
		{object{"sub": "person", "email_verified": true}, "provider_account_refused"},
		{object{"sub": "person", "email": "a@example.net", "email_verified": true}, "provider_account_refused"},
		{object{"sub": "someone else", "email": "a@example.org", "email_verified": true}, "sign_in_not_confirmed"},
	} {
		i.set(func() { i.info = test.info })
		a.browser().signIn(i, "oidc", i.url, object{"email": "a@example.org"}).wantError(test.want)
	}
	i.set(func() { i.info = object{"sub": "person", "email": "a@example.org", "email_verified": true} })
	// What the token says counts.
	a.browser().signIn(i, "oidc", i.url, object{"email": "a@example.org", "email_verified": false}).wantError("provider_account_refused")
	a.browser().signIn(i, "oidc", i.url, object{"email": "a@example.org"}).want(http.StatusOK)
}

// Someone leaves, and the address is given to somebody else.
func TestTheEmailConnectsAnAccountOnce(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	google := config.OpenIDProvider{ID: config.Google, AllowedDomains: []string{"example.org"}, DefaultRole: "viewer"}
	a := newApp(t, with(openID(i.url), google), i.url+"/google", "")
	admin := a.session(a.user("admin@example.com", "administrator"))
	old := a.user("ada@example.org", "editor")
	signIn := func(sub string) (*browser, reply) {
		b := a.browser()
		return b, b.signIn(i, "oidc", i.url, object{"sub": sub, "email": "ada@example.org", "email_verified": true})
	}
	_, got := signIn("first")
	got.want(http.StatusOK)

	// Not through another provider either.
	newcomer := object{"sub": "newcomer", "email": "ada@example.org", "email_verified": true, "hd": "example.org"}
	a.browser().signIn(i, "google", i.url+"/google", newcomer).wantError("not_by_email")
	_, got = signIn("newcomer")
	got.wantError("other_identity")

	disconnect := func() {
		t.Helper()
		identity := a.text("SELECT id::text FROM plotgres.user_identities WHERE user_id = $1", old)
		admin.send("DELETE", "/api/users/"+old+"/identities/"+identity, nil).want(http.StatusNoContent)
	}
	disconnect()
	b, got := signIn("newcomer")
	got.wantError("not_by_email")
	if b.account() != nil {
		t.Error("the newcomer has the account of someone else")
	}

	// An administrator can allow it, once.
	allow := object{"allow_email": "Ada@example.org"}
	admin.send("PATCH", "/api/users/"+old, object{"allow_email": "bo@example.org"}).wantError("email_changed")
	if user := admin.send("GET", "/api/users", nil).body["users"].([]any)[0].(object); user["can_allow_email"] != true {
		t.Errorf("user = %v", user)
	}
	if user := admin.send("PATCH", "/api/users/"+old, allow).want(http.StatusOK).body; user["connect_by_email"] != true || len(user["connected_providers"].([]any)) != 0 || user["can_allow_email"] != false {
		t.Errorf("user = %v", user)
	}
	a.browser().send("PATCH", "/api/users/"+old, allow).want(http.StatusUnauthorized)
	b, got = signIn("second")
	got.want(http.StatusOK)
	b.send("PATCH", "/api/users/"+old, allow).want(http.StatusForbidden)
	if events := a.text("SELECT count(*) FROM plotgres.audit_event_changes WHERE field = 'connect_by_email' AND new_value = 'true'"); events != "1" {
		t.Errorf("%s events", events)
	}
	// Allowed while they are connected, it does not outlive the connection.
	admin.send("PATCH", "/api/users/"+old, allow).want(http.StatusOK)
	disconnect()
	_, got = signIn("newcomer")
	got.wantError("not_by_email")

	// Someone who never used a provider left, and is activated again by mistake.
	never := a.user("bo@example.org", "editor")
	admin.send("PATCH", "/api/users/"+never, object{"active": false}).want(http.StatusOK)
	admin.send("PATCH", "/api/users/"+never, object{"active": true}).want(http.StatusOK)
	a.browser().signIn(i, "oidc", i.url, object{"sub": "bo 2", "email": "bo@example.org", "email_verified": true}).wantError("not_by_email")
	admin.send("PATCH", "/api/users/"+never, object{"active": false}).want(http.StatusOK)
	admin.send("PATCH", "/api/users/"+never, object{"allow_email": "bo@example.org"}).wantError("user_inactive")
	// An older version, which does not know about this, deactivated them.
	a.exec("UPDATE plotgres.users SET connect_by_email = true WHERE id = $1", never)
	if user := admin.send("PATCH", "/api/users/"+never, object{"active": true}).want(http.StatusOK).body; user["connect_by_email"] != false {
		t.Errorf("user = %v", user)
	}
	admin.send("PATCH", "/api/users/"+never, object{"active": false}).want(http.StatusOK)
	admin.send("PATCH", "/api/users/"+never, object{"active": true, "allow_email": "bo@example.org"}).want(http.StatusOK)
	a.browser().signIn(i, "oidc", i.url, object{"sub": "bo", "email": "bo@example.org", "email_verified": true}).want(http.StatusOK)

	// As the guide says: the old account gets another address, and the newcomer an own account.
	admin.send("PATCH", "/api/users/"+old, object{"email": "ada-old@example.org", "active": false}).want(http.StatusOK)
	b, got = signIn("newcomer")
	got.want(http.StatusOK)
	if who := b.account(); who["id"] == old || who["role"] != "viewer" {
		t.Errorf("signed in as %v", who)
	}
}

func TestGoogle(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	google := config.OpenIDProvider{ID: config.Google, AllowedDomains: []string{"example.org"}, DefaultRole: "editor"}
	a := newApp(t, with(google), i.url, "")
	a.user("admin@example.org", "administrator")
	address := a.browser().begin("google")
	if !strings.Contains(address, "prompt=select_account") || !strings.Contains(address, url.QueryEscape(home.To("/sign-in/google/callback"))) {
		t.Errorf("the address is %s", address)
	}

	// A private account that somebody made with an address of the organization.
	a.browser().signIn(i, "google", i.url, object{"sub": "1", "email": "admin@example.org", "email_verified": true}).wantError("provider_account_refused")
	a.browser().signIn(i, "google", i.url, object{"sub": "2", "email": "admin@example.org", "email_verified": true, "hd": "example.net"}).wantError("provider_account_refused")
	a.browser().signIn(i, "google", i.url, object{"sub": "3", "email": "admin@example.org", "email_verified": false, "hd": "example.org"}).wantError("no_account")
	// The organization has another domain, which is not in the list.
	a.browser().signIn(i, "google", i.url, object{"sub": "3", "email": "admin@example.net", "email_verified": true, "hd": "example.org"}).wantError("no_account")
	b := a.browser()
	b.signIn(i, "google", i.url, object{"sub": "4", "email": "admin@example.org", "email_verified": true, "hd": "example.org"}).want(http.StatusOK)
	if b.account()["role"] != "administrator" {
		t.Errorf("signed in as %v", b.account())
	}
	// Whoever is connected already goes by the organization.
	a.browser().signIn(i, "google", i.url, object{"sub": "4", "email": "admin@example.net", "email_verified": true, "hd": "example.org"}).want(http.StatusOK)
	b = a.browser()
	b.signIn(i, "google", i.url, object{"sub": "5", "email": "new@example.org", "email_verified": true, "hd": "example.org"}).want(http.StatusOK)
	if b.account()["role"] != "editor" {
		t.Errorf("signed in as %v", b.account())
	}
}

func TestMicrosoft(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	issuerOf := func(tenant string) string { return i.url + "/" + tenant + "/v2.0" }
	claims := func(sub, tenant, email string, verified any) object {
		return object{"sub": sub, "tid": tenant, "email": email, "xms_edov": verified, "email_verified": true}
	}
	microsoft := config.OpenIDProvider{ID: config.Microsoft, Tenants: []string{tenant, config.PersonalTenant}, DefaultRole: "viewer", AllowedDomains: []string{"example.org"}}
	a := newApp(t, with(microsoft), "", i.url)
	admin := a.user("admin@example.org", "administrator")
	signIn := func(issuer string, claims object) (*browser, reply) {
		b := a.browser()
		return b, b.signIn(i, "microsoft", issuer, claims)
	}
	if address := a.browser().begin("microsoft"); !strings.HasPrefix(address, i.url+"/common/v2.0/authorize?") {
		t.Errorf("the address is %s", address)
	}

	// Another tenant, also if its token says that it is one of the list.
	_, got := signIn(issuerOf(otherTenant), claims("1", otherTenant, "admin@example.org", true))
	got.wantError("provider_account_refused")
	_, got = signIn(issuerOf(otherTenant), claims("1", tenant, "admin@example.org", true))
	got.wantError("provider_account_refused")
	_, got = signIn(i.url+"/{tenantid}/v2.0", claims("1", tenant, "admin@example.org", true))
	got.wantError("provider_account_refused")

	// The address alone proves nothing, whatever email_verified says.
	for _, verified := range []any{nil, false, "0", 0} {
		_, got = signIn(issuerOf(tenant), claims("2", tenant, "admin@example.org", verified))
		got.wantError("provider_account_refused")
	}
	// Guests have verified addresses of anywhere.
	_, got = signIn(issuerOf(tenant), claims("guest", tenant, "guest@example.net", true))
	got.wantError("provider_account_refused")
	_, got = signIn(issuerOf(config.PersonalTenant), claims("3", config.PersonalTenant, "admin@example.org", true))
	got.wantError("no_account")
	b, got := signIn(issuerOf(tenant), claims("4", tenant, "admin@example.org", "1"))
	got.want(http.StatusOK)
	if b.account()["id"] != admin {
		t.Errorf("signed in as %v", b.account())
	}
	// The same subject in another tenant is another person.
	_, got = signIn(issuerOf(config.PersonalTenant), claims("4", config.PersonalTenant, "x@example.org", true))
	got.wantError("no_account")

	// With one tenant, its own entrance is used, and personal accounts are refused.
	microsoft.Tenants, microsoft.AllowedDomains = []string{tenant}, nil
	a = newApp(t, with(microsoft), "", i.url)
	a.user("admin@example.org", "administrator")
	if address := a.browser().begin("microsoft"); !strings.HasPrefix(address, issuerOf(tenant)+"/authorize?") {
		t.Errorf("the address is %s", address)
	}
	_, got = signIn(issuerOf(config.PersonalTenant), claims("3", config.PersonalTenant, "admin@example.org", true))
	got.wantError("sign_in_not_confirmed")
	b, got = signIn(issuerOf(tenant), claims("5", tenant, "new@example.org", true))
	got.want(http.StatusOK)
	if b.account()["role"] != "viewer" {
		t.Errorf("signed in as %v", b.account())
	}
	// Without a list of domains, the tenant brings new people, but opens no account that
	// exists, also not for a guest who has the address of someone.
	_, got = signIn(issuerOf(tenant), claims("6", tenant, "admin@example.org", true))
	got.wantError("not_by_email")
	_, got = signIn(issuerOf(tenant), claims("7", tenant, "other@example.org", false))
	got.wantError("no_account")
}

// A person can have a work account and a personal one, which are of one provider.
func TestSeveralAccountsAtMicrosoft(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	a := newApp(t, with(config.OpenIDProvider{ID: config.Microsoft, Tenants: []string{tenant, config.PersonalTenant}}), "", i.url)
	admin := a.session(a.user("admin@example.org", "administrator"))
	id := admin.send("POST", "/api/users", object{"email": "ada@example.org", "name": "Ada", "role": "viewer", "password": password}).want(http.StatusCreated).body["id"].(string)
	ada := a.session(id)
	for n, tenant := range []string{tenant, config.PersonalTenant} {
		address := ada.send("POST", "/api/account/identities/microsoft", object{"password": password}).want(http.StatusOK).body["url"].(string)
		code, state := i.approve(address, i.url+"/"+tenant+"/v2.0", object{"tid": tenant})
		ada.complete("microsoft", code, state).want(http.StatusOK)
		own := ada.send("GET", "/api/account/identities", nil).want(http.StatusOK).body
		if len(own["identities"].([]any)) != n+1 || own["providers"].([]any)[0].(object)["can_connect"] != (n == 0) {
			t.Errorf("own = %v", own)
		}
	}
}

func TestAddingAProviderToAnAccount(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	open := openID(i.url)
	open.AllowedDomains, open.DefaultRole = nil, ""
	a := newApp(t, with(open), "", "")
	person := func(email string) (*browser, string) {
		// The hash of a real password, which only the setup or an administrator can make.
		admin := a.session(a.user("admin-of-"+email, "administrator"))
		id := admin.send("POST", "/api/users", object{"email": email, "name": "Someone", "role": "viewer", "password": password}).want(http.StatusCreated).body["id"].(string)
		return a.session(id), id
	}
	ada, adaID := person("ada@example.org")
	bo, _ := person("bo@example.org")
	begin := func(b *browser) string {
		return b.send("POST", "/api/account/identities/oidc", object{"password": password}).want(http.StatusOK).body["url"].(string)
	}

	a.browser().send("POST", "/api/account/identities/oidc", object{"password": password}).want(http.StatusUnauthorized)
	ada.send("POST", "/api/account/identities/oidc", object{"password": "wrong"}).wantError("wrong_password")
	ada.send("POST", "/api/account/identities/other", object{"password": password}).want(http.StatusNotFound)

	// Someone else took over the browser meanwhile.
	code, state := i.approve(begin(ada), i.url, nil)
	ada.cookies["plotgres_session"], bo.cookies["plotgres_session"] = bo.cookies["plotgres_session"], ada.cookies["plotgres_session"]
	ada.complete("oidc", code, state).wantError("other_person")
	ada.cookies["plotgres_session"], bo.cookies["plotgres_session"] = bo.cookies["plotgres_session"], ada.cookies["plotgres_session"]
	// Or signed them out.
	code, state = i.approve(begin(ada), i.url, nil)
	session := ada.cookies["plotgres_session"]
	delete(ada.cookies, "plotgres_session")
	ada.complete("oidc", code, state).wantSignedOut()
	ada.cookies["plotgres_session"] = session

	code, state = i.approve(begin(ada), i.url, nil)
	if got := ada.complete("oidc", code, state).want(http.StatusOK).body; got["return_to"] != "/account" {
		t.Errorf("the answer is %v", got)
	}
	b := a.browser()
	b.signIn(i, "oidc", i.url, nil).want(http.StatusOK)
	if b.account()["id"] != adaID {
		t.Errorf("signed in as %v", b.account())
	}
	// It belongs to one account, and an account has one at each issuer.
	code, state = i.approve(begin(bo), i.url, nil)
	bo.complete("oidc", code, state).wantError("identity_taken")
	code, state = i.approve(begin(ada), i.url, object{"sub": "second"})
	ada.complete("oidc", code, state).wantError("other_identity")
	// Again does no harm.
	code, state = i.approve(begin(ada), i.url, nil)
	ada.complete("oidc", code, state).want(http.StatusOK)

	own := ada.send("GET", "/api/account/identities", nil).want(http.StatusOK).body
	identities := own["identities"].([]any)
	if len(identities) != 1 || own["has_password"] != true || identities[0].(object)["provider"] != "oidc" {
		t.Fatalf("own = %v", own)
	}
	path := "/api/account/identities/" + identities[0].(object)["id"].(string)
	bo.send("DELETE", path, nil).want(http.StatusNotFound)
	a.exec("UPDATE plotgres.users SET password_hash = NULL WHERE id = $1", adaID)
	ada.send("DELETE", path, nil).wantError("only_way_in")
	a.exec("UPDATE plotgres.users SET password_hash = '$argon2id$none' WHERE id = $1", adaID)
	ada.send("DELETE", path, nil).want(http.StatusNoContent)
	a.browser().signIn(i, "oidc", i.url, nil).wantError("no_account")
}

// A session that ends while the provider answers must not connect anyone any more.
func TestAnEndedSessionAddsNoProvider(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	a := newApp(t, with(openID(i.url)), "", "")
	admin := a.session(a.user("admin@example.com", "administrator"))
	id := admin.send("POST", "/api/users", object{"email": "ada@example.org", "name": "Ada", "role": "viewer", "password": password}).want(http.StatusCreated).body["id"].(string)
	ada := a.session(id)
	address := ada.send("POST", "/api/account/identities/oidc", object{"password": password}).want(http.StatusOK).body["url"].(string)
	code, state := i.approve(address, i.url, object{"email": "ada@example.org", "email_verified": true})
	i.set(func() {
		i.answering = func() { a.exec("DELETE FROM plotgres.sessions WHERE user_id = $1", id) }
	})
	ada.complete("oidc", code, state).wantSignedOut()
	if n := a.text("SELECT count(*) FROM plotgres.user_identities"); n != "0" {
		t.Errorf("%s identities", n)
	}
}

func TestPasswordsOff(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	databaseURL := storetest.New(t)
	methods := with(openID(i.url))
	methods.PasswordsOff = true
	a := openApp(t, databaseURL, methods, "", "", pgdial.NewDialer(nil, nil))
	first := a.user("first@example.org", "administrator")
	a.auth.WarnIfLockedOut(t.Context())
	if !strings.Contains(a.logs.String(), "no administrator can sign in yet") {
		t.Errorf("the log does not warn: %s", a.logs)
	}

	// Who is still signed in from before must not leave Plotgres without an administrator.
	early := a.session(first)
	for _, change := range []object{{"role": "viewer"}, {"active": false}} {
		early.send("PATCH", "/api/users/"+first, change).wantError("last_administrator")
	}
	a.browser().send("POST", "/api/password-link/check", object{"token": "x"}).wantError("password_sign_in_off")

	if got := a.browser().send("GET", "/api/sign-in", nil).body; got["password"] != false || len(got["providers"].([]any)) != 1 {
		t.Errorf("methods = %v", got)
	}
	a.browser().send("POST", "/api/session", object{"email": "first@example.org", "password": password}).wantError("password_sign_in_off")
	a.browser().send("POST", "/api/password-link", object{"token": "x", "password": password}).wantError("password_sign_in_off")
	admin := a.browser()
	admin.signIn(i, "oidc", i.url, object{"sub": "first", "email": "first@example.org", "email_verified": true}).want(http.StatusOK)
	admin.send("PUT", "/api/account/password", object{"current_password": password, "new_password": password}).wantError("password_sign_in_off")
	admin.send("POST", "/api/account/identities/oidc", object{"password": password}).wantError("password_sign_in_off")
	added := admin.send("POST", "/api/users", object{"email": "second@example.org", "name": "Second", "role": "administrator"}).want(http.StatusCreated).body
	if added["password_link"] != nil {
		t.Errorf("there is a link: %v", added)
	}
	second := added["id"].(string)
	admin.send("POST", "/api/users/"+second+"/password-link", object{"has_password": false}).wantError("password_sign_in_off")
	admin.send("PUT", "/api/users/"+second+"/password", object{"password": password}).wantError("password_sign_in_off")

	// The second one cannot sign in yet, although there is a password for them.
	a.exec("UPDATE plotgres.users SET password_hash = '$argon2id$none' WHERE id = $1", second)
	admin.send("PATCH", "/api/users/"+first, object{"role": "viewer"}).wantError("last_administrator")
	other := a.browser()
	other.signIn(i, "oidc", i.url, object{"sub": "second", "email": "second@example.org", "email_verified": true}).want(http.StatusOK)
	admin.send("PATCH", "/api/users/"+first, object{"role": "viewer"}).want(http.StatusOK)

	// Only the identity of the last one is left.
	identity := other.send("GET", "/api/users/"+second+"/identities", nil).want(http.StatusOK).body["identities"].([]any)[0].(object)["id"].(string)
	other.send("DELETE", "/api/users/"+second+"/identities/"+identity, nil).wantError("last_administrator")
	identity = other.send("GET", "/api/users/"+first+"/identities", nil).body["identities"].([]any)[0].(object)["id"].(string)
	other.send("DELETE", "/api/users/"+first+"/identities/"+identity, nil).want(http.StatusNoContent)
	if admin.account() != nil {
		t.Error("the session goes on after the identity was removed")
	}
	settings := other.send("GET", "/api/sign-in/settings", nil).want(http.StatusOK).body
	if settings["providers"].([]any)[0].(object)["redirect_url"] != home.To("/sign-in/oidc/callback") {
		t.Errorf("settings = %v", settings)
	}

	// The way back in: passwords are turned on again.
	if _, err := a.auth.RecoverAdministrator(t.Context(), "second@example.org"); err == nil {
		t.Error("there is a link although passwords are turned off")
	}
	methods.PasswordsOff = false
	a = openApp(t, databaseURL, methods, "", "", pgdial.NewDialer(nil, nil))
	if _, err := a.auth.RecoverAdministrator(t.Context(), "first@example.org"); err == nil {
		t.Error("someone who is not an administrator gets a link")
	}
	recovery, err := a.auth.RecoverAdministrator(t.Context(), "Second@example.org")
	if err != nil {
		t.Fatal(err)
	}
	_, token, _ := strings.Cut(recovery.Path, "#")
	b := a.browser()
	b.send("POST", "/api/password-link", object{"token": token, "password": password}).want(http.StatusNoContent)
	b.send("POST", "/api/session", object{"email": "second@example.org", "password": password}).want(http.StatusOK)
}

// Whoever knew the password can have connected a provider of their own.
func TestAPasswordResetDisconnects(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	a := newApp(t, with(openID(i.url)), "", "")
	admin := a.session(a.user("admin@example.com", "administrator"))
	user := a.user("ada@example.org", "editor")
	claims := object{"email": "ada@example.org", "email_verified": true}
	a.browser().signIn(i, "oidc", i.url, claims).want(http.StatusOK)
	path := "/api/users/" + user + "/password-link"
	setPassword := func() { a.exec("UPDATE plotgres.users SET password_hash = '$argon2id$none' WHERE id = $1", user) }

	admin.send("POST", path, object{"has_password": true, "disconnect_providers": false}).want(http.StatusCreated)
	a.browser().signIn(i, "oidc", i.url, claims).want(http.StatusOK)
	// Someone who only gets a password in addition keeps the provider.
	admin.send("POST", path, object{"has_password": false}).want(http.StatusCreated)
	a.browser().signIn(i, "oidc", i.url, claims).want(http.StatusOK)
	setPassword()
	admin.send("POST", path, object{"has_password": true}).want(http.StatusCreated)
	a.browser().signIn(i, "oidc", i.url, claims).wantError("not_by_email")
	if events := a.text("SELECT string_agg(action, ' ' ORDER BY occurred_at) FROM plotgres.audit_events WHERE target_id = $1 AND actor_id IS NOT NULL", user); !strings.HasSuffix(events, "identity_removed password_reset") {
		t.Errorf("events: %s", events)
	}
}

// The settings can leave out the domain of an administrator who was connected before.
func TestAdministratorsOfOtherDomainsCannotSignIn(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	databaseURL := storetest.New(t)
	microsoft := config.OpenIDProvider{ID: config.Microsoft, Tenants: []string{tenant}, AllowedDomains: []string{"example.org", "example.net"}}
	oidc := openID(i.url)
	oidc.AllowedDomains = []string{"example.org", "example.net"}
	google := config.OpenIDProvider{ID: config.Google, AllowedDomains: []string{"example.org", "example.net"}}
	for name, test := range map[string]struct {
		provider config.OpenIDProvider
		issuer   string
	}{"oidc": {oidc, i.url}, "google": {google, i.url + "/google"}, "microsoft": {microsoft, i.url + "/" + tenant + "/v2.0"}} {
		open := func(domains ...string) *app {
			test.provider.AllowedDomains = domains
			methods := with(test.provider)
			methods.PasswordsOff = true
			return openApp(t, databaseURL, methods, i.url+"/google", i.url, pgdial.NewDialer(nil, nil))
		}
		a := open("example.org", "example.net")
		a.exec("DELETE FROM plotgres.users")
		ids := map[string]string{}
		for _, domain := range []string{"example.org", "example.net"} {
			email := "admin@" + domain
			ids[domain] = a.user(email, "administrator")
			a.browser().signIn(i, name, test.issuer, object{"sub": email, "email": email, "email_verified": true, "hd": domain, "tid": tenant, "xms_edov": true}).want(http.StatusOK)
		}

		a = open("example.org")
		excluded := a.session(ids["example.net"])
		for _, change := range []object{{"role": "viewer"}, {"active": false}} {
			excluded.send("PATCH", "/api/users/"+ids["example.org"], change).wantError("last_administrator")
		}
		identity := a.text("SELECT id::text FROM plotgres.user_identities WHERE user_id = $1", ids["example.org"])
		excluded.send("DELETE", "/api/users/"+ids["example.org"]+"/identities/"+identity, nil).wantError("last_administrator")
		for _, user := range excluded.send("GET", "/api/users", nil).want(http.StatusOK).body["users"].([]any) {
			user := user.(object)
			if user["has_identity"] != (user["id"] == ids["example.org"]) || len(user["connected_providers"].([]any)) != 1 {
				t.Errorf("%s: %v", name, user)
			}
		}
		if a.auth.WarnIfLockedOut(t.Context()); a.logs.Len() > 0 && strings.Contains(a.logs.String(), "no administrator can sign in") {
			t.Errorf("%s: warned too early", name)
		}
		a = open("example.com")
		if a.auth.WarnIfLockedOut(t.Context()); !strings.Contains(a.logs.String(), "no administrator can sign in") {
			t.Errorf("%s: no warning", name)
		}
	}
}

func TestHowTheClientProvesItself(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	databaseURL := storetest.New(t)
	for name, test := range map[string]struct {
		advertised []string
		post       bool
	}{
		"nothing is advertised": {nil, false},
		"both":                  {[]string{"client_secret_post", "client_secret_basic"}, false},
		"basic":                 {[]string{"client_secret_basic"}, false},
		"post":                  {[]string{"private_key_jwt", "client_secret_post"}, true},
	} {
		i.set(func() {
			i.post = test.post
			if i.metadata = nil; test.advertised != nil {
				i.metadata = object{"token_endpoint_auth_methods_supported": test.advertised}
			}
		})
		a := openApp(t, databaseURL, with(openID(i.url)), "", "", pgdial.NewDialer(nil, nil))
		if a.text("SELECT count(*) FROM plotgres.users") == "0" {
			a.user("admin@example.com", "administrator")
		}
		claims := object{"email": "a@example.org", "email_verified": true}
		if got := a.browser().signIn(i, "oidc", i.url, claims); got.status != http.StatusOK {
			t.Errorf("%s: %d %v", name, got.status, got.body)
		}
		// The client is registered for the other one.
		i.set(func() { i.post = !test.post })
		a.browser().signIn(i, "oidc", i.url, claims).wantError("provider_failed")
		used := map[bool]string{false: "client_secret_basic", true: "client_secret_post"}[test.post]
		if log := a.logs.String(); !strings.Contains(log, "authentication method "+used) || strings.Contains(log, clientSecret) {
			t.Errorf("%s: the log is %s", name, log)
		}
	}
}

func TestRequestsToTheProvider(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	const metadataPath = "/.well-known/openid-configuration"
	a := newApp(t, with(openID(i.url)), "", "")
	a.user("admin@example.com", "administrator")

	// A broken provider is not asked for each attempt, and its answer is not shown.
	i.set(func() { i.broken = true })
	for range 3 {
		a.browser().send("POST", "/api/sign-in/oidc", object{}).wantError("provider_failed")
	}
	if got := i.count(metadataPath); got != 1 {
		t.Errorf("%d requests", got)
	}
	if len(a.logs.String()) > 5000 {
		t.Errorf("the log has %d bytes", a.logs.Len())
	}

	// The list of allowed hosts does not have to name the provider.
	i.set(func() { i.broken = false })
	databaseURL := storetest.New(t)
	a = openApp(t, databaseURL, with(openID(i.url)), "", "", pgdial.NewDialer([]string{"db.example.com"}, []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}))
	a.browser().begin("oidc")

	for name, test := range map[string]struct{ metadata object }{
		"a script instead of the page":      {object{"authorization_endpoint": "javascript:alert(1)"}},
		"a page without TLS":                {object{"authorization_endpoint": "http://login.example.com/"}},
		"metadata of another issuer":        {object{"issuer": "https://other.example"}},
		"an answer of more than a megabyte": {object{"x": strings.Repeat("x", signin.MaxResponseSize)}},
	} {
		i.set(func() { i.metadata = test.metadata })
		a := openApp(t, databaseURL, with(openID(i.url)), "", "", pgdial.NewDialer(nil, nil))
		if got := a.browser().send("POST", "/api/sign-in/oidc", object{}); got.status != http.StatusBadGateway {
			t.Errorf("%s: %d %v", name, got.status, got.body)
		}
	}

	// Addresses that are always refused, wherever they come from.
	i.set(func() { i.metadata = object{"token_endpoint": "https://169.254.169.254/token"} })
	a = openApp(t, databaseURL, with(openID(i.url)), "", "", pgdial.NewDialer(nil, nil))
	a.browser().signIn(i, "oidc", i.url, nil).wantError("provider_failed")
	if !strings.Contains(a.logs.String(), "169.254.169.254 is a link-local address") {
		t.Errorf("the log does not say why: %s", a.logs)
	}
	// Keys that do not arrive are not the fault of the person either.
	i.set(func() { i.metadata = object{"jwks_uri": i.url + "/missing"} })
	a = openApp(t, databaseURL, with(openID(i.url)), "", "", pgdial.NewDialer(nil, nil))
	a.browser().signIn(i, "oidc", i.url, nil).wantError("provider_failed")
	// A wrong secret is reported as a problem of the server.
	i.set(func() { i.metadata, i.post = nil, true })
	a = openApp(t, databaseURL, with(openID(i.url)), "", "", pgdial.NewDialer(nil, nil))
	a.browser().signIn(i, "oidc", i.url, nil).wantError("provider_failed")
	if log := a.logs.String(); !strings.Contains(log, "invalid_client") || strings.Contains(log, clientSecret) {
		t.Errorf("the log is %s", log)
	}
}

func TestSecretsStayOutOfLogsAndEvents(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	a := newApp(t, with(openID(i.url)), "", "")
	a.user("admin@example.com", "administrator")
	secrets := []string{clientSecret, "zebra"}
	for _, claims := range []object{
		{"email": "zebra@example.org", "email_verified": true, "sub": "zebra", "name": "Zoe"},
		{"email": "zebra@example.net", "email_verified": true, "sub": "zebra"},
		{"email": "zebra@example.org", "email_verified": true, "sub": "zebra 2"},
		{"nonce": "zebra"},
	} {
		b := a.browser()
		address := b.begin("oidc")
		cookie := b.cookies["plotgres_sign_in"]
		code, state := i.approve(address, i.url, claims)
		b.complete("oidc", code, state)
		parsed, _ := url.Parse(address)
		secrets = append(secrets, cookie, code, state, parsed.Query().Get("nonce"))
		if session := b.cookies["plotgres_session"]; session != "" {
			secrets = append(secrets, session)
		}
	}
	b := a.browser()
	_, state := i.approve(b.begin("oidc"), i.url, nil)
	b.complete("oidc", "zebra", state).wantError("sign_in_not_confirmed")
	b.complete("oidc", "zebra", "zebra").wantError("sign_in_not_started")
	events := a.text("SELECT string_agg(to_jsonb(e)::text, ' ') FROM plotgres.audit_events e") + a.text("SELECT string_agg(to_jsonb(c)::text, ' ') FROM plotgres.audit_event_changes c")
	if !strings.Contains(events, "account_started") || !strings.Contains(events, "sign_in_failed") {
		t.Fatalf("events = %s", events)
	}
	for _, secret := range secrets {
		if strings.Contains(a.logs.String(), secret) || strings.Contains(events, secret) {
			t.Errorf("%q is in the log or the events", secret)
		}
	}
}
