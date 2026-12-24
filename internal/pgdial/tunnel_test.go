package pgdial

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/testssh"
)

func through(server *testssh.Server, database *fakeServer) Target {
	t := target("127.0.0.1")
	t.Port = database.port
	t.Tunnel = Tunnel{Host: "127.0.0.1", Port: server.Port, Username: "tunnel", HostKey: testssh.PublicLine(server.HostKey.PublicKey()), Key: server.UserKey}
	return t
}

func eventually(t *testing.T, what string, condition func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !condition(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("this did not happen: %s", what)
		}
	}
}

func (all *tunnels) count() int {
	all.mu.Lock()
	defer all.mu.Unlock()
	return len(all.open)
}

func TestSessionsShareATunnelThatClosesWithTheLast(t *testing.T) {
	server, database := testssh.New(t), newFakeServer(t, nil)
	d, destination := NewDialer(nil, nil), through(server, database)
	first, err := connect(t, d, destination)
	if err != nil {
		t.Fatalf("%v (%v)", err, errors.Unwrap(err))
	}
	second, err := connect(t, d, destination)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.CancelRequest(t.Context()); err != nil {
		t.Errorf("cancel: %v", err)
	}
	eventually(t, "the request to cancel arrives", func() bool { _, cancels, _ := database.seen(); return cancels == 1 })
	if signedIn, asked := server.Seen(); signedIn != 1 || len(asked) != 3 {
		t.Errorf("%d SSH connections for %v", signedIn, asked)
	}
	_ = first.Close(t.Context())
	if d.tunnels.count() != 1 {
		t.Error("the tunnel closed while a session used it")
	}
	_ = second.Close(t.Context())
	eventually(t, "the tunnel closes", func() bool { return d.tunnels.count() == 0 })
}

func TestTunnelInsideWhichIsTLS(t *testing.T) {
	authority := newAuthority(t)
	certificate := authority.issue(t, "127.0.0.1")
	server, database := testssh.New(t), newFakeServer(t, &certificate)
	destination := through(server, database)
	destination.TLSMode, destination.CACertificate = TLSVerifyFull, authority.pem
	conn, err := connect(t, NewDialer(nil, nil), destination)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.CancelRequest(t.Context()); err != nil {
		t.Error(err)
	}
	if _, _, plaintext := database.seen(); plaintext != 0 {
		t.Error("something was sent without TLS")
	}
	wrong := authority.issue(t, "other.example.com")
	database.use(&wrong)
	if _, err := connect(t, NewDialer(nil, nil), destination); category(err) != TLS {
		t.Errorf("a certificate for another host: %v", err)
	}
}

func TestTunnelNeedsTheStoredHostKey(t *testing.T) {
	server, database := testssh.New(t), newFakeServer(t, nil)
	_, other := testssh.NewKey(t)
	destination := through(server, database)
	destination.Tunnel.HostKey = testssh.PublicLine(other.PublicKey())
	_, err := connect(t, NewDialer(nil, nil), destination)
	if category(err) != SSHHostKey {
		t.Fatalf("%v (%v)", err, errors.Unwrap(err))
	}
	if known := new(Error); !errors.As(err, &known) || !strings.Contains(known.Detail(), ssh.FingerprintSHA256(server.HostKey.PublicKey())) {
		t.Errorf("no fingerprint in %v", err)
	}
	// One of a kind that the server does not have.
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ofAnotherKind, err := ssh.NewPublicKey(private.Public())
	if err != nil {
		t.Fatal(err)
	}
	destination.Tunnel.HostKey = testssh.PublicLine(ofAnotherKind)
	if _, err := connect(t, NewDialer(nil, nil), destination); category(err) != SSHHostKey {
		t.Errorf("another kind of key: %v (%v)", err, errors.Unwrap(err))
	}
	destination.Tunnel.HostKey = ""
	if _, err := NewDialer(nil, nil).Config(destination); !errors.As(err, new(InvalidError)) {
		t.Errorf("without a host key: %v", err)
	}
	if signedIn, asked := server.Seen(); signedIn != 0 || len(asked) != 0 {
		t.Error("the server got further than its key")
	}
}

