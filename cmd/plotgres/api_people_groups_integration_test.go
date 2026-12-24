//go:build integration

package main

import (
	"crypto/rand"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/server"
)

// leavePeopleGroups takes someone out of every group that was made in Plotgres.
const leavePeopleGroups = "DELETE FROM plotgres.people_group_members WHERE user_id = $1"

func (a *api) peopleGroup(name string) string {
	a.t.Helper()
	return "/api/people-groups/" + a.admin.send("POST", "/api/people-groups", object{"name": name}).want(http.StatusCreated).id()
}

// inPeopleGroup gives someone a level through a new group that is made in Plotgres, and returns the address of the group.
func (a *api) inPeopleGroup(connection string, p *person, level access.Level) string {
	a.t.Helper()
	group := a.peopleGroup(rand.Text())
	a.admin.send("PUT", group+"/connections/"+connection, object{"access": level}).want(http.StatusNoContent)
	a.admin.send("POST", group+"/members", object{"user_ids": []string{p.id}}).want(http.StatusNoContent)
	return group
}

// waysOutOfPeopleGroups are how access from such a group can end.
func waysOutOfPeopleGroups(a *api) map[string]func(p *person, connection, group string) {
	return map[string]func(p *person, connection, group string){
		"taken out": func(p *person, _, group string) {
			a.admin.send("DELETE", group+"/members/"+p.id, nil).want(http.StatusNoContent)
		},
		"deleted": func(_ *person, _, group string) { a.admin.send("DELETE", group, nil).want(http.StatusNoContent) },
		"gives nothing": func(_ *person, connection, group string) {
			a.admin.send("DELETE", group+"/connections/"+connection, nil).want(http.StatusNoContent)
		},
	}
}

// events are those about groups that were made in Plotgres, in short.
func (a *api) events() []string {
	a.t.Helper()
	return strings.Split(scan[string](a.t, a.metadata, `SELECT coalesce(string_agg(line, E'\n' ORDER BY occurred_at), '') FROM (
		SELECT e.occurred_at, concat_ws(' ', e.action, e.target_name, 'on ' || e.connection_name,
			(SELECT string_agg(c.field || ':' || coalesce(c.old_value, '-') || '>' || coalesce(c.new_value, '-'), ' ' ORDER BY c.position) FROM plotgres.audit_event_changes c WHERE c.event_id = e.id)) AS line
		FROM plotgres.audit_events e WHERE e.action LIKE 'people_group%') described`), "\n")
}

