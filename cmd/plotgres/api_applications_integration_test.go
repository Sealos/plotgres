//go:build integration

package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Sealos/plotgres/internal/address/addresstest"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
)

// application is an MCP client as the specification describes it, with a document about itself. Its server is on this
// computer, which Plotgres accepts because its own address is too.
type application struct {
	t        *testing.T
	a        *api
	host, id string
	redirect string
	verifier string
	state    string
	scope    string
	document object
	mu       sync.Mutex
	requests int // for the document
}

// applicationHome is where Plotgres is, for applications.
var applicationHome = addresstest.At("http://localhost")

func applicationsPossible(c *config.Config) { c.PublicAddress = applicationHome }

func (a *api) application() *application {
	a.t.Helper()
	app := &application{t: a.t, a: a, verifier: rand.Text() + rand.Text(), state: rand.Text(), scope: strings.Join(allScopes, " ")}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		app.mu.Lock()
		defer app.mu.Unlock()
		app.requests++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(app.document)
	}))
	a.t.Cleanup(web.Close)
	app.host = strings.Replace(strings.TrimPrefix(web.URL, "http://"), "127.0.0.1", "localhost", 1)
	app.id = "http://" + app.host + "/client.json"
	app.redirect = "http://localhost:4242/callback"
	app.document = object{"client_id": app.id, "client_name": "Assistant", "redirect_uris": []string{"http://localhost/callback"}, "token_endpoint_auth_method": "none"}
	return app
}

// withApplications is an instance on which one application can connect.
func withApplications(t *testing.T, change ...func(*config.Config)) (*api, *application) {
	t.Helper()
	a := newAPI(t, append([]func(*config.Config){tokensOn, applicationsPossible}, change...)...)
	app := a.application()
	a.admin.send("PUT", "/api/api-settings", object{"application_hosts": []string{app.host}}).want(http.StatusOK)
	return a, app
}

// query is what the application puts into the address of the page.
func (app *application) query(changes ...string) string {
	hash := sha256.Sum256([]byte(app.verifier))
	values := url.Values{"response_type": {"code"}, "client_id": {app.id}, "redirect_uri": {app.redirect}, "state": {app.state}, "scope": {app.scope},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(hash[:])}, "code_challenge_method": {"S256"}, "resource": {applicationHome.To("/api/mcp")}}
	for i := 0; i < len(changes); i += 2 {
		values.Set(changes[i], changes[i+1])
	}
	return values.Encode()
}

func (app *application) agreement(scopes ...string) object {
	return object{"query": app.query(), "scopes": scopes, "expires_in_days": 30}
}

// allow lets a person agree, and returns the code.
func (app *application) allow(who *person, scopes ...string) (code string) {
	app.t.Helper()
	who.withoutPassword(func() {
		back := who.send("POST", "/api/oauth/agree", app.agreement(scopes...)).want(http.StatusOK).decode()["url"].(string)
		answer, err := url.Parse(back)
		if err != nil || !strings.HasPrefix(back, app.redirect+"?") {
			app.t.Fatalf("the answer goes to %s", back)
		}
		values := answer.Query()
		if values.Get("state") != app.state || values.Get("iss") != applicationHome.String() || values.Get("code") == "" || values.Has("error") {
			app.t.Fatalf("answer = %s", back)
		}
		code = values.Get("code")
	})
	return code
}

// fetch sends a form to the address for tokens, as every client does.
func (app *application) fetch(values url.Values) answer {
	app.t.Helper()
	r, err := http.NewRequestWithContext(app.t.Context(), http.MethodPost, app.a.url+"/api/oauth/token", strings.NewReader(values.Encode()))
	if err != nil {
		app.t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := ownClient.Do(r)
	if err != nil {
		app.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		app.t.Fatal(err)
	}
	if response.Header.Get("Cache-Control") != "no-store" {
		app.t.Errorf("tokens can be cached: %v", response.Header)
	}
	return answer{app.t, response.StatusCode, response.Header, string(body)}
}

func (app *application) codeForm(code string, changes ...string) url.Values {
	return form(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {app.id}, "redirect_uri": {app.redirect},
		"code_verifier": {app.verifier}, "resource": {applicationHome.To("/api/mcp")}}, changes...)
}

func (app *application) refreshForm(token string, changes ...string) url.Values {
	return form(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}, "client_id": {app.id}, "resource": {applicationHome.To("/api/mcp")}}, changes...)
}

// form changes values. An empty one is removed.
func form(values url.Values, changes ...string) url.Values {
	for i := 0; i < len(changes); i += 2 {
		values.Del(changes[i])
		if changes[i+1] != "" {
			values.Set(changes[i], changes[i+1])
		}
	}
	return values
}

