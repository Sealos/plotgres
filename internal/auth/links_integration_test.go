//go:build integration

package auth

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const chosenPassword = "chosen by the person"

// invite adds a user without a password, and returns the id and the token.
func (c *client) invite(email string, role server.Role) (id, token string) {
	c.app.t.Helper()
	user := c.send("POST", "/api/users", object{"email": email, "name": "Someone", "role": role}).want(http.StatusCreated).decode()
	if user["has_password"] != false {
		c.app.t.Errorf("invited %v", user)
	}
	return user["id"].(string), user["password_link"].(object)["token"].(string)
}

// newLink asks for a link as a page that shows the current state does.
func (c *client) newLink(id string) response {
	c.app.t.Helper()
	hasPassword := c.app.count("users WHERE password_hash IS NOT NULL AND id = '"+id+"'") == 1
	return c.send("POST", "/api/users/"+id+"/password-link", object{"has_password": hasPassword})
}

func (c *client) reset(id string) (token string) {
	c.app.t.Helper()
	return c.newLink(id).want(http.StatusCreated).decode()["token"].(string)
}

func (c *client) choose(token, password string) response {
	c.app.t.Helper()
	return c.send("POST", "/api/password-link", object{"token": token, "password": password})
}

func (c *client) check(token string) response {
	c.app.t.Helper()
	return c.send("POST", "/api/password-link/check", object{"token": token})
}

func TestChooseAPasswordWithALink(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	id, token := admin.invite("user@example.com", server.RoleViewer)

	if n := a.count("password_links WHERE expires_at BETWEEN now() + interval '23 hours' AND now() + interval '24 hours'"); n != 1 {
		t.Errorf("%d links that last a day, want 1", n)
	}
	// Without a password there is nothing to sign in with.
	hashes := a.watchHashing(nil)
	a.client().signIn("user@example.com", "").wantError(http.StatusUnauthorized, "invalid_credentials")
	if len(hashes.params) != 1 {
		t.Errorf("%d hashes, want as many as for a wrong password", len(hashes.params))
	}

	user := a.client()
	owner := user.check(token).want(http.StatusOK).decode()
	if len(owner) != 3 || owner["email"] != "user@example.com" || owner["name"] != "Someone" || owner["disconnects_providers"] != false {
		t.Errorf("the link is for %v", owner)
	}
	user.choose(token, "short").wantError(http.StatusUnprocessableEntity, "invalid_password")
	user.choose(token, chosenPassword).want(http.StatusNoContent)
	if user.cookie != nil {
		t.Error("choosing a password started a session")
	}
	user.signIn("user@example.com", chosenPassword).want(http.StatusOK)

	// Once only.
	user.check(token).wantError(http.StatusForbidden, "invalid_password_link")
	user.choose(token, "another password").wantError(http.StatusForbidden, "invalid_password_link")

	// A reset ends the password and the sessions at once, not only when it is used.
	first := admin.reset(id)
	user.send("GET", "/api/account", nil).want(http.StatusUnauthorized)
	user.signIn("user@example.com", chosenPassword).want(http.StatusUnauthorized)
	second := admin.reset(strings.ToUpper(id))
	user.choose(first, chosenPassword).wantError(http.StatusForbidden, "invalid_password_link")
	user.choose(second, "another password").want(http.StatusNoContent)
	user.signIn("user@example.com", "another password").want(http.StatusOK)
}