func TestAWrongSSHKeyDoesNotUseTheTunnelOfAnother(t *testing.T) {
	server, database := testssh.New(t), newFakeServer(t, nil)
	d, destination := NewDialer(nil, nil), through(server, database)
	if _, err := connect(t, d, destination); err != nil {
		t.Fatal(err)
	}
	destination.Tunnel.Key, _ = testssh.NewKey(t)
	if _, err := connect(t, d, destination); category(err) != SSHAuthentication {
		t.Errorf("%v (%v)", err, errors.Unwrap(err))
	}
}

func TestWhatFailsBehindTheTunnel(t *testing.T) {
	server, database := testssh.New(t), newFakeServer(t, nil)
	d, destination := NewDialer(nil, nil), through(server, database)
	for reason, want := range map[ssh.RejectionReason]Category{ssh.Prohibited: SSHForwarding, ssh.ConnectionFailed: SSHTarget} {
		server.Behave(testssh.Behavior{Refuse: reason})
		if _, err := connect(t, d, destination); category(err) != want {
			t.Errorf("%s: %v (%v)", reason, err, errors.Unwrap(err))
		}
	}
	eventually(t, "tunnels without a session close", func() bool { return d.tunnels.count() == 0 })
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	destination.Tunnel.Port = uint16(closed.Addr().(*net.TCPAddr).Port)
	_ = closed.Close()
	if _, err := connect(t, d, destination); category(err) != SSHUnreachable {
		t.Errorf("no SSH server: %v", err)
	}
}

func TestABrokenTunnelIsReplaced(t *testing.T) {
	server, database := testssh.New(t), newFakeServer(t, nil)
	d, destination := NewDialer(nil, nil), through(server, database)
	conn, err := connect(t, d, destination)
	if err != nil {
		t.Fatal(err)
	}
	server.Drop()
	// The session notices it by itself.
	if _, err := conn.Conn().Read(make([]byte, 1)); err == nil {
		t.Error("the session goes on")
	}
	if _, err := connect(t, d, destination); err != nil {
		t.Errorf("after the break: %v (%v)", err, errors.Unwrap(err))
	}
	if signedIn, _ := server.Seen(); signedIn != 2 {
		t.Errorf("%d SSH connections", signedIn)
	}
}

func TestATunnelThatDoesNotAnswerIsClosed(t *testing.T) {
	server, database := testssh.New(t), newFakeServer(t, nil)
	server.Behave(testssh.Behavior{Silent: true})
	d := NewDialer(nil, nil)
	d.tunnels.alive = 20 * time.Millisecond
	started := time.Now()
	if _, err := connect(t, d, through(server, database)); category(err) != SSHUnreachable {
		t.Errorf("%v (%v)", err, errors.Unwrap(err))
	}
	// Not after the time limit for connecting.
	if time.Since(started) >= attemptTimeout {
		t.Error("nobody noticed that the server is silent")
	}
}

// Behind a large result, the answer to a sign of life can be late.
func TestATunnelWithTrafficIsAlive(t *testing.T) {
	server := testssh.New(t)
	server.Behave(testssh.Behavior{Deaf: true})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	quiet := make(chan struct{})
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				for {
					select {
					case <-quiet:
						return // The connection stays.
					case <-time.After(5 * time.Millisecond):
						if _, err := conn.Write([]byte("x")); err != nil {
							return
						}
					}
				}
			}()
		}
	}()
	const every = 200 * time.Millisecond
	for attempt := 1; ; attempt++ {
		d := NewDialer(nil, nil)
		d.tunnels.alive = every
		destination := through(server, &fakeServer{port: uint16(listener.Addr().(*net.TCPAddr).Port)})
		conn, err := d.dialThrough(t.Context(), destination)
		if err != nil {
			t.Fatal(err)
		}
		last, gap := time.Now(), time.Duration(0)
		for started := last; time.Since(started) < 6*every && err == nil; {
			_, err = conn.Read(make([]byte, 1))
			gap, last = max(gap, time.Since(last)), time.Now()
		}
		if err != nil && gap >= every && attempt < 20 {
			continue // The machine was too busy, so there was no traffic for a while.
		}
		if err != nil {
			t.Fatalf("the tunnel closed although something arrived all the time: %v", err)
		}
		close(quiet)
		eventually(t, "the tunnel closes once nothing arrives", func() bool { return d.tunnels.count() == 0 })
		_ = conn.Close()
		return
	}
}

