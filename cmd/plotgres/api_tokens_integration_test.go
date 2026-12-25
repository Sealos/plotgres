//go:build integration

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

func tokensOn(c *config.Config) {
	on := true
	c.API.Tokens, c.API.MCP = &on, &on
}

// pause makes the last sign-in of somebody without a password too old for their tokens.
const pause = "UPDATE plotgres.users SET password_hash = NULL, last_sign_in_at = now() - interval '31 days' WHERE id = $1"

var allScopes = []string{"library:read", "library:write", "schema:read", "sql:run", "schedule:write"}

// withoutPassword does something while a person has none, so that none is asked for.
func (p *person) withoutPassword(do func()) {
	p.a.t.Helper()
	hash := scan[*string](p.a.t, p.a.metadata, "SELECT password_hash FROM plotgres.users WHERE id = $1", p.id)
	p.a.exec("UPDATE plotgres.users SET password_hash = NULL WHERE id = $1", p.id)
	do()
	p.a.exec("UPDATE plotgres.users SET password_hash = $2 WHERE id = $1", p.id, hash)
}

// issue makes a token for a person.
func (p *person) issue(name string, scopes ...string) *person {
	p.a.t.Helper()
	var made object
	p.withoutPassword(func() {
		made = p.send("POST", "/api/account/tokens", object{"name": name, "scopes": scopes, "expires_in_days": 30}).want(http.StatusCreated).decode()
	})
	return &person{a: p.a, id: made["token"].(object)["id"].(string), email: p.email, token: made["secret"].(string)}
}

// service makes a service token. grants are pairs of a connection and an access level.
func (a *api) service(name, role string, scopes []string, grants ...string) *person {
	a.t.Helper()
	given := []object{}
	for i := 0; i < len(grants); i += 2 {
		given = append(given, object{"connection_id": grants[i], "access": grants[i+1]})
	}
	var made object
	a.admin.withoutPassword(func() {
		made = a.admin.send("POST", "/api/tokens", object{"name": name, "role": role, "scopes": scopes, "expires_in_days": 30, "grants": given}).want(http.StatusCreated).decode()
	})
	return &person{a: a, id: made["token"].(object)["id"].(string), token: made["secret"].(string)}
}

// tokenPolicy says who may use a route for tokens, independently of the code.
type tokenPolicy struct {
	// scopes are those of which one is enough.
	scopes []string
	policy
}

// forPeople are the routes that a service token cannot use, because what they make belongs to a person.
var forPeople = []string{"POST /api/v1/questions", "POST /api/v1/dashboards", "PUT /api/v1/questions/{id}/schedule", "POST /api/v1/questions/{id}/alerts", "POST /api/files/export", "POST /api/files/apply"}

func anyScope() []string { return allScopes }

// tokenPolicies has every route that accepts a token. All the others are in policies, and accept none.
var tokenPolicies = map[string]tokenPolicy{
	"GET /api/v1/connections":             {anyScope(), policy{server.SignedIn, "", 200, at("/api/v1/connections", nil)}},
	"GET /api/v1/connections/{id}/schema": {[]string{"schema:read"}, policy{server.Editor, access.Explore, 200, at("/api/v1/connections/{connection}/schema", nil)}},
	"POST /api/v1/connections/{id}/run":   {[]string{"sql:run"}, policy{server.Editor, access.SQL, 200, at("/api/v1/connections/{connection}/run", object{"sql": "SELECT 1"})}},
	"GET /api/v1/questions":               {[]string{"library:read"}, policy{server.SignedIn, "", 200, at("/api/v1/questions", nil)}},
	"GET /api/v1/questions/{id}":          {[]string{"library:read"}, policy{server.SignedIn, access.View, 200, at("/api/v1/questions/{question}", nil)}},
	"POST /api/v1/questions/{id}/run":     {[]string{"library:read"}, policy{server.SignedIn, access.View, 200, at("/api/v1/questions/{question}/run", object{})}},
	// It also needs sql:run, see TestWritingNeedsTheScopeForSQL. This body has no name.
	"POST /api/v1/questions":                           {[]string{"library:write"}, policy{server.Editor, "", 422, at("/api/v1/questions", object{})}},
	"PATCH /api/v1/questions/{id}":                     {[]string{"library:write"}, policy{server.Editor, access.SQL, 200, at("/api/v1/questions/{question}", object{"version": 1, "name": "New"})}},
	"GET /api/v1/questions/{id}/schedule":              {[]string{"library:read"}, policy{server.SignedIn, access.View, 200, at("/api/v1/questions/{question}/schedule", nil)}},
	"PUT /api/v1/questions/{id}/schedule":              {[]string{"schedule:write"}, policy{server.Editor, access.SQL, 200, at("/api/v1/questions/{question}/schedule", daily)}},
	"GET /api/v1/questions/{id}/alerts":                {[]string{"schedule:write"}, policy{server.Editor, access.View, 200, at("/api/v1/questions/{question}/alerts", nil)}},
	"POST /api/v1/questions/{id}/alerts":               {[]string{"schedule:write"}, policy{server.Editor, access.View, 201, at("/api/v1/questions/{question}/alerts", quietAlert)}},
	"POST /api/v1/dashboards":                          {[]string{"library:write"}, policy{server.Editor, "", 201, at("/api/v1/dashboards", object{"name": "New", "folder_id": library.Personal})}},
	"GET /api/v1/folders":                              {[]string{"library:read"}, policy{server.SignedIn, "", 200, at("/api/v1/folders", nil)}},
	"POST /api/v1/folders":                             {[]string{"library:write"}, policy{server.Editor, "", 422, at("/api/v1/folders", object{"name": ""})}},
	"POST /api/v1/library/move":                        {[]string{"library:write"}, policy{server.Editor, access.SQL, 204, withQuestion("/api/v1/library/move", object{"folder_id": library.Top})}},
	"GET /api/v1/dashboards":                           {[]string{"library:read"}, policy{server.SignedIn, "", 200, at("/api/v1/dashboards", nil)}},
	"GET /api/v1/dashboards/{id}":                      {[]string{"library:read"}, policy{server.SignedIn, "", 200, at("/api/v1/dashboards/{dashboard}", nil)}},
	"PATCH /api/v1/dashboards/{id}":                    {[]string{"library:write"}, policy{server.Editor, "", 200, at("/api/v1/dashboards/{dashboard}", object{"version": 1, "name": "New"})}},
	"POST /api/v1/dashboards/{id}/cards/{card_id}/run": {[]string{"library:read"}, policy{server.SignedIn, access.View, 200, at("/api/v1/dashboards/{dashboard}/cards/{card}/run", object{})}},
	"GET /api/v1/executions":                           {anyScope(), policy{server.SignedIn, "", 200, at("/api/v1/executions", nil)}},
	"POST /api/v1/executions/{id}/cancel":              {anyScope(), policy{server.SignedIn, "", 404, at("/api/v1/executions/{execution}/cancel", nil)}},
	"GET /api/v1/openapi.json":                         {anyScope(), policy{server.SignedIn, "", 200, at("/api/v1/openapi.json", nil)}},
	// These are for the commands of the program. What the scopes allow is in TestWhatTokensMayDoWithFiles.
	"POST /api/files/export": {[]string{"library:read", "files:write", "admin:read", "admin:write"}, policy{server.Editor, "", 200, at("/api/files/export", object{"source": "files"})}},
	"POST /api/files/apply":  {[]string{"library:read", "files:write", "admin:read", "admin:write"}, policy{server.Editor, "", 200, at("/api/files/apply", object{"files": []object{{"path": "plotgres.yaml", "content": "kind: plotgres\nformat: 1\nsource: files\n"}}})}},
	// Each tool has a scope of its own, see TestToolsNeedTheirScope.
	"POST /api/mcp": {anyScope(), policy{server.SignedIn, "", 200, at("/api/mcp", object{"jsonrpc": "2.0", "id": 1, "method": "ping"})}},
}

