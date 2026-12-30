//go:build integration

package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/outbound"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/testslack"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

const (
	hookAddress  = "https://hooks.example.com:8443/in/hunter2"
	teamsAddress = "https://env.01.environment.api.powerplatform.com:443/powerautomate/automations/direct/workflows/1/triggers/manual/paths/invoke?api-version=1&sig=hunter2"
)

func hook(name string) object {
	return object{"channel": "webhook", "name": name, "address": hookAddress}
}

func (a *api) useWebhooks(fake *testslack.Server) {
	a.modules.webhooks.UseNetwork(outbound.Network{Dial: fake.Dial, Roots: fake.Roots})
}

// hook makes a webhook, and returns its identifier and its signing secret.
func (a *api) hook(name string) (id, secret string) {
	a.t.Helper()
	made := a.admin.send("POST", "/api/webhooks", hook(name)).want(http.StatusCreated).decode()
	return made["id"].(string), made["signing_secret"].(string)
}

// receivers stands for a program and for Teams.
func receivers(t *testing.T) *testslack.Server {
	return (&testslack.Server{Hosts: []string{"hooks.example.com", "env.01.environment.api.powerplatform.com"}}).Start(t)
}

func TestWebhooksAreEnteredInTheApp(t *testing.T) {
	t.Parallel()
	fake := receivers(t)
	a := newAPI(t, withPublicAddress)
	b := a.another()
	a.useWebhooks(fake)
	b.useWebhooks(fake)
	editor := a.person("Editor", server.RoleEditor)

	id, secret := a.hook("Stock")
	if _, ok := config.SigningKey(secret); !ok {
		t.Errorf("the signing secret is %s", secret)
	}
	teams := a.admin.send("POST", "/api/webhooks", object{"channel": "teams", "name": " Sales ", "address": teamsAddress + "\n"}).want(http.StatusCreated)
	if got := teams.decode(); got["name"] != "Sales" || got["signing_secret"] != nil {
		t.Errorf("Teams = %v", got)
	}
	a.admin.send("POST", "/api/webhooks", hook("stock")).wantError(http.StatusUnprocessableEntity, "name_taken")
	// The other instance knows them at once.
	shown := a.admin.at(b).send("GET", "/api/webhooks", nil).want(http.StatusOK)
	if got, want := fmt.Sprint(shown.decode()["webhook"]), "map[source:app webhooks:[map[id:"+id+" name:Stock]]]"; got != want {
		t.Errorf("settings = %s, want %s", got, want)
	}
	names := editor.send("GET", "/api/webhooks/names", nil).want(http.StatusOK)
	if got := fmt.Sprint(names.decode()); got != "map[teams:[Sales] webhook:[Stock]]" {
		t.Errorf("names = %s", got)
	}
	for _, to := range []object{{"channel": "webhook", "name": "Stock"}, {"channel": "teams", "name": "Sales"}} {
		a.admin.at(b).send("POST", "/api/webhooks/test", to).want(http.StatusNoContent)
	}
	a.admin.send("POST", "/api/webhooks/test", object{"channel": "teams", "name": "Stock"}).wantError(http.StatusUnprocessableEntity, "channel_not_allowed")
	got := fake.Requests()
	if len(got) != 2 || got[0].Message["type"] != "test" || got[0].Header.Get("Webhook-Signature") == "" || got[1].Message["type"] != "message" || got[1].Header.Get("Webhook-Signature") != "" {
		t.Fatalf("requests = %+v", got)
	}

	changed := a.admin.send("PUT", "/api/webhooks/"+id, object{"address": "https://hooks.example.com:8443/hunter2-new", "new_signing_secret": true}).want(http.StatusOK)
	if got := changed.decode()["signing_secret"]; got == nil || got == secret {
		t.Errorf("the new secret is %v", got)
	}
	if again := a.admin.send("PUT", "/api/webhooks/"+id, object{}).want(http.StatusOK).decode(); again["signing_secret"] != nil {
		t.Errorf("without a change: %v", again)
	}
	a.admin.send("POST", "/api/webhooks/test", object{"channel": "webhook", "name": "Stock"}).want(http.StatusNoContent)
	if got := fake.Requests()[2]; got.Path != "/hunter2-new" {
		t.Errorf("request = %+v", got)
	}
	a.admin.send("PUT", "/api/webhooks/"+teams.decode()["id"].(string), object{"new_signing_secret": true}).wantError(http.StatusUnprocessableEntity, "invalid_secret")
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.webhooks WHERE position('hunter2'::bytea IN address_ciphertext) > 0 OR position('whsec'::bytea IN secret_ciphertext) > 0"); n != 0 {
		t.Error("a secret is stored as it is")
	}
	// Whoever can write to the database cannot give a secret to another webhook.
	other, _ := a.hook("Other")
	a.exec("UPDATE plotgres.webhooks SET address_ciphertext = (SELECT address_ciphertext FROM plotgres.webhooks WHERE id = $1) WHERE id = $2", id, other)
	a.admin.send("POST", "/api/webhooks/test", object{"channel": "webhook", "name": "Other"}).wantError(http.StatusUnprocessableEntity, "webhook_failed")
	a.admin.send("DELETE", "/api/webhooks/"+other, nil).want(http.StatusNoContent)
	a.admin.send("DELETE", "/api/webhooks/"+id, nil).want(http.StatusNoContent)
	a.admin.send("DELETE", "/api/webhooks/"+id, nil).want(http.StatusNotFound)

	var events []string
	for _, event := range a.admin.events("?kind=webhook") {
		events = append(events, describe(event))
	}
	all := strings.Join(events, "\n")
	if len(events) != 6 || !strings.Contains(all, "webhook_channel:>teams") || !strings.Contains(all, "webhook_address webhook_secret") {
		t.Errorf("events:\n%s", all)
	}
	for _, text := range []string{shown.body, names.body, teams.body, changed.body, all, a.logs.String(), b.logs.String()} {
		if strings.Contains(text, "hunter2") || strings.Contains(text, "hooks.example.com") {
			t.Errorf("an address is in %s", text)
		}
	}
	if logs := a.logs.String() + b.logs.String(); strings.Contains(logs, "whsec_") {
		t.Error("the log has a signing secret")
	}
}

