// Package testsmtp is an SMTP server for tests that can also misbehave. The end-to-end
// tests use a real one.
package testsmtp

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"
)

// Server accepts every message unless its fields say otherwise. Set them before Start.
type Server struct {
	// Host is what the certificate is for.
	Host string
	// Implicit starts with TLS. NoStartTLS hides that the server supports it.
	Implicit, NoStartTLS bool
	// Mechanisms are the ways to sign in.
	Mechanisms string
	// Answers replace the usual answer to a command, such as "RCPT" or ".".
	Answers map[string]string

	Port  uint16
	Roots *x509.CertPool

	t           *testing.T
	certificate tls.Certificate

	mu       sync.Mutex
	messages []Message
	commands []string
}

// Message is what the server got.
type Message struct {
	From, To string
	Content  string
	// Encrypted is whether it came over TLS.
	Encrypted bool
	User      string
	Password  string
}

// Start listens on 127.0.0.1 until the test ends.
func (s *Server) Start(t *testing.T) *Server {
	t.Helper()
	s.t = t
	if s.Host == "" {
		s.Host = "localhost"
	}
	s.issueCertificate()
	listener, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // It ends with the test.
	if err != nil {
		t.Fatal(err)
	}
	s.Port = uint16(listener.Addr().(*net.TCPAddr).Port) //nolint:gosec // Ports fit.
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			wg.Go(func() {
				defer func() { _ = conn.Close() }()
				_ = conn.SetDeadline(time.Now().Add(time.Minute))
				s.serve(conn)
			})
		}
	})
	t.Cleanup(func() { _ = listener.Close(); wg.Wait() })
	return s
}

// Messages returns what arrived until now.
func (s *Server) Messages() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Message{}, s.messages...)
}

// Commands returns the first word of each command until now.
func (s *Server) Commands() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.commands, " ")
}

func (s *Server) issueCertificate() {
	s.t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		s.t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: s.Host}, DNSNames: []string{s.Host},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		s.t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		s.t.Fatal(err)
	}
	s.certificate = tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	s.Roots = x509.NewCertPool()
	s.Roots.AddCert(parsed)
}

func (s *Server) serve(conn net.Conn) {
	var current Message
	secure := func() {
		conn = tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{s.certificate}, MinVersion: tls.VersionTLS12})
		current.Encrypted = true
	}
	if s.Implicit {
		secure()
	}
	reader := textproto.NewReader(bufio.NewReader(conn))
	say := func(key, usual string) bool {
		answer, other := s.Answers[key]
		if !other {
			answer = usual
		}
		_, _ = conn.Write([]byte(answer + "\r\n"))
		return !other
	}
	ask := func(prompt string) string {
		say("", "334 "+base64.StdEncoding.EncodeToString([]byte(prompt)))
		line, _ := reader.ReadLine()
		decoded, _ := base64.StdEncoding.DecodeString(line)
		return string(decoded)
	}
	say("greeting", "220 test")
	for {
		line, err := reader.ReadLine()
		if err != nil {
			return
		}
		command, rest, _ := strings.Cut(line, " ")
		command = strings.ToUpper(command)
		s.mu.Lock()
		s.commands = append(s.commands, command)
		s.mu.Unlock()
		switch command {
		case "EHLO":
			offers := "250-test\r\n"
			if !s.NoStartTLS && !current.Encrypted {
				offers += "250-STARTTLS\r\n"
			}
			if s.Mechanisms != "" {
				offers += "250-AUTH " + s.Mechanisms + "\r\n"
			}
			say(command, offers+"250 8BITMIME")
		case "STARTTLS":
			if say(command, "220 go") {
				secure()
				reader = textproto.NewReader(bufio.NewReader(conn))
			}
		case "AUTH":
			mechanism, initial, _ := strings.Cut(rest, " ")
			if mechanism == "LOGIN" {
				current.User, current.Password = ask("Username:"), ask("Password:")
			} else {
				decoded, _ := base64.StdEncoding.DecodeString(initial)
				if parts := strings.Split(string(decoded), "\x00"); len(parts) == 3 {
					current.User, current.Password = parts[1], parts[2]
				}
			}
			say(command, "235 ok")
		case "MAIL":
			current.From = rest
			say(command, "250 ok")
		case "RCPT":
			current.To = rest
			say(command, "250 ok")
		case "DATA":
			if !say(command, "354 go") {
				continue
			}
			content, err := reader.ReadDotBytes()
			if err != nil {
				return
			}
			current.Content = string(content)
			if say(".", "250 ok") {
				s.mu.Lock()
				s.messages = append(s.messages, current)
				s.mu.Unlock()
			}
		case "QUIT":
			say(command, "221 bye")
			return
		default:
			say(command, "500 unknown")
		}
	}
}
