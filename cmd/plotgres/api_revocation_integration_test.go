//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

const endless = "SELECT pg_sleep(60)"

// The two ways in which a session ends by itself. It stays in the table until the next cleanup.
const (
	expire  = "UPDATE plotgres.sessions SET created_at = now() - interval '30 days', expires_at = now() WHERE user_id = $1"
	neglect = "UPDATE plotgres.sessions SET last_seen_at = now() - interval '7 days' WHERE user_id = $1"
)

// again gives a person one more session.
func (p *person) again(token string) *person {
	p.a.t.Helper()
	other := *p
	other.cookie = token
	hash := sha256.Sum256([]byte(token))
	p.a.exec("INSERT INTO plotgres.sessions (token_hash, user_id, expires_at) VALUES ($1, $2, now() + interval '1 day')", hash[:], p.id)
	return &other
}

// What someone runs ends with what they needed to start it, whichever instance they
// or the administrator use.
func TestWhatRunsEndsWithTheAccess(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	b := a.another()
	a.work()
	b.work()
	a.execData("CREATE VIEW endless AS SELECT 1 AS n FROM pg_sleep(60); GRANT SELECT ON endless TO " + a.reader)
	admin := a.admin.at(b)
	const password = "a long enough password"

	type scenery struct {
		person     *person
		connection string
	}
	sql := func(s scenery) (string, any) {
		return "/api/connections/" + s.connection + "/run", object{"sql": endless}
	}
	// PostgreSQL sends rows once it has 8 kB of them. With short ones, the file would begin
	// only when the query is nearly done.
	export := func(s scenery) (string, any) {
		return "/api/questions/" + a.question(s.connection, "SELECT repeat('x', 9000), pg_sleep(0.05) FROM generate_series(1, 1000)") + "/export", object{}
	}
	question := func(s scenery) (string, any) {
		return "/api/questions/" + a.question(s.connection, endless) + "/run", object{}
	}
	card := func(s scenery) (string, any) {
		dashboard := a.dashboard(cardFor(a.question(s.connection, endless)))
		return "/api/dashboards/" + dashboard["id"].(string) + "/cards/" + cardsOf(dashboard)[0]["id"].(string) + "/run", object{}
	}
	built := func(s scenery) (string, any) {
		view := object{"alias": "endless", "schema": "public", "table": "endless"}
		return "/api/connections/" + s.connection + "/builder/run", object{"definition": object{"source": view, "columns": []object{{"aggregate": "count"}}}}
	}
	changePassword := func(p *person) {
		// The test has no password of the person, only one that it can give to someone else.
		donor := a.person("Donor", server.RoleViewer)
		admin.send("PUT", "/api/users/"+donor.id+"/password", object{"password": password}).want(http.StatusNoContent)
		a.exec("UPDATE plotgres.users SET password_hash = (SELECT password_hash FROM plotgres.users WHERE id = $2) WHERE id = $1", p.id, donor.id)
		p.at(b).send("PUT", "/api/account/password", object{"current_password": password, "new_password": password + "!"}).want(http.StatusNoContent)
	}
	// What the provider says is made up. The rest is what its answer leads to.
	signInFromProvider := func(p *person) {
		t.Helper()
		var user auth.Person
		user.Issuer, user.Subject, user.Email, user.MayConnect = "https://login.example", p.id, p.email, true
		srv, err := server.New(server.Options{Logger: slog.New(slog.DiscardHandler), Routes: []server.Route{
			{Method: "POST", Path: "/api/complete", Access: server.Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b.modules.authentication.SignInFrom(w, r, "Example", func(context.Context) (auth.Person, error) { return user, nil })
			})},
		}})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/complete", nil)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cookie", "__Host-plotgres_session="+p.cookie)
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK || len(w.Result().Cookies()) != 1 {
			t.Fatalf("status = %d: %s", w.Code, w.Body)
		}
	}
	grant := func(level access.Level) func(scenery) {
		return func(s scenery) {
			admin.send("PUT", "/api/connections/"+s.connection+"/grants/"+s.person.id, object{"access": level}).want(http.StatusNoContent)
		}
	}
	change := func(changes object) func(scenery) {
		return func(s scenery) { admin.send("PATCH", "/api/users/"+s.person.id, changes).want(http.StatusOK) }
	}

	questionsOf := func(s scenery) string {
		return scan[string](t, a.metadata, "SELECT id::text FROM plotgres.questions WHERE connection_id = $1", s.connection)
	}
	hide := func(s scenery) {
		admin.send("POST", "/api/library/move", moveTo(library.Personal, ref("question", questionsOf(s)))).want(http.StatusNoContent)
	}

	for name, test := range map[string]struct {
		run       func(scenery) (string, any)
		change    func(scenery)
		continues bool
	}{
		"deactivated":                 {sql, change(object{"active": false}), false},
		"deactivated export":          {export, change(object{"active": false}), false},
		"deactivated card":            {card, change(object{"active": false}), false},
		"lower role":                  {sql, change(object{"role": "viewer"}), false},
		"deactivated builder":         {built, change(object{"active": false}), false},
		"lower role in the builder":   {built, change(object{"role": "viewer"}), false},
		"session expired":             {sql, func(s scenery) { a.exec(expire, s.person.id) }, false},
		"session not used":            {export, func(s scenery) { a.exec(neglect, s.person.id) }, false},
		"a role that is still enough": {question, change(object{"role": "viewer"}), true},
		"sessions ended": {question, func(s scenery) {
			admin.send("DELETE", "/api/users/"+s.person.id+"/sessions", nil).want(http.StatusNoContent)
		}, false},
		"password reset": {export, func(s scenery) {
			admin.send("POST", "/api/users/"+s.person.id+"/password-link", object{"has_password": true}).want(http.StatusCreated)
		}, false},
		"password set": {card, func(s scenery) {
			admin.send("PUT", "/api/users/"+s.person.id+"/password", object{"password": password}).want(http.StatusNoContent)
		}, false},
		// The browser that changes it stays signed in, with everything that its tabs do.
		"password changed":           {sql, func(s scenery) { changePassword(s.person) }, true},
		"password changed elsewhere": {sql, func(s scenery) { changePassword(s.person.again("elsewhere " + s.person.id)) }, false},
		"signed out": {sql, func(s scenery) {
			s.person.at(b).send("DELETE", "/api/session", nil).want(http.StatusNoContent)
		}, false},
		"other sessions ended": {sql, func(s scenery) {
			s.person.again("elsewhere "+s.person.id).at(b).send("DELETE", "/api/account/sessions", nil).want(http.StatusNoContent)
		}, false},
		"another session ended": {sql, func(s scenery) {
			s.person.again("elsewhere "+s.person.id).at(b).send("DELETE", "/api/session", nil).want(http.StatusNoContent)
		}, true},
		"signed in again through a provider": {sql, func(s scenery) { signInFromProvider(s.person) }, false},
		"signed in elsewhere through a provider": {sql, func(s scenery) {
			signInFromProvider(s.person.again("elsewhere " + s.person.id))
		}, true},
		"lower grant":                  {sql, grant(access.View), false},
		"a grant that is still enough": {export, grant(access.View), true},
		"no access":                    {export, grant(access.None), false},
		"question private to another":  {question, hide, false},
		"export of a private question": {export, hide, false},
		"question in the archive": {question, func(s scenery) {
			admin.send("POST", "/api/library/archive", object{"items": []object{ref("question", questionsOf(s))}}).want(http.StatusNoContent)
		}, false},
		"export of an archived question": {export, func(s scenery) {
			admin.send("DELETE", "/api/questions/"+questionsOf(s), nil).want(http.StatusNoContent)
		}, false},
		"grant removed": {card, func(s scenery) {
			admin.send("DELETE", "/api/connections/"+s.connection+"/grants/"+s.person.id, nil).want(http.StatusNoContent)
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := scenery{a.person("Person", server.RoleEditor), a.connection()}
			a.grant(s.connection, s.person, access.SQL)
			path, body := test.run(s)
			response := s.person.start(t.Context(), "POST", path, body)
			status := func() string {
				return scan[string](t, a.metadata, "SELECT status FROM plotgres.executions WHERE user_id = $1", s.person.id)
			}
			if response.StatusCode != http.StatusOK {
				t.Fatalf("status = %d: %s", response.StatusCode, readAll(t, response))
			}
			a.awaitActive(1)
			test.change(s)
			if test.continues {
				time.Sleep(2500 * time.Millisecond) // More than two rounds of looking.
				if got := status(); got != "running" {
					t.Errorf("status = %s", got)
				}
				_ = response.Body.Close()
				a.awaitActive(0)
				return
			}
			started := time.Now()
			_, _ = io.Copy(io.Discard, response.Body)
			if took := time.Since(started); took > 10*time.Second {
				t.Errorf("it ended after %s", took)
			}
			a.awaitActive(0)
			a.await("the outcome", func() bool { return status() == "canceled" })
		})
	}

	// Also for an administrator, who needs no grant.
	for _, role := range []server.Role{server.RoleEditor, server.RoleAdministrator} {
		t.Run("connection deleted, "+string(role), func(t *testing.T) {
			s := scenery{a.person("Person", role), a.connection()}
			a.grant(s.connection, s.person, access.SQL)
			path, body := sql(s)
			response := s.person.start(t.Context(), "POST", path, body)
			a.awaitActive(1)
			admin.send("DELETE", "/api/connections/"+s.connection, nil).want(http.StatusNoContent)
			if r := parse(t, readAll(t, response)); r.failure()["code"] != "query_canceled" {
				t.Errorf("the result ends with %v", r.last)
			}
			a.awaitActive(0)
		})
	}

	t.Run("lower default access", func(t *testing.T) {
		s := scenery{a.person("Person", server.RoleEditor), a.connection("default_access", "sql")}
		path, body := sql(s)
		response := s.person.start(t.Context(), "POST", path, body)
		a.awaitActive(1)
		admin.send("PUT", "/api/connections/"+s.connection, with(a.settings, "default_access", "explore")).want(http.StatusOK)
		if r := parse(t, readAll(t, response)); r.failure()["code"] != "query_canceled" {
			t.Errorf("the result ends with %v", r.last)
		}
		a.awaitActive(0)
	})
}

