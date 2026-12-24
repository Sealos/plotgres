// Package pgdial opens connections to the PostgreSQL servers that administrators
// enter. It decides which addresses may be contacted and how TLS is verified.
package pgdial

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	attemptTimeout  = 10 * time.Second
	applicationName = "plotgres"
	// maxMessageSize keeps a hostile server from filling the memory. Whoever runs
	// queries sets their own limit.
	maxMessageSize = 1 << 20
)

// Dialer applies the outbound policy.
type Dialer struct {
	names    []string
	networks []netip.Prefix
	// onlyPublic refuses everything that is not an address of the internet.
	onlyPublic bool
	lookup     func(ctx context.Context, host string) ([]netip.Addr, error)
	dial       func(ctx context.Context, network, address string) (net.Conn, error)
	tunnels    *tunnels
}

// NewDialer restricts destinations to exact host names and to networks. Without
// either, it allows every address except those that are always refused and those
// in 0.0.0.0/8, which have to be listed.
func NewDialer(names []string, networks []netip.Prefix) *Dialer {
	d := &Dialer{
		tunnels:  newTunnels(),
		networks: networks,
		lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
		dial: (&net.Dialer{KeepAliveConfig: net.KeepAliveConfig{
			// Finds a server that vanished before the next user waits for it.
			Enable: true, Idle: 15 * time.Second, Interval: 5 * time.Second, Count: 3,
		}}).DialContext,
	}
	for _, name := range names {
		d.names = append(d.names, normalizeHost(name))
	}
	return d
}

// NewPublicDialer reaches only what is on the internet, whatever a name leads to. It is for hosts that nobody who
// runs the server has named.
func NewPublicDialer() *Dialer {
	d := NewDialer(nil, nil)
	d.onlyPublic = true
	return d
}

func normalizeHost(host string) string { return strings.ToLower(strings.TrimSuffix(host, ".")) }

// check returns an error unless address may be contacted for host.
func (d *Dialer) check(host string, address netip.Addr) error {
	if kind := alwaysRefused(address); kind != "" {
		return &Error{Category: NotAllowed, err: &refusal{host: host, address: address, always: kind}}
	}
	if d.onlyPublic && !isPublic(address) {
		return &Error{Category: NotAllowed, err: &refusal{host: host, address: address, always: notPublic}}
	}
	address = address.WithZone("").Unmap()
	reserved := thisNetwork.Contains(address)
	unrestricted := len(d.names) == 0 && len(d.networks) == 0
	if unrestricted && !reserved || slices.Contains(d.names, normalizeHost(host)) {
		return nil
	}
	if slices.ContainsFunc(d.networks, func(n netip.Prefix) bool {
		// Whoever lists 0.0.0.0/0 means every ordinary address, not these.
		return n.Contains(address) && (!reserved || n.Bits() >= thisNetwork.Bits())
	}) {
		return nil
	}
	return &Error{Category: NotAllowed, err: &refusal{host: host, address: address, reserved: reserved, listed: !unrestricted}}
}

// resolve returns the addresses of host. One bad address refuses them all,
// because no sound name points to such an address.
func (d *Dialer) resolve(ctx context.Context, host string) ([]string, error) {
	addresses := make([]netip.Addr, 1)
	var err error
	if addresses[0], err = netip.ParseAddr(host); err != nil {
		if addresses, err = d.lookup(ctx, host); err != nil {
			return nil, &Error{Category: NameResolution, err: err}
		}
	}
	checked := make([]string, len(addresses))
	for i, address := range addresses {
		if err := d.check(host, address); err != nil {
			return nil, err
		}
		checked[i] = address.Unmap().String()
	}
	if len(checked) == 0 {
		return nil, &Error{Category: NameResolution, err: errors.New("the name has no address")}
	}
	return checked, nil
}

// Dial connects to something other than PostgreSQL under the same policy. The error is
// an Error if it has a category.
func (d *Dialer) Dial(ctx context.Context, host string, port uint16) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, attemptTimeout)
	defer cancel()
	addresses, err := d.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	var failures []error
	for i, address := range addresses {
		conn, err := func() (net.Conn, error) {
			// One that does not answer leaves the others their share of the time.
			deadline, _ := ctx.Deadline()
			attempt, cancel := context.WithTimeout(ctx, time.Until(deadline)/time.Duration(len(addresses)-i))
			defer cancel()
			return d.dial(attempt, "tcp", net.JoinHostPort(address, strconv.Itoa(int(port))))
		}()
		if err == nil {
			return conn, nil
		}
		failures = append(failures, err)
	}
	return nil, Categorize(errors.Join(failures...))
}

