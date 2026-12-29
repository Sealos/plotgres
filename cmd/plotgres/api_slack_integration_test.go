//go:build integration

package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/address/addresstest"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/slack"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/testslack"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

const (
	slackToken   = "xoxb-hunter2-token"
	slackWebhook = "https://hooks.slack.com/services/T000/B000/hunter2"
)

// home is where people open the Plotgres of a test that has a public address.
var home = addresstest.At("https://plotgres.example.com")

func withPublicAddress(c *config.Config) { c.PublicAddress = home }

// useSlack makes a instance reach the server of the test in place of Slack.
func (a *api) useSlack(fake *testslack.Server) {
	a.modules.slack.UseNetwork(slack.Network{Dial: fake.Dial, Roots: fake.Roots})
}

func viaToken(changes ...any) object {
	return with(object{"method": "bot_token", "secret": slackToken, "default_channel": "#alerts", "channels": []string{"sales", "C0123456789"}}, changes...)
}

func TestSlackIsConnectedInTheApp(t *testing.T) {
	t.Parallel()
	fake := new(testslack.Server).Start(t)
	a := newAPI(t, withPublicAddress)
	b := a.another()
	a.useSlack(fake)
	b.useSlack(fake)
	editor := a.person("Editor", server.RoleEditor)

	if got := a.admin.send("GET", "/api/slack", nil).want(http.StatusOK).decode(); got["settings"] != nil {
		t.Errorf("settings = %v", got)
	}
	a.admin.send("POST", "/api/slack/test", object{}).wantError(http.StatusConflict, "slack_not_configured")
	if got := editor.send("GET", "/api/slack/channels", nil).want(http.StatusOK).decode(); fmt.Sprint(got) != "map[channels:[] default:<nil>]" {
		t.Errorf("channels = %v", got)
	}

	saved := a.admin.send("PUT", "/api/slack", viaToken()).want(http.StatusOK)
	want := "map[channels:[#alerts #sales C0123456789] default_channel:#alerts method:bot_token source:app]"
	if got := fmt.Sprint(saved.decode()["settings"]); got != want {
		t.Errorf("settings = %s", got)
	}
	// The other instance knows it at once.
	admin := a.admin.at(b)
	shown := admin.send("GET", "/api/slack", nil).want(http.StatusOK)
	if got := fmt.Sprint(shown.decode()["settings"]); got != want {
		t.Errorf("at the other instance: %s", got)
	}
	if strings.Contains(saved.body+shown.body, "hunter2") {
		t.Errorf("the token is in an answer: %s", shown.body)
	}
	if n := scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.slack_workspace w WHERE w::text LIKE '%hunter2%' OR position('hunter2'::bytea IN ciphertext) > 0 OR length(ciphertext) < 30"); n != 0 {
		t.Error("the token is stored as it is")
	}
	admin.send("POST", "/api/slack/test", object{}).want(http.StatusNoContent)
	admin.send("POST", "/api/slack/test", object{"channel": "C0123456789"}).want(http.StatusNoContent)
	admin.send("POST", "/api/slack/test", object{"channel": "#other"}).wantError(http.StatusUnprocessableEntity, "channel_not_allowed")
	got := fake.Requests()
	if len(got) != 2 || got[0].Message["channel"] != "#alerts" || got[1].Message["channel"] != "C0123456789" || got[0].Authorization != "Bearer "+slackToken ||
		!strings.Contains(got[0].Body, home.String()) {
		t.Errorf("requests = %+v", got)
	}
	if got := editor.send("GET", "/api/slack/channels", nil).want(http.StatusOK).decode(); fmt.Sprint(got) != "map[channels:[#alerts #sales C0123456789] default:#alerts]" {
		t.Errorf("channels = %v", got)
	}

	// Without a secret, the stored one stays, but only for the same way.
	a.admin.send("PUT", "/api/slack", viaToken("secret", nil, "default_channel", "sales", "channels", []string{})).want(http.StatusOK)
	a.admin.send("POST", "/api/slack/test", object{}).want(http.StatusNoContent)
	if got := fake.Requests()[2]; got.Message["channel"] != "#sales" || got.Authorization != "Bearer "+slackToken {
		t.Errorf("request = %+v", got)
	}
	a.admin.send("PUT", "/api/slack", object{"method": "webhook"}).wantError(http.StatusUnprocessableEntity, "secret_required")
	// Slack asked the earlier workspace to wait, not the new one.
	pauses := func() int { return scan[int](t, a.metadata, "SELECT count(*) FROM plotgres.delivery_pauses") }
	pause := func() {
		if _, err := a.metadata.Exec(t.Context(), "INSERT INTO plotgres.delivery_pauses VALUES ('slack', now() + interval '1 hour')"); err != nil {
			t.Fatal(err)
		}
	}
	pause()
	a.admin.send("PUT", "/api/slack", viaToken("secret", nil, "default_channel", "sales", "channels", []string{})).want(http.StatusOK)
	if pauses() != 1 {
		t.Error("the pause ended although the token is the same")
	}
	a.admin.send("PUT", "/api/slack", object{"method": "webhook", "secret": slackWebhook}).want(http.StatusOK)
	if pauses() != 0 {
		t.Error("the new workspace waits for the earlier one")
	}
	pause()
	a.admin.send("POST", "/api/slack/test", object{}).want(http.StatusNoContent)
	if got := fake.Requests()[3]; got.Host != "hooks.slack.com" || got.Path != "/services/T000/B000/hunter2" {
		t.Errorf("request = %+v", got)
	}
	if got := editor.send("GET", "/api/slack/channels", nil).want(http.StatusOK).decode(); fmt.Sprint(got) != "map[channels:[webhook] default:webhook]" {
		t.Errorf("channels = %v", got)
	}
	a.admin.send("PUT", "/api/slack", object{"method": "webhook"}).want(http.StatusOK) // Changes nothing.
	a.admin.send("DELETE", "/api/slack", nil).want(http.StatusNoContent)
	a.admin.send("DELETE", "/api/slack", nil).want(http.StatusNoContent)
	if pauses() != 0 {
		t.Error("the pause stayed without a workspace")
	}
	if n := scan[int](t, a.metadata, "SELECT (SELECT count(*) FROM plotgres.slack_workspace) + (SELECT count(*) FROM plotgres.slack_channels)"); n != 0 {
		t.Errorf("%d rows are left", n)
	}

	var events []string
	for _, event := range a.admin.events("?kind=slack") {
		events = append(events, describe(event))
	}
	wantEvents := []string{
		"Admin slack_disconnected",
		"Admin slack_changed slack_method:bot_token>webhook slack_default_channel:#sales> slack_channels:#sales> slack_secret",
		"Admin slack_changed slack_default_channel:#alerts>#sales slack_channels:#alerts, #sales, C0123456789>#sales",
		"Admin slack_connected slack_method:>bot_token slack_default_channel:>#alerts slack_channels:>#alerts, #sales, C0123456789 slack_secret",
	}
	if strings.Join(events, "\n") != strings.Join(wantEvents, "\n") {
		t.Errorf("events:\n%s", strings.Join(events, "\n"))
	}
	if logs := a.logs.String() + b.logs.String(); strings.Contains(logs, "hunter2") {
		t.Error("the log has a secret")
	}
}

