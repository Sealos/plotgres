//go:build integration

package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
)

// groupApp has two providers whose groups are read. Those of the first may make administrators.
func groupApp(t *testing.T) (*app, *client) {
	t.Helper()
	a := newApp(t)
	a.methods.Providers = providers()
	a.methods.Providers[0].Groups = config.Groups{Source: "groups", Administrators: true}
	a.methods.Providers[1] = Provider{ID: config.SAML, Name: "Other", Issuers: []Issuer{{URL: otherIssuer, Domains: []string{"example.com"}}}, Groups: config.Groups{Source: "groups"}}
	return a, a.administrator()
}

// connection adds one that only its default access opens.
func (a *app) connection(name string, byDefault access.Level) (id string) {
	a.t.Helper()
	err := a.db.QueryRow(a.t.Context(), `INSERT INTO plotgres.connections (name, host, port, database, username, tls_mode, max_connections, statement_timeout_seconds,
		row_limit, byte_limit_megabytes, time_zone, default_access, expose_user_identity) VALUES ($1, 'db', 5432, 'db', 'reader', 'disable', 5, 60, 1000, 10, 'UTC', $2, false) RETURNING id::text`,
		name, byDefault).Scan(&id)
	if err != nil {
		a.t.Fatal(err)
	}
	return id
}

func (a *app) level(user, connection string) access.Level {
	a.t.Helper()
	var role server.Role
	if err := a.db.QueryRow(a.t.Context(), "SELECT role FROM plotgres.users WHERE id = $1", user).Scan(&role); err != nil {
		a.t.Fatal(err)
	}
	level, err := access.On(a.t.Context(), a.db, server.User{ID: user, Role: role}, connection)
	if err != nil {
		a.t.Fatal(err)
	}
	return level
}

func (a *app) role(user string) (role string) {
	a.t.Helper()
	if err := a.db.QueryRow(a.t.Context(), "SELECT role || CASE WHEN active THEN '' ELSE ', inactive' END || coalesce(', held by ' || role_held, '') FROM plotgres.users WHERE id = $1", user).Scan(&role); err != nil {
		a.t.Fatal(err)
	}
	return role
}

func (a *app) wantRole(when, user, want string) {
	a.t.Helper()
	if got := a.role(user); got != want {
		a.t.Errorf("%s: the role is %s, want %s", when, got, want)
	}
}

// in is someone at the first provider who is in these groups.
func in(email string, groups ...string) Person {
	return Person{Issuer: issuer, Subject: email, Email: email, Domain: "example.com", MayConnect: true, Name: "Someone", ProviderID: "oidc", Groups: &Groups{Names: groups}}
}

func inOther(email string, groups ...string) Person {
	p := in(email, groups...)
	p.Issuer, p.ProviderID = otherIssuer, config.SAML
	return p
}

func unknown(p Person) Person {
	p.Groups = &Groups{Problem: GroupsUnavailable}
	return p
}

// comeBack signs someone in as their provider describes them.
func (a *app) comeBack(p Person) (*client, response) {
	a.t.Helper()
	c := a.client()
	r := httptest.NewRequest("POST", "/", nil)
	w := httptest.NewRecorder()
	if a.SignInFrom(w, r, *a.methods.providerName(p.ProviderID), func(context.Context) (Person, error) { return p, nil }) {
		for _, cookie := range w.Result().Cookies() {
			c.cookie = cookie
		}
	}
	return c, response{w, a.t}
}

func (a *app) signsIn(p Person) *client {
	a.t.Helper()
	c, answer := a.comeBack(p)
	if c.cookie == nil {
		a.t.Fatalf("%s cannot sign in: %s", p.Subject, answer.Body)
	}
	return c
}

// connects adds a provider to the account of the client.
func (c *client) connects(user string, p Person) {
	t := c.app.t
	t.Helper()
	r := httptest.NewRequest("POST", "/", nil)
	r.AddCookie(c.cookie)
	w := httptest.NewRecorder()
	if !c.app.AddIdentityFrom(w, r, user, *c.app.methods.providerName(p.ProviderID), func(context.Context) (Person, error) { return p, nil }) {
		t.Fatalf("%s cannot connect: %s", p.Subject, w.Body)
	}
}

type grants = map[string]access.Level

func mappingBody(role any, levels grants) object {
	list := []object{}
	for id, level := range levels {
		list = append(list, object{"connection_id": id, "access": level})
	}
	return object{"role": role, "access": list}
}

// mapGroup says what a group gives, and returns the address of that.
func (c *client) mapGroup(provider, group string, role any, levels grants) string {
	c.app.t.Helper()
	body := mappingBody(role, levels)
	body["provider"], body["group"] = provider, group
	return "/api/groups/" + c.send("POST", "/api/groups", body).want(http.StatusCreated).decode()["id"].(string)
}

