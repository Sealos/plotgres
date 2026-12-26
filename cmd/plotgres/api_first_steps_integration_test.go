//go:build integration

package main

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

// The first steps end when somebody else saw a dashboard with a result, and say until then what is missing.
func TestFirstStepsEndWithAColleague(t *testing.T) {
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
	runCard := func(p *person, board object) {
		t.Helper()
		p.send("POST", "/api/dashboards/"+board["id"].(string)+"/cards/"+cardsOf(board)[0]["id"].(string)+"/run", object{}).want(http.StatusOK)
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
	a.grant(shop, editor, access.SQL)
	expect("a colleague with access", "false true "+name+" true")

	// None of this is a colleague who looks at a dashboard.
	runCard(a.admin, board)
	editor.run(shop, "SELECT 1")
	looking := a.admin.lookAs(editor)
	runCard(looking, board)
	looking.send("DELETE", "/api/look", nil).want(http.StatusNoContent)
	expect("only the administrator looked", "false true "+name+" true")

	editor = a.person("Second", server.RoleViewer)
	a.grant(shop, editor, access.View)
	runCard(editor, board)
	expect("a colleague looked", "true true <nil> false")
	for _, change := range []string{
		"scheduled = true", "scheduled = false, for_list = true", "for_list = false, token_id = gen_random_uuid(), token_name = 'x'",
		"token_id = NULL, token_name = NULL, status = 'failed'", "status = 'succeeded', started_at = now() - interval '1 day'",
	} {
		a.exec("UPDATE plotgres.executions SET " + change + " WHERE user_id = '" + editor.id + "'")
		expect(change, "false true "+name+" true")
	}
	a.exec("UPDATE plotgres.executions SET started_at = now() WHERE user_id = '" + editor.id + "'")
	expect("as before", "true true <nil> false")
	a.exec("UPDATE plotgres.executions SET status = 'failed'")
	a.admin.send("DELETE", "/api/questions/"+question, nil).want(http.StatusNoContent)
	expect("its question is in the archive", "false true "+name+" true")
	a.exec("UPDATE plotgres.executions SET status = 'succeeded'")
	a.admin.send("DELETE", "/api/dashboards/"+board["id"].(string), nil).want(http.StatusNoContent)
	expect("the dashboard is in the archive", "false true <nil> false")
}
