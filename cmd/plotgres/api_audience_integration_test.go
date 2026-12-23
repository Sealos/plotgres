//go:build integration

package main

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
)

// Whoever shares a dashboard learns that others will not see all of it, and only administrators who that is.
func TestWhoDoesNotSeeADashboard(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	shop, open, secret := a.connection("name", "Shop"), a.connection("name", "Open", "default_access", "view"), a.connection("name", "Secret")
	first, second, third := a.question(shop, "SELECT 1"), a.question(open, "SELECT 2"), a.question(secret, "SELECT 3")
	dashboard := a.dashboard(cardFor(first), cardFor(first), cardFor(second), cardFor(third))
	path := "/api/dashboards/" + dashboard["id"].(string)
	editor, viewer := a.person("Editor", server.RoleEditor), a.person("Viewer", server.RoleViewer)
	a.person("Gone", server.RoleViewer)
	a.exec("UPDATE plotgres.users SET active = false WHERE name = 'Gone'")
	a.grant(shop, editor, access.View)
	a.grant(open, viewer, access.None)

	describe := func(p *person) (all []string) {
		for _, item := range p.send("GET", path+"/audience", nil).want(http.StatusOK).decode()["connections"].([]any) {
			found := item.(object)
			var names []string
			people, _ := found["people"].([]any)
			for _, person := range people {
				names = append(names, person.(object)["name"].(string))
			}
			all = append(all, fmt.Sprint(found["connection"].(object)["name"], " ", len(found["cards"].([]any)), " ", found["count"], " ", names))
		}
		return all
	}
	if got, want := fmt.Sprint(describe(a.admin)), "[Open 1 1 [Viewer] Secret 1 2 [Editor Viewer] Shop 2 1 [Viewer]]"; got != want {
		t.Errorf("an administrator learns %s, want %s", got, want)
	}
	// What the editor does not see is not even counted.
	if got, want := fmt.Sprint(describe(editor)), "[Open 1 1 [] Shop 2 1 []]"; got != want {
		t.Errorf("an editor learns %s, want %s", got, want)
	}
	viewer.send("GET", path+"/audience", nil).wantError(http.StatusForbidden, "forbidden")

	// A card says whom to ask, and nothing about what it hides.
	seen := viewer.send("GET", path, nil).want(http.StatusOK).decode()
	if got := seen["ask"].([]any); len(got) != 1 || got[0] != scan[string](t, a.metadata, "SELECT name FROM plotgres.users WHERE role = 'administrator'") {
		t.Errorf("the viewer can ask %v", got)
	}
	for _, card := range cardsOf(seen) {
		if card["status"] != "no_access" || card["question"] != nil || card["title"] != nil {
			t.Errorf("a card is %v", card)
		}
	}
	if whole := a.admin.send("GET", path, nil).want(http.StatusOK).decode(); whole["ask"] != nil {
		t.Errorf("an administrator can ask %v", whole["ask"])
	}
	// The lists of filters come from elsewhere than the cards.
	a.places()
	question := a.question(open, "SELECT {{a}}::text, {{b}}::text, {{c}}::text", "parameters", []object{parameter("a", "text"), parameter("b", "text"), parameter("c", "text")})
	lists := a.admin.send("POST", "/api/dashboards", object{"name": "Lists", "cards": []object{with(cardFor(question), "mappings", feeds("a", "a", "b", "b", "c", "c"))}, "filters": []object{
		with(filter("a", "text"), "choices", fromColumn("city", "connection_id", secret)), with(filter("b", "text"), "choices", object{"from": "question", "question_id": first}),
		with(filter("c", "text"), "choices", object{"from": "values", "values": []object{{"value": "x"}}})}}).want(http.StatusCreated).decode()
	for _, test := range []struct {
		who  *person
		want string
	}{
		{a.admin, fmt.Sprintf("[Open 1 [] Secret 0 [%s] Shop 0 [%s]]", filtersOf(lists)[0]["id"], filtersOf(lists)[1]["id"])},
		// The editor may not know where the first list comes from.
		{editor, fmt.Sprintf("[Open 1 [] Shop 0 [%s]]", filtersOf(lists)[1]["id"])},
	} {
		var got []string
		for _, item := range test.who.send("GET", "/api/dashboards/"+lists["id"].(string)+"/audience", nil).want(http.StatusOK).decode()["connections"].([]any) {
			found := item.(object)
			got = append(got, fmt.Sprint(found["connection"].(object)["name"], " ", len(found["cards"].([]any)), " ", found["filters"]))
		}
		if fmt.Sprint(got) != test.want {
			t.Errorf("the lists are missing for %v, want %s", got, test.want)
		}
	}

	a.admin.send("PUT", "/api/connections/"+shop+"/grants/"+viewer.id, object{"access": "view"}).want(http.StatusNoContent)
	if got, want := fmt.Sprint(describe(a.admin)), "[Open 1 1 [Viewer] Secret 1 2 [Editor Viewer]]"; got != want {
		t.Errorf("after a grant: %s, want %s", got, want)
	}
	// Whoever sees it through a group of their provider is not missing, and needs nothing by hand.
	a.inGroup(secret, viewer, access.View)
	if got, want := fmt.Sprint(describe(a.admin)), "[Open 1 1 [Viewer] Secret 1 1 [Editor]]"; got != want {
		t.Errorf("with a group: %s, want %s", got, want)
	}
	a.inPeopleGroup(secret, editor, access.View)
	if got, want := fmt.Sprint(describe(a.admin)), "[Open 1 1 [Viewer]]"; got != want {
		t.Errorf("with a group that was made here: %s, want %s", got, want)
	}
}