// lateBody is sent only when the server asks for it, which it does once it has
// accepted the session. before runs at that moment.
type lateBody struct {
	content io.Reader
	before  func()
}

func (b *lateBody) Read(p []byte) (int, error) {
	if b.before != nil {
		b.before()
		b.before = nil
	}
	return b.content.Read(p)
}

// sendLate sends a request whose body arrives after change.
func (p *person) sendLate(method, path string, body any, change func()) answer {
	t := p.a.t
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r, err := http.NewRequestWithContext(t.Context(), method, p.a.url+path, &lateBody{bytes.NewReader(encoded), change})
	if err != nil {
		t.Fatal(err)
	}
	r.ContentLength = int64(len(encoded))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "__Host-plotgres_session="+p.cookie)
	r.Header.Set("Expect", "100-continue")
	client := &http.Client{Transport: &http.Transport{ExpectContinueTimeout: time.Minute, DisableKeepAlives: true}}
	response, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return answer{t, response.StatusCode, response.Header, string(content)}
}

// A request that was accepted before the access ended does nothing afterwards, however
// slowly its body arrives.
func TestLateBodiesDoNothing(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	a.createItems()
	question := a.question(connection, "SELECT 1")
	builder := "/api/connections/" + connection + "/builder/"
	built := a.admin.send("POST", "/api/questions", builtOn(connection, countItems)).want(http.StatusCreated).id()
	stored := a.question(connection, "SELECT 1", "name", "Stored")
	a.admin.schedule(stored, daily)
	a.admin.see(stored)
	dashboard := a.dashboard(cardFor(question))
	dashboardID, card := dashboard["id"].(string), cardsOf(dashboard)[0]["id"].(string)
	const state = `SELECT concat_ws(' ', (SELECT count(*) FROM plotgres.executions), (SELECT string_agg(name, ',') FROM plotgres.questions),
		(SELECT string_agg(name, ',') FROM plotgres.dashboards), (SELECT count(*) FROM plotgres.audit_events WHERE action = 'result_exported'),
		(SELECT count(*) FROM plotgres.schedules))`

	requests := map[string]struct {
		method, path string
		body         any
		viewer       bool // whether a viewer may do it too
		data         bool // whether it needs access to the connection
	}{
		"run":              {"POST", "/api/connections/" + connection + "/run", object{"sql": "SELECT 1"}, false, true},
		"export":           {"POST", "/api/connections/" + connection + "/export", object{"sql": "SELECT 1"}, false, true},
		"run a question":   {"POST", "/api/questions/" + question + "/run", object{}, true, true},
		"export it":        {"POST", "/api/questions/" + question + "/export", object{}, true, true},
		"run a card":       {"POST", "/api/dashboards/" + dashboardID + "/cards/" + card + "/run", object{}, true, true},
		"stored result":    {"POST", "/api/questions/" + stored + "/run", object{"stored": true}, true, true},
		"stored export":    {"POST", "/api/questions/" + stored + "/export", object{"stored": true}, true, true},
		"schedule":         {"PUT", "/api/questions/" + question + "/schedule", daily, false, true},
		"alert":            {"POST", "/api/questions/" + question + "/alerts", returnsRows, true, true},
		"try an alert":     {"POST", "/api/questions/" + question + "/alerts/test", object{"condition": object{"kind": "rows"}}, true, true},
		"preview a report": {"POST", "/api/dashboards/" + dashboardID + "/reports/preview", weekly(), true, false},
		"create question":  {"POST", "/api/questions", questionOn(connection, "SELECT 2", "name", "New"), false, true},
		"change question":  {"PUT", "/api/questions/" + question, questionOn(connection, "SELECT 2", "name", "New", "version", 1), false, true},
		"compile":          {"POST", builder + "compile", object{"definition": countItems}, false, true},
		"choices":          {"POST", builder + "choices", object{"definition": countItems}, false, true},
		"keys":             {"POST", builder + "json-keys", object{"schema": "public", "table": "items", "column": "details"}, false, true},
		"run the builder":  {"POST", builder + "run", object{"definition": countItems}, false, true},
		"export from it":   {"POST", builder + "export", object{"definition": countItems}, false, true},
		"run a built one":  {"POST", "/api/questions/" + built + "/run", object{}, true, true},
		"create a built":   {"POST", "/api/questions", builtOn(connection, countItems), false, true},
		"change a built":   {"PUT", "/api/questions/" + built, builtOn(connection, countItems, "name", "New", "version", 1), false, true},
		"create dashboard": {"POST", "/api/dashboards", object{"name": "New", "cards": []object{}}, false, false},
		"change dashboard": {"PUT", "/api/dashboards/" + dashboardID, object{"name": "New", "version": 1, "cards": []object{}}, false, false},
	}
	for name, request := range requests {
		for how, end := range map[string]struct {
			sql    string
			status int
			skip   bool
		}{
			"deactivated": {"UPDATE plotgres.users SET active = false WHERE id = $1", http.StatusUnauthorized, false},
			"signed out":  {"DELETE FROM plotgres.sessions WHERE user_id = $1", http.StatusUnauthorized, false},
			"expired":     {expire, http.StatusUnauthorized, false},
			"not used":    {neglect, http.StatusUnauthorized, false},
			"lower role":  {"UPDATE plotgres.users SET role = 'viewer' WHERE id = $1", http.StatusForbidden, request.viewer},
			"no access":   {"UPDATE plotgres.connection_grants SET access = 'none' WHERE user_id = $1", http.StatusNotFound, !request.data},
		} {
			if end.skip {
				continue
			}
			person := a.person("Person", server.RoleEditor)
			a.grant(connection, person, access.SQL)
			before := scan[string](t, a.metadata, state)
			got := person.sendLate(request.method, request.path, request.body, func() { a.exec(end.sql, person.id) })
			if got.status != end.status {
				t.Errorf("%s, %s: status %d, want %d: %s", name, how, got.status, end.status, got.body)
			}
			if after := scan[string](t, a.metadata, state); after != before {
				t.Errorf("%s, %s: changed %q to %q", name, how, before, after)
			}
		}
	}

	// A test signs in at the data server, with the stored password.
	for _, path := range []string{"/api/connections/test", "/api/connections/" + connection + "/test"} {
		for how, end := range map[string]struct {
			sql    string
			status int
		}{
			"deactivated": {"UPDATE plotgres.users SET active = false WHERE id = $1", http.StatusForbidden},
			"signed out":  {"DELETE FROM plotgres.sessions WHERE user_id = $1", http.StatusUnauthorized},
		} {
			person := a.person("Person", server.RoleAdministrator)
			if got := person.sendLate("POST", path, a.settings, func() { a.exec(end.sql, person.id) }); got.status != end.status {
				t.Errorf("%s, %s: status %d, want %d: %s", path, how, got.status, end.status, got.body)
			}
		}
	}

	// These read the database of a connection for administrators only.
	setup := object{"host": "db.example.com", "port": 5432, "database": "x", "tls_mode": "disable", "remote_role": "x", "server": "x", "local_schema": "x",
		"schemas": []object{{"name": "x"}}}
	for path, body := range map[string]object{"/sql": setup, "/check": {"server": "x"}} {
		path = "/api/connections/" + connection + "/foreign-servers" + path
		a.admin.send("POST", path, body).want(http.StatusOK)
		for sql, status := range map[string]int{
			"UPDATE plotgres.users SET active = false WHERE id = $1":  http.StatusUnauthorized,
			"DELETE FROM plotgres.sessions WHERE user_id = $1":        http.StatusUnauthorized,
			"UPDATE plotgres.users SET role = 'editor' WHERE id = $1": http.StatusForbidden,
		} {
			person := a.person("Person", server.RoleAdministrator)
			a.grant(connection, person, access.SQL)
			if got := person.sendLate("POST", path, body, func() { a.exec(sql, person.id) }); got.status != status {
				t.Errorf("%s, %s: status %d, want %d: %s", path, sql, got.status, status, got.body)
			}
		}
	}

	// A higher role in the meantime does no harm.
	person := a.person("Person", server.RoleEditor)
	person.sendLate("POST", "/api/dashboards", object{"name": "New", "cards": []object{cardFor(question)}}, func() {
		a.exec("UPDATE plotgres.users SET role = 'administrator' WHERE id = $1", person.id)
	}).want(http.StatusCreated)
}

