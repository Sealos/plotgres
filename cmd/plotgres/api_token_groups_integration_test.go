//go:build integration

package main

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/server"
)

// pauseWithGroups makes the last sign-in too old for the tokens of somebody who has a password, but also something
// from a group.
const pauseWithGroups = "UPDATE plotgres.users SET last_sign_in_at = now() - interval '31 days' WHERE id = $1"

// comesBack signs a person in through the provider of withGroups, which names these groups.
func (p *person) comesBack(groups auth.Groups) {
	p.a.t.Helper()
	groups.At = time.Now()
	who := auth.Person{Issuer: "https://issuer.test", Subject: p.id, ProviderID: "oidc", Groups: &groups}
	srv, err := server.New(server.Options{Logger: slog.New(slog.DiscardHandler), Routes: []server.Route{
		{Method: "POST", Path: "/api/complete", Access: server.Public, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p.a.modules.authentication.SignInFrom(w, r, "Example Inc.", func(context.Context) (auth.Person, error) { return who, nil })
		})},
	}})
	if err != nil {
		p.a.t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/complete", nil)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusOK || len(w.Result().Cookies()) != 1 {
		p.a.t.Fatalf("the sign-in gets %d: %s", w.Code, w.Body)
	}
}

const passwordOfMembers = "a long enough password"

// member is a viewer with a password, whom a new group makes an editor who can run SQL.
func (a *api) member(connection string) (p *person, group string) {
	a.t.Helper()
	p = a.person("Member", server.RoleViewer)
	a.admin.send("PUT", "/api/users/"+p.id+"/password", object{"password": passwordOfMembers}).want(http.StatusNoContent)
	p = p.again("again " + p.id)
	group = a.inGroup(connection, p, access.SQL)
	a.admin.send("PUT", group, object{"role": "editor", "access": []object{{"connection_id": connection, "access": "sql"}}}).want(http.StatusOK)
	a.exec("UPDATE plotgres.users SET last_sign_in_at = now() WHERE id = $1", p.id)
	// Whole seconds, as after a sign-in. Otherwise the next answer of the provider can seem to be older.
	a.exec("UPDATE plotgres.user_identities SET groups_read_at = date_trunc('second', groups_read_at) WHERE user_id = $1", p.id)
	return p, group
}

func (p *person) signsInWithPassword() {
	p.a.t.Helper()
	p.a.nobody().send("POST", "/api/session", object{"email": p.email, "password": passwordOfMembers}).want(http.StatusOK)
}

func TestATokenLosesWhatTheGroupGave(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withGroups, tokensOn)
	a.work()
	ways := waysOut(a)
	ways["left"] = func(p *person, _, _ string) { p.comesBack(auth.Groups{}) }
	ways["a password"] = func(p *person, _, _ string) { p.signsInWithPassword() }
	for how, end := range ways {
		t.Run(how, func(t *testing.T) {
			connection := a.connection()
			member, group := a.member(connection)
			token := member.issue("Program", allScopes...)
			run := "/api/v1/connections/" + connection + "/run"
			token.send("POST", run, object{"sql": "SELECT 1"}).want(http.StatusOK)
			done := make(chan answer, 1)
			go func() { done <- token.send("POST", run, object{"sql": endless}) }()
			a.awaitActive(1)
			if how == "left" { // The access from the group is enough to go on.
				time.Sleep(2500 * time.Millisecond) // More than two rounds of looking.
				select {
				case got := <-done:
					t.Fatalf("it ended before the group: %d %s", got.status, got.body)
				default:
				}
			}
			end(member, connection, group)
			select {
			case got := <-done:
				if got.status < 400 {
					t.Errorf("what ran gets %d: %s", got.status, got.body)
				}
			case <-time.After(20 * time.Second):
				t.Error("what ran goes on")
			}
			a.awaitActive(0)

			if how == "disconnected" { // By an administrator, which ends all tokens.
				token.send("GET", "/api/v1/connections", nil).wantError(http.StatusUnauthorized, "invalid_token")
				return
			}
			if listed := token.send("GET", "/api/v1/connections", nil).want(http.StatusOK).decode()["connections"].([]any); len(listed) != 0 {
				t.Errorf("the token still has %v", listed)
			}
			token.send("POST", run, object{"sql": "SELECT 1"}).wantError(http.StatusForbidden, "forbidden")
			// Not only the access: with a grant by hand, the role is still too low.
			a.grant(connection, member, access.SQL)
			token.send("POST", run, object{"sql": "SELECT 1"}).wantError(http.StatusForbidden, "forbidden")
		})
	}
}