// heldTokens are what an application holds.
type heldTokens struct {
	access  *person
	refresh string
}

func (app *application) hold(got answer) heldTokens {
	app.t.Helper()
	body := got.want(http.StatusOK).decode()
	if body["token_type"] != "Bearer" || body["expires_in"].(float64) < 3590 || body["expires_in"].(float64) > 3600 {
		app.t.Fatalf("tokens = %s", got.body)
	}
	return heldTokens{&person{a: app.a, token: body["access_token"].(string)}, body["refresh_token"].(string)}
}

// connect does all of it.
func (app *application) connect(who *person, scopes ...string) heldTokens {
	app.t.Helper()
	return app.hold(app.fetch(app.codeForm(app.allow(who, scopes...))))
}

func (r answer) wantGrantError(status int, code string) {
	r.t.Helper()
	if got := r.want(status).decode(); got["error"] != code || got["error_description"] == "" {
		r.t.Fatalf("error = %s, want %s", r.body, code)
	}
}

var ping = object{"jsonrpc": "2.0", "id": 1, "method": "ping"}

// works says whether the tokens reach the MCP server.
func (held heldTokens) works() bool {
	held.access.a.t.Helper()
	got := held.access.send("POST", "/api/mcp", ping)
	if got.status != http.StatusOK && got.status != http.StatusUnauthorized {
		held.access.a.t.Errorf("status %d: %s", got.status, got.body)
	}
	return got.status == http.StatusOK
}

// An application that knows only the address of the MCP server gets to its tools, as the specification describes it.
func TestAnApplicationConnectsByItsAddress(t *testing.T) {
	t.Parallel()
	a, app := withApplications(t)
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	get := func(address string) object {
		t.Helper()
		// The standards put these addresses at the root of the host, also if Plotgres is below a path.
		host := *a
		host.url = a.hostURL
		return host.nobody().send("GET", strings.TrimPrefix(address, string(applicationHome.Origin())), nil).want(200).decode()
	}
	refused := a.nobody().send("POST", "/api/mcp", ping).want(http.StatusUnauthorized)
	challenge := refused.header.Get("WWW-Authenticate")
	_, address, found := strings.Cut(challenge, `resource_metadata="`)
	if !found || !strings.HasPrefix(challenge, "Bearer ") || strings.Contains(challenge, "scope") {
		t.Fatalf("challenge = %s", challenge)
	}
	resource := get(strings.TrimSuffix(address, `"`))
	if resource["resource"] != applicationHome.To("/api/mcp") || resource["authorization_servers"].([]any)[0] != applicationHome.String() || len(resource["scopes_supported"].([]any)) != len(allScopes) {
		t.Fatalf("resource = %v", resource)
	}
	about := get(string(applicationHome.Origin()) + "/.well-known/oauth-authorization-server" + applicationHome.Path())
	want := object{"issuer": applicationHome.String(), "authorization_endpoint": applicationHome.To("/connect"), "token_endpoint": applicationHome.To("/api/oauth/token"),
		"client_id_metadata_document_supported": true, "authorization_response_iss_parameter_supported": true}
	for name, value := range want {
		if about[name] != value {
			t.Errorf("%s = %v, want %v", name, about[name], value)
		}
	}
	for name, value := range map[string]string{"code_challenge_methods_supported": "S256", "token_endpoint_auth_methods_supported": "none", "response_types_supported": "code"} {
		if all := about[name].([]any); len(all) != 1 || all[0] != value {
			t.Errorf("%s = %v", name, all)
		}
	}
	if about["registration_endpoint"] != nil {
		t.Error("it promises a registration")
	}

	shown := owner.send("POST", "/api/oauth/check", object{"query": app.query()}).want(200).decode()
	if shown["name"] != "Assistant" || shown["host"] != app.host || shown["on_computer"] != true || shown["needs_password"] != true || shown["problem"] != nil || len(shown["scopes"].([]any)) != len(allScopes) || shown["max_days"] != 90.0 {
		t.Errorf("shown = %v", shown)
	}
	if declined, err := url.Parse(shown["decline_url"].(string)); err != nil || declined.Query().Get("error") != "access_denied" || declined.Query().Get("state") != app.state || declined.Query().Get("iss") != applicationHome.String() {
		t.Errorf("declined = %v", shown["decline_url"])
	}
	code := app.allow(owner, "library:read", "sql:run")
	// Until it is fetched, nobody sees it.
	if own := owner.send("GET", "/api/account/tokens", nil).want(200).decode(); len(own["tokens"].([]any)) != 0 || own["application_hosts"].([]any)[0] != app.host {
		t.Errorf("own = %v", own)
	}
	fetched := app.fetch(app.codeForm(code))
	held := app.hold(fetched)
	if scope := fetched.decode()["scope"]; scope != "library:read sql:run" {
		t.Errorf("scope = %v", scope)
	}
	if got := held.access.tool("run_sql", object{"connection_id": connection, "sql": "SELECT 41 + 1 AS answer"}); got.failed || !strings.Contains(got.text, `"42"`) {
		t.Errorf("the tool answers %+v", got)
	}
	// What was not chosen is not there, and the answer says where to ask for more.
	more := held.access.send("POST", "/api/mcp", call("get_schema", object{"connection_id": connection})).want(http.StatusForbidden)
	if challenge := more.header.Get("WWW-Authenticate"); !strings.Contains(challenge, `error="insufficient_scope", scope="schema:read", resource_metadata="`+string(applicationHome.Origin())+"/.well-known/") {
		t.Errorf("challenge = %s", challenge)
	}
	// It is in the lists, in the history and in the events, with its name.
	for who, path := range map[*person]string{owner: "/api/account/tokens", a.admin: "/api/tokens"} {
		entry := who.send("GET", path, nil).want(200).decode()["tokens"].([]any)[0].(object)
		if entry["name"] != "Assistant" || entry["application"] != app.host || entry["user"].(object)["name"] != "Owner" || entry["last_used_at"] == nil {
			t.Errorf("%s: %v", path, entry)
		}
	}
	if name := scan[string](t, a.metadata, "SELECT token_name FROM plotgres.executions"); name != "Assistant" {
		t.Errorf("the history has %q", name)
	}
	if events := a.admin.send("GET", "/api/audit-events", nil).want(200).body; !strings.Contains(events, "token_created") || !strings.Contains(events, app.host) {
		t.Errorf("events = %s", events)
	}
	// The next tokens replace these.
	next := app.hold(app.fetch(app.refreshForm(held.refresh)))
	if held.works() || !next.works() {
		t.Error("the old token works, or the new one does not")
	}
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.api_tokens"); n != 1 {
		t.Errorf("%d tokens", n)
	}
}