func (c *client) works() bool {
	c.app.t.Helper()
	return c.cookie != nil && c.send("GET", "/api/account", nil).Code == http.StatusOK
}

func (c *client) userBody(id string) object {
	c.app.t.Helper()
	for _, user := range c.send("GET", "/api/users", nil).want(http.StatusOK).decode()["users"].([]any) {
		if user.(object)["id"] == id {
			return user.(object)
		}
	}
	c.app.t.Fatalf("no user %s", id)
	return nil
}

func TestGroupsDecideTheRole(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	id := admin.create("ada@example.com", server.RoleEditor)
	admin.mapGroup("oidc", "readers", "viewer", nil)
	admin.mapGroup("oidc", "writers", "editor", nil)
	admin.mapGroup("oidc", "Bosses", "administrator", nil)

	for _, step := range []struct {
		when   string
		groups []string
		want   string
	}{
		{"a group that gives nothing", []string{"others"}, "editor"},
		{"lower than by hand", []string{"others", "readers"}, "viewer"},
		{"the highest", []string{"readers", "Bosses", "writers"}, "administrator"},
		{"another group with a similar name", []string{"bosses", " Bosses", "Bosses ", "Bosse", "BOSSES", "Bosses\x00", "readers"}, "viewer"},
		{"none any more", nil, "editor"},
	} {
		a.signsIn(in("ada@example.com", step.groups...))
		a.wantRole(step.when, id, step.want)
	}

	// While a group decides, nobody can change it by hand, and everyone sees why.
	a.signsIn(in("ada@example.com", "readers"))
	body := admin.userBody(id)
	if fmt.Sprint(body["role_groups"]) != "[map[group:readers provider:oidc]]" || body["role_by_hand"] != "editor" || body["role_held"] != nil {
		t.Errorf("the user is %v", body)
	}
	admin.send("PATCH", "/api/users/"+id, object{"role": "administrator"}).wantError(http.StatusConflict, "role_from_group")
	admin.send("PATCH", "/api/users/"+id, object{"role": "viewer", "name": "Ada"}).want(http.StatusOK)
	a.signsIn(in("ada@example.com"))
	a.wantRole("the one by hand stays", id, "editor")
	admin.send("PATCH", "/api/users/"+id, object{"role": "viewer"}).want(http.StatusOK)

	var changes string
	err := a.db.QueryRow(t.Context(), `SELECT string_agg(concat_ws(' ', c.old_value, c.new_value), ', ' ORDER BY c.position) FROM plotgres.audit_events e JOIN plotgres.audit_event_changes c ON c.event_id = e.id
		WHERE e.action = 'group_role_changed' AND e.id = (SELECT id FROM plotgres.audit_events WHERE action = 'group_role_changed' ORDER BY occurred_at LIMIT 1)`).Scan(&changes)
	if err != nil || changes != "editor viewer, readers, Example Inc." {
		t.Errorf("the first change is recorded as %q, %v", changes, err)
	}
	if n := a.count("audit_events WHERE action = 'group_left'"); n != 4 {
		t.Errorf("%d times somebody left a group", n)
	}
}

func TestAccessFromGroupsIsApart(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	shop, stock, open := a.connection("Shop", access.None), a.connection("Stock", access.None), a.connection("Open", access.Explore)
	id := admin.create("ada@example.com", server.RoleEditor)
	a.exec("INSERT INTO plotgres.connection_grants VALUES ($1, $2, 'view')", stock, id)
	path := admin.mapGroup("oidc", "analysts", nil, grants{shop: access.View, stock: access.SQL, open: access.View})
	admin.mapGroup("saml", "analysts", nil, grants{shop: access.Explore})
	want := func(when string, levels ...access.Level) {
		t.Helper()
		if got := []access.Level{a.level(id, shop), a.level(id, stock), a.level(id, open)}; !slices.Equal(got, levels) {
			t.Errorf("%s: %v, want %v", when, got, levels)
		}
	}
	want("before", access.None, access.View, access.Explore)
	a.signsIn(in("ada@example.com", "analysts"))
	want("in the group, which never takes something", access.View, access.SQL, access.Explore)

	// Two providers for one person: only what the last sign-in confirms counts.
	a.exec("UPDATE plotgres.users SET connect_by_email = true WHERE id = $1", id)
	a.signsIn(inOther("ada@example.com", "analysts"))
	want("the other provider", access.Explore, access.View, access.Explore)
	a.signsIn(in("ada@example.com"))
	want("in no group of the first", access.None, access.View, access.Explore)
	first := a.signsIn(in("ada@example.com", "analysts"))
	want("the first provider", access.View, access.SQL, access.Explore)
	// Connecting a provider is no sign-in, so it ends nothing.
	first.connects(id, inOther("ada@example.com", "analysts"))
	want("both", access.Explore, access.SQL, access.Explore)
	a.signsIn(in("ada@example.com", "analysts"))
	want("only the first again", access.View, access.SQL, access.Explore)

	// A change applies at once to those who are known to be in the group.
	admin.send("PUT", path, mappingBody(nil, grants{shop: access.SQL})).want(http.StatusOK)
	want("after a change", access.SQL, access.View, access.Explore)
	admin.send("DELETE", path, nil).want(http.StatusNoContent)
	want("after the group was removed", access.None, access.View, access.Explore)
	a.exec("UPDATE plotgres.connections SET name = name")
	if n := a.count("connection_grants"); n != 1 {
		t.Errorf("%d grants by hand", n)
	}
	// The role is the limit, as for everything else.
	admin.mapGroup("oidc", "readers", "viewer", grants{shop: access.SQL})
	a.signsIn(in("ada@example.com", "readers"))
	want("as a viewer", access.View, access.View, access.View)
}

