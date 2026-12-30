//go:build integration

package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testdb"
	"github.com/Sealos/plotgres/internal/testslack"
	"github.com/Sealos/plotgres/internal/testsmtp"
	"github.com/Sealos/plotgres/internal/testssh"
)

// lateRequest is a request that changes something, sent by someone who may do it until it
// is on its way.
type lateRequest struct {
	// not is why there is none for this route.
	not string
	// make creates what the request is about, for the person who sends it.
	make func(l *lateScene, who *person) request
	// private is whether it is about a question or a dashboard of someone else, who can make that private.
	private bool
	// needs is the level on the connection that it needs, if policies does not say so.
	needs access.Level
	// role is that of the sender, if it is not the lowest one that may use the route.
	role server.Role
	// more are losses, besides those that follow from the rest.
	more []loss
	// password is whether it checks a password first, which nobody has who is not active.
	password bool
	// tool is for a tool of the MCP server, whose refusals are answers with the status 200.
	tool bool
	// change is for a route that works only with another configuration.
	change func(*config.Config)
}

type lateScene struct {
	*api
	connection string // of everyone who sends a request
	other      *person
	second     *pgx.Conn // to the metadata
	mail       *testsmtp.Server
	slack      *testslack.Server
	model      *testslack.Server
}

// ask is a request that needs only what exists already.
func ask(path string, body any) func(*lateScene, *person) request {
	return func(l *lateScene, _ *person) request {
		return request{strings.NewReplacer("{connection}", l.connection, "{user}", l.other.id).Replace(path), body}
	}
}

// onLateList is a request about a private list of the person.
func onLateList(path string, body any) func(*lateScene, *person) request {
	return func(l *lateScene, who *person) request {
		return request{"/api/lists/" + who.paste(l.connection, newName(), "1", "private", true) + path, body}
	}
}

// onQuestion is a request about a question of an administrator, which has a schedule.
func onQuestion(path string, body any) func(*lateScene, *person) request {
	return func(l *lateScene, _ *person) request {
		id := l.question(l.connection, "SELECT 1")
		l.admin.schedule(id, daily)
		return request{"/api/questions/" + id + path, body}
	}
}

// oneChoice is a list that needs no query.
var oneChoice = object{"from": "values", "values": []object{{"value": "x"}}}

// onStored is about the stored result of a question.
func onStored(path string) func(*lateScene, *person) request {
	return func(l *lateScene, who *person) request {
		r := onQuestion(path, object{"stored": true})(l, who)
		l.admin.see(strings.Split(r.path, "/")[3])
		return r
	}
}

func (l *lateScene) built() string {
	l.t.Helper()
	return l.admin.send("POST", "/api/questions", builtOn(l.connection, countItems)).want(http.StatusCreated).id()
}

// running returns the identifier of a query of someone.
func (l *lateScene) running(who *person) string {
	l.t.Helper()
	return scan[string](l.t, l.metadata, `INSERT INTO plotgres.executions (id, user_id, connection_id, kind, sql, status)
		VALUES (gen_random_uuid(), $1, $2, 'sql', 'SELECT 1', 'running') RETURNING id::text`, who.id, l.connection)
}

func onDashboard(path string, body any) func(*lateScene, *person) request {
	return func(l *lateScene, _ *person) request {
		board := l.dashboard(cardFor(l.question(l.connection, "SELECT 1")))
		return request{"/api/dashboards/" + strings.Replace(board["id"].(string)+path, "{card}", cardsOf(board)[0]["id"].(string), 1), body}
	}
}

// filtered makes a dashboard whose only card has a filter, and returns both identifiers.
func (l *lateScene) filtered() (board, filter string) {
	question := l.question(l.connection, "SELECT {{a}} AS a", "parameters", textParameters("a"))
	made := l.admin.send("POST", "/api/dashboards", object{"name": "Filtered", "filters": []object{{"name": "a", "label": "", "type": "text"}},
		"cards": []object{with(cardFor(question), "mappings", []object{{"parameter": "a", "filter": "a"}})}}).want(http.StatusCreated).decode()
	return made["id"].(string), made["filters"].([]any)[0].(object)["id"].(string)
}

// onAlert is about an alert of the person, on a question of an administrator.
func onAlert(path string, body any) func(*lateScene, *person) request {
	return func(l *lateScene, who *person) request {
		return request{"/api/alerts/" + who.alert(l.question(l.connection, "SELECT 1"), returnsRows) + path, body}
	}
}

func onReport(path string, body any) func(*lateScene, *person) request {
	return func(l *lateScene, who *person) request {
		return request{"/api/reports/" + who.report(l.dashboard(cardFor(l.question(l.connection, "SELECT 1")))["id"], weekly()) + path, body}
	}
}

func onSchedule(path string, body func(*lateScene) any) func(*lateScene, *person) request {
	return func(l *lateScene, _ *person) request {
		id := scan[string](l.t, l.metadata, `INSERT INTO plotgres.schedules (kind, owner_id, frequency, interval_minutes, next_run_at, due_at, paused_at)
			VALUES ('test', $1, 'interval', 60, now(), now(), $2::timestamptz) RETURNING id::text`, l.admin.id, map[bool]any{true: "2026-01-01"}[path == "/resume"])
		return request{"/api/schedules/" + id + path, body(l)}
	}
}

func onFolder(body any) func(*lateScene, *person) request {
	return func(l *lateScene, _ *person) request {
		return request{"/api/folders/" + l.admin.folder(rand.Text(), nil), body}
	}
}

// onItem is about a question of an administrator, as one of several items.
func onItem(path string, body object) func(*lateScene, *person) request {
	return func(l *lateScene, _ *person) request {
		return request{path, with(body, "items", []object{ref("question", l.question(l.connection, "SELECT 1"))})}
	}
}

func onUser(path string, body any) func(*lateScene, *person) request {
	return func(l *lateScene, _ *person) request {
		return request{"/api/users/" + l.person("Bo", server.RoleViewer).id + path, body}
	}
}

// onlyProviders turns passwords off. People are invited only then.
func onlyProviders(c *config.Config) {
	c.SignIn = config.SignIn{PasswordsOff: true, Providers: []config.OpenIDProvider{{ID: config.OpenID, Name: "Company", Issuer: "https://id.test", AllowedDomains: []string{"example.com"}}}}
}

func (a *api) identity(p *person) string {
	return scan[string](a.t, a.metadata, "INSERT INTO plotgres.user_identities (user_id, issuer, subject) VALUES ($1::uuid, 'https://id.test', $1::text) RETURNING id::text", p.id)
}

// withSlack sends a request after Slack was connected.
func withSlack(method string, body any) func(*lateScene, *person) request {
	return func(l *lateScene, _ *person) request {
		l.admin.send("PUT", "/api/slack", viaToken()).want(http.StatusOK)
		return request{"/api/slack" + method, body}
	}
}

// onWebhook is a request about a webhook.
func onWebhook(body any) func(*lateScene, *person) request {
	return func(l *lateScene, _ *person) request {
		id, _ := l.hook("Stock " + rand.Text())
		return request{"/api/webhooks/" + id, body}
	}
}

const (
	demote   = "UPDATE plotgres.users SET role = 'viewer' WHERE id = $1"
	noGrant  = "UPDATE plotgres.connection_grants SET access = 'none' WHERE user_id = $1"
	lowGrant = "UPDATE plotgres.connection_grants SET access = 'view' WHERE user_id = $1"
)

