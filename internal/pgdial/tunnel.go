package pgdial

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/guard"
)

const (
	// tunnelAlive is how often an open tunnel is asked for a sign of life, and how long it has
	// for the answer.
	tunnelAlive = 15 * time.Second
	lingerTime  = 2 * time.Second
	sshVersion  = "SSH-2.0-Plotgres"
)

// Tunnel is an SSH server through which a database is reached. The zero value means none.
type Tunnel struct {
	Host     string // a name or an address
	Port     uint16
	Username string
	// HostKey is the public key of the server, as in a file known_hosts but without the names.
	HostKey string
	// Key is a private key without a passphrase, see PlainSSHKey.
	Key config.Secret
}

// Used reports whether there is a tunnel.
func (t Tunnel) Used() bool { return t.Host != "" }

// fingerprint has the key too, so nobody gets through a tunnel that another key opened.
func (t Tunnel) fingerprint() string {
	hash := sha256.New()
	_, _ = fmt.Fprintf(hash, "%q %d %q %q %q", t.Host, t.Port, t.Username, t.HostKey, t.Key.Reveal())
	return hex.EncodeToString(hash.Sum(nil))
}

func (t Tunnel) validate() error {
	address, err := netip.ParseAddr(t.Host)
	switch {
	case err == nil && address.Zone() != "":
		return InvalidError("the SSH host cannot have an IPv6 zone")
	case err != nil && (len(t.Host) > 253 || !hostName.MatchString(t.Host)):
		return InvalidError("the SSH host must be a host name or an IP address, without a port")
	case t.Port == 0:
		return InvalidError("the SSH port must be from 1 to 65535")
	case t.Username == "":
		return InvalidError("the SSH user is required")
	}
	_, err = t.clientConfig()
	return err
}

// clientConfig returns an InvalidError if a key cannot be used.
func (t Tunnel) clientConfig() (*ssh.ClientConfig, error) {
	hostKey, _, err := ParseHostKey(t.HostKey)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.ParsePrivateKey(t.Key.Reveal())
	if err != nil {
		return nil, InvalidError("the SSH key must be a private key without a passphrase, in the form of OpenSSH or PEM")
	}
	if several, ok := signer.(ssh.AlgorithmSigner); ok && signer.PublicKey().Type() == ssh.KeyAlgoRSA {
		// Otherwise it signs with SHA-1 for a server that does not say what it takes.
		if signer, err = ssh.NewSignerWithAlgorithms(several, []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}); err != nil {
			return nil, InvalidError("this SSH key cannot be used")
		}
	}
	return &ssh.ClientConfig{
		Config:        safeAlgorithms(),
		User:          t.Username,
		Auth:          []ssh.AuthMethod{ssh.PublicKeys(signer)},
		ClientVersion: sshVersion,
		// Otherwise the server could show another of its keys, which looks like an attack.
		HostKeyAlgorithms: hostKeyAlgorithms(hostKey),
		HostKeyCallback: func(_ string, _ net.Addr, shown ssh.PublicKey) error {
			if ssh.FixedHostKey(hostKey)("", nil, shown) != nil {
				return &Error{SSHHostKey, detail("the server has the key " + ssh.FingerprintSHA256(shown) + ", and " + ssh.FingerprintSHA256(hostKey) + " is stored")}
			}
			return nil
		},
	}, nil
}

// safeAlgorithms are those of the library without SHA-1.
func safeAlgorithms() ssh.Config {
	all := ssh.SupportedAlgorithms()
	hasSHA1 := func(name string) bool { return strings.Contains(name, "sha1") }
	return ssh.Config{
		KeyExchanges: slices.DeleteFunc(all.KeyExchanges, hasSHA1), Ciphers: all.Ciphers, MACs: slices.DeleteFunc(all.MACs, hasSHA1),
	}
}

func hostKeyAlgorithms(key ssh.PublicKey) []string {
	if key.Type() == ssh.KeyAlgoRSA {
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	}
	return []string{key.Type()}
}

