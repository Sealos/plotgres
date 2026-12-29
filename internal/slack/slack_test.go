package slack

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/testslack"
)

const (
	token   = "xoxb-made-up-token"
	webhook = "https://hooks.slack.com/services/T000/B000/madeup"
)

var message = delivery.Message{Title: "A title", Paragraphs: []string{"Some text."}}

func withToken() *config.Slack {
	return &config.Slack{Method: config.SlackBotToken, Secret: config.NewSecret([]byte(token)), DefaultChannel: "#alerts", Channels: []string{"#alerts", "C0123456789"}}
}

func withWebhook() *config.Slack {
	return &config.Slack{Method: config.SlackWebhook, Secret: config.NewSecret([]byte(webhook))}
}

// serviceFor has the settings of an environment, and reaches only the server of the test.
func serviceFor(server *testslack.Server, settings *config.Slack) *Service {
	s := New(nil, slog.New(slog.DiscardHandler), nil, address.MustParse("https://plotgres.example.com"), settings)
	s.UseNetwork(Network{Dial: server.Dial, Roots: server.Roots})
	return s
}

func failureOf(t *testing.T, err error) *delivery.Error {
	t.Helper()
	failure := new(delivery.Error)
	if !errors.As(err, &failure) {
		t.Fatalf("error = %v", err)
	}
	for _, secret := range []string{token, webhook, "madeup"} {
		if strings.Contains(fmt.Sprintf("%v %+v", err, failure), secret) {
			t.Errorf("the reason has the secret: %v", err)
		}
	}
	return failure
}

func TestBothWays(t *testing.T) {
	t.Parallel()
	server := new(testslack.Server).Start(t)
	if err := serviceFor(server, withToken()).Send(t.Context(), "C0123456789", message); err != nil {
		t.Fatal(err)
	}
	if err := serviceFor(server, withWebhook()).Send(t.Context(), delivery.SlackWebhook, message); err != nil {
		t.Fatal(err)
	}
	got := server.Requests()
	if len(got) != 2 {
		t.Fatalf("%d requests", len(got))
	}
	if r := got[0]; r.Host != "slack.com" || r.Path != "/api/chat.postMessage" || r.Authorization != "Bearer "+token || r.Message["channel"] != "C0123456789" ||
		r.ContentType != "application/json; charset=utf-8" || strings.Contains(r.Body, token) {
		t.Errorf("with a token: %+v", r)
	}
	if r := got[1]; r.Host != "hooks.slack.com" || r.Path != "/services/T000/B000/madeup" || r.Authorization != "" || r.Message["channel"] != nil {
		t.Errorf("with a webhook: %+v", r)
	}
	if server.Dialled() != "slack.com hooks.slack.com" {
		t.Errorf("dialled %s", server.Dialled())
	}
}