func TestLinksThatStoppedWorkingLookTheSame(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	tokens := map[string]string{"unknown": newToken(), "empty": ""}
	links := map[string]func(id string){
		"expired": func(id string) {
			a.exec("UPDATE plotgres.password_links SET expires_at = now() WHERE user_id = $1", id)
		},
		"deactivated": func(id string) {
			admin.send("PATCH", "/api/users/"+id, object{"active": false}).want(http.StatusOK)
		},
		"activated again": func(id string) {
			admin.send("PATCH", "/api/users/"+id, object{"active": false}).want(http.StatusOK)
			admin.send("PATCH", "/api/users/"+id, object{"active": true}).want(http.StatusOK)
		},
		"email corrected": func(id string) {
			admin.send("PATCH", "/api/users/"+id, object{"email": "right@example.com"}).want(http.StatusOK)
		},
		"role changed": func(id string) {
			admin.send("PATCH", "/api/users/"+id, object{"role": "administrator"}).want(http.StatusOK)
		},
		"password set by an administrator": func(id string) {
			admin.send("PUT", "/api/users/"+id+"/password", object{"password": adminPassword}).want(http.StatusNoContent)
		},
	}
	for name, stop := range links {
		id, token := admin.invite(strings.ReplaceAll(name, " ", "-")+"@example.com", server.RoleEditor)
		a.client().check(token).want(http.StatusOK)
		stop(id)
		tokens[name] = token
	}
	hashes := a.watchHashing(nil)
	message := ""
	for name, token := range tokens {
		for _, w := range []response{a.client().check(token), a.client().choose(token, chosenPassword)} {
			w.wantError(http.StatusForbidden, "invalid_password_link")
			got := w.decode()["error"].(object)["message"].(string)
			if message != "" && got != message {
				t.Errorf("%s: %q, others get %q", name, got, message)
			}
			message = got
		}
	}
	if len(hashes.params) != 0 {
		t.Error("an invalid link caused hashing")
	}
}

func TestALinkSurvivesChangesThatDoNotMatter(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	id, token := admin.invite("user@example.com", server.RoleViewer)
	admin.send("PATCH", "/api/users/"+id, object{"name": "Renamed", "email": " USER@example.com", "role": "viewer", "active": true}).want(http.StatusOK)
	a.client().choose(token, chosenPassword).want(http.StatusNoContent)
}

// An old page that offers to replace a lost link must not remove the password
// that the person has chosen since.
func TestANewLinkNeedsToKnowWhatItReplaces(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	id, token := admin.invite("user@example.com", server.RoleViewer)
	path := "/api/users/" + id + "/password-link"
	admin.send("POST", path, object{}).wantError(http.StatusUnprocessableEntity, "invalid_has_password")
	admin.send("POST", path, object{"has_password": true}).wantError(http.StatusConflict, "password_changed")

	a.client().choose(token, chosenPassword).want(http.StatusNoContent)
	user := a.signedIn("user@example.com", chosenPassword)
	admin.send("POST", path, object{"has_password": false}).wantError(http.StatusConflict, "password_changed")
	user.send("GET", "/api/account", nil).want(http.StatusOK)
	a.client().signIn("user@example.com", chosenPassword).want(http.StatusOK)
	admin.send("POST", path, object{"has_password": true}).want(http.StatusCreated)
}

// awaitChange waits until a request waits for a lock, or is answered.
func (a *app) awaitChange(done <-chan response) (answer *response) {
	a.t.Helper()
	eventually(a.t, "the request waits or is answered", func() bool {
		select {
		case r := <-done:
			answer = &r
			return true
		default:
		}
		return a.count(`users WHERE EXISTS (SELECT FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`) > 0
	})
	return answer
}

