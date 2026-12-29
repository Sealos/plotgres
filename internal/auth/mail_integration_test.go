//go:build integration

package auth

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/address/addresstest"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/store/storetest"
)

// home is where people open the Plotgres of these tests.
var home = addresstest.At("https://plotgres.example.com")

// mailbox is a channel that keeps what it sends.
type mailbox struct {
	mu       sync.Mutex
	messages []mailed
	fail     error
}

type mailed struct {
	to string
	delivery.Message
}

func (m *mailbox) Name() string { return delivery.Email }
func (m *mailbox) Accepts(_ context.Context, recipient string) (bool, error) {
	return strings.HasSuffix(recipient, "@example.com"), nil
}
func (m *mailbox) Send(_ context.Context, recipient string, message delivery.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	m.messages = append(m.messages, mailed{recipient, message})
	return nil
}

// answer sets what the mail server says from now on. nil takes the messages.
func (m *mailbox) answer(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fail = err
}

func (m *mailbox) all() []mailed {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]mailed{}, m.messages...)
}

// mailApp can send email. Nothing is sent before work.
func mailApp(t *testing.T) (*app, *mailbox) {
	t.Helper()
	m := &mailbox{}
	a := openApp(t, storetest.New(t), home, m)
	a.resets.free = 1_000_000
	return a, m
}

// work runs the background jobs until the test ends.
func (a *app) work() {
	ctx, stop := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { a.SendResetLinks(ctx) })
	wg.Go(func() { a.outbox.Run(ctx) })
	a.t.Cleanup(func() { stop(); wg.Wait() })
}

// next waits for message number n, counted from 1, and returns the token of its link.
func (m *mailbox) next(t *testing.T, n int, to string) (token string, message mailed) {
	t.Helper()
	eventually(t, "a message arrives", func() bool { return len(m.all()) >= n })
	message = m.all()[n-1]
	token, found := strings.CutPrefix(message.Link.URL, home.To("/choose-password#"))
	if !found || message.to != to {
		t.Fatalf("message = %+v, link = %+v", message, message.Link)
	}
	return token, message
}

func (c *client) forgot(email string, headers ...string) response {
	c.app.t.Helper()
	return c.send("POST", "/api/password-reset", object{"email": email}, headers...)
}

func TestInviteByEmail(t *testing.T) {
	t.Parallel()
	a, mail := mailApp(t)
	admin := a.administrator()
	user := admin.send("POST", "/api/users", object{"email": "bo@example.com", "name": "Bo", "role": "viewer", "send_email": true},
		"Host", "evil.test", "X-Forwarded-Host", "evil.test").want(http.StatusCreated).decode()
	if _, shown := user["password_link"]; shown || user["has_password"] != false {
		t.Errorf("the answer is %v", user)
	}
	// Until it is sent, there is no link that a backup could reveal.
	if n := a.count("password_links"); n != 0 {
		t.Errorf("%d links before anything was sent", n)
	}
	a.work()
	token, message := mail.next(t, 1, "bo@example.com")
	if text := strings.Join(message.Paragraphs, " "); !strings.Contains(text, "Hello Bo") || !strings.Contains(text, home.String()) {
		t.Errorf("text = %s", text)
	}
	if n := a.count("deliveries d WHERE to_jsonb(d)::text LIKE '%" + token + "%'"); n != 0 {
		t.Error("the token is stored")
	}
	a.client().choose(token, chosenPassword).want(http.StatusNoContent)
	a.client().signIn("bo@example.com", chosenPassword).want(http.StatusOK)

	admin.send("POST", "/api/users", object{"email": "cy@example.org", "name": "Cy", "role": "viewer", "send_email": true}).
		wantError(http.StatusUnprocessableEntity, "recipient_not_allowed")
	admin.send("POST", "/api/users", object{"email": "cy@example.com", "name": "Cy", "role": "viewer", "send_email": true, "password": chosenPassword}).
		wantError(http.StatusUnprocessableEntity, "invalid_send_email")
	if n := a.count("users"); n != 2 {
		t.Errorf("%d users", n)
	}
}