// Every route is either for sessions or for tokens, and each one for tokens has exactly the scopes, the
// role and the level of the table.
func TestEveryRouteForTokens(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	a.createItems()
	routes := map[string]bool{}
	for _, route := range a.modules.routes() {
		name := route.Method + " " + route.Path
		routes[name] = true
		var scopes []string
		for _, scope := range route.Scopes {
			scopes = append(scopes, string(scope))
		}
		p, ok := tokenPolicies[name]
		switch _, forSessions := policies[name]; {
		case ok == forSessions:
			t.Errorf("%s has to be in exactly one of the two tables", name)
		case !slices.Equal(p.scopes, scopes) || ok && p.role != route.Access:
			t.Errorf("%s: scopes %v and access %d, want %v and %d", name, scopes, route.Access, p.scopes, p.role)
		}
	}
	for name, p := range tokenPolicies {
		if !routes[name] {
			t.Errorf("%s does not exist", name)
			continue
		}
		method, _, _ := strings.Cut(name, " ")
		t.Run(name, func(t *testing.T) {
			for _, level := range []access.Level{access.None, access.View, access.Explore, access.SQL} {
				for _, role := range []server.Role{server.RoleEditor, server.RoleViewer} {
					s := a.scene()
					who := a.person("Someone", role)
					effective := access.Effective(role, access.None, &level)
					if role == server.RoleViewer && !slices.Contains(p.scopes, "library:read") {
						continue // A viewer cannot have the scope: see TestWhatATokenCannotGet.
					}
					a.grant(s.connection, who, level)
					scopes := []string{p.scopes[0]}
					if name == "POST /api/v1/questions" {
						scopes = append(scopes, "sql:run")
					}
					request := p.request(a, s)
					got := who.issue("Program", scopes...).send(method, request.path, request.body)
					if want := p.want(role, effective); got.status != want {
						t.Errorf("%s with %s gets %d, want %d: %s", role, level, got.status, want, got.body)
					}
				}
			}
			// The same without a person.
			s := a.scene()
			request := p.request(a, s)
			token := a.service("Service", "editor", allScopes, s.connection, "sql")
			if slices.Contains(forPeople, name) {
				token.send(method, request.path, request.body).wantError(http.StatusForbidden, "person_required")
			} else if got := token.send(method, request.path, request.body); got.status != p.allowed {
				t.Errorf("a service token gets %d, want %d: %s", got.status, p.allowed, got.body)
			}
			s = a.scene()
			request = p.request(a, s)
			got, want := a.service("Service", "editor", allScopes).send(method, request.path, request.body), p.want(server.RoleEditor, access.None)
			if !slices.Contains(forPeople, name) && got.status != want {
				t.Errorf("a service token without access gets %d, want %d: %s", got.status, want, got.body)
			}

			// Every other scope is not enough.
			others := slices.DeleteFunc(slices.Clone(allScopes), func(scope string) bool { return slices.Contains(p.scopes, scope) })
			if len(others) > 0 {
				got := a.service("Service", "editor", others, s.connection, "sql").send(method, request.path, request.body)
				got.wantError(http.StatusForbidden, "insufficient_scope")
				if challenge := got.header.Get("WWW-Authenticate"); !strings.Contains(challenge, `error="insufficient_scope"`) || !strings.Contains(challenge, p.scopes[0]) {
					t.Errorf("challenge = %q", challenge)
				}
			}
			// A session is worth nothing here, also not that of an administrator.
			if got := a.admin.send(method, request.path, request.body); got.status != http.StatusUnauthorized || got.header.Get("WWW-Authenticate") != "Bearer" {
				t.Errorf("a session gets %d", got.status)
			}
		})
	}
}

