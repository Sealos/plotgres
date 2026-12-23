//go:build integration

package auth

import (
	"context"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// identity returns the address of the identity of a user at a provider.
func (a *app) identity(user, issuer string) (path string) {
	a.t.Helper()
	err := a.db.QueryRow(a.t.Context(), "SELECT '/api/users/' || user_id || '/identities/' || id FROM plotgres.user_identities WHERE user_id = $1 AND issuer = $2", user, issuer).Scan(&path)
	if err != nil {
		a.t.Fatal(err)
	}
	return path
}

func (a *app) start() {
	a.t.Helper()
	if err := a.ApplyGroupSettings(a.t.Context()); err != nil {
		a.t.Fatal(err)
	}
}

// Access and roles from groups last only as long as sign-ins confirm them. There is no time limit here.
func TestASignInThatDoesNotConfirmGroupsEndsThem(t *testing.T) {
	t.Parallel()
	const email = "ada@example.com"
	for name, signIn := range map[string]func(a *app){
		"a password": func(a *app) { a.signedIn(email, passwordOf(email)) },
		"another provider with groups": func(a *app) {
			a.signsIn(inOther(email, "others"))
		},
		"another provider that does not answer": func(a *app) { a.signsIn(unknown(inOther(email))) },
		"another provider without groups": func(a *app) {
			a.methods.Providers[1].Groups = config.Groups{}
			p := inOther(email)
			p.Groups = nil
			a.signsIn(p)
		},
		"an instance that does not read groups": func(a *app) {
			before := a.methods.Providers
			a.methods.Providers = providers()
			p := in(email)
			p.Groups = nil
			a.signsIn(p)
			a.methods.Providers = before
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, admin := groupApp(t)
			shop := a.connection("Shop", access.None)
			admin.mapGroup("oidc", "writers", "editor", grants{shop: access.SQL})
			admin.mapGroup("oidc", "readers", "viewer", nil)
			id := admin.create(email, server.RoleViewer)
			a.exec("INSERT INTO plotgres.user_identities (user_id, issuer, subject, domain) VALUES ($1, $2, $3, 'example.com')", id, otherIssuer, email)
			// More than once: whoever uses both ways in turn gets it back each time.
			for range 2 {
				open := a.signsIn(in(email, "writers"))
				a.wantRole("in the group", id, "editor")
				if got := a.level(id, shop); got != access.SQL {
					t.Fatalf("in the group, the level is %s", got)
				}
				signIn(a)
				a.wantRole("after the other sign-in", id, "viewer")
				if got := a.level(id, shop); got != access.None {
					t.Errorf("after the other sign-in, the level is %s", got)
				}
				// The session goes on, with less.
				if role := open.send("GET", "/api/account", nil).want(http.StatusOK).decode()["role"]; role != "viewer" {
					t.Errorf("in the session that was open, the role is %v", role)
				}
			}
			// It gives nobody a higher role.
			admin.send("PATCH", "/api/users/"+id, object{"role": "administrator"}).want(http.StatusOK)
			a.signsIn(in(email, "readers"))
			signIn(a)
			a.wantRole("a lower role", id, "viewer, held by oidc")
			a.signsIn(in(email))
			a.wantRole("the provider says that they left", id, "administrator")
		})
	}
}

// What cannot be read stays, without a limit by default, but only for the provider of that sign-in.
func TestUnknownGroupsStayUntilAnotherSignIn(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	admin.mapGroup("oidc", "writers", "editor", nil)
	id := admin.create("ada@example.com", server.RoleViewer)
	a.signsIn(in("ada@example.com", "writers"))
	a.exec("UPDATE plotgres.user_identities SET groups_read_at = groups_read_at - interval '10 years'")
	a.signsIn(unknown(in("ada@example.com")))
	a.wantRole("not known for years", id, "editor")
	a.signedIn("ada@example.com", passwordOf("ada@example.com"))
	a.wantRole("a password", id, "viewer")
	a.signsIn(unknown(in("ada@example.com")))
	a.wantRole("not known again", id, "viewer")
}