// Attack: change something in the address of the page, so that the code goes elsewhere or is worth more.
func TestAttackWithTheRequest(t *testing.T) {
	t.Parallel()
	a, app := withApplications(t)
	owner := a.person("Owner", server.RoleEditor)
	stranger := a.application()
	nothing := func(what string) {
		t.Helper()
		if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.api_tokens"); n != 0 {
			t.Fatalf("%s: a token was made", what)
		}
	}
	both := func(what, query string, status int, code string) {
		t.Helper()
		owner.withoutPassword(func() {
			for _, path := range []string{"/api/oauth/check", "/api/oauth/agree"} {
				body := object{"query": query}
				if path == "/api/oauth/agree" {
					body = with(app.agreement("library:read"), "query", query)
				}
				got := owner.send("POST", path, body)
				if got.status != status || got.decode()["error"].(object)["code"] != code || strings.Contains(got.body, "evil") {
					t.Errorf("%s at %s: %d %s", what, path, got.status, got.body)
				}
			}
		})
		nothing(what)
	}
	for _, redirect := range []string{"https://evil.example/callback", "http://localhost:1/evil", "http://localhost@evil.example/callback", "javascript:alert(1)", "http://" + app.host + "/client.json"} {
		both("the redirect "+redirect, app.query("redirect_uri", redirect), 422, "invalid_redirect_uri")
	}
	both("two redirects", app.query()+"&redirect_uri=https%3A%2F%2Fevil.example", 422, "invalid_request")
	both("no document", app.query("client_id", "Claude"), 422, "invalid_client")
	both("the metadata of a cloud", app.query("client_id", "http://169.254.169.254/latest"), 422, "invalid_client")
	both("a host that nobody allowed", stranger.query(), 403, "application_not_allowed")
	if stranger.requests != 0 {
		t.Error("a host that nobody allowed got a request")
	}
	both("another document of the host", app.query("client_id", app.id+"x"), 502, "client_unavailable")
	app.document["client_id"] = stranger.id
	both("the document of another", app.query(), 502, "client_unavailable")
	app.document["client_id"] = app.id

	// These are told to the application, if the person wants it.
	for name, changes := range map[string][]string{"invalid_request": {"code_challenge_method", "plain"}, "invalid_target": {"resource", "https://evil.example/api/mcp"}, "unsupported_response_type": {"response_type", "token"}, "invalid_scope": {"scope", "admin"}} {
		query := app.query(changes...)
		shown := owner.send("POST", "/api/oauth/check", object{"query": query}).want(200).decode()
		back, err := url.Parse(shown["decline_url"].(string))
		if err != nil || shown["problem"] == nil || back.Query().Get("error") != name || back.Host != "localhost:4242" || len(shown["scopes"].([]any)) != 0 {
			t.Errorf("%s: %v", name, shown)
		}
		owner.withoutPassword(func() {
			owner.send("POST", "/api/oauth/agree", with(app.agreement("library:read"), "query", query)).wantError(422, "invalid_request")
		})
		nothing(name)
	}
}