// Attack: use a token for what it is not for. No route of the web app knows tokens, so whoever sends one is
// nobody there: signing in, accounts, users, tokens, settings, connections with their passwords, public links.
func TestTokensWorkNowhereElse(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	a.createItems()
	token := a.admin.issue("Program", allScopes...)
	service := a.service("Service", "editor", allScopes)
	for name, p := range policies {
		method, _, _ := strings.Cut(name, " ")
		s := a.scene()
		request := p.request(a, s)
		for _, who := range []*person{token, service} {
			if p.role == server.Public && method != "GET" {
				continue // They look at neither a session nor a token, and some count attempts.
			}
			if got, want := who.send(method, request.path, request.body), p.want("", access.None); got.status != want {
				t.Errorf("%s: a token gets %d, want %d: %s", name, got.status, want, got.body)
			}
		}
	}
}

// Attack: get in with something that is not a token that works. The answer is always the same.
func TestWhatIsNoToken(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	owner := a.person("Owner", server.RoleEditor)
	good := owner.issue("Program", "library:read")
	good.send("GET", "/api/v1/questions", nil).want(http.StatusOK)
	expired, revoked := owner.issue("Old", "library:read"), owner.issue("Gone", "library:read")
	a.exec("UPDATE plotgres.api_tokens SET created_at = now() - interval '2 days', expires_at = now() WHERE id = $1", expired.id)
	owner.send("DELETE", "/api/account/tokens/"+revoked.id, nil).want(http.StatusNoContent)

	want := a.nobody().send("GET", "/api/v1/questions", nil).want(http.StatusUnauthorized).failure()
	hash := sha256.Sum256([]byte(good.token))
	for name, header := range map[string]map[string]string{
		"expired":      {"Authorization": "Bearer " + expired.token},
		"revoked":      {"Authorization": "Bearer " + revoked.token},
		"cut":          {"Authorization": "Bearer " + good.token[:len(good.token)-1]},
		"longer":       {"Authorization": "Bearer " + good.token + "A"},
		"another kind": {"Authorization": "Bearer " + strings.Replace(good.token, "_pat_", "_svc_", 1)},
		"its hash":     {"Authorization": "Bearer " + hex.EncodeToString(hash[:])},
		"its ID":       {"Authorization": "Bearer " + good.id},
		"basic":        {"Authorization": "Basic " + good.token},
		"no scheme":    {"Authorization": good.token},
		"a cookie":     {"Cookie": "__Host-plotgres_session=" + good.token},
		"a session":    {"Authorization": "Bearer " + owner.cookie},
		"a link":       {"Plotgres-Link": good.token},
	} {
		who := &person{a: a, header: header}
		got := who.send("GET", "/api/v1/questions", nil)
		if got.failure() != want {
			t.Errorf("%s: %s, want %s", name, got.failure(), want)
		}
	}
	a.nobody().send("GET", "/api/v1/questions?access_token="+good.token+"&token="+good.token, nil).wantError(http.StatusUnauthorized, "invalid_token")
	// A token is no session either.
	(&person{a: a, cookie: good.token}).send("GET", "/api/account", nil).wantError(http.StatusUnauthorized, "sign_in_required")
}

// Attack: a page of another site uses the API. No answer allows a page to read it, and what a page sends is
// refused, even with a token.
func TestPagesOfOtherSites(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	token := a.person("Owner", server.RoleEditor).issue("Program", "library:read")
	for _, path := range []string{"/api/v1/questions", "/api/mcp"} {
		method := map[bool]string{true: "GET", false: "POST"}[strings.HasPrefix(path, "/api/v1")]
		for _, origin := range []string{"https://evil.example", "http://localhost:3000", "null", a.url} {
			page := *token
			page.header = map[string]string{"Origin": origin}
			got := page.send(method, path, object{"jsonrpc": "2.0", "id": 1, "method": "ping"})
			got.want(http.StatusForbidden)
			page.token, page.cookie = "", a.admin.cookie
			page.send(method, path, object{}).want(http.StatusForbidden)

			page.header["Access-Control-Request-Method"], page.header["Access-Control-Request-Headers"] = method, "authorization"
			asked := page.send("OPTIONS", path, nil)
			for _, answer := range []answer{got, asked} {
				for name := range answer.header {
					if strings.HasPrefix(name, "Access-Control-") {
						t.Errorf("%s from %s: the header %s", path, origin, name)
					}
				}
			}
			if asked.status < 400 {
				t.Errorf("a preflight for %s gets %d", path, asked.status)
			}
		}
	}
}