// Addresses are only for those who may see them, and only for those who can get email.
func TestPeopleToChooseFrom(t *testing.T) {
	t.Parallel()
	a, _ := mailApp(t)
	admin := a.administrator()
	for _, user := range []object{
		{"email": "zoe@example.com", "name": "Zoe", "role": "editor"}, {"email": "vic@example.com", "name": "Vic", "role": "viewer"},
		{"email": "far@example.org", "name": "Far", "role": "viewer"}, {"email": "gone@example.com", "name": "Gone", "role": "viewer"},
	} {
		user["password"] = chosenPassword
		admin.send("POST", "/api/users", user).want(http.StatusCreated)
	}
	a.exec("UPDATE plotgres.users SET active = false WHERE name = 'Gone'")
	names := func(c *client) string {
		var all []string
		for _, person := range c.send("GET", "/api/people", nil).want(http.StatusOK).decode()["people"].([]any) {
			all = append(all, person.(object)["name"].(string))
		}
		return strings.Join(all, " ")
	}
	editor, viewer := a.client(), a.client()
	editor.signIn("zoe@example.com", chosenPassword).want(http.StatusOK)
	viewer.signIn("vic@example.com", chosenPassword).want(http.StatusOK)
	if got := names(editor); !strings.HasPrefix(got, "Zoe ") || !strings.HasSuffix(got, " Vic") || strings.Contains(got, "Far") || strings.Contains(got, "Gone") {
		t.Errorf("an editor can choose %s", got)
	}
	if got := names(viewer); got != "Vic" {
		t.Errorf("a viewer can choose %s", got)
	}
	a.client().send("GET", "/api/people", nil).want(http.StatusUnauthorized)
}

func TestResetByEmail(t *testing.T) {
	t.Parallel()
	a, mail := mailApp(t)
	a.work()
	admin := a.administrator()
	id := admin.create("bo@example.com", server.RoleViewer)
	user := a.signedIn("bo@example.com", passwordOf("bo@example.com"))
	path := "/api/users/" + id + "/password-link"
	admin.send("POST", path, object{"has_password": true, "send_email": true}).want(http.StatusNoContent)
	user.send("GET", "/api/account", nil).want(http.StatusUnauthorized)
	first, message := mail.next(t, 1, "bo@example.com")
	if !strings.Contains(message.Paragraphs[1], "An administrator reset your password") {
		t.Errorf("text = %v", message.Paragraphs)
	}
	admin.send("POST", path, object{"has_password": false, "send_email": true}).want(http.StatusNoContent)
	second, _ := mail.next(t, 2, "bo@example.com")
	a.client().check(first).wantError(http.StatusForbidden, "invalid_password_link")
	a.client().choose(second, chosenPassword).want(http.StatusNoContent)

	other := admin.create("cy@example.org", server.RoleViewer)
	admin.send("POST", "/api/users/"+other+"/password-link", object{"has_password": true, "send_email": true}).
		wantError(http.StatusUnprocessableEntity, "recipient_not_allowed")
	a.client().signIn("cy@example.org", passwordOf("cy@example.org")).want(http.StatusOK)
}

func TestForgottenPassword(t *testing.T) {
	t.Parallel()
	a, mail := mailApp(t)
	a.work()
	admin := a.administrator()
	admin.create("bo@example.com", server.RoleViewer)
	password := passwordOf("bo@example.com")
	user := a.signedIn("bo@example.com", password)

	stranger := a.client()
	if answer := stranger.forgot(" BO@example.com ", "Host", "evil.test", "X-Forwarded-Host", "evil.test").want(http.StatusNoContent); answer.Body.Len() != 0 {
		t.Errorf("the answer is %s", answer.Body)
	}
	token, _ := mail.next(t, 1, "bo@example.com")
	// Whoever asked changes nothing by it.
	user.send("GET", "/api/account", nil).want(http.StatusOK)
	a.client().signIn("bo@example.com", password).want(http.StatusOK)
	if n := a.count("password_reset_links WHERE expires_at BETWEEN now() + interval '59 minutes' AND now() + interval '1 hour'"); n != 1 {
		t.Errorf("%d links that last an hour", n)
	}

	a.client().choose(token, chosenPassword).want(http.StatusNoContent)
	user.send("GET", "/api/account", nil).want(http.StatusUnauthorized)
	a.client().signIn("bo@example.com", password).want(http.StatusUnauthorized)
	a.client().signIn("bo@example.com", chosenPassword).want(http.StatusOK)
	a.client().choose(token, "another password").wantError(http.StatusForbidden, "invalid_password_link")
	if n := a.count("audit_events WHERE action = 'password_forgotten' AND actor_id IS NULL AND target_name = 'Someone' AND host(ip_address) = '192.0.2.1'"); n != 1 {
		t.Errorf("%d audit events", n)
	}
}