func TestUnknownGroupsChangeNothing(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	shop := a.connection("Shop", access.None)
	id := admin.create("ada@example.com", server.RoleViewer)
	admin.mapGroup("oidc", "analysts", "editor", grants{shop: access.SQL})
	a.signsIn(in("ada@example.com", "analysts"))
	if !a.signsIn(unknown(in("ada@example.com"))).works() {
		t.Error("the person cannot sign in")
	}
	a.wantRole("the groups are not known", id, "editor")
	if a.level(id, shop) != access.SQL {
		t.Error("the access ended")
	}
	identity := admin.send("GET", "/api/users/"+id+"/identities", nil).decode()["identities"].([]any)[0].(object)
	if identity["groups_problem"] != "not_answered" || identity["groups_read_at"] == nil || identity["group_count"] != 1.0 {
		t.Errorf("the page of the user gets %v", identity)
	}
	if listed := admin.send("GET", "/api/groups", nil).decode()["unread"].([]any); len(listed) != 1 || !strings.Contains(a.logs.String(), "could not be read") {
		t.Errorf("the administrator is told about %v", listed)
	}
	// None is an answer.
	a.signsIn(in("ada@example.com"))
	a.wantRole("in no group", id, "viewer")
	if a.level(id, shop) != access.None {
		t.Error("the access goes on")
	}
	if listed := admin.send("GET", "/api/groups", nil).decode()["unread"].([]any); len(listed) != 0 {
		t.Errorf("the administrator is still told about %v", listed)
	}
	// Someone new gets nothing from what is not known.
	if _, answer := a.comeBack(unknown(in("new@example.com"))); answer.errorCode() != "no_account" {
		t.Errorf("the answer is %s", answer.Body)
	}
}

func TestOnlyTheNewestAnswerCounts(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	id := admin.create("ada@example.com", server.RoleViewer)
	admin.mapGroup("oidc", "writers", "editor", nil)
	now := time.Now()
	at := func(p Person, when time.Time) Person { p.Groups.At = when; return p }
	a.signsIn(at(in("ada@example.com"), now))
	a.signsIn(at(in("ada@example.com", "writers"), now.Add(-time.Minute)))
	a.wantRole("an answer that was held back", id, "viewer")
	if n := a.count("user_identities WHERE groups_problem = 'outdated'"); n != 1 {
		t.Error("nobody is told")
	}
	// A clock that is wrong for once must not keep later answers out.
	a.signsIn(at(in("ada@example.com"), now.Add(24*time.Hour)))
	a.signsIn(at(in("ada@example.com", "writers"), time.Now()))
	a.wantRole("the newest", id, "editor")
}

func TestSignInsAtTheSameTime(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	shop := a.connection("Shop", access.None)
	admin.mapGroup("oidc", "a", "editor", grants{shop: access.SQL})
	admin.mapGroup("oidc", "b", "administrator", nil)
	id := admin.create("ada@example.com", server.RoleViewer)
	person := func(n int, group string) Person {
		if n%3 == 0 {
			return in("ada@example.com", group)
		}
		return in(fmt.Sprintf("new%d@example.com", n%3), group)
	}
	var wg sync.WaitGroup
	for n := range 24 {
		wg.Go(func() {
			group := []string{"a", "b"}[n%2]
			if c, answer := a.comeBack(person(n, group)); c.cookie == nil {
				t.Errorf("%d: %s", n, answer.Body)
			}
		})
		// Changes by administrators meanwhile.
		if n%8 == 0 {
			wg.Go(func() { admin.app.client().send("GET", "/api/setup", nil) })
			wg.Go(func() {
				c := *admin
				c.send("PATCH", "/api/users/"+id, object{"name": fmt.Sprint("Name ", n)}).want(http.StatusOK)
			})
		}
	}
	wg.Wait()
	if n := a.count("users"); n != 4 {
		t.Errorf("%d users", n)
	}
	// Whatever came last, the role and the groups fit together.
	if n := a.count(`users u WHERE u.id IN (SELECT user_id FROM plotgres.user_identities) AND u.role IS DISTINCT FROM (SELECT m.role FROM plotgres.group_mappings m
		JOIN plotgres.identity_groups g ON g.mapping_id = m.id JOIN plotgres.user_identities i ON i.id = g.identity_id WHERE i.user_id = u.id)`); n != 0 {
		t.Errorf("%d users have the role of another group", n)
	}
}

