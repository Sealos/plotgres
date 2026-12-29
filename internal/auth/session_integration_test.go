//go:build integration

package auth

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/store/storetest"
	"github.com/Sealos/plotgres/internal/testdb"
)

func TestSignInAndOut(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.administrator()

	c := a.client()
	user := c.signIn("  ADMIN@Example.com ", adminPassword).want(http.StatusOK).decode()
	if user["email"] != adminEmail || user["role"] != "administrator" || user["name"] != "Admin" || user["id"] == "" || user["theme"] == nil || len(user) != 5 {
		t.Errorf("signed in as %v", user)
	}
	if got := c.send("GET", "/api/account", nil).want(http.StatusOK).decode(); got["id"] != user["id"] || got["email"] != adminEmail {
		t.Errorf("current user = %v", got)
	}

	var stored []byte
	if err := a.db.QueryRow(t.Context(), "SELECT token_hash FROM plotgres.sessions ORDER BY created_at DESC LIMIT 1").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if string(stored) != string(hashToken(c.cookie.Value)) || len(c.cookie.Value) != 43 {
		t.Error("the stored value is not the hash of a 256-bit token")
	}

	session := *c.cookie
	c.send("DELETE", "/api/session", nil).want(http.StatusNoContent)
	if c.cookie != nil {
		t.Error("signing out left the cookie")
	}
	c.cookie = &session
	c.send("GET", "/api/account", nil).wantError(http.StatusUnauthorized, "sign_in_required")
	c.send("DELETE", "/api/session", nil).want(http.StatusNoContent)
}

func TestSigningInAgainReplacesTheSession(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.administrator()
	c.signIn(adminEmail, adminPassword).want(http.StatusOK)
	if n := a.count("sessions"); n != 1 {
		t.Errorf("%d sessions, want 1", n)
	}
	c.signIn(adminEmail, "wrong").want(http.StatusUnauthorized)
	c.send("GET", "/api/account", nil).want(http.StatusOK)
}

func TestCookieAttributes(t *testing.T) {
	t.Parallel()
	for where, want := range map[string]string{
		"":                    "__Host-plotgres_session=TOKEN; Path=/; Max-Age=2592000; HttpOnly; Secure; SameSite=Lax",
		"https://example.com": "__Host-plotgres_session=TOKEN; Path=/; Max-Age=2592000; HttpOnly; Secure; SameSite=Lax",
		// Browsers accept __Host- only for the path /.
		"https://example.com/analytics":   "__Secure-plotgres_session=TOKEN; Path=/analytics; Max-Age=2592000; HttpOnly; Secure; SameSite=Lax",
		"http://localhost:8080/analytics": "plotgres_session=TOKEN; Path=/analytics; Max-Age=2592000; HttpOnly; SameSite=Lax",
		"http://example.com:8080":         "plotgres_session=TOKEN; Path=/; Max-Age=2592000; HttpOnly; SameSite=Lax",
	} {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			public := address.Public{}
			if where != "" {
				public = address.MustParse(where)
			}
			a := openApp(t, storetest.New(t), public)
			c := a.administrator()
			w := c.signIn(adminEmail, adminPassword).want(http.StatusOK)
			if got := strings.Replace(w.Header().Get("Set-Cookie"), c.cookie.Value, "TOKEN", 1); got != want {
				t.Errorf("Set-Cookie = %q, want %q", got, want)
			}
			w = c.send("DELETE", "/api/session", nil)
			cleared := strings.NewReplacer("TOKEN", "", "Max-Age=2592000", "Max-Age=0").Replace(want)
			if got := w.Header().Get("Set-Cookie"); got != cleared {
				t.Errorf("Set-Cookie = %q, want %q", got, cleared)
			}
		})
	}
}

func TestPlainHTTPIsExplained(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.administrator()
	w := c.send("POST", "/api/session", object{"email": adminEmail, "password": adminPassword}, "Origin", "http://example.com")
	w.wantError(http.StatusForbidden, "https_required")
	if !strings.Contains(w.Body.String(), "PLOTGRES_PUBLIC_URL") || w.Header().Get("Set-Cookie") != "" {
		t.Errorf("response = %s, %v", w.Body, w.Header())
	}
}

