package email

import (
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/testsmtp"
)

const recipient = "bo@example.com"

var message = delivery.Message{
	Title:      "A title",
	Paragraphs: []string{"Hello Bo,", "Some text."},
	Link:       &delivery.Link{Label: "Open it", URL: "https://plotgres.example.com/x#token"},
	Note:       "A note.",
}

func senderFor(server *testsmtp.Server, change func(*config.SMTP)) *Sender {
	c := config.SMTP{Host: server.Host, Port: server.Port, TLS: config.SMTPStartTLS, Username: "plotgres", Password: config.NewSecret([]byte("hunter2")),
		From: mail.Address{Name: "Plotgres", Address: "plotgres@example.com"}}
	if change != nil {
		change(&c)
	}
	s := NewSender(c, address.MustParse("https://plotgres.example.com"))
	s.roots = server.Roots
	return s
}

func reasonOf(t *testing.T, err error) *delivery.Error {
	t.Helper()
	failure := new(delivery.Error)
	if !errors.As(err, &failure) {
		t.Fatalf("the error is %v", err)
	}
	return failure
}

func TestSendInEachMode(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		server    *testsmtp.Server
		change    func(*config.SMTP)
		encrypted bool
		user      string
	}{
		"starttls":       {&testsmtp.Server{Mechanisms: "LOGIN PLAIN"}, nil, true, "plotgres"},
		"login only":     {&testsmtp.Server{Mechanisms: "XOAUTH2 LOGIN"}, nil, true, "plotgres"},
		"tls":            {&testsmtp.Server{Implicit: true, Mechanisms: "PLAIN"}, func(c *config.SMTP) { c.TLS = config.SMTPImplicit }, true, "plotgres"},
		"no user":        {&testsmtp.Server{}, func(c *config.SMTP) { c.Username, c.Password = "", config.Secret{} }, true, ""},
		"not encrypted":  {&testsmtp.Server{}, func(c *config.SMTP) { c.TLS, c.Username, c.Password = config.SMTPDisable, "", config.Secret{} }, false, ""},
		"allowed domain": {&testsmtp.Server{Mechanisms: "PLAIN"}, func(c *config.SMTP) { c.AllowedDomains = []string{"example.com"} }, true, "plotgres"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			server := test.server.Start(t)
			if err := senderFor(server, test.change).Send(t.Context(), recipient, message); err != nil {
				t.Fatal(err)
			}
			got := server.Messages()
			if len(got) != 1 {
				t.Fatalf("%d messages", len(got))
			}
			m := got[0]
			if m.Encrypted != test.encrypted || m.User != test.user || (m.Password == "hunter2") != (test.user != "") ||
				!strings.HasPrefix(m.From, "FROM:<plotgres@example.com>") || m.To != "TO:<bo@example.com>" {
				t.Errorf("got %+v", m)
			}
		})
	}
}

// Whatever goes wrong, nothing is sent over a weaker connection.
func TestNothingIsSentOverAWeakConnection(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		server *testsmtp.Server
		roots  bool
		want   string
	}{
		"the offer of TLS is hidden": {&testsmtp.Server{NoStartTLS: true, Mechanisms: "PLAIN"}, true, "does not offer STARTTLS"},
		"TLS is refused":             {&testsmtp.Server{Answers: map[string]string{"STARTTLS": "454 not now"}, Mechanisms: "PLAIN"}, true, "454 not now"},
		"an unknown authority":       {&testsmtp.Server{Mechanisms: "PLAIN"}, false, "secure connection"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			server := test.server.Start(t)
			sender := senderFor(server, nil)
			if !test.roots {
				sender.roots = nil
			}
			failure := reasonOf(t, sender.Send(t.Context(), recipient, message))
			if !strings.Contains(failure.Reason, test.want) || failure.Permanent {
				t.Errorf("failure = %+v", failure)
			}
			if commands := server.Commands(); strings.Contains(commands, "AUTH") || strings.Contains(commands, "MAIL") {
				t.Errorf("the server got %s", commands)
			}
		})
	}
	t.Run("a certificate for another host", func(t *testing.T) {
		t.Parallel()
		server := (&testsmtp.Server{Host: "other.example.com", Mechanisms: "PLAIN"}).Start(t)
		failure := reasonOf(t, senderFor(server, func(c *config.SMTP) { c.Host = "localhost" }).Send(t.Context(), recipient, message))
		if !strings.Contains(failure.Reason, "certificate") || strings.Contains(server.Commands(), "AUTH") {
			t.Errorf("failure = %+v after %s", failure, server.Commands())
		}
	})
}