// Otherwise somebody could keep what groups gave for ever, without a sign-in.
func TestANewPasswordDoesNotMakeAccessFromGroupsLonger(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	group := admin.mapGroup("oidc", "writers", "editor", nil)
	id := admin.create("ada@example.com", server.RoleViewer)
	days := func() (days int) {
		t.Helper()
		if err := a.db.QueryRow(t.Context(), "SELECT round(extract(epoch FROM max(expires_at) - now()) / 86400)::int FROM plotgres.sessions WHERE user_id = $1", id).Scan(&days); err != nil {
			t.Fatal(err)
		}
		return days
	}
	password := passwordOf("ada@example.com")
	change := func(c *client, next string) {
		t.Helper()
		c.send("PUT", "/api/account/password", object{"current_password": password, "new_password": next}).want(http.StatusNoContent)
		password = next
	}
	const older = "UPDATE plotgres.sessions SET created_at = created_at - interval '20 days', expires_at = expires_at - interval '20 days' WHERE user_id = $1"
	ada := a.signsIn(in("ada@example.com", "writers"))
	a.exec(older, id)
	a.exec("UPDATE plotgres.users SET last_sign_in_at = now() - interval '20 days' WHERE id = $1", id)
	signIn := func() (days int) {
		t.Helper()
		if err := a.db.QueryRow(t.Context(), "SELECT round(extract(epoch FROM now() - last_sign_in_at) / 86400)::int FROM plotgres.users WHERE id = $1", id).Scan(&days); err != nil {
			t.Fatal(err)
		}
		return days
	}
	change(ada, "the second password")
	if got := signIn(); got != 20 { // Otherwise the tokens that they make next would last longer.
		t.Errorf("the last sign-in was %d days ago", got)
	}
	if got := days(); got != 10 || !ada.works() {
		t.Errorf("the session lasts %d days", got)
	}
	// Also if an administrator removed the group since.
	ada = a.signsIn(in("ada@example.com", "writers"))
	admin.send("DELETE", group, nil).want(http.StatusNoContent)
	a.exec("UPDATE plotgres.users SET last_sign_in_at = now() - interval '20 days' WHERE id = $1", id)
	change(ada, "another password")
	if got := signIn(); got != 20 {
		t.Errorf("without the group, the last sign-in was %d days ago", got)
	}
	ada = a.signedIn("ada@example.com", password)
	a.exec(older, id)
	change(ada, "the third password")
	if got := days(); got != 30 {
		t.Errorf("without groups, the session lasts %d days", got)
	}
}

func TestAnAccountFromAGroupEndsWithAnotherSignIn(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	admin.mapGroup("oidc", "writers", "editor", nil)
	ada := a.signsIn(in("ada@example.com", "writers"))
	id := ada.send("GET", "/api/account", nil).decode()["id"].(string)
	a.exec("UPDATE plotgres.users SET connect_by_email = true WHERE id = $1", id)
	if _, answer := a.comeBack(inOther("ada@example.com")); answer.errorCode() != "no_group" {
		t.Errorf("the answer is %s", answer.Body)
	}
	a.wantRole("only the other provider", id, "viewer, inactive")
	if ada.works() {
		t.Error("the other session goes on")
	}
	a.signsIn(in("ada@example.com", "writers"))
	a.wantRole("back at the first one", id, "editor")
}

// The last administrator stays also then, and loses the role once there is another one.
func TestThePasswordOfTheLastAdministratorFromAGroup(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	admin.mapGroup("oidc", "bosses", "administrator", nil)
	id := admin.create("ada@example.com", server.RoleViewer)
	a.signsIn(in("ada@example.com", "bosses"))
	a.exec("UPDATE plotgres.users SET active = false WHERE email = $1", adminEmail)
	a.signedIn("ada@example.com", passwordOf("ada@example.com"))
	a.wantRole("nobody else", id, "administrator, held by last_administrator")
	a.exec("UPDATE plotgres.users SET active = true WHERE email = $1", adminEmail)
	a.signedIn("ada@example.com", passwordOf("ada@example.com"))
	a.wantRole("somebody else", id, "viewer")
}

