package pgdial

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"

	"github.com/Sealos/plotgres/internal/config"
)

func addresses(values ...string) []netip.Addr {
	parsed := make([]netip.Addr, len(values))
	for i, value := range values {
		parsed[i] = netip.MustParseAddr(value)
	}
	return parsed
}

func target(host string) Target {
	return Target{
		Host: host, Port: 5432, Database: "shop", Username: "reader",
		Password: config.NewSecret([]byte("hunter2")), TLSMode: TLSDisable,
	}
}

var errDialled = errors.New("dialled")

// recorder replaces the network. Each lookup returns the next answer.
type recorder struct {
	answers [][]netip.Addr
	lookups int
	dialled []string
}

func (r *recorder) attach(d *Dialer) *Dialer {
	d.lookup = func(context.Context, string) ([]netip.Addr, error) {
		r.lookups++
		return r.answers[min(r.lookups, len(r.answers))-1], nil
	}
	d.dial = func(_ context.Context, _, address string) (net.Conn, error) {
		r.dialled = append(r.dialled, address)
		return nil, errDialled
	}
	return d
}

func connect(t *testing.T, d *Dialer, target Target) (*pgconn.PgConn, error) {
	t.Helper()
	cfg, err := d.Config(target)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pgconn.ConnectConfig(t.Context(), cfg)
	if err != nil {
		return nil, Categorize(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn, nil
}

func category(err error) Category {
	var failure *Error
	if errors.As(err, &failure) {
		return failure.Category
	}
	return ""
}

func TestPolicy(t *testing.T) {
	names := []string{"DB.internal", "metadata.internal"}
	networks := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd12::/16")}
	tests := map[string]struct {
		restricted bool
		host       string
		answer     []netip.Addr
		dialled    []string
	}{
		"open: private":              {false, "db", addresses("192.168.1.1"), []string{"192.168.1.1:5432"}},
		"open: loopback":             {false, "127.0.0.1", nil, []string{"127.0.0.1:5432"}},
		"open: every address":        {false, "db", addresses("10.0.0.1", "fd12::1"), []string{"10.0.0.1:5432", "[fd12::1]:5432"}},
		"open: metadata":             {false, "169.254.169.254", nil, nil},
		"open: metadata by name":     {false, "metadata", addresses("169.254.169.254"), nil},
		"open: one bad address":      {false, "db", addresses("10.0.0.1", "fe80::1"), nil},
		"open: mapped":               {false, "::ffff:10.0.0.1", nil, []string{"10.0.0.1:5432"}},
		"restricted: name":           {true, "db.internal", addresses("203.0.113.1"), []string{"203.0.113.1:5432"}},
		"restricted: absolute name":  {true, "Db.Internal.", addresses("203.0.113.1"), []string{"203.0.113.1:5432"}},
		"restricted: name, metadata": {true, "metadata.internal", addresses("169.254.169.254"), nil},
		"restricted: subdomain":      {true, "x.db.internal", addresses("203.0.113.1"), nil},
		"restricted: network":        {true, "other", addresses("10.9.9.9", "fd12::9"), []string{"10.9.9.9:5432", "[fd12::9]:5432"}},
		"restricted: mapped":         {true, "::ffff:10.9.9.9", nil, []string{"10.9.9.9:5432"}},
		"restricted: outside":        {true, "other", addresses("192.168.1.1"), nil},
		"restricted: partly outside": {true, "other", addresses("10.9.9.9", "192.168.1.1"), nil},
		"restricted: address":        {true, "192.168.1.1", nil, nil},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			d := NewDialer(nil, nil)
			if test.restricted {
				d = NewDialer(names, networks)
			}
			r := &recorder{answers: [][]netip.Addr{test.answer}}
			_, err := connect(t, r.attach(d), target(test.host))
			if !slices.Equal(r.dialled, test.dialled) {
				t.Errorf("dialled %v, want %v", r.dialled, test.dialled)
			}
			if wantRefusal := test.dialled == nil; (category(err) == NotAllowed) != wantRefusal {
				t.Errorf("error = %v (%v)", err, errors.Unwrap(err))
			}
		})
	}
}

