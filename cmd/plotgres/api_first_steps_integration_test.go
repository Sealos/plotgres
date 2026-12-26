//go:build integration

package main

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

func (p *person) openCard(board object, stored bool) result {
	p.a.t.Helper()
	return p.runAt("/api/dashboards/"+board["id"].(string)+"/cards/"+cardsOf(board)[0]["id"].(string)+"/run", object{"stored": stored})
}

func (a *api) dashboardSeen() bool {
	a.t.Helper()
	return a.admin.send("GET", "/api/first-steps", nil).want(http.StatusOK).decode()["seen"].(bool)
}

// notSeen gives what is noted after an answer some time to appear.
func (a *api) notSeen(when string) {
	a.t.Helper()
	time.Sleep(300 * time.Millisecond)
	if a.dashboardSeen() {
		a.t.Fatalf("somebody saw a dashboard: %s", when)
	}
}

// The first steps say what is missing until somebody else sees a dashboard.
func TestFirstStepsSayWhatIsMissing(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	expect := func(when, want string) {
		t.Helper()
		found := a.admin.send("GET", "/api/first-steps", nil).want(http.StatusOK).decode()
		dashboard, _ := found["dashboard"].(object)
		if got := fmt.Sprint(found["seen"], " ", found["others"], " ", dashboard["name"], " ", found["has_access"]); got != want {
			t.Errorf("%s: %s, want %s", when, got, want)
		}
	}
	expect("a new installation", "false false <nil> false")
	shop := a.connection("name", "Shop")
	question := a.question(shop, "SELECT 1")
	a.admin.send("POST", "/api/dashboards", object{"name": "Private", "folder_id": "personal", "cards": []object{cardFor(question)}}).want(http.StatusCreated)
	expect("only a private dashboard", "false false <nil> false")
	board := a.dashboard(cardFor(question))
	name := board["name"].(string)
	expect("nobody else", "false false "+name+" false")
	editor := a.person("Editor", server.RoleEditor)
	expect("a colleague without access", "false true "+name+" false")
	a.exec("UPDATE plotgres.users SET active = false WHERE name = 'Editor'")
	expect("a colleague who left", "false false "+name+" false")
	a.exec("UPDATE plotgres.users SET active = true WHERE name = 'Editor'")
	a.grant(shop, editor, access.View)
	expect("a colleague with access", "false true "+name+" true")
	a.admin.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
	expect("its question is in the archive", "false true <nil> false")
	if a.admin.listed("dashboard", board["id"].(string))["has_questions"] != false {
		t.Error("the list says that a dashboard shows a question of the archive")
	}
	a.exec("UPDATE plotgres.instance_settings SET dashboard_seen_at = now()")
	expect("a colleague saw one", "true true <nil> false")
}

// Only a person who opens a dashboard of somebody else in a team folder, and gets a result, ends the first steps.
func TestFirstViewOfADashboard(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	a.allowLinks()
	a.admin.send("PUT", "/api/api-settings", object{"enabled": true}).want(http.StatusOK)
	shop := a.connection("name", "Shop")
	editor, second := a.sql(shop, "Editor"), a.second()
	question, broken := a.question(shop, "SELECT 1"), a.question(shop, "SELECT 1 / 0")
	board, failing, empty := a.dashboard(cardFor(question)), a.dashboard(cardFor(broken)), a.dashboard(cardFor(a.question(shop, "SELECT 1 WHERE false")))
	private := a.admin.send("POST", "/api/dashboards", object{"name": "Private", "folder_id": "personal", "cards": []object{cardFor(question)}}).want(http.StatusCreated).decode()

	a.admin.openCard(board, false)
	a.notSeen("its owner looked")
	editor.see(question)
	a.notSeen("an editor ran only the question")
	// Another administrator than the owner, for whom only the look is in the way.
	looking := second.lookAs(editor)
	if r := looking.openCard(board, false); rowsOf(r) != "1" {
		t.Fatalf("the look has %v", r.last)
	}
	looking.send("DELETE", "/api/look", nil).want(http.StatusNoContent)
	a.notSeen("an administrator looked as somebody else")
	second.openCard(private, false)
	a.notSeen("the dashboard is private")
	link, _ := a.admin.share(board["id"].(string), object{"card_id": cardsOf(board)[0]["id"]})
	link.only().want(http.StatusOK)
	a.notSeen("a visitor with a public link looked")
	editor.issue("CI", "library:read").send("POST", "/api/v1/dashboards/"+board["id"].(string)+"/cards/"+cardsOf(board)[0]["id"].(string)+"/run", object{}).want(http.StatusOK)
	a.notSeen("a program ran the card with the token of a colleague")
	if r := editor.openCard(failing, false); r.failure() == nil {
		t.Fatal("the query did not fail")
	}
	a.notSeen("the query failed")
	editor.openCard(empty, false)
	a.notSeen("the result has no rows")

	editor.openCard(board, false)
	a.await("the first view", a.dashboardSeen)
	first := scan[time.Time](t, a.metadata, "SELECT dashboard_seen_at FROM plotgres.instance_settings")
	second.openCard(board, false)
	a.another().admin.send("GET", "/api/first-steps", nil).want(http.StatusOK)
	time.Sleep(300 * time.Millisecond)
	if again := scan[time.Time](t, a.metadata, "SELECT dashboard_seen_at FROM plotgres.instance_settings"); !again.Equal(first) {
		t.Error("the time changed")
	}
}

// A stored result leaves nothing in the history, and is a result all the same.
func TestFirstViewOfAStoredResult(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	shop := a.connection("name", "Shop")
	question := a.question(shop, "SELECT 1")
	board := a.dashboard(cardFor(question))
	viewer := a.person("Viewer", server.RoleViewer)
	a.grant(shop, viewer, access.View)
	a.admin.schedule(question, daily)
	a.admin.see(question)
	a.notSeen("the result was stored")
	if r := viewer.openCard(board, true); r.source["stored"] == nil {
		t.Fatal("the result was not a stored one")
	}
	a.await("the first view", a.dashboardSeen)
}