func TestEveryStateChangingRouteRejectsOtherSites(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.administrator()
	for _, route := range a.Routes() {
		if route.Method == http.MethodGet {
			continue
		}
		path := strings.ReplaceAll(route.Path, "{id}", "00000000-0000-0000-0000-000000000000")
		c.send(route.Method, path, object{}, "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site").
			wantError(http.StatusForbidden, "cross_origin")
		c.send(route.Method, path, object{}, "Content-Type", "text/plain").
			wantError(http.StatusUnsupportedMediaType, "json_required")
	}
	c.send("GET", "/api/account", nil).want(http.StatusOK)
}

func TestSessionsEnd(t *testing.T) {
	t.Parallel()
	// Shifting the times has the effect of waiting.
	age := func(interval string) string {
		return "UPDATE plotgres.sessions SET created_at = created_at - interval '" + interval +
			"', expires_at = expires_at - interval '" + interval + "'"
	}
	idle := func(interval string) string {
		return "UPDATE plotgres.sessions SET last_seen_at = last_seen_at - interval '" + interval + "'"
	}
	tests := map[string]struct {
		change string
		valid  bool
	}{
		"just before the maximum age": {age("29 days 23 hours 59 minutes"), true},
		"after the maximum age":       {age("30 days"), false},
		"just before the idle limit":  {idle("6 days 23 hours 59 minutes"), true},
		"after the idle limit":        {idle("7 days"), false},
		"deleted":                     {"DELETE FROM plotgres.sessions", false},
		"user inactive":               {"UPDATE plotgres.users SET active = false", false},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newApp(t)
			c := a.administrator()
			a.exec(test.change)
			w := c.send("GET", "/api/account", nil)
			if test.valid {
				w.want(http.StatusOK)
			} else {
				w.wantError(http.StatusUnauthorized, "sign_in_required")
			}
		})
	}
}

func TestActivityKeepsASessionAlive(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.administrator()
	for range 3 {
		a.exec("UPDATE plotgres.sessions SET last_seen_at = last_seen_at - interval '5 days'")
		c.send("GET", "/api/account", nil).want(http.StatusOK)
	}
}

func TestFailedRefreshKeepsTheUserSignedIn(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.administrator()
	a.exec("UPDATE plotgres.sessions SET last_seen_at = last_seen_at - interval '1 day'")
	a.exec(`CREATE FUNCTION plotgres.fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'read-only'; END $$`)
	a.exec("CREATE TRIGGER fail BEFORE UPDATE ON plotgres.sessions FOR EACH ROW EXECUTE FUNCTION plotgres.fail()")
	c.send("GET", "/api/account", nil).want(http.StatusOK)
	if !strings.Contains(a.logs.String(), "read-only") {
		t.Error("the failure is not logged")
	}
}

func TestInvalidCookies(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.administrator()
	valid := c.cookie.Value
	for _, value := range []string{"", "x", valid[:42], valid + "A", newToken(), strings.Repeat("x", 10_000)} {
		c.cookie = &http.Cookie{Name: "__Host-plotgres_session", Value: value}
		c.send("GET", "/api/account", nil).wantError(http.StatusUnauthorized, "sign_in_required")
	}
	c.cookie = &http.Cookie{Name: "plotgres_session", Value: valid}
	c.send("GET", "/api/account", nil).wantError(http.StatusUnauthorized, "sign_in_required")
}