// Attack: turn a session, or a scope, into more than it is.
func TestWhatATokenCannotGet(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	connection := a.connection()
	const password = "a long enough password"
	editor, viewer := a.sql(connection, "Editor"), a.person("Viewer", server.RoleViewer)
	a.admin.send("PUT", "/api/users/"+editor.id+"/password", object{"password": password}).want(http.StatusNoContent)
	editor = editor.again("another session")
	valid := object{"name": "Program", "scopes": []string{"library:read"}, "expires_in_days": 30}

	// A session alone is not enough, if there is a password.
	editor.send("POST", "/api/account/tokens", valid).wantError(http.StatusForbidden, "wrong_password")
	editor.send("POST", "/api/account/tokens", with(valid, "password", "another password")).wantError(http.StatusForbidden, "wrong_password")
	made := editor.send("POST", "/api/account/tokens", with(valid, "password", password)).want(http.StatusCreated).decode()["token"].(object)
	second := a.person("Second", server.RoleAdministrator)
	a.admin.send("PUT", "/api/users/"+second.id+"/password", object{"password": password}).want(http.StatusNoContent)
	second = second.again("a third session")
	second.send("POST", "/api/tokens", with(valid, "role", "viewer")).wantError(http.StatusForbidden, "wrong_password")
	second.send("POST", "/api/tokens", with(valid, "role", "viewer", "password", password)).want(http.StatusCreated)

	a.exec("UPDATE plotgres.users SET password_hash = NULL WHERE id = ANY ($1)", []string{editor.id, viewer.id, a.admin.id})
	for name, change := range map[string][]any{
		"no name":       {"name", " "},
		"two lines":     {"name", "a\nb"},
		"no scope":      {"scopes", []string{}},
		"unknown scope": {"scopes", []string{"library:read", "admin"}},
		"no end":        {"expires_in_days", 0},
		"in the past":   {"expires_in_days", -1},
		"too long":      {"expires_in_days", 91},
	} {
		if got := editor.send("POST", "/api/account/tokens", with(valid, change...)); got.status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, got.status, got.body)
		}
		if got := a.admin.send("POST", "/api/tokens", with(with(valid, "role", "editor"), change...)); got.status != http.StatusUnprocessableEntity {
			t.Errorf("%s, for a service token: %d %s", name, got.status, got.body)
		}
	}
	for _, scope := range allScopes[1:] {
		viewer.send("POST", "/api/account/tokens", with(valid, "scopes", []string{scope})).wantError(http.StatusUnprocessableEntity, "invalid_scopes")
	}
	// No token is an administrator, and access has to be named.
	for name, change := range map[string][]any{
		"administrator":            {"role", "administrator"},
		"no role":                  {"role", ""},
		"an unknown connection":    {"grants", []object{{"connection_id": missingID, "access": "view"}}},
		"a connection twice":       {"grants", []object{{"connection_id": connection, "access": "view"}, {"connection_id": connection, "access": "sql"}}},
		"an unknown level":         {"grants", []object{{"connection_id": connection, "access": "all"}}},
		"a viewer who can run SQL": {"role", "viewer", "grants", []object{{"connection_id": connection, "access": "sql"}}},
	} {
		if got := a.admin.send("POST", "/api/tokens", with(with(valid, "role", "editor"), change...)); got.status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, got.status, got.body)
		}
	}
	editor.send("POST", "/api/tokens", with(valid, "role", "editor")).wantError(http.StatusForbidden, "forbidden")

	// What belongs to someone else does not exist.
	for _, id := range []string{made["id"].(string), missingID, "x"} {
		viewer.send("DELETE", "/api/account/tokens/"+id, nil).wantError(http.StatusNotFound, "not_found")
	}
	if own := viewer.send("GET", "/api/account/tokens", nil).want(200).decode()["tokens"].([]any); len(own) != 0 {
		t.Errorf("the viewer sees %v", own)
	}
	if own := editor.send("GET", "/api/account/tokens", nil).want(200).decode()["tokens"].([]any); len(own) != 1 {
		t.Errorf("the editor sees %v", own)
	}

	for range 49 {
		editor.issue("One of many", "library:read")
	}
	editor.send("POST", "/api/account/tokens", valid).wantError(http.StatusConflict, "too_many_tokens")
}

// Attack: write SQL into a question without the scope for SQL, and run the question.
func TestWritingNeedsTheScopeForSQL(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	connection := a.connection()
	question := a.question(connection, "SELECT 1")
	owner := a.sql(connection, "Owner")
	draft := object{"connection_id": connection, "name": "New", "folder_id": library.Top, "sql": "SELECT {{n}}::int AS n", "parameters": []object{{"name": "n", "label": "", "type": "integer", "default_value": "4", "required": false}}, "tags": []string{"Sales"}}

	writer := owner.issue("Writer", "library:read", "library:write", "schema:read")
	writer.send("POST", "/api/v1/questions", draft).wantError(http.StatusForbidden, "insufficient_scope")
	path := "/api/v1/questions/" + question
	writer.send("PATCH", path, object{"version": 1, "sql": "SELECT 2"}).wantError(http.StatusForbidden, "insufficient_scope")
	writer.send("PATCH", path, object{"version": 1, "parameters": []object{}}).wantError(http.StatusForbidden, "insufficient_scope")
	renamed := writer.send("PATCH", path, object{"version": 1, "name": "Renamed", "description": "Why"}).want(http.StatusOK).decode()
	if renamed["name"] != "Renamed" || renamed["sql"] != "SELECT 1" || renamed["version"] != 2.0 {
		t.Errorf("renamed = %v", renamed)
	}
	writer.send("PATCH", path, object{"version": 1, "name": "Late"}).wantError(http.StatusConflict, "version_conflict")
	writer.send("PATCH", path, object{"version": 2, "connection_id": connection}).wantError(http.StatusBadRequest, "invalid_json")

	program := owner.issue("Program", allScopes...)
	made := program.send("POST", "/api/v1/questions", draft).want(http.StatusCreated).decode()
	if made["kind"] != "sql" || made["tags"].([]any)[0] != "sales" || made["parameters"].([]any)[0].(object)["default_value"] != "4" {
		t.Errorf("made = %v", made)
	}
	changed := program.send("PATCH", path, object{"version": 2, "sql": "SELECT 2 AS n", "tags": []string{"a"}}).want(http.StatusOK).decode()
	if changed["sql"] != "SELECT 2 AS n" || changed["name"] != "Renamed" || changed["description"] != "Why" {
		t.Errorf("changed = %v", changed)
	}
	// What a service token changes has no last editor.
	a.service("Service", "editor", allScopes, connection, "sql").send("PATCH", path, object{"version": 3, "name": "By nobody"}).want(http.StatusOK)
	if q := a.admin.send("GET", "/api/questions/"+question, nil).want(200).decode(); q["updated_by"] != nil || q["created_by"].(object)["name"] != "Admin" {
		t.Errorf("question = %v", q)
	}
}

