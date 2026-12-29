//go:build integration

package auth

import (
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store/storetest"
)

func TestSetup(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.client()
	needed := func() any { return c.send("GET", "/api/setup", nil).want(http.StatusOK).decode()["needed"] }
	setUp := func(token, email, password string) response {
		return c.send("POST", "/api/setup", object{"token": token, "email": email, "name": " Admin ", "password": password})
	}

	setUp("", adminEmail, adminPassword).wantError(http.StatusForbidden, "invalid_setup_token")
	replaced, token := a.setupToken(), a.setupToken()
	if needed() != true {
		t.Error("setup is not needed on a new instance")
	}
	hashes := a.watchHashing(nil)
	for _, wrong := range []string{"", "x", replaced, token + "x"} {
		setUp(wrong, adminEmail, adminPassword).wantError(http.StatusForbidden, "invalid_setup_token")
	}
	if len(hashes.params) != 0 {
		t.Error("a wrong token caused hashing")
	}
	setUp(token, "nonsense", adminPassword).wantError(http.StatusUnprocessableEntity, "invalid_email")
	setUp(token, adminEmail, "short").wantError(http.StatusUnprocessableEntity, "invalid_password")

	user := setUp(" "+token+"\n", adminEmail, adminPassword).want(http.StatusCreated).decode()
	if user["role"] != "administrator" || user["name"] != "Admin" {
		t.Errorf("created %v", user)
	}
	c.send("GET", "/api/users", nil).want(http.StatusOK)

	if needed() != false {
		t.Error("setup is still needed")
	}
	setUp(token, "second@example.com", adminPassword).wantError(http.StatusConflict, "setup_complete")
	before := a.logs.String()
	if err := a.PrepareSetup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if a.logs.String() != before || a.count("instance_settings WHERE setup_token_hash IS NULL") != 1 {
		t.Error("a later start made a new token")
	}
}

func TestNoLogLevelHidesTheSetupToken(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.logger = slog.New(slog.NewJSONHandler(a.logs, &slog.HandlerOptions{Level: slog.LevelError}))
	a.setupToken()
}

func TestRacedSetupCreatesOneAdministrator(t *testing.T) {
	t.Parallel()
	databaseURL := storetest.New(t)
	apps := []*app{openApp(t, databaseURL, address.Public{}), openApp(t, databaseURL, address.Public{})}
	token := apps[0].setupToken()

	const racers = 40
	var (
		wg    sync.WaitGroup
		codes [racers]int
		start = make(chan struct{})
	)
	for i := range racers {
		wg.Go(func() {
			<-start
			codes[i] = apps[i%2].client().send("POST", "/api/setup", object{
				"token": token, "email": strings.Repeat("x", i+1) + "@example.com", "name": "Admin", "password": adminPassword,
			}).Code
		})
	}
	close(start)
	wg.Wait()

	created := 0
	for _, code := range codes {
		switch code {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
		default:
			t.Errorf("status = %d", code)
		}
	}
	if users := apps[0].count("users"); created != 1 || users != 1 {
		t.Errorf("%d requests succeeded and %d users exist, want 1 and 1", created, users)
	}
}

