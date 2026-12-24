//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

// leaveGroups is what a sign-in does if the provider names no group any more.
const leaveGroups = "DELETE FROM plotgres.identity_groups WHERE identity_id IN (SELECT id FROM plotgres.user_identities WHERE user_id = $1)"

func withGroups(c *config.Config) {
	c.SignIn.Providers = append(c.SignIn.Providers, config.OpenIDProvider{ID: config.OpenID, Name: "Example Inc.", Issuer: "https://issuer.test", ClientID: "a",
		Groups: config.Groups{Source: "groups"}})
}

// inGroup gives someone a level through a new group, as a sign-in does, and returns the
// address of the group.
func (a *api) inGroup(connection string, p *person, level access.Level) string {
	a.t.Helper()
	a.exec("INSERT INTO plotgres.user_identities (user_id, issuer, subject, groups_read_at) VALUES ($1, 'https://issuer.test', $2, now()) ON CONFLICT DO NOTHING", p.id, p.id)
	group := scan[string](a.t, a.metadata, "INSERT INTO plotgres.group_mappings (provider, group_name) VALUES ('oidc', $1) RETURNING id::text", rand.Text())
	a.exec("INSERT INTO plotgres.group_mapping_access VALUES ($1, $2, $3)", group, connection, level)
	a.exec("INSERT INTO plotgres.identity_groups SELECT id, $2 FROM plotgres.user_identities WHERE user_id = $1", p.id, group)
	return "/api/groups/" + group
}

// waysOut are how access from a group can end.
func waysOut(a *api) map[string]func(p *person, connection, group string) {
	return map[string]func(p *person, connection, group string){
		"left":    func(p *person, _, _ string) { a.exec(leaveGroups, p.id) },
		"removed": func(_ *person, _, group string) { a.admin.send("DELETE", group, nil).want(http.StatusNoContent) },
		"changed": func(_ *person, _, group string) {
			a.admin.send("PUT", group, object{"role": "viewer", "access": []object{}}).want(http.StatusOK)
		},
		"disconnected": func(p *person, _, _ string) {
			identity := scan[string](a.t, a.metadata, "SELECT id::text FROM plotgres.user_identities WHERE user_id = $1", p.id)
			a.admin.send("DELETE", "/api/users/"+p.id+"/identities/"+identity, nil).want(http.StatusNoContent)
		},
	}
}

// aGroup is a kind of group: how somebody gets into a new one, and how what it gives can end.
type aGroup struct {
	in  func(connection string, p *person, level access.Level) string
	out map[string]func(p *person, connection, group string)
}

func bothKinds(a *api) map[string]aGroup {
	return map[string]aGroup{"at a provider": {a.inGroup, waysOut(a)}, "made here": {a.inPeopleGroup, waysOutOfPeopleGroups(a)}}
}

func TestWhatRunsEndsWithTheGroup(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withGroups)
	a.work()
	b := a.another()
	b.work()
	for name, kind := range bothKinds(a) {
		for how, end := range kind.out {
			for _, path := range []string{"run", "export"} {
				person, connection := a.person("Person", server.RoleEditor), a.connection()
				group := kind.in(connection, person, access.SQL)
				response := person.at(b).start(t.Context(), "POST", "/api/connections/"+connection+"/"+path, object{"sql": "SELECT repeat('x', 9000), pg_sleep(0.05) FROM generate_series(1, 1000)"})
				if response.StatusCode != http.StatusOK {
					t.Fatalf("%s, %s: status %d", name, how, response.StatusCode)
				}
				a.awaitActive(1)
				end(person, connection, group)
				_, _ = io.Copy(io.Discard, response.Body) // An export just breaks off.
				a.awaitActive(0)
				a.await("the outcome", func() bool {
					return scan[string](t, a.metadata, "SELECT status FROM plotgres.executions WHERE user_id = $1", person.id) == "canceled"
				})
			}
		}
	}
}