func TestWrongWebhooksAreRefused(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withPublicAddress)
	for name, test := range map[string]struct {
		body object
		code string
	}{
		"another channel":        {with(hook("A"), "channel", "slack"), "invalid_channel"},
		"no name":                {hook(" "), "invalid_name"},
		"a list as the name":     {hook("a,b"), "invalid_name"},
		"no TLS":                 {with(hook("A"), "address", "http://hunter2.example.com"), "invalid_address"},
		"a file":                 {with(hook("A"), "address", "file:///hunter2"), "invalid_address"},
		"a password":             {with(hook("A"), "address", "https://a:hunter2@example.com"), "invalid_address"},
		"Teams at another host":  {with(hook("A"), "channel", "teams"), "invalid_address"},
		"an old Teams connector": {with(hook("A"), "channel", "teams", "address", "https://a.webhook.office.com/hunter2"), "invalid_address"},
	} {
		got := a.admin.send("POST", "/api/webhooks", test.body)
		got.wantError(http.StatusUnprocessableEntity, test.code)
		if strings.Contains(got.body, "hunter2") {
			t.Errorf("%s: the answer has the address: %s", name, got.body)
		}
	}
	// The real policy: the server of the metadata of a cloud.
	a.admin.send("POST", "/api/webhooks", with(hook("Metadata"), "address", "https://169.254.169.254/hunter2")).want(http.StatusCreated)
	got := a.admin.send("POST", "/api/webhooks/test", object{"channel": "webhook", "name": "Metadata"})
	got.wantError(http.StatusUnprocessableEntity, "webhook_failed")
	if !strings.Contains(got.body, "may not contact") || strings.Contains(got.body+a.logs.String(), "169.254") {
		t.Errorf("answer = %s", got.body)
	}
	newAPI(t).admin.send("POST", "/api/webhooks", hook("A")).wantError(http.StatusConflict, "public_url_required")
}