func TestManageUsers(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	id := admin.create("User@Example.com", server.RoleViewer)
	path := "/api/users/" + id

	admin.send("POST", "/api/users", object{"email": "USER@example.COM", "name": "Copy", "role": "viewer", "password": adminPassword}).
		wantError(http.StatusConflict, "email_taken")

	users := admin.send("GET", "/api/users", nil).want(http.StatusOK).decode()["users"].([]any)
	if len(users) != 2 {
		t.Fatalf("users = %v", users)
	}
	listed := users[1].(object)
	if listed["id"] != id || listed["email"] != "user@example.com" || listed["role"] != "viewer" || listed["active"] != true || len(listed) != 18 || listed["role_by_hand"] != nil || listed["group_account"] != nil || listed["has_identity"] != false ||
		listed["has_password"] != true || listed["last_sign_in_at"] != nil {
		t.Errorf("user = %v", listed)
	}

	user := a.signedIn("user@example.com", passwordOf("User@Example.com"))
	if listed := admin.send("GET", "/api/users", nil).decode()["users"].([]any)[1].(object); listed["last_sign_in_at"] == nil {
		t.Errorf("no sign-in is recorded: %v", listed)
	}
	user.send("GET", "/api/test/editor", nil).want(http.StatusForbidden)
	admin.send("PATCH", path, object{"role": "editor"}).want(http.StatusOK)
	user.send("GET", "/api/test/editor", nil).want(http.StatusNoContent)

	changed := admin.send("PATCH", path, object{"name": " New name "}).want(http.StatusOK).decode()
	if changed["name"] != "New name" || changed["role"] != "editor" || changed["active"] != true {
		t.Errorf("changed = %v", changed)
	}

	admin.send("PATCH", path, object{"email": " Other@Example.com "}).want(http.StatusOK)
	a.client().signIn("user@example.com", passwordOf("User@Example.com")).want(http.StatusUnauthorized)
	a.client().signIn("other@example.com", passwordOf("User@Example.com")).want(http.StatusOK)
	admin.send("PATCH", path, object{"email": "user@example.com"}).want(http.StatusOK)

	admin.send("DELETE", path+"/sessions", nil).want(http.StatusNoContent)
	user.send("GET", "/api/account", nil).want(http.StatusUnauthorized)
	user.signIn("user@example.com", passwordOf("User@Example.com")).want(http.StatusOK)

	admin.send("PUT", path+"/password", object{"password": "set by the administrator"}).want(http.StatusNoContent)
	user.send("GET", "/api/account", nil).want(http.StatusUnauthorized)
	user.signIn("user@example.com", "set by the administrator").want(http.StatusOK)

	admin.send("PATCH", path, object{"active": false}).want(http.StatusOK)
	stale := user.cookie
	user.send("GET", "/api/account", nil).want(http.StatusUnauthorized)
	user.signIn("user@example.com", "set by the administrator").want(http.StatusUnauthorized)
	admin.send("PATCH", path, object{"active": true}).want(http.StatusOK)
	user.cookie = stale
	user.send("GET", "/api/account", nil).want(http.StatusUnauthorized)
	user.signIn("user@example.com", "set by the administrator").want(http.StatusOK)
}

func TestInvalidUserChanges(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	id := admin.create("user@example.com", server.RoleViewer)
	valid := func(field string, value any) object {
		body := object{"email": "new@example.com", "name": "New", "role": "viewer", "password": adminPassword}
		body[field] = value
		return body
	}
	const invalid = http.StatusUnprocessableEntity
	tests := []struct {
		method, path string
		body         object
		status       int
		code         string
	}{
		{"POST", "/api/users", valid("email", ""), invalid, "invalid_email"},
		{"POST", "/api/users", valid("email", "a@b@example.com"), invalid, "invalid_email"},
		{"POST", "/api/users", valid("email", "Name <a@example.com>"), invalid, "invalid_email"},
		{"POST", "/api/users", valid("email", "a\x00@example.com"), invalid, "invalid_email"},
		{"POST", "/api/users", valid("email", strings.Repeat("a", 250)+"@example.com"), invalid, "invalid_email"},
		{"POST", "/api/users", valid("name", " "), invalid, "invalid_name"},
		{"POST", "/api/users", valid("name", "a\x00"), invalid, "invalid_name"},
		{"POST", "/api/users", valid("name", strings.Repeat("a", 101)), invalid, "invalid_name"},
		{"POST", "/api/users", valid("role", "owner"), invalid, "invalid_role"},
		{"POST", "/api/users", valid("role", nil), invalid, "invalid_role"},
		{"POST", "/api/users", valid("password", "eleven char"), invalid, "invalid_password"},
		{"POST", "/api/users", valid("password", strings.Repeat("a", 1001)), invalid, "invalid_password"},
		{"POST", "/api/users", valid("admin", true), http.StatusBadRequest, "invalid_json"},
		{"PATCH", "/api/users/" + id, object{"role": "owner"}, invalid, "invalid_role"},
		{"PATCH", "/api/users/" + id, object{"name": ""}, invalid, "invalid_name"},
		{"PATCH", "/api/users/" + id, object{"email": "x"}, invalid, "invalid_email"},
		{"PATCH", "/api/users/" + id, object{"email": strings.ToUpper(adminEmail)}, http.StatusConflict, "email_taken"},
		{"PATCH", "/api/users/" + id, object{"password": adminPassword}, http.StatusBadRequest, "invalid_json"},
		{"DELETE", "/api/users/00000000-0000-0000-0000-000000000000/sessions", nil, http.StatusNotFound, "not_found"},
		{"POST", "/api/users/00000000-0000-0000-0000-000000000000/password-link", object{"has_password": true}, http.StatusNotFound, "not_found"},
		{"PUT", "/api/users/" + id + "/password", object{"password": "short"}, invalid, "invalid_password"},
		{"PATCH", "/api/users/00000000-0000-0000-0000-000000000000", object{"name": "x"}, http.StatusNotFound, "not_found"},
		{"PATCH", "/api/users/nonsense", object{"name": "x"}, http.StatusNotFound, "not_found"},
		{"PUT", "/api/users/00000000-0000-0000-0000-000000000000/password", object{"password": adminPassword}, http.StatusNotFound, "not_found"},
	}
	for _, test := range tests {
		w := admin.send(test.method, test.path, test.body)
		if w.Code != test.status || w.errorCode() != test.code {
			t.Errorf("%s %s %v = %d %s, want %d %s", test.method, test.path, test.body, w.Code, w.Body, test.status, test.code)
		}
	}
	if n := a.count("users"); n != 2 {
		t.Errorf("%d users, want 2", n)
	}
}