func TestAlertsReportsAndLinksEndWithTheGroup(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(mail), withGroups, publicLinksOn)
	for name, kind := range bothKinds(a) {
		for how, end := range kind.out {
			connection := a.connection()
			question := a.question(connection, "SELECT 1 AS n")
			board := a.dashboard(cardFor(question))["id"].(string)
			person := a.person("Person", server.RoleEditor)
			group := kind.in(connection, person, access.View)
			alert := person.alert(question, alertWhen(object{"kind": "rows"}))
			if got := a.check(alert); got["problem"] != nil {
				t.Fatalf("%s, %s: the check found %v", name, how, got)
			}
			report := person.report(board, weekly())
			link, _ := person.share(board, object{})
			if _, cards := link.cards(); len(cards) != 1 {
				t.Fatalf("%s, %s: the link shows %v", name, how, cards)
			}
			end(person, connection, group)
			if got := a.check(alert); got["problem"] == nil {
				t.Errorf("%s, %s: the alert goes on: %v", name, how, got)
			}
			if run := a.deliver(report); run["problem"] == nil {
				t.Errorf("%s, %s: the report goes on: %v", name, how, run)
			}
			link.send("GET", "/api/public/dashboard", nil).wantError(http.StatusNotFound, "link_not_found")
		}
	}
}

// Administrators see what is by hand, what is the default and what comes from a group.
func TestPagesSayWhereAccessComesFrom(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withGroups)
	connection := a.connection("default_access", "view")
	person := a.person("Person", server.RoleEditor)
	group := strings.TrimPrefix(a.inGroup(connection, person, access.SQL), "/api/groups/")
	// Another account of theirs, as with two tenants of Microsoft, is still the same person.
	a.exec("INSERT INTO plotgres.user_identities (user_id, issuer, subject, groups_read_at) VALUES ($1, 'https://other.test', $2, now())", person.id, person.id)
	a.exec("INSERT INTO plotgres.identity_groups SELECT id, $2 FROM plotgres.user_identities WHERE user_id = $1 ON CONFLICT DO NOTHING", person.id, group)
	a.grant(connection, person, access.Explore)

	of := a.admin.send("GET", "/api/users/"+person.id+"/connections", nil).want(http.StatusOK).decode()["connections"].([]any)[0].(object)
	groups := of["groups"].([]any)
	if of["default_access"] != "view" || of["grant"] != "explore" || of["access"] != "sql" || len(groups) != 1 || groups[0].(object)["id"] != group || groups[0].(object)["provider"] != "oidc" || groups[0].(object)["access"] != "sql" {
		t.Errorf("the page of the user gets %v", of)
	}
	on := a.admin.send("GET", "/api/connections/"+connection+"/grants", nil).want(http.StatusOK).decode()
	members := on["members"].([]any)
	if len(on["grants"].([]any)) != 1 || len(on["groups"].([]any)) != 1 || len(members) != 1 || members[0].(object)["user_id"] != person.id || members[0].(object)["access"] != "sql" || members[0].(object)["active"] != true {
		t.Errorf("the page of the connection gets %v", on)
	}
	a.exec("UPDATE plotgres.users SET active = false WHERE id = $1", person.id)
	members = a.admin.send("GET", "/api/connections/"+connection+"/grants", nil).want(http.StatusOK).decode()["members"].([]any)
	if len(members) != 1 || members[0].(object)["active"] != false {
		t.Errorf("after a deactivation, the page of the connection gets %v", members)
	}
}

func TestStartAppliesTheSettingsForGroups(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withGroups, func(c *config.Config) { c.SignIn.Providers[0].Groups.Roles = map[string]string{"writers": "editor"} })
	if err := a.modules.authentication.ApplyGroupSettings(context.Background()); err != nil {
		t.Fatal(err)
	}
	groups := a.admin.send("GET", "/api/groups", nil).want(http.StatusOK).decode()["groups"].([]any)
	if len(groups) != 1 || groups[0].(object)["group"] != "writers" || groups[0].(object)["role_from_environment"] != true {
		t.Errorf("groups = %v", groups)
	}
}
