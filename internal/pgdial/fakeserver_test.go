package pgdial

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"
)

type authority struct {
	certificate *x509.Certificate
	key         *ecdsa.PrivateKey
	pem         string
}

func newAuthority(t *testing.T) authority {
	t.Helper()
	certificate, key := sign(t, &x509.Certificate{IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}, nil)
	return authority{certificate, key, encodeCertificate(certificate)}
}

// issue returns a server certificate for a name or an address.
func (a authority) issue(t *testing.T, host string) tls.Certificate {
	t.Helper()
	template := &x509.Certificate{ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	if address, err := netip.ParseAddr(host); err == nil {
		template.IPAddresses = []net.IP{address.AsSlice()}
	} else {
		template.DNSNames = []string{host}
	}
	certificate, key := sign(t, template, &a)
	return tls.Certificate{Certificate: [][]byte{certificate.Raw}, PrivateKey: key, Leaf: certificate}
}

func sign(t *testing.T, template *x509.Certificate, issuer *authority) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template.SerialNumber = big.NewInt(time.Now().UnixNano())
	if template.Subject.CommonName == "" {
		template.Subject = pkix.Name{CommonName: "Plotgres test"}
	}
	if template.NotAfter.IsZero() {
		template.NotBefore, template.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	}
	parent, parentKey := template, key
	if issuer != nil {
		parent, parentKey = issuer.certificate, issuer.key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, key.Public(), parentKey)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return certificate, key
}

func encodeCertificate(certificate *x509.Certificate) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Raw}))
}

// fakeServer speaks enough of the PostgreSQL protocol to accept anyone, and
// counts what it receives.
type fakeServer struct {
	port uint16

	mu                           sync.Mutex
	certificate                  *tls.Certificate
	startups, cancels, plaintext int
	// ask is what it asks to authenticate, or nil for nothing. passwords are the answers.
	ask       pgproto3.BackendMessage
	passwords []string
	// clients are the authorities whose certificates it wants from clients, if it wants any.
	clients *x509.CertPool
	// clientNames are the names in those that it accepted.
	clientNames []string
}

func newFakeServer(t *testing.T, certificate *tls.Certificate) *fakeServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	s := &fakeServer{port: uint16(listener.Addr().(*net.TCPAddr).Port), certificate: certificate}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return s
}

func (s *fakeServer) use(certificate *tls.Certificate) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.certificate = certificate
}

func (s *fakeServer) seen() (startups, cancels, plaintext int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.startups, s.cancels, s.plaintext
}

func (s *fakeServer) count(counter *int, encrypted bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	*counter++
	if !encrypted {
		s.plaintext++
	}
}

func (s *fakeServer) authenticate(backend *pgproto3.Backend) bool {
	backend.Send(s.ask)
	if err := backend.Flush(); err != nil {
		return false
	}
	if err := backend.SetAuthType(pgproto3.AuthTypeCleartextPassword); err != nil {
		return false
	}
	message, err := backend.Receive()
	if password, ok := message.(*pgproto3.PasswordMessage); ok && err == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.passwords = append(s.passwords, password.Password)
		return true
	}
	return false
}

func (s *fakeServer) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	encrypted := false
	for {
		backend := pgproto3.NewBackend(conn, conn)
		message, err := backend.ReceiveStartupMessage()
		if err != nil {
			return
		}
		switch message.(type) {
		case *pgproto3.SSLRequest:
			s.mu.Lock()
			certificate := s.certificate
			s.mu.Unlock()
			if certificate == nil {
				// The client must hang up now. One that downgrades would go on.
				if _, err := conn.Write([]byte("N")); err != nil {
					return
				}
				continue
			}
			if _, err := conn.Write([]byte("S")); err != nil {
				return
			}
			settings := &tls.Config{Certificates: []tls.Certificate{*certificate}}
			if s.clients != nil {
				settings.ClientAuth, settings.ClientCAs = tls.RequireAndVerifyClientCert, s.clients
			}
			protected := tls.Server(conn, settings)
			if err := protected.Handshake(); err != nil {
				return
			}
			for _, shown := range protected.ConnectionState().PeerCertificates {
				s.mu.Lock()
				s.clientNames = append(s.clientNames, shown.Subject.CommonName)
				s.mu.Unlock()
			}
			conn, encrypted = protected, true
		case *pgproto3.CancelRequest:
			s.count(&s.cancels, encrypted)
			return
		case *pgproto3.StartupMessage:
			s.count(&s.startups, encrypted)
			if s.ask != nil && !s.authenticate(backend) {
				return
			}
			backend.Send(&pgproto3.AuthenticationOk{})
			backend.Send(&pgproto3.BackendKeyData{ProcessID: 1, SecretKey: []byte{1, 2, 3, 4}})
			backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
			if err := backend.Flush(); err != nil {
				return
			}
			_, _ = backend.Receive()
			return
		}
	}
}