// Attack: agree in the place of the person.
func TestAttackOnTheAgreement(t *testing.T) {
	t.Parallel()
	a, app := withApplications(t)
	const password = "a long password of mine"
	owner, viewer := a.person("Owner", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.admin.send("PUT", "/api/users/"+owner.id+"/password", object{"password": password}).want(204)
	signedIn, _ := a.signIn(owner.email, password, "")
	owner.cookie = signedIn.cookie
	agreement := app.agreement("library:read")
	// A session that somebody stole is not enough.
	owner.send("POST", "/api/oauth/agree", agreement).wantError(403, "wrong_password")
	owner.send("POST", "/api/oauth/agree", with(agreement, "password", "another password")).wantError(403, "wrong_password")
	a.nobody().send("POST", "/api/oauth/agree", with(agreement, "password", password)).wantError(401, "sign_in_required")
	// Neither is a page of another site, or a token.
	page := *owner
	page.header = map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}
	page.send("POST", "/api/oauth/agree", with(agreement, "password", password)).wantError(403, "cross_origin")
	owner.withoutPassword(func() {
		owner.send("POST", "/api/oauth/agree", with(app.agreement("sql:run"), "query", app.query("scope", "library:read"))).wantError(422, "invalid_scopes")
		owner.send("POST", "/api/oauth/agree", app.agreement()).wantError(422, "invalid_scopes")
		owner.send("POST", "/api/oauth/agree", with(agreement, "expires_in_days", 91)).wantError(422, "invalid_expires_in_days")
		owner.send("POST", "/api/oauth/agree", with(agreement, "expires_in_days", 0)).wantError(422, "invalid_expires_in_days")
	})
	viewer.withoutPassword(func() {
		viewer.send("POST", "/api/oauth/agree", app.agreement("sql:run")).wantError(422, "invalid_scopes")
		if shown := viewer.send("POST", "/api/oauth/check", object{"query": app.query()}).want(200).decode(); len(shown["scopes"].([]any)) != 1 {
			t.Errorf("a viewer can choose %v", shown["scopes"])
		}
		if shown := viewer.send("POST", "/api/oauth/check", object{"query": app.query("scope", "sql:run")}).want(200).decode(); shown["problem"] == nil {
			t.Errorf("a viewer is offered %v", shown)
		}
	})
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.api_tokens"); n != 0 {
		t.Fatalf("%d tokens were made", n)
	}
	held := app.connect(viewer, "library:read")
	held.access.send("POST", "/api/oauth/agree", with(agreement, "password", password)).wantError(401, "sign_in_required")
	owner.send("POST", "/api/oauth/agree", with(agreement, "password", password)).want(200)
	// The page may not be in a frame.
	if policy := a.nobody().send("GET", "/connect", nil).header.Get("Content-Security-Policy"); !strings.Contains(policy, "frame-ancestors 'none'") {
		t.Errorf("policy = %s", policy)
	}
}