// noCards is for what sends a dashboard to others. Whoever may see none of its cards has nothing to send.
var noCards = []loss{
	{name: "no access to the cards", sql: noGrant, statuses: []int{http.StatusUnprocessableEntity}},
	{name: "no group for the cards", sql: leaveGroups, statuses: []int{http.StatusUnprocessableEntity}, throughGroup: true},
}

// newToken makes a token without a password, because the person has none.
func newToken(path string, body object) func(*lateScene, *person) request {
	return func(l *lateScene, who *person) request {
		l.exec("UPDATE plotgres.users SET password_hash = NULL, last_sign_in_at = now() WHERE id = $1", who.id)
		return request{path, with(body, "name", "Program", "scopes", []string{"library:read"}, "expires_in_days", 1)}
	}
}

// onTool uses a tool about a question of an administrator, or about the connection.
func onTool(name string, arguments object) func(*lateScene, *person) request {
	return func(l *lateScene, _ *person) request {
		if arguments["sql"] != nil {
			return request{"/api/mcp", call(name, with(arguments, "connection_id", l.connection))}
		}
		return request{"/api/mcp", call(name, with(arguments, "id", l.question(l.connection, "SELECT 1")))}
	}
}

const latePassword = "a long enough password"

// beginFactor gives a person a password, and returns what stores their second factor.
func (l *lateScene) beginFactor(who *person) (secret string, setup object) {
	l.t.Helper()
	l.admin.send("PUT", "/api/users/"+who.id+"/password", object{"password": latePassword}).want(http.StatusNoContent)
	*who = *who.again(rand.Text()) // That ended the first session.
	begun := who.send("POST", "/api/account/second-factor", object{"password": latePassword}).want(http.StatusOK).decode()
	secret = begun["secret"].(string)
	return secret, object{"ticket": begun["ticket"], "code": appCode(l.t, secret, 0)}
}

// appCode is what an authenticator app shows some periods from now.
func appCode(t *testing.T, secret string, later int64) string {
	t.Helper()
	key, err := base32.StdEncoding.DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha1.New, key)
	_ = binary.Write(mac, binary.BigEndian, time.Now().Unix()/30+later)
	sum := mac.Sum(nil)
	start := sum[len(sum)-1] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[start:])&0x7fffffff)%1_000_000)
}

const nobodySignedIn = "Nobody is signed in there, so there is no access to lose."