func TestRefusals(t *testing.T) {
	t.Parallel()
	const repeated = "535 wrong: hunter2 aHVudGVyMg== AHBsb3RncmVzAGh1bnRlcjI= \x1b[31m"
	for name, test := range map[string]struct {
		answers   map[string]string
		want      string
		permanent bool
	}{
		"greeting":        {map[string]string{"greeting": "554 go away"}, "554 go away", false},
		"password":        {map[string]string{"AUTH": repeated}, "The server refused the user or password: 535 wrong: [redacted] [redacted] [redacted]", false},
		"sender":          {map[string]string{"MAIL": "553 not yours"}, "The server refused the sender plotgres@example.com: 553 not yours.", false},
		"recipient":       {map[string]string{"RCPT": "550 no bo@example.com here"}, "The server refused the recipient: 550 no [recipient] here.", true},
		"recipient later": {map[string]string{"RCPT": "451 try later"}, "451 try later", false},
		"link": {map[string]string{".": "554 bad address https://plotgres.example.com/x#token or https%3A%2F%2Fplotgres.example.com%2Fx%23token"},
			"554 bad address [link] or https%3A%2F%2Fplotgres.example.com%2Fx%23[redacted].", true},
		"content": {map[string]string{".": "554 spam"}, "The server refused the message: 554 spam.", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			server := (&testsmtp.Server{Mechanisms: "PLAIN", Answers: test.answers}).Start(t)
			failure := reasonOf(t, senderFor(server, nil).Send(t.Context(), recipient, message))
			if !strings.Contains(failure.Reason, test.want) || failure.Permanent != test.permanent {
				t.Errorf("failure = %+v", failure)
			}
			if strings.Contains(failure.Reason, "\x1b") || len(server.Messages()) != 0 {
				t.Errorf("failure = %q, %d messages", failure.Reason, len(server.Messages()))
			}
		})
	}
}

func TestAServerThatNeverEnds(t *testing.T) {
	t.Parallel()
	server := (&testsmtp.Server{Answers: map[string]string{"greeting": strings.Repeat("220-more\r\n", 1<<20)}}).Start(t)
	if failure := reasonOf(t, senderFor(server, nil).Send(t.Context(), recipient, message)); failure.Permanent {
		t.Errorf("failure = %+v", failure)
	}

	// It accepts the connection and says nothing, until the time is over.
	silent := (&testsmtp.Server{Answers: map[string]string{"greeting": "220-"}}).Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if failure := reasonOf(t, senderFor(silent, nil).Send(ctx, recipient, message)); !strings.Contains(failure.Reason, "did not answer in time") {
		t.Errorf("failure = %+v", failure)
	}
}

func TestThePolicyForAddressesApplies(t *testing.T) {
	t.Parallel()
	server := (&testsmtp.Server{}).Start(t)
	for host, want := range map[string]string{
		"169.254.169.254": "a link-local address", "0.0.0.0": "an unspecified address", "::ffff:169.254.169.254": "a link-local address",
	} {
		failure := reasonOf(t, senderFor(server, func(c *config.SMTP) { c.Host = host }).Send(t.Context(), recipient, message))
		if !strings.Contains(failure.Reason, want) {
			t.Errorf("%s: %+v", host, failure)
		}
	}
	if server.Commands() != "" {
		t.Errorf("the server got %s", server.Commands())
	}
}

func TestRecipientsOfOtherDomains(t *testing.T) {
	t.Parallel()
	server := (&testsmtp.Server{Mechanisms: "PLAIN"}).Start(t)
	sender := senderFor(server, func(c *config.SMTP) { c.AllowedDomains = []string{"example.com"} })
	for address, want := range map[string]bool{
		"a@example.com": true, "a@EXAMPLE.com": true, "a@sub.example.com": false, "a@example.com.evil.test": false, "a@evilexample.com": false, "": false,
	} {
		if sender.accepts(address) != want {
			t.Errorf("Accepts(%q) = %v", address, !want)
		}
	}
	if failure := reasonOf(t, sender.Send(t.Context(), "a@example.org", message)); !failure.Permanent || server.Commands() != "" {
		t.Errorf("failure = %+v after %s", failure, server.Commands())
	}
}

