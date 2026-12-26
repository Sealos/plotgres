package pgdial

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/config"
)

// TLSMode says how a connection is encrypted and verified. The names are those
// of PostgreSQL's sslmode. The modes that can fall back to plaintext are absent.
type TLSMode string

// Modes, from weakest to strongest.
const (
	TLSDisable    TLSMode = "disable"     // plaintext
	TLSRequire    TLSMode = "require"     // encrypted, but the server is not verified
	TLSVerifyCA   TLSMode = "verify-ca"   // the certificate comes from a trusted authority
	TLSVerifyFull TLSMode = "verify-full" // and it is for this host
)

// authentication returns the methods that the server may choose, as in libpq's
// require_auth. Empty means all of them. Without a verified certificate anyone can
// pretend to be the server, so it must not get the password itself.
func (m TLSMode) authentication() string {
	switch m {
	case TLSVerifyCA, TLSVerifyFull:
		return ""
	case TLSDisable, TLSRequire:
	}
	return "scram-sha-256,md5,none"
}

// Target is a database and how to reach it.
type Target struct {
	Host     string // a name or an address
	Port     uint16
	Database string
	Username string
	Password config.Secret
	TLSMode  TLSMode
	// CACertificate has the trusted authorities in PEM form. If it is empty, the
	// authorities of the operating system are trusted.
	CACertificate string
	// ClientCertificate, in PEM form with its chain, and ClientKey prove to the server who
	// connects. Both are empty if it does not ask for them.
	ClientCertificate string
	ClientKey         config.Secret
	// Tunnel is how Host is reached, if not directly. Then Host is as the SSH server knows it.
	Tunnel Tunnel
}

// Equal reports whether both lead to the same database in the same way.
func (t Target) Equal(other Target) bool { return t.Fingerprint() == other.Fingerprint() }