// An older hold with a higher role must not raise the role when a lower one is held too.
func TestTheLowestOfSeveralHoldsCounts(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	admin.mapGroup("saml", "writers", "editor", nil)
	admin.mapGroup("oidc", "readers", "viewer", nil)
	admin.mapGroup("oidc", "writers", "editor", nil)
	id := admin.create("ada@example.com", server.RoleAdministrator)
	a.exec("INSERT INTO plotgres.user_identities (user_id, issuer, subject, domain) VALUES ($1, $2, 'ada@example.com', 'example.com')", id, otherIssuer)
	password := func() { a.signedIn("ada@example.com", passwordOf("ada@example.com")) }
	a.signsIn(inOther("ada@example.com", "writers"))
	password()
	a.wantRole("one hold", id, "editor, held by saml")
	a.signsIn(in("ada@example.com", "readers"))
	a.wantRole("a lower role", id, "viewer")
	password()
	a.wantRole("two holds", id, "viewer, held by oidc")
	// Of the groups of one identity, the highest one counted before, and does now.
	a.signsIn(in("ada@example.com", "readers", "writers"))
	password()
	a.wantRole("two groups of one identity", id, "editor, held by oidc")
}

func TestChangingAGroupSettlesThoseWhoAreHeld(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	group := admin.mapGroup("oidc", "readers", "viewer", nil)
	id := admin.create("ada@example.com", server.RoleEditor)
	a.signsIn(in("ada@example.com", "readers"))
	admin.send("DELETE", a.identity(id, issuer), nil).want(http.StatusNoContent)
	a.wantRole("disconnected", id, "viewer, held by oidc")
	admin.send("DELETE", group, nil).want(http.StatusNoContent)
	a.wantRole("the group is gone", id, "editor")
	if body := admin.userBody(id); body["role_by_hand"] != nil {
		t.Errorf("the user is %v", body)
	}

	group = admin.mapGroup("oidc", "writers", "editor", nil)
	bob := admin.create("bob@example.com", server.RoleAdministrator)
	a.signsIn(in("bob@example.com", "writers"))
	a.signedIn("bob@example.com", passwordOf("bob@example.com"))
	a.wantRole("a password", bob, "editor, held by oidc")
	admin.send("PUT", group, mappingBody("viewer", nil)).want(http.StatusOK)
	a.wantRole("the group gives less", bob, "viewer, held by oidc")
}

func TestRolesStayLowWhenGroupsAreNotReadAnyMore(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	a.methods.Providers[0].Groups.Roles = map[string]string{"readers": "viewer"}
	a.start()
	admin.mapGroup("oidc", "visitors", "viewer", nil)
	ada, bob := admin.create("ada@example.com", server.RoleAdministrator), admin.create("bob@example.com", server.RoleEditor)
	a.signsIn(in("ada@example.com", "visitors"))
	a.signsIn(in("bob@example.com", "readers"))
	source := a.methods.Providers[0].Groups
	a.methods.Providers[0].Groups = config.Groups{} // Without the claim, the roles have to go too.
	for range 2 {
		a.start()
		a.wantRole("not read any more", ada, "viewer, held by oidc")
		a.wantRole("not read any more, a role of the environment", bob, "viewer, held by oidc")
	}
	// Then the environment does not decide about the group either.
	var readers string
	for _, one := range admin.send("GET", "/api/groups", nil).want(http.StatusOK).decode()["groups"].([]any) {
		group := one.(object)
		if group["role_from_environment"] != false {
			t.Errorf("group = %v", group)
		}
		if group["group"] == "readers" {
			readers = "/api/groups/" + group["id"].(string)
		}
	}
	if changed := admin.send("PUT", readers, mappingBody("editor", nil)).want(http.StatusOK).decode(); changed["role_from_environment"] != false {
		t.Errorf("the group is %v", changed)
	}
	a.wantRole("an administrator changed the group", bob, "editor")
	admin.send("PATCH", "/api/users/"+ada, object{"role": "administrator"}).want(http.StatusOK)
	a.start()
	a.wantRole("chosen by hand", ada, "administrator")

	// It works as before once they are read again.
	a.methods.Providers[0].Groups = source
	a.start()
	a.signsIn(in("bob@example.com", "readers"))
	a.wantRole("read again", bob, "viewer")
}