func TestLastAdministratorStays(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	self := admin.send("GET", "/api/account", nil).decode()["id"].(string)
	inactive := admin.create("inactive@example.com", server.RoleAdministrator)
	admin.send("PATCH", "/api/users/"+inactive, object{"active": false}).want(http.StatusOK)

	// The path can write the identifier in another form.
	for _, id := range []string{self, strings.ToUpper(self), strings.ReplaceAll(self, "-", "")} {
		for _, change := range []object{{"role": "editor"}, {"role": "viewer"}, {"active": false}, {"role": "administrator", "active": false}} {
			admin.send("PATCH", "/api/users/"+id, change).wantError(http.StatusConflict, "last_administrator")
		}
	}
	admin.send("PATCH", "/api/users/"+self, object{"name": "Renamed", "role": "administrator", "active": true}).want(http.StatusOK)

	admin.send("PATCH", "/api/users/"+inactive, object{"active": true}).want(http.StatusOK)
	admin.send("PATCH", "/api/users/"+self, object{"role": "viewer"}).want(http.StatusOK)
	admin.send("GET", "/api/users", nil).want(http.StatusForbidden)
}

func TestAdministratorsCannotRemoveEachOtherAtOnce(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	first := a.administrator()
	firstID := first.send("GET", "/api/account", nil).decode()["id"].(string)
	secondID := first.create("second@example.com", server.RoleAdministrator)

	for round := range 20 {
		a.exec("UPDATE plotgres.users SET role = 'administrator', active = true")
		clients := []*client{a.signedIn(adminEmail, adminPassword), a.signedIn("second@example.com", passwordOf("second@example.com"))}
		// Each removes the other in even rounds and itself in odd ones.
		targets := []string{secondID, firstID}
		if round%2 == 1 {
			targets = []string{firstID, secondID}
		}
		change := []object{{"role": "viewer"}, {"active": false}}[round/2%2]

		var (
			wg    sync.WaitGroup
			codes [2]int
			start = make(chan struct{})
		)
		for i := range clients {
			wg.Go(func() { <-start; codes[i] = clients[i].send("PATCH", "/api/users/"+targets[i], change).Code })
		}
		close(start)
		wg.Wait()
		if n := a.count("users WHERE role = 'administrator' AND active"); n != 1 {
			t.Fatalf("round %d: %d administrators left, answers %v", round, n, codes)
		}
		// The second to remove itself is the last one. The second to remove the
		// other is no longer an administrator, or no longer signed in.
		refusals := []int{http.StatusForbidden, http.StatusUnauthorized}
		if round%2 == 1 {
			refusals = []int{http.StatusConflict}
		}
		slices.Sort(codes[:])
		if codes[0] != http.StatusOK || !slices.Contains(refusals, codes[1]) {
			t.Errorf("round %d: answers %v, want 200 and one of %v", round, codes, refusals)
		}
	}
}

// Otherwise a stolen session could replace the password without knowing it.
func TestAdministratorsChangeTheirOwnPasswordAsEveryoneElse(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	id := admin.send("GET", "/api/account", nil).decode()["id"].(string)
	for _, form := range []string{id, strings.ToUpper(id)} {
		admin.send("POST", "/api/users/"+form+"/password-link", object{"has_password": true}).wantError(http.StatusForbidden, "own_password")
		w := admin.send("PUT", "/api/users/"+form+"/password", object{"password": "a different password"})
		w.wantError(http.StatusForbidden, "own_password")
		if !strings.Contains(w.Body.String(), "/api/account/password") {
			t.Errorf("the message does not name the other route: %s", w.Body)
		}
	}
	a.client().signIn(adminEmail, adminPassword).want(http.StatusOK)
}