func TestOnlyTheChosenChannels(t *testing.T) {
	t.Parallel()
	server := new(testslack.Server).Start(t)
	for recipient, want := range map[string]bool{"#alerts": true, "C0123456789": true, "alerts": false, "#other": false, "": false, delivery.SlackWebhook: false} {
		s := serviceFor(server, withToken())
		if got, err := s.Accepts(t.Context(), recipient); got != want || err != nil {
			t.Errorf("Accepts(%q) = %v, %v", recipient, got, err)
		}
		if want {
			continue
		}
		if failure := failureOf(t, s.Send(t.Context(), recipient, message)); !failure.Permanent {
			t.Errorf("%q: %+v", recipient, failure)
		}
	}
	if got, err := serviceFor(server, withWebhook()).Accepts(t.Context(), "#alerts"); got || err != nil {
		t.Errorf("a webhook accepts another channel: %v", err)
	}
	if n := len(server.Requests()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

// The errors are from the reference of chat.postMessage and the guide for webhooks.
func TestAnswers(t *testing.T) {
	t.Parallel()
	server := new(testslack.Server).Start(t)
	api := func(code string) *testslack.Answer {
		return &testslack.Answer{Status: 200, Body: `{"ok":false,"error":"` + code + `"}`}
	}
	hook := func(status int, code string) *testslack.Answer { return &testslack.Answer{Status: status, Body: code} }
	for _, test := range []struct {
		settings   *config.Slack
		answer     *testslack.Answer
		want       string
		permanent  bool
		retryAfter time.Duration
	}{
		{withToken(), api("token_revoked"), "does not accept the token", true, 0},
		{withToken(), api("invalid_auth"), "does not accept the token", true, 0},
		{withToken(), api("account_inactive"), "does not accept the token", true, 0},
		{withToken(), api("channel_not_found"), "does not know the channel", true, 0},
		{withToken(), api("is_archived"), "archived", true, 0},
		{withToken(), api("not_in_channel"), "not in the channel", true, 0},
		{withToken(), api("missing_scope"), "chat:write", true, 0},
		{withToken(), api("a_new_error"), "did not take the message (a_new_error)", true, 0},
		{withToken(), api("internal_error"), "(internal_error)", false, 0},
		{withToken(), api("service_unavailable"), "(service_unavailable)", false, 0},
		{withToken(), &testslack.Answer{Status: 429, Header: map[string]string{"Retry-After": "30"}, Body: `{"ok":false,"error":"ratelimited"}`}, "too many", false, 30 * time.Second},
		{withToken(), &testslack.Answer{Status: 429, Header: map[string]string{"Retry-After": "99999999"}}, "too many", false, time.Hour},
		{withToken(), &testslack.Answer{Status: 429, Header: map[string]string{"Retry-After": "-5"}}, "too many", false, 0},
		{withToken(), api("rate_limited"), "too many", false, 0},
		{withToken(), &testslack.Answer{Status: 503, Body: "<html>" + token}, "HTTP status 503", false, 0},
		{withToken(), &testslack.Answer{Status: 200, Body: `{"ok":false,"error":"` + token + `"}`}, "HTTP status 200", false, 0},
		{withToken(), &testslack.Answer{Status: 200, Body: "ok"}, "HTTP status 200", false, 0},
		{withWebhook(), hook(404, "no_service"), "webhook does not exist", true, 0},
		{withWebhook(), hook(410, "channel_is_archived"), "archived", true, 0},
		{withWebhook(), hook(404, "channel_not_found"), "does not know the channel", true, 0},
		{withWebhook(), hook(403, "action_prohibited"), "rules of the workspace", true, 0},
		{withWebhook(), hook(400, "invalid_payload"), "(invalid_payload)", true, 0},
		{withWebhook(), hook(500, "rollup_error"), "(rollup_error)", false, 0},
		{withWebhook(), hook(500, "something_else"), "(something_else)", false, 0},
		{withWebhook(), hook(404, webhook), "HTTP status 404", false, 0},
		{withWebhook(), &testslack.Answer{Status: 429, Header: map[string]string{"Retry-After": "1"}}, "too many", false, time.Second},
	} {
		server.Say(test.answer)
		recipient := recipients(test.settings)[0]
		failure := failureOf(t, serviceFor(server, test.settings).Send(t.Context(), recipient, message))
		if !strings.Contains(failure.Reason, test.want) || failure.Permanent != test.permanent || failure.RetryAfter != test.retryAfter {
			t.Errorf("%+v: %+v", *test.answer, failure)
		}
	}
}

func TestRequestsStayAtSlack(t *testing.T) {
	t.Parallel()
	t.Run("redirects", func(t *testing.T) {
		t.Parallel()
		server := new(testslack.Server).Start(t)
		for _, target := range []string{"https://evil.example.com/", "https://slack.com/other"} {
			server.Say(&testslack.Answer{Status: 307, Header: map[string]string{"Location": target}})
			if failure := failureOf(t, serviceFor(server, withToken()).Send(t.Context(), "#alerts", message)); failure.Permanent {
				t.Errorf("failure = %+v", failure)
			}
		}
		if n := len(server.Requests()); n != 2 || strings.Contains(server.Dialled(), "evil") {
			t.Errorf("%d requests to %s", n, server.Dialled())
		}
	})
	t.Run("other hosts", func(t *testing.T) {
		t.Parallel()
		server := new(testslack.Server).Start(t)
		client := newClient(Network{Dial: server.Dial, Roots: server.Roots})
		for _, address := range []string{"https://example.com/", "http://slack.com/", "https://slack.com.example.com/", "https://slack.com:8443/", "https://files.slack.com/"} {
			request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, address, nil)
			if err != nil {
				t.Fatal(err)
			}
			if response, err := client.Do(request); err == nil {
				_ = response.Body.Close()
				t.Errorf("%s got a request", address)
			}
		}
		if server.Dialled() != "" {
			t.Errorf("dialled %s", server.Dialled())
		}
	})
	// The certificate decides, whatever a name leads to.
	for name, server := range map[string]*testslack.Server{"another host": {Hosts: []string{"example.com"}}, "an unknown authority": {}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			server.Start(t)
			if name == "an unknown authority" {
				server.Roots = nil
			}
			for _, settings := range []*config.Slack{withToken(), withWebhook()} {
				failure := failureOf(t, serviceFor(server, settings).Send(t.Context(), recipients(settings)[0], message))
				if !strings.Contains(failure.Reason, "certificate") || failure.Permanent {
					t.Errorf("failure = %+v", failure)
				}
			}
			if len(server.Requests()) != 0 {
				t.Error("it got a request")
			}
		})
	}
}