func TestDeadlinesWorkInATunnel(t *testing.T) {
	server, database := testssh.New(t), newFakeServer(t, nil)
	d := NewDialer(nil, nil)
	conn, err := d.dialThrough(t.Context(), through(server, database))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Millisecond))
	if _, err := conn.Read(make([]byte, 1)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("read: %v", err)
	}
	// A deadline that is taken back leaves the session as it was.
	_ = conn.SetDeadline(time.Time{})
	if _, err := conn.Write([]byte{0, 0, 0, 8, 4, 210, 22, 47}); err != nil { // Asks for TLS.
		t.Errorf("write: %v", err)
	}
	if n, err := conn.Read(make([]byte, 1)); n != 1 || err != nil {
		t.Errorf("read afterwards: %v", err)
	}
	if conn.RemoteAddr().String() != net.JoinHostPort("127.0.0.1", strconv.Itoa(int(database.port))) {
		t.Errorf("remote address %s", conn.RemoteAddr())
	}
}

// fill writes to a connection through a stuck server until something cannot leave, however long that takes. The server
// grants a window of 2 MiB, and never more because it reads nothing, so the last byte stays here.
func fill(t *testing.T, conn net.Conn) {
	t.Helper()
	if _, err := conn.Write(make([]byte, 2<<20+1)); err != nil {
		t.Fatal(err)
	}
}

func TestAServerThatTakesNothingCannotKeepTheTunnel(t *testing.T) {
	server, database := testssh.New(t), newFakeServer(t, nil)
	server.Behave(testssh.Behavior{Stuck: true})
	d := NewDialer(nil, nil)
	conn, err := d.dialThrough(t.Context(), through(server, database))
	if err != nil {
		t.Fatal(err)
	}
	fill(t, conn)
	_ = conn.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
	if _, err = conn.Write([]byte("x")); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("write: %v", err)
	}
	_ = conn.Close()
	eventually(t, "the tunnel closes", func() bool { return d.tunnels.count() == 0 })
}

func TestAStuckTunnelGetsNoNewSessions(t *testing.T) {
	server, database := testssh.New(t), newFakeServer(t, nil)
	d, destination := NewDialer(nil, nil), through(server, database)
	healthy, err := d.dialThrough(t.Context(), destination)
	if err != nil {
		t.Fatal(err)
	}
	server.Behave(testssh.Behavior{Stuck: true})
	stuck, err := d.dialThrough(t.Context(), destination)
	if err != nil {
		t.Fatal(err)
	}
	fill(t, stuck)
	_ = stuck.Close()
	eventually(t, "the tunnel is retired", func() bool { return d.tunnels.count() == 0 })
	// The channel is closed too, although the tunnel stays for the other session.
	select {
	case <-stuck.(*channelConn).copied:
	case <-time.After(20 * time.Second):
		t.Error("the channel is still open")
	}
	// The other session goes on.
	if _, err := healthy.Write([]byte{0, 0, 0, 8, 4, 210, 22, 47}); err != nil {
		t.Error(err)
	}
	if n, err := healthy.Read(make([]byte, 1)); n != 1 || err != nil {
		t.Errorf("the other session ended: %v", err)
	}
	_ = healthy.Close()
}

func TestNothingUsesSHA1(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		t.Fatal(err)
	}
	_, host := testssh.NewKey(t)
	settings := Tunnel{Host: "bastion", Port: 22, Username: "tunnel", HostKey: testssh.PublicLine(host.PublicKey()), Key: config.NewSecret(pem.EncodeToMemory(block))}
	cfg, err := settings.clientConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.MACs) == 0 || len(cfg.KeyExchanges) == 0 || strings.Contains(strings.Join(append(cfg.MACs, cfg.KeyExchanges...), " "), "sha1") {
		t.Errorf("algorithms: %v %v", cfg.MACs, cfg.KeyExchanges)
	}
	// Against a server that takes RSA keys and nothing else.
	server := testssh.NewFor(t, config.NewSecret(pem.EncodeToMemory(block)))
	destination := through(server, newFakeServer(t, nil))
	if _, err := connect(t, NewDialer(nil, nil), destination); err != nil {
		t.Errorf("RSA key: %v (%v)", err, errors.Unwrap(err))
	}
}