// lateRequests has every route that changes something. If one does different things, there is another request
// with a colon after the route. Whoever loses the access to a question or a dashboard can still stop, pause and
// delete their own alerts, reports and links, so these lose only the session and the role.
var lateRequests = map[string]lateRequest{
	"POST /api/setup":                         {not: nobodySignedIn},
	"POST /api/session":                       {not: nobodySignedIn},
	"POST /api/password-link/check":           {not: nobodySignedIn},
	"POST /api/password-link":                 {not: nobodySignedIn},
	"POST /api/password-reset":                {not: nobodySignedIn},
	"POST /api/second-factor":                 {not: nobodySignedIn},
	"POST /api/account/second-factor":         {not: "It stores nothing. The session is checked when somebody uses the ticket that it answers with."},
	"POST /api/sign-in/{provider}":            {not: nobodySignedIn},
	"POST /api/sign-in/saml":                  {not: nobodySignedIn},
	"POST /api/sign-in/saml/acs":              {not: nobodySignedIn},
	"POST /api/sign-in/{provider}/complete":   {not: "Who adds a provider to an account is checked: see TestAnEndedSessionAddsNoProvider in the package openid. Others are not signed in."},
	"POST /api/sign-in/saml/complete":         {not: "As for the other providers. The package auth checks the session for both."},
	"POST /api/account/identities/{provider}": {not: "It changes nothing. It answers with an address, and the session is checked when the person comes back from there."},
	"POST /api/account/identities/saml":       {not: "The same."},
	"POST /api/oauth/token":                   {not: "The code or the refresh token takes the place of the session: see TestApplicationsLoseWhatTheirPersonLoses."},
	"POST /api/oauth/check":                   {not: "It changes nothing, and says only what the application says about itself."},
	"DELETE /api/session":                     {not: "It ends the session itself. If that has ended already, there is nothing left to do."},
	"POST /api/public/cards/{key}/run":        {not: "A link takes the place of the session: see TestVisitorsStopWithTheLink."},
	"POST /api/public/filters/{name}/choices": {not: "The same: see TestVisitorsSeeListsOnlyIfTheMakerAllowsIt."},

	"POST /api/look":     {make: func(l *lateScene, _ *person) request { return request{"/api/look", object{"user_id": l.other.id}} }},
	"DELETE /api/look":   {not: "It ends what lets somebody see more than before. Whoever lost their role has no look any more."},
	"PATCH /api/account": {make: ask("/api/account", object{"name": "Changed"})},
	"PUT /api/account/password": {password: true, make: func(l *lateScene, who *person) request {
		const password = "a long enough password"
		l.admin.send("PUT", "/api/users/"+who.id+"/password", object{"password": password}).want(http.StatusNoContent)
		*who = *who.again(rand.Text()) // That ended the first session.
		return request{"/api/account/password", object{"current_password": password, "new_password": "another long password"}}
	}},
	"PUT /api/account/second-factor": {password: true, make: func(l *lateScene, who *person) request {
		_, setup := l.beginFactor(who)
		return request{"/api/account/second-factor", setup}
	}},
	"DELETE /api/account/second-factor": {password: true, make: func(l *lateScene, who *person) request {
		secret, setup := l.beginFactor(who)
		who.send("PUT", "/api/account/second-factor", setup).want(http.StatusOK)
		// That of the next period, because each works once.
		return request{"/api/account/second-factor", object{"password": latePassword, "code": appCode(l.t, secret, 1)}}
	}},
	"PUT /api/sign-in/settings": {make: func(l *lateScene, _ *person) request {
		l.exec("UPDATE plotgres.instance_settings SET second_factor_required = true")
		return request{"/api/sign-in/settings", object{"second_factor_required": false}}
	}},
	"DELETE /api/users/{id}/second-factor": {make: func(l *lateScene, _ *person) request {
		bo := l.person("Bo", server.RoleViewer)
		l.exec("INSERT INTO plotgres.second_factors (user_id, secret, last_period) VALUES ($1, 'x', 0)", bo.id)
		return request{"/api/users/" + bo.id + "/second-factor", nil}
	}},
	"DELETE /api/account/sessions": {make: func(_ *lateScene, who *person) request {
		who.again(rand.Text())
		return request{"/api/account/sessions", nil}
	}},
	"DELETE /api/account/sessions/{id}": {make: func(l *lateScene, who *person) request {
		who.again(rand.Text())
		return request{"/api/account/sessions/" + scan[string](l.t, l.metadata,
			"SELECT id::text FROM plotgres.sessions WHERE user_id = $1 ORDER BY token_hash <> sha256($2::text::bytea) DESC LIMIT 1", who.id, who.cookie), nil}
	}},
	"DELETE /api/account/identities/{id}": {make: func(l *lateScene, who *person) request {
		return request{"/api/account/identities/" + l.identity(who), nil}
	}},

	"POST /api/users": {make: func(*lateScene, *person) request {
		return request{"/api/users", object{"email": strings.ToLower(rand.Text()) + "@example.com", "name": "New", "role": "viewer"}}
	}},
	"PATCH /api/users/{id}":              {make: onUser("", object{"role": "editor"})},
	"PUT /api/users/{id}/password":       {make: onUser("/password", object{"password": "a long enough password"})},
	"POST /api/users/{id}/password-link": {make: onUser("/password-link", object{"has_password": true})},
	"POST /api/users/{id}/invitation":    {make: onUser("/invitation", nil), change: onlyProviders},
	"DELETE /api/users/{id}/sessions":    {make: onUser("/sessions", nil)},
	"DELETE /api/users/{id}/identities/{identity_id}": {make: func(l *lateScene, _ *person) request {
		bo := l.person("Bo", server.RoleViewer)
		return request{"/api/users/" + bo.id + "/identities/" + l.identity(bo), nil}
	}},

	"POST /api/connections":                {make: func(l *lateScene, _ *person) request { return request{"/api/connections", l.settings} }},
	"POST /api/connections/test":           {make: func(l *lateScene, _ *person) request { return request{"/api/connections/test", l.settings} }},
	"POST /api/connections/identity-setup": {make: ask("/api/connections/identity-setup", object{})},
	"POST /api/connections/ssh-host-key": {make: func(l *lateScene, _ *person) request {
		return request{"/api/connections/ssh-host-key", object{"host": "127.0.0.1", "port": int(testssh.New(l.t).Port)}}
	}},
	"PUT /api/connections/{id}": {make: func(l *lateScene, _ *person) request {
		return request{"/api/connections/" + l.api.connection(), with(l.settings, "name", "Changed")}
	}},
	"DELETE /api/connections/{id}":            {make: func(l *lateScene, _ *person) request { return request{"/api/connections/" + l.api.connection(), nil} }},
	"POST /api/connections/{id}/rights":       {make: ask("/api/connections/{connection}/rights", nil)},
	"PUT /api/connections/{id}/rights/hidden": {make: ask("/api/connections/{connection}/rights/hidden", object{"kinds": []string{"other"}})},
	"POST /api/connections/{id}/test":         {make: ask("/api/connections/{connection}/test", object{})},
	"PUT /api/connections/{id}/grants/{user_id}": {make: func(l *lateScene, _ *person) request {
		return request{"/api/connections/" + l.connection + "/grants/" + l.person("Bo", server.RoleViewer).id, object{"access": "view"}}
	}},
	"DELETE /api/connections/{id}/grants/{user_id}": {make: func(l *lateScene, _ *person) request {
		bo := l.person("Bo", server.RoleViewer)
		l.grant(l.connection, bo, access.View)
		return request{"/api/connections/" + l.connection + "/grants/" + bo.id, nil}
	}},
	"POST /api/connections/{id}/run":            {make: ask("/api/connections/{connection}/run", object{"sql": "SELECT 1"})},
	"POST /api/connections/{id}/preview":        {make: ask("/api/connections/{connection}/preview", object{"schema": "public", "table": "items"})},
	"POST /api/connections/{id}/export":         {make: ask("/api/connections/{connection}/export", object{"sql": "SELECT 1"})},
	"POST /api/connections/{id}/schema/refresh": {make: ask("/api/connections/{connection}/schema/refresh", nil)},
	"POST /api/connections/{id}/foreign-servers/sql": {make: ask("/api/connections/{connection}/foreign-servers/sql", object{
		"host": "db.example.com", "port": 5432, "database": "x", "tls_mode": "disable", "server": "x", "local_schema": "x", "schemas": []object{{"name": "x"}},
	})},
	"POST /api/connections/{id}/foreign-servers/check": {make: ask("/api/connections/{connection}/foreign-servers/check", object{"server": "x"})},
	"POST /api/imports/preview": {make: func(l *lateScene, _ *person) request {
		return request{"/api/imports/preview", newOther(l.t, "redash-26").body(nil)}
	}},
	"POST /api/imports": {make: func(l *lateScene, _ *person) request {
		o := newOther(l.t, "redash-26")
		body := o.body(nil)
		body["plan"] = o.preview(l.admin, nil)["plan"]
		return request{"/api/imports", body}
	}},
	"POST /api/connections/{id}/builder/compile":   {make: ask("/api/connections/{connection}/builder/compile", object{"definition": countItems})},
	"POST /api/connections/{id}/builder/steps":     {make: ask("/api/connections/{connection}/builder/steps", object{"definition": countItems})},
	"POST /api/connections/{id}/builder/choices":   {make: ask("/api/connections/{connection}/builder/choices", object{"definition": countItems})},
	"POST /api/connections/{id}/builder/run":       {make: ask("/api/connections/{connection}/builder/run", object{"definition": countItems})},
	"POST /api/connections/{id}/builder/export":    {make: ask("/api/connections/{connection}/builder/export", object{"definition": countItems})},
	"POST /api/connections/{id}/sql-help":          {make: withHelp("")},
	"POST /api/connections/{id}/sql-help/preview":  {make: withHelp("/preview")},
	"POST /api/connections/{id}/column-values":     {make: ask("/api/connections/{connection}/column-values", object{"schema": "public", "table": "items", "column": "name"})},
	"POST /api/connections/{id}/builder/json-keys": {make: ask("/api/connections/{connection}/builder/json-keys", object{"schema": "public", "table": "items", "column": "details"})},

	"POST /api/lists": {make: func(l *lateScene, _ *person) request {
		return request{"/api/lists", listOf(l.connection, newName(), "1")}
	}},
	"POST /api/lists/read":       {not: "It answers with what somebody sent, and neither reads nor stores anything."},
	"PUT /api/lists/{id}":        {make: onLateList("", object{"version": 1, "text": "2"})},
	"DELETE /api/lists/{id}":     {make: onLateList("", nil)},
	"POST /api/lists/{id}/share": {make: onLateList("/share", nil)},

	"POST /api/questions": {make: func(l *lateScene, _ *person) request {
		return request{"/api/questions", questionOn(l.connection, "SELECT 2", "name", "New")}
	}},
	"PUT /api/questions/{id}": {private: true, make: func(l *lateScene, _ *person) request {
		return request{"/api/questions/" + l.question(l.connection, "SELECT 1"), questionOn(l.connection, "SELECT 2", "version", 1)}
	}},
	"DELETE /api/questions/{id}":                       {private: true, make: onQuestion("", nil)},
	"POST /api/questions/{id}/run":                     {private: true, make: onQuestion("/run", object{})},
	"POST /api/questions/{id}/export":                  {private: true, make: onQuestion("/export", object{})},
	"POST /api/questions/{id}/run: a stored result":    {private: true, make: onStored("/run")},
	"POST /api/questions/{id}/export: a stored result": {private: true, make: onStored("/export")},
	"POST /api/questions: a built one": {make: func(l *lateScene, _ *person) request {
		return request{"/api/questions", builtOn(l.connection, countItems)}
	}},
	"PUT /api/questions/{id}: a built one": {private: true, make: func(l *lateScene, _ *person) request {
		return request{"/api/questions/" + l.built(), builtOn(l.connection, countItems, "name", "New", "version", 1)}
	}},
	"POST /api/questions/{id}/run: a built one": {private: true, make: func(l *lateScene, _ *person) request {
		return request{"/api/questions/" + l.built() + "/run", object{}}
	}},
	"POST /api/questions/{id}/versions/{version}/restore": {private: true, make: func(l *lateScene, _ *person) request {
		return restored(questionOn)(l.api, scene{connection: l.connection, question: l.question(l.connection, "SELECT 1")})
	}},
	"PUT /api/questions/{id}/schedule":     {private: true, make: onQuestion("/schedule", weekly()["schedule"])},
	"DELETE /api/questions/{id}/schedule":  {private: true, make: onQuestion("/schedule", nil)},
	"POST /api/questions/{id}/alerts":      {private: true, make: onQuestion("/alerts", returnsRows)},
	"POST /api/questions/{id}/alerts/test": {private: true, make: onQuestion("/alerts/test", object{"condition": object{"kind": "rows"}})},

	"POST /api/questions/{id}/parameters/{name}/choices": {private: true, needs: access.View, make: func(l *lateScene, _ *person) request {
		return request{listPath(l.question(l.connection, "SELECT {{x}}::text", "parameters", []object{parameter("x", "text", "choices", oneChoice)}), "x"), object{}}
	}},
	"POST /api/dashboards/{id}/filters/{filter_id}/choices": {private: true, needs: access.View, make: func(l *lateScene, _ *person) request {
		question := l.question(l.connection, "SELECT {{x}}::text", "parameters", []object{parameter("x", "text")})
		board := l.admin.send("POST", "/api/dashboards", object{"name": "Listed", "cards": []object{with(cardFor(question), "mappings", feeds("x", "x"))},
			"filters": []object{with(filter("x", "text"), "choices", oneChoice)}}).want(http.StatusCreated).decode()
		return request{"/api/dashboards/" + board["id"].(string) + "/filters/" + filtersOf(board)[0]["id"].(string) + "/choices", object{}}
	}},
	"POST /api/choices": {needs: access.Explore, make: func(l *lateScene, _ *person) request {
		list := object{"from": "column", "schema": "public", "table": "items", "value_column": "id", "connection_id": l.connection}
		return request{"/api/choices", object{"parameter": "x", "parameters": []object{parameter("x", "integer", "choices", list)}}}
	}},

	"POST /api/dashboards": {private: true, make: func(l *lateScene, _ *person) request {
		return request{"/api/dashboards", object{"name": "New", "cards": []object{cardFor(l.question(l.connection, "SELECT 1"))}}}
	}},
	"PUT /api/dashboards/{id}": {private: true, make: func(l *lateScene, _ *person) request {
		return request{"/api/dashboards/" + l.dashboard()["id"].(string), object{"name": "New", "version": 1, "cards": []object{cardFor(l.question(l.connection, "SELECT 1"))}}}
	}},
	"POST /api/dashboards/{id}/versions/{version}/restore": {private: true, make: func(l *lateScene, _ *person) request {
		path := "/api/dashboards/" + l.dashboard()["id"].(string)
		l.admin.send("PUT", path, object{"name": "New", "version": 1, "cards": []object{}}).want(http.StatusOK)
		return request{path + "/versions/1/restore", object{"version": 2}}
	}},
	"POST /api/dashboards/{id}/copy":                {private: true, make: onDashboard("/copy", object{"name": "New", "folder_id": library.Personal})},
	"DELETE /api/dashboards/{id}":                   {private: true, make: onDashboard("", nil)},
	"POST /api/dashboards/{id}/cards/{card_id}/run": {private: true, make: onDashboard("/cards/{card}/run", object{})},
	"POST /api/dashboards/{id}/share-links":         {private: true, more: noCards, make: onDashboard("/share-links", object{})},
	"POST /api/dashboards/{id}/reports":             {private: true, more: noCards, make: onDashboard("/reports", weekly())},
	"POST /api/dashboards/{id}/reports/test":        {private: true, more: noCards, make: onDashboard("/reports/test", weekly())},
	"POST /api/dashboards/{id}/reports/preview":     {private: true, more: noCards, make: onDashboard("/reports/preview", weekly())},

	"PUT /api/alerts/{id}":          {private: true, needs: access.View, make: onAlert("", with(returnsRows, "name", "Changed"))},
	"DELETE /api/alerts/{id}":       {make: onAlert("", nil)},
	"POST /api/alerts/{id}/mute":    {make: onAlert("/mute", object{"until": time.Now().Add(time.Hour)})},
	"POST /api/alerts/{id}/pause":   {make: onAlert("/pause", nil)},
	"POST /api/alerts/{id}/resume":  {make: onAlert("/resume", nil)},
	"PUT /api/reports/{id}":         {private: true, more: noCards, make: onReport("", weekly("name", "Changed"))},
	"DELETE /api/reports/{id}":      {make: onReport("", nil)},
	"POST /api/reports/{id}/pause":  {make: onReport("/pause", nil)},
	"POST /api/reports/{id}/resume": {make: onReport("/resume", nil)},

	"POST /api/events": {make: func(*lateScene, *person) request {
		return request{"/api/events", object{"name": rand.Text(), "day": "2026-03-12"}}
	}},
	"PUT /api/events/{id}": {make: func(l *lateScene, _ *person) request {
		return request{"/api/events/" + l.admin.event("Release", library.Top), object{"name": rand.Text(), "day": "2026-03-13"}}
	}},
	"DELETE /api/events/{id}": {make: func(l *lateScene, _ *person) request {
		return request{"/api/events/" + l.admin.event("Release", library.Top), nil}
	}},
	"POST /api/incoming-events":          {not: "Nobody is signed in there. TestLateEventsAreNotTaken is about it."},
	"POST /api/incoming-events/{secret}": {not: "Nobody is signed in there. TestLateEventsAreNotTaken is about it."},
	"POST /api/event-addresses": {make: func(*lateScene, *person) request {
		return request{"/api/event-addresses", object{"name": rand.Text()}}
	}},
	"POST /api/event-addresses/{id}/secret": {make: func(_ *lateScene, who *person) request {
		id, _ := who.eventAddress(rand.Text(), library.Top)
		return request{"/api/event-addresses/" + id + "/secret", object{}}
	}},
	"DELETE /api/event-addresses/{id}": {make: func(_ *lateScene, who *person) request {
		id, _ := who.eventAddress(rand.Text(), library.Top)
		return request{"/api/event-addresses/" + id, nil}
	}},
	"POST /api/event-questions": {private: true, needs: access.View, make: func(l *lateScene, _ *person) request {
		return request{"/api/event-questions", object{"question_id": l.question(l.connection, releases), "time_column": "day", "name_column": "name"}}
	}},
	"PUT /api/event-questions/{id}": {private: true, needs: access.View, make: func(l *lateScene, _ *person) request {
		id := l.question(l.connection, releases)
		return request{"/api/event-questions/" + l.admin.eventQuestion(id, library.Top), object{"question_id": id, "time_column": "name", "name_column": "name"}}
	}},
	"DELETE /api/event-questions/{id}": {private: true, needs: access.View, make: func(l *lateScene, _ *person) request {
		return request{"/api/event-questions/" + l.admin.eventQuestion(l.question(l.connection, releases), library.Top), nil}
	}},
	"POST /api/event-questions/{id}/run": {private: true, needs: access.View, make: func(l *lateScene, _ *person) request {
		return request{"/api/event-questions/" + l.admin.eventQuestion(l.question(l.connection, releases), library.Top) + "/run", object{}}
	}},

	"POST /api/folders":         {make: func(*lateScene, *person) request { return request{"/api/folders", object{"name": rand.Text()}} }},
	"PATCH /api/folders/{id}":   {make: func(l *lateScene, who *person) request { return onFolder(object{"name": rand.Text()})(l, who) }},
	"DELETE /api/folders/{id}":  {make: onFolder(nil)},
	"POST /api/library/move":    {private: true, make: onItem("/api/library/move", object{"folder_id": library.Top})},
	"POST /api/library/archive": {private: true, make: onItem("/api/library/archive", object{})},
	"POST /api/library/restore": {private: true, needs: access.SQL, make: func(l *lateScene, _ *person) request {
		id := l.question(l.connection, "SELECT 1")
		l.admin.send("DELETE", "/api/questions/"+id, nil).want(http.StatusNoContent)
		return request{"/api/library/restore", these(ref("question", id))}
	}},
	"POST /api/library/delete": {needs: access.SQL, make: func(l *lateScene, who *person) request {
		id := who.questionIn("", l.connection)
		who.send("DELETE", "/api/questions/"+id, nil).want(http.StatusNoContent)
		return request{"/api/library/delete", these(ref("question", id))}
	}},
	"POST /api/library/transfer": {needs: access.SQL, make: func(l *lateScene, who *person) request {
		return request{"/api/library/transfer", with(these(ref("question", who.questionIn("", l.connection))), "owner_id", l.other.id)}
	}},
	"POST /api/library/move/preview": {private: true, make: onItem("/api/library/move/preview", object{})},
	"POST /api/library/transfer/preview": {needs: access.SQL, make: func(l *lateScene, who *person) request {
		return request{"/api/library/transfer/preview", these(ref("question", who.questionIn("", l.connection)))}
	}},
	"POST /api/library/favourite": {private: true, make: func(l *lateScene, _ *person) request {
		return request{"/api/library/favourite", with(ref("question", l.question(l.connection, "SELECT 1")), "favourite", true)}
	}},
	"POST /api/tags/rename": {make: func(l *lateScene, _ *person) request {
		tag := strings.ToLower(rand.Text())
		l.question(l.connection, "SELECT 1", "tags", []string{tag})
		return request{"/api/tags/rename", object{"from": tag, "to": tag + " new"}}
	}},

	"POST /api/schedules/{id}/pause":  {make: onSchedule("/pause", func(*lateScene) any { return nil })},
	"POST /api/schedules/{id}/resume": {make: onSchedule("/resume", func(*lateScene) any { return nil })},
	"PUT /api/schedules/{id}/owner":   {make: onSchedule("/owner", func(l *lateScene) any { return object{"owner_id": l.other.id} })},
	"POST /api/executions/{id}/cancel": {make: func(l *lateScene, who *person) request {
		return request{"/api/executions/" + l.running(who) + "/cancel", nil}
	}},
	"POST /api/executions/{id}/cancel: of someone else": {role: server.RoleAdministrator, more: []loss{{name: "lower role", sql: demote, statuses: []int{http.StatusNotFound}}},
		make: func(l *lateScene, _ *person) request {
			return request{"/api/executions/" + l.running(l.other) + "/cancel", nil}
		}},
	"DELETE /api/share-links/{id}": {make: func(l *lateScene, who *person) request {
		_, id := who.share(l.dashboard(cardFor(l.question(l.connection, "SELECT 1")))["id"].(string), object{})
		return request{"/api/share-links/" + id, nil}
	}},
	"POST /api/groups": {change: withGroups, make: ask("/api/groups", object{"provider": "oidc", "group": "New", "role": "viewer"})},
	"PUT /api/groups/{id}": {change: withGroups, make: func(l *lateScene, _ *person) request {
		return request{l.inGroup(l.connection, l.person("Bo", server.RoleEditor), access.View), object{"role": "viewer", "access": []object{}}}
	}},
	"DELETE /api/groups/{id}": {change: withGroups, make: func(l *lateScene, _ *person) request {
		return request{l.inGroup(l.connection, l.person("Bo", server.RoleEditor), access.View), nil}
	}},
	"POST /api/people-groups": {make: func(*lateScene, *person) request {
		return request{"/api/people-groups", object{"name": rand.Text()}}
	}},
	"PATCH /api/people-groups/{id}": {make: func(l *lateScene, _ *person) request {
		return request{l.inPeopleGroup(l.connection, l.person("Bo", server.RoleEditor), access.View), object{"name": rand.Text()}}
	}},
	"DELETE /api/people-groups/{id}": {make: func(l *lateScene, _ *person) request {
		return request{l.inPeopleGroup(l.connection, l.person("Bo", server.RoleEditor), access.View), nil}
	}},
	"POST /api/people-groups/{id}/members": {make: func(l *lateScene, _ *person) request {
		group := l.inPeopleGroup(l.connection, l.person("Bo", server.RoleEditor), access.View)
		return request{group + "/members", object{"user_ids": []string{l.other.id}}}
	}},
	"DELETE /api/people-groups/{id}/members/{user_id}": {make: func(l *lateScene, _ *person) request {
		member := l.person("Bo", server.RoleEditor)
		return request{l.inPeopleGroup(l.connection, member, access.View) + "/members/" + member.id, nil}
	}},
	"PUT /api/people-groups/{id}/connections/{connection_id}": {make: func(l *lateScene, _ *person) request {
		group := l.inPeopleGroup(l.connection, l.person("Bo", server.RoleEditor), access.View)
		return request{group + "/connections/" + l.connection, object{"access": "sql"}}
	}},
	"DELETE /api/people-groups/{id}/connections/{connection_id}": {make: func(l *lateScene, _ *person) request {
		group := l.inPeopleGroup(l.connection, l.person("Bo", server.RoleEditor), access.View)
		return request{group + "/connections/" + l.connection, nil}
	}},
	"PUT /api/group-settings": {change: withGroups, make: func(l *lateScene, _ *person) request {
		l.exec("UPDATE plotgres.instance_settings SET group_session_hours = NULL")
		return request{"/api/group-settings", object{"session_hours": 700}}
	}},
	"PUT /api/dashboards/{id}/embed": {private: true, more: noCards, change: embeddingOn, make: func(l *lateScene, _ *person) request {
		board, filter := l.filtered()
		return request{"/api/dashboards/" + board + "/embed", object{"signed": []string{filter}}}
	}},
	"DELETE /api/dashboards/{id}/embed": {private: true, change: embeddingOn, make: func(l *lateScene, who *person) request {
		board, filter := l.filtered()
		who.send("PUT", "/api/dashboards/"+board+"/embed", object{"signed": []string{filter}}).want(http.StatusOK)
		return request{"/api/dashboards/" + board + "/embed", nil}
	}},
	"PUT /api/embedding": {make: func(l *lateScene, _ *person) request {
		l.admin.send("PUT", "/api/embedding", object{"enabled": false}).want(http.StatusOK)
		return request{"/api/embedding", object{"enabled": true}}
	}},
	"POST /api/embedding/keys": {make: func(l *lateScene, who *person) request {
		l.exec("UPDATE plotgres.users SET password_hash = NULL WHERE id = $1", who.id) // Otherwise it needs the password.
		return request{"/api/embedding/keys", object{"name": "New"}}
	}},
	"DELETE /api/embedding/keys/{id}": {make: func(l *lateScene, _ *person) request {
		return request{"/api/embedding/keys/" + l.site("Portal").id, nil}
	}},
	"POST /api/embed/cards/{key}/run":        {not: "It has no session: see TestWhatStopsAnEmbed."},
	"POST /api/embed/filters/{name}/choices": {not: "It has no session: see TestWhatStopsAnEmbed."},
	"PUT /api/sharing": {make: func(l *lateScene, _ *person) request {
		l.admin.send("PUT", "/api/sharing", object{"embed_origins": []string{}}).want(http.StatusOK)
		return request{"/api/sharing", object{"embed_origins": []string{"https://example.com"}}}
	}},
	"PUT /api/slack":            {make: withSlack("", viaToken("default_channel", "#other"))},
	"DELETE /api/slack":         {make: withSlack("", nil)},
	"POST /api/slack/test":      {make: withSlack("/test", object{})},
	"PUT /api/sql-help":         {make: withModel("", aModel("model", "another"))},
	"DELETE /api/sql-help":      {make: withModel("", nil)},
	"POST /api/sql-help/test":   {make: withModel("/test", object{})},
	"POST /api/webhooks":        {make: func(*lateScene, *person) request { return request{"/api/webhooks", hook("Late " + rand.Text())} }},
	"PUT /api/webhooks/{id}":    {make: onWebhook(object{"new_signing_secret": true})},
	"DELETE /api/webhooks/{id}": {make: onWebhook(nil)},
	"POST /api/webhooks/test": {make: func(l *lateScene, _ *person) request {
		name := "Tried " + rand.Text()
		l.hook(name)
		return request{"/api/webhooks/test", object{"channel": "webhook", "name": name}}
	}},
	"POST /api/email/test": {make: ask("/api/email/test", nil)},

	"POST /api/account/themes":       {make: ask("/api/account/themes", themeDocument("Late"))},
	"PUT /api/account/themes/chosen": {make: ask("/api/account/themes/chosen", object{"ready": "fjord"})},
	"PUT /api/account/themes/{id}": {make: func(_ *lateScene, who *person) request {
		return request{"/api/account/themes/" + who.theme("Early"), themeDocument("Late")}
	}},
	"DELETE /api/account/themes/{id}": {make: func(_ *lateScene, who *person) request {
		return request{"/api/account/themes/" + who.theme("Early"), nil}
	}},
	"POST /api/account/tokens": {make: newToken("/api/account/tokens", object{})},
	"POST /api/oauth/agree": {change: applicationsPossible, make: func(l *lateScene, who *person) request {
		app := l.application()
		l.exec("INSERT INTO plotgres.application_hosts (host, position) VALUES ($1, 1)", app.host)
		r := newToken("/api/oauth/agree", nil)(l, who)
		return request{r.path, app.agreement("library:read")}
	}},
	"DELETE /api/account/tokens/{id}": {make: func(_ *lateScene, who *person) request {
		return request{"/api/account/tokens/" + who.issue("Program", "library:read").id, nil}
	}},
	"POST /api/tokens": {make: newToken("/api/tokens", object{"role": "viewer"})},
	"DELETE /api/tokens/{id}": {make: func(l *lateScene, _ *person) request {
		return request{"/api/tokens/" + l.person("Bo", server.RoleViewer).issue("Program", "library:read").id, nil}
	}},
	"PUT /api/api-settings": {make: func(l *lateScene, _ *person) request {
		l.exec("UPDATE plotgres.instance_settings SET api_token_max_days = 90")
		return request{"/api/api-settings", object{"max_days": 80}}
	}},

	// These are sent with a token of the person.
	"POST /api/v1/connections/{id}/run": {make: ask("/api/v1/connections/{connection}/run", object{"sql": "SELECT 1"})},
	"POST /api/v1/questions": {needs: access.SQL, make: func(l *lateScene, _ *person) request {
		return request{"/api/v1/questions", object{"connection_id": l.connection, "name": "New", "folder_id": library.Top, "sql": "SELECT 1"}}
	}},
	"PATCH /api/v1/questions/{id}": {private: true, make: func(l *lateScene, _ *person) request {
		return request{"/api/v1/questions/" + l.question(l.connection, "SELECT 1"), object{"version": 1, "name": "New", "sql": "SELECT 2"}}
	}},
	"POST /api/v1/questions/{id}/run": {private: true, make: func(l *lateScene, _ *person) request {
		return request{"/api/v1/questions/" + l.question(l.connection, "SELECT 1") + "/run", object{}}
	}},
	"POST /api/v1/questions/{id}/run: a stored result": {private: true, make: func(l *lateScene, who *person) request {
		stored := onStored("/run")(l, who)
		return request{strings.Replace(stored.path, "/api/", "/api/v1/", 1), stored.body}
	}},
	"PATCH /api/v1/dashboards/{id}": {private: true, make: func(l *lateScene, _ *person) request {
		return request{"/api/v1/dashboards/" + l.dashboard()["id"].(string), object{"version": 1, "name": "New"}}
	}},
	"POST /api/v1/dashboards/{id}/cards/{card_id}/run": {private: true, make: func(l *lateScene, who *person) request {
		card := onDashboard("/cards/{card}/run", object{})(l, who)
		return request{strings.Replace(card.path, "/api/", "/api/v1/", 1), card.body}
	}},
	"POST /api/v1/executions/{id}/cancel": {make: func(l *lateScene, who *person) request {
		return request{"/api/v1/executions/" + scan[string](l.t, l.metadata, `INSERT INTO plotgres.executions (id, user_id, connection_id, kind, sql, status, token_id, token_name)
			SELECT gen_random_uuid(), $1, $2, 'sql', 'SELECT 1', 'running', id, name FROM plotgres.api_tokens WHERE user_id = $1 RETURNING id::text`, who.id, l.connection) + "/cancel", nil}
	}},
	"POST /api/mcp": {tool: true, private: true, needs: access.View, make: onTool("run_question", object{})},
	"PUT /api/v1/questions/{id}/schedule": {private: true, make: func(l *lateScene, _ *person) request {
		return request{"/api/v1/questions/" + l.question(l.connection, "SELECT 1") + "/schedule", daily}
	}},
	"POST /api/v1/questions/{id}/alerts": {private: true, make: func(l *lateScene, _ *person) request {
		return request{"/api/v1/questions/" + l.question(l.connection, "SELECT 1") + "/alerts", quietAlert}
	}},
	"POST /api/v1/dashboards": {private: true, needs: access.View, make: func(l *lateScene, _ *person) request {
		return request{"/api/v1/dashboards", object{"name": "New", "folder_id": library.Top, "cards": []object{{"question_id": l.question(l.connection, "SELECT 1")}}}}
	}},
	"PATCH /api/v1/dashboards/{id}: its cards": {private: true, needs: access.View, make: func(l *lateScene, _ *person) request {
		return request{"/api/v1/dashboards/" + l.dashboard()["id"].(string), object{"version": 1, "add_cards": []object{{"question_id": l.question(l.connection, "SELECT 1")}}}}
	}},
	"POST /api/v1/folders":      {make: func(*lateScene, *person) request { return request{"/api/v1/folders", object{"name": rand.Text()}} }},
	"POST /api/v1/library/move": {private: true, make: onItem("/api/v1/library/move", object{"folder_id": library.Top})},
	"POST /api/files/export":    {not: "It changes nothing, and reads everything in one transaction after it checked the person again."},
	"POST /api/files/apply": {make: func(l *lateScene, _ *person) request {
		files := []object{{"path": "plotgres.yaml", "content": "kind: plotgres\nformat: 1\nsource: files\n"}, {"path": "a.yaml", "content": "kind: folder\nid: a\nname: " + rand.Text() + "\n"}}
		plan := l.person("Looks", server.RoleEditor).issue("Looks", "files:write").send("POST", "/api/files/apply", object{"files": files}).want(http.StatusOK).decode()["plan"]
		return request{"/api/files/apply", object{"files": files, "plan": plan}}
	}},
	"POST /api/mcp: a new question":         {tool: true, needs: access.SQL, more: []loss{{name: "lower role", sql: demote, statuses: []int{http.StatusForbidden}}}, make: onTool("create_question", object{"name": "New", "folder_id": "personal", "sql": "SELECT 1"})},
	"POST /api/mcp: a change of a question": {tool: true, private: true, needs: access.SQL, more: []loss{{name: "lower role", sql: demote, statuses: []int{http.StatusForbidden}}}, make: onTool("change_question", object{"version": 1, "name": "New"})},
	"POST /api/mcp: a new dashboard": {tool: true, private: true, needs: access.View, make: func(l *lateScene, _ *person) request {
		return request{"/api/mcp", call("create_dashboard", object{"name": "New", "folder_id": library.Top, "cards": []object{{"question_id": l.question(l.connection, "SELECT 1")}}})}
	}},
	"POST /api/mcp: any SQL": {tool: true, needs: access.SQL, make: onTool("run_sql", object{"sql": "SELECT 1"})},
}