// Attack: use the token of an administrator for more than the data. It has every connection, and nothing
// else that only administrators have.
func TestATokenAdministersNothing(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	a.work()
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	private, board := owner.questionIn(library.Personal, connection), owner.dashboardIn(library.Personal)
	token := a.admin.issue("Program", allScopes...)
	if got := token.send("POST", "/api/v1/connections/"+connection+"/run", object{"sql": "SELECT 1"}); got.status != http.StatusOK {
		t.Errorf("an administrator has no access: %s", got.body)
	}
	for _, path := range []string{"/api/v1/questions/" + private, "/api/v1/dashboards/" + board} {
		token.send("GET", path, nil).wantError(http.StatusNotFound, "not_found")
		token.send("PATCH", path, object{"version": 1, "name": "Mine"}).wantError(http.StatusNotFound, "not_found")
	}
	token.send("POST", "/api/v1/questions/"+private+"/run", object{}).wantError(http.StatusNotFound, "not_found")
	for _, path := range []string{"/api/v1/questions", "/api/v1/questions?q=private", "/api/v1/dashboards", "/api/v1/dashboards?q=private"} {
		if got := token.send("GET", path, nil).want(200); strings.Contains(got.body, "Private plans") {
			t.Errorf("%s has %s", path, got.body)
		}
	}
	// The owner's own token has them.
	own := owner.issue("Program", "library:read")
	own.send("POST", "/api/v1/questions/"+private+"/run", object{}).want(http.StatusOK)
	if got := own.send("GET", "/api/v1/questions?q=private", nil).want(200); !strings.Contains(got.body, private) {
		t.Errorf("the owner's token finds %s", got.body)
	}
}

// Attack: take over what is private, or act for a person, with a service token.
func TestAServiceTokenIsNobody(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	open, named := a.connection("default_access", "sql"), a.connection("name", "Named", "expose_user_identity", true)
	owner := a.sql(open, "Owner")
	private := owner.questionIn(library.Personal, open)
	shared := a.question(named, "SELECT current_setting('plotgres.user')")

	// The default of a connection is for people.
	stranger := a.service("Stranger", "editor", allScopes)
	stranger.send("POST", "/api/v1/connections/"+open+"/run", object{"sql": "SELECT 1"}).wantError(http.StatusNotFound, "not_found")
	token := a.service("Service", "editor", allScopes, open, "sql", named, "sql")
	token.send("GET", "/api/v1/questions/"+private, nil).wantError(http.StatusNotFound, "not_found")
	token.send("POST", "/api/v1/questions/"+private+"/run", object{}).wantError(http.StatusNotFound, "not_found")
	for _, ask := range []answer{
		token.send("POST", "/api/v1/questions/"+shared+"/run", object{}),
		token.send("POST", "/api/v1/connections/"+named+"/run", object{"sql": "SELECT 1"}),
	} {
		ask.wantError(http.StatusUnprocessableEntity, "person_required")
	}
	// A person's token names the person.
	if got := owner.a.sql(named, "Named").issue("Program", "library:read").send("POST", "/api/v1/questions/"+shared+"/run", object{}).want(200); !strings.Contains(got.body, "named.") {
		t.Errorf("the database hears of %s", got.body)
	}

	// It is no user, and cannot sign in.
	for _, path := range []string{"/api/users", "/api/library/owners"} {
		if got := a.admin.send("GET", path, nil).want(200); strings.Contains(got.body, token.id) || strings.Contains(got.body, "Service") {
			t.Errorf("%s has the token: %s", path, got.body)
		}
	}
	a.nobody().send("POST", "/api/session", object{"email": "Service", "password": token.token}).wantError(http.StatusUnauthorized, "invalid_credentials")
	// It stays when who made it is gone.
	other := a.person("Other", server.RoleAdministrator)
	a.exec("UPDATE plotgres.users SET password_hash = NULL WHERE id = $1", other.id)
	made := other.send("POST", "/api/tokens", object{"name": "Left behind", "role": "viewer", "scopes": []string{"library:read"}, "expires_in_days": 1,
		"grants": []object{{"connection_id": open, "access": "view"}}}).want(http.StatusCreated).decode()
	a.admin.send("PATCH", "/api/users/"+other.id, object{"active": false}).want(200)
	(&person{a: a, token: made["secret"].(string)}).send("GET", "/api/v1/questions", nil).want(200)
}

// Attack: read a token from somewhere. Only the answer to its creation has it.
func TestTheSecretIsShownOnce(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	owner := a.person("Owner", server.RoleEditor)
	token, service := owner.issue("Program", "library:read"), a.service("Service", "viewer", []string{"library:read"})
	for _, who := range []*person{token, service} {
		who.send("GET", "/api/v1/questions", nil).want(200)
		who.send("GET", "/api/v1/questions/x", nil).want(404)
	}
	a.admin.send("DELETE", "/api/tokens/"+service.id, nil).want(204)
	everything := a.logs.String()
	for _, path := range []string{"/api/tokens", "/api/audit-events", "/api/executions/all"} {
		everything += a.admin.send("GET", path, nil).want(200).body
	}
	everything += owner.send("GET", "/api/account/tokens", nil).want(200).body
	everything += scan[string](t, a.metadata, "SELECT coalesce(string_agg(t::text, ' '), '') FROM plotgres.api_tokens t")
	for _, secret := range []string{token.token, service.token} {
		if strings.Contains(everything, strings.TrimPrefix(strings.TrimPrefix(secret, "plotgres_pat_"), "plotgres_svc_")[:20]) {
			t.Error("a token is somewhere else than in the answer that created it")
		}
	}
	hash := sha256.Sum256([]byte(token.token))
	if stored := scan[[]byte](t, a.metadata, "SELECT token_hash FROM plotgres.api_tokens WHERE id = $1", token.id); !slices.Equal(stored, hash[:]) {
		t.Error("the database has something else than the hash")
	}
}