// Neither the answer nor the time that it takes says whether there is an account.
func TestForgottenPasswordRevealsNothing(t *testing.T) {
	t.Parallel()
	a, mail := mailApp(t)
	a.work()
	admin := a.administrator()
	admin.create("bo@example.com", server.RoleViewer)
	inactive := admin.create("inactive@example.com", server.RoleViewer)
	admin.create("elsewhere@example.org", server.RoleViewer)
	admin.send("PATCH", "/api/users/"+inactive, object{"active": false}).want(http.StatusOK)

	// Nobody can even look for an account now, and every answer arrives.
	err := store.InTx(t.Context(), a.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "LOCK TABLE plotgres.users, plotgres.deliveries IN ACCESS EXCLUSIVE MODE"); err != nil {
			return err
		}
		for _, email := range []string{"nobody@example.com", "bo@example.com", "inactive@example.com", "elsewhere@example.org"} {
			if answer := a.client().forgot(email).want(http.StatusNoContent); answer.Body.Len() != 0 || len(answer.Header()) != len(a.client().forgot("nobody@example.com").Header()) {
				t.Errorf("%s gets %v %s", email, answer.Header(), answer.Body)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	mail.next(t, 1, "bo@example.com")
	eventually(t, "every request is done", func() bool { return strings.Count(a.logs.String(), "new password requested") == 7 })
	if n := len(mail.all()); n != 1 || a.count("deliveries") != 1 {
		t.Errorf("%d messages, %d deliveries", n, a.count("deliveries"))
	}
	for _, email := range []string{"nobody@example.com", "bo@example.com"} {
		if strings.Contains(a.logs.String(), email) {
			t.Errorf("the log has %s", email)
		}
	}
	a.client().forgot("not an address").wantError(http.StatusUnprocessableEntity, "invalid_email")
}

func TestForgottenPasswordHasLimits(t *testing.T) {
	t.Parallel()
	a, mail := mailApp(t)
	a.work()
	admin := a.administrator()
	admin.create("bo@example.com", server.RoleViewer)
	ask := func(times int) {
		t.Helper()
		before := strings.Count(a.logs.String(), "new password requested")
		for i := range times {
			a.client().forgot("bo@example.com").want(http.StatusNoContent)
			eventually(t, "the request is done", func() bool { return strings.Count(a.logs.String(), "new password requested") == before+i+1 })
			eventually(t, "nothing waits", func() bool { return a.count("deliveries WHERE status = 'waiting'") == 0 })
		}
	}
	ask(resetsPerHour + 2)
	if n := len(mail.all()); n != resetsPerHour {
		t.Errorf("%d messages in an hour, want %d", n, resetsPerHour)
	}
	// Whoever asked for them, all of these work, so nobody can keep the owner out.
	for i := range resetsPerHour {
		token, _ := mail.next(t, i+1, "bo@example.com")
		a.client().check(token).want(http.StatusOK)
	}
	a.exec("UPDATE plotgres.deliveries SET created_at = created_at - interval '1 hour', finished_at = finished_at - interval '1 hour'")
	ask(1)
	last, _ := mail.next(t, resetsPerHour+1, "bo@example.com")
	first, _ := mail.next(t, 1, "bo@example.com")
	a.client().choose(first, chosenPassword).want(http.StatusNoContent)
	a.client().check(last).wantError(http.StatusForbidden, "invalid_password_link")

	a.resets = newLimiter(3, time.Hour, time.Hour)
	c := a.client()
	for _, email := range []string{"a@example.com", "b@example.com", "bo@example.com"} {
		c.forgot(email).want(http.StatusNoContent)
	}
	refused := c.forgot("c@example.com")
	refused.wantError(http.StatusTooManyRequests, "too_many_requests")
	if refused.Header().Get("Retry-After") == "" {
		t.Error("the answer does not say when to try again")
	}
	(&client{app: a, address: "192.0.2.2"}).forgot("c@example.com").want(http.StatusNoContent)
}

// A request is done when the log says so, and its message when nothing is due.
func (a *app) forgotAndDone(email string) {
	a.t.Helper()
	before := strings.Count(a.logs.String(), "new password requested")
	a.client().forgot(email).want(http.StatusNoContent)
	eventually(a.t, "the request is done", func() bool { return strings.Count(a.logs.String(), "new password requested") > before })
	eventually(a.t, "nothing is due", func() bool {
		return a.count("deliveries WHERE status = 'waiting' AND (attempts = 0 OR error IS NULL OR next_attempt_at <= now())") == 0
	})
}

func TestOnlyMessagesThatArrivedCount(t *testing.T) {
	t.Parallel()
	a, mail := mailApp(t)
	a.work()
	a.administrator().create("bo@example.com", server.RoleViewer)
	mail.answer(&delivery.Error{Reason: "550 no relay", Permanent: true})
	for range resetsPerHour {
		a.forgotAndDone("bo@example.com")
	}
	mail.answer(nil)
	a.forgotAndDone("bo@example.com")
	mail.next(t, 1, "bo@example.com")

	// But nobody can make the server try without end.
	a.exec(`INSERT INTO plotgres.deliveries (channel, kind, user_id, recipient, status, attempts, expires_at, finished_at, error)
		SELECT channel, kind, user_id, recipient, 'failed', 1, expires_at, now(), 'No.' FROM plotgres.deliveries, generate_series(1, $1) WHERE status = 'sent'`, attemptsPerHour-resetsPerHour)
	a.forgotAndDone("bo@example.com")
	if n := a.count("deliveries WHERE status = 'sent'"); n != 1 {
		t.Errorf("%d messages after too many attempts", n)
	}
	// A message that was tried often counts as often, also after it failed.
	a.exec("DELETE FROM plotgres.deliveries WHERE status = 'failed' AND id <> (SELECT id FROM plotgres.deliveries WHERE status = 'failed' LIMIT 1)")
	a.exec("UPDATE plotgres.deliveries SET attempts = $1 WHERE status = 'failed'", attemptsPerHour)
	a.forgotAndDone("bo@example.com")
	if n := a.count("deliveries WHERE status = 'sent'"); n != 1 {
		t.Errorf("%d messages after one with too many attempts", n)
	}
	a.exec("UPDATE plotgres.deliveries SET finished_at = now() - interval '1 hour' WHERE status = 'failed'")
	a.forgotAndDone("bo@example.com")
	mail.next(t, 2, "bo@example.com")
}

func TestAskingAgainTriesAWaitingMessageSoon(t *testing.T) {
	t.Parallel()
	a, mail := mailApp(t)
	a.work()
	a.administrator().create("bo@example.com", server.RoleViewer)
	mail.answer(&delivery.Error{Reason: "It did not answer."})
	a.forgotAndDone("bo@example.com")
	a.exec("UPDATE plotgres.deliveries SET next_attempt_at = now() + interval '15 minutes', attempts = $1", attemptsPerHour)
	a.forgotAndDone("bo@example.com")
	if n := a.count("deliveries WHERE status = 'waiting' AND attempts = 10"); n != 1 {
		t.Error("there is no limit of attempts")
	}

	a.exec("UPDATE plotgres.deliveries SET attempts = attempts - 1")
	mail.answer(nil)
	a.client().forgot("bo@example.com").want(http.StatusNoContent)
	token, _ := mail.next(t, 1, "bo@example.com")
	a.client().check(token).want(http.StatusOK)
	if n := a.count("deliveries"); n != 1 {
		t.Errorf("%d messages, want the one that waited", n)
	}
}

// Without the job that works on them, requests pile up.
func TestTooManyForgottenPasswordsAtOnce(t *testing.T) {
	t.Parallel()
	a, _ := mailApp(t)
	for range waitingRequests {
		a.client().forgot("nobody@example.com").want(http.StatusNoContent)
	}
	a.client().forgot("nobody@example.com").wantError(http.StatusServiceUnavailable, "busy")
}

func TestWhatEndsALinkAlsoEndsItsMessage(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		end func(a *app, admin *client, id string)
		// left is how many messages arrive.
		left int
	}{
		"nothing": {func(*app, *client, string) {}, 1},
		"a corrected email": {func(_ *app, admin *client, id string) {
			admin.send("PATCH", "/api/users/"+id, object{"email": "right@example.com"}).want(http.StatusOK)
		}, 0},
		"a deactivation": {func(_ *app, admin *client, id string) {
			admin.send("PATCH", "/api/users/"+id, object{"active": false}).want(http.StatusOK)
		}, 0},
		"a link by hand": {func(_ *app, admin *client, id string) { admin.reset(id) }, 0},
		"a password": {func(_ *app, admin *client, id string) {
			admin.send("PUT", "/api/users/"+id+"/password", object{"password": chosenPassword}).want(http.StatusNoContent)
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, mail := mailApp(t)
			admin := a.administrator()
			id := admin.send("POST", "/api/users", object{"email": "bo@example.com", "name": "Bo", "role": "viewer", "send_email": true}).
				want(http.StatusCreated).decode()["id"].(string)
			test.end(a, admin, id)
			a.work()
			eventually(t, "nothing waits", func() bool { return a.count("deliveries WHERE status = 'waiting'") == 0 })
			if n := len(mail.all()); n != test.left {
				t.Errorf("%d messages, want %d", n, test.left)
			}
		})
	}
}

func TestLinksOnRequestAreApart(t *testing.T) {
	t.Parallel()
	a, mail := mailApp(t)
	a.work()
	admin := a.administrator()

	// A stranger cannot end the link that an administrator gave to someone.
	id, given := admin.invite("bo@example.com", server.RoleViewer)
	a.client().forgot("bo@example.com").want(http.StatusNoContent)
	asked, _ := mail.next(t, 1, "bo@example.com")
	a.client().check(given).want(http.StatusOK)
	a.client().check(asked).want(http.StatusOK)
	// The first one that is used ends both.
	a.client().choose(given, chosenPassword).want(http.StatusNoContent)
	a.client().check(asked).wantError(http.StatusForbidden, "invalid_password_link")

	// Every other change of the password ends a link that someone asked for.
	for i, change := range []func(){
		func() { admin.reset(id) },
		func() {
			admin.send("PUT", "/api/users/"+id+"/password", object{"password": chosenPassword}).want(http.StatusNoContent)
		},
		func() {
			a.signedIn("bo@example.com", chosenPassword).send("PUT", "/api/account/password",
				object{"current_password": chosenPassword, "new_password": "another password"}).want(http.StatusNoContent)
		},
		func() {
			admin.send("PATCH", "/api/users/"+id, object{"active": false}).want(http.StatusOK)
			admin.send("PATCH", "/api/users/"+id, object{"active": true}).want(http.StatusOK)
		},
	} {
		a.exec("UPDATE plotgres.deliveries SET finished_at = now() - interval '2 days'")
		a.client().forgot("bo@example.com").want(http.StatusNoContent)
		token, _ := mail.next(t, i+2, "bo@example.com")
		a.client().check(token).want(http.StatusOK)
		change()
		a.client().check(token).wantError(http.StatusForbidden, "invalid_password_link")
	}

	a.exec("UPDATE plotgres.deliveries SET finished_at = now() - interval '2 days'")
	a.client().forgot("bo@example.com").want(http.StatusNoContent)
	token, _ := mail.next(t, 6, "bo@example.com")
	a.exec("UPDATE plotgres.password_reset_links SET expires_at = now()")
	a.client().check(token).wantError(http.StatusForbidden, "invalid_password_link")
	if err := a.deleteExpiredLinks(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := a.count("password_reset_links"); n != 0 {
		t.Errorf("%d expired links are left", n)
	}
}

func TestWithoutEmail(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.work()
	admin := a.administrator()
	id, token := admin.invite("bo@example.com", server.RoleViewer)
	admin.send("POST", "/api/users", object{"email": "cy@example.com", "name": "Cy", "role": "viewer", "send_email": true}).
		wantError(http.StatusConflict, "email_not_configured")
	admin.send("POST", "/api/users/"+id+"/password-link", object{"has_password": false, "send_email": true}).
		wantError(http.StatusConflict, "email_not_configured")
	a.client().forgot("bo@example.com").wantError(http.StatusConflict, "email_not_configured")
	a.client().check(token).want(http.StatusOK)
	if setup := a.client().send("GET", "/api/setup", nil).decode(); setup["password_reset"] != false {
		t.Errorf("setup = %v", setup)
	}
	with, _ := mailApp(t)
	if setup := with.client().send("GET", "/api/setup", nil).decode(); setup["password_reset"] != true {
		t.Errorf("setup = %v", setup)
	}
}

// While passwords are turned off, nobody gets a link to choose one, whenever it was asked for.
func TestMessagesWhilePasswordsAreOff(t *testing.T) {
	t.Parallel()
	a, mail := mailApp(t)
	admin := a.administrator()
	invite := func(name string) response {
		return admin.send("POST", "/api/users", object{"email": name + "@example.com", "name": name, "role": "viewer", "send_email": true})
	}
	reset := admin.create("reset@example.com", server.RoleViewer)
	admin.create("forgot@example.com", server.RoleViewer)
	invite("before").want(http.StatusCreated)
	// The email does not connect this one, so the message could not say how to sign in.
	refused := invite("refused").want(http.StatusCreated).decode()["id"]
	a.exec("UPDATE plotgres.users SET connect_by_email = false WHERE id = $1", refused)
	admin.send("POST", "/api/users/"+reset+"/password-link", object{"has_password": true, "send_email": true}).want(http.StatusNoContent)
	a.sendResetLink(t.Context(), forgottenPassword{t.Context(), "forgot@example.com", func() {}})
	if n := a.count("deliveries WHERE status = 'waiting'"); n != 4 {
		t.Fatalf("%d messages wait", n)
	}

	// As after a start with other settings.
	a.methods = Methods{PasswordsOff: true, Providers: []Provider{
		{ID: "google", Name: "Google", Issuers: []Issuer{{URL: "https://google.test", Domains: []string{"example.com"}}}},
		{ID: "oidc", Name: "Other", Issuers: []Issuer{{URL: "https://other.test", Domains: []string{"example.org"}}}},
	}}
	a.client().forgot("forgot@example.com").wantError(http.StatusForbidden, "password_sign_in_off")
	if setup := a.client().send("GET", "/api/setup", nil).decode(); setup["password_reset"] != false {
		t.Errorf("setup = %v", setup)
	}
	if user := invite("after").want(http.StatusCreated).decode(); user["password_link"] != nil {
		t.Errorf("the answer is %v", user)
	}
	a.work()
	eventually(t, "nothing waits", func() bool { return a.count("deliveries WHERE status = 'waiting'") == 0 })
	if n := a.count("deliveries WHERE status = 'cancelled' AND kind <> 'invitation'"); n != 2 {
		t.Errorf("%d messages with a link were cancelled", n)
	}
	if n := a.count("deliveries WHERE status = 'cancelled' AND recipient = 'refused@example.com'"); n != 1 {
		t.Error("someone whom the email does not connect was told to sign in")
	}
	sent := mail.all()
	if len(sent) != 2 || sent[0].to != "before@example.com" || sent[1].to != "after@example.com" {
		t.Fatalf("messages = %+v", sent)
	}
	for _, message := range sent {
		text := strings.Join(message.Paragraphs, " ")
		if message.Link.URL != home.String() || !strings.Contains(text, "Sign in with Google, using your account there with the email "+message.to) {
			t.Errorf("message = %+v, link = %+v", message, message.Link)
		}
	}
	if n := a.count("password_links") + a.count("password_reset_links"); n != 0 {
		t.Errorf("%d links", n)
	}
	if n := a.count("audit_events WHERE action = 'invitation_requested'"); n != 1 {
		t.Errorf("%d events", n)
	}
}

func TestNoInvitationThatCannotWork(t *testing.T) {
	t.Parallel()
	a, _ := mailApp(t)
	admin := a.administrator()
	a.methods = Methods{PasswordsOff: true, Providers: []Provider{{ID: "oidc", Name: "Other", Issuers: []Issuer{{URL: "https://other.test", Domains: []string{"example.org"}}}}}}
	input := object{"email": "bo@example.com", "name": "Bo", "role": "viewer", "send_email": true}
	admin.send("POST", "/api/users", input).wantError(http.StatusUnprocessableEntity, "no_provider_for_email")
	if n := a.count("users"); n != 1 {
		t.Errorf("%d users", n)
	}
	// Without a message there would be a user who cannot sign in either.
	delete(input, "send_email")
	admin.send("POST", "/api/users", input).wantError(http.StatusUnprocessableEntity, "no_provider_for_email")
	if n := a.count("users"); n != 1 {
		t.Errorf("%d users", n)
	}
	input["email"] = "bo@example.org"
	admin.send("POST", "/api/users", input).want(http.StatusCreated)
}

// Attack: whoever has a token for files adds an account with an email of their own, and asks for a password. It would outlive
// the token. See ADR 55.
func TestAccountsFromFilesWaitForAnInvitation(t *testing.T) {
	t.Parallel()
	a, mail := mailApp(t)
	admin := a.administrator()
	fromFile := func(email string) string {
		id := admin.create(email, server.RoleEditor)
		a.exec("UPDATE plotgres.users SET password_hash = NULL, needs_invitation = true WHERE id = $1", id) // As AddPerson makes them.
		return id
	}
	person := fromFile("bo@example.com")
	ask := func() int {
		t.Helper()
		a.client().forgot("bo@example.com").want(http.StatusNoContent) // The answer is that for everybody.
		a.sendResetLink(t.Context(), forgottenPassword{t.Context(), "bo@example.com", func() {}})
		return a.count("deliveries WHERE kind = 'password_forgotten' AND user_id = '" + person + "'")
	}
	if n := ask(); n != 0 {
		t.Fatalf("%d messages for an account that nobody invited", n)
	}
	// Nor does a message that waits already make a link.
	a.exec("UPDATE plotgres.users SET needs_invitation = false WHERE id = $1", person)
	if n := ask(); n != 1 {
		t.Fatalf("%d messages wait", n)
	}
	a.exec("UPDATE plotgres.users SET needs_invitation = true WHERE id = $1", person)
	a.work()
	eventually(t, "the message is given up", func() bool { return a.count("deliveries WHERE status = 'waiting'") == 0 })
	if n := len(mail.all()) + a.count("password_reset_links"); n != 0 {
		t.Errorf("%d messages or links", n)
	}

	// Once an administrator invited them, they can ask as everybody.
	admin.send("POST", "/api/users/"+person+"/password-link", object{"has_password": false}).want(http.StatusCreated)
	if n := ask(); n != 2 {
		t.Errorf("%d messages after the invitation", n)
	}
	// A password from an administrator does the same.
	other := fromFile("cy@example.com")
	admin.send("PUT", "/api/users/"+other+"/password", object{"password": "a long enough password"}).want(http.StatusNoContent)
	if n := a.count("users WHERE needs_invitation"); n != 0 {
		t.Errorf("%d still wait", n)
	}
}