// ParseHostKey reads the public key of an SSH server, with or without the names in front that
// known_hosts and ssh-keyscan have. canonical is the key alone.
func ParseHostKey(text string) (key ssh.PublicKey, canonical string, err error) {
	line := strings.TrimSpace(text)
	if strings.ContainsAny(line, "\r\n") {
		return nil, "", InvalidError("enter one key of the SSH server, in one line")
	}
	fields := strings.Fields(line)
	// The type of a key is in the key itself too, so the names can be skipped without a guess.
	for i := range min(len(fields)-1, 2) {
		parsed, _, _, _, parseErr := ssh.ParseAuthorizedKey([]byte(fields[i] + " " + fields[i+1]))
		if parseErr != nil || parsed.Type() != fields[i] {
			continue
		}
		if !slices.Contains(ssh.SupportedAlgorithms().HostKeys, hostKeyAlgorithms(parsed)[0]) || strings.Contains(parsed.Type(), "-cert-") {
			return nil, "", InvalidError("this kind of key of an SSH server is not supported. Use one that begins with ssh-ed25519, ecdsa-sha2 or ssh-rsa")
		}
		return parsed, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(parsed))), nil
	}
	return nil, "", InvalidError("the key of the SSH server must be a public key, such as: ssh-ed25519 AAAA…")
}

// HostKeyFingerprint returns what ssh-keygen -l prints for a key, or nothing for what is none.
func HostKeyFingerprint(text string) string {
	key, _, err := ParseHostKey(text)
	if err != nil {
		return ""
	}
	return ssh.FingerprintSHA256(key)
}

// PlainSSHKey removes the passphrase of a private key, because the key is stored encrypted, and
// a passphrase beside it would protect nothing. It returns an InvalidError for what is no key.
func PlainSSHKey(key, passphrase config.Secret) (config.Secret, error) {
	_, err := ssh.ParsePrivateKey(key.Reveal())
	if err == nil {
		return key, nil
	}
	if !errors.As(err, new(*ssh.PassphraseMissingError)) {
		return config.Secret{}, InvalidError("the SSH key must be a private key, in the form of OpenSSH or PEM. The file with .pub at the end is the public one")
	}
	if len(passphrase.Reveal()) == 0 {
		return config.Secret{}, errPassphraseMissing
	}
	private, err := ssh.ParseRawPrivateKeyWithPassphrase(key.Reveal(), passphrase.Reveal())
	if err != nil {
		return config.Secret{}, errPassphraseWrong
	}
	block, err := ssh.MarshalPrivateKey(private, "")
	if err != nil {
		return config.Secret{}, InvalidError("this kind of SSH key is not supported")
	}
	return config.NewSecret(pem.EncodeToMemory(block)), nil
}

const (
	errPassphraseMissing = InvalidError("the SSH key has a passphrase. Enter it too")
	errPassphraseWrong   = InvalidError("the passphrase of the SSH key is wrong")
)

// IsPassphraseError reports whether an error of PlainSSHKey is about the passphrase.
func IsPassphraseError(err error) bool {
	return errors.Is(err, errPassphraseMissing) || errors.Is(err, errPassphraseWrong)
}

// HostKey asks an SSH server for its public key. Whoever answers there can be anyone, so a
// person has to compare it before it is stored.
func (d *Dialer) HostKey(ctx context.Context, host string, port uint16) (key, fingerprint string, err error) {
	if err := (Target{Host: host, Port: port, Database: "x", Username: "x", TLSMode: TLSDisable}).Validate(); err != nil {
		return "", "", InvalidError("the SSH host must be a host name or an IP address, without a port")
	}
	ctx, cancel := context.WithTimeout(ctx, attemptTimeout)
	defer cancel()
	conn, err := d.Dial(ctx, host, port)
	if err != nil {
		return "", "", unreachableSSH(err)
	}
	defer closeWith(ctx, conn)()
	enough := errors.New("the key is known")
	var shown ssh.PublicKey
	_, _, _, err = ssh.NewClientConn(conn, net.JoinHostPort(host, strconv.Itoa(int(port))), &ssh.ClientConfig{
		Config:            safeAlgorithms(),
		User:              "plotgres",
		ClientVersion:     sshVersion,
		HostKeyAlgorithms: []string{ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			shown = key
			return enough // Before anything about a user is sent.
		},
	})
	if shown == nil {
		return "", "", unreachableSSH(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(shown))), ssh.FingerprintSHA256(shown), nil
}

