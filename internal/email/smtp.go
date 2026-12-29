// Package email sends messages through the SMTP server of the configuration.
package email

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/pgdial"
)

// maxAnswers is what the server may send in one conversation. A few lines are normal.
const maxAnswers = 1 << 20

// Sender is a delivery.Channel. It opens a connection for each message.
type Sender struct {
	config config.SMTP
	dialer *pgdial.Dialer
	// name is how Plotgres introduces itself.
	name string
	// roots are the trusted authorities. nil means those of the system.
	roots *x509.CertPool
}

// NewSender returns a Sender. publicOrigin is where people open Plotgres.
func NewSender(c config.SMTP, publicOrigin string) *Sender {
	name := "localhost"
	if origin, err := url.Parse(publicOrigin); err == nil && net.ParseIP(origin.Hostname()) == nil && origin.Hostname() != "" {
		name = origin.Hostname()
	}
	// Whoever runs the server chose this host, so it counts as listed, as the one in
	// PLOTGRES_DATABASE_URL does. Addresses that are always refused still are.
	return &Sender{config: c, dialer: pgdial.NewDialer([]string{c.Host}, nil), name: name}
}

// Name implements delivery.Channel.
func (s *Sender) Name() string { return delivery.Email }

// Accepts implements delivery.Channel.
func (s *Sender) Accepts(_ context.Context, recipient string) (bool, error) {
	return s.accepts(recipient), nil
}

func (s *Sender) accepts(recipient string) bool {
	_, domain, _ := strings.Cut(recipient, "@")
	return len(s.config.AllowedDomains) == 0 || slices.Contains(s.config.AllowedDomains, strings.ToLower(domain))
}

// Send implements delivery.Channel. Every error is a delivery.Error.
func (s *Sender) Send(ctx context.Context, recipient string, message delivery.Message) error {
	if !s.accepts(recipient) {
		return &delivery.Error{Reason: "PLOTGRES_SMTP_ALLOWED_DOMAINS does not list the domain of this address.", Permanent: true}
	}
	client, err := s.connect(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	if err := client.Mail(s.config.From.Address); err != nil {
		return s.failure("The server refused the sender "+s.config.From.Address, err)
	}
	if err := client.Rcpt(recipient); err != nil {
		return aboutMessage(s.failure("The server refused the recipient", err), err, recipient, message)
	}
	content, err := client.Data()
	if err == nil {
		if _, err = content.Write(write(s.config.From, recipient, message, time.Now())); err == nil {
			err = content.Close()
		}
	}
	if err != nil {
		return aboutMessage(s.failure("The server refused the message", err), err, recipient, message)
	}
	_ = client.Quit() // The server has accepted the message, whatever it says now.
	return nil
}

// connect returns a client that is encrypted and signed in as configured. The end of ctx
// ends the connection.
func (s *Sender) connect(ctx context.Context) (*smtp.Client, error) {
	c := s.config
	raw, err := s.dialer.Dial(ctx, c.Host, c.Port)
	if err != nil {
		reason := err.Error()
		if refused := new(pgdial.Error); errors.As(err, &refused) {
			reason = refused.Detail()
		}
		return nil, &delivery.Error{Reason: fmt.Sprintf("Plotgres cannot connect to %s, port %d: %s.", c.Host, c.Port, reason)}
	}
	context.AfterFunc(ctx, func() { _ = raw.SetDeadline(time.Unix(1, 0)) })
	var conn net.Conn = &limitedConn{raw, io.LimitReader(raw, maxAnswers)}
	tlsConfig := &tls.Config{ServerName: strings.TrimSuffix(c.Host, "."), MinVersion: tls.VersionTLS12, RootCAs: s.roots}
	if c.TLS == config.SMTPImplicit {
		encrypted := tls.Client(conn, tlsConfig)
		if err := encrypted.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, s.failure("A secure connection to the server is not possible", err)
		}
		conn = encrypted
	}
	client, err := smtp.NewClient(conn, tlsConfig.ServerName)
	if err != nil {
		_ = conn.Close()
		return nil, s.failure("The server did not answer as an SMTP server", err)
	}
	if err := s.prepare(client, tlsConfig); err != nil {
		_ = client.Close()
		return nil, err
	}
	return client, nil
}