// A deletion has no body, but can wait for someone else's change.
func TestDeletionsAfterTheAccessEnded(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	question, dashboard := a.question(connection, "SELECT 1"), a.dashboard()["id"].(string)
	other := connectLike(t, a.metadata)
	a.admin.schedule(question, daily)
	for _, path := range []string{"/api/questions/" + question, "/api/questions/" + question + "/schedule", "/api/dashboards/" + dashboard} {
		person := a.person("Person", server.RoleEditor)
		a.grant(connection, person, access.SQL)
		tx, err := other.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), "UPDATE plotgres.users SET active = false WHERE id = $1", person.id); err != nil {
			t.Fatal(err)
		}
		done := make(chan answer, 1)
		go func() { done <- person.send("DELETE", path, nil) }()
		a.await("an answer or a wait for the lock", func() bool {
			return len(done) > 0 || scan[bool](t, a.metadata, `SELECT EXISTS (SELECT FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock')`)
		})
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		(<-done).wantError(http.StatusUnauthorized, "sign_in_required")
	}
	if left := scan[int](t, a.metadata, "SELECT (SELECT count(*) FROM plotgres.questions) + (SELECT count(*) FROM plotgres.dashboards) + (SELECT count(*) FROM plotgres.schedules)"); left != 3 {
		t.Errorf("%d of 3 are left", left)
	}
}