// read returns the headers and the parts of a message.
func read(t *testing.T, content []byte) (header mail.Header, text, html string) {
	t.Helper()
	m, err := mail.ReadMessage(strings.NewReader(string(content)))
	if err != nil {
		t.Fatal(err)
	}
	mediaType, parameters, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" {
		t.Fatalf("%s: %v", mediaType, err)
	}
	parts := map[string]string{}
	for reader := multipart.NewReader(m.Body, parameters["boundary"]); ; {
		part, err := reader.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := io.ReadAll(quotedprintable.NewReader(part))
		if err != nil {
			t.Fatal(err)
		}
		parts[part.Header.Get("Content-Type")] = string(decoded)
	}
	return m.Header, parts["text/plain; charset=utf-8"], parts["text/html; charset=utf-8"]
}

func TestMessage(t *testing.T) {
	t.Parallel()
	content := write(mail.Address{Name: "Plötgres", Address: "plotgres@example.com"}, recipient, message, time.Now())
	header, text, html := read(t, content)
	from, err := header.AddressList("From")
	if err != nil || from[0].Name != "Plötgres" || header.Get("Subject") != "A title" || header.Get("To") != "<bo@example.com>" {
		t.Errorf("header = %v, %v", header, err)
	}
	if _, err := header.Date(); err != nil || !strings.HasSuffix(header.Get("Message-ID"), "@example.com>") {
		t.Errorf("header = %v, %v", header, err)
	}
	withFields := message
	withFields.Fields = []delivery.Field{{Name: "Value", Value: "<b>12</b>"}, {Name: "Condition", Value: "above 10"}}
	if _, text, html := read(t, write(mail.Address{Address: "plotgres@example.com"}, recipient, withFields, time.Now())); !strings.Contains(text, "Some text.\r\n\r\nValue: <b>12</b>\r\nCondition: above 10\r\n\r\nOpen it") ||
		!strings.Contains(html, "&lt;b&gt;12&lt;/b&gt;</td>") {
		t.Errorf("with fields: %s\n%s", text, html)
	}
	want := "Hello Bo,\r\n\r\nSome text.\r\n\r\nOpen it:\r\nhttps://plotgres.example.com/x#token\r\n\r\nA note.\r\n"
	if text != want {
		t.Errorf("text = %q", text)
	}
	if !strings.Contains(html, `<a href="https://plotgres.example.com/x#token"`) || !strings.Contains(html, "Some text.") || !strings.Contains(html, "A note.") {
		t.Errorf("html = %s", html)
	}
}

// Values can come from a query or from a person, and must stay what they are.
func TestAMessageCannotBeInjected(t *testing.T) {
	t.Parallel()
	const hostile = "a\r\nBcc: evil@example.org\r\n\r\n<script>alert(1)</script>\" onclick=\"x\r\n.\r\nMAIL FROM:<x>"
	content := write(mail.Address{Name: hostile, Address: "plotgres@example.com"}, recipient, delivery.Message{
		Title: hostile, Paragraphs: []string{hostile}, Fields: []delivery.Field{{Name: hostile, Value: hostile}}, Link: &delivery.Link{Label: hostile, URL: hostile}, Note: hostile,
	}, time.Now())
	header, text, html := read(t, content)
	if len(header) != 8 || header.Get("Bcc") != "" {
		t.Errorf("header = %v", header)
	}
	if subject, err := new(mime.WordDecoder).DecodeHeader(header.Get("Subject")); err != nil || subject != hostile {
		t.Errorf("subject = %q, %v", subject, err)
	}
	if strings.Contains(html, "<script") || strings.Contains(html, `onclick="`) || !strings.Contains(text, "<script>") {
		t.Errorf("html = %s\ntext = %s", html, text)
	}
	for line := range strings.SplitSeq(string(content), "\r\n") {
		if len(line) > 998 {
			t.Errorf("a line has %d bytes", len(line))
		}
	}

	server := (&testsmtp.Server{Mechanisms: "PLAIN"}).Start(t)
	if err := senderFor(server, nil).Send(t.Context(), recipient, delivery.Message{Title: hostile, Paragraphs: []string{"\n.\nRSET\n"}}); err != nil {
		t.Fatal(err)
	}
	if commands := server.Commands(); strings.Contains(commands, "RSET") || strings.Count(commands, "MAIL") != 1 {
		t.Errorf("the server got %s", commands)
	}
	if err := senderFor(server, nil).Send(t.Context(), "bo@example.com>\r\nRCPT TO:<evil@example.org", message); err == nil {
		t.Error("a recipient of two lines was accepted")
	}
	if len(server.Messages()) != 1 {
		t.Errorf("%d messages", len(server.Messages()))
	}
}
