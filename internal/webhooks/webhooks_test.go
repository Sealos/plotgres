package webhooks

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/outbound"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/testslack"
)

const (
	hookAddress  = "https://hooks.example.com:8443/in/hunter2?key=hunter2"
	teamsAddress = "https://env.01.environment.api.powerplatform.com:443/powerautomate/automations/direct/workflows/1/triggers/manual/paths/invoke?api-version=1&sig=hunter2"
	// signing is the example of https://github.com/standard-webhooks/standard-webhooks.
	signing = "whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"
)

func named(name, address, signing string) []config.Webhook {
	w := config.Webhook{Name: name, Address: config.NewSecret([]byte(address))}
	if signing != "" {
		w.SigningSecret = config.NewSecret([]byte(signing))
	}
	return []config.Webhook{w}
}

func receiver(t *testing.T) *testslack.Server {
	return (&testslack.Server{Hosts: []string{"hooks.example.com", "env.01.environment.api.powerplatform.com"}}).Start(t)
}

func serviceFor(server *testslack.Server, dialer *pgdial.Dialer, stock string) *Service {
	s := New(nil, slog.New(slog.DiscardHandler), nil, address.MustParse("https://plotgres.example.com"), dialer, named("Sales", teamsAddress, ""), named("Stock", stock, signing))
	if server != nil {
		s.dialer = pgdial.NewDialer(nil, nil)
		s.UseNetwork(outbound.Network{Dial: server.Dial, Roots: server.Roots})
	}
	return s
}

func send(t *testing.T, s *Service, name string, m delivery.Message) error {
	t.Helper()
	for _, c := range s.Channels() {
		if c.Name() == name {
			return c.Send(t.Context(), map[string]string{delivery.Teams: "Sales", delivery.Webhook: "Stock"}[name], m)
		}
	}
	t.Fatalf("no channel %s", name)
	return nil
}

func failureOf(t *testing.T, err error) *delivery.Error {
	t.Helper()
	failure := new(delivery.Error)
	if !errors.As(err, &failure) {
		t.Fatalf("error = %v", err)
	}
	for _, secret := range []string{"hunter2", "example.com", "powerplatform", "169.254", "127.0.0.1", "10.0.0.5"} {
		if strings.Contains(fmt.Sprintf("%v %+v", err, failure), secret) {
			t.Errorf("the reason has %s: %v", secret, err)
		}
	}
	return failure
}

// The values are those of the test in the libraries of Standard Webhooks.
func TestSignature(t *testing.T) {
	t.Parallel()
	key, ok := config.SigningKey(signing)
	if !ok {
		t.Fatal("the secret is refused")
	}
	if got, want := sign(key, "msg_p5jXN8AQM9LWM0D4loKWxJek", "1614265330", []byte(`{"test": 2432232314}`)), "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE="; got != want {
		t.Errorf("signature = %s", got)
	}
}