// What the builder reads for someone is not a query of theirs in the history, but it ends
// with their access too.
func TestReadingForTheBuilderEndsWithTheAccess(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	a.execData("CREATE VIEW slow AS SELECT '{\"a\": 1}'::jsonb AS details FROM pg_sleep(4); GRANT SELECT ON slow TO " + a.reader)
	other := connectLike(t, a.data)
	for name, request := range map[string]struct {
		method, path string
		body         any
		locks        bool // whether something keeps the schema from being read
	}{
		"keys":    {"POST", "/builder/json-keys", object{"schema": "public", "table": "slow", "column": "details"}, false},
		"compile": {"POST", "/builder/compile", object{"definition": countItems}, true},
		"choices": {"POST", "/builder/choices", object{"definition": countItems}, true},
		"run":     {"POST", "/builder/run", object{"definition": countItems}, true},
		"schema":  {"GET", "/schema", nil, true},
		"refresh": {"POST", "/schema/refresh", object{}, true},
	} {
		for how, end := range map[string]struct {
			sql    string
			status int
		}{
			"signed out": {"DELETE FROM plotgres.sessions WHERE user_id = $1", http.StatusUnauthorized},
			"no access":  {"UPDATE plotgres.connection_grants SET access = 'none' WHERE user_id = $1", http.StatusNotFound},
		} {
			person, connection := a.person("Person", server.RoleEditor), a.connection()
			a.grant(connection, person, access.SQL)
			tx, err := other.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if request.locks {
				if _, err := tx.Exec(t.Context(), "LOCK TABLE pg_catalog.pg_description IN ACCESS EXCLUSIVE MODE"); err != nil {
					t.Fatal(err)
				}
			}
			done := make(chan answer, 1)
			go func() { done <- person.send(request.method, "/api/connections/"+connection+request.path, request.body) }()
			a.awaitActive(1)
			a.exec(end.sql, person.id)
			select {
			case got := <-done:
				if got.status != end.status {
					t.Errorf("%s, %s: status %d, want %d: %s", name, how, got.status, end.status, got.body)
				}
				_ = tx.Rollback(t.Context())
			case <-time.After(10 * time.Second):
				_ = tx.Rollback(t.Context())
				t.Errorf("%s, %s: it went on, and then answered with %d", name, how, (<-done).status)
			}
			a.awaitActive(0)
		}
	}
}