func TestWebhooksSetByTheServer(t *testing.T) {
	t.Parallel()
	fake := receivers(t)
	a := newAPI(t, withPublicAddress, func(c *config.Config) {
		c.TeamsWebhooks = []config.Webhook{{Name: "Sales", Address: config.NewSecret([]byte(teamsAddress))}}
	})
	a.useWebhooks(fake)
	got := a.admin.send("GET", "/api/webhooks", nil).want(http.StatusOK)
	if fmt.Sprint(got.decode()["teams"]) != "map[source:environment webhooks:[map[id:<nil> name:Sales]]]" || strings.Contains(got.body, "hunter2") {
		t.Errorf("settings = %s", got.body)
	}
	a.admin.send("POST", "/api/webhooks", object{"channel": "teams", "name": "A", "address": teamsAddress}).wantError(http.StatusConflict, "webhooks_set_by_server")
	a.hook("Stock") // The other channel is still set up in the app.
	a.admin.send("POST", "/api/webhooks/test", object{"channel": "teams", "name": "Sales"}).want(http.StatusNoContent)
}

func TestTheKeyForWebhooksIsReplaced(t *testing.T) {
	t.Parallel()
	fake := receivers(t)
	a := newAPI(t, withPublicAddress)
	id, _ := a.hook("Stock")
	key := make([]byte, 32)
	key[0] = 1
	a.config.PreviousEncryptionKeys, a.config.EncryptionKey = []config.Secret{a.config.EncryptionKey}, config.NewSecret(key)
	b := a.another()
	a.admin.at(b).send("PUT", "/api/webhooks/"+id, object{}).want(http.StatusOK)
	a.config.PreviousEncryptionKeys = nil
	c := a.another()
	c.useWebhooks(fake)
	a.admin.at(c).send("POST", "/api/webhooks/test", object{"channel": "webhook", "name": "Stock"}).want(http.StatusNoContent)
	key[0] = 2
	a.config.EncryptionKey = config.NewSecret(key)
	d := a.another()
	d.useWebhooks(fake)
	a.admin.at(d).send("POST", "/api/webhooks/test", object{"channel": "webhook", "name": "Stock"}).wantError(http.StatusUnprocessableEntity, "webhook_failed")
	a.admin.at(d).send("PUT", "/api/webhooks/"+id, object{}).wantError(http.StatusUnprocessableEntity, "address_required")
	a.admin.at(d).send("PUT", "/api/webhooks/"+id, object{"address": hookAddress}).wantError(http.StatusUnprocessableEntity, "signing_secret_required")
	a.admin.at(d).send("PUT", "/api/webhooks/"+id, object{"address": hookAddress, "new_signing_secret": true}).want(http.StatusOK)
	a.admin.at(d).send("POST", "/api/webhooks/test", object{"channel": "webhook", "name": "Stock"}).want(http.StatusNoContent)
}

func toNamed(channel, name string) object { return object{"channel": channel, "recipient": name} }

