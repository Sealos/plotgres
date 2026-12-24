package pgdial

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestAdvice(t *testing.T) {
	refused := Categorize(&net.OpError{Op: "dial", Err: errors.New("connection refused")})
	at := func(host string, change ...func(*Target)) Target {
		found := target(host)
		for _, c := range change {
			c(&found)
		}
		return found
	}
	tests := map[string]struct {
		target Target
		err    error
		want   string // a part of it, or nothing at all
	}{
		"localhost":                 {at("localhost"), refused, "enter host.docker.internal"},
		"localhost, absolute":       {at("LocalHost."), refused, "enter host.docker.internal"},
		"loopback":                  {at("127.0.0.1"), refused, "enter host.docker.internal"},
		"loopback, IPv6":            {at("::1"), NewError(TimedOut, context.DeadlineExceeded), "enter host.docker.internal"},
		"localhost of a tunnel":     {at("localhost", func(t *Target) { t.Tunnel.Host = "bastion" }), refused, ""},
		"another host":              {at("db.example.com"), refused, "listen_addresses"},
		"no answer":                 {at("db.example.com"), NewError(TimedOut, context.DeadlineExceeded), "firewall"},
		"name of Docker":            {at("host.docker.internal"), NewError(NameResolution, errors.New("no such host")), guide},
		"name of a service":         {at("postgres"), NewError(NameResolution, errors.New("no such host")), "same network"},
		"unknown name":              {at("db.example.com"), NewError(NameResolution, errors.New("no such host")), "spelling"},
		"no rule, without TLS":      {at("db"), Categorize(&pgconn.PgError{Code: invalidAuthorization}), "another TLS mode"},
		"wrong password":            {at("db"), Categorize(&pgconn.PgError{Code: "28P01"}), ""},
		"unknown database":          {at("db"), Categorize(&pgconn.PgError{Code: "3D000"}), "capital letters"},
		"TLS that is not there":     {at("db"), Categorize(errors.New("server refused TLS connection")), "does not offer encryption"},
		"TLS, for any other reason": {at("db"), NewError(TLS, nil), "TLS 1.2"},
		"another error":             {at("db"), errors.New("secret"), ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if got := test.target.Advice(test.err); (got == "") != (test.want == "") || !strings.Contains(got, test.want) {
				t.Errorf("advice = %q", got)
			}
		})
	}
}

func TestAdviceForCertificates(t *testing.T) {
	trusted, other := newAuthority(t), newAuthority(t)
	issue := func(template x509.Certificate) *tls.Certificate {
		certificate, key := sign(t, &template, &trusted)
		return &tls.Certificate{Certificate: [][]byte{certificate.Raw}, PrivateKey: key, Leaf: certificate}
	}
	// Whoever answers can write anything into the names.
	foreign := issue(x509.Certificate{DNSNames: []string{"a.example.com", "*.b.example.com", "call 555-1234 <now>", "c.example.com", "d.example.com"}})
	own := trusted.issue(t, "127.0.0.1")
	expired := issue(x509.Certificate{IPAddresses: own.Leaf.IPAddresses, NotBefore: time.Now().Add(-2 * time.Hour), NotAfter: time.Now().Add(-time.Hour)})
	for name, test := range map[string]struct {
		certificate *tls.Certificate
		ca          string
		want        string
	}{
		"other names":       {foreign, trusted.pem, "is for a.example.com, *.b.example.com, c.example.com and others. Enter"},
		"unknown authority": {&own, "", "Enter the certificate of that authority as the CA certificate"},
		"another authority": {&own, other.pem, "Another authority than that of the CA certificate"},
		"expired":           {expired, trusted.pem, "has expired"},
	} {
		t.Run(name, func(t *testing.T) {
			to := target("127.0.0.1")
			to.Port, to.TLSMode, to.CACertificate = newFakeServer(t, test.certificate).port, TLSVerifyFull, test.ca
			_, err := connect(t, NewDialer(nil, nil), to)
			if got := to.Advice(err); category(err) != TLS || !strings.Contains(got, test.want) {
				t.Errorf("advice = %q for %v (%v)", got, err, errors.Unwrap(err))
			}
		})
	}
}