func (s *Sender) prepare(client *smtp.Client, tlsConfig *tls.Config) error {
	if err := client.Hello(s.name); err != nil {
		return s.failure("The server refused the connection", err)
	}
	if s.config.TLS == config.SMTPStartTLS {
		// Someone in between can hide the offer. Going on would send everything in the clear.
		if offered, _ := client.Extension("STARTTLS"); !offered {
			return &delivery.Error{Reason: "The server does not offer STARTTLS, so nothing was sent. " +
				"If it expects TLS from the start, usually at port 465, set PLOTGRES_SMTP_TLS to tls."}
		}
		if err := client.StartTLS(tlsConfig); err != nil {
			return s.failure("A secure connection to the server is not possible", err)
		}
	}
	if s.config.Username == "" {
		return nil
	}
	_, offered := client.Extension("AUTH")
	mechanisms := strings.Fields(strings.ToUpper(offered))
	password := string(s.config.Password.Reveal())
	var auth smtp.Auth
	switch {
	case slices.Contains(mechanisms, "PLAIN"):
		auth = smtp.PlainAuth("", s.config.Username, password, tlsConfig.ServerName)
	case slices.Contains(mechanisms, "LOGIN"):
		auth = &loginAuth{answers: []string{s.config.Username, password}}
	default:
		return &delivery.Error{Reason: "The server offers no way to sign in with a user and password (PLAIN or LOGIN)."}
	}
	if err := client.Auth(auth); err != nil {
		return s.failure("The server refused the user or password", err)
	}
	return nil
}

// loginAuth is a mechanism that some servers have instead of PLAIN. They ask for the user
// and then for the password.
type loginAuth struct{ answers []string }

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, errors.New("unencrypted connection")
	}
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(_ []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	if len(a.answers) == 0 {
		return nil, errors.New("the server asks for more than a user and password")
	}
	answer := a.answers[0]
	a.answers = a.answers[1:]
	return []byte(answer), nil
}

// limitedConn keeps a hostile server from filling the memory.
type limitedConn struct {
	net.Conn
	limited io.Reader
}

func (c *limitedConn) Read(p []byte) (int, error) { return c.limited.Read(p) }

// failure adds what the server or the network said.
func (s *Sender) failure(what string, err error) *delivery.Error {
	var (
		network net.Error
		answer  *textproto.Error
		said    = err.Error()
	)
	switch {
	case errors.As(err, &answer):
		// Its own text has quotes and escapes, in which clean could not find a password.
		said = fmt.Sprintf("%d %s", answer.Code, answer.Msg)
	case errors.As(err, &network) && network.Timeout():
		said = "it did not answer in time"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		said = "it closed the connection"
	}
	return &delivery.Error{Reason: what + ": " + s.clean(said) + "."}
}

// clean makes one line of an answer. A server that repeats what it was sent must not
// bring the password into the log or onto the screen.
func (s *Sender) clean(text string) string {
	if password := string(s.config.Password.Reveal()); password != "" {
		for _, secret := range []string{
			password, base64.StdEncoding.EncodeToString([]byte(password)),
			base64.StdEncoding.EncodeToString([]byte("\x00" + s.config.Username + "\x00" + password)),
		} {
			text = strings.ReplaceAll(text, secret, "[redacted]")
		}
	}
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(text, "�"))
	return strings.TrimRight(text, " .")
}

// aboutMessage completes a refusal of this message. It is final if the server says so.
// Other refusals, such as of a password, can be corrected while the message waits. The
// address is left out, because the reason is also logged, and so is the link: a server
// can quote it, and it opens an account.
func aboutMessage(failure *delivery.Error, cause error, recipient string, message delivery.Message) *delivery.Error {
	answer := new(textproto.Error)
	failure.Permanent = errors.As(cause, &answer) && answer.Code >= 500
	failure.Reason = strings.ReplaceAll(failure.Reason, recipient, "[recipient]")
	if message.Link != nil {
		failure.Reason = strings.ReplaceAll(failure.Reason, message.Link.URL, "[link]")
		// Servers can write the rest of an address in another way, but not the token.
		if _, token, _ := strings.Cut(message.Link.URL, "#"); token != "" {
			failure.Reason = strings.ReplaceAll(failure.Reason, token, "[redacted]")
		}
	}
	return failure
}