func TestWrongSettingsForSlackAreRefused(t *testing.T) {
	t.Parallel()
	a := newAPI(t, withPublicAddress)
	for name, test := range map[string]struct {
		body object
		code string
	}{
		"no method":              {object{"secret": slackToken}, "invalid_method"},
		"another host":           {object{"method": "webhook", "secret": "https://example.com/services/T/B/hunter2"}, "invalid_secret"},
		"a host that looks like": {object{"method": "webhook", "secret": "https://hooks.slack.com@example.com/services/T/B/hunter2"}, "invalid_secret"},
		"a webhook as the token": {viaToken("secret", slackWebhook), "invalid_secret"},
		"a header in the token":  {viaToken("secret", slackToken+"\r\nX-Hunter2: 1"), "invalid_secret"},
		"an empty token":         {viaToken("secret", ""), "invalid_secret"},
		"no token":               {viaToken("secret", nil), "secret_required"},
		"no default channel":     {viaToken("default_channel", ""), "invalid_default_channel"},
		"a person as a channel":  {viaToken("channels", []string{"@Bo"}), "invalid_channels"},
		"a mention as a channel": {viaToken("channels", []string{"<!channel>"}), "invalid_channels"},
		"channels of a webhook":  {object{"method": "webhook", "secret": slackWebhook, "channels": []string{"a"}}, "invalid_channels"},
	} {
		got := a.admin.send("PUT", "/api/slack", test.body)
		got.wantError(http.StatusUnprocessableEntity, test.code)
		if strings.Contains(strings.ToLower(got.body), "hunter2") {
			t.Errorf("%s: the answer has the secret: %s", name, got.body)
		}
	}
	many := make([]string, 101)
	for i := range many {
		many[i] = fmt.Sprintf("c%d", i)
	}
	a.admin.send("PUT", "/api/slack", viaToken("channels", many)).wantError(http.StatusUnprocessableEntity, "invalid_channels")
	newAPI(t).admin.send("PUT", "/api/slack", viaToken()).wantError(http.StatusConflict, "public_url_required")
}