// loss is a way to lose what a request needs. $1 is the person.
type loss struct {
	name, sql string
	statuses  []int
	// throughGroup is whether the access comes from a group at a provider in place of a grant, and
	// throughPeopleGroup the same for one that was made in Plotgres.
	throughGroup, throughPeopleGroup bool
	// remove is there in place of sql if an administrator takes it away with a request, which writes to the tables written.
	remove  func(l *lateScene, who *person) request
	written []string
}

// takenOut is the real removal from a group that was made in Plotgres.
var takenOut = loss{name: "taken out of the group", statuses: []int{http.StatusNotFound}, throughPeopleGroup: true,
	remove: func(l *lateScene, who *person) request {
		group := scan[string](l.t, l.metadata, "SELECT group_id::text FROM plotgres.people_group_members WHERE user_id = $1", who.id)
		return request{"/api/people-groups/" + group + "/members/" + who.id, nil}
	}, written: []string{"people_group_members", "audit_events", "audit_event_changes"}}

// losesToken is what ends a token, in the place of a session.
var losesToken = []loss{
	{name: "revoked", sql: "DELETE FROM plotgres.api_tokens WHERE user_id = $1", statuses: []int{http.StatusUnauthorized}},
	{name: "expired", sql: "UPDATE plotgres.api_tokens SET created_at = now() - interval '2 days', expires_at = now() WHERE user_id = $1", statuses: []int{http.StatusUnauthorized}},
	{name: "paused", sql: pause, statuses: []int{http.StatusUnauthorized}},
	{name: "paused with a group", sql: pauseWithGroups, statuses: []int{http.StatusUnauthorized}, throughGroup: true},
}