func TestAlertsGoToWebhooksAndTeams(t *testing.T) {
	t.Parallel()
	mail, fake := (&testsmtp.Server{}).Start(t), receivers(t)
	a := newAPI(t, withMail(mail))
	a.useWebhooks(fake)
	id, _ := a.hook("Stock")
	a.admin.send("POST", "/api/webhooks", object{"channel": "teams", "name": "Sales", "address": teamsAddress}).want(http.StatusCreated)
	connection := a.connection()
	question := a.question(connection, "SELECT 20 AS n")
	owner := a.person("Owner", server.RoleViewer)
	a.grant(connection, owner, access.View)
	path := "/api/questions/" + question + "/alerts"
	owner.send("POST", path, alertWhen(above10, "destinations", []object{toNamed("webhook", "Sales")})).wantError(http.StatusUnprocessableEntity, "channel_not_allowed")
	// The value is not included, so it is nowhere in the messages.
	quiet := owner.alert(question, alertWhen(above10, "include", object{}, "destinations", []object{toNamed("webhook", "Stock"), toNamed("teams", "Sales")}))
	fake.Say(&testslack.Answer{Status: http.StatusServiceUnavailable, Header: map[string]string{"Retry-After": "1"}})
	a.post()
	a.check(quiet)
	a.await("two attempts", func() bool {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE attempts = 1 AND NOT sending AND status = 'waiting'") == 2
	})
	// A receiver that asks for one second is not asked every second, and nobody else waits for it.
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE next_attempt_at < now() + interval '30 seconds'") + scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.delivery_pauses"); n != 0 {
		t.Errorf("%d messages or channels have a short pause", n)
	}
	fake.Say(nil)
	a.exec("DELETE FROM plotgres.recipient_pauses") // Both said one second.
	a.exec("UPDATE plotgres.deliveries SET next_attempt_at = now()")
	a.modules.outbox.Wake("webhook")
	a.modules.outbox.Wake("teams")
	a.await("the messages", func() bool {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE status = 'sent'") == 2
	})
	ids := map[string]int{}
	for _, r := range fake.Requests() {
		if strings.Contains(r.Body, "20") && strings.Contains(r.Body, `"value":"20`) {
			t.Errorf("the value was sent: %s", r.Body)
		}
		if r.Host == "hooks.example.com:8443" {
			ids[r.Header.Get("Webhook-Id")]++
			if about := r.Message["alert"].(object); about["id"] != quiet || about["state"] != "triggered" || about["value"] != nil {
				t.Errorf("alert = %v", about)
			}
		}
	}
	if len(ids) != 1 {
		t.Errorf("the attempts have the identifiers %v", ids)
	}

	// Whoever loses the access sends nothing any more, and nobody can send to what was removed.
	loud := owner.alert(question, alertWhen(above10, "name", "Loud", "include", object{"value": true}, "destinations", []object{toNamed("webhook", "Stock")}))
	a.check(loud)
	a.await("the value", func() bool { n := fake.Requests(); return strings.Contains(n[len(n)-1].Body, `"value":"20"`) })
	before := len(fake.Requests())
	last := owner.alert(question, alertWhen(above10, "name", "Last", "destinations", []object{toNamed("webhook", "Stock")}))
	a.admin.send("DELETE", "/api/webhooks/"+id, nil).want(http.StatusNoContent)
	a.check(last)
	a.await("the report", func() bool { return len(mail.Messages()) == 1 })
	if got := mail.Messages()[0]; got.To != "TO:<"+owner.email+">" || !strings.Contains(got.Content, "to a webhook") || !strings.Contains(got.Content, "removed this address") ||
		strings.Contains(got.Content, "hunter2") || strings.Contains(got.Content, "hooks.example.com") {
		t.Errorf("report = %+v", got)
	}
	if n := len(fake.Requests()); n != before {
		t.Errorf("%d requests after the end", n-before)
	}
	list := a.admin.send("GET", "/api/deliveries", nil).want(http.StatusOK).body
	if strings.Contains(list+a.logs.String(), "hunter2") {
		t.Error("an address is in the list or in the log")
	}
}

