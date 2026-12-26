//go:build integration

package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

// whileLooking has every route that works while an administrator looks as somebody else, independently of the code. A route
// that is not here is refused. Before you add one, make sure that it changes nothing, sends nothing out as a file, and
// hides what is private to the person.
var whileLooking = []string{
	"GET /api/account",
	"GET /api/connections",
	"GET /api/dashboards",
	"GET /api/dashboards/{id}",
	"GET /api/events",
	"GET /api/folders",
	"GET /api/library/facets",
	"GET /api/library/items",
	"GET /api/library/search",
	"GET /api/map",
	"GET /api/questions",
	"GET /api/questions/{id}",
	"GET /api/setup",
	"GET /api/sign-in",
	"POST /api/dashboards/{id}/cards/{card_id}/run",
	"POST /api/dashboards/{id}/filters/{filter_id}/choices",
	"POST /api/event-questions/{id}/run",
	"POST /api/questions/{id}/parameters/{name}/choices",
	"POST /api/questions/{id}/run",
}

// endsLooking has the only requests that change something then.
var endsLooking = []string{"DELETE /api/look", "DELETE /api/session"}

// beginLook puts a look into the session of the person $1, as if they had begun it. It is for tests of what happens meanwhile.
const beginLook = `WITH somebody AS (INSERT INTO plotgres.users (email, name, role, password_hash)
		VALUES (gen_random_uuid() || '@example.com', 'Somebody', 'viewer', '$argon2id$none') RETURNING id)
	INSERT INTO plotgres.looks (session_id, looker_id, user_id, role, ends_at)
	SELECT s.id, s.user_id, somebody.id, 'viewer', now() + interval '10 minutes' FROM plotgres.sessions s, somebody WHERE s.user_id = $1`

// lookAs begins a look in the session of an administrator, and returns the same browser with a page of it.
func (p *person) lookAs(who *person) *person {
	p.a.t.Helper()
	p.send("POST", "/api/look", object{"user_id": who.id}).want(http.StatusCreated)
	looking := *p
	looking.id, looking.meant = who.id, who.id
	return &looking
}

// is returns the name of whoever a session is for now.
func (p *person) is() string {
	p.a.t.Helper()
	asked := *p
	asked.meant = ""
	return asked.send("GET", "/api/account", nil).want(http.StatusOK).decode()["name"].(string)
}

// lookEvents are the events about looks that somebody finds, the oldest first.
func (p *person) lookEvents() []string {
	p.a.t.Helper()
	found := []string{}
	for _, event := range p.events("?kind=look") {
		found = append(found, describe(event))
	}
	slices.Reverse(found)
	return found
}

func TestWhileLookingOnlyLookingWorks(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn, embeddingOn, tokensOn)
	a.createItems()
	connection := a.connection()
	editor := a.sql(connection, "Editor")
	looking := a.admin.lookAs(editor)
	before := a.everything(a.metadata)
	marked, ends := []string{}, []string{}
	for _, route := range a.modules.routes() {
		name := route.Method + " " + route.Path
		if len(route.Scopes) > 0 || route.Access == server.PublicLink || route.Access == server.Secret {
			continue // They never look at a session.
		}
		if route.WhileLooking {
			marked = append(marked, name)
			continue
		}
		if route.EndsLooking {
			ends = append(ends, name)
			continue
		}
		path := strings.NewReplacer("{id}", missingID, "{card_id}", missingID, "{user_id}", missingID, "{provider}", "google").Replace(route.Path)
		// With the header of the web app, and as a program that leaves it out.
		for _, meant := range []string{looking.id, ""} {
			who := *looking
			who.meant = meant
			if route.FormFromAnySite || route.Form {
				who.header = map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
			}
			got := who.send(route.Method, path, object{})
			if got.status != http.StatusForbidden || !strings.Contains(got.body, "so you cannot change anything") {
				t.Errorf("%s with %q answers %d: %s", name, meant, got.status, got.body)
			}
		}
	}
	slices.Sort(marked)
	slices.Sort(ends)
	if !slices.Equal(marked, whileLooking) {
		t.Errorf("while looking, these work: %s", strings.Join(marked, "\n"))
	}
	if !slices.Equal(ends, endsLooking) {
		t.Errorf("these end it: %v", ends)
	}
	if after := a.everything(a.metadata); after != before {
		t.Error("something changed")
	}
}