// Who may see what an error says is decided when the query starts, and not when the
// request was accepted.
func TestErrorsAreForTheRoleOfNow(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.createItems()
	connection, refused := a.connection(), a.connection("host", "169.254.169.254")
	failing := a.question(connection, "SELECT 'secret'::integer")
	broken := a.admin.send("POST", "/api/questions", builtOn(connection, object{"source": items, "columns": []object{column("items", "price")}})).
		want(http.StatusCreated).id()
	unreachable := a.question(refused, "SELECT 1")
	a.execData("ALTER TABLE items RENAME COLUMN price TO other")
	a.admin.send("POST", "/api/connections/"+connection+"/schema/refresh", object{}).want(http.StatusOK)

	for name, test := range map[string]struct {
		question string
		role     server.Role
		hidden   string
	}{
		"SQL":        {failing, server.RoleEditor, "secret"},
		"definition": {broken, server.RoleEditor, "price"},
		"address":    {unreachable, server.RoleAdministrator, "link-local"},
	} {
		person := a.person("Person", test.role)
		a.grant(connection, person, access.SQL)
		a.grant(refused, person, access.SQL)
		path := "/api/questions/" + test.question + "/run"
		if got := person.send("POST", path, object{}).body; !strings.Contains(got, test.hidden) {
			t.Fatalf("%s: before, the answer is %s", name, got)
		}
		got := person.sendLate("POST", path, object{}, func() { a.exec("UPDATE plotgres.users SET role = 'viewer' WHERE id = $1", person.id) })
		if strings.Contains(got.body, test.hidden) || !strings.Contains(got.body, `"error"`) {
			t.Errorf("%s: a viewer gets %s", name, got.body)
		}
	}
}

