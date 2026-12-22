//go:build integration

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

const endless = "SELECT pg_sleep(60)"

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
	admin := a.admin.at(b)
	const password = "a long enough password"

	type scenery struct {
		person     *person
		connection string
	}
	sql := func(s scenery) (string, any) {
		return "/api/connections/" + s.connection + "/run", object{"sql": endless}
	}
	export := func(s scenery) (string, any) {
		return "/api/questions/" + a.question(s.connection, "SELECT pg_sleep(0.05) FROM generate_series(1, 1000)") + "/export", object{}
	}
	question := func(s scenery) (string, any) {
		return "/api/questions/" + a.question(s.connection, endless) + "/run", object{}
	}
	card := func(s scenery) (string, any) {
		dashboard := a.dashboard(cardFor(a.question(s.connection, endless)))
		return "/api/dashboards/" + dashboard["id"].(string) + "/cards/" + cardsOf(dashboard)[0]["id"].(string) + "/run", object{}
	}
	grant := func(level access.Level) func(scenery) {
		return func(s scenery) {
			admin.send("PUT", "/api/connections/"+s.connection+"/grants/"+s.person.id, object{"access": level}).want(http.StatusNoContent)
		}
	}
	change := func(changes object) func(scenery) {
		return func(s scenery) { admin.send("PATCH", "/api/users/"+s.person.id, changes).want(http.StatusOK) }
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
		"password changed": {sql, func(s scenery) {
			// Without ending the session that runs the query.
			donor := a.person("Donor", server.RoleViewer)
			admin.send("PUT", "/api/users/"+donor.id+"/password", object{"password": password}).want(http.StatusNoContent)
			a.exec("UPDATE plotgres.users SET password_hash = (SELECT password_hash FROM plotgres.users WHERE id = $2) WHERE id = $1", s.person.id, donor.id)
			s.person.at(b).send("PUT", "/api/account/password", object{"current_password": password, "new_password": password + "!"}).want(http.StatusNoContent)
		}, false},
		"signed out": {sql, func(s scenery) {
			s.person.at(b).send("DELETE", "/api/session", nil).want(http.StatusNoContent)
		}, false},
		"other sessions ended": {sql, func(s scenery) {
			s.person.again("elsewhere "+s.person.id).at(b).send("DELETE", "/api/account/sessions", nil).want(http.StatusNoContent)
		}, false},
		"another session ended": {sql, func(s scenery) {
			s.person.again("elsewhere "+s.person.id).at(b).send("DELETE", "/api/session", nil).want(http.StatusNoContent)
		}, true},
		"lower grant":                  {sql, grant(access.View), false},
		"a grant that is still enough": {export, grant(access.View), true},
		"no access":                    {export, grant(access.None), false},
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
	question := a.question(connection, "SELECT 1")
	dashboard := a.dashboard(cardFor(question))
	dashboardID, card := dashboard["id"].(string), cardsOf(dashboard)[0]["id"].(string)
	const state = `SELECT concat_ws(' ', (SELECT count(*) FROM plotgres.executions), (SELECT string_agg(name, ',') FROM plotgres.questions),
		(SELECT string_agg(name, ',') FROM plotgres.dashboards), (SELECT count(*) FROM plotgres.audit_events WHERE action = 'result_exported'))`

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
		"create question":  {"POST", "/api/questions", questionOn(connection, "SELECT 2", "name", "New"), false, true},
		"change question":  {"PUT", "/api/questions/" + question, questionOn(connection, "SELECT 2", "name", "New", "version", 1), false, true},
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
	for _, path := range []string{"/api/questions/" + question, "/api/dashboards/" + dashboard} {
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
	if left := scan[int](t, a.metadata, "SELECT (SELECT count(*) FROM plotgres.questions) + (SELECT count(*) FROM plotgres.dashboards)"); left != 2 {
		t.Errorf("%d of 2 are left", left)
	}
}