// Attack: leave the company, where only the provider hears of it, and keep what a group gave with a token. A password
// makes no difference: whoever used it for the last sign-in has nothing from groups.
func TestTokensOfPeopleWithGroupsPause(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withGroups, tokensOn)
	a.work()
	connection := a.connection()
	for name, hasPassword := range map[string]bool{"with a password": true, "without a password": false} {
		t.Run(name, func(t *testing.T) {
			member, _ := a.member(connection)
			token := member.issue("Program", allScopes...)
			if !hasPassword {
				a.exec("UPDATE plotgres.users SET password_hash = NULL WHERE id = $1", member.id)
			}
			signedIn := func(ago string) {
				a.exec("UPDATE plotgres.users SET last_sign_in_at = now() - $2::interval WHERE id = $1", member.id, ago)
			}
			confirmed := func(ago string) {
				a.exec("UPDATE plotgres.user_identities SET groups_read_at = now() - $2::interval WHERE user_id = $1", member.id, ago)
			}
			settings := func(days int, hours any) {
				t.Helper()
				a.admin.send("PUT", "/api/api-settings", object{"sign_in_days": days}).want(http.StatusOK)
				a.admin.send("PUT", "/api/group-settings", object{"session_hours": hours}).want(http.StatusNoContent)
			}
			check := func(when string, paused bool) {
				t.Helper()
				got := token.send("GET", "/api/v1/connections", nil)
				if want := map[bool]int{true: http.StatusUnauthorized, false: http.StatusOK}[paused]; got.status != want {
					t.Errorf("%s: %d, want %d: %s", when, got.status, want, got.body)
				} else if paused {
					got.wantError(http.StatusUnauthorized, "token_paused")
				}
				for _, entry := range a.admin.send("GET", "/api/tokens", nil).want(http.StatusOK).decode()["tokens"].([]any) {
					if e := entry.(object); e["id"] == token.id && (e["paused"] != paused || e["has_groups"] != true) {
						t.Errorf("%s: an administrator sees %v", when, e)
					}
				}
			}
			settings(30, nil)
			confirmed("29 days")
			signedIn("29 days")
			check("before the end", false)
			signedIn("30 days")
			check("after 30 days", true)

			// A shorter time for groups counts, also if tokens never pause for other people.
			signedIn("0")
			confirmed("3 hours")
			settings(30, 4)
			check("before the end of the time for groups", false)
			confirmed("4 hours")
			check("after the time for groups", true)
			settings(0, 4)
			check("after the time for groups alone", true)
			// A longer one does not.
			settings(7, 720)
			signedIn("8 days")
			confirmed("8 days")
			check("with a longer time for groups", true)

			// What runs ends too.
			settings(30, nil)
			signedIn("0")
			confirmed("0")
			done := make(chan answer, 1)
			go func() {
				done <- token.send("POST", "/api/v1/connections/"+connection+"/run", object{"sql": endless})
			}()
			a.awaitActive(1)
			signedIn("31 days")
			a.awaitActive(0)
			<-done

			member.comesBack(auth.Groups{Problem: auth.GroupsUnavailable})
			check("after a sign-in whose groups cannot be read", false)
			signedIn("31 days")
			if hasPassword {
				// Now there is nothing left that somebody could keep.
				member.signsInWithPassword()
				signedIn("300 days")
				if listed := token.send("GET", "/api/v1/connections", nil).want(http.StatusOK).decode()["connections"].([]any); len(listed) != 0 {
					t.Errorf("after a password, the token has %v", listed)
				}
			}
		})
	}
}

// Attack: leave the company, and wait until an administrator removes the group.
func TestRemovingAGroupWakesNoToken(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withGroups, tokensOn)
	connection := a.connection()
	member, group := a.member(connection)
	token := member.issue("Program", "library:read")
	settings := func(days int, hours any) {
		a.admin.send("PUT", "/api/api-settings", object{"sign_in_days": days}).want(http.StatusOK)
		a.admin.send("PUT", "/api/group-settings", object{"session_hours": hours}).want(http.StatusNoContent)
	}
	name := scan[string](t, a.metadata, "SELECT group_name FROM plotgres.group_mappings WHERE '/api/groups/' || id = $1", group)
	member.comesBack(auth.Groups{Names: []string{name}})
	a.exec(pauseWithGroups, member.id)
	token.send("GET", "/api/v1/connections", nil).wantError(http.StatusUnauthorized, "token_paused")
	a.admin.send("DELETE", group, nil).want(http.StatusNoContent)
	token.send("GET", "/api/v1/connections", nil).wantError(http.StatusUnauthorized, "token_paused")
	// The same with the time for groups, also if tokens do not pause otherwise.
	settings(0, 4)
	token.send("GET", "/api/v1/connections", nil).want(http.StatusOK)
	a.exec("UPDATE plotgres.users SET groups_confirmed_at = now() - interval '4 hours' WHERE id = $1", member.id)
	token.send("GET", "/api/v1/connections", nil).wantError(http.StatusUnauthorized, "token_paused")
	settings(30, 4)
	// No group is left at all, and the sign-in still ends the pause for good.
	member.signsInWithPassword()
	a.exec(pauseWithGroups, member.id)
	token.send("GET", "/api/v1/connections", nil).want(http.StatusOK)
}

// Nothing that is stored about groups is about a service token, also not if someone had its identifier.
func TestAServiceTokenGetsNothingFromGroups(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withGroups, tokensOn)
	a.work()
	connection := a.connection()
	service := a.service("Service", "editor", allScopes)
	a.exec("INSERT INTO plotgres.users (id, email, name, role, last_sign_in_at) VALUES ($1, 'twin@example.com', 'Twin', 'editor', now() - interval '300 days')", service.id)
	a.inGroup(connection, &person{a: a, id: service.id}, access.SQL)
	a.inPeopleGroup(connection, &person{a: a, id: service.id}, access.SQL)
	if listed := service.send("GET", "/api/v1/connections", nil).want(http.StatusOK).decode()["connections"].([]any); len(listed) != 0 {
		t.Errorf("the service token has %v", listed)
	}
	service.send("POST", "/api/v1/connections/"+connection+"/run", object{"sql": "SELECT 1"}).wantError(http.StatusNotFound, "not_found")
	ended, err := access.Ended(t.Context(), a.metadata, map[string]access.Use{"": access.UseBy(
		server.User{ID: service.id, Token: &server.Token{ID: service.id, Service: true, AlwaysOn: true}}, access.Need{ConnectionID: connection, Level: access.View})})
	if err != nil || len(ended) != 1 {
		t.Errorf("a use without access goes on: %v, %v", ended, err)
	}
}