func TestReportsGoToWebhooksAndTeams(t *testing.T) {
	t.Parallel()
	fake := receivers(t)
	a := newAPI(t, withPublicAddress)
	a.useWebhooks(fake)
	a.hook("Stock")
	a.admin.send("POST", "/api/webhooks", object{"channel": "teams", "name": "Sales", "address": teamsAddress}).want(http.StatusCreated)
	connection := a.connection()
	question := a.question(connection, "SELECT n AS id, 'note ' || n AS note FROM generate_series(1, 30) n ORDER BY n", "name", "Orders")
	owner := a.person("Owner", server.RoleViewer)
	a.grant(connection, owner, access.View)
	board := a.dashboard(cardFor(question))["id"]
	send := func() {
		t.Helper()
		id := owner.report(board, weekly("include_files", true, "destinations", []object{toNamed("webhook", "Stock"), toNamed("teams", "Sales")}))
		a.deliver(id)
	}
	send()
	a.post()
	a.awaitSent()
	got := fake.Requests()
	if len(got) != 2 {
		t.Fatalf("%d requests", len(got))
	}
	for _, r := range got {
		// The spaces of a table are not broken in Teams.
		if text := strings.ReplaceAll(r.Body, "\u00a0", " "); !strings.Contains(text, "note 4") || strings.Contains(text, "Orders.csv") || strings.Contains(text, "note 25") {
			t.Errorf("request = %s", r.Body)
		}
		if r.Message["type"] != "message" && (r.Message["type"] != "report" || r.Message["report"].(object)["name"] != "Weekly numbers") {
			t.Errorf("request = %s", r.Body)
		}
	}
	if a.contents() != 0 {
		t.Error("what was sent is still stored")
	}
}

// Another webhook with the name of a deleted one gets none of its messages, and is not held by its pause.
func TestADeletedWebhookLeavesNothingToItsSuccessor(t *testing.T) {
	t.Parallel()
	fake := receivers(t)
	a := newAPI(t, withPublicAddress)
	a.useWebhooks(fake)
	id, _ := a.hook("Stock")
	question := a.question(a.connection(), "SELECT 20 AS n")
	alert := a.admin.alert(question, alertWhen(above10, "destinations", []object{toNamed("webhook", "Stock")}))
	fake.Say(&testslack.Answer{Status: http.StatusTooManyRequests, Header: map[string]string{"Retry-After": "600"}})
	a.post()
	a.check(alert)
	pauses := func() int {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.recipient_pauses WHERE recipient = 'Stock' AND until > now() + interval '9 minutes'")
	}
	a.await("the pause", func() bool { return pauses() == 1 })
	a.await("the end of the attempt", func() bool {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE status = 'waiting' AND NOT sending") == 1
	})
	// Only a new address ends the pause.
	a.admin.send("PUT", "/api/webhooks/"+id, object{"new_signing_secret": true}).want(http.StatusOK)
	a.admin.send("PUT", "/api/webhooks/"+id, object{"address": hook("Stock")["address"]}).want(http.StatusOK)
	if pauses() != 1 {
		t.Error("a new secret or the same address ended the pause")
	}
	a.admin.send("PUT", "/api/webhooks/"+id, object{"address": "https://hooks.example.com:8443/hunter2-new"}).want(http.StatusOK)
	if pauses() != 0 {
		t.Error("the pause of the old address holds the new one")
	}
	fake.Say(nil)
	before := len(fake.Requests())
	a.admin.send("DELETE", "/api/webhooks/"+id, nil).want(http.StatusNoContent)
	a.hook("Stock")
	a.modules.outbox.Wake("webhook")
	a.await("the end of the message", func() bool {
		return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE status = 'failed' AND error = 'An administrator removed this address.'") == 1
	})
	if n := len(fake.Requests()); n != before {
		t.Errorf("the new webhook got %d messages of the old one", n-before)
	}
}