func TestTheLastAdministratorStays(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	var first string
	if err := a.db.QueryRow(t.Context(), "SELECT id::text FROM plotgres.users").Scan(&first); err != nil {
		t.Fatal(err)
	}
	path := admin.mapGroup("oidc", "bosses", "administrator", nil)
	admin.mapGroup("oidc", "readers", "viewer", nil)
	id := admin.create("ada@example.com", server.RoleEditor)
	ada := a.signsIn(in("ada@example.com", "bosses"))
	a.wantRole("in the group", id, "administrator")
	// Someone who cannot sign in does not count.
	ada.send("PATCH", "/api/users/"+first, object{"role": "viewer"}).want(http.StatusOK)
	ada.send("POST", "/api/users", object{"email": "later@example.com", "name": "Later", "role": "administrator"}).want(http.StatusCreated)

	// What an administrator does can be refused. A sign-in cannot.
	ada.send("DELETE", path, nil).wantError(http.StatusConflict, "last_administrator")
	ada.send("PUT", path, mappingBody("editor", nil)).wantError(http.StatusConflict, "last_administrator")
	for _, groups := range [][]string{nil, {"readers"}, nil} {
		ada = a.signsIn(in("ada@example.com", groups...))
		a.wantRole(fmt.Sprint("only in ", groups), id, "administrator, held by last_administrator")
	}
	if kept := ada.send("GET", "/api/groups", nil).decode()["kept"].([]any); len(kept) != 1 || kept[0].(object)["id"] != id {
		t.Errorf("kept = %v", kept)
	}
	if n := a.count("audit_events WHERE action = 'group_role_kept'"); n != 1 || !strings.Contains(a.logs.String(), "the last administrator keeps the role") {
		t.Errorf("%d events", n)
	}
	// Once there is another one, the next sign-in takes the role.
	ada.send("PATCH", "/api/users/"+first, object{"role": "administrator"}).want(http.StatusOK)
	// With a password too.
	a.signedIn("ada@example.com", passwordOf("ada@example.com"))
	a.wantRole("with another administrator", id, "editor")
}

// Two administrators who lose the role at the same time must not both lose it.
func TestTwoLastAdministratorsAtOnce(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	admin.mapGroup("oidc", "bosses", "administrator", nil)
	emails := []string{"ada@example.com", "bob@example.com"}
	for _, email := range emails {
		admin.create(email, server.RoleViewer)
		a.signsIn(in(email, "bosses"))
	}
	a.exec("UPDATE plotgres.users SET active = false WHERE email = $1", adminEmail)
	var wg sync.WaitGroup
	for _, email := range emails {
		wg.Go(func() { a.comeBack(in(email)) })
	}
	wg.Wait()
	if n := a.count("users WHERE role = 'administrator' AND active"); n != 1 {
		t.Errorf("%d administrators are left", n)
	}
}

func TestAdministratorsFromGroupsNeedTheSetting(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	body := mappingBody("administrator", nil)
	body["provider"], body["group"] = "saml", "bosses"
	admin.send("POST", "/api/groups", body).wantError(http.StatusUnprocessableEntity, "administrators_not_allowed")
	path := admin.mapGroup("saml", "bosses", "editor", nil)
	admin.send("PUT", path, mappingBody("administrator", nil)).wantError(http.StatusUnprocessableEntity, "administrators_not_allowed")

	// Someone turns the setting off after a group made an administrator.
	admin.mapGroup("oidc", "bosses", "administrator", nil)
	id := admin.create("ada@example.com", server.RoleViewer)
	a.signsIn(in("ada@example.com", "bosses"))
	a.methods.Providers[0].Groups.Administrators = false
	if err := a.ApplyGroupSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.wantRole("without the setting", id, "viewer")
	a.signsIn(in("ada@example.com", "bosses"))
	a.wantRole("after another sign-in", id, "viewer")
	if _, answer := a.comeBack(in("new@example.com", "bosses")); answer.errorCode() != "no_account" {
		t.Errorf("the answer is %s", answer.Body)
	}
}