func TestCleanupDeletesOnlyEndedSessions(t *testing.T) {
	t.Parallel()
	databaseURL := storetest.New(t)
	a, b := openApp(t, databaseURL, address.Public{}), openApp(t, databaseURL, address.Public{})
	c := a.administrator()
	const ended = 2*cleanupBatch + 10
	a.exec(`INSERT INTO plotgres.sessions (token_hash, user_id, created_at, last_seen_at, expires_at)
		SELECT sha256(i::text::bytea), u.id, now() - interval '40 days',
			CASE WHEN i % 2 = 0 THEN now() ELSE now() - interval '8 days' END,
			CASE WHEN i % 2 = 0 THEN now() - interval '1 second' ELSE now() + interval '1 day' END
		FROM generate_series(1, $1::integer) i, plotgres.users u`, ended)

	var (
		wg      sync.WaitGroup
		deleted [4]int64
	)
	for i := range deleted {
		wg.Go(func() {
			var err error
			if deleted[i], err = []*app{a, b}[i%2].deleteEndedSessions(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if total := deleted[0] + deleted[1] + deleted[2] + deleted[3]; total != ended {
		t.Errorf("deleted %v, want %d in total", deleted, ended)
	}
	if n := a.count("sessions"); n != 1 {
		t.Errorf("%d sessions left, want 1", n)
	}
	c.send("GET", "/api/account", nil).want(http.StatusOK)
}

func TestCleanUpRunsAtStartAndStops(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.administrator()
	a.exec("UPDATE plotgres.sessions SET last_seen_at = now() - interval '1 year'")
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() { a.CleanUp(ctx); close(stopped) }()
	eventually(t, "the session is deleted", func() bool { return a.count("sessions") == 0 })
	cancel()
	<-stopped
}

func TestPolicies(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	clients := map[string]*client{"nobody": a.client(), "administrator": admin}
	for _, role := range []server.Role{server.RoleEditor, server.RoleViewer} {
		email := string(role) + "@example.com"
		admin.create(email, role)
		clients[string(role)] = a.signedIn(email, passwordOf(email))
	}

	const yes, unknown, no = http.StatusNoContent, http.StatusUnauthorized, http.StatusForbidden
	want := map[string]map[string]int{
		"nobody":        {"public": yes, "signed-in": unknown, "editor": unknown, "administrator": unknown},
		"viewer":        {"public": yes, "signed-in": yes, "editor": no, "administrator": no},
		"editor":        {"public": yes, "signed-in": yes, "editor": yes, "administrator": no},
		"administrator": {"public": yes, "signed-in": yes, "editor": yes, "administrator": yes},
	}
	for who, policies := range want {
		for policy, status := range policies {
			if got := clients[who].send("GET", "/api/test/"+policy, nil).Code; got != status {
				t.Errorf("%s on a %s route = %d, want %d", who, policy, got, status)
			}
		}
	}

	// The routes of this package that are not for everyone.
	for _, route := range a.Routes() {
		if route.Access == server.Public {
			continue
		}
		path := strings.ReplaceAll(route.Path, "{id}", "00000000-0000-0000-0000-000000000000")
		clients["nobody"].send(route.Method, path, object{}).wantError(http.StatusUnauthorized, "sign_in_required")
		if strings.HasPrefix(path, "/api/users") {
			clients["viewer"].send(route.Method, path, object{}).wantError(http.StatusForbidden, "forbidden")
			clients["editor"].send(route.Method, path, object{}).wantError(http.StatusForbidden, "forbidden")
		}
	}
}

func TestFailedSignInsLookTheSame(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	id := admin.create("gone@example.com", server.RoleViewer)
	admin.send("PATCH", "/api/users/"+id, object{"active": false}).want(http.StatusOK)

	attempts := map[string][2]string{
		"wrong password":    {adminEmail, "wrong password"},
		"unknown account":   {"nobody@example.com", adminPassword},
		"inactive, correct": {"gone@example.com", passwordOf("gone@example.com")},
		"not an email":      {"nonsense", adminPassword},
		"NUL in the email":  {"a\x00@example.com", adminPassword},
		"empty":             {"", ""},
	}
	var reference string
	for name, attempt := range attempts {
		hashes := a.watchHashing(nil)
		w := a.client().signIn(attempt[0], attempt[1])
		w.wantError(http.StatusUnauthorized, "invalid_credentials")
		if len(hashes.params) != 1 || hashes.params[0] != a.hasher.params {
			t.Errorf("%s: hashed with %v, want once with %v", name, hashes.params, a.hasher.params)
		}

		id := w.Header().Get("X-Request-Id")
		w.Header().Del("X-Request-Id")
		var text strings.Builder
		_ = w.Header().Write(&text)
		text.WriteString(strings.ReplaceAll(w.Body.String(), id, "ID"))
		if reference == "" {
			reference = text.String()
		}
		if text.String() != reference {
			t.Errorf("%s: response differs:\n%s\n%s", name, text.String(), reference)
		}
	}
}

func TestParallelSignInsStayWithinTheMemoryBound(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.administrator()
	// The first hashes wait for each other, so that they do run in parallel.
	var started atomic.Int32
	parallel := make(chan struct{})
	hashes := a.watchHashing(func() {
		if started.Add(1) == parallelHashes {
			close(parallel)
		}
		select {
		case <-parallel:
		case <-time.After(10 * time.Second): // Then the peak is too low.
		}
		time.Sleep(5 * time.Millisecond)
	})
	var wg sync.WaitGroup
	for i := range 50 {
		email := adminEmail
		if i%2 == 0 {
			email = "nobody@example.com"
		}
		wg.Go(func() {
			if code := a.client().signIn(email, adminPassword).Code; code != http.StatusOK && code != http.StatusUnauthorized {
				t.Errorf("status = %d", code)
			}
		})
	}
	wg.Wait()
	if len(hashes.params) != 50 || hashes.peak != parallelHashes {
		t.Errorf("%d hashes, up to %d at once; want 50 and %d", len(hashes.params), hashes.peak, parallelHashes)
	}
}

func TestSignInThrottlingByAddress(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.administrator()
	a.addresses = newLimiter(3, time.Hour, time.Hour)
	hashes := a.watchHashing(nil)

	attacker := a.client()
	for i := range 3 {
		attacker.signIn(strings.Repeat("x", i+1)+"@example.com", "guess").wantError(http.StatusUnauthorized, "invalid_credentials")
	}
	w := attacker.signIn(adminEmail, adminPassword)
	w.wantError(http.StatusTooManyRequests, "too_many_attempts")
	if got := w.Header().Get("Retry-After"); got != "3600" {
		t.Errorf("Retry-After = %q", got)
	}
	attacker.send("POST", "/api/setup", object{"token": "guess"}).wantError(http.StatusTooManyRequests, "too_many_attempts")
	if len(hashes.params) != 3 {
		t.Errorf("%d hashes: a refused attempt was hashed", len(hashes.params))
	}

	other := a.client()
	other.address = "198.51.100.1"
	other.signIn(adminEmail, adminPassword).want(http.StatusOK)
}

func TestParallelGuessesAreLimited(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.administrator()
	a.addresses = newLimiter(5, time.Hour, time.Hour)
	hashes := a.watchHashing(func() { time.Sleep(10 * time.Millisecond) })
	var wg sync.WaitGroup
	for range 3 * parallelPerAddress {
		wg.Go(func() { a.client().signIn(adminEmail, "guess") })
	}
	wg.Wait()
	if n := len(hashes.params); n < 5 || n > parallelPerAddress+5 {
		t.Errorf("%d guesses were checked, want about %d at most", n, parallelPerAddress)
	}
	a.client().signIn(adminEmail, "guess").want(http.StatusTooManyRequests)
}

func TestAttacksOnAnAccountOnlySlowItsOwnerDown(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.administrator()
	// Long compared with the time that these few cheap hashes take.
	const longest = 2 * time.Second
	a.accounts = newLimiter(2, longest/4, longest)
	var wg sync.WaitGroup
	for i := range 9 {
		wg.Go(func() {
			attacker := a.client()
			attacker.address = "198.51.100." + string(rune('1'+i))
			if code := attacker.signIn(adminEmail, "guess").Code; code != http.StatusUnauthorized {
				t.Errorf("status = %d", code)
			}
		})
	}
	defer wg.Wait()
	eventually(t, "the guesses are waiting", func() bool {
		a.accounts.mu.Lock()
		defer a.accounts.mu.Unlock()
		front := a.accounts.recent.Front()
		return front != nil && front.Value.(*attempts).failed == 9
	})

	start := time.Now()
	a.client().signIn(adminEmail, adminPassword).want(http.StatusOK)
	if waited := time.Since(start); waited < longest/2 {
		t.Errorf("signed in after %v: the account was not protected", waited)
	}
	start = time.Now()
	a.client().signIn("other@example.com", "guess").want(http.StatusUnauthorized)
	if waited := time.Since(start); waited > longest/2 {
		t.Errorf("another account waited %v", waited)
	}
}

func TestOverlappingCorrectSignInsAreNotThrottled(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.administrator()
	a.addresses = newLimiter(20, time.Second, time.Minute)
	resume := make(chan struct{})
	a.watchHashing(func() { <-resume })
	codes := make(chan int, 50)
	for range 50 {
		go func() { codes <- a.client().signIn(adminEmail, adminPassword).Code }()
	}
	// None has finished until then, so an answer is a refusal, reported below.
	eventually(t, "every attempt is in progress or refused", func() bool { return a.running(a.client().address)+len(codes) >= 50 })
	close(resume)
	for range 50 {
		if code := <-codes; code != http.StatusOK {
			t.Errorf("status = %d", code)
		}
	}
}

func TestAttemptsInProgressAreLimitedInTotal(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.administrator()
	a.attempts = make(chan struct{}, 3)
	resume := make(chan struct{})
	a.watchHashing(func() { <-resume })
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if code := a.client().signIn(adminEmail, adminPassword).Code; code != http.StatusOK {
				t.Errorf("status = %d", code)
			}
		})
	}
	eventually(t, "the attempts are in progress", func() bool { return len(a.attempts) == 3 })
	a.client().signIn(adminEmail, adminPassword).wantError(http.StatusServiceUnavailable, "busy")
	close(resume)
	wg.Wait()
	a.client().signIn(adminEmail, adminPassword).want(http.StatusOK)
	if len(a.attempts) != 0 {
		t.Errorf("%d attempts were never released", len(a.attempts))
	}
}

func TestSuccessfulSignInsAreNotThrottled(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.administrator()
	a.addresses = newLimiter(2, time.Hour, time.Hour)
	a.accounts = newLimiter(2, time.Hour, time.Hour)
	for range 10 {
		a.client().signIn(adminEmail, adminPassword).want(http.StatusOK)
	}
}

func TestChangePassword(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.administrator()
	other := a.signedIn(adminEmail, adminPassword)
	before := *c.cookie
	const newPassword = "a different password"

	change := func(current, next string) response {
		return c.send("PUT", "/api/account/password", object{"current_password": current, "new_password": next})
	}
	change("wrong", newPassword).wantError(http.StatusForbidden, "wrong_password")
	change(adminPassword, "short").wantError(http.StatusUnprocessableEntity, "invalid_password")
	other.send("GET", "/api/account", nil).want(http.StatusOK)

	change(adminPassword, newPassword).want(http.StatusNoContent)
	other.send("GET", "/api/account", nil).want(http.StatusUnauthorized)
	c.send("GET", "/api/account", nil).want(http.StatusOK)
	stolen := &client{app: a, address: "192.0.2.1", cookie: &before}
	stolen.send("GET", "/api/account", nil).want(http.StatusUnauthorized)

	a.client().signIn(adminEmail, adminPassword).want(http.StatusUnauthorized)
	a.client().signIn(adminEmail, newPassword).want(http.StatusOK)
}

func TestPasswordChangesAreThrottled(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	c := a.administrator()
	a.addresses = newLimiter(2, time.Hour, time.Hour)
	body := object{"current_password": "guess", "new_password": "a different password"}
	c.send("PUT", "/api/account/password", body).want(http.StatusForbidden)
	c.send("PUT", "/api/account/password", body).want(http.StatusForbidden)
	c.send("PUT", "/api/account/password", body).want(http.StatusTooManyRequests)
}

// A sign-in that checked the old password must not produce a session after the
// change that was meant to end them all.
func TestSignInDuringARevocation(t *testing.T) {
	t.Parallel()
	changes := map[string]func(admin *client, id string) response{
		"reset": func(admin *client, id string) response {
			return admin.send("POST", "/api/users/"+id+"/password-link", object{"has_password": true})
		},
		"password": func(admin *client, id string) response {
			return admin.send("PUT", "/api/users/"+id+"/password", object{"password": "a different password"})
		},
		"deactivation": func(admin *client, id string) response {
			return admin.send("PATCH", "/api/users/"+id, object{"active": false})
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newApp(t)
			admin := a.administrator()
			id := admin.create("user@example.com", server.RoleViewer)

			var paused atomic.Bool
			hashing, resume := make(chan struct{}), make(chan struct{})
			a.watchHashing(func() {
				// Only the sign-in, which hashes first.
				if paused.CompareAndSwap(false, true) {
					close(hashing)
					<-resume
				}
			})
			result := make(chan int)
			user := a.client()
			go func() { result <- user.signIn("user@example.com", passwordOf("user@example.com")).Code }()
			<-hashing
			if code := change(admin, id).Code; code >= 300 {
				t.Errorf("change = %d", code)
			}
			close(resume)
			if code := <-result; code != http.StatusUnauthorized {
				t.Errorf("sign-in = %d", code)
			}
			if n := a.count("sessions WHERE user_id = '" + id + "'"); n != 0 {
				t.Errorf("%d sessions survived", n)
			}

			// The other order: the session is created but not yet committed.
			admin.send("PATCH", "/api/users/"+id, object{"active": true}).want(http.StatusOK)
			admin.send("PUT", "/api/users/"+id+"/password", object{"password": passwordOf("user@example.com")}).want(http.StatusNoContent)
			var hash string
			if err := a.db.QueryRow(t.Context(), "SELECT password_hash FROM plotgres.users WHERE id = $1", id).Scan(&hash); err != nil {
				t.Fatal(err)
			}
			done := make(chan int, 1)
			err := store.InTx(t.Context(), a.db, func(tx pgx.Tx) error {
				if _, err := createSession(t.Context(), tx, id, hash, true); err != nil {
					return err
				}
				go func() { done <- change(admin, id).Code }()
				eventually(t, "the change waits for the sign-in", func() bool {
					var waiting bool
					err := a.db.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_stat_activity
						WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
					return err == nil && waiting
				})
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			<-done
			if n := a.count("sessions WHERE user_id = '" + id + "'"); n != 0 {
				t.Errorf("%d sessions survived in the other order", n)
			}
		})
	}
}

// Existing databases can have a stricter default, under which waiting for a lock
// ends in a serialization failure.
func TestDatabaseWithStricterIsolation(t *testing.T) {
	t.Parallel()
	a := openApp(t, testdb.WithParameters(t, testdb.New(t), url.Values{"default_transaction_isolation": {"repeatable read"}}), address.Public{})
	c := a.administrator()
	a.exec("UPDATE plotgres.sessions SET last_seen_at = last_seen_at - interval '1 day'")
	var wg sync.WaitGroup
	for range 20 {
		cookie := *c.cookie
		wg.Go(func() {
			if code := (&client{app: a, address: "192.0.2.1", cookie: &cookie}).send("GET", "/api/account", nil).Code; code != http.StatusOK {
				t.Errorf("status = %d", code)
			}
		})
	}
	wg.Wait()

	// Two tabs sign out at once, while a third keeps the session fresh.
	for range 10 {
		c.signIn(adminEmail, adminPassword).want(http.StatusOK)
		a.exec("UPDATE plotgres.sessions SET last_seen_at = last_seen_at - interval '1 day'")
		for _, method := range []string{"DELETE", "DELETE", "GET"} {
			cookie := *c.cookie
			wg.Go(func() {
				path := map[string]string{"DELETE": "/api/session", "GET": "/api/account"}[method]
				if code := (&client{app: a, address: "192.0.2.1", cookie: &cookie}).send(method, path, nil).Code; code >= 500 {
					t.Errorf("%s = %d", method, code)
				}
			})
		}
		wg.Wait()
	}
}

// Signing in again deletes the browser's old session, which a revocation also
// deletes.
func TestSignInAgainDuringARevocation(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	admin := a.administrator()
	id := admin.create("user@example.com", server.RoleViewer)
	for range 30 {
		admin.send("PATCH", "/api/users/"+id, object{"active": true}).want(http.StatusOK)
		user := a.signedIn("user@example.com", passwordOf("user@example.com"))
		var wg sync.WaitGroup
		wg.Go(func() {
			if code := user.signIn("user@example.com", passwordOf("user@example.com")).Code; code >= 500 {
				t.Errorf("sign-in = %d", code)
			}
		})
		wg.Go(func() {
			// Its transaction starts at about the same time as the other one's,
			// which first computes a hash.
			_ = a.hasher.verifyNothing(t.Context(), "")
			if code := admin.send("PATCH", "/api/users/"+id, object{"active": false}).Code; code != http.StatusOK {
				t.Errorf("deactivation = %d", code)
			}
		})
		wg.Wait()
		if n := a.count("sessions WHERE user_id = '" + id + "'"); n != 0 {
			t.Fatalf("%d sessions survived", n)
		}
	}
}

func TestSecurityEventsAreLoggedWithoutSecrets(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	token := a.setupToken()
	before := len(a.logs.String())
	c := a.client()
	c.send("POST", "/api/setup", object{"token": "secret-guess", "email": adminEmail, "name": "Admin", "password": adminPassword}).want(http.StatusForbidden)
	c.send("POST", "/api/setup", object{"token": token, "email": adminEmail, "name": "Admin", "password": adminPassword}).want(http.StatusCreated)
	id := c.create("user@example.com", server.RoleViewer)
	user := a.signedIn("user@example.com", passwordOf("user@example.com"))
	user.send("GET", "/api/users", nil).want(http.StatusForbidden)
	a.client().signIn("stranger@example.com", "secret-password").want(http.StatusUnauthorized)
	a.client().signIn(adminEmail, "secret-password").want(http.StatusUnauthorized)
	c.send("PATCH", "/api/users/"+id, object{"role": "editor"}).want(http.StatusOK)
	c.send("PUT", "/api/users/"+id+"/password", object{"password": "secret-password"}).want(http.StatusNoContent)
	link := c.send("POST", "/api/users/"+id+"/password-link", object{"has_password": true}).want(http.StatusCreated).decode()["token"].(string)
	c.send("POST", "/api/password-link", object{"token": "secret-guess", "password": "secret-password"}).want(http.StatusForbidden)
	c.send("POST", "/api/password-link/check", object{"token": link}).want(http.StatusOK)
	c.send("POST", "/api/password-link", object{"token": link, "password": "secret-password"}).want(http.StatusNoContent)
	c.send("DELETE", "/api/users/"+id+"/sessions", nil).want(http.StatusNoContent)
	c.send("PATCH", "/api/account", object{"name": "secret-name"}).want(http.StatusOK)
	c.send("DELETE", "/api/account/sessions", nil).want(http.StatusNoContent)
	c.send("PUT", "/api/account/password", object{"current_password": "secret-wrong", "new_password": "secret-password"}).want(http.StatusForbidden)
	c.send("PUT", "/api/account/password", object{"current_password": adminPassword, "new_password": "secret-password"}).want(http.StatusNoContent)
	self := c.send("GET", "/api/account", nil).decode()["id"].(string)
	c.send("PATCH", "/api/users/"+self, object{"active": false}).wantError(http.StatusConflict, "last_administrator")
	session := c.cookie.Value
	c.send("DELETE", "/api/session", nil).want(http.StatusNoContent)

	if n := a.count("audit_events WHERE action = 'setup_completed' AND actor_name = 'Admin'"); n != 1 {
		t.Errorf("%d events of the setup", n)
	}
	logs := a.logs.String()[before:]
	for _, event := range []string{
		"setup refused: wrong token", "setup completed", "user created", "signed in", "access denied", "sign-in failed", "user updated",
		"password set by an administrator", "password change refused: wrong current password", "password changed",
		"password reset by an administrator", "password link refused", "password chosen with a link", "sessions ended by an administrator",
		"account updated", "other sessions ended",
		"removal of the last administrator refused", "signed out",
	} {
		if !strings.Contains(logs, `"msg":"`+event+`"`) {
			t.Errorf("no event %q", event)
		}
	}
	for _, secret := range []string{"secret-", "@example.com", token, link, session, adminPassword, passwordOf("user"), "argon2id"} {
		if strings.Contains(logs, secret) {
			t.Errorf("the log contains %q", secret)
		}
	}
}