// An alert that goes on tells a new webhook at the next check, whatever became of the messages to the old one with this
// name, and however often it says the same again.
func TestAnAlertTellsTheSuccessorOfADeletedWebhook(t *testing.T) {
	t.Parallel()
	const removed = "An administrator removed this address."
	for name, test := range map[string]struct {
		answer int // of the old webhook
		// then is what happens between the two webhooks, or after the new one is there.
		between, after func(a *api)
		// kept is without another webhook.
		kept bool
		// reason is why the message to the old one was not sent, or empty if it was.
		reason string
	}{
		"its message waits":       {answer: http.StatusServiceUnavailable, reason: removed},
		"its message has expired": {answer: http.StatusServiceUnavailable, reason: removed, after: func(a *api) { a.modules.outbox.Wake("webhook"); a.awaitFailed(3) }},
		"its message is on its way and fails": {
			answer: http.StatusServiceUnavailable, reason: "status 503",
			between: func(a *api) {
				a.exec("UPDATE plotgres.deliveries SET sending = true, next_attempt_at = now() + interval '2 minutes' WHERE kind = 'alert'")
			},
			after: func(a *api) {
				a.exec("UPDATE plotgres.deliveries SET sending = false, status = 'failed', finished_at = now(), error = 'It answered with the HTTP status 503.' WHERE kind = 'alert'")
			},
		},
		"its message had failed":          {answer: http.StatusNotFound, reason: "status 404", between: func(a *api) { a.awaitFailed(3) }},
		"its message was sent":            {answer: http.StatusOK},
		"it stays after a failed message": {answer: http.StatusNotFound, reason: "status 404", between: func(a *api) { a.awaitFailed(3) }, kept: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mail, fake := (&testsmtp.Server{}).Start(t), receivers(t)
			a := newAPI(t, withMail(mail))
			a.useWebhooks(fake)
			id, _ := a.hook("Stock")
			question := a.question(a.connection(), "SELECT 20 AS n")
			alerts := map[string]string{}
			for kind, repeat := range map[string]object{
				"once": {"kind": "once"}, "every check": {"kind": "every_check"}, "after a pause": {"kind": "after_pause", "pause_minutes": 600},
			} {
				alerts[kind] = a.admin.alert(question, alertWhen(above10, "repeat", repeat, "destinations", []object{toNamed("webhook", "Stock")}))
			}
			fake.Say(&testslack.Answer{Status: test.answer})
			a.post()
			a.check(alerts["once"])
			a.await("the attempts", func() bool {
				return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE kind = 'alert' AND attempts = 1 AND NOT sending") == 3
			})
			if test.between != nil {
				test.between(a)
			}
			if !test.kept {
				a.admin.send("DELETE", "/api/webhooks/"+id, nil).want(http.StatusNoContent)
				a.hook("Stock")
			}
			fake.Say(nil)
			if test.after != nil {
				test.after(a)
			}
			before := len(fake.Requests())
			a.check(alerts["once"])
			// Nothing is on its way any more, so whatever is missing does not come.
			a.modules.outbox.Wake("webhook")
			a.await("the end of all messages", func() bool {
				return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE status = 'waiting'") == 0
			})
			told := map[string]int{}
			for _, r := range fake.Requests()[before:] {
				told[r.Message["alert"].(object)["id"].(string)]++
			}
			want := 1
			if test.kept {
				want = 0
			}
			for kind, alert := range alerts {
				if told[alert] != want {
					t.Errorf("%s: the webhook got %d messages, want %d", kind, told[alert], want)
				}
				history := a.admin.send("GET", "/api/alerts/"+alert+"/checks", nil).want(http.StatusOK).body
				if test.reason != "" && !strings.Contains(history, test.reason) {
					t.Errorf("%s: the history does not say %q: %s", kind, test.reason, history)
				}
			}
			wantReports := 1 // One a day for a recipient.
			if test.reason == "" || test.after != nil && test.between != nil {
				wantReports = 0 // Nothing failed, or not through the outbox.
			}
			if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE kind = 'delivery_failed' AND status = 'sent'"); n != wantReports {
				t.Errorf("the owner got %d reports, want %d", n, wantReports)
			}
			// Now it knows, so only the one that repeats itself each time says it again.
			if test.kept {
				return
			}
			before = len(fake.Requests())
			a.check(alerts["once"])
			a.await("the end of all messages", func() bool {
				return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE status = 'waiting'") == 0
			})
			if got := fake.Requests()[before:]; len(got) != 1 || got[0].Message["alert"].(object)["id"] != alerts["every check"] {
				t.Errorf("%d more messages, want one of the alert that tells every check", len(got))
			}
		})
	}
}

// awaitFailed waits until this many messages of alerts have failed for good.
func (a *api) awaitFailed(count int) {
	a.t.Helper()
	a.await("the failed messages", func() bool {
		return scan[int](a.t, a.metadata, "SELECT count(*) FROM plotgres.deliveries WHERE kind = 'alert' AND status = 'failed'") == count
	})
}
