// Package testslack is a server for tests that answers as Slack does, or as the test wants.
// Nothing in the tests reaches the real one. With other Hosts, it stands for the receivers of
// webhooks and for Microsoft Teams.
package testslack

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Server takes every message unless Answer says otherwise.
type Server struct {
	// Hosts are what the certificate is for. Default: those of Slack.
	Hosts []string
	Roots *x509.CertPool

	address string
	mu      sync.Mutex
	answer  *Answer
	got     []Request
	dialled []string
}

// Answer is what the server says instead of taking a message.
type Answer struct {
	Status int
	Header map[string]string
	Body   string
}

// Request is what the server got.
type Request struct {
	Host, Path, Authorization, ContentType string
	Body                                   string
	Header                                 http.Header
	// Message is the body as JSON.
	Message map[string]any
}

// Start listens on 127.0.0.1 until the test ends.
func (s *Server) Start(t *testing.T) *Server {
	t.Helper()
	if s.Hosts == nil {
		s.Hosts = []string{"slack.com", "hooks.slack.com"}
	}
	web := httptest.NewUnstartedServer(http.HandlerFunc(s.serve))
	web.TLS = &tls.Config{Certificates: []tls.Certificate{s.certificate(t)}, MinVersion: tls.VersionTLS12}
	web.EnableHTTP2 = true
	web.StartTLS()
	t.Cleanup(func() { web.CloseClientConnections(); web.Close() })
	s.address = web.Listener.Addr().String()
	return s
}

// Dial connects to this server, whatever the host is.
func (s *Server) Dial(ctx context.Context, host string, _ uint16) (net.Conn, error) {
	s.mu.Lock()
	s.dialled = append(s.dialled, host)
	s.mu.Unlock()
	return new(net.Dialer).DialContext(ctx, "tcp", s.address)
}

// Say sets the answer from now on. nil takes the messages again.
func (s *Server) Say(answer *Answer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answer = answer
}

// Requests returns what arrived until now.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request{}, s.got...)
}

// Dialled returns the hosts of the connections until now.
func (s *Server) Dialled() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.dialled, " ")
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	got := Request{Host: r.Host, Path: r.URL.Path, Authorization: r.Header.Get("Authorization"), ContentType: r.Header.Get("Content-Type"), Body: string(body), Header: r.Header.Clone()}
	_ = json.Unmarshal(body, &got.Message)
	s.mu.Lock()
	s.got = append(s.got, got)
	answer := s.answer
	s.mu.Unlock()
	switch {
	case answer != nil:
		for name, value := range answer.Header {
			w.Header().Set(name, value)
		}
		w.WriteHeader(answer.Status)
		_, _ = io.WriteString(w, answer.Body)
	case r.Host == "hooks.slack.com":
		_, _ = io.WriteString(w, "ok")
	default:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = io.WriteString(w, `{"ok":true,"channel":"C0123456789","ts":"1503435956.000247"}`)
	}
}

func (s *Server) certificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: s.Hosts[0]}, DNSNames: s.Hosts,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	s.Roots = x509.NewCertPool()
	s.Roots.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}