func TestGroupsOfPeople(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	shop, stock := a.connection("name", "Shop"), a.connection("name", "Stock", "default_access", "view")
	bo, cy := a.person("Bo", server.RoleEditor), a.person("Cy", server.RoleViewer)
	levels := func(p *person) string {
		var all []string
		for _, item := range p.send("GET", "/api/connections", nil).want(http.StatusOK).decode()["connections"].([]any) {
			all = append(all, fmt.Sprint(item.(object)["name"], ":", item.(object)["access"]))
		}
		return strings.Join(all, " ")
	}
	wantLevels := func(when, forBo, forCy string) {
		t.Helper()
		if gotBo, gotCy := levels(bo), levels(cy); gotBo != forBo || gotCy != forCy {
			t.Errorf("%s: Bo has %q and Cy %q, want %q and %q", when, gotBo, gotCy, forBo, forCy)
		}
	}
	group := a.peopleGroup(" Sales ")
	a.admin.send("POST", "/api/people-groups", object{"name": "SALES"}).wantError(http.StatusConflict, "name_taken")
	wantLevels("before", "Stock:view", "Stock:view")
	a.admin.send("POST", group+"/members", object{"user_ids": []string{bo.id, cy.id}}).want(http.StatusNoContent)
	a.admin.send("PUT", group+"/connections/"+shop, object{"access": "sql"}).want(http.StatusNoContent)
	wantLevels("in the group", "Shop:sql Stock:view", "Shop:view Stock:view")

	// The same once more changes nothing, and is no event.
	before := len(a.events())
	a.admin.send("POST", group+"/members", object{"user_ids": []string{bo.id}}).want(http.StatusNoContent)
	a.admin.send("PUT", group+"/connections/"+shop, object{"access": "sql"}).want(http.StatusNoContent)
	a.admin.send("PATCH", group, object{"name": "Sales"}).want(http.StatusNoContent)
	if after := a.events(); len(after) != before {
		t.Errorf("events after nothing changed: %q", after)
	}

	// A group never takes anything away, and an exception by hand takes nothing from it.
	a.grant(shop, bo, access.None)
	a.grant(stock, bo, access.SQL)
	a.admin.send("PUT", group+"/connections/"+stock, object{"access": "explore"}).want(http.StatusNoContent)
	wantLevels("with exceptions", "Shop:sql Stock:sql", "Shop:view Stock:view")
	// Of two groups, the higher level counts.
	second := a.peopleGroup("Analysts")
	a.admin.send("POST", second+"/members", object{"user_ids": []string{bo.id}}).want(http.StatusNoContent)
	a.admin.send("PUT", second+"/connections/"+shop, object{"access": "view"}).want(http.StatusNoContent)
	wantLevels("in two groups", "Shop:sql Stock:sql", "Shop:view Stock:view")
	a.admin.send("PUT", group+"/connections/"+shop, object{"access": "explore"}).want(http.StatusNoContent)
	wantLevels("with a lower level", "Shop:explore Stock:sql", "Shop:view Stock:view")

	shown := a.admin.send("GET", group, nil).want(http.StatusOK).decode()
	people, gives := shown["people"].([]any), shown["access"].([]any)
	if shown["name"] != "Sales" || shown["members"] != 2.0 || len(people) != 2 || people[0].(object)["name"] != "Bo" || people[1].(object)["role"] != "viewer" ||
		len(gives) != 2 || gives[0].(object)["name"] != "Shop" || gives[0].(object)["access"] != "explore" {
		t.Errorf("the group is %v", shown)
	}
	listed := a.admin.send("GET", "/api/people-groups", nil).want(http.StatusOK).decode()["groups"].([]any)
	if len(listed) != 2 || listed[0].(object)["name"] != "Analysts" || listed[1].(object)["members"] != 2.0 || len(listed[1].(object)["access"].([]any)) != 2 {
		t.Errorf("the list is %v", listed)
	}

	a.admin.send("PATCH", group, object{"name": "Selling"}).want(http.StatusNoContent)
	a.admin.send("PATCH", group, object{"name": "analysts"}).wantError(http.StatusConflict, "name_taken")
	a.admin.send("DELETE", group+"/members/"+cy.id, nil).want(http.StatusNoContent)
	a.admin.send("DELETE", group+"/members/"+cy.id, nil).wantError(http.StatusNotFound, "not_found")
	wantLevels("without Cy", "Shop:explore Stock:sql", "Stock:view")
	a.admin.send("DELETE", group+"/connections/"+stock, nil).want(http.StatusNoContent)
	a.admin.send("DELETE", group+"/connections/"+stock, nil).wantError(http.StatusNotFound, "not_found")
	a.admin.send("DELETE", group, nil).want(http.StatusNoContent)
	a.admin.send("GET", group, nil).wantError(http.StatusNotFound, "not_found")
	wantLevels("without the group", "Shop:view Stock:sql", "Stock:view")

	// Whoever lost something by the deletion is named too.
	want := []string{
		"people_group_renamed Selling group:Sales>Selling",
		"people_group_member_removed Cy group:Selling>-",
		"people_group_access_changed Selling on Stock access:explore>-",
		"people_group_access_changed Selling on Shop access:explore>-",
		"people_group_member_removed Bo group:Selling>-",
		"people_group_deleted Selling",
	}
	got := a.events()
	if got[0] != "people_group_created Sales" || !slices.Equal(got[len(got)-len(want):], want) {
		t.Errorf("the events are %q, want at the end %q", got, want)
	}
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.audit_events WHERE action LIKE 'people_group%' AND actor_id IS DISTINCT FROM $1", a.admin.id); n != 0 {
		t.Errorf("%d events do not say who did it", n)
	}
	// A connection that is gone leaves the group as it is.
	a.admin.send("DELETE", "/api/connections/"+shop, nil).want(http.StatusNoContent)
	if left := a.admin.send("GET", second, nil).want(http.StatusOK).decode(); left["members"] != 1.0 || len(left["access"].([]any)) != 0 {
		t.Errorf("after the deletion of the connection, the group is %v", left)
	}
}