// The settings can change while the body of a test arrives.
func TestLateTestsUseTheNewSettings(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	path := "/api/connections/" + a.connection()
	a.admin.sendLate("POST", path+"/test", object{}, func() {
		a.admin.send("PUT", path, with(a.settings, "database", "does_not_exist")).want(http.StatusOK)
	}).wantError(http.StatusUnprocessableEntity, "data_server_no_database")
}

// A built question whose schema changed reads it again while it runs, which can take long.
func TestReadingTheSchemaAgainEndsWithTheAccess(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.work()
	a.createItems()
	connection, person := a.connection(), a.person("Person", server.RoleEditor)
	a.grant(connection, person, access.SQL)
	path, body := "/api/connections/"+connection+"/builder/run", object{"definition": object{"source": items, "columns": []object{column("items", "price")}}}
	if r := person.runAt(path, body); r.failure() != nil {
		t.Fatal(r.last)
	}
	a.execData("ALTER TABLE items RENAME COLUMN price TO other")
	tx, err := connectLike(t, a.data).Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "LOCK TABLE pg_catalog.pg_description IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	done := make(chan answer, 1)
	go func() { done <- person.send("POST", path, body) }()
	a.awaitActive(1)
	a.exec("DELETE FROM plotgres.sessions WHERE user_id = $1", person.id)
	select {
	case got := <-done:
		if r := parse(t, got.want(http.StatusOK).body); r.failure()["code"] != "query_canceled" {
			t.Errorf("the result ends with %v", r.last)
		}
	case <-time.After(10 * time.Second):
		t.Error("it went on")
	}
	_ = tx.Rollback(t.Context())
	a.awaitActive(0)
}