func TestAccountsFromGroups(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	open := a.connection("Open", access.View)
	admin.mapGroup("oidc", "writers", "editor", nil)
	admin.mapGroup("oidc", "visitors", nil, grants{open: access.View})

	// A group that gives no role is no reason for an account.
	if _, answer := a.comeBack(in("ada@example.com", "visitors")); answer.errorCode() != "no_account" {
		t.Errorf("the answer is %s", answer.Body)
	}
	// Neither is one without an email that the provider confirmed.
	nobody := in("ada@example.com", "writers")
	nobody.Email = ""
	if _, answer := a.comeBack(nobody); answer.errorCode() != "no_account" {
		t.Errorf("the answer is %s", answer.Body)
	}
	ada := a.signsIn(in("ada@example.com", "writers"))
	id := ada.send("GET", "/api/account", nil).decode()["id"].(string)
	a.wantRole("new", id, "editor")

	// It ends with the group, and not only its role: what runs without a session ends too.
	if _, answer := a.comeBack(in("ada@example.com", "visitors")); answer.errorCode() != "no_group" {
		t.Errorf("the answer is %s", answer.Body)
	}
	a.wantRole("in no group", id, "viewer, inactive")
	if ada.works() {
		t.Error("the other session goes on")
	}
	if _, answer := a.comeBack(unknown(in("ada@example.com"))); answer.errorCode() != "no_group" {
		t.Errorf("the answer is %s", answer.Body)
	}
	a.signsIn(in("ada@example.com", "writers"))
	a.wantRole("back in the group", id, "editor")
	if events := a.events(id); !strings.Contains(events, "group_role_changed group_account_ended") || !strings.Contains(events, "group_account_returned") {
		t.Errorf("events = %s", events)
	}

	// An administrator who deactivates someone has the last word.
	admin.send("PATCH", "/api/users/"+id, object{"active": false}).want(http.StatusOK)
	if _, answer := a.comeBack(in("ada@example.com", "writers")); answer.errorCode() != "account_deactivated" {
		t.Errorf("the answer is %s", answer.Body)
	}
	if err := a.ApplyGroupSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, answer := a.comeBack(in("ada@example.com", "writers")); answer.errorCode() != "account_deactivated" {
		t.Errorf("after a start, the answer is %s", answer.Body)
	}
	// And one who activates them too: the account does not depend on groups any more.
	admin.send("PATCH", "/api/users/"+id, object{"active": true}).want(http.StatusOK)
	a.signsIn(in("ada@example.com"))
	a.wantRole("activated by hand", id, "viewer")

	fay := a.signsIn(in("fay@example.com", "writers")).send("GET", "/api/account", nil).decode()["id"].(string)
	a.comeBack(in("fay@example.com"))
	a.wantRole("in no group", fay, "viewer, inactive")
	admin.send("PATCH", "/api/users/"+fay, object{"active": false}).want(http.StatusOK)
	if _, answer := a.comeBack(in("fay@example.com", "writers")); answer.errorCode() != "account_deactivated" {
		t.Errorf("deactivated after the end, the answer is %s", answer.Body)
	}

	// With a default role, there is an account whatever the groups say.
	bob := in("bob@example.com", "writers")
	bob.NewRole = server.RoleViewer
	a.signsIn(bob)
	bob.Groups.Names = nil
	if !a.signsIn(bob).works() {
		t.Error("the person with the default role is out")
	}

	// Whoever has a password from an administrator does not need the group.
	eve := a.signsIn(in("eve@example.com", "writers")).send("GET", "/api/account", nil).decode()["id"].(string)
	admin.send("PUT", "/api/users/"+eve+"/password", object{"password": "a password for eve", "disconnect_providers": false}).want(http.StatusNoContent)
	a.signsIn(in("eve@example.com"))
	a.wantRole("with a password", eve, "viewer")
}