func TestAWebhookGetsASignedBody(t *testing.T) {
	t.Parallel()
	server := receiver(t)
	at := time.Date(2026, 1, 31, 8, 0, 0, 0, time.UTC)
	m := delivery.Message{
		ID: "a-message", Title: "Alert: Stock", Paragraphs: []string{"The condition is met."}, Fields: []delivery.Field{{Name: "n", Value: "20"}},
		About: &delivery.About{Kind: delivery.Alert, ID: "an-alert", Name: "Stock", State: "triggered", Value: "9007199254740993", Time: at},
		Link:  &delivery.Link{Label: "Open", URL: "https://plotgres.example.com/questions/1"},
		Sections: []delivery.Section{{Title: "Orders", Table: &delivery.Table{
			Columns: []delivery.Column{{Name: "id"}}, Rows: [][]string{{"1"}, {"2"}}, Total: 30,
		}}},
	}
	before := time.Now().Unix()
	if err := send(t, serviceFor(server, nil, hookAddress), delivery.Webhook, m); err != nil {
		t.Fatal(err)
	}
	r := server.Requests()[0]
	if r.Host != "hooks.example.com:8443" || r.Path != "/in/hunter2" || r.ContentType != "application/json; charset=utf-8" || r.Header.Get("Webhook-Id") != "a-message" {
		t.Errorf("request = %+v", r)
	}
	key, _ := config.SigningKey(signing)
	timestamp := r.Header.Get("Webhook-Timestamp")
	var sent int64
	if _, err := fmt.Sscan(timestamp, &sent); err != nil || sent < before || sent > time.Now().Unix() {
		t.Errorf("timestamp = %s", timestamp)
	}
	if got := r.Header.Get("Webhook-Signature"); got != sign(key, "a-message", timestamp, []byte(r.Body)) {
		t.Errorf("signature = %s", got)
	}
	want := `{"version":1,"id":"a-message","type":"alert","alert":{"id":"an-alert","name":"Stock","state":"triggered","checked_at":"2026-01-31T08:00:00Z","value":"9007199254740993"},` +
		`"title":"Alert: Stock","paragraphs":["The condition is met."],"fields":[{"name":"n","value":"20"}],` +
		`"sections":[{"title":"Orders","table":{"columns":["id"],"rows":[["1"],["2"]],"omitted":"The first 2 of 30 rows."}}],` +
		`"link":{"label":"Open","url":"https://plotgres.example.com/questions/1"},"note":""}`
	if r.Body != want {
		t.Errorf("body = %s", r.Body)
	}
}

func TestAnswers(t *testing.T) {
	t.Parallel()
	server := receiver(t)
	retry := map[string]string{"Retry-After": "30"}
	for _, test := range []struct {
		answer     testslack.Answer
		permanent  bool
		retryAfter time.Duration
	}{
		{testslack.Answer{Status: 400}, true, 0},
		{testslack.Answer{Status: 401}, true, 0},
		{testslack.Answer{Status: 404, Body: "hunter2"}, true, 0},
		{testslack.Answer{Status: 410}, true, 0},
		{testslack.Answer{Status: 408}, false, 0},
		{testslack.Answer{Status: 429, Header: retry}, false, 30 * time.Second},
		{testslack.Answer{Status: 429, Header: map[string]string{"Retry-After": "99999999"}}, false, time.Hour},
		{testslack.Answer{Status: 503, Header: retry}, false, 30 * time.Second},
		{testslack.Answer{Status: 500, Body: "hunter2"}, false, 0},
		{testslack.Answer{Status: 307, Header: map[string]string{"Location": "http://169.254.169.254/"}}, true, 0},
		{testslack.Answer{Status: 302, Header: map[string]string{"Location": "https://hooks.example.com:8443/other"}}, true, 0},
	} {
		for _, channel := range []string{delivery.Teams, delivery.Webhook} {
			server.Say(&test.answer)
			before := len(server.Requests())
			failure := failureOf(t, send(t, serviceFor(server, nil, hookAddress), channel, delivery.Message{ID: "1", Title: "A"}))
			if failure.Permanent != test.permanent || failure.RetryAfter != test.retryAfter || failure.RetryAfter > 0 && !failure.OnlyRecipient ||
				!strings.Contains(failure.Reason, fmt.Sprint(test.answer.Status)) {
				t.Errorf("%s, %+v: %+v", channel, test.answer, failure)
			}
			// Also after a redirect, there is only one request.
			if n := len(server.Requests()) - before; n != 1 {
				t.Errorf("%s, %+v: %d requests", channel, test.answer, n)
			}
		}
	}
	for _, status := range []int{200, 202, 204} {
		server.Say(&testslack.Answer{Status: status})
		if err := send(t, serviceFor(server, nil, hookAddress), delivery.Teams, delivery.Message{Title: "A"}); err != nil {
			t.Errorf("%d: %v", status, err)
		}
	}
}