// Fingerprint is the same for the same database, reached in the same way with the same secrets,
// which it does not reveal.
func (t Target) Fingerprint() string {
	hash := sha256.New()
	_, _ = fmt.Fprintf(hash, "%q %d %q %q %q %q %q %q %q %q", t.Host, t.Port, t.Database, t.Username, t.Password.Reveal(),
		t.TLSMode, t.CACertificate, t.ClientCertificate, t.ClientKey.Reveal(), t.Tunnel.fingerprint())
	return hex.EncodeToString(hash.Sum(nil))
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_.-]*[A-Za-z0-9_])?\.?$`)

// InvalidError says what is wrong with the settings of a Target. It can be shown
// to the person who entered them.
type InvalidError string

func (e InvalidError) Error() string { return string(e) }

// Validate returns an InvalidError unless a connection to t can be tried.
func (t Target) Validate() error {
	address, err := netip.ParseAddr(t.Host)
	switch {
	case err == nil && address.Zone() != "":
		return InvalidError("the host cannot have an IPv6 zone")
	case err != nil && (len(t.Host) > 253 || !hostName.MatchString(t.Host)):
		return InvalidError("the host must be a host name or an IP address, without a port")
	case t.Port == 0:
		return InvalidError("the port must be from 1 to 65535")
	case t.Database == "":
		return InvalidError("the database is required")
	case t.Username == "":
		return InvalidError("the user is required")
	case strings.Contains(t.Database+t.Username+string(t.Password.Reveal()), "\x00"):
		return InvalidError("the database, user and password cannot contain a null character")
	}
	if t.Tunnel.Used() {
		if err := t.Tunnel.validate(); err != nil {
			return err
		}
	}
	_, err = t.tlsConfig()
	return err
}

func (t Target) tlsConfig() (*tls.Config, error) {
	switch t.TLSMode {
	case TLSDisable, TLSRequire:
		// Ignoring the certificate would suggest a verification that does not happen.
		if t.CACertificate != "" {
			return nil, InvalidError("a CA certificate needs the TLS mode verify-ca or verify-full")
		}
	case TLSVerifyCA, TLSVerifyFull:
	default:
		return nil, InvalidError("the TLS mode must be disable, require, verify-ca or verify-full")
	}
	client, err := t.clientPair()
	if err != nil {
		return nil, err
	}
	if t.TLSMode == TLSDisable {
		return nil, nil
	}

	cfg := &tls.Config{ServerName: strings.TrimSuffix(t.Host, "."), MinVersion: tls.VersionTLS12}
	if client != nil {
		// Always sent if the server asks, as libpq does. Certificates alone would leave it out if
		// the server names other authorities, and then nobody learns why it is refused.
		cfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return client, nil }
	}
	if t.CACertificate != "" {
		cfg.RootCAs = x509.NewCertPool()
		if !cfg.RootCAs.AppendCertsFromPEM([]byte(t.CACertificate)) {
			return nil, InvalidError("the CA certificate must be in PEM form")
		}
	}
	switch t.TLSMode {
	case TLSRequire:
		cfg.InsecureSkipVerify = true //nolint:gosec // This mode does not verify the server, as in PostgreSQL.
	case TLSVerifyCA:
		cfg.InsecureSkipVerify = true //nolint:gosec // crypto/tls always verifies the name too, so the rest is done below.
		cfg.VerifyConnection = func(state tls.ConnectionState) error {
			options := x509.VerifyOptions{Roots: cfg.RootCAs, Intermediates: x509.NewCertPool()}
			for _, certificate := range state.PeerCertificates[1:] {
				options.Intermediates.AddCert(certificate)
			}
			_, err := state.PeerCertificates[0].Verify(options)
			return err
		}
	case TLSDisable, TLSVerifyFull:
	}
	return cfg, nil
}

// clientPair returns nil if there is no client certificate.
func (t Target) clientPair() (*tls.Certificate, error) {
	switch hasKey := len(t.ClientKey.Reveal()) > 0; {
	case t.ClientCertificate == "" && !hasKey:
		return nil, nil
	case t.ClientCertificate == "":
		return nil, InvalidError("a client key needs its client certificate")
	case !hasKey:
		return nil, InvalidError("a client certificate needs its key")
	case t.TLSMode == TLSDisable:
		return nil, InvalidError("a client certificate needs a TLS mode that encrypts: require, verify-ca or verify-full")
	}
	if _, err := ParseClientCertificate(t.ClientCertificate); err != nil {
		return nil, err
	}
	block, rest := pem.Decode(t.ClientKey.Reveal())
	if block != nil && block.Type == "EC PARAMETERS" { // openssl ecparam writes these first.
		block, _ = pem.Decode(rest)
	}
	switch {
	case block == nil || !strings.HasSuffix(block.Type, "PRIVATE KEY"):
		return nil, InvalidError("the client key must be a private key in PEM form")
	case block.Type == "ENCRYPTED PRIVATE KEY" || strings.Contains(block.Headers["Proc-Type"], "ENCRYPTED"):
		return nil, InvalidError("the client key has a passphrase. Remove it with: openssl pkey -in client.key -out client-plain.key. Plotgres stores the key encrypted")
	}
	pair, err := tls.X509KeyPair([]byte(t.ClientCertificate), t.ClientKey.Reveal())
	if err != nil {
		return nil, InvalidError("the client certificate and the client key do not belong together, or the key is of a kind that is not supported")
	}
	return &pair, nil
}

// PlainCertificates returns the certificates of a text in PEM form and nothing else of it, or an
// InvalidError. name is what the field is called. Certificates are stored and shown as they are,
// so a private key must never get in there: many files have both.
func PlainCertificates(name, text string) (string, error) {
	const withKey = " also has a private key, or something else that is not a certificate. Enter only the parts from BEGIN CERTIFICATE to END CERTIFICATE"
	if strings.Contains(text, "PRIVATE KEY") { // Also one that is damaged, which pem.Decode skips.
		if name == clientCertificateName {
			return "", InvalidError("the " + name + withKey + ", and the key into the field for the key of the certificate")
		}
		return "", InvalidError("the " + name + withKey)
	}
	var plain strings.Builder
	for rest := []byte(text); ; {
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			return "", InvalidError("the " + name + withKey)
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return "", InvalidError("the " + name + " cannot be read")
		}
		_ = pem.Encode(&plain, &pem.Block{Type: block.Type, Bytes: block.Bytes}) // It never fails here.
	}
	if plain.Len() == 0 {
		return "", InvalidError("the " + name + " must be in PEM form, and begin with BEGIN CERTIFICATE")
	}
	return plain.String(), nil
}

const clientCertificateName = "client certificate"

// PlainClientCertificate is PlainCertificates for that of the client, with its chain.
func PlainClientCertificate(text string) (string, error) {
	return PlainCertificates(clientCertificateName, text)
}

// ParseClientCertificate returns the first certificate, which is that of the client, or an
// InvalidError.
func ParseClientCertificate(text string) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, InvalidError("the client certificate must be in PEM form, and begin with BEGIN CERTIFICATE")
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, InvalidError("the client certificate cannot be read")
	}
	return certificate, nil
}

// checkClientCertificate returns an Error if the client certificate is not valid now. The
// server would refuse it with less to go by.
func (t Target) checkClientCertificate(now time.Time) error {
	if t.ClientCertificate == "" {
		return nil
	}
	certificate, err := ParseClientCertificate(t.ClientCertificate)
	switch {
	case err != nil:
		return err
	case now.After(certificate.NotAfter):
		return &Error{ClientCertificateExpired, detail("it was valid until " + certificate.NotAfter.UTC().Format(time.RFC1123))}
	case now.Before(certificate.NotBefore):
		return &Error{ClientCertificateEarly, detail("it is valid from " + certificate.NotBefore.UTC().Format(time.RFC1123))}
	}
	return nil
}

// handshake completes TLS before pgconn sends anything, only so that failures
// can be told apart from those of the network.
func handshake(ctx context.Context, _ *pgconn.Config, conn net.Conn) (net.Conn, error) {
	if encrypted, ok := conn.(*tls.Conn); ok {
		if err := encrypted.HandshakeContext(ctx); err != nil && ctx.Err() == nil {
			return conn, &Error{Category: TLS, err: err}
		} else if err != nil {
			return conn, err
		}
	}
	return conn, nil
}