// policyOf also says whether the route is for tokens.
func policyOf(name string) (p policy, isForTokens bool) {
	if p, found := tokenPolicies[routeOf(name)]; found {
		return p.policy, true
	}
	return policies[routeOf(name)], false
}

// losses returns those that matter for a request.
func (request lateRequest) losses(p policy, isForTokens bool) []loss {
	const refused, hidden = http.StatusForbidden, http.StatusNotFound
	deactivated := []int{http.StatusUnauthorized}
	if p.role == server.Administrator || request.password {
		deactivated = append(deactivated, refused) // Some check the role, or the password, before the session.
	}
	level := p.level
	if request.needs != "" {
		level = request.needs
	}
	all := []loss{{name: "deactivated", sql: "UPDATE plotgres.users SET active = false WHERE id = $1", statuses: deactivated}}
	if isForTokens {
		all = append(all, losesToken...)
	} else {
		all = append(all,
			loss{name: "signed out", sql: "DELETE FROM plotgres.sessions WHERE user_id = $1", statuses: []int{http.StatusUnauthorized}},
			loss{name: "expired", sql: expire, statuses: []int{http.StatusUnauthorized}},
			loss{name: "not used", sql: neglect, statuses: []int{http.StatusUnauthorized}})
	}
	if p.role == server.Administrator {
		all = append(all, loss{name: "looks as somebody else", sql: beginLook, statuses: []int{http.StatusConflict}})
	}
	if p.role != server.SignedIn {
		all = append(all, loss{name: "lower role", sql: demote, statuses: []int{refused}})
	}
	if level != "" {
		all = append(all, loss{name: "no access", sql: noGrant, statuses: []int{hidden}}, loss{name: "no group", sql: leaveGroups, statuses: []int{hidden}, throughGroup: true}, takenOut)
	}
	if level != "" && level != access.View {
		all = append(all, loss{name: "lower level", sql: lowGrant, statuses: []int{refused}})
	}
	if request.private {
		all = append(all, loss{name: "private to others", sql: `
			WITH questions AS (UPDATE plotgres.questions SET folder_id = NULL, owner_id = created_by WHERE created_by <> $1)
			UPDATE plotgres.dashboards SET folder_id = NULL, owner_id = created_by WHERE created_by <> $1`, statuses: []int{hidden}})
	}
	return append(all, request.more...)
}