func TestLookingShowsWhatThePersonSees(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	signed, _ := a.signedConnection()
	hidden := a.connection("name", "Secret connection")
	a.execData(`CREATE TABLE orders (owner text, country text); ALTER TABLE orders ENABLE ROW LEVEL SECURITY; GRANT SELECT ON orders TO ` + a.reader + `;
		CREATE POLICY own ON orders USING (owner = (SELECT plotgres_identity.email()))`)
	ada, bob := a.sql(signed, "Ada"), a.person("Bob", server.RoleViewer)
	a.grant(signed, bob, access.View)
	for _, p := range []*person{ada, bob, a.admin} {
		a.execData(fmt.Sprintf("INSERT INTO orders VALUES ('%s', 'of %s')", p.email, p.is()))
	}
	question := a.question(signed, "SELECT country FROM orders", "name", "Countries")
	other := a.question(hidden, "SELECT 'secret'", "name", "Secret question")
	board := a.dashboard(cardFor(question), with(cardFor(other), "y", 4))
	rows := func(who *person, path string) string {
		t.Helper()
		r := parse(t, who.send("POST", path, object{}).want(http.StatusOK).body)
		if len(r.rows) != 1 {
			t.Fatalf("rows = %v, %v", r.rows, r.last)
		}
		return *r.rows[0][0]
	}
	paths := []string{"/api/questions/" + question + "/run", "/api/dashboards/" + board["id"].(string) + "/cards/" + cardsOf(board)[0]["id"].(string) + "/run"}
	check := func(who *person, want string) {
		t.Helper()
		for _, path := range paths {
			if got := rows(who, path); got != want {
				t.Errorf("%s shows %q, want %q", path, got, want)
			}
		}
	}
	// One after the other in the same session, so that nothing of the last one is left.
	check(a.admin, "of Admin")
	check(ada, "of Ada")
	for _, who := range []*person{ada, bob, ada} {
		looking := a.admin.lookAs(who)
		check(looking, "of "+who.is())
		check(who, "of "+who.is())
		for _, path := range []string{"/api/questions/" + other, "/api/questions/" + missingID} {
			looking.send("GET", path, nil).wantError(http.StatusNotFound, "not_found")
			looking.send("POST", path+"/run", object{}).wantError(http.StatusNotFound, "not_found")
		}
		for _, path := range []string{"/api/connections", "/api/questions", "/api/library/items?kind=question", "/api/library/facets", "/api/library/search?q=secret",
			"/api/dashboards/" + board["id"].(string)} {
			if got := looking.send("GET", path, nil).want(http.StatusOK).body; strings.Contains(got, "Secret") {
				t.Errorf("%s has what %s cannot see: %s", path, who.is(), got)
			}
		}
		if got, theirs := looking.send("GET", paths[0][:len(paths[0])-4], nil).want(http.StatusOK).body, who.send("GET", paths[0][:len(paths[0])-4], nil).body; got != theirs {
			t.Errorf("the question is %s, and for the person %s", got, theirs)
		}
		looking.send("DELETE", "/api/look", nil).want(http.StatusNoContent)
		check(a.admin, "of Admin")
	}
}