func TestGroupsOfPeopleAreRefused(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	connection, bo := a.connection(), a.person("Bo", server.RoleEditor)
	group := a.peopleGroup("Sales")
	for _, name := range []string{"", "  ", "a\nb", strings.Repeat("a", 101)} {
		a.admin.send("POST", "/api/people-groups", object{"name": name}).wantError(http.StatusUnprocessableEntity, "invalid_name")
		a.admin.send("PATCH", group, object{"name": name}).wantError(http.StatusUnprocessableEntity, "invalid_name")
	}
	for _, ids := range [][]string{nil, {"x"}, {bo.id, strings.ToUpper(bo.id)}, make([]string, 1001)} {
		a.admin.send("POST", group+"/members", object{"user_ids": ids}).wantError(http.StatusUnprocessableEntity, "invalid_user_ids")
	}
	// All of them or nobody.
	a.admin.send("POST", group+"/members", object{"user_ids": []string{bo.id, missingID}}).wantError(http.StatusNotFound, "not_found")
	for _, level := range []string{"", "none", "admin"} {
		a.admin.send("PUT", group+"/connections/"+connection, object{"access": level}).wantError(http.StatusUnprocessableEntity, "invalid_access")
	}
	a.admin.send("PUT", group+"/connections/"+missingID, object{"access": "view"}).wantError(http.StatusNotFound, "not_found")
	a.admin.send("GET", "/api/users/"+missingID+"/groups", nil).wantError(http.StatusNotFound, "not_found")
	if shown := a.admin.send("GET", group, nil).want(http.StatusOK).decode(); shown["members"] != 0.0 || len(shown["access"].([]any)) != 0 {
		t.Errorf("the group is %v", shown)
	}
}

// Both kinds of groups are on the pages of a person and of a connection, which say what cannot be changed here.
func TestPagesNameBothKindsOfGroups(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withGroups)
	connection, person := a.connection(), a.person("Person", server.RoleEditor)
	outside := strings.TrimPrefix(a.inGroup(connection, person, access.View), "/api/groups/")
	here := strings.TrimPrefix(a.inPeopleGroup(connection, person, access.Explore), "/api/people-groups/")
	a.admin.send("POST", a.peopleGroup("Gives nothing")+"/members", object{"user_ids": []string{person.id}}).want(http.StatusNoContent)
	empty := a.peopleGroup("Has nobody")
	a.admin.send("PUT", empty+"/connections/"+connection, object{"access": "sql"}).want(http.StatusNoContent)

	describe := func(items any) string {
		byID := map[string]string{outside: "outside", here: "here"}
		all := map[string]bool{}
		for _, item := range items.([]any) {
			one := item.(object)
			name := byID[one["id"].(string)]
			if name == "" {
				name = one["group"].(string)
			}
			all[fmt.Sprint(name, " ", one["provider"], " ", one["access"])] = true
		}
		return fmt.Sprint(all)
	}
	of := a.admin.send("GET", "/api/users/"+person.id+"/connections", nil).want(http.StatusOK).decode()["connections"].([]any)[0].(object)
	if got, want := describe(of["groups"]), "map[here <nil> explore:true outside oidc view:true]"; of["access"] != "explore" || got != want {
		t.Errorf("the page of the user gets %v", of)
	}
	on := a.admin.send("GET", "/api/connections/"+connection+"/grants", nil).want(http.StatusOK).decode()
	if got, want := describe(on["groups"]), "map[Has nobody <nil> sql:true here <nil> explore:true outside oidc view:true]"; got != want {
		t.Errorf("the page of the connection has the groups %s, want %s", got, want)
	}
	if got, want := describe(on["members"]), "map[here <nil> explore:true outside oidc view:true]"; got != want {
		t.Errorf("the page of the connection has the members %s, want %s", got, want)
	}
	if got, want := describe(a.admin.send("GET", "/api/users/"+person.id+"/groups", nil).want(http.StatusOK).decode()["groups"]),
		"map[Gives nothing <nil> <nil>:true here <nil> <nil>:true outside oidc <nil>:true]"; got != want {
		t.Errorf("the person is in %s, want %s", got, want)
	}
	// Somebody with two accounts at the provider is there once.
	a.exec("INSERT INTO plotgres.user_identities (user_id, issuer, subject, groups_read_at) VALUES ($1, 'https://other.test', 'x', now())", person.id)
	a.exec("INSERT INTO plotgres.identity_groups SELECT id, $2 FROM plotgres.user_identities WHERE user_id = $1 ON CONFLICT DO NOTHING", person.id, outside)
	shown := a.admin.send("GET", "/api/groups/"+outside, nil).want(http.StatusOK).decode()
	if people := shown["people"].([]any); shown["members"] != 1.0 || len(people) != 1 || people[0].(object)["id"] != person.id {
		t.Errorf("the group at the provider is %v", shown)
	}
	a.admin.send("GET", "/api/groups/"+here, nil).wantError(http.StatusNotFound, "not_found")
}