// texts returns every text object in a request, with its type.
func texts(value any) (found []map[string]any) {
	switch value := value.(type) {
	case map[string]any:
		if _, ok := value["text"].(string); ok && value["type"] != nil {
			found = append(found, value)
		}
		for _, inner := range value {
			found = append(found, texts(inner)...)
		}
	case []any:
		for _, inner := range value {
			found = append(found, texts(inner)...)
		}
	}
	return found
}

// Values come from a query, so they must not call people, name channels or make links.
func TestValuesCannotMentionOrLink(t *testing.T) {
	t.Parallel()
	server := new(testslack.Server).Start(t)
	const hostile = "<!channel> <!here> <@U012AB3CD> <#C123ABC456> <!subteam^S123> <https://evil.example.com|Click> @everyone https://evil.example.com &lt;!channel&gt; *b* :tada:\x00"
	m := delivery.Message{
		Title: hostile, Paragraphs: []string{hostile}, Fields: []delivery.Field{{Name: hostile, Value: hostile}}, Note: hostile,
		Link: &delivery.Link{Label: "a|b>\n" + hostile, URL: "https://plotgres.example.com/q?a=1&b=<!channel>|x"},
	}
	for _, settings := range []*config.Slack{withToken(), withWebhook()} {
		if err := serviceFor(server, settings).Send(t.Context(), recipients(settings)[0], m); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range server.Requests() {
		if r.Message["parse"] != "none" || r.Message["mrkdwn"] != false || r.Message["link_names"] != false || r.Message["unfurl_links"] != false || r.Message["unfurl_media"] != false {
			t.Errorf("the text can be parsed: %s", r.Body)
		}
		if text := r.Message["text"].(string); strings.ContainsAny(text, "<>") || !strings.HasPrefix(text, "&lt;!channel&gt; ") {
			t.Errorf("text = %s", text)
		}
		found := texts(r.Message["blocks"])
		if len(found) != 5 {
			t.Fatalf("%d texts in %s", len(found), r.Body)
		}
		links := 0
		for _, text := range found {
			content := text["text"].(string)
			if text["type"] == "plain_text" {
				if strings.ContainsAny(content, "<>\x00") || text["emoji"] != false || strings.Contains(content, "&lt;!channel&gt; *b*") {
					t.Errorf("plain text = %v", text)
				}
				continue
			}
			links++
			// Only the link itself has these characters.
			if text["verbatim"] != true || !strings.HasPrefix(content, "<https://plotgres.example.com/q?a=1&amp;b=%3C!channel%3E%7Cx|a/b&gt; ") ||
				strings.Count(content, "<") != 1 || strings.Count(content, ">") != 1 || strings.Count(content, "|") != 1 || !strings.HasSuffix(content, ">") {
				t.Errorf("link = %v", text)
			}
		}
		if links != 1 {
			t.Errorf("%d formatted texts", links)
		}
	}
}

func TestLongAndEmptyTexts(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("<", 5000)
	m := delivery.Message{Title: long, Paragraphs: make([]string, 100), Note: long}
	for i := range 100 {
		m.Paragraphs[i] = strings.Repeat("😀", 5000)
		m.Fields = append(m.Fields, delivery.Field{Name: "a", Value: long})
	}
	p := compose("#alerts", m)
	if len(p.Blocks) > 50 {
		t.Errorf("%d blocks", len(p.Blocks))
	}
	check := func(content string, most int) {
		t.Helper()
		if n := len(utf16.Encode([]rune(content))); n > most || n < most-10 || !strings.HasSuffix(content, "…") || strings.HasSuffix(strings.TrimSuffix(content, "…"), "&l") {
			t.Errorf("a text has %d of %d characters and ends with %q", n, most, content[len(content)-8:])
		}
	}
	for _, b := range p.Blocks {
		if len(b.Fields) > 10 {
			t.Errorf("%d fields", len(b.Fields))
		}
		for _, f := range b.Fields {
			check(f.Text, 2000)
		}
		switch b.Type {
		case "header":
			check(b.Text.Text, 150)
		case "context":
			check(b.Elements[0].Text, 2000)
		case "section":
			if b.Text != nil {
				check(b.Text.Text, 3000)
			}
		}
	}
	// Exactly what fits is not shortened, and nothing is empty.
	if got := escape(strings.Repeat("a", 150), 150); got != strings.Repeat("a", 150) {
		t.Errorf("what just fits becomes %q", got)
	}
	if got := escape(strings.Repeat("&", 31), 150); got != strings.Repeat("&amp;", 29)+"…" {
		t.Errorf("too many escaped characters become %q", got)
	}
	if got := escape(strings.Repeat("a", 149), 150); len(got) != 149 {
		t.Errorf("%d characters", len(got))
	}
	if got := escape(" \n", 150); got != "–" {
		t.Errorf("empty = %q", got)
	}
}