func TestSettingsOfTheAPI(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	owner := a.person("Owner", server.RoleEditor)
	valid := object{"name": "Program", "scopes": []string{"library:read"}, "expires_in_days": 7}
	want := object{"enabled": false, "enabled_source": "app", "max_days": 90.0, "max_days_source": "app", "mcp": false, "mcp_source": "app", "sign_in_days": 30.0, "sign_in_days_source": "app"}
	same := func(got object) {
		t.Helper()
		for key, value := range want {
			if got[key] != value {
				t.Errorf("%s = %v, want %v", key, got[key], value)
			}
		}
	}
	same(a.admin.send("GET", "/api/api-settings", nil).want(200).decode())
	owner.send("POST", "/api/account/tokens", valid).wantError(http.StatusForbidden, "api_tokens_off")
	a.admin.send("POST", "/api/tokens", with(valid, "role", "viewer")).wantError(http.StatusForbidden, "api_tokens_off")

	want["enabled"], want["max_days"] = true, 5.0
	same(a.admin.send("PUT", "/api/api-settings", object{"enabled": true, "max_days": 5}).want(200).decode())
	a.exec("UPDATE plotgres.users SET password_hash = NULL WHERE id = $1", owner.id)
	owner.send("POST", "/api/account/tokens", valid).wantError(http.StatusUnprocessableEntity, "invalid_expires_in_days")
	for _, days := range []int{-1, 3651} {
		a.admin.send("PUT", "/api/api-settings", object{"sign_in_days": days}).wantError(http.StatusUnprocessableEntity, "invalid_sign_in_days")
	}
	want["sign_in_days"] = 0.0
	same(a.admin.send("PUT", "/api/api-settings", object{"sign_in_days": 0}).want(200).decode())
	for _, days := range []int{0, -3, 3651} {
		a.admin.send("PUT", "/api/api-settings", object{"max_days": days}).wantError(http.StatusUnprocessableEntity, "invalid_max_days")
	}
	a.admin.send("PUT", "/api/api-settings", object{"max_days": 90}).want(200)
	token := owner.issue("Program", "library:read")
	token.send("GET", "/api/v1/questions", nil).want(200)

	token2 := owner.issue("Second", "library:read")
	a.admin.send("PATCH", "/api/users/"+owner.id, object{"active": false}).want(200)
	token2.send("GET", "/api/v1/questions", nil).want(401)
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.audit_events WHERE action = 'token_revoked' AND target_name IN ('Program', 'Second') AND actor_id = $1", a.admin.id); n != 2 {
		t.Errorf("%d events for the tokens that ended with the person", n)
	}
	a.admin.send("PATCH", "/api/users/"+owner.id, object{"active": true}).want(200)
	owner = owner.again("a new session")
	token = owner.issue("Program", "library:read")

	// The MCP server has its own switch, and needs the other one too.
	ping := object{"jsonrpc": "2.0", "id": 1, "method": "ping"}
	token.send("POST", "/api/mcp", ping).wantError(http.StatusForbidden, "mcp_off")
	a.admin.send("PUT", "/api/api-settings", object{"mcp": true}).want(200)
	token.send("POST", "/api/mcp", ping).want(200)
	a.admin.send("PUT", "/api/api-settings", object{"enabled": false}).want(200)
	token.send("POST", "/api/mcp", ping).wantError(http.StatusUnauthorized, "invalid_token")
	token.send("GET", "/api/v1/questions", nil).wantError(http.StatusUnauthorized, "invalid_token")

	var changes []string
	for _, event := range a.admin.send("GET", "/api/audit-events?kind=api", nil).want(200).decode()["events"].([]any) {
		for _, change := range event.(object)["changes"].([]any) {
			c := change.(object)
			if c["old"] != nil && c["new"] != nil {
				changes = append(changes, c["field"].(string)+" "+c["old"].(string)+" "+c["new"].(string))
			}
		}
	}
	if got := strings.Join(changes, ", "); got != "api_tokens true false, mcp false true, token_max_days 5 90, token_sign_in_days 30 0, api_tokens false true, token_max_days 90 5" {
		t.Errorf("changes = %s", got)
	}
}