// What is private to the person stays so. Its answers are those of something that does not exist, and no list or number differs.
//
// It goes over every route that works during a look, with the requests that quietRoutes has for it. That table fails if a new
// route is not there, so this one never misses any.
func TestLookingHidesWhatIsPrivate(t *testing.T) {
	t.Parallel()
	a := newAPI(t, publicLinksOn, withMail((&testsmtp.Server{}).Start(t)))
	connection := a.connection()
	team := a.sql(connection, "Colleague").questionIn("", connection)
	for _, role := range []server.Role{server.RoleEditor, server.RoleViewer} {
		t.Run(string(role), func(t *testing.T) {
			owner := a.sql(connection, "Owner")
			// Only an editor can make them. A viewer still has them, if they were an editor.
			become := func(role server.Role) { a.exec("UPDATE plotgres.users SET role = $2 WHERE id = $1", owner.id, role) }
			fill := strings.NewReplacer("{connection}", connection)
			read := func() map[string]string {
				become(role)
				looking, found := a.admin.lookAs(owner), map[string]string{}
				for _, name := range whileLooking {
					for _, path := range append(slices.Clone(quietRoutes[name].lists), extraLists[name]...) {
						found[path] = looking.send("GET", fill.Replace(path), nil).want(http.StatusOK).body
					}
				}
				looking.send("DELETE", "/api/look", nil).want(http.StatusNoContent)
				become(server.RoleEditor)
				return found
			}
			before := read()
			secrets := owner.makeSecrets(connection)
			secrets["question"] = append(secrets["question"], a.admin.questionIn(library.Personal, connection))
			for path, body := range read() {
				if body != before[path] {
					t.Errorf("%s tells that something private exists:\n%s\nbefore: %s", path, body, before[path])
				}
			}
			become(role)
			looking := a.admin.lookAs(owner)
			looking.send("GET", "/api/questions/"+team, nil).want(http.StatusOK)
			for _, name := range whileLooking {
				q := quietRoutes[name]
				if route := lookRoute(a, name); route.Access != server.Public && q.not == "" && q.lists == nil && q.hidden == nil {
					t.Errorf("%s has nothing to try in quietRoutes", name)
				}
				method, _, _ := strings.Cut(name, " ")
				for _, r := range q.hidden {
					for i, id := range secrets[r.kind] {
						at := min(i, 1)
						send := func(id string) answer {
							path := strings.NewReplacer("{dashboard}", secrets["dashboard"][at], "{card}", secrets["card"][at], "{filter}", secrets["filter"][at], "ID", id).Replace(r.path)
							return looking.send(method, path, r.body)
						}
						if got, missing := send(id), send(missingID); got.status != http.StatusNotFound || got.failure() != missing.failure() {
							t.Errorf("%s answers %d %s, and for a missing one %s", r.path, got.status, got.body, missing.body)
						}
					}
				}
			}
			looking.send("DELETE", "/api/look", nil).want(http.StatusNoContent)
			// The person themself still has it.
			become(server.RoleEditor)
			owner.send("GET", "/api/questions/"+secrets["question"][0], nil).want(http.StatusOK)
		})
	}
}

