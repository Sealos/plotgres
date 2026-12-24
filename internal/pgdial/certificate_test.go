package pgdial

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/config"
)

// client returns a certificate for a client that is valid between two times from now, and its key.
func (a authority) client(t *testing.T, from, until time.Duration) (certificate string, key config.Secret) {
	t.Helper()
	// OpenSSL takes one with the name of its authority for one that signs itself.
	made, private := sign(t, &x509.Certificate{
		Subject:     pkix.Name{CommonName: "reader"},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, NotBefore: time.Now().Add(from), NotAfter: time.Now().Add(until),
	}, &a)
	return encodeCertificate(made), encodeKey(t, private)
}

func encodeKey(t *testing.T, key any) config.Secret {
	t.Helper()
	encoded, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return config.NewSecret(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded}))
}

func TestClientCertificates(t *testing.T) {
	trusted, stranger := newAuthority(t), newAuthority(t)
	certificate := trusted.issue(t, "127.0.0.1")
	server := newFakeServer(t, &certificate)
	server.clients = x509.NewCertPool()
	server.clients.AddCert(trusted.certificate)
	base := target("127.0.0.1")
	base.Port, base.TLSMode, base.CACertificate = server.port, TLSVerifyFull, trusted.pem

	accepted := base
	accepted.ClientCertificate, accepted.ClientKey = trusted.client(t, -time.Hour, time.Hour)
	for _, mode := range []TLSMode{TLSVerifyFull, TLSVerifyCA, TLSRequire} {
		if accepted.TLSMode = mode; mode == TLSRequire {
			accepted.CACertificate = ""
		}
		conn, err := connect(t, NewDialer(nil, nil), accepted)
		if err != nil {
			t.Fatalf("%s: %v (%v)", mode, err, errors.Unwrap(err))
		}
		// The request to cancel needs the certificate too.
		if err := conn.CancelRequest(t.Context()); err != nil {
			t.Errorf("cancel with %s: %v", mode, err)
		}
	}
	server.mu.Lock()
	if len(server.clientNames) < 3 || server.clientNames[0] != "reader" {
		t.Errorf("the server saw %v", server.clientNames)
	}
	server.mu.Unlock()

	unknown := base
	unknown.ClientCertificate, unknown.ClientKey = stranger.client(t, -time.Hour, time.Hour)
	for name, refused := range map[string]Target{"none": base, "of another authority": unknown} {
		if _, err := connect(t, NewDialer(nil, nil), refused); category(err) != ClientCertificateRefused {
			t.Errorf("certificate %s: %v (%v)", name, err, errors.Unwrap(err))
		}
	}
}

func TestClientCertificateThatIsNotValidNow(t *testing.T) {
	trusted := newAuthority(t)
	for want, times := range map[Category][2]time.Duration{
		ClientCertificateExpired: {-2 * time.Hour, -time.Hour},
		ClientCertificateEarly:   {time.Hour, 2 * time.Hour},
	} {
		old := target("127.0.0.1")
		old.TLSMode = TLSVerifyFull
		old.ClientCertificate, old.ClientKey = trusted.client(t, times[0], times[1])
		if err := old.Validate(); err != nil {
			t.Errorf("%s cannot be stored: %v", want, err)
		}
		_, err := NewDialer(nil, nil).Config(old)
		if category(err) != want {
			t.Errorf("error = %v, want %s", err, want)
			continue
		}
		if known := new(Error); !errors.As(err, &known) || !strings.Contains(known.Detail(), "20") {
			t.Errorf("no date in %v", err)
		}
	}
}