// closeWith closes conn when ctx ends, also while something reads from it. The caller defers
// what it returns, which closes it too.
func closeWith(ctx context.Context, conn net.Conn) func() {
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	return func() {
		stop()
		_ = conn.Close()
	}
}

// unreachableSSH is for failures before the SSH server showed its key. A refused address keeps
// its category, because that is a rule of Plotgres.
func unreachableSSH(err error) error {
	if known := new(Error); errors.As(err, &known) && known.Category == NotAllowed {
		return known
	}
	return &Error{SSHUnreachable, err}
}

// tunnels has the open tunnels, by their fingerprint. One closes with the last connection
// through it, so whoever limits and closes connections does the same for tunnels.
type tunnels struct {
	mu   sync.Mutex
	open map[string]*tunnel
	// alive is tunnelAlive, except in tests.
	alive time.Duration
	guard *guard.Guard
}

func newTunnels() *tunnels { return &tunnels{open: map[string]*tunnel{}, alive: tunnelAlive} }

type tunnel struct {
	owner *tunnels
	key   string
	// users are the connections, and those who wait for one. Guarded by owner.mu.
	users int
	// cancel ends the attempt to connect.
	cancel context.CancelFunc
	// ready is closed when client or err is there.
	ready  chan struct{}
	client *ssh.Client
	heard  *heardConn
	err    error
}

// heardConn knows when something last arrived.
type heardConn struct {
	net.Conn
	last atomic.Int64 // of time.UnixNano
}

func (c *heardConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.last.Store(time.Now().UnixNano())
	}
	return n, err
}

func (c *heardConn) silence() time.Duration { return time.Since(time.Unix(0, c.last.Load())) }

// use returns the tunnel, and opens it if it is not there. The caller must call leave.
func (all *tunnels) use(d *Dialer, settings Tunnel) *tunnel {
	key := settings.fingerprint()
	all.mu.Lock()
	defer all.mu.Unlock()
	if found := all.open[key]; found != nil {
		found.users++
		return found
	}
	// Its own context: others can wait for the tunnel when whoever began it gives up.
	ctx, cancel := context.WithTimeout(context.Background(), attemptTimeout)
	opened := &tunnel{owner: all, key: key, users: 1, cancel: cancel, ready: make(chan struct{})}
	all.open[key] = opened
	go all.guard.Wrap(func() {
		defer cancel()
		client, heard, err := d.openTunnel(ctx, settings)
		all.mu.Lock()
		opened.client, opened.heard, opened.err = client, heard, err
		abandoned := opened.users == 0
		if err != nil {
			all.forget(opened)
		}
		all.mu.Unlock()
		close(opened.ready)
		if client == nil {
			return
		}
		if abandoned {
			_ = client.Close()
			return
		}
		go all.guard.Wrap(func() { opened.keepAlive(all.alive) })()
		_ = client.Wait()
		opened.broke()
	})()
	return opened
}

// forget needs the lock. Later connections then open another tunnel.
func (all *tunnels) forget(t *tunnel) {
	if all.open[t.key] == t {
		delete(all.open, t.key)
	}
}

// retire lets the sessions go on, but no new one use the tunnel.
func (t *tunnel) retire() {
	t.owner.mu.Lock()
	defer t.owner.mu.Unlock()
	t.owner.forget(t)
}