// Attack: turn on in Plotgres what the server forbids.
func TestTheEnvironmentWins(t *testing.T) {
	t.Parallel()
	a := newAPI(t, func(c *config.Config) {
		off, days := false, 7
		c.API = config.API{Tokens: &off, TokenMaxDays: &days, MCP: &off, TokenSignInDays: &days}
	})
	for _, change := range []object{{"enabled": true}, {"max_days": 100}, {"mcp": true}, {"sign_in_days": 0}} {
		a.admin.send("PUT", "/api/api-settings", change).wantError(http.StatusConflict, "set_by_environment")
	}
	a.exec("UPDATE plotgres.instance_settings SET api_tokens_enabled = true, mcp_enabled = true, api_token_max_days = 100")
	owner := a.person("Owner", server.RoleEditor)
	owner.send("POST", "/api/account/tokens", object{"name": "a", "scopes": []string{"library:read"}, "expires_in_days": 1}).wantError(http.StatusForbidden, "api_tokens_off")

	b := newAPI(t, func(c *config.Config) {
		on, off, days := true, false, 7
		c.API = config.API{Tokens: &on, TokenMaxDays: &days, MCP: &off}
	})
	b.exec("UPDATE plotgres.instance_settings SET mcp_enabled = true, api_token_max_days = 100")
	owner = b.person("Owner", server.RoleEditor)
	b.exec("UPDATE plotgres.users SET password_hash = NULL WHERE id = $1", owner.id)
	owner.send("POST", "/api/account/tokens", object{"name": "a", "scopes": []string{"library:read"}, "expires_in_days": 8}).wantError(http.StatusUnprocessableEntity, "invalid_expires_in_days")
	b.exec("UPDATE plotgres.users SET password_hash = '$argon2id$none' WHERE id = $1", owner.id)
	b.exec("UPDATE plotgres.users SET password_hash = NULL WHERE id = $1", b.admin.id)
	made := b.admin.send("POST", "/api/tokens", object{"name": "a", "role": "viewer", "scopes": []string{"library:read"}, "expires_in_days": 7}).want(201).decode()
	token := &person{a: b, token: made["secret"].(string)}
	token.send("GET", "/api/v1/questions", nil).want(200)
	token.send("POST", "/api/mcp", object{"jsonrpc": "2.0", "id": 1, "method": "ping"}).wantError(http.StatusForbidden, "mcp_off")
}

// Attack: make a token with the old password while its owner changes it, so that it is not among those that
// end with the change.
func TestATokenDoesNotOutliveThePasswordThatMadeIt(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	const password = "a long enough password"
	owner := a.person("Owner", server.RoleEditor)
	a.admin.send("PUT", "/api/users/"+owner.id+"/password", object{"password": password}).want(http.StatusNoContent)
	owner = owner.again("another session")
	tx, err := connectLike(t, a.metadata).Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// As the change of a password does, which keeps the session.
	if _, err := tx.Exec(t.Context(), "UPDATE plotgres.users SET password_hash = '$argon2id$other' WHERE id = $1", owner.id); err != nil {
		t.Fatal(err)
	}
	done := make(chan answer, 1)
	go func() {
		done <- owner.send("POST", "/api/account/tokens", object{"name": "Late", "scopes": []string{"library:read"}, "expires_in_days": 1, "password": password})
	}()
	a.await("a wait for the lock", func() bool {
		return scan[bool](t, a.metadata, "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')")
	})
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	(<-done).wantError(http.StatusConflict, "password_changed")
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.api_tokens"); n != 0 {
		t.Errorf("there are %d tokens", n)
	}
}

// Attack: leave the company, where only the provider hears of it, and go on with a token. It pauses some days after
// the last sign-in, and works again with the next one.
func TestATokenPausesWithoutASignIn(t *testing.T) {
	t.Parallel()
	a := newAPI(t, func(c *config.Config) { c.SignIn.Providers = onlyProvidersOf() })
	a.admin.send("PUT", "/api/api-settings", object{"enabled": true, "mcp": true}).want(200)
	leaver, colleague := a.person("Leaver", server.RoleEditor), a.person("Colleague", server.RoleEditor)
	token, other := leaver.issue("Program", "library:read"), colleague.issue("Program", "library:read")
	service := a.service("Service", "viewer", []string{"library:read"})
	signedIn := func(who *person, ago string) {
		a.exec("UPDATE plotgres.users SET password_hash = NULL, last_sign_in_at = now() - $2::interval WHERE id = $1", who.id, ago)
	}
	own := func() object {
		t.Helper()
		listed := leaver.send("GET", "/api/account/tokens", nil).want(200).decode()["tokens"].([]any)[0].(object)
		for _, entry := range a.admin.send("GET", "/api/tokens", nil).want(200).decode()["tokens"].([]any) {
			if e := entry.(object); e["id"] == token.id && (e["paused"] != listed["paused"] || e["pauses_at"] != listed["pauses_at"]) {
				t.Errorf("an administrator sees %v, and the person %v", e, listed)
			}
		}
		return listed
	}
	works := func() { t.Helper(); token.send("GET", "/api/v1/questions", nil).want(200) }
	paused := func() {
		t.Helper()
		got := token.send("GET", "/api/v1/questions", nil)
		got.wantError(http.StatusUnauthorized, "token_paused")
		if challenge := got.header.Get("WWW-Authenticate"); !strings.Contains(challenge, `error="invalid_token"`) || !strings.Contains(got.body, "as soon as they sign in") {
			t.Errorf("challenge %q, answer %s", challenge, got.body)
		}
		token.send("POST", "/api/mcp", object{"jsonrpc": "2.0", "id": 1, "method": "ping"}).wantError(http.StatusUnauthorized, "token_paused")
	}

	// With a password, a sign-in says nothing about the provider.
	a.exec("UPDATE plotgres.users SET last_sign_in_at = now() - interval '300 days' WHERE id = $1", leaver.id)
	works()
	if listed := own(); listed["pauses_at"] != nil || listed["paused"] != false {
		t.Errorf("listed = %v", listed)
	}
	signedIn(leaver, "29 days")
	works()
	if listed := own(); listed["pauses_at"] == nil || listed["paused"] != false {
		t.Errorf("listed = %v", listed)
	}
	signedIn(leaver, "30 days")
	paused()
	if listed := own(); listed["pauses_at"] == nil || listed["paused"] != true {
		t.Errorf("listed = %v", listed)
	}
	// Nobody else is concerned, and a service token is nobody.
	other.send("GET", "/api/v1/questions", nil).want(200)
	a.exec("UPDATE plotgres.users SET password_hash = NULL, last_sign_in_at = now() - interval '300 days', created_at = now() - interval '400 days' WHERE id = $1", a.admin.id)
	service.send("GET", "/api/v1/questions", nil).want(200)

	// The next sign-in is enough.
	signedIn(leaver, "0")
	works()
	// The setting counts at once, for tokens that exist.
	signedIn(leaver, "10 days")
	a.admin.send("PUT", "/api/api-settings", object{"sign_in_days": 7}).want(200)
	paused()
	a.admin.send("PUT", "/api/api-settings", object{"sign_in_days": 0}).want(200)
	signedIn(leaver, "3000 days")
	works()
	if listed := own(); listed["pauses_at"] != nil {
		t.Errorf("listed = %v", listed)
	}
	// Whoever was never seen to sign in was not seen since the account exists.
	a.admin.send("PUT", "/api/api-settings", object{"sign_in_days": 30}).want(200)
	a.exec("UPDATE plotgres.users SET last_sign_in_at = NULL, created_at = now() - interval '31 days' WHERE id = $1", leaver.id)
	paused()
	// What is wrong with a token for another reason is not told.
	a.exec("UPDATE plotgres.api_tokens SET created_at = now() - interval '2 days', expires_at = now() WHERE id = $1", token.id)
	token.send("GET", "/api/v1/questions", nil).wantError(http.StatusUnauthorized, "invalid_token")
}