// Another instance can read groups that this one does not.
func TestInstancesWithOtherSettingsRaiseNoRole(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	admin.mapGroup("oidc", "readers", "viewer", nil)
	id := admin.create("ada@example.com", server.RoleAdministrator)
	ada := a.signsIn(in("ada@example.com", "readers"))
	ada.connects(id, inOther("ada@example.com"))
	a.methods.Providers[0].Groups = config.Groups{}
	admin.send("DELETE", a.identity(id, otherIssuer), nil).want(http.StatusNoContent)
	a.wantRole("the other one does not read them", id, "viewer, held by oidc")
}

func TestARoleForAKeptAdministrator(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	admin.mapGroup("oidc", "bosses", "administrator", nil)
	admin.mapGroup("oidc", "readers", "viewer", nil)
	for _, role := range []string{"viewer", "editor"} {
		email := role + "@example.com"
		id := a.signsIn(in(email, "bosses")).send("GET", "/api/account", nil).decode()["id"].(string)
		a.exec("UPDATE plotgres.users SET active = false WHERE email = $1", adminEmail)
		a.signsIn(in(email))
		a.wantRole("kept", id, "administrator, held by last_administrator")
		a.exec("UPDATE plotgres.users SET active = true WHERE email = $1", adminEmail)
		answer := admin.send("PATCH", "/api/users/"+id, object{"role": role}).want(http.StatusOK).decode()
		if answer["role"] != role || answer["active"] != true || answer["group_account"] != nil || answer["role_held"] != nil || answer["role_by_hand"] != nil {
			t.Errorf("the answer is %v", answer)
		}
		a.signsIn(in(email))
		a.wantRole("chosen by hand", id, role)
	}

	// While a group gives another role, it is that one or a refusal, and never a third one.
	id := a.signsIn(in("eve@example.com", "bosses")).send("GET", "/api/account", nil).decode()["id"].(string)
	a.exec("UPDATE plotgres.users SET active = false WHERE email = $1", adminEmail)
	a.signsIn(in("eve@example.com", "readers"))
	a.exec("UPDATE plotgres.users SET active = true WHERE email = $1", adminEmail)
	admin.send("PATCH", "/api/users/"+id, object{"role": "editor"}).wantError(http.StatusConflict, "role_from_group")
	a.wantRole("refused", id, "administrator, held by last_administrator")
	admin.send("PATCH", "/api/users/"+id, object{"role": "viewer"}).want(http.StatusOK)
	a.wantRole("the role of the group", id, "viewer")
}

func TestProblemsEndWhenGroupsAreNotReadAnyMore(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	id := admin.create("ada@example.com", server.RoleViewer)
	unread := func() int {
		t.Helper()
		problem := admin.send("GET", "/api/users/"+id+"/identities", nil).decode()["identities"].([]any)[0].(object)["groups_problem"]
		listed := len(admin.send("GET", "/api/groups", nil).decode()["unread"].([]any))
		if (problem != nil) != (listed == 1) {
			t.Errorf("the page of the user says %v, and the settings name %d", problem, listed)
		}
		return listed
	}
	source := a.methods.Providers[0].Groups
	for _, mapped := range []bool{false, true} {
		if mapped {
			a.methods.Providers[0].Groups = source
			admin.mapGroup("oidc", "readers", "viewer", nil)
		}
		for how, end := range map[string]func(){
			"a start": a.start,
			"a sign-in": func() {
				p := in("ada@example.com")
				p.Groups = nil
				a.signsIn(p)
			},
			"a password": func() { a.signedIn("ada@example.com", passwordOf("ada@example.com")) },
		} {
			a.methods.Providers[0].Groups = source
			a.signsIn(unknown(in("ada@example.com")))
			a.start()
			if unread() != 1 {
				t.Errorf("%s: nobody is told", how)
			}
			a.methods.Providers[0].Groups = config.Groups{}
			end()
			if unread() != 0 {
				t.Errorf("%s: it still says that the groups could not be read", how)
			}
		}
	}
}