// executions is what the history has of a person.
func (p *person) executions() string {
	p.a.t.Helper()
	return scan[string](p.a.t, p.a.metadata, "SELECT coalesce(string_agg(status, ',' ORDER BY started_at), '') FROM plotgres.executions WHERE user_id = $1", p.id)
}

// Only what has a place is a running query. Whoever waits for one is not in the history.
func TestWaitingForAPlace(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.work()
	send := func(p *person, path string, body any) <-chan answer {
		done := make(chan answer, 1)
		go func() { done <- p.send("POST", path, body) }()
		return done
	}
	connection := a.connection("max_connections", 1)
	person, other := a.person("Person", server.RoleEditor), a.person("Other", server.RoleEditor)
	a.grant(connection, person, access.SQL)
	a.grant(connection, other, access.SQL)
	question := a.question(connection, "SELECT 'secret'::integer")
	path := "/api/connections/" + connection + "/run"
	elsewhere := person.again("elsewhere " + person.id)

	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	person.start(ctx, "POST", path, object{"sql": endless})
	a.awaitActive(1)
	signedOut, demoted := send(elsewhere, path, object{"sql": "SELECT 1"}), send(person, "/api/questions/"+question+"/run", object{})
	// Longer than anyone waits for the queries of others.
	if r := parse(t, (<-send(other, path, object{"sql": "SELECT 1"})).want(http.StatusOK).body); r.failure()["code"] != "too_many_queries" {
		t.Errorf("someone who waited for others gets %v", r.last)
	}
	time.Sleep(time.Second)
	if len(signedOut)+len(demoted) > 0 {
		t.Fatal("somebody did not wait for their own query")
	}
	if got := person.executions(); got != "running" || other.executions() != "" {
		t.Errorf("the history has %q and %q", got, other.executions())
	}
	hash := sha256.Sum256([]byte(elsewhere.cookie))
	a.exec("DELETE FROM plotgres.sessions WHERE token_hash = $1", hash[:])
	if r := parse(t, (<-signedOut).want(http.StatusOK).body); r.failure()["code"] != "sign_in_required" {
		t.Errorf("someone who was signed out gets %v", r.last)
	}
	a.exec("UPDATE plotgres.connection_grants SET access = 'view' WHERE user_id = $1", person.id)
	// That also ends the query that has the place, because it needs more than that.
	if got := (<-demoted).want(http.StatusOK).body; strings.Contains(got, "secret") || !strings.Contains(got, "sql_error") {
		t.Errorf("someone who may only view gets %s", got)
	}
	a.await("both outcomes", func() bool { return person.executions() == "canceled,failed" })
}