// routeOf returns the route of a request, without what comes after the colon.
func routeOf(name string) string {
	route, _, _ := strings.Cut(name, ": ")
	return route
}

// Whoever loses what a request needs while it is on its way changes nothing any more. Every route
// that changes something is here, or says why not.
func TestLateRequestsDoNothing(t *testing.T) {
	t.Parallel()
	known := map[string]bool{}
	routes := newAPI(t).modules.routes()
	for _, route := range routes {
		name := route.Method + " " + route.Path
		if route.Method == http.MethodGet {
			continue // Those change nothing.
		}
		known[name] = true
		if described, ok := lateRequests[name]; !ok {
			t.Errorf("%s is not in the table of this test", name)
		} else if (described.not == "") == (described.make == nil) {
			t.Errorf("%s needs either a request or a reason", name)
		}
	}
	groups := make([][]string, 6)
	for i, name := range slices.Sorted(maps.Keys(lateRequests)) {
		if !known[routeOf(name)] {
			t.Errorf("%s does not exist, or changes nothing", name)
		} else if lateRequests[name].make != nil {
			groups[i%len(groups)] = append(groups[i%len(groups)], name)
		}
	}
	for i, names := range groups {
		t.Run(fmt.Sprintf("part %d", i+1), func(t *testing.T) {
			t.Parallel()
			usual := newLateScene(t, nil)
			for _, name := range names {
				l := usual
				if change := lateRequests[name].change; change != nil {
					l = newLateScene(t, change)
				}
				l.try(name)
			}
		})
	}
}