func TestSlackSetByTheServer(t *testing.T) {
	t.Parallel()
	fake := new(testslack.Server).Start(t)
	a := newAPI(t, withPublicAddress, func(c *config.Config) {
		c.Slack = &config.Slack{Method: config.SlackWebhook, Secret: config.NewSecret([]byte(slackWebhook))}
	})
	a.useSlack(fake)
	// What was connected in the app before does not count.
	a.exec("INSERT INTO plotgres.slack_workspace (method, ciphertext, key_id) VALUES ('bot_token', 'x', 'x')")
	got := a.admin.send("GET", "/api/slack", nil).want(http.StatusOK)
	if fmt.Sprint(got.decode()["settings"]) != "map[channels:[] default_channel: method:webhook source:environment]" || strings.Contains(got.body, "hunter2") {
		t.Errorf("settings = %s", got.body)
	}
	a.admin.send("PUT", "/api/slack", viaToken()).wantError(http.StatusConflict, "slack_set_by_server")
	a.admin.send("DELETE", "/api/slack", nil).wantError(http.StatusConflict, "slack_set_by_server")
	a.admin.send("POST", "/api/slack/test", object{}).want(http.StatusNoContent)

	fake.Say(&testslack.Answer{Status: 404, Body: "no_service"})
	for range 4 {
		got := a.admin.send("POST", "/api/slack/test", object{})
		got.wantError(http.StatusUnprocessableEntity, "slack_failed")
		if !strings.Contains(got.body, "webhook does not exist any more") {
			t.Errorf("the answer is %s", got.body)
		}
	}
	a.admin.send("POST", "/api/slack/test", object{}).wantError(http.StatusTooManyRequests, "too_many_tests")
	if strings.Contains(a.logs.String(), "hunter2") {
		t.Error("the log has the address")
	}
}