// No sign-in decides about a group that was made here, so none ends it, and it pauses no token.
func TestSignInsDoNotConcernGroupsOfPeople(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withGroups, tokensOn)
	connection := a.connection()
	member := a.person("Member", server.RoleEditor)
	a.admin.send("PUT", "/api/users/"+member.id+"/password", object{"password": passwordOfMembers}).want(http.StatusNoContent)
	member = member.again("again " + member.id)
	a.exec("INSERT INTO plotgres.user_identities (user_id, issuer, subject) VALUES ($1, 'https://issuer.test', $1::uuid::text)", member.id)
	group := a.inPeopleGroup(connection, member, access.SQL)
	token := member.issue("Program", allScopes...)
	a.admin.send("PUT", "/api/group-settings", object{"session_hours": 1}).want(http.StatusNoContent)
	check := func(when string, status int) {
		t.Helper()
		if got := token.send("POST", "/api/v1/connections/"+connection+"/run", object{"sql": "SELECT 1"}); got.status != status {
			t.Errorf("%s: the token gets %d, want %d: %s", when, got.status, status, got.body)
		}
	}
	member.signsInWithPassword()
	check("after a password", http.StatusOK)
	member.comesBack(auth.Groups{})
	check("after a sign-in without groups", http.StatusOK)
	a.exec("UPDATE plotgres.users SET last_sign_in_at = now() - interval '300 days', groups_confirmed_at = NULL WHERE id = $1", member.id)
	check("long after the last sign-in", http.StatusOK)
	member.send("POST", "/api/connections/"+connection+"/run", object{"sql": "SELECT 1"}).want(http.StatusOK)
	a.admin.send("DELETE", group+"/members/"+member.id, nil).want(http.StatusNoContent)
	check("out of the group", http.StatusNotFound)
}

// What a program runs ends too.
func TestATokenLosesWhatAGroupOfPeopleGave(t *testing.T) {
	t.Parallel()
	a := newAPI(t, tokensOn)
	a.work()
	for how, end := range waysOutOfPeopleGroups(a) {
		connection, member := a.connection(), a.person("Member", server.RoleEditor)
		group := a.inPeopleGroup(connection, member, access.SQL)
		token := member.issue("Program", allScopes...)
		done := make(chan answer, 1)
		go func() {
			done <- token.send("POST", "/api/v1/connections/"+connection+"/run", object{"sql": endless})
		}()
		a.awaitActive(1)
		end(member, connection, group)
		select {
		case got := <-done:
			if got.status < 400 {
				t.Errorf("%s: what ran gets %d: %s", how, got.status, got.body)
			}
		case <-time.After(20 * time.Second):
			t.Errorf("%s: what ran goes on", how)
		}
		a.awaitActive(0)
		if listed := token.send("GET", "/api/v1/connections", nil).want(http.StatusOK).decode()["connections"].([]any); len(listed) != 0 {
			t.Errorf("%s: the token still has %v", how, listed)
		}
	}
}

// Whoever takes something away with a group hears that it is done only once nothing is written with it any more.
func TestTheEndOfAGroupWaitsForWhatIsBeingWritten(t *testing.T) {
	t.Parallel()
	a := newAPI(t)
	second := connectLike(t, a.metadata)
	for _, lock := range []string{
		"SELECT FROM plotgres.users WHERE id = $1 AND $2::uuid IS NOT NULL FOR SHARE",       // as each change of a person
		"SELECT FROM plotgres.connections WHERE id = $2 AND $1::uuid IS NOT NULL FOR SHARE", // as a result of a schedule
	} {
		for how, end := range map[string]func(p *person, connection, group string) answer{
			"taken out": func(p *person, _, group string) answer { return a.admin.send("DELETE", group+"/members/"+p.id, nil) },
			"deleted":   func(_ *person, _, group string) answer { return a.admin.send("DELETE", group, nil) },
			"gives nothing": func(_ *person, connection, group string) answer {
				return a.admin.send("DELETE", group+"/connections/"+connection, nil)
			},
			"gives less": func(_ *person, connection, group string) answer {
				return a.admin.send("PUT", group+"/connections/"+connection, object{"access": "view"})
			},
		} {
			connection, bo := a.connection(), a.person("Bo", server.RoleEditor)
			group := a.inPeopleGroup(connection, bo, access.SQL)
			tx, err := second.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(t.Context(), lock, bo.id, connection); err != nil {
				t.Fatal(err)
			}
			done := make(chan answer, 1)
			go func() { done <- end(bo, connection, group) }()
			a.await("an answer or a wait", func() bool {
				return len(done) > 0 || scan[bool](t, a.metadata, `SELECT EXISTS (SELECT FROM pg_stat_activity
					WHERE datname = current_database() AND wait_event_type = 'Lock')`)
			})
			if len(done) > 0 {
				t.Errorf("%s: it did not wait for %s", how, lock)
			}
			if err := tx.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			(<-done).want(http.StatusNoContent)
		}
	}
}