func onlyProvidersOf() []config.OpenIDProvider {
	var c config.Config
	onlyProviders(&c)
	return c.SignIn.Providers
}

// While nobody can sign in with a password, having one makes no difference. The environment wins here too.
func TestWithoutPasswordsEveryTokenPauses(t *testing.T) {
	t.Parallel()
	days := 5
	a := newAPI(t, tokensOn, onlyProviders, func(c *config.Config) { c.API.TokenSignInDays = &days })
	a.exec("UPDATE plotgres.instance_settings SET api_token_sign_in_days = 0")
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	token := owner.issue("Program", allScopes...)
	token.send("GET", "/api/v1/questions", nil).want(200)
	a.exec("UPDATE plotgres.users SET last_sign_in_at = now() - interval '6 days' WHERE id = $1", owner.id)
	token.send("GET", "/api/v1/questions", nil).wantError(http.StatusUnauthorized, "token_paused")
	if listed := owner.send("GET", "/api/account/tokens", nil).want(200).decode()["tokens"].([]any)[0].(object); listed["paused"] != true {
		t.Errorf("listed = %v", listed)
	}
}

// Attack: hide a token behind very many others.
func TestEveryTokenOfAPersonIsListedAndRevoked(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	owner := a.person("Owner", server.RoleEditor)
	oldest := owner.issue("Oldest", "library:read")
	a.exec(`INSERT INTO plotgres.api_tokens (token_hash, user_id, name, created_at, expires_at)
		SELECT sha256(gen_random_uuid()::text::bytea), $1, 'One of many', now() + interval '1 second', now() + interval '1 day' FROM generate_series(1, 300)`, owner.id)
	if listed := owner.send("GET", "/api/account/tokens", nil).want(200).decode()["tokens"].([]any); len(listed) != 301 || listed[300].(object)["id"] != oldest.id {
		t.Errorf("%d tokens are listed", len(listed))
	}
	a.admin.send("PUT", "/api/users/"+owner.id+"/password", object{"password": "a long enough password"}).want(http.StatusNoContent)
	if left := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.api_tokens"); left != 0 {
		t.Errorf("%d tokens are left", left)
	}
	if n := scan[int](t, a.metadata, "SELECT count(DISTINCT target_id) FROM plotgres.audit_events WHERE action = 'token_revoked'"); n != 301 {
		t.Errorf("%d tokens are in the audit log", n)
	}
	if !scan[bool](t, a.metadata, "SELECT EXISTS (SELECT FROM plotgres.audit_events WHERE action = 'token_revoked' AND target_id = $1)", oldest.id) {
		t.Error("the oldest token is not in the audit log")
	}
}

// A token that waits for as many answers as it may can still see what they are, and end them.
func TestABusyTokenCancelsItsOwn(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	a.work()
	connection := a.connection("max_connections", 20)
	token := a.service("Busy", "editor", []string{"sql:run"}, connection, "sql")
	const most = 10
	done := make(chan answer, most)
	for range most {
		go func() { done <- token.send("POST", "/api/v1/connections/"+connection+"/run", object{"sql": endless}) }()
	}
	// Some of them wait for their place, and all of them are in progress once the next one is refused.
	a.awaitActive(8)
	a.await("the limit", func() bool { return token.send("GET", "/api/v1/connections", nil).status == http.StatusTooManyRequests })
	for ended := 0; ended < most; time.Sleep(200 * time.Millisecond) {
		for _, e := range token.send("GET", "/api/v1/executions", nil).want(200).decode()["executions"].([]any) {
			if got := token.send("POST", "/api/v1/executions/"+e.(object)["id"].(string)+"/cancel", nil); got.status == http.StatusNoContent {
				(<-done).wantError(http.StatusUnprocessableEntity, "query_canceled")
				ended++
			}
		}
	}
	a.awaitActive(0)
}

// A service token cannot run anything on a connection that names people, so it does not change what others run there.
func TestAServiceTokenWritesNoSQLForPeople(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	connection := a.connection("expose_user_identity", true)
	path := "/api/v1/questions/" + a.question(connection, "SELECT 1")
	token := a.service("Service", "editor", allScopes, connection, "sql")
	token.send("PATCH", path, object{"version": 1, "sql": "SELECT 2"}).wantError(http.StatusUnprocessableEntity, "person_required")
	token.send("PATCH", path, object{"version": 1, "name": "Renamed"}).want(http.StatusOK)
	a.sql(connection, "Person").issue("Program", allScopes...).send("PATCH", path, object{"version": 2, "sql": "SELECT 2"}).want(http.StatusOK)
}