func newLateScene(t *testing.T, change func(*config.Config)) *lateScene {
	t.Helper()
	mail, slack := (&testsmtp.Server{}).Start(t), (&testslack.Server{Hosts: []string{"slack.com", "hooks.slack.com", "hooks.example.com"}}).Start(t)
	changes := []func(*config.Config){withMail(mail), func(c *config.Config) { c.SchedulesPerUser = 1000 }}
	if change != nil {
		changes = append(changes, change)
	}
	l := &lateScene{api: newAPI(t, changes...), mail: mail, slack: slack}
	l.useSlack(slack)
	l.model = l.useModel()
	l.useWebhooks(slack)
	l.createItems()
	l.allowLinks()
	l.exec("UPDATE plotgres.instance_settings SET api_tokens_enabled = true, mcp_enabled = true")
	l.connection = l.api.connection()
	l.other = l.sql(l.connection, "Other")
	l.second = connectLike(t, l.metadata)
	// Otherwise a request of the administrator notes once a minute that the session is used, which is a change.
	l.exec("UPDATE plotgres.sessions SET last_seen_at = now() + interval '1 day' WHERE user_id = $1", l.admin.id)
	return l
}

// messages is how many were sent, by email, to Slack and to a language model.
func (l *lateScene) messages() int {
	return len(l.mail.Messages()) + len(l.slack.Requests()) + len(l.model.Requests())
}