// A request that was accepted before its session ended must not change anything
// afterwards, such as ending the session that ended it.
func TestAnEndedSessionChangesNothing(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(c *client, id, session string) response{
		"end others": func(c *client, _, _ string) response { return c.send("DELETE", "/api/account/sessions", nil) },
		"end one": func(c *client, _, session string) response {
			return c.send("DELETE", "/api/account/sessions/"+session, nil)
		},
		"name": func(c *client, _, _ string) response {
			return c.send("PATCH", "/api/account", object{"name": "Changed"})
		},
		"password": func(c *client, _, _ string) response {
			return c.send("PUT", "/api/account/password", object{"current_password": adminPassword, "new_password": chosenPassword})
		},
		"administration": func(c *client, id, _ string) response {
			return c.send("PATCH", "/api/users/"+id, object{"name": "Changed"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newApp(t)
			stolen := a.administrator()
			owner := a.signedIn(adminEmail, adminPassword)
			id := owner.send("GET", "/api/account", nil).decode()["id"].(string)
			session := owner.send("GET", "/api/account/sessions", nil).decode()["sessions"].([]any)[0].(object)["id"].(string)

			done := make(chan response, 1)
			var early *response
			err := store.InTx(t.Context(), a.db, func(tx pgx.Tx) error {
				if err := lockUser(t.Context(), tx, id); err != nil {
					return err
				}
				go func() { done <- change(stolen, id, session) }()
				early = a.awaitChange(done)
				_, err := tx.Exec(t.Context(), "DELETE FROM plotgres.sessions WHERE id <> $1", session)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			if early == nil {
				answer := <-done
				early = &answer
			}
			early.wantError(http.StatusUnauthorized, "sign_in_required")
			owner.send("GET", "/api/account", nil).want(http.StatusOK)
			if n := a.count("users WHERE name = 'Changed'"); n != 0 {
				t.Error("the name was changed")
			}
			a.client().signIn(adminEmail, adminPassword).want(http.StatusOK)
		})
	}
}

func TestInactiveUsersGetNoLink(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	id := admin.create("user@example.com", server.RoleViewer)
	admin.send("PATCH", "/api/users/"+id, object{"active": false}).want(http.StatusOK)
	admin.newLink(id).wantError(http.StatusConflict, "user_inactive")
	// The refusal changed nothing.
	admin.send("PATCH", "/api/users/"+id, object{"active": true}).want(http.StatusOK)
	a.client().signIn("user@example.com", passwordOf("user@example.com")).want(http.StatusOK)
}

func TestALinkUsedAtOnceWorksOnce(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	id, token := admin.invite("user@example.com", server.RoleViewer)
	for range 10 {
		const racers = 8
		var (
			wg    sync.WaitGroup
			codes [racers]int
		)
		for i := range racers {
			wg.Go(func() { codes[i] = a.client().choose(token, chosenPassword).Code })
		}
		wg.Wait()
		used := 0
		for _, code := range codes {
			if code == http.StatusNoContent {
				used++
			} else if code != http.StatusForbidden {
				t.Errorf("status = %d", code)
			}
		}
		if used != 1 {
			t.Fatalf("the link worked %d times", used)
		}
		token = admin.reset(id)
	}
}

// A deactivation or a new link that comes while the password is hashed wins.
func TestALinkThatEndsWhileItIsUsed(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(admin *client, id string){
		"deactivation": func(admin *client, id string) {
			admin.send("PATCH", "/api/users/"+id, object{"active": false}).want(http.StatusOK)
		},
		"new link": func(admin *client, id string) { admin.reset(id) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newApp(t)
			admin := a.administrator()
			id, token := admin.invite("user@example.com", server.RoleViewer)
			a.watchHashing(func() { end(admin, id) })
			a.client().choose(token, chosenPassword).wantError(http.StatusForbidden, "invalid_password_link")
			if n := a.count("users WHERE password_hash IS NULL"); n != 1 {
				t.Error("the password was stored")
			}
		})
	}
}

func TestGuessingLinksIsThrottled(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	_, token := admin.invite("user@example.com", server.RoleViewer)
	a.addresses = newLimiter(3, time.Hour, time.Hour)
	c := a.client()
	c.check(token).want(http.StatusOK)
	c.check("guess").want(http.StatusForbidden)
	c.choose("guess", chosenPassword).want(http.StatusForbidden)
	c.signIn("user@example.com", "guess").want(http.StatusUnauthorized)
	c.check(token).want(http.StatusTooManyRequests)
	c.choose(token, chosenPassword).want(http.StatusTooManyRequests)
	elsewhere := &client{app: a, address: "192.0.2.2"}
	elsewhere.choose(token, chosenPassword).want(http.StatusNoContent)
}

// Otherwise nobody could administer Plotgres once the link of the other one expires.
func TestAnAdministratorWithoutPasswordDoesNotCount(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	self := admin.send("GET", "/api/account", nil).decode()["id"].(string)
	id, token := admin.invite("second@example.com", server.RoleAdministrator)
	for _, change := range []object{{"role": "viewer"}, {"active": false}} {
		admin.send("PATCH", "/api/users/"+self, change).wantError(http.StatusConflict, "last_administrator")
	}
	a.client().choose(token, chosenPassword).want(http.StatusNoContent)

	// Two administrators who reset each other at once: one of them keeps access.
	for range 10 {
		clients := []*client{a.signedIn(adminEmail, adminPassword), a.signedIn("second@example.com", chosenPassword)}
		var wg sync.WaitGroup
		for i, target := range []string{id, self} {
			wg.Go(func() { clients[i].send("POST", "/api/users/"+target+"/password-link", object{"has_password": true}) })
		}
		wg.Wait()
		if n := a.count("users WHERE password_hash IS NOT NULL"); n != 1 {
			t.Fatalf("%d administrators can sign in, want 1", n)
		}
		for email, password := range map[string]string{adminEmail: adminPassword, "second@example.com": chosenPassword} {
			hash, err := a.hasher.hash(t.Context(), password)
			if err != nil {
				t.Fatal(err)
			}
			a.exec("UPDATE plotgres.users SET password_hash = $2 WHERE email = $1", email, hash)
		}
	}
}

func TestExpiredLinksAreDeleted(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	expired, _ := admin.invite("a@example.com", server.RoleViewer)
	admin.invite("b@example.com", server.RoleViewer)
	a.exec("UPDATE plotgres.password_links SET expires_at = now() WHERE user_id = $1", expired)
	if err := a.deleteExpiredLinks(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left, wrong := a.count("password_links"), a.count("password_links WHERE expires_at <= now()"); left != 1 || wrong != 0 {
		t.Errorf("%d links left, %d of them expired", left, wrong)
	}
}

func TestOwnAccount(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	admin.create("user@example.com", server.RoleViewer)
	password := passwordOf("user@example.com")
	user, second, third := a.signedIn("user@example.com", password), a.signedIn("user@example.com", password), a.signedIn("user@example.com", password)

	changed := user.send("PATCH", "/api/account", object{"name": " New name "}).want(http.StatusOK).decode()
	if changed["name"] != "New name" || changed["role"] != "viewer" || changed["email"] != "user@example.com" {
		t.Errorf("changed = %v", changed)
	}
	for _, field := range []string{"role", "email", "active"} {
		user.send("PATCH", "/api/account", object{"name": "X", field: "administrator"}).wantError(http.StatusBadRequest, "invalid_json")
	}

	sessions := func(c *client) []any {
		return c.send("GET", "/api/account/sessions", nil).want(http.StatusOK).decode()["sessions"].([]any)
	}
	own := sessions(user)
	if len(own) != 3 || own[0].(object)["current"] != true || own[1].(object)["current"] != false || len(own[0].(object)) != 4 {
		t.Fatalf("sessions = %v", own)
	}
	// Someone else's session looks like one that does not exist.
	other := "/api/account/sessions/" + own[0].(object)["id"].(string)
	admin.send("DELETE", other, nil).wantError(http.StatusNotFound, "not_found")
	admin.send("DELETE", "/api/account/sessions/nonsense", nil).wantError(http.StatusNotFound, "not_found")
	user.send("GET", "/api/account", nil).want(http.StatusOK)

	secondID := sessions(second)[0].(object)["id"].(string)
	user.send("DELETE", "/api/account/sessions/"+secondID, nil).want(http.StatusNoContent)
	second.send("GET", "/api/account", nil).want(http.StatusUnauthorized)
	third.send("GET", "/api/account", nil).want(http.StatusOK)

	user.send("DELETE", "/api/account/sessions", nil).want(http.StatusNoContent)
	third.send("GET", "/api/account", nil).want(http.StatusUnauthorized)
	admin.send("GET", "/api/account", nil).want(http.StatusOK)
	if left := sessions(user); len(left) != 1 {
		t.Errorf("sessions = %v", left)
	}

	a.exec("INSERT INTO plotgres.sessions (token_hash, user_id, last_seen_at, expires_at) SELECT sha256('idle'), id, now() - interval '8 days', now() + interval '1 day' FROM plotgres.users WHERE role = 'viewer'")
	if left := sessions(user); len(left) != 1 {
		t.Errorf("an ended session is listed: %v", left)
	}
}
