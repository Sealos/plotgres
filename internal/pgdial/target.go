package pgdial

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/netip"
	"regexp"
	"strings"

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
}

// Equal reports whether both lead to the same database in the same way.
func (t Target) Equal(other Target) bool {
	return t.Host == other.Host && t.Port == other.Port && t.Database == other.Database &&
		t.Username == other.Username && bytes.Equal(t.Password.Reveal(), other.Password.Reveal()) &&
		t.TLSMode == other.TLSMode && t.CACertificate == other.CACertificate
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
	if t.TLSMode == TLSDisable {
		return nil, nil
	}

	cfg := &tls.Config{ServerName: strings.TrimSuffix(t.Host, "."), MinVersion: tls.VersionTLS12}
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