// A sign-in through a provider that is almost done must not leave its groups to one with a password
// that ends after it.
func TestAPasswordWaitsForGroupsThatAreBeingStored(t *testing.T) {
	t.Parallel()
	a, admin := groupApp(t)
	admin.mapGroup("oidc", "writers", "editor", nil)
	id := admin.create("ada@example.com", server.RoleViewer)
	a.connect(id, issuer)
	person := in("ada@example.com", "writers")
	person.Subject = id
	done := make(chan response, 1)
	err := store.InTx(t.Context(), a.db, func(tx pgx.Tx) error {
		ctx := t.Context()
		user, err := a.findPerson(ctx, tx, person, "Example Inc.", true)
		if err != nil {
			return err
		}
		if _, err := a.applyGroups(ctx, tx, &user, person, signsIn); err != nil {
			return err
		}
		go func() { done <- a.client().signIn("ada@example.com", passwordOf("ada@example.com")) }()
		eventually(t, "the password waits", func() bool {
			var waiting bool
			err := a.db.QueryRow(context.WithoutCancel(ctx), "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')").Scan(&waiting)
			return err == nil && waiting
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	(<-done).want(http.StatusOK)
	a.wantRole("the password came last", id, "viewer")
}

// The kept role ends at the next sign-in also if nothing else about groups is left.
func TestAKeptRoleEndsWithoutAnyGroups(t *testing.T) {
	t.Parallel()
	for how, end := range map[string]func(a *app){
		"a start": func(a *app) { a.start() },
		"a sign-in": func(a *app) {
			p := in("ada@example.com")
			p.Groups = nil
			a.signsIn(p)
		},
	} {
		a, admin := groupApp(t)
		group := admin.mapGroup("oidc", "bosses", "administrator", nil)
		id := admin.create("ada@example.com", server.RoleViewer)
		a.signsIn(in("ada@example.com", "bosses"))
		a.exec("UPDATE plotgres.users SET active = false WHERE email = $1", adminEmail)
		a.signsIn(in("ada@example.com"))
		a.exec("UPDATE plotgres.users SET active = true WHERE email = $1", adminEmail)
		admin = a.signedIn(adminEmail, adminPassword)
		admin.send("DELETE", group, nil).want(http.StatusNoContent)
		a.wantRole("kept", id, "administrator, held by last_administrator")
		a.methods.Providers = providers()
		end(a)
		a.wantRole(how, id, "viewer")
	}
}

// Someone who has less after a sign-in with a password sees why in their account, until they use the provider again.
func TestTheAccountSaysWhatAPasswordEnded(t *testing.T) {
	t.Parallel()
	const email = "ada@example.com"
	a, admin := groupApp(t)
	shop := a.connection("Shop", access.None)
	admin.mapGroup("oidc", "writers", "editor", nil)
	admin.mapGroup("oidc", "sellers", nil, grants{shop: access.View})
	admin.mapGroup("oidc", "readers", "viewer", nil)
	id := admin.create(email, server.RoleViewer)
	says := func(when string, want bool) {
		t.Helper()
		body := a.signedIn(email, passwordOf(email)).send("GET", "/api/account/identities", nil).want(http.StatusOK).decode()
		if got := body["identities"].([]any)[0].(object)["groups_ended_by_password"]; got != want {
			t.Errorf("%s: %v, want %v", when, got, want)
		}
	}
	a.signsIn(in(email))
	says("nothing from a group", false)
	a.signsIn(in(email, "writers"))
	says("a role", true)
	says("another sign-in with the password", true)
	a.signsIn(in(email))
	says("the provider says that they left", false)
	a.signsIn(in(email, "sellers"))
	says("access", true)
	a.signsIn(unknown(in(email)))
	says("the provider did not name the groups", false)
	admin.send("PATCH", "/api/users/"+id, object{"role": "editor"}).want(http.StatusOK)
	a.signsIn(in(email, "readers"))
	says("a lower role, which stays", false)
	a.signsIn(in(email, "sellers"))
	says("access again", true)
	// Nothing is lost if as much is given by hand.
	admin.send("PATCH", "/api/users/"+id, object{"role": "editor"}).want(http.StatusOK)
	a.exec("INSERT INTO plotgres.connection_grants (connection_id, user_id, access) VALUES ($1, $2, 'sql')", shop, id)
	a.signsIn(in(email, "sellers"))
	says("the same by hand", false)
	a.exec("DELETE FROM plotgres.connection_grants")
	a.signsIn(in(email, "sellers"))
	says("access once more", true)
	before := a.methods.Providers
	a.methods.Providers = providers()
	says("groups are not read any more", false)
	a.methods.Providers = before
	says("they are read again", true)
}

// Whoever is only kept as the last administrator loses nothing when the groups from before change.
func TestAKeptAdministratorCanChangeGroups(t *testing.T) {
	t.Parallel()
	const email = "ada@example.com"
	a, admin := groupApp(t)
	bosses := admin.mapGroup("oidc", "bosses", "administrator", nil)
	writers := admin.mapGroup("oidc", "writers", "editor", nil)
	readers := admin.mapGroup("oidc", "readers", "viewer", nil)
	id := admin.create(email, server.RoleViewer)
	ada := a.signsIn(in(email, "bosses", "writers", "readers"))
	a.exec("UPDATE plotgres.users SET active = false WHERE email = $1", adminEmail)
	ada.send("DELETE", bosses, nil).wantError(http.StatusConflict, "last_administrator") // This would take it.

	ada = a.signedIn(email, passwordOf(email))
	const kept = "administrator, held by last_administrator"
	a.wantRole("after a password", id, kept)
	ada.send("PUT", writers, mappingBody("viewer", nil)).want(http.StatusOK)
	ada.send("DELETE", readers, nil).want(http.StatusNoContent)
	a.wantRole("other groups changed", id, kept)
	ada.send("DELETE", a.identity(id, issuer), nil).want(http.StatusNoContent)
	a.wantRole("the provider is disconnected", id, kept)
	a.signedIn(email, passwordOf(email)).send("DELETE", bosses, nil).want(http.StatusNoContent)
	a.wantRole("the group is gone", id, kept)
}

// An administrator chooses a role also where the groups that hold another one are not read.
func TestChoosingARoleWhereGroupsAreNotRead(t *testing.T) {
	t.Parallel()
	const email = "ada@example.com"
	a, admin := groupApp(t)
	admin.mapGroup("oidc", "readers", "viewer", nil)
	id := admin.create(email, server.RoleEditor)
	forGood := func(want bool) {
		t.Helper()
		if got := admin.userBody(id)["role_held_for_good"]; got != want {
			t.Errorf("role_held_for_good = %v, want %v", got, want)
		}
	}
	a.signsIn(in(email, "readers"))
	a.signedIn(email, passwordOf(email))
	a.wantRole("after a password", id, "viewer, held by oidc")
	forGood(false)
	a.signsIn(in(email, "readers"))

	// Another instance stored the group. This one holds the role at the next occasion.
	source := a.methods.Providers[0].Groups
	a.methods.Providers[0].Groups = config.Groups{}
	if err := store.InTx(t.Context(), a.db, func(tx pgx.Tx) error {
		return a.settleRoles(t.Context(), tx, []string{id}, false, recordByNobody(t.Context(), tx))
	}); err != nil {
		t.Fatal(err)
	}
	a.wantRole("not read here", id, "viewer, held by oidc")
	forGood(true)
	a.methods.Providers[0].Groups = source
	forGood(false) // On the other instance.
	a.methods.Providers[0].Groups, a.methods.Providers[0].Issuers[0].URL = source, "https://new.test"
	a.start()
	a.wantRole("another issuer", id, "viewer, held by oidc")
	forGood(true)
	a.methods.Providers[0].Groups, a.methods.Providers[0].Issuers[0].URL = config.Groups{}, issuer
	// The first one ends the hold. Also the role that they have already can be chosen.
	for _, role := range []string{"editor", "editor", "viewer", "administrator"} {
		admin.send("PATCH", "/api/users/"+id, object{"role": role}).want(http.StatusOK)
		a.wantRole("chosen", id, role)
	}
	a.methods.Providers[0].Groups = source
	a.signsIn(in(email, "readers"))
	a.wantRole("the group is confirmed again", id, "viewer")
}