// The key that encrypts can be replaced, and saving once more brings the new one.
func TestTheKeyForSlackIsReplaced(t *testing.T) {
	t.Parallel()
	fake := new(testslack.Server).Start(t)
	a := newAPI(t, withPublicAddress)
	a.useSlack(fake)
	a.admin.send("PUT", "/api/slack", viaToken()).want(http.StatusOK)

	old := a.config.EncryptionKey
	key := make([]byte, 32)
	key[0] = 1
	a.config.EncryptionKey, a.config.PreviousEncryptionKeys = config.NewSecret(key), []config.Secret{old}
	b := a.another()
	b.useSlack(fake)
	b.admin.at(b).send("POST", "/api/slack/test", object{}).want(http.StatusNoContent)
	b.admin.at(b).send("PUT", "/api/slack", viaToken("secret", nil)).want(http.StatusOK)

	a.config.PreviousEncryptionKeys = nil
	c := a.another()
	c.useSlack(fake)
	c.admin.at(c).send("POST", "/api/slack/test", object{}).want(http.StatusNoContent)

	a.config.EncryptionKey = old
	d := a.another()
	d.useSlack(fake)
	got := d.admin.at(d).send("POST", "/api/slack/test", object{})
	got.wantError(http.StatusUnprocessableEntity, "slack_failed")
	if !strings.Contains(got.body, "encrypted with another key") {
		t.Errorf("the answer is %s", got.body)
	}
	d.admin.at(d).send("PUT", "/api/slack", viaToken("secret", nil)).wantError(http.StatusUnprocessableEntity, "secret_required")

	// The setting for the links can be removed later.
	d.config.PublicAddress = address.Public{}
	e := d.another()
	e.useSlack(fake)
	e.admin.at(e).send("POST", "/api/slack/test", object{}).wantError(http.StatusConflict, "public_url_required")
	if accepted, err := e.modules.outbox.Accepts(t.Context(), delivery.Destination{Channel: delivery.Slack, Recipient: "#alerts"}); accepted || err != nil {
		t.Errorf("messages without a link are accepted: %v", err)
	}

	// Whoever can write to the database cannot send the token to the other host.
	a.exec("UPDATE plotgres.slack_workspace SET method = 'webhook'")
	c.admin.at(c).send("POST", "/api/slack/test", object{}).wantError(http.StatusUnprocessableEntity, "slack_failed")
}

// A message goes through the outbox. When the channel is gone, its owner gets an email.
func TestAMessageToSlackIsSentOrReported(t *testing.T) {
	t.Parallel()
	mail := (&testsmtp.Server{}).Start(t)
	fake := new(testslack.Server).Start(t)
	a := newAPI(t, withMail(mail))
	a.useSlack(fake)
	a.admin.send("PUT", "/api/slack", viaToken()).want(http.StatusOK)
	owner := a.person("Owner", server.RoleEditor)
	outbox := a.modules.outbox
	// No kind of its own goes to Slack yet, so this one stands for an alert.
	outbox.Compose(delivery.Invitation, func(context.Context, pgx.Tx, delivery.Request) (delivery.Message, error) {
		return delivery.Message{Title: "Too few orders", Fields: []delivery.Field{{Name: "Value", Value: "<!channel> 3"}}}, nil
	})
	add := func(channel string) {
		t.Helper()
		to := delivery.Destination{Channel: delivery.Slack, Recipient: channel}
		if accepted, err := outbox.Accepts(t.Context(), to); err != nil || !accepted {
			t.Errorf("%s: %v, %v", channel, accepted, err)
		}
		err := store.InTx(t.Context(), a.pool, func(tx pgx.Tx) error {
			return outbox.Add(t.Context(), tx, delivery.Request{To: to, Kind: delivery.Invitation, UserID: owner.id, Within: time.Hour})
		})
		if err != nil {
			t.Fatal(err)
		}
		outbox.Wake(delivery.Slack)
	}
	a.work()
	add("#sales")
	a.await("the message", func() bool { return len(fake.Requests()) == 1 })
	if got := fake.Requests()[0]; got.Message["channel"] != "#sales" || !strings.Contains(got.Body, "Too few orders") || strings.Contains(got.Body, "<!channel>") {
		t.Errorf("request = %+v", got)
	}
	fake.Say(&testslack.Answer{Status: 200, Body: `{"ok":false,"error":"is_archived"}`})
	add("#alerts")
	a.await("the report", func() bool { return len(mail.Messages()) == 1 })
	if got := mail.Messages()[0]; got.To != "TO:<"+owner.email+">" || !strings.Contains(got.Content, "The channel is archived") || !strings.Contains(got.Content, "#alerts") {
		t.Errorf("report = %+v", got)
	}
	list, _ := a.admin.deliveries("")
	if len(list) != 3 || list[1]["channel"] != "slack" || list[1]["recipient"] != "#alerts" || list[1]["status"] != "failed" {
		t.Errorf("messages = %v", list)
	}
}