func (t *tunnel) broke() {
	t.owner.mu.Lock()
	t.owner.forget(t)
	t.owner.mu.Unlock()
	_ = t.client.Close()
}

func (t *tunnel) leave() {
	t.owner.mu.Lock()
	t.users--
	last := t.users == 0
	if last {
		t.owner.forget(t)
	}
	client := t.client
	t.owner.mu.Unlock()
	if last {
		t.cancel()
		if client != nil {
			_ = client.Close()
		}
	}
}

// keepAlive closes a tunnel whose server does not answer. The network can lose one without a
// word, and then every query would wait for its whole time limit. Whatever arrives is a sign of
// life: behind a large result on a slow line, the answer can be late although all is well.
func (t *tunnel) keepAlive(every time.Duration) {
	ended := make(chan struct{})
	go func() {
		_ = t.client.Wait()
		close(ended)
	}()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ended:
			return
		case <-ticker.C:
		}
		answered := make(chan struct{})
		go func() {
			// A refusal is an answer too.
			_, _, _ = t.client.SendRequest("keepalive@openssh.com", true, nil)
			close(answered)
		}()
		for waiting := true; waiting; {
			select {
			case <-answered:
				waiting = false
			case <-ended:
				return
			case <-time.After(every):
				if t.heard.silence() >= 2*every {
					t.broke()
					return
				}
			}
		}
	}
}

func (d *Dialer) openTunnel(ctx context.Context, settings Tunnel) (*ssh.Client, *heardConn, error) {
	cfg, err := settings.clientConfig()
	if err != nil {
		return nil, nil, err
	}
	dialled, err := d.Dial(ctx, settings.Host, settings.Port)
	if err != nil {
		return nil, nil, unreachableSSH(err)
	}
	conn := &heardConn{Conn: dialled}
	// The handshake knows no context.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	client, channels, requests, err := ssh.NewClientConn(conn, net.JoinHostPort(settings.Host, strconv.Itoa(int(settings.Port))), cfg)
	if !stop() && err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		known := new(Error)
		switch {
		case errors.As(err, &known):
			return nil, nil, known
		case strings.Contains(err.Error(), "unable to authenticate"):
			return nil, nil, &Error{SSHAuthentication, err}
		case strings.Contains(err.Error(), "no common public key signature algorithm"):
			return nil, nil, &Error{SSHAuthentication, errors.Join(detail("it does not say that it takes signatures of RSA keys with SHA-2, and Plotgres makes no others. Use an ed25519 key"), err)}
		case strings.Contains(err.Error(), "no common algorithm for host key"):
			// It has no key of this kind any more.
			return nil, nil, &Error{SSHHostKey, err}
		default:
			return nil, nil, &Error{SSHUnreachable, err}
		}
	}
	return ssh.NewClient(client, channels, requests), conn, nil
}

// dialThrough connects to the database through the tunnel of a target.
func (d *Dialer) dialThrough(ctx context.Context, target Target) (net.Conn, error) {
	if err := d.checkBehind(target.Host); err != nil {
		return nil, err
	}
	for second := false; ; second = true {
		through := d.tunnels.use(d, target.Tunnel)
		conn, err := through.dial(ctx, target)
		if err == nil {
			return conn, nil
		}
		through.leave()
		// It can have broken just before, without anybody knowing yet.
		if !errors.Is(err, errBroken) || second || ctx.Err() != nil {
			return nil, err
		}
	}
}

var errBroken = errors.New("the tunnel broke")