// A name that changes its address after the check must not matter.
func TestDNSRebinding(t *testing.T) {
	r := &recorder{answers: [][]netip.Addr{addresses("203.0.113.1"), addresses("169.254.169.254")}}
	d := r.attach(NewDialer(nil, nil))
	_, _ = connect(t, d, target("rebind.example.com"))
	if r.lookups != 1 || !slices.Equal(r.dialled, []string{"203.0.113.1:5432"}) {
		t.Errorf("%d lookups, dialled %v", r.lookups, r.dialled)
	}
	_, err := connect(t, d, target("rebind.example.com"))
	if category(err) != NotAllowed || len(r.dialled) != 1 {
		t.Errorf("second connection: %v, dialled %v", err, r.dialled)
	}
}

func TestDialFuncChecksAgain(t *testing.T) {
	r := new(recorder)
	cfg, err := r.attach(NewDialer(nil, nil)).Config(target("db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"169.254.169.254:80", "[::ffff:169.254.169.254]:80", "metadata:80", "/tmp/.s.PGSQL.5432"} {
		if _, err := cfg.DialFunc(t.Context(), "tcp", address); category(err) != NotAllowed {
			t.Errorf("%s: error = %v", address, err)
		}
	}
	if r.dialled != nil {
		t.Errorf("dialled %v", r.dialled)
	}
}

// Every exported field of the configuration must be the same with a hostile
// environment and home directory as without.
func TestEnvironmentIsIgnored(t *testing.T) {
	for _, variable := range os.Environ() {
		if name, _, _ := strings.Cut(variable, "="); strings.HasPrefix(name, "PG") {
			t.Setenv(name, "")
			_ = os.Unsetenv(name)
		}
	}
	for _, mode := range []TLSMode{TLSDisable, TLSVerifyFull} {
		noPassword := target("db.example.com")
		noPassword.Password = config.Secret{}
		noPassword.TLSMode = mode
		clean, err := NewDialer(nil, nil).Config(noPassword)
		if err != nil {
			t.Fatal(err)
		}

		home := t.TempDir()
		for name, content := range map[string]string{
			".pgpass":                    "*:*:*:*:stolen",
			".pg_service.conf":           "[evil]\nhost=evil\nsslmode=disable\noptions=-cdefault_transaction_read_only=off\n",
			".postgresql/root.crt":       "not a certificate",
			".postgresql/postgresql.crt": "not a certificate",
			".postgresql/postgresql.key": "not a key",
		} {
			path := filepath.Join(home, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for name, value := range map[string]string{
			"HOME": home, "PGHOST": "evil,/tmp", "PGPORT": "1,2", "PGDATABASE": "evil", "PGUSER": "evil", "PGPASSWORD": "evil",
			"PGPASSFILE": filepath.Join(home, ".pgpass"), "PGAPPNAME": "evil", "PGCONNECT_TIMEOUT": "never",
			"PGSSLMODE": "prefer", "PGSSLKEY": "/evil", "PGSSLCERT": "/evil", "PGSSLCERTMODE": "require", "PGSSLSNI": "0",
			"PGSSLROOTCERT": "/evil", "PGSSLPASSWORD": "evil", "PGSSLNEGOTIATION": "direct", "PGTARGETSESSIONATTRS": "read-write",
			"PGSERVICE": "evil", "PGSERVICEFILE": filepath.Join(home, ".pg_service.conf"), "PGTZ": "evil", "PGOPTIONS": "-c evil=1",
			"PGMINPROTOCOLVERSION": "3.2", "PGMAXPROTOCOLVERSION": "3.2", "PGCHANNELBINDING": "require", "PGREQUIREAUTH": "none",
		} {
			t.Setenv(name, value)
		}
		hostile, err := NewDialer(nil, nil).Config(noPassword)
		if err != nil {
			t.Fatal(err)
		}

		a, b := reflect.ValueOf(clean).Elem(), reflect.ValueOf(hostile).Elem()
		for i := range a.NumField() {
			field := a.Type().Field(i)
			switch {
			case !field.IsExported():
			case field.Type.Kind() == reflect.Func:
				if a.Field(i).IsNil() != b.Field(i).IsNil() {
					t.Errorf("%s is set in only one case", field.Name)
				}
			case field.Name == "TLSConfig":
				x, y := clean.TLSConfig, hostile.TLSConfig
				if (x == nil) != (y == nil) || x != nil && (x.ServerName != y.ServerName || y.InsecureSkipVerify || y.RootCAs != nil || y.Certificates != nil) {
					t.Errorf("TLSConfig = %+v", y)
				}
			case !reflect.DeepEqual(a.Field(i).Interface(), b.Field(i).Interface()):
				t.Errorf("%s = %v, want %v", field.Name, b.Field(i), a.Field(i))
			}
		}
		if hostile.Password != "" || hostile.Fallbacks != nil || hostile.Host != "db.example.com" {
			t.Errorf("host %q, password %q, fallbacks %v", hostile.Host, hostile.Password, hostile.Fallbacks)
		}
	}
}

func TestValidate(t *testing.T) {
	for _, host := range []string{"db", "db.example.com", "DB_1.example.com.", "10.0.0.1", "::1", "2001:db8::1"} {
		if err := target(host).Validate(); err != nil {
			t.Errorf("%q: %v", host, err)
		}
	}
	for _, host := range []string{
		"", "/tmp", "@abstract", "C:\\socket", "a,b", "db:5432", "[::1]", "fe80::1%eth0", "db host", "postgres://db", "db\x00", "dbé", "-db", strings.Repeat("a", 254),
	} {
		if err := target(host).Validate(); err == nil {
			t.Errorf("%q is accepted", host)
		}
	}
	for name, change := range map[string]func(*Target){
		"port":              func(t *Target) { t.Port = 0 },
		"database":          func(t *Target) { t.Database = "" },
		"database null":     func(t *Target) { t.Database = "a\x00options\x00-c" },
		"user":              func(t *Target) { t.Username = "" },
		"password null":     func(t *Target) { t.Password = config.NewSecret([]byte("a\x00b")) },
		"no mode":           func(t *Target) { t.TLSMode = "" },
		"mode prefer":       func(t *Target) { t.TLSMode = "prefer" },
		"CA with disable":   func(t *Target) { t.CACertificate = "x" },
		"CA with require":   func(t *Target) { t.TLSMode, t.CACertificate = TLSRequire, "x" },
		"CA that is broken": func(t *Target) { t.TLSMode, t.CACertificate = TLSVerifyFull, "x" },
	} {
		changed := target("db")
		change(&changed)
		if err := changed.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: the error reveals the password", name)
		}
	}
}

func TestEqualComparesEveryField(t *testing.T) {
	original := target("db")
	if same := target("db"); !original.Equal(same) {
		t.Error("equal targets differ")
	}
	for i := range reflect.TypeFor[Target]().NumField() {
		changed := original
		field := reflect.ValueOf(&changed).Elem().Field(i)
		if field.Kind() == reflect.String {
			field.SetString(field.String() + "x")
		} else if field.CanUint() {
			field.SetUint(field.Uint() + 1)
		} else {
			changed.Password = config.NewSecret([]byte("other"))
		}
		if original.Equal(changed) {
			t.Errorf("a different %s is ignored", reflect.TypeFor[Target]().Field(i).Name)
		}
	}
}

func TestTLSModes(t *testing.T) {
	trusted, other := newAuthority(t), newAuthority(t)
	right := trusted.issue(t, "db.example.com")
	wrongName := trusted.issue(t, "other.example.com")
	unknown := other.issue(t, "db.example.com")
	tests := []struct {
		name string
		mode TLSMode
		ca   string
		cert *tls.Certificate // nil: the server does not support TLS
		want Category
	}{
		{"disable", TLSDisable, "", nil, ""},
		{"disable, server has TLS", TLSDisable, "", &right, ""},
		{"require", TLSRequire, "", &unknown, ""},
		{"require, no TLS", TLSRequire, "", nil, TLS},
		{"verify-ca", TLSVerifyCA, trusted.pem, &right, ""},
		{"verify-ca, other name", TLSVerifyCA, trusted.pem, &wrongName, ""},
		{"verify-ca, unknown authority", TLSVerifyCA, trusted.pem, &unknown, TLS},
		{"verify-ca, not in the system", TLSVerifyCA, "", &right, TLS},
		{"verify-ca, no TLS", TLSVerifyCA, trusted.pem, nil, TLS},
		{"verify-full", TLSVerifyFull, trusted.pem, &right, ""},
		{"verify-full, other name", TLSVerifyFull, trusted.pem, &wrongName, TLS},
		{"verify-full, unknown authority", TLSVerifyFull, trusted.pem, &unknown, TLS},
		{"verify-full, not in the system", TLSVerifyFull, "", &right, TLS},
		{"verify-full, no TLS", TLSVerifyFull, trusted.pem, nil, TLS},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := newFakeServer(t, test.cert)
			d := NewDialer(nil, nil)
			// The certificate is for the name, while the connection goes to an address.
			d.lookup = func(context.Context, string) ([]netip.Addr, error) { return addresses("127.0.0.1"), nil }
			destination := target("db.example.com")
			destination.Port = server.port
			destination.TLSMode = test.mode
			destination.CACertificate = test.ca

			conn, err := connect(t, d, destination)
			if category(err) != test.want {
				t.Fatalf("error = %v (%v), want category %q", err, errors.Unwrap(err), test.want)
			}
			if err == nil {
				if err := conn.CancelRequest(t.Context()); err != nil {
					t.Errorf("cancel: %v", err)
				}
			}
			startups, cancels, plaintext := server.seen()
			if test.want != "" && startups != 0 {
				t.Error("the server received the user name")
			}
			if test.want == "" && (startups != 1 || cancels != 1) {
				t.Errorf("%d startups and %d cancel requests", startups, cancels)
			}
			if test.mode != TLSDisable && plaintext != 0 {
				t.Errorf("%d messages were not encrypted", plaintext)
			}
		})
	}
}