// Nobody sees or changes the addresses of anybody during a look, and programs go on as if there were none.
func TestAddressesForEventsDuringALook(t *testing.T) {
	t.Parallel()
	a := newAPI(t, behindProxy)
	owner := a.person("Owner", server.RoleEditor)
	ids, secrets := []string{}, []string{}
	for _, p := range []*person{a.admin, owner} {
		id, secret := p.eventAddress("Zebra address", library.Top)
		ids, secrets = append(ids, id), append(secrets, secret)
		// Somebody can take what a program sent away from the team. It is then private to whoever made the address.
		a.program(secret).tell(object{"name": "Zebra release"}).want(http.StatusNoContent)
		sent := p.written()["Zebra release"]["id"].(string)
		p.send("PUT", "/api/events/"+sent, object{"name": "Zebra release", "day": "2026-03-12", "folder_id": library.Personal}).want(http.StatusOK)
	}
	addresses := func() string {
		return scan[string](t, a.metadata, "SELECT string_agg(e::text, ' ' ORDER BY e.id) FROM plotgres.event_addresses e")
	}
	before, looking := addresses(), a.admin.lookAs(owner)
	refused := func(method, path string, body any) {
		t.Helper()
		got := looking.send(method, path, body)
		got.wantError(http.StatusForbidden, "only_looking")
		if strings.Contains(got.body, "Zebra") {
			t.Errorf("%s %s tells of an address: %s", method, path, got.body)
		}
	}
	refused("GET", "/api/event-addresses", nil)
	refused("POST", "/api/event-addresses", object{"name": "New", "folder_id": library.Top})
	for _, id := range append(ids, missingID) {
		refused("POST", "/api/event-addresses/"+id+"/secret", object{})
		refused("DELETE", "/api/event-addresses/"+id+"?events=delete", nil)
	}
	if after := addresses(); after != before {
		t.Errorf("the addresses are %s, and were %s", after, before)
	}
	if got := looking.send("GET", "/api/events", nil).want(http.StatusOK).body; strings.Contains(got, "Zebra") {
		t.Errorf("the events have what is private: %s", got)
	}

	// From the browser that looks, and from elsewhere.
	looking.send("POST", "/api/incoming-events/plotgres_evt_x", object{"name": "Wrong"}).wantError(http.StatusUnauthorized, "invalid_secret")
	for i, secret := range secrets {
		looking.send("POST", "/api/incoming-events/"+secret, object{"name": fmt.Sprintf("Browser %d", i)}).want(http.StatusNoContent)
		a.program(secret).tell(object{"name": fmt.Sprintf("Program %d", i)}).want(http.StatusNoContent)
	}
	shown := looking.written()
	for _, name := range []string{"Browser 0", "Browser 1", "Program 0", "Program 1"} {
		if shown[name] == nil {
			t.Errorf("%s is missing", name)
		}
	}
	refused("GET", "/api/event-addresses", nil) // It is still a look.
	looking.send("DELETE", "/api/look", nil).want(http.StatusNoContent)
	if got := a.admin.send("GET", "/api/event-addresses", nil).want(http.StatusOK).decode()["addresses"].([]any); len(got) != 2 {
		t.Errorf("afterwards, the administrator has %v", got)
	}
}

// extraLists are more addresses that must not differ, besides those of quietRoutes.
var extraLists = map[string][]string{
	"GET /api/library/items":  {"/api/library/items?own=true", "/api/library/items?favourite=true"},
	"GET /api/library/search": {"/api/library/search?q=zebr"},
}

func lookRoute(a *api, name string) server.Route {
	for _, route := range a.modules.routes() {
		if route.Method+" "+route.Path == name {
			return route
		}
	}
	a.t.Fatalf("%s does not exist", name)
	return server.Route{}
}