func (t *tunnel) dial(ctx context.Context, target Target) (net.Conn, error) {
	select {
	case <-t.ready:
	case <-ctx.Done():
		return nil, &Error{SSHUnreachable, ctx.Err()}
	}
	if t.err != nil {
		return nil, t.err
	}
	address := net.JoinHostPort(strings.TrimSuffix(target.Host, "."), strconv.Itoa(int(target.Port)))
	channel, err := t.client.DialContext(ctx, "tcp", address)
	if refused := new(ssh.OpenChannelError); errors.As(err, &refused) {
		if refused.Reason == ssh.ConnectionFailed {
			return nil, &Error{SSHTarget, err}
		}
		return nil, &Error{SSHForwarding, err}
	}
	if err != nil && ctx.Err() != nil {
		return nil, &Error{SSHTarget, err}
	}
	if err != nil {
		t.broke()
		return nil, &Error{SSHUnreachable, errors.Join(errBroken, err)}
	}
	return newChannelConn(channel, throughAddress(address), t.retire, t.leave, t.owner.guard), nil
}

// endsInNumber is for names that many systems read as an IPv4 address, such as 2852039166,
// 0xa9fea9fe or 169.254.43518. The SSH server would do that, after Plotgres took it for a name.
var endsInNumber = regexp.MustCompile(`(?i)(^|\.)([0-9]+|0x[0-9a-f]*)\.?$`)

// checkBehind is check for a host that the SSH server resolves. Of a name, nobody here knows
// the address, so only a list of names can allow or refuse it.
func (d *Dialer) checkBehind(host string) error {
	if address, err := netip.ParseAddr(host); err == nil {
		return d.check(host, address)
	}
	if endsInNumber.MatchString(host) {
		return &Error{Category: NotAllowed, err: &refusal{host: host, numeric: true}}
	}
	if len(d.names) == 0 && len(d.networks) == 0 || slices.Contains(d.names, normalizeHost(host)) {
		return nil
	}
	return &Error{Category: NotAllowed, err: &refusal{host: host, unresolved: true}}
}

// throughAddress is where a connection through a tunnel leads.
type throughAddress string

func (throughAddress) Network() string  { return "tcp" }
func (a throughAddress) String() string { return string(a) }

// channelConn gives a channel of SSH what net.Conn promises. Channels have no deadlines, on
// which the limits of queries depend, and a pipe has. Closing the channel at a deadline in its
// place would also end a session whose deadline is taken back in time.
type channelConn struct {
	net.Conn // our end of the pipe
	channel  net.Conn
	remote   throughAddress
	leave    func()
	// retire is for a server that does not let go of the channel. What waits for it ends only
	// with the tunnel, which must not go on for ever with ever more of that.
	retire func()
	copied chan struct{} // closed when nothing waits for the channel any more
}

func newChannelConn(channel net.Conn, remote throughAddress, retire, leave func(), g *guard.Guard) net.Conn {
	ours, theirs := net.Pipe()
	c := &channelConn{Conn: ours, channel: channel, remote: remote, leave: sync.OnceFunc(leave), retire: retire, copied: make(chan struct{})}
	var copying sync.WaitGroup
	forward := func(to io.Writer, from io.Reader) {
		_, _ = io.Copy(to, from)
		// Either end ends both: PostgreSQL never goes on in one direction.
		_ = channel.Close()
		_ = theirs.Close()
		c.leave()
	}
	copying.Go(g.Wrap(func() { forward(theirs, channel) }))
	copying.Go(g.Wrap(func() { forward(channel, theirs) }))
	go func() {
		copying.Wait()
		close(c.copied)
	}()
	return c
}

// Close lets what was written still leave. A server that takes nothing more cannot keep the
// tunnel open by that.
func (c *channelConn) Close() error {
	time.AfterFunc(lingerTime, func() {
		select {
		case <-c.copied:
		default:
			c.retire()
			// Whoever copies still waits, and has not closed it. The answer of the server ends the
			// wait, and the server lets go of the database. In the background, as sending can wait too.
			go func() { _ = c.channel.Close() }()
		}
		c.leave()
	})
	return c.Conn.Close()
}

// RemoteAddr is needed to cancel, for which pgconn dials it again.
func (c *channelConn) RemoteAddr() net.Addr { return c.remote }