// sender returns someone who may send a request.
func (l *lateScene) sender(late lateRequest, p policy, isForTokens bool, end loss) *person {
	l.t.Helper()
	if isForTokens || end.throughGroup || end.throughPeopleGroup {
		who := l.person("Person", server.RoleEditor)
		switch {
		case end.throughGroup:
			l.inGroup(l.connection, who, access.SQL)
		case end.throughPeopleGroup:
			l.inPeopleGroup(l.connection, who, access.SQL)
		default:
			l.grant(l.connection, who, access.SQL)
		}
		if !isForTokens {
			return who
		}
		token := who.issue("Program", append([]string{"files:write"}, allScopes...)...)
		// Otherwise the first request notes the use of the token, which is a change.
		l.exec("UPDATE plotgres.api_tokens SET last_used_at = now() + interval '1 day' WHERE id = $1", token.id)
		token.id = who.id
		return token
	}
	if p.role == server.Administrator || late.role == server.RoleAdministrator {
		return l.person("Person", server.RoleAdministrator)
	}
	return l.sql(l.connection, "Person")
}

func (l *lateScene) try(name string) {
	l.t.Helper()
	late := lateRequests[name]
	p, isForTokens := policyOf(name)
	method, _, _ := strings.Cut(name, " ")
	messages := l.messages()
	check := func(how string, end loss, got answer, before string, except ...string) {
		l.t.Helper()
		if late.tool && got.status == http.StatusOK && strings.Contains(got.body, `"isError":true`) {
			got.status = end.statuses[0]
		}
		if !slices.Contains(end.statuses, got.status) {
			l.t.Errorf("%s, %s %s: status %d, want %d: %s", name, end.name, how, got.status, end.statuses, got.body)
		}
		if after := l.everything(l.metadata, except...); after != before {
			left := strings.Split(before, " ")
			l.t.Errorf("%s, %s %s: it changed %v", name, end.name, how, slices.DeleteFunc(strings.Split(after, " "), func(table string) bool { return slices.Contains(left, table) }))
		}
		if l.messages() != messages {
			l.t.Errorf("%s, %s %s: it sent a message", name, end.name, how)
		}
	}
	for i, end := range late.losses(p, isForTokens) {
		who := l.sender(late, p, isForTokens, end)
		r := late.make(l, who)
		if r.body != nil {
			// The body arrives after the end.
			before := ""
			got := who.sendLate(method, r.path, r.body, func() {
				if end.remove != nil {
					l.admin.send("DELETE", end.remove(l, who).path, nil).want(http.StatusNoContent)
				} else {
					l.exec(end.sql, who.id)
				}
				before = l.everything(l.metadata)
			})
			if before == "" {
				l.t.Errorf("%s: it answered %d without reading the body: %s", name, got.status, got.body)
				return
			}
			check("before the body", end, got, before)
			if i > 0 {
				continue
			}
			who = l.sender(late, p, isForTokens, end)
			r = late.make(l, who)
		}
		// The end is not visible yet when the request arrives, so the request has to wait for it.
		if end.remove != nil {
			got, before := l.duringRemoval(end, who, method, r)
			check("while it is taken away", end, got, before, end.written...)
			continue
		}
		got, before := l.during(end.sql, who, method, r)
		check("in a transaction", end, got, before)
	}
	// Otherwise the refusals say nothing.
	who := l.sender(late, p, isForTokens, loss{})
	r := late.make(l, who)
	if got := who.send(method, r.path, r.body); got.status >= 300 || strings.Contains(got.body, `"error":{`) || strings.Contains(got.body, `"isError":true`) {
		l.t.Errorf("%s: nobody lost anything, and it answers %d: %s", name, got.status, got.body)
	}
}

// during sends a request while a transaction that takes something away from its sender is open.
// It also returns what everything is after that transaction.
func (l *lateScene) during(end string, who *person, method string, r request) (got answer, before string) {
	l.t.Helper()
	tx, err := l.second.Begin(l.t.Context())
	if err != nil {
		l.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	// Whoever takes something away locks the person first.
	for _, sql := range []string{"SELECT FROM plotgres.users WHERE id = $1 FOR UPDATE", end} {
		if _, err := tx.Exec(l.t.Context(), sql, who.id); err != nil {
			l.t.Fatalf("%s: %v", sql, err)
		}
	}
	before = l.everything(tx.Conn())
	done := make(chan answer, 1)
	go func() { done <- who.send(method, r.path, r.body) }()
	l.await("an answer or a wait for the lock", func() bool {
		return len(done) > 0 || scan[bool](l.t, l.metadata, `SELECT EXISTS (SELECT FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`)
	})
	if err := tx.Commit(l.t.Context()); err != nil {
		l.t.Fatal(err)
	}
	return <-done, before
}

// duringRemoval is during for a removal with a request. That has done all but note it in the audit log, which waits here.
// The hash is without what the removal writes, and the events of the sender are counted instead.
func (l *lateScene) duringRemoval(end loss, who *person, method string, r request) (got answer, before string) {
	l.t.Helper()
	events := func() int {
		return scan[int](l.t, l.metadata, "SELECT count(*) FROM plotgres.audit_events WHERE actor_id = $1", who.id)
	}
	path, noted := end.remove(l, who).path, events()
	before = l.everything(l.metadata, end.written...)
	tx, err := l.second.Begin(l.t.Context())
	if err != nil {
		l.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(l.t.Context(), "LOCK TABLE plotgres.audit_events IN SHARE MODE"); err != nil {
		l.t.Fatal(err)
	}
	waiting := func(count int) bool {
		return scan[int](l.t, l.metadata, "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") >= count
	}
	removed, done := make(chan answer, 1), make(chan answer, 1)
	go func() { removed <- l.admin.send("DELETE", path, nil) }()
	l.await("the removal to wait", func() bool { return len(removed) > 0 || waiting(1) })
	go func() { done <- who.send(method, r.path, r.body) }()
	l.await("an answer or a wait for the removal", func() bool { return len(done) > 0 || waiting(2) })
	if err := tx.Commit(l.t.Context()); err != nil {
		l.t.Fatal(err)
	}
	(<-removed).want(http.StatusNoContent)
	got = <-done
	if after := events(); after != noted {
		l.t.Errorf("%s %s: %d events of the sender", method, r.path, after-noted)
	}
	return got, before
}

// everything has a hash of all rows of each table that Plotgres has, except for some.
func (a *api) everything(conn *pgx.Conn, except ...string) string {
	a.t.Helper()
	rows, _ := conn.Query(a.t.Context(), "SELECT tablename FROM pg_tables WHERE schemaname = $1 ORDER BY 1", testdb.Schema())
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(tables) == 0 {
		a.t.Fatalf("%d tables: %v", len(tables), err)
	}
	tables = slices.DeleteFunc(tables, func(table string) bool { return slices.Contains(except, table) })
	hashes := make([]string, len(tables))
	for i, table := range tables {
		hashes[i] = "(SELECT '" + table + ":' || md5(coalesce(string_agg(i::text, ',' ORDER BY i::text), '')) FROM plotgres." + table + " i)"
	}
	// There are more tables than a function can have arguments.
	return scan[string](a.t, conn, "SELECT "+strings.Join(hashes, " || ' ' || "))
}

// A higher role in the meantime does no harm.
func TestALateRequestWithAHigherRole(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	question := a.question(a.connection(), "SELECT 1")
	person := a.person("Person", server.RoleEditor)
	person.sendLate("POST", "/api/dashboards", object{"name": "New", "cards": []object{cardFor(question)}}, func() {
		a.exec("UPDATE plotgres.users SET role = 'administrator' WHERE id = $1", person.id)
	}).want(http.StatusCreated)
}