// Two sessions of one person share a query. Each has only its own access.
func TestReadersOfOneQueryEndByThemselves(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.work()
	connection := a.connection("max_connections", 10)
	path := "/api/questions/" + a.question(connection, "SELECT 'row', pg_advisory_xact_lock_shared(4713)::text") + "/run"
	for _, endsFirst := range []bool{true, false} {
		person := a.person("Person", server.RoleViewer)
		a.grant(connection, person, access.View)
		elsewhere := person.again("elsewhere " + person.id)
		a.execData("SELECT pg_advisory_lock(4713)")
		first := person.start(t.Context(), "POST", path, object{})
		a.awaitActive(1)
		second := elsewhere.waiting(t.Context(), path, object{})
		ended := person
		if !endsFirst {
			ended = elsewhere
		}
		hash := sha256.Sum256([]byte(ended.cookie))
		a.exec("DELETE FROM plotgres.sessions WHERE token_hash = $1", hash[:])
		if !endsFirst {
			if got := second(); !strings.Contains(got, "sign_in_required") {
				t.Errorf("the second one gets %s", got)
			}
		} else {
			time.Sleep(2500 * time.Millisecond) // Two rounds of looking.
		}
		a.awaitActive(1) // The other one still waits for it.
		a.execData("SELECT pg_advisory_unlock(4713)")
		got := parse(t, readAll(t, first))
		if endsFirst {
			if len(got.rows) != 0 || got.failure()["code"] != "query_canceled" {
				t.Errorf("the first one gets %v %v", got.rows, got.last)
			}
			got = parse(t, second())
		}
		if got.failure() != nil || len(got.rows) != 1 {
			t.Errorf("the other one gets %v %v", got.rows, got.last)
		}
		if got := person.executions(); got != "succeeded" {
			t.Errorf("history = %s", got)
		}
	}
}

// A session gets a new token when its password changes, and what it asked for goes on.
func TestANewTokenDoesNotEndRequests(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	for _, path := range []string{"/api/connections/" + connection + "/run", "/api/questions"} {
		body := object{"sql": "SELECT 1"}
		status := http.StatusOK
		if path == "/api/questions" {
			body, status = questionOn(connection, "SELECT 1"), http.StatusCreated
		}
		person := a.person("Person", server.RoleEditor)
		a.grant(connection, person, access.SQL)
		person.sendLate("POST", path, body, func() {
			a.exec("UPDATE plotgres.sessions SET token_hash = sha256('new') WHERE user_id = $1", person.id)
		}).want(status)
		a.exec("DELETE FROM plotgres.sessions WHERE user_id = $1", person.id)
	}
}

// Tabs from before an update do not send it.
func TestSettingThatIsNotSentStays(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	for _, name := range []string{"allow_server_programs", "forbid_stored_results"} {
		path := "/api/connections/" + a.connection(name, true)
		old := with(a.settings, "name", "Renamed")
		delete(old, name)
		if got := a.admin.send("PUT", path, old).want(http.StatusOK).decode()[name]; got != true {
			t.Errorf("%s became %v", name, got)
		}
		if got := a.admin.send("PUT", path, with(old, name, false)).want(http.StatusOK).decode()[name]; got != false {
			t.Errorf("%s stayed %v", name, got)
		}
	}
}