// Attack: use a code that somebody saw. Each attempt ends what the person allowed.
func TestAttackWithACode(t *testing.T) {
	t.Parallel()
	a, app := withApplications(t)
	owner := a.person("Owner", server.RoleEditor)
	left := func() int { return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.api_tokens") }
	for name, changes := range map[string][]string{
		"another secret": {"code_verifier", rand.Text() + rand.Text()}, "no secret": {"code_verifier", ""}, "the hash": {"code_verifier", mustQuery(t, app.query()).Get("code_challenge")},
		"another client": {"client_id", "https://evil.example/client"}, "another address": {"redirect_uri", "https://evil.example/"},
	} {
		code := app.allow(owner, "library:read")
		app.fetch(app.codeForm(code, changes...)).wantGrantError(400, "invalid_grant")
		app.fetch(app.codeForm(code)).wantGrantError(400, "invalid_grant")
		if n := left(); n != 0 {
			t.Fatalf("%s: %d tokens are left", name, n)
		}
	}
	// What is only written wrong is no attempt.
	code := app.allow(owner, "library:read")
	app.fetch(app.codeForm(code, "client_id", "")).wantGrantError(400, "invalid_request")
	app.fetch(app.codeForm(code, "resource", "https://evil.example/api/mcp")).wantGrantError(400, "invalid_target")
	app.fetch(app.codeForm(code, "grant_type", "password")).wantGrantError(400, "unsupported_grant_type")
	app.fetch(app.codeForm("plotgres_code_x")).wantGrantError(400, "invalid_grant")
	app.fetch(app.codeForm("plotgres_code_"+strings.Repeat("A", 52))).wantGrantError(400, "invalid_grant")
	twice := app.codeForm(code)
	twice.Add("code", "x")
	app.fetch(twice).wantError(400, "invalid_form")
	// A second time, the first tokens end too.
	held := app.hold(app.fetch(app.codeForm(code, "redirect_uri", "", "resource", "")))
	if !held.works() {
		t.Fatal("the token does not work")
	}
	app.fetch(app.codeForm(code)).wantGrantError(400, "invalid_grant")
	if held.works() || left() != 0 {
		t.Error("the first tokens still work")
	}
	app.fetch(app.refreshForm(held.refresh)).wantGrantError(400, "invalid_grant")
	if events := a.admin.send("GET", "/api/audit-events", nil).want(200).body; !strings.Contains(events, "token_revoked") {
		t.Error("nothing says that it ended")
	}
	// It works for a minute.
	code = app.allow(owner, "library:read")
	a.exec("UPDATE plotgres.api_token_applications SET code_expires_at = now()")
	app.fetch(app.codeForm(code)).wantGrantError(400, "invalid_grant")
	// The rest of it goes with the next one, and counts for no limit.
	a.exec("UPDATE plotgres.api_token_applications SET code_expires_at = now() - interval '2 minutes'")
	app.connect(owner, "library:read")
	if n := left(); n != 1 {
		t.Errorf("%d tokens are left", n)
	}
	// Nothing of a session or a token of another kind is a code, and no code is a token.
	(&person{a: a, token: app.allow(owner, "library:read")}).send("POST", "/api/mcp", ping).want(401)
	app.fetch(app.codeForm(owner.issue("Program", "library:read").token)).wantGrantError(400, "invalid_grant")
	// Two at the same time: one of them, or none.
	code = app.allow(owner, "library:read")
	got := make(chan int, 2)
	for range 2 {
		go func() { got <- app.fetch(app.codeForm(code)).status }()
	}
	if first, second := <-got, <-got; first == 200 && second == 200 {
		t.Error("a code worked twice at the same time")
	}
}

func mustQuery(t *testing.T, query string) url.Values {
	t.Helper()
	values, err := url.ParseQuery(query)
	if err != nil {
		t.Fatal(err)
	}
	return values
}

// What no application fetched is in no list, so it must not take the place of a token. But it has a limit of its own.
func TestAgreementsThatWaitHaveTheirOwnLimit(t *testing.T) {
	t.Parallel()
	a, app := withApplications(t)
	owner, other := a.person("Owner", server.RoleEditor), a.person("Other", server.RoleEditor)
	for range 48 {
		owner.issue("One of many", "library:read")
	}
	refused := func(path string, body object, code string) {
		t.Helper()
		owner.withoutPassword(func() { owner.send("POST", path, body).wantError(http.StatusConflict, code) })
	}
	var codes []string
	for range 10 {
		codes = append(codes, app.allow(owner, "library:read"))
	}
	refused("/api/oauth/agree", app.agreement("library:read"), "too_many_waiting")
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.api_token_applications"); n != 10 {
		t.Errorf("%d wait", n)
	}
	app.allow(other, "library:read") // Everybody has their own.
	owner.issue("The 49th", "library:read")
	app.hold(app.fetch(app.codeForm(codes[0])))
	// Now there are 50, and one place is free among those that wait.
	refused("/api/account/tokens", object{"name": "One too many", "scopes": []string{"library:read"}, "expires_in_days": 30}, "too_many_tokens")
	refused("/api/oauth/agree", app.agreement("library:read"), "too_many_tokens")
	// Once they are old, they go, and there is place again.
	a.exec("UPDATE plotgres.api_token_applications SET code_expires_at = now() - interval '2 minutes' WHERE code_used_at IS NULL")
	owner.send("DELETE", "/api/account/tokens/"+scan[string](t, a.metadata, "SELECT id::text FROM plotgres.api_tokens WHERE name = 'The 49th'"), nil).want(http.StatusNoContent)
	app.connect(owner, "library:read")
}