// Code that knows nothing of looks compares owners with the ID of the user. So that must be nobody's, whoever is looked at.
func TestWhoLooksOwnsNothing(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	viewer := a.person("Viewer", server.RoleViewer)
	looking := a.admin.lookAs(viewer)
	r, err := http.NewRequestWithContext(t.Context(), "GET", a.url, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Cookie", looking.sessionCookie())
	user, err := a.modules.authentication.Authenticate(r)
	if err != nil || user.ID != server.Nobody || user.AccessID() != viewer.id || user.Email != viewer.email {
		t.Errorf("the user is %+v, %v", user, err)
	}
}

// Whoever may open a dashboard may run its question with the defaults of its filters, also if a list does not have them. So a
// private dashboard of the person must not count.
func TestLookingDoesNotTellOfDefaults(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	owner := a.sql(connection, "Owner")
	list := object{"from": "values", "values": []object{{"value": "listed"}}, "only": true}
	question := a.question(connection, "SELECT {{city}} AS city", "parameters", []object{parameter("city", "text", "choices", list)})
	owner.send("POST", "/api/dashboards", object{"name": "Diary", "folder_id": library.Personal, "cards": []object{with(cardFor(question), "mappings", feeds("city", "city"))},
		"filters": []object{with(filter("city", "text"), "default_value", "written")}}).want(http.StatusCreated)
	path, body := "/api/questions/"+question+"/run", object{"values": object{"city": "written"}}
	owner.send("POST", path, body).want(http.StatusOK)
	a.admin.lookAs(owner).send("POST", path, body).wantError(http.StatusUnprocessableEntity, "value_not_listed")
}

func TestWhoMayLookAsWhom(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	editor, viewer, second, gone := a.person("Editor", server.RoleEditor), a.person("Viewer", server.RoleViewer), a.person("Second", server.RoleAdministrator), a.person("Gone", server.RoleViewer)
	a.exec("UPDATE plotgres.users SET active = false WHERE id = $1", gone.id)
	as := func(id any) object { return object{"user_id": id} }
	for _, who := range []*person{editor, viewer} {
		who.send("POST", "/api/look", as(viewer.id)).wantError(http.StatusForbidden, "forbidden")
	}
	a.nobody().send("POST", "/api/look", as(viewer.id)).wantError(http.StatusUnauthorized, "sign_in_required")
	token := a.admin.issue("Program", allScopes...)
	token.cookie = ""
	token.send("POST", "/api/look", as(viewer.id)).wantError(http.StatusUnauthorized, "sign_in_required")
	for _, id := range []any{a.admin.id, second.id} {
		a.admin.send("POST", "/api/look", as(id)).wantError(http.StatusUnprocessableEntity, "look_as_administrator")
	}
	for _, id := range []any{gone.id, missingID, "x", ""} {
		a.admin.send("POST", "/api/look", as(id)).wantError(http.StatusNotFound, "not_found")
	}
	looking := a.admin.lookAs(viewer)
	// Not from one to the next.
	looking.send("POST", "/api/look", as(editor.id)).wantError(http.StatusForbidden, "only_looking")
	if got, want := second.lookEvents(), []string{"Admin look_started user=Viewer"}; !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
}

// Only the session in which it began looks. A token of the administrator and another browser do not.
func TestALookIsOfOneSession(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	viewer := a.person("Viewer", server.RoleViewer)
	token, browser := a.admin.issue("Program", allScopes...), a.admin.again("another browser")
	looking := a.admin.lookAs(viewer)
	if browser.is() != "Admin" || looking.is() != "Viewer" {
		t.Errorf("the browsers are %s and %s", browser.is(), looking.is())
	}
	browser.send("POST", "/api/folders", object{"name": "Mine"}).want(http.StatusCreated)
	token.send("POST", "/api/v1/folders", object{"name": "Ours"}).want(http.StatusCreated)
}

// A tab that was open before still shows the page of the administrator, and one that is left the page of the person.
func TestTabsAreNotMixed(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	viewer := a.person("Viewer", server.RoleViewer)
	old := *a.admin
	old.meant = a.admin.id
	looking := a.admin.lookAs(viewer)
	for _, path := range []string{"/api/account", "/api/dashboards"} {
		old.send("GET", path, nil).wantError(http.StatusConflict, "other_user")
	}
	old.send("POST", "/api/folders", object{"name": "New"}).wantError(http.StatusConflict, "other_user")
	old.send("DELETE", "/api/look", nil).want(http.StatusNoContent) // Whoever is at any tab can end it.
	old.send("GET", "/api/dashboards", nil).want(http.StatusOK)
	looking.send("GET", "/api/dashboards", nil).wantError(http.StatusConflict, "other_user")
	looking.send("POST", "/api/folders", object{"name": "New"}).wantError(http.StatusConflict, "other_user")
	looking.send("DELETE", "/api/session", nil).wantError(http.StatusConflict, "other_user")

	// A request that was on its way when it began, or when it ended.
	got := a.admin.sendLate("POST", "/api/folders", object{"name": "Late"}, func() { a.admin.lookAs(viewer) })
	got.wantError(http.StatusConflict, "other_user")
	question := func() string {
		a.admin.send("DELETE", "/api/look", nil).want(http.StatusNoContent)
		return a.question(a.connection("name", newName(), "default_access", "view"), "SELECT 1")
	}()
	looking = a.admin.lookAs(viewer)
	got = looking.sendLate("POST", "/api/questions/"+question+"/run", object{}, func() { a.admin.send("DELETE", "/api/look", nil).want(http.StatusNoContent) })
	if strings.Contains(got.body, `["1"]`) || !strings.Contains(got.body, "other_user") {
		t.Errorf("it answered %d %s", got.status, got.body)
	}
}

// Every way in which a look ends. What it runs ends with it.
func TestLooksEnd(t *testing.T) {
	t.Parallel()
	ways := map[string]struct {
		do func(a *api, looking, viewer *person)
		// as is who the session is for afterwards, or empty if it is over.
		as, reason string
	}{
		"by hand": {func(_ *api, looking, _ *person) { looking.send("DELETE", "/api/look", nil).want(http.StatusNoContent) }, "Admin", "ended"},
		"by itself": {func(a *api, _, _ *person) {
			a.exec("UPDATE plotgres.looks SET started_at = now() - interval '1 hour', ends_at = now()")
		}, "Admin", "time"},
		"signing out": {func(_ *api, looking, _ *person) {
			looking.send("DELETE", "/api/session", nil).want(http.StatusNoContent)
		}, "", "signed_out"},
		"the administrator signs out elsewhere": {func(a *api, _, _ *person) {
			a.admin.again("another browser").send("DELETE", "/api/session", nil).want(http.StatusNoContent)
		}, "Admin", "signed_out"},
		"the person signs out": {func(_ *api, _, viewer *person) { viewer.send("DELETE", "/api/session", nil).want(http.StatusNoContent) }, "Admin", "signed_out"},
		"the person ends a session": {func(_ *api, _, viewer *person) {
			viewer.again("one more").send("DELETE", "/api/account/sessions", nil).want(http.StatusNoContent)
		}, "Admin", "signed_out"},
		"the session expires":     {func(a *api, _, _ *person) { a.exec(expire, a.admin.id) }, "", "signed_out"},
		"the session is not used": {func(a *api, _, _ *person) { a.exec(neglect, a.admin.id) }, "", "signed_out"},
		"the administrator is demoted": {func(a *api, _, _ *person) {
			a.exec("UPDATE plotgres.users SET role = 'editor' WHERE id = $1", a.admin.id)
		}, "Admin", "access"},
		"the administrator is deactivated": {func(a *api, _, _ *person) {
			a.exec("UPDATE plotgres.users SET active = false WHERE id = $1", a.admin.id)
		}, "", "access"},
		"the person gets another role": {func(a *api, _, viewer *person) {
			a.exec("UPDATE plotgres.users SET role = 'editor' WHERE id = $1", viewer.id)
		}, "Admin", "access"},
		"the person becomes an administrator": {func(a *api, _, viewer *person) {
			a.exec("UPDATE plotgres.users SET role = 'administrator' WHERE id = $1", viewer.id)
		}, "Admin", "access"},
		"the person is deactivated by somebody": {func(a *api, _, viewer *person) {
			a.second().send("PATCH", "/api/users/"+viewer.id, object{"active": false}).want(http.StatusOK)
		}, "Admin", "access"},
		"the role is changed and changed back": {func(a *api, _, viewer *person) {
			for _, role := range []string{"editor", "viewer"} {
				a.second().send("PATCH", "/api/users/"+viewer.id, object{"role": role}).want(http.StatusOK)
			}
		}, "Admin", "access"},
		"the person is deactivated and activated": {func(a *api, _, viewer *person) {
			for _, active := range []bool{false, true} {
				a.second().send("PATCH", "/api/users/"+viewer.id, object{"active": active}).want(http.StatusOK)
			}
		}, "Admin", "access"},
		"the administrator is demoted and promoted": {func(a *api, _, _ *person) {
			for _, role := range []string{"editor", "administrator"} {
				a.second().send("PATCH", "/api/users/"+a.admin.id, object{"role": role}).want(http.StatusOK)
			}
		}, "Admin", "access"},
		"the password of the person is set": {func(a *api, _, viewer *person) {
			a.second().send("PUT", "/api/users/"+viewer.id+"/password", object{"password": "a new password for them"}).want(http.StatusNoContent)
		}, "Admin", "signed_out"},
		"somebody ends the sessions of the person": {func(a *api, _, viewer *person) {
			a.second().send("DELETE", "/api/users/"+viewer.id+"/sessions", nil).want(http.StatusNoContent)
		}, "Admin", "signed_out"},
	}
	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newAPI(t)
			a.work()
			viewer := a.person("Viewer", server.RoleViewer)
			question := a.question(a.connection("default_access", "view"), endless)
			watcher := a.second()
			looking := a.admin.lookAs(viewer)
			running := looking.start(t.Context(), "POST", "/api/questions/"+question+"/run", object{})
			a.awaitActive(1)
			way.do(a, looking, viewer)

			tab, program := looking.send("GET", "/api/questions/"+question, nil), *looking
			program.meant = ""
			if way.as == "" {
				tab.wantError(http.StatusUnauthorized, "sign_in_required")
				program.send("GET", "/api/account", nil).wantError(http.StatusUnauthorized, "sign_in_required")
			} else {
				tab.wantError(http.StatusConflict, "other_user")
				if got := program.is(); got != way.as {
					t.Errorf("the session is for %s", got)
				}
			}
			a.awaitActive(0)
			if r := parse(t, readAll(t, running)); r.failure() == nil {
				t.Errorf("the query went on: %v", r)
			}
			// The end is noted by whoever finds it, and at the latest by the regular work.
			want := []string{"Admin look_started user=Viewer", "Admin look_ended user=Viewer reason:>" + way.reason}
			a.modules.authentication.EndLooks(t.Context())
			if got := watcher.lookEvents(); !slices.Equal(got, want) {
				t.Errorf("events = %q, want %q", got, want)
			}
			if left := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.looks"); left != 0 {
				t.Errorf("%d looks are left", left)
			}
		})
	}
}

