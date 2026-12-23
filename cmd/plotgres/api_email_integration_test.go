//go:build integration

package main

import (
	"fmt"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

// withMail configures email through a server of the test.
func withMail(server *testsmtp.Server) func(*config.Config) {
	return func(c *config.Config) {
		c.PublicOrigin = "https://plotgres.example.com"
		c.SMTP = &config.SMTP{Host: "localhost", Port: server.Port, TLS: config.SMTPDisable,
			From: mail.Address{Name: "Plotgres", Address: "plotgres@example.com"}, AllowedDomains: []string{"example.com"}}
	}
}

func (p *person) deliveries(query string) (deliveries []object, next any) {
	p.a.t.Helper()
	page := p.send("GET", "/api/deliveries"+query, nil).want(http.StatusOK).decode()
	for _, delivery := range page["deliveries"].([]any) {
		deliveries = append(deliveries, delivery.(object))
	}
	return deliveries, page["next_before"]
}

func TestEmailSettingsAndTest(t *testing.T) {
	t.Parallel()
	server := (&testsmtp.Server{}).Start(t)
	a := newAPI(t, withMail(server))
	settings := a.admin.send("GET", "/api/email", nil).want(http.StatusOK).decode()["settings"].(object)
	want := object{"host": "localhost", "port": float64(server.Port), "tls": "disable", "username": "", "from": "Plotgres <plotgres@example.com>", "allowed_domains": []any{"example.com"}}
	if fmt.Sprint(settings) != fmt.Sprint(want) {
		t.Errorf("settings = %v, want %v", settings, want)
	}
	a.admin.send("POST", "/api/email/test", nil).want(http.StatusNoContent)
	if got := server.Messages(); len(got) != 1 || got[0].To != "TO:<"+a.admin.email+">" {
		t.Fatalf("messages = %v", got)
	}

	refusing := (&testsmtp.Server{Answers: map[string]string{"MAIL": "553 5.7.1 not your address"}}).Start(t)
	b := newAPI(t, withMail(refusing))
	got := b.admin.send("POST", "/api/email/test", nil)
	got.wantError(http.StatusUnprocessableEntity, "email_failed")
	if !strings.Contains(got.body, "553 5.7.1 not your address") {
		t.Errorf("the answer is %s", got.body)
	}
	for range 4 {
		b.admin.send("POST", "/api/email/test", nil).wantError(http.StatusUnprocessableEntity, "email_failed")
	}
	b.admin.send("POST", "/api/email/test", nil).wantError(http.StatusTooManyRequests, "too_many_tests")
	if _, next := b.admin.deliveries(""); next != nil {
		t.Error("a test is in the list")
	}
}

func TestFailedDeliveriesAreVisible(t *testing.T) {
	t.Parallel()
	server := (&testsmtp.Server{Answers: map[string]string{"RCPT": "550 no such mailbox"}}).Start(t)
	a := newAPI(t, withMail(server))
	a.work()
	invited := a.admin.send("POST", "/api/users", object{"email": "bo@example.com", "name": "Bo", "role": "viewer", "send_email": true}).want(http.StatusCreated).id()
	var failed []object
	a.await("the failure", func() bool {
		failed, _ = a.admin.deliveries("?user_id=" + invited)
		return len(failed) == 1 && failed[0]["status"] == "failed"
	})
	got := failed[0]
	if got["error"] != "The server refused the recipient: 550 no such mailbox." || got["recipient"] != "bo@example.com" || got["kind"] != "invitation" ||
		got["user"].(object)["name"] != "Bo" || got["next_attempt_at"] != nil || got["finished_at"] == nil || got["attempts"] != float64(1) {
		t.Errorf("delivery = %v", got)
	}
	if events := a.admin.events(""); describe(events[0]) != "Admin password_email_requested user=Bo" {
		t.Errorf("the last event is %s", describe(events[0]))
	}

	a.exec(`INSERT INTO plotgres.deliveries (channel, kind, user_id, recipient, expires_at, created_at)
		SELECT 'email', 'invitation', $1, 'n' || i, now(), now() - i / 9 * interval '1 day' FROM generate_series(1, 119) i`, a.admin.id)
	a.exec("UPDATE plotgres.deliveries SET next_attempt_at = now() + interval '1 day' WHERE status = 'waiting'")
	var seen []string
	for query := ""; ; {
		page, next := a.admin.deliveries(query)
		for _, delivery := range page {
			seen = append(seen, delivery["id"].(string))
		}
		if next == nil {
			break
		}
		query = "?before=" + next.(string)
	}
	slices.Sort(seen)
	if len(seen) != 120 || len(slices.Compact(seen)) != 120 {
		t.Errorf("the pages have %d messages", len(seen))
	}
	if others, _ := a.admin.deliveries("?user_id=" + invited); len(others) != 1 {
		t.Errorf("%d messages to one user", len(others))
	}
	a.admin.send("GET", "/api/deliveries?user_id=x", nil).want(http.StatusNotFound)
	a.admin.send("GET", "/api/deliveries?before=x", nil).wantError(http.StatusUnprocessableEntity, "invalid_before")
}