// Attack: use a refresh token that somebody copied.
func TestAttackWithARefreshToken(t *testing.T) {
	t.Parallel()
	a, app := withApplications(t)
	owner := a.person("Owner", server.RoleEditor)
	first := app.connect(owner, "library:read")
	app.fetch(app.refreshForm(first.refresh, "client_id", "https://evil.example/client")).wantGrantError(400, "invalid_grant")
	app.fetch(app.refreshForm(first.refresh, "resource", "https://evil.example/api/mcp")).wantGrantError(400, "invalid_target")
	app.fetch(app.refreshForm(first.access.token)).wantGrantError(400, "invalid_grant")
	(&person{a: a, token: first.refresh}).send("POST", "/api/mcp", ping).want(401)
	second := app.hold(app.fetch(app.refreshForm(first.refresh)))
	// The answer got lost, and the application asks again: it gets others.
	third := app.hold(app.fetch(app.refreshForm(first.refresh)))
	if second.works() || !third.works() {
		t.Error("the lost token works, or the new one does not")
	}
	// However often it gets lost, within the same minute.
	fourth := app.hold(app.fetch(app.refreshForm(first.refresh)))
	if third.works() || !fourth.works() {
		t.Error("the lost token works, or the new one does not")
	}
	third = app.hold(app.fetch(app.refreshForm(fourth.refresh)))
	// Two steps back is not a lost answer.
	app.fetch(app.refreshForm(first.refresh)).wantGrantError(400, "invalid_grant")
	if third.works() {
		t.Error("the token of the person still works")
	}
	app.fetch(app.refreshForm(third.refresh)).wantGrantError(400, "invalid_grant")

	first = app.connect(owner, "library:read")
	second = app.hold(app.fetch(app.refreshForm(first.refresh)))
	a.exec("UPDATE plotgres.api_token_applications SET refreshed_at = now() - interval '61 seconds'")
	app.fetch(app.refreshForm(first.refresh)).wantGrantError(400, "invalid_grant")
	if second.works() {
		t.Error("an old refresh token ends nothing")
	}
	// An access token ends by itself, and the next one works.
	held := app.connect(owner, "library:read")
	a.exec("UPDATE plotgres.api_token_applications SET access_expires_at = now()")
	got := held.access.send("POST", "/api/mcp", ping).want(401)
	if challenge := got.header.Get("WWW-Authenticate"); !strings.Contains(challenge, `error="invalid_token", resource_metadata=`) {
		t.Errorf("challenge = %s", challenge)
	}
	if next := app.hold(app.fetch(app.refreshForm(held.refresh))); !next.works() {
		t.Error("the next one does not work")
	}
	// Only hashes are stored.
	everything := scan[string](t, a.metadata, "SELECT string_agg(a::text || t::text, '') FROM plotgres.api_token_applications a, plotgres.api_tokens t")
	if strings.Contains(everything, held.refresh[14:]) || strings.Contains(everything, held.access.token[14:]) {
		t.Error("a secret is in the database")
	}
}

// What an application has works at the MCP server, and nowhere else.
func TestApplicationsReachOnlyTheMCPServer(t *testing.T) {
	t.Parallel()
	a, app := withApplications(t)
	owner := a.person("Owner", server.RoleAdministrator)
	held := app.connect(owner, allScopes...)
	if !held.works() {
		t.Fatal("it does not work at all")
	}
	for name := range tokenPolicies {
		method, path, _ := strings.Cut(name, " ")
		if path == "/api/mcp" {
			continue
		}
		path = strings.NewReplacer("{id}", owner.id, "{card_id}", owner.id).Replace(path)
		held.access.send(method, path, object{}).wantError(401, "invalid_token")
	}
	for name := range policies {
		if method, path, _ := strings.Cut(name, " "); policies[name].role != server.Public && policies[name].role != server.PublicLink && policies[name].role != server.Secret {
			held.access.send(method, strings.NewReplacer("{id}", owner.id, "{identity_id}", owner.id, "{card_id}", owner.id).Replace(path), object{}).wantError(401, "sign_in_required")
		}
	}
}