func TestSessionsOfPeopleWithGroups(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	shop := a.connection("Shop", access.None)
	admin.mapGroup("oidc", "analysts", nil, grants{shop: access.SQL})
	admin.mapGroup("oidc", "readers", "viewer", nil)
	id := admin.create("ada@example.com", server.RoleEditor)
	hours := func(user string) (hours int) {
		t.Helper()
		if err := a.db.QueryRow(t.Context(), "SELECT round(extract(epoch FROM max(expires_at) - now()) / 3600)::int FROM plotgres.sessions WHERE user_id = $1", user).Scan(&hours); err != nil {
			t.Fatal(err)
		}
		return hours
	}
	password := a.signedIn("ada@example.com", passwordOf("ada@example.com"))
	a.signsIn(in("ada@example.com", "analysts"))
	if got := hours(id); got != 720 {
		t.Errorf("without a limit it lasts %d hours", got)
	}
	for _, wrong := range []any{0, -1, 721} {
		admin.send("PUT", "/api/group-settings", object{"session_hours": wrong}).wantError(http.StatusUnprocessableEntity, "invalid_session_hours")
	}
	admin.send("PUT", "/api/group-settings", object{"session_hours": 8}).want(http.StatusNoContent)
	if got := hours(id); got != 8 {
		t.Errorf("with a limit it lasts %d hours", got)
	}
	if got := hours(admin.send("GET", "/api/account", nil).decode()["id"].(string)); got != 720 {
		t.Errorf("that of someone without groups lasts %d hours", got)
	}
	// A new password starts the session again, but does not read the groups.
	password.send("PUT", "/api/account/password", object{"current_password": passwordOf("ada@example.com"), "new_password": "another password"}).want(http.StatusNoContent)
	if got := hours(id); got != 8 {
		t.Errorf("after a new password it lasts %d hours", got)
	}

	later := func(n int) {
		a.exec("UPDATE plotgres.user_identities SET groups_read_at = groups_read_at - make_interval(hours => $1)", n)
	}
	later(5)
	a.signsIn(unknown(in("ada@example.com")))
	if got := hours(id); got != 3 {
		t.Errorf("5 hours later, a sign-in that does not tell the groups lasts %d hours", got)
	}
	if a.level(id, shop) != access.SQL {
		t.Error("the access ended too early")
	}
	// A password proves nothing about the groups, so what they gave ends.
	a.signedIn("ada@example.com", "another password")
	if a.level(id, shop) != access.None {
		t.Error("the access did not end")
	}
	if got := hours(id); got != 720 {
		t.Errorf("without anything from groups it lasts %d hours", got)
	}
	// An answer that is not known does not make it longer either.
	a.signsIn(in("ada@example.com", "analysts"))
	later(10)
	a.signsIn(unknown(in("ada@example.com")))
	if a.level(id, shop) != access.None {
		t.Error("the access goes on although nobody confirmed it")
	}

	// Nobody gets a higher role by waiting, or by leaving the provider.
	a.signsIn(in("ada@example.com", "readers"))
	a.wantRole("lowered", id, "viewer")
	later(10)
	a.signedIn("ada@example.com", "another password")
	a.wantRole("after the limit", id, "viewer, held by oidc")
	a.signedIn("ada@example.com", "another password")
	a.signsIn(unknown(in("ada@example.com")))
	a.wantRole("still", id, "viewer, held by oidc")
	a.signsIn(in("ada@example.com"))
	a.wantRole("the provider says that they left", id, "editor")

	// A shorter limit ends sessions at once.
	c := a.signsIn(in("ada@example.com", "analysts"))
	later(2)
	admin.send("PUT", "/api/group-settings", object{"session_hours": 1}).want(http.StatusNoContent)
	if c.works() {
		t.Error("the session goes on")
	}
	admin.send("PUT", "/api/group-settings", object{"session_hours": nil}).want(http.StatusNoContent)
	if !a.signsIn(in("ada@example.com", "analysts")).works() {
		t.Error("the person cannot sign in")
	}
}

func TestLeavingAProviderDoesNotRaiseTheRole(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	admin.mapGroup("oidc", "readers", "viewer", nil)
	disconnect := func(c *client, base string) {
		t.Helper()
		identities := c.send("GET", base+"/identities", nil).want(http.StatusOK).decode()["identities"].([]any)
		c.send("DELETE", base+"/identities/"+identities[0].(object)["id"].(string), nil).want(http.StatusNoContent)
	}
	id := admin.create("ada@example.com", server.RoleAdministrator)
	a.signsIn(in("ada@example.com", "readers"))
	ada := a.signedIn("ada@example.com", passwordOf("ada@example.com"))
	disconnect(ada, "/api/account")
	a.wantRole("they did it themselves", id, "viewer, held by oidc")
	// Another provider cannot confirm that.
	a.exec("UPDATE plotgres.users SET connect_by_email = true WHERE id = $1", id)
	a.signsIn(inOther("ada@example.com"))
	a.wantRole("the other provider says nothing", id, "viewer, held by oidc")
	// An administrator can.
	admin.send("PATCH", "/api/users/"+id, object{"role": "editor"}).want(http.StatusOK)
	a.wantRole("chosen by hand", id, "editor")

	bob := admin.create("bob@example.com", server.RoleEditor)
	a.signsIn(in("bob@example.com", "readers"))
	disconnect(admin, "/api/users/"+bob)
	a.wantRole("an administrator did it, who said nothing about the role", bob, "viewer, held by oidc")
	// Another account of theirs at the same provider proves nothing about the first one.
	a.exec("UPDATE plotgres.users SET connect_by_email = true WHERE id = $1", bob)
	second := in("bob@example.com")
	second.Subject = "another account"
	a.signsIn(second)
	a.wantRole("another account", bob, "viewer, held by oidc")
	a.exec("DELETE FROM plotgres.user_identities WHERE user_id = $1", bob)
	a.exec("UPDATE plotgres.users SET connect_by_email = true WHERE id = $1", bob)
	a.signsIn(in("bob@example.com"))
	a.wantRole("the same account again", bob, "editor")

	// A new password is no decision about the role either.
	a.signsIn(in("bob@example.com", "readers"))
	admin.send("PUT", "/api/users/"+bob+"/password", object{"password": "a password for bob"}).want(http.StatusNoContent)
	a.wantRole("a new password", bob, "viewer, held by oidc")
	// A role that is chosen by hand stays the one, also at later sign-ins.
	admin.send("PATCH", "/api/users/"+bob, object{"role": "administrator"}).want(http.StatusOK)
	a.exec("UPDATE plotgres.users SET connect_by_email = true WHERE id = $1", bob)
	a.signsIn(inOther("bob@example.com"))
	a.wantRole("chosen by hand", bob, "administrator")
}