func TestAnRSAKeyAndAServerWithoutSHA2(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		t.Fatal(err)
	}
	server := testssh.NewFor(t, config.NewSecret(pem.EncodeToMemory(block)), ssh.KeyAlgoRSA)
	_, err = connect(t, NewDialer(nil, nil), through(server, newFakeServer(t, nil)))
	if known := new(Error); category(err) != SSHAuthentication || !errors.As(err, &known) || !strings.Contains(known.Detail(), "ed25519") {
		t.Errorf("%v (%v)", err, errors.Unwrap(err))
	}
}

func TestWhoeverGivesUpDoesNotStopTheOthers(t *testing.T) {
	server, database := testssh.New(t), newFakeServer(t, nil)
	d, destination := NewDialer(nil, nil), through(server, database)
	reached, release := make(chan struct{}), make(chan struct{})
	dial := d.dial
	d.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		close(reached) // Panics if there is a second SSH connection.
		<-release
		return dial(ctx, network, address)
	}
	impatient, giveUp := context.WithCancel(t.Context())
	failed := make(chan error, 1)
	go func() {
		_, err := d.dialThrough(impatient, destination)
		failed <- err
	}()
	<-reached
	var others sync.WaitGroup
	for range 3 {
		others.Go(func() {
			conn, err := d.dialThrough(t.Context(), destination)
			if err != nil {
				t.Errorf("another: %v", err)
				return
			}
			_ = conn.Close()
		})
	}
	eventually(t, "the others wait", func() bool {
		d.tunnels.mu.Lock()
		defer d.tunnels.mu.Unlock()
		for _, open := range d.tunnels.open {
			return open.users == 4
		}
		return false
	})
	giveUp()
	if err := <-failed; err == nil {
		t.Error("whoever gave up got a connection")
	}
	close(release)
	others.Wait()
	eventually(t, "the tunnel closes", func() bool { return d.tunnels.count() == 0 })
}

func TestAddressPolicyCoversBothEnds(t *testing.T) {
	key, signer := testssh.NewKey(t)
	list := func(networks ...string) (all []netip.Prefix) {
		for _, network := range networks {
			all = append(all, netip.MustParsePrefix(network))
		}
		return all
	}
	for _, test := range []struct {
		name           string
		names          []string
		networks       []netip.Prefix
		sshHost, host  string
		reaches        bool
		explainsWithIn string
	}{
		{name: "no list", sshHost: "bastion", host: "db.internal", reaches: true},
		{name: "the SSH server itself", sshHost: "bastion", host: "localhost", reaches: true},
		{name: "both listed", names: []string{"bastion", "db.internal"}, sshHost: "bastion", host: "DB.internal.", reaches: true},
		{name: "SSH host not listed", names: []string{"db.internal"}, sshHost: "bastion", host: "db.internal", explainsWithIn: "bastion leads to 10.0.0.1"},
		{name: "database not listed", names: []string{"bastion"}, sshHost: "bastion", host: "db.internal", explainsWithIn: "add db.internal"},
		{name: "a network says nothing about a name", networks: list("0.0.0.0/0"), sshHost: "bastion", host: "db.internal", explainsWithIn: "add db.internal"},
		{name: "network for an address", networks: list("10.0.0.0/8"), sshHost: "bastion", host: "10.0.0.2", reaches: true},
		{name: "address outside", networks: list("10.0.0.0/24"), sshHost: "bastion", host: "10.0.1.2", explainsWithIn: "10.0.1.2 is not in the list"},
		{name: "metadata service", sshHost: "bastion", host: "169.254.169.254", explainsWithIn: "link-local"},
		{name: "metadata service as SSH host", sshHost: "169.254.169.254", host: "db.internal", explainsWithIn: "link-local"},
		{name: "as one number", sshHost: "bastion", host: "2852039166", explainsWithIn: "usual form"},
		{name: "as a hexadecimal number", sshHost: "bastion", host: "0xA9FEA9FE", explainsWithIn: "usual form"},
		{name: "with three numbers", sshHost: "bastion", host: "169.254.43518", explainsWithIn: "usual form"},
		{name: "listed as one number", names: []string{"bastion", "2852039166"}, sshHost: "bastion", host: "2852039166", explainsWithIn: "usual form"},
	} {
		r := &recorder{answers: [][]netip.Addr{addresses("10.0.0.1")}}
		d := r.attach(NewDialer(test.names, test.networks))
		destination := target(test.host)
		destination.Tunnel = Tunnel{Host: test.sshHost, Port: 22, Username: "tunnel", HostKey: testssh.PublicLine(signer.PublicKey()), Key: key}
		_, err := connect(t, d, destination)
		if reached := len(r.dialled) > 0; reached != test.reaches {
			t.Errorf("%s: dialled %v, %v", test.name, r.dialled, err)
		}
		if test.reaches {
			if category(err) != SSHUnreachable || r.dialled[0] != "10.0.0.1:22" {
				t.Errorf("%s: %v, %v", test.name, r.dialled, err)
			}
			continue
		}
		if known := new(Error); category(err) != NotAllowed || !errors.As(err, &known) || !strings.Contains(known.Detail(), test.explainsWithIn) {
			t.Errorf("%s: %v", test.name, err)
		}
	}
}