// It ends, pauses and stops as every token of its person.
func TestApplicationsLoseWhatTheirPersonLoses(t *testing.T) {
	t.Parallel()
	a, app := withApplications(t, func(c *config.Config) { c.API = config.API{}; c.SignIn.Providers = onlyProvidersOf() })
	set := func(change object) { t.Helper(); a.admin.send("PUT", "/api/api-settings", change).want(200) }
	set(object{"enabled": true, "mcp": true})
	const gone, back = false, true
	type end struct {
		do, undo func(owner *person, id string)
		// refresh is the answer to a refresh token meanwhile.
		status int
		code   string
	}
	sql := func(sql string) func(*person, string) { return func(owner *person, _ string) { a.exec(sql, owner.id) } }
	admin := func(method, path string, body object) func(*person, string) {
		return func(owner *person, id string) {
			a.admin.send(method, strings.NewReplacer("{user}", owner.id, "{token}", id).Replace(path), body)
		}
	}
	for name, test := range map[string]end{
		"revoked by the person":           {do: func(owner *person, id string) { owner.send("DELETE", "/api/account/tokens/"+id, nil).want(204) }, status: 400, code: "invalid_grant"},
		"revoked by an administrator":     {do: admin("DELETE", "/api/tokens/{token}", nil), status: 400, code: "invalid_grant"},
		"deactivated":                     {do: admin("PATCH", "/api/users/{user}", object{"active": false}), status: 400, code: "invalid_grant"},
		"a new password":                  {do: admin("PUT", "/api/users/{user}/password", object{"password": "a new long password"}), status: 400, code: "invalid_grant"},
		"at its end":                      {do: sql("UPDATE plotgres.api_tokens SET created_at = now() - interval '2 days', expires_at = now() WHERE user_id = $1"), status: 400, code: "invalid_grant"},
		"paused":                          {do: sql(pause), undo: sql("UPDATE plotgres.users SET last_sign_in_at = now() WHERE id = $1"), status: 400, code: "invalid_grant"},
		"tokens turned off":               {do: admin("PUT", "/api/api-settings", object{"enabled": false}), undo: admin("PUT", "/api/api-settings", object{"enabled": true}), status: 403, code: "access_denied"},
		"its host removed":                {do: admin("PUT", "/api/api-settings", object{"application_hosts": []string{"claude.ai"}}), undo: admin("PUT", "/api/api-settings", object{"application_hosts": []string{app.host}}), status: 403, code: "access_denied"},
		"no application allowed any more": {do: admin("PUT", "/api/api-settings", object{"application_hosts": []string{}}), undo: admin("PUT", "/api/api-settings", object{"application_hosts": []string{app.host}}), status: 403, code: "access_denied"},
	} {
		owner := a.person("Owner", server.RoleEditor)
		held := app.connect(owner, "library:read")
		code := app.allow(owner, "library:read") // and one that is not fetched yet
		id := scan[string](t, a.metadata, "SELECT t.id::text FROM plotgres.api_tokens t JOIN plotgres.api_token_applications a ON a.token_id = t.id WHERE t.user_id = $1 AND a.code_used_at IS NOT NULL", owner.id)
		if held.works() != back {
			t.Fatalf("%s: it never worked", name)
		}
		test.do(owner, id)
		if held.works() != gone {
			t.Errorf("%s: it still works", name)
		}
		app.fetch(app.refreshForm(held.refresh)).wantGrantError(test.status, test.code)
		if !strings.HasPrefix(name, "revoked") {
			app.fetch(app.codeForm(code)).wantGrantError(test.status, test.code)
		}
		if strings.Contains(name, "host") && a.admin.send("GET", "/api/tokens", nil).want(200).decode()["tokens"].([]any)[0].(object)["stopped"] != true {
			t.Errorf("%s: the list does not say so", name)
		}
		if test.undo == nil {
			continue
		}
		test.undo(owner, id)
		if held.works() != back {
			t.Errorf("%s: it does not work again", name)
		}
		if next := app.hold(app.fetch(app.refreshForm(held.refresh))); next.works() != back {
			t.Errorf("%s: the next token does not work", name)
		}
	}
	// Without the MCP server there is no access either, and nothing says that there could be.
	owner := a.person("Owner", server.RoleEditor)
	held := app.connect(owner, "library:read")
	set(object{"mcp": false})
	held.access.send("POST", "/api/mcp", ping).wantError(403, "mcp_off")
	app.fetch(app.refreshForm(held.refresh)).wantGrantError(403, "access_denied")
	a.nobody().send("GET", "/.well-known/oauth-authorization-server", nil).want(404)
	if challenge := a.nobody().send("POST", "/api/mcp", ping).want(401).header.Get("WWW-Authenticate"); challenge != "Bearer" {
		t.Errorf("challenge = %q", challenge)
	}
	owner.send("POST", "/api/oauth/check", object{"query": app.query()}).wantError(403, "applications_off")
}