// Instances that start together must not log a replaced token last.
func TestNewestLoggedSetupTokenIsValid(t *testing.T) {
	t.Parallel()
	databaseURL := storetest.New(t)
	first, second := openApp(t, databaseURL, address.Public{}), openApp(t, databaseURL, address.Public{})
	logs := &safeBuffer{}
	second.logger = slog.New(slog.NewJSONHandler(logs, nil))
	done := make(chan error, 1)
	// The first instance is slow to log: the second one starts in the meantime, and
	// gets as far as it can.
	first.logger = slog.New(slog.NewJSONHandler(writerFunc(func(p []byte) (int, error) {
		go func() { done <- second.PrepareSetup(t.Context()) }()
		eventually(t, "the second instance waits or is done", func() bool {
			var waiting bool
			err := first.db.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
			return len(done) == 1 || err == nil && waiting
		})
		return logs.Write(p)
	}), nil))
	if err := first.PrepareSetup(t.Context()); err != nil {
		t.Fatal(err) // The second one may never have started.
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
	tokens := regexp.MustCompile(`"setup_token":"([^"]+)"`).FindAllStringSubmatch(logs.String(), -1)
	if len(tokens) != 2 {
		t.Fatalf("%d tokens in %s", len(tokens), logs)
	}
	if err := checkSetup(t.Context(), first.db, tokens[1][1]); err != nil {
		t.Errorf("the newest token: %v", err)
	}
}

func TestSetupTokenThatWasNotStoredIsDisowned(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	valid := a.setupToken()
	// A deferred trigger fails the commit, not the statement.
	a.exec(`CREATE FUNCTION plotgres.fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'disk full'; END $$`)
	a.exec(`CREATE CONSTRAINT TRIGGER fail AFTER UPDATE ON plotgres.instance_settings
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION plotgres.fail()`)
	if err := a.PrepareSetup(t.Context()); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("error = %v", err)
	}
	lines := strings.Split(strings.TrimSpace(a.logs.String()), "\n")
	if len(lines) != 3 || !strings.Contains(lines[1], "setup_token") || !strings.Contains(lines[2], "not valid") {
		t.Errorf("log = %s", a.logs)
	}
	if err := checkSetup(t.Context(), a.db, valid); err != nil {
		t.Errorf("the stored token: %v", err)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestAdministratorDemotedDuringARequest(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	first := a.administrator()
	id := first.create("second@example.com", server.RoleAdministrator)
	second := a.signedIn("second@example.com", passwordOf("second@example.com"))
	a.watchHashing(func() { a.exec("UPDATE plotgres.users SET role = 'viewer' WHERE id = $1", id) })
	second.send("POST", "/api/users", object{"email": "x@example.com", "name": "X", "role": "administrator", "password": adminPassword}).
		wantError(http.StatusForbidden, "forbidden")
	if n := a.count("users"); n != 2 {
		t.Errorf("%d users, want 2", n)
	}
}

func TestConstraintsRefuseInvalidRows(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	const insertUser = "INSERT INTO plotgres.users (email, name, role, password_hash) VALUES "
	a.exec(insertUser + "('a@example.com', 'A', 'viewer', '$argon2id$')")
	for name, sql := range map[string]string{
		"upper case email": insertUser + "('B@example.com', 'B', 'viewer', '$argon2id$')",
		"duplicate email":  insertUser + "('a@example.com', 'B', 'viewer', '$argon2id$')",
		"not an email":     insertUser + "('b', 'B', 'viewer', '$argon2id$')",
		"empty name":       insertUser + "('b@example.com', '', 'viewer', '$argon2id$')",
		"unknown role":     insertUser + "('b@example.com', 'B', 'owner', '$argon2id$')",
		"plain password":   insertUser + "('b@example.com', 'B', 'viewer', 'password')",
		"plain link":       "INSERT INTO plotgres.password_links (user_id, token_hash, expires_at) SELECT id, 'token', now() FROM plotgres.users",
		"plain token":      "INSERT INTO plotgres.sessions (token_hash, user_id, expires_at) SELECT 'token', id, now() + interval '1 day' FROM plotgres.users",
		"second settings":  "INSERT INTO plotgres.instance_settings DEFAULT VALUES",
		"other settings":   "INSERT INTO plotgres.instance_settings (singleton) VALUES (false)",
	} {
		if _, err := a.db.Exec(t.Context(), sql); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