func TestReadingAHostKey(t *testing.T) {
	server := testssh.New(t)
	key, fingerprint, err := NewDialer(nil, nil).HostKey(t.Context(), "127.0.0.1", server.Port)
	if err != nil || key != testssh.PublicLine(server.HostKey.PublicKey()) || fingerprint != ssh.FingerprintSHA256(server.HostKey.PublicKey()) {
		t.Errorf("%q %q %v", key, fingerprint, err)
	}
	if _, _, err := NewDialer([]string{"db"}, nil).HostKey(t.Context(), "127.0.0.1", server.Port); category(err) != NotAllowed {
		t.Errorf("outside the list: %v", err)
	}
	if _, _, err := NewDialer(nil, nil).HostKey(t.Context(), "a b", 22); !errors.As(err, new(InvalidError)) {
		t.Errorf("no host: %v", err)
	}
}

func TestFormsOfAHostKey(t *testing.T) {
	_, signer := testssh.NewKey(t)
	line := testssh.PublicLine(signer.PublicKey())
	for _, text := range []string{line, line + " root@bastion", " bastion,10.0.0.1 " + line + "\n", "[bastion]:2222 " + line} {
		if _, canonical, err := ParseHostKey(text); err != nil || canonical != line {
			t.Errorf("%q: %q, %v", text, canonical, err)
		}
	}
	for _, text := range []string{"", "ssh-ed25519", "ssh-ed25519 AAAA", line + "\n" + line, "ssh-rsa " + strings.Fields(line)[1], ssh.FingerprintSHA256(signer.PublicKey())} {
		if _, _, err := ParseHostKey(text); !errors.As(err, new(InvalidError)) {
			t.Errorf("%q was accepted: %v", text, err)
		}
	}
}

func TestPassphraseIsRemovedFromAnSSHKey(t *testing.T) {
	key, signer := testssh.NewKey(t)
	raw, err := ssh.ParseRawPrivateKey(key.Reveal())
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKeyWithPassphrase(raw, "", []byte("open"))
	if err != nil {
		t.Fatal(err)
	}
	locked := config.NewSecret(pem.EncodeToMemory(block))
	plain, err := PlainSSHKey(locked, config.NewSecret([]byte("open")))
	if err != nil {
		t.Fatal(err)
	}
	if opened, err := ssh.ParsePrivateKey(plain.Reveal()); err != nil || testssh.PublicLine(opened.PublicKey()) != testssh.PublicLine(signer.PublicKey()) {
		t.Errorf("another key: %v", err)
	}
	for _, passphrase := range []string{"", "wrong"} {
		if _, err := PlainSSHKey(locked, config.NewSecret([]byte(passphrase))); !IsPassphraseError(err) {
			t.Errorf("passphrase %q: %v", passphrase, err)
		}
	}
	if same, err := PlainSSHKey(key, config.Secret{}); err != nil || string(same.Reveal()) != string(key.Reveal()) {
		t.Errorf("without a passphrase: %v", err)
	}
	if _, err := PlainSSHKey(config.NewSecret([]byte(testssh.PublicLine(signer.PublicKey()))), config.Secret{}); err == nil || IsPassphraseError(err) {
		t.Errorf("a public key: %v", err)
	}
}