// Without this, the application gets a token that is paused, asks again, and so on.
func TestAPausedPersonSignsInBeforeAnApplicationConnects(t *testing.T) {
	t.Parallel()
	a, app := withApplications(t, func(c *config.Config) { c.SignIn.Providers = onlyProvidersOf() })
	owner := a.person("Owner", server.RoleEditor)
	held := app.connect(owner, "library:read")
	count := func() int { return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.api_tokens") }
	paused := func() any {
		t.Helper()
		return owner.send("POST", "/api/oauth/check", object{"query": app.query()}).want(200).decode()["paused"]
	}
	if paused() != false {
		t.Error("it is paused at first")
	}
	a.exec(pause, owner.id)
	app.fetch(app.refreshForm(held.refresh)).wantGrantError(400, "invalid_grant")
	if paused() != true {
		t.Error("the page does not know that it is paused")
	}
	events := func() int { return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.audit_events") }
	before := events()
	owner.send("POST", "/api/oauth/agree", app.agreement("library:read")).wantError(403, "sign_in_again")
	if n := count(); n != 1 || events() != before {
		t.Errorf("%d tokens and %d new events", n, events()-before)
	}
	a.exec("UPDATE plotgres.users SET last_sign_in_at = now() WHERE id = $1", owner.id)
	if paused() != false || !app.connect(owner, "library:read").works() {
		t.Error("it does not work after signing in again")
	}
}

// What runs ends when the host is removed, as when a token is revoked.
func TestAQueryEndsWithItsApplication(t *testing.T) {
	t.Parallel()
	a, app := withApplications(t)
	a.work()
	connection := a.connection()
	held := app.connect(a.sql(connection, "Owner"), "sql:run")
	done := make(chan answer, 1)
	go func() {
		done <- held.access.send("POST", "/api/mcp", call("run_sql", object{"connection_id": connection, "sql": endless}))
	}()
	a.awaitActive(1)
	a.admin.send("PUT", "/api/api-settings", object{"application_hosts": []string{}}).want(200)
	<-done
	a.awaitActive(0)
}

func TestSettingsForApplications(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn, applicationsPossible)
	put := func(hosts ...string) answer {
		return a.admin.send("PUT", "/api/api-settings", object{"application_hosts": hosts})
	}
	if now := a.admin.send("GET", "/api/api-settings", nil).want(200).decode(); len(now["application_hosts"].([]any)) != 0 || now["application_hosts_source"] != "app" || now["can_sign_in"] != true {
		t.Errorf("at first: %v", now)
	}
	if now := put("vscode.dev", "Claude.ai", "vscode.dev").want(200).decode(); !slices.Equal(now["application_hosts"].([]any), []any{"vscode.dev", "claude.ai"}) {
		t.Errorf("hosts = %v", now["application_hosts"])
	}
	if events := a.admin.send("GET", "/api/audit-events", nil).want(200).body; !strings.Contains(events, `"vscode.dev, claude.ai"`) {
		t.Errorf("events = %s", events)
	}
	put("https://claude.ai").wantError(422, "invalid_application_hosts")
	put("*").wantError(422, "invalid_application_hosts")
	a.person("Editor", server.RoleEditor).send("PUT", "/api/api-settings", object{"application_hosts": []string{"evil.example"}}).want(403)

	// Without an address of its own, Plotgres cannot say where people sign in.
	b := newAPI(t, tokensOn)
	b.admin.send("PUT", "/api/api-settings", object{"application_hosts": []string{"claude.ai"}}).wantError(422, "invalid_application_hosts")
	b.exec("INSERT INTO plotgres.application_hosts (host, position) VALUES ('claude.ai', 1)")
	b.nobody().send("GET", "/.well-known/oauth-authorization-server", nil).want(404)
}

func TestTheEnvironmentDecidesAboutApplications(t *testing.T) {
	t.Parallel()
	a, app := withApplications(t)
	owner := a.person("Owner", server.RoleEditor)
	held := app.connect(owner, "library:read")
	// The same data, with other settings of the server.
	b, fixed := *a, []string{"claude.ai"}
	b.logs, b.config.API.ApplicationHosts = &lockedBuffer{}, fixed
	b.serve()
	a.admin.at(&b).send("PUT", "/api/api-settings", object{"application_hosts": []string{app.host}}).wantError(409, "set_by_environment")
	if (heldTokens{access: held.access.at(&b)}).works() {
		t.Error("a host that the environment does not name works")
	}
	c := *a
	c.logs, c.config.API.ApplicationHosts = &lockedBuffer{}, []string{app.host}
	c.serve()
	a.exec("DELETE FROM plotgres.application_hosts")
	if (heldTokens{access: held.access.at(a)}).works() || !(heldTokens{access: held.access.at(&c)}).works() {
		t.Error("the environment does not win over what an administrator chose")
	}
}