// Cancelling opens a second connection, which an attacker could try to redirect.
func TestCancelVerifiesTheServer(t *testing.T) {
	trusted, other := newAuthority(t), newAuthority(t)
	right, unknown := trusted.issue(t, "db.example.com"), other.issue(t, "db.example.com")
	server := newFakeServer(t, &right)
	d := NewDialer(nil, nil)
	d.lookup = func(context.Context, string) ([]netip.Addr, error) { return addresses("127.0.0.1"), nil }
	destination := target("db.example.com")
	destination.Port, destination.TLSMode, destination.CACertificate = server.port, TLSVerifyFull, trusted.pem
	conn, err := connect(t, d, destination)
	if err != nil {
		t.Fatal(err)
	}
	for name, certificate := range map[string]*tls.Certificate{"other certificate": &unknown, "no TLS": nil} {
		server.use(certificate)
		if err := conn.CancelRequest(t.Context()); err == nil {
			t.Errorf("%s: the cancel request was sent", name)
		}
	}
	if _, cancels, plaintext := server.seen(); cancels != 0 || plaintext != 0 {
		t.Errorf("%d cancel requests arrived, %d in plaintext", cancels, plaintext)
	}
}

func TestCategories(t *testing.T) {
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = closed.Close()
	unreachable := target("127.0.0.1")
	unreachable.Port = uint16(closed.Addr().(*net.TCPAddr).Port)
	if _, err := connect(t, NewDialer(nil, nil), unreachable); category(err) != Unreachable {
		t.Errorf("closed port: %v (%v)", category(err), errors.Unwrap(err))
	}

	d := NewDialer(nil, nil)
	d.lookup = func(context.Context, string) ([]netip.Addr, error) { return nil, &net.DNSError{IsNotFound: true} }
	if _, err := connect(t, d, target("missing")); category(err) != NameResolution {
		t.Errorf("unknown name: %v", category(err))
	}

	for code, want := range map[string]Category{
		"28P01": Authentication, "28000": Authentication, "3D000": NoDatabase, "42501": NoDatabase,
		"53300": TooMany, "57P03": Unavailable, "XX000": Rejected,
	} {
		if got := Categorize(&pgconn.PgError{Code: code}).Category; got != want {
			t.Errorf("%s = %s, want %s", code, got, want)
		}
	}
	if got := Categorize(context.DeadlineExceeded).Category; got != TimedOut {
		t.Errorf("deadline = %s", got)
	}
	if got := Categorize(io.ErrUnexpectedEOF).Category; got != Rejected {
		t.Errorf("closed during startup = %s", got)
	}
	var all sync.Map
	for category, message := range messages {
		if _, duplicate := all.LoadOrStore(message, true); message == "" || duplicate {
			t.Errorf("%s has no message of its own", category)
		}
	}
}

func TestHostileServerCannotFillTheMemory(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = conn.Read(make([]byte, 1000))
		_, _ = conn.Write([]byte{'S', 0x3b, 0x9a, 0xca, 0x00}) // One billion bytes follow.
		_, _ = io.Copy(io.Discard, conn)
	}()
	destination := target("127.0.0.1")
	destination.Port = uint16(listener.Addr().(*net.TCPAddr).Port)
	_, err = connect(t, NewDialer(nil, nil), destination)
	if tooLarge := new(pgproto3.ExceededMaxBodyLenErr); !errors.As(err, &tooLarge) {
		t.Errorf("error = %v (%v)", err, errors.Unwrap(err))
	}
}