// What one provider gave is not released by another one, whatever happens there meanwhile.
func TestTwoProvidersHoldTheRoleApart(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	shop := a.connection("Shop", access.None)
	admin.mapGroup("oidc", "readers", "viewer", nil)
	admin.mapGroup("saml", "analysts", nil, grants{shop: access.View})
	admin.mapGroup("saml", "bosses", "editor", nil)
	id := admin.create("ada@example.com", server.RoleEditor)
	a.signsIn(in("ada@example.com", "readers"))
	a.exec("UPDATE plotgres.users SET connect_by_email = true WHERE id = $1", id)
	a.signsIn(inOther("ada@example.com", "analysts"))
	admin.send("PUT", "/api/group-settings", object{"session_hours": 8}).want(http.StatusNoContent)
	a.exec("UPDATE plotgres.user_identities SET groups_read_at = groups_read_at - interval '10 hours'")
	a.signedIn("ada@example.com", passwordOf("ada@example.com"))
	a.wantRole("both are too old", id, "viewer, held by oidc")
	a.signsIn(inOther("ada@example.com"))
	a.wantRole("the second one is confirmed", id, "viewer, held by oidc")
	a.signsIn(inOther("ada@example.com", "bosses"))
	a.wantRole("the second one gives a role", id, "editor")
	a.signsIn(inOther("ada@example.com"))
	a.wantRole("and takes it again", id, "viewer, held by oidc")
	a.signsIn(in("ada@example.com"))
	a.wantRole("the first one is confirmed", id, "editor")
}

func TestRecoveringAnAdministratorOfAGroup(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	admin.mapGroup("oidc", "bosses", "administrator", nil)
	ada := a.signsIn(in("ada@example.com", "bosses"))
	id := ada.send("GET", "/api/account", nil).decode()["id"].(string)
	if _, err := a.RecoverAdministrator(t.Context(), "ada@example.com"); err != nil {
		t.Fatal(err)
	}
	a.wantRole("recovered", id, "administrator")

	// Someone who only kept the role, although a group gives a lower one.
	admin.mapGroup("oidc", "readers", "viewer", nil)
	a.exec("UPDATE plotgres.users SET active = false WHERE email = $1", adminEmail)
	a.exec("UPDATE plotgres.users SET connect_by_email = true WHERE id = $1", id)
	a.signsIn(in("ada@example.com", "readers"))
	a.wantRole("kept", id, "administrator, held by last_administrator")
	a.exec("UPDATE plotgres.users SET active = true WHERE email = $1", adminEmail)
	if _, err := a.RecoverAdministrator(t.Context(), "ada@example.com"); err != nil {
		t.Fatal(err)
	}
	a.wantRole("recovered again", id, "administrator")
}