// Allowing returns a Dialer that can also reach these names. If there is no list of
// allowed destinations, it is d itself.
func (d *Dialer) Allowing(names ...string) *Dialer {
	if len(d.names) == 0 && len(d.networks) == 0 {
		return d
	}
	wider := *d
	wider.names = slices.Clone(d.names)
	for _, name := range names {
		wider.names = append(wider.names, normalizeHost(name))
	}
	return &wider
}

// Config returns the settings for pgconn. pgconn also uses them to send cancel
// requests, which therefore follow the same policy and TLS verification.
func (d *Dialer) Config(target Target) (*pgconn.Config, error) {
	if err := target.Validate(); err != nil {
		return nil, err
	}
	tlsConfig, err := target.tlsConfig()
	if err != nil {
		return nil, err
	}
	if err := target.checkClientCertificate(time.Now()); err != nil {
		return nil, err
	}

	// pgconn accepts only a configuration that its parser made, and the parser
	// reads PG* variables and files in the home directory. Naming every setting
	// keeps it from failing on them. Afterwards every field is replaced.
	parsed, err := pgconn.ParseConfig("host=localhost port=5432 user=x password=x database=x sslmode=disable " +
		"sslcert='' sslkey='' sslrootcert='' sslcertmode=disable sslnegotiation=postgres connect_timeout=1 " +
		"target_session_attrs=any min_protocol_version=3.0 max_protocol_version=3.0 channel_binding=prefer require_auth=''")
	if err != nil {
		return nil, InvalidError("the environment of the server has PostgreSQL client settings that cannot be read, such as PGSERVICE; remove them")
	}
	parsed.Host = target.Host
	parsed.Port = target.Port
	parsed.Database = target.Database
	parsed.User = target.Username
	parsed.Password = string(target.Password.Reveal())
	parsed.TLSConfig = tlsConfig
	if target.ClientCertificate != "" {
		parsed.SSLCertMode = "allow" // The parser was told that there is none.
	}
	parsed.Fallbacks = nil
	parsed.ConnectTimeout = attemptTimeout
	parsed.MaxProtocolMessageBodyLen = maxMessageSize
	parsed.RequireAuth = target.TLSMode.authentication()
	parsed.KerberosSrvName = ""
	parsed.KerberosSpn = ""
	parsed.ValidateConnect = nil
	// Only settings that connection poolers such as PgBouncer accept at startup.
	parsed.RuntimeParams = map[string]string{"application_name": applicationName, "client_encoding": "UTF8"}

	parsed.LookupFunc = d.resolve
	parsed.DialFunc = func(ctx context.Context, network, address string) (net.Conn, error) {
		// The address comes from resolve, or from an open connection when
		// cancelling. Checking again means that no other path can lead here.
		checked, err := netip.ParseAddrPort(address)
		if err != nil {
			return nil, &Error{Category: NotAllowed, err: errors.New("only checked addresses can be dialled")}
		}
		if err := d.check(target.Host, checked.Addr()); err != nil {
			return nil, err
		}
		return d.dial(ctx, network, address)
	}
	if target.Tunnel.Used() {
		// The SSH server resolves the name.
		parsed.LookupFunc = func(_ context.Context, host string) ([]string, error) { return []string{host}, nil }
		parsed.DialFunc = func(ctx context.Context, _, _ string) (net.Conn, error) { return d.dialThrough(ctx, target) }
	}
	parsed.AfterNetConnect = handshake
	parsed.OnPgError = func(_ *pgconn.PgConn, err *pgconn.PgError) bool { return !Fatal(err) }
	return parsed, nil
}

// Fatal reports whether the server ends the session after this error. pgconn's
// own test uses the severity in the language of the server.
func Fatal(err *pgconn.PgError) bool {
	return err.SeverityUnlocalized == "FATAL" || err.SeverityUnlocalized == "PANIC"
}
