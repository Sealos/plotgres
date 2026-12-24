//go:build integration

package pgdial

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/url"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/config"
)

// Gives the test server a certificate, so that TLS is also tested against
// PostgreSQL. Other tests are not disturbed, because they do not ask for TLS.
func TestTLSWithPostgreSQL(t *testing.T) {
	parsed, err := url.Parse(os.Getenv("PLOTGRES_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.Connect(t.Context(), parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(t.Context()) }()
	port, err := strconv.ParseUint(parsed.Port(), 10, 16)
	if err != nil {
		t.Fatal(err)
	}
	password, _ := parsed.User.Password()
	destination := Target{
		Host: parsed.Hostname(), Port: uint16(port), Database: parsed.Path[1:], Username: parsed.User.Username(),
		Password: config.NewSecret([]byte(password)), TLSMode: TLSVerifyFull,
	}

	trusted := newAuthority(t)
	destination.CACertificate = trusted.pem
	exec := func(sql string, arguments ...any) {
		t.Helper()
		if _, err := admin.Exec(t.Context(), sql, arguments...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	install := func(host string) {
		t.Helper()
		certificate := trusted.issue(t, host)
		key, err := x509.MarshalPKCS8PrivateKey(certificate.PrivateKey)
		if err != nil {
			t.Fatal(err)
		}
		content := encodeCertificate(certificate.Leaf) + string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))
		exec("CREATE TEMP TABLE IF NOT EXISTS lines (n serial, line text)")
		exec("TRUNCATE lines")
		exec("INSERT INTO lines (line) SELECT unnest(string_to_array($1, E'\\n'))", content)
		exec("COPY (SELECT line FROM lines ORDER BY n) TO PROGRAM 'umask 077; cat > plotgres-test.pem'")
		exec("ALTER SYSTEM SET ssl_cert_file = 'plotgres-test.pem'")
		exec("ALTER SYSTEM SET ssl_key_file = 'plotgres-test.pem'")
		exec("TRUNCATE lines")
		exec("INSERT INTO lines (line) SELECT unnest(string_to_array($1, E'\\n'))", trusted.pem)
		exec("COPY (SELECT line FROM lines ORDER BY n) TO PROGRAM 'cat > plotgres-test-ca.pem'")
		exec("ALTER SYSTEM SET ssl_ca_file = 'plotgres-test-ca.pem'")
		exec("ALTER SYSTEM SET ssl = on")
		exec("SELECT pg_reload_conf()")
	}

	if _, err := connect(t, NewDialer(nil, nil), destination); category(err) != TLS {
		t.Fatalf("server without TLS: %v (%v)", err, errors.Unwrap(err))
	}
	defer func() {
		for _, setting := range []string{"ssl", "ssl_cert_file", "ssl_key_file", "ssl_ca_file"} {
			exec("ALTER SYSTEM RESET " + setting)
		}
		exec("SELECT pg_reload_conf()")
		exec("COPY (SELECT 1) TO PROGRAM 'cat > /dev/null; rm plotgres-test.pem plotgres-test-ca.pem'")
	}()
	// The server reads its settings again some time after it was told to.
	eventually := func(want Category) {
		t.Helper()
		var err error
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			var conn *pgconn.PgConn
			if conn, err = connect(t, NewDialer(nil, nil), destination); category(err) == want {
				return
			}
			if conn != nil { // The server accepts only so many.
				_ = conn.Close(t.Context())
			}
		}
		t.Errorf("error = %v (%v), want category %q", err, errors.Unwrap(err), want)
	}
	install(destination.Host)
	eventually("")

	conn, err := connect(t, NewDialer(nil, nil), destination)
	if err != nil {
		t.Fatal(err)
	}
	result := conn.ExecParams(t.Context(), "SELECT ssl FROM pg_stat_ssl WHERE pid = pg_backend_pid()", nil, nil, nil, nil).Read()
	if result.Err != nil || string(result.Rows[0][0]) != "t" {
		t.Errorf("the session is not encrypted: %v", result.Err)
	}
	sleep := make(chan error, 1)
	go func() { sleep <- conn.ExecParams(t.Context(), "SELECT pg_sleep(60)", nil, nil, nil, nil).Read().Err }()
	// A request that arrives before the query runs has no effect.
	const sleeping = "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE pid = $1 AND wait_event = 'PgSleep')"
	for asleep, deadline := false, time.Now().Add(30*time.Second); !asleep; time.Sleep(10 * time.Millisecond) {
		if err := admin.QueryRow(t.Context(), sleeping, conn.PID()).Scan(&asleep); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatal("the query did not start")
		}
	}
	if err := conn.CancelRequest(t.Context()); err != nil {
		t.Errorf("cancel over TLS: %v", err)
	}
	if err := <-sleep; err == nil {
		t.Error("the query was not cancelled")
	}

	// PostgreSQL checks a client certificate whenever there is one.
	known := destination
	known.ClientCertificate, known.ClientKey = trusted.client(t, -time.Hour, time.Hour)
	if conn, err = connect(t, NewDialer(nil, nil), known); err != nil {
		t.Fatalf("with a client certificate: %v (%v)", err, errors.Unwrap(err))
	}
	result = conn.ExecParams(t.Context(), "SELECT client_dn FROM pg_stat_ssl WHERE pid = pg_backend_pid()", nil, nil, nil, nil).Read()
	if result.Err != nil || string(result.Rows[0][0]) != "/CN=reader" {
		t.Errorf("PostgreSQL does not know the client certificate: %v %q", result.Err, result.Rows)
	}
	known.ClientCertificate, known.ClientKey = newAuthority(t).client(t, -time.Hour, time.Hour)
	if _, err := connect(t, NewDialer(nil, nil), known); category(err) != ClientCertificateRefused {
		t.Errorf("client certificate of another authority: %v (%v)", err, errors.Unwrap(err))
	}

	install("other.example.com")
	eventually(TLS)
	destination.TLSMode = TLSVerifyCA
	eventually("")
}