func TestRolesFromTheEnvironment(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	shop := a.connection("Shop", access.None)
	start := func(roles map[string]string) {
		t.Helper()
		a.methods.Providers[0].Groups.Roles = roles
		for range 2 { // As two instances do.
			if err := a.ApplyGroupSettings(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	list := func() string {
		t.Helper()
		var all []string
		for _, one := range admin.send("GET", "/api/groups", nil).want(http.StatusOK).decode()["groups"].([]any) {
			group := one.(object)
			encoded, _ := json.Marshal(group["access"])
			all = append(all, fmt.Sprint(group["group"], " ", group["role"], " ", group["role_from_environment"], " ", strings.Count(string(encoded), "connection_id")))
		}
		return strings.Join(all, ", ")
	}
	inApp := admin.mapGroup("oidc", "writers", "viewer", grants{shop: access.View})
	start(map[string]string{"writers": "editor", "cn=a,ou=b": "viewer"})
	if got := list(); got != "cn=a,ou=b viewer true 0, writers editor true 1" {
		t.Errorf("groups = %s", got)
	}
	admin.send("PUT", inApp, mappingBody("viewer", nil)).wantError(http.StatusConflict, "role_from_environment")
	admin.send("DELETE", inApp, nil).wantError(http.StatusConflict, "role_from_environment")
	admin.send("PUT", inApp, mappingBody("editor", grants{shop: access.SQL})).want(http.StatusOK)

	id := admin.create("ada@example.com", server.RoleViewer)
	ended := a.signsIn(in("eve@example.com", "writers")).send("GET", "/api/account", nil).decode()["id"].(string)
	a.signsIn(in("ada@example.com", "writers"))
	a.wantRole("from the environment", id, "editor")
	start(nil)
	a.wantRole("without the variable", id, "viewer")
	a.wantRole("an account of the group", ended, "viewer, inactive")
	if a.level(id, shop) != access.View {
		t.Errorf("the level is %s", a.level(id, shop))
	}
	// Access that nobody can confirm any more ends too, and comes back with the provider.
	source := a.methods.Providers[0].Groups
	a.methods.Providers[0].Groups = config.Groups{}
	if err := a.ApplyGroupSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
	if a.level(id, shop) != access.None {
		t.Error("the access goes on although groups are not read any more")
	}
	a.methods.Providers[0].Groups = source
	a.signsIn(in("ada@example.com", "writers"))
	if a.level(id, shop) != access.View {
		t.Error("the access does not come back")
	}
}

func TestMappingsThatAreRefused(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	shop := a.connection("Shop", access.None)
	admin.mapGroup("oidc", "taken", "viewer", nil)
	missing := "11111111-1111-4111-8111-111111111111"
	one := func(id string, level any) []object { return []object{{"connection_id": id, "access": level}} }
	for name, test := range map[string]struct {
		body   object
		status int
		code   string
	}{
		"a provider without groups": {object{"provider": "google", "group": "a", "role": "viewer"}, 422, "invalid_provider"},
		"nothing":                   {object{"provider": "oidc", "group": "a"}, 422, "invalid_role"},
		"no such role":              {object{"provider": "oidc", "group": "a", "role": "king"}, 422, "invalid_role"},
		"no name":                   {object{"provider": "oidc", "group": "", "role": "viewer"}, 422, "invalid_group"},
		"a long name":               {object{"provider": "oidc", "group": strings.Repeat("é", 501), "role": "viewer"}, 422, "invalid_group"},
		"a line break":              {object{"provider": "oidc", "group": "a\nb", "role": "viewer"}, 422, "invalid_group"},
		"a zero":                    {object{"provider": "oidc", "group": "a\x00b", "role": "viewer"}, 422, "invalid_group"},
		"what cannot be read":       {object{"provider": "oidc", "group": "a\uFFFDb", "role": "viewer"}, 422, "invalid_group"},
		"a space at the end":        {object{"provider": "oidc", "group": "a ", "role": "viewer"}, 422, "invalid_group"},
		"twice":                     {object{"provider": "oidc", "group": "taken", "role": "viewer"}, 409, "group_taken"},
		"no access":                 {object{"provider": "oidc", "group": "a", "access": one(shop, "none")}, 422, "invalid_access"},
		"a connection twice":        {object{"provider": "oidc", "group": "a", "access": append(one(shop, "view"), one(strings.ToUpper(shop), "sql")...)}, 422, "invalid_access"},
		"no connection":             {object{"provider": "oidc", "group": "a", "access": one(missing, "view")}, 404, "not_found"},
	} {
		if got := admin.send("POST", "/api/groups", test.body); got.Code != test.status || got.errorCode() != test.code {
			t.Errorf("%s: %d %s", name, got.Code, got.Body)
		}
	}
	admin.mapGroup("oidc", strings.Repeat("é", 500), "viewer", nil)
	admin.mapGroup("oidc", `<script>alert("1")</script>; DROP TABLE users`, "viewer", nil)
	for _, method := range []string{"PUT", "DELETE"} {
		for _, id := range []string{missing, "x"} {
			admin.send(method, "/api/groups/"+id, mappingBody("viewer", nil)).wantError(http.StatusNotFound, "not_found")
		}
	}
	a.exec("INSERT INTO plotgres.group_mappings (provider, group_name, role) SELECT 'oidc', 'group ' || i, 'viewer' FROM generate_series(1, $1) i", maxMappings)
	admin.send("POST", "/api/groups", object{"provider": "oidc", "group": "a", "role": "viewer"}).wantError(http.StatusConflict, "too_many_groups")
	// Microsoft sends identifiers.
	a.methods.Providers[1].Groups.Identifiers = true
	admin.send("POST", "/api/groups", object{"provider": "saml", "group": "Admins", "role": "viewer"}).wantError(http.StatusUnprocessableEntity, "invalid_group")
}
