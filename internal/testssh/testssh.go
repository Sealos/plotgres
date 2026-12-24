// Package testssh has an SSH server for tests, which can also misbehave.
package testssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/Sealos/plotgres/internal/config"
)

// NewKey returns a private key as a person has it, and what signs with it.
func NewKey(t *testing.T) (config.Secret, ssh.Signer) {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(private, "")
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return config.NewSecret(pem.EncodeToMemory(block)), signer
}

// PublicLine is a public key as in a file known_hosts.
func PublicLine(key ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

// Server lets whoever has one key open tunnels.
type Server struct {
	Port    uint16
	HostKey ssh.Signer
	UserKey config.Secret

	mu       sync.Mutex
	behavior Behavior
	conns    []net.Conn
	signedIn int
	asked    []string
}

// Behavior is what the server does wrong.
type Behavior struct {
	// Refuse is why it opens no tunnel, or zero.
	Refuse ssh.RejectionReason
	// Silent makes it stop to answer once somebody is signed in.
	Silent bool
	// Deaf makes it ignore requests such as signs of life, while tunnels work.
	Deaf bool
	// Stuck makes it take nothing from tunnels that are open.
	Stuck bool
}

// Behave applies to what comes next.
func (s *Server) Behave(b Behavior) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.behavior = b
}

// New starts a server that ends with the test.
func New(t *testing.T) *Server {
	t.Helper()
	key, _ := NewKey(t)
	return NewFor(t, key)
}

// NewFor is New for a key of a kind that matters. The server takes only these algorithms for
// signatures, or the usual ones.
func NewFor(t *testing.T, key config.Secret, algorithms ...string) *Server {
	t.Helper()
	s := &Server{UserKey: key}
	_, s.HostKey = NewKey(t)
	user, err := ssh.ParsePrivateKey(key.Reveal())
	if err != nil {
		t.Fatal(err)
	}
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.Port = uint16(listener.Addr().(*net.TCPAddr).Port) //nolint:gosec // A port fits.
	t.Cleanup(func() {
		_ = listener.Close()
		s.Drop()
	})
	cfg := &ssh.ServerConfig{PublicKeyAuthAlgorithms: algorithms, PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if PublicLine(key) != PublicLine(user.PublicKey()) {
			return nil, io.EOF
		}
		return nil, nil
	}}
	cfg.AddHostKey(s.HostKey)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.conns = append(s.conns, conn)
			s.mu.Unlock()
			go s.serve(conn, cfg)
		}
	}()
	return s
}

// Drop breaks every connection, as a restart does.
func (s *Server) Drop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, conn := range s.conns {
		_ = conn.Close()
	}
	s.conns = nil
}

// Seen returns how often somebody signed in, and to where they wanted tunnels.
func (s *Server) Seen() (signedIn int, asked []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.signedIn, append([]string(nil), s.asked...)
}

func (s *Server) serve(conn net.Conn, cfg *ssh.ServerConfig) {
	defer func() { _ = conn.Close() }()
	server, channels, requests, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.signedIn++
	silent, deaf := s.behavior.Silent, s.behavior.Deaf
	s.mu.Unlock()
	if silent {
		_ = server.Wait()
		return
	}
	if deaf {
		go func() {
			for range requests { //nolint:revive // Without an answer.
			}
		}()
	} else {
		go ssh.DiscardRequests(requests)
	}
	for request := range channels {
		var to struct {
			Host     string
			Port     uint32
			From     string
			FromPort uint32
		}
		if err := ssh.Unmarshal(request.ExtraData(), &to); err != nil {
			return
		}
		address := net.JoinHostPort(to.Host, strconv.Itoa(int(to.Port)))
		s.mu.Lock()
		s.asked = append(s.asked, address)
		refuse, stuck := s.behavior.Refuse, s.behavior.Stuck
		s.mu.Unlock()
		if refuse != 0 {
			_ = request.Reject(refuse, "no")
			continue
		}
		go s.forward(request, address, stuck)
	}
}

func (s *Server) forward(request ssh.NewChannel, address string, stuck bool) {
	target, err := new(net.Dialer).DialContext(context.Background(), "tcp", address)
	if err != nil {
		_ = request.Reject(ssh.ConnectionFailed, "no")
		return
	}
	channel, requests, err := request.Accept()
	if err != nil {
		return
	}
	go ssh.DiscardRequests(requests)
	if stuck {
		return
	}
	go func() {
		_, _ = io.Copy(channel, target)
		_ = channel.Close()
	}()
	_, _ = io.Copy(target, channel)
	_ = target.Close()
}