func TestInvalidClientCertificates(t *testing.T) {
	trusted := newAuthority(t)
	certificate, key := trusted.client(t, -time.Hour, time.Hour)
	_, other := trusted.client(t, -time.Hour, time.Hour)
	locked := config.NewSecret(pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: []byte("x")}))
	for name, test := range map[string]struct {
		mode        TLSMode
		certificate string
		key         config.Secret
		want        string
	}{
		"no key":              {TLSRequire, certificate, config.Secret{}, "needs its key"},
		"no certificate":      {TLSRequire, "", key, "needs its client certificate"},
		"without encryption":  {TLSDisable, certificate, key, "TLS mode that encrypts"},
		"another key":         {TLSRequire, certificate, other, "belong together"},
		"key with passphrase": {TLSRequire, certificate, locked, "openssl pkey"},
		"both exchanged":      {TLSRequire, string(key.Reveal()), config.NewSecret([]byte(certificate)), "BEGIN CERTIFICATE"},
		"no text":             {TLSRequire, "x", key, "PEM"},
	} {
		invalid := target("db.example.com")
		invalid.TLSMode, invalid.ClientCertificate, invalid.ClientKey = test.mode, test.certificate, test.key
		err := invalid.Validate()
		if !errors.As(err, new(InvalidError)) || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), string(key.Reveal())) {
			t.Errorf("%s: the message has the key", name)
		}
	}
}

// Files often have both, and a certificate is stored and shown as it is.
func TestCertificatesWithSomethingElse(t *testing.T) {
	trusted := newAuthority(t)
	certificate, key := trusted.client(t, -time.Hour, time.Hour)
	secret := string(key.Reveal())
	for name, text := range map[string]string{
		"key after it": certificate + secret, "key before it": secret + certificate, "only a key": secret,
		"damaged key":   certificate + strings.Replace(secret, "-----END PRIVATE KEY-----", "", 1),
		"another block": certificate + string(pem.EncodeToMemory(&pem.Block{Type: "PKCS7", Bytes: []byte("x")})),
		"nothing":       "x",
	} {
		plain, err := PlainClientCertificate(text)
		if plain != "" || !errors.As(err, new(InvalidError)) {
			t.Errorf("%s: %v", name, err)
		} else if strings.Contains(err.Error(), strings.Split(secret, "\n")[1]) {
			t.Errorf("%s: the message has the key", name)
		}
		if _, err := PlainCertificates("CA certificate", text); !errors.As(err, new(InvalidError)) {
			t.Errorf("%s as a CA certificate: %v", name, err)
		}
	}
	if plain, err := PlainClientCertificate("subject=reader\r\n" + certificate + trusted.pem + "left over"); err != nil || plain != certificate+trusted.pem {
		t.Errorf("a chain with text around it: %q, %v", plain, err)
	}
}

func TestRefusalWithoutAPasswordSaysMore(t *testing.T) {
	for code, more := range map[string]bool{"28000": true, "28P01": false} {
		err := Categorize(&pgconn.PgError{Code: code})
		if err.Category != Authentication || strings.Contains(err.Detail(), "client certificate") != more {
			t.Errorf("%s: %s", code, err.Detail())
		}
	}
}

func TestFingerprintHasEverything(t *testing.T) {
	base := target("db.example.com")
	for name, change := range map[string]func(*Target){
		"host": func(o *Target) { o.Host = "x" }, "port": func(o *Target) { o.Port++ }, "database": func(o *Target) { o.Database = "x" },
		"username": func(o *Target) { o.Username = "x" }, "password": func(o *Target) { o.Password = config.NewSecret([]byte("x")) },
		"mode": func(o *Target) { o.TLSMode = TLSRequire }, "authority": func(o *Target) { o.CACertificate = "x" },
		"certificate": func(o *Target) { o.ClientCertificate = "x" }, "tunnel": func(o *Target) { o.Tunnel.Host = "x" }, "host key": func(o *Target) { o.Tunnel.HostKey = "x" },
		"SSH user": func(o *Target) { o.Tunnel.Username = "x" }, "SSH key": func(o *Target) { o.Tunnel.Key = config.NewSecret([]byte("x")) },
		"client key": func(o *Target) { o.ClientKey = config.NewSecret([]byte("x")) },
	} {
		other := base
		change(&other)
		if base.Equal(other) || !other.Equal(other) {
			t.Errorf("%s is not compared", name)
		}
	}
}