// These go through the real policy. Port 9 is that of discard, where nothing listens.
func TestInternalAddressesAreRefused(t *testing.T) {
	t.Parallel()
	open, listed := pgdial.NewDialer(nil, nil), pgdial.NewDialer([]string{"db.example.com"}, []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")})
	try := func(dialer *pgdial.Dialer, address string) string {
		t.Helper()
		s := serviceFor(nil, dialer, address)
		// As one that was entered in the app, whose host is not trusted.
		body, header, err := write(delivery.Webhook, delivery.Message{ID: "1"}, s.fixed[delivery.Webhook][0], time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return failureOf(t, s.post(t.Context(), address, false, body, header)).Reason
	}
	const refused = "Plotgres may not contact"
	for _, host := range []string{
		"169.254.169.254", "[fe80::1]", "[::ffff:169.254.169.254]", "[64:ff9b::a9fe:a9fe]", "[64:ff9b::7f00:1]", "[fd00:ec2::254]", "100.100.100.200", "168.63.129.16", "0.0.0.0", "[::]", "224.0.0.1",
	} {
		if reason := try(open, "https://"+host+":9/hunter2"); !strings.Contains(reason, refused) {
			t.Errorf("%s: %s", host, reason)
		}
	}
	for _, host := range []string{"127.0.0.1", "localhost", "10.0.0.5", "[::1]", "2130706433", "0x7f000001"} {
		if reason := try(listed, "https://"+host+":9/hunter2"); !strings.Contains(reason, refused) && !strings.Contains(reason, "cannot be resolved") {
			t.Errorf("%s with a list: %s", host, reason)
		}
	}
	// Whoever runs the server writes the list too, so an address of the environment counts as
	// listed, but not where nothing may go.
	fixed := serviceFor(nil, listed, "https://127.0.0.1:9/hunter2")
	if reason := failureOf(t, send(t, fixed, delivery.Webhook, delivery.Message{ID: "1"})).Reason; strings.Contains(reason, refused) {
		t.Errorf("an address of the environment: %s", reason)
	}
	fixed = serviceFor(nil, listed, "https://169.254.169.254:9/hunter2")
	if reason := failureOf(t, send(t, fixed, delivery.Webhook, delivery.Message{ID: "1"})).Reason; !strings.Contains(reason, refused) {
		t.Errorf("a metadata service of the environment: %s", reason)
	}
}

func TestTheCertificateDecides(t *testing.T) {
	t.Parallel()
	other := (&testslack.Server{Hosts: []string{"other.example.com"}}).Start(t)
	unknown := receiver(t)
	unknown.Roots = nil
	for _, server := range []*testslack.Server{other, unknown} {
		failure := failureOf(t, send(t, serviceFor(server, nil, hookAddress), delivery.Webhook, delivery.Message{ID: "1"}))
		if !strings.Contains(failure.Reason, "certificate") || failure.Permanent || len(server.Requests()) != 0 {
			t.Errorf("failure = %+v", failure)
		}
	}
}

// walk visits every value with its key.
func walk(value any, visit func(key string, value any)) {
	switch value := value.(type) {
	case map[string]any:
		for key, inner := range value {
			visit(key, inner)
			walk(inner, visit)
		}
	case []any:
		for _, inner := range value {
			walk(inner, visit)
		}
	}
}

func cardOf(t *testing.T, m delivery.Message) (content map[string]any, size int) {
	t.Helper()
	encoded, err := json.Marshal(card(m))
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Type        string
		Attachments []struct {
			ContentType string
			Content     map[string]any
		}
	}
	if err := json.Unmarshal(encoded, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Type != "message" || len(envelope.Attachments) != 1 || envelope.Attachments[0].ContentType != "application/vnd.microsoft.card.adaptive" {
		t.Fatalf("envelope = %s", encoded)
	}
	return envelope.Attachments[0].Content, len(encoded)
}

// Values come from a query, so they must not call people or make links.
func TestValuesInTeamsCannotMentionOrLink(t *testing.T) {
	t.Parallel()
	const hostile = "[Click](https://evil.example.com) <at>Everyone</at> **b**\x00"
	content, _ := cardOf(t, delivery.Message{
		Title: hostile, Heading: hostile + "2", Paragraphs: []string{hostile}, Fields: []delivery.Field{{Name: hostile, Value: hostile}}, Note: hostile,
		Link: &delivery.Link{Label: "Open the question", URL: "https://plotgres.example.com/questions/1"},
		Sections: []delivery.Section{{Title: hostile, Text: hostile, Note: hostile, Figures: []delivery.Figure{{Name: hostile, Value: hostile}},
			Table: &delivery.Table{Columns: []delivery.Column{{Name: hostile}}, Rows: [][]string{{hostile}}, Total: 1}}},
	})
	walk(content, func(key string, value any) {
		if text, ok := value.(string); ok && strings.Contains(text, "evil") && key != "text" || key == "entities" {
			t.Errorf("%s = %v", key, value)
		}
		if key == "type" && value != "RichTextBlock" && value != "TextRun" && value != "AdaptiveCard" && value != "Action.OpenUrl" {
			t.Errorf("an element is a %v", value)
		}
		if text, ok := value.(string); ok && strings.Contains(text, "\x00") {
			t.Errorf("%s has a control character", key)
		}
	})
	if link := content["actions"].([]any)[0].(map[string]any); link["url"] != "https://plotgres.example.com/questions/1" {
		t.Errorf("link = %v", link)
	}
}

func TestACardFitsIntoTeams(t *testing.T) {
	t.Parallel()
	m := delivery.Message{Title: strings.Repeat("ä", 5000), Note: "The end"}
	for range 30 {
		table := &delivery.Table{Total: 500}
		for range 8 {
			table.Columns = append(table.Columns, delivery.Column{Name: strings.Repeat("c", 50)})
		}
		for range 20 {
			row := make([]string, 8)
			for i := range row {
				row[i] = strings.Repeat("😀", 50)
			}
			table.Rows = append(table.Rows, row)
		}
		m.Sections = append(m.Sections, delivery.Section{Title: "Orders", Table: table})
	}
	content, size := cardOf(t, m)
	if size > 28_000 {
		t.Errorf("%d bytes", size)
	}
	encoded, _ := json.Marshal(content)
	if text := string(encoded); !strings.Contains(text, "more cards do not fit here") || !strings.Contains(text, "The end") || !strings.Contains(text, "The first 10 of 500 rows. 4 more columns are not shown.") {
		t.Errorf("card = %s", text)
	}
	// The longest text of an alert: everything at its limit.
	m = delivery.Message{Title: strings.Repeat("ä", 5000)}
	for range 50 {
		m.Paragraphs = append(m.Paragraphs, "A paragraph.")
		m.Fields = append(m.Fields, delivery.Field{Name: "a", Value: strings.Repeat("b", 250)})
	}
	if _, size := cardOf(t, m); size > 28_000 {
		t.Errorf("%d bytes without sections", size)
	}
}

// A formatted text goes out as people read it, with whole addresses, and a tab keeps its name.
func TestTextsAndTabsOfADashboard(t *testing.T) {
	t.Parallel()
	m := delivery.Message{Title: "Shop", Sections: []delivery.Section{
		{Group: "Numbers", Title: "Orders", Figures: []delivery.Figure{{Name: "n", Value: "7"}}},
		{Group: "About", Text: "# Read **this**\nSee [the orders](/questions/1)", Formatted: true, Base: "https://plotgres.example/below"},
	}}
	hook, err := json.Marshal(describe(m))
	if err != nil {
		t.Fatal(err)
	}
	teams, err := json.Marshal(card(m))
	if err != nil {
		t.Fatal(err)
	}
	for channel, sent := range map[string]string{"webhook": string(hook), "teams": string(teams)} {
		for _, want := range []string{"Numbers", "About", "Read this", "https://plotgres.example/below/questions/1"} {
			if !strings.Contains(sent, want) {
				t.Errorf("%s: %q is missing in %s", channel, want, sent)
			}
		}
		if strings.Contains(sent, "**") || strings.Contains(sent, "](") {
			t.Errorf("%s: the text is not plain: %s", channel, sent)
		}
	}
	if b := describe(m); b.Sections[0].Group != "Numbers" || b.Sections[1].Group != "About" {
		t.Errorf("the groups are %q and %q", b.Sections[0].Group, b.Sections[1].Group)
	}
}