func (a *api) second() *person { return a.person("Second", server.RoleAdministrator) }

// The history says who looked as whom, and the person does not find the queries among their own. The same query of
// the person at the same time is another one.
func TestTheHistoryOfALook(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection := a.connection()
	editor := a.sql(connection, "Editor")
	waitsFor, unlock := a.lock(1)
	question := a.question(connection, "SELECT count(*) FROM ("+waitsFor+") x")
	board := a.dashboard(cardFor(question))
	path := "/api/dashboards/" + board["id"].(string) + "/cards/" + cardsOf(board)[0]["id"].(string) + "/run"
	theirs := editor.start(t.Context(), "POST", path, object{})
	a.awaitActive(1)
	looking := a.admin.lookAs(editor)
	mine := looking.start(t.Context(), "POST", path, object{})
	a.awaitActive(2)
	unlock()
	for _, running := range []incoming{theirs, mine} {
		if r := parse(t, readAll(t, running)); r.failure() != nil || len(r.rows) != 1 {
			t.Errorf("rows = %v, %v", r.rows, r.last)
		}
	}
	looking.send("DELETE", "/api/look", nil).want(http.StatusNoContent)
	name := func(value any) any {
		if value == nil {
			return nil
		}
		return value.(object)["name"]
	}
	all := a.admin.history("/api/executions/all")
	if len(all) != 2 || name(all[0]["user"]) != "Admin" || name(all[0]["looked_as"]) != "Editor" || name(all[1]["user"]) != "Editor" || all[1]["looked_as"] != nil {
		t.Errorf("the history has %v", all)
	}
	if own := editor.history("/api/executions"); len(own) != 1 || own[0]["id"] != all[1]["id"] {
		t.Errorf("the person finds %v", own)
	}
	if !strings.Contains(a.logs.String(), `"looked_by":"`+a.admin.id+`"`) {
		t.Error("the log does not say who looked")
	}
}
