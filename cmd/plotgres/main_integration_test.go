//go:build integration

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/testdb"
)

// migrationLock is the key in internal/store/migrate.go, which never changes.
const migrationLock int64 = 0x706c6f7467726573

func environment(t *testing.T, databaseURL string) func(string) string {
	t.Helper()
	// The configuration does not accept port 0, so find a free one.
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()

	values := map[string]string{
		"DATABASE_URL":            databaseURL,
		"PLOTGRES_ENCRYPTION_KEY": base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"PLOTGRES_LISTEN_ADDRESS": listener.Addr().String(),
	}
	return func(name string) string { return values[name] }
}

// Starting the whole program also proves that every registered route declares an
// access policy, because the server refuses to start otherwise.
func TestServerLifecycle(t *testing.T) {
	databaseURL := testdb.New(t)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()

	status, stopped := start(ctx, t, databaseURL)
	awaitReady(t, status)

	testdb.Drop(t, databaseURL)
	if got := status("/readyz"); got != http.StatusServiceUnavailable {
		t.Errorf("/readyz = %d without the database", got)
	}
	if got := status("/healthz"); got != http.StatusOK {
		t.Errorf("/healthz = %d without the database", got)
	}

	stop()
	if err := <-stopped; err != nil {
		t.Errorf("shutdown: %v", err)
	}
}

// start runs the server until ctx ends, and returns once it listens.
func start(ctx context.Context, t *testing.T, databaseURL string) (status func(path string) int, stopped <-chan error) {
	t.Helper()
	return startLogging(ctx, t, databaseURL, io.Discard)
}

// startLogging also copies the log to sink.
func startLogging(ctx context.Context, t *testing.T, databaseURL string, sink io.Writer) (status func(path string) int, stopped <-chan error) {
	t.Helper()
	logs, logWriter := io.Pipe()
	result := make(chan error, 1)
	getenv := environment(t, databaseURL)
	go func() {
		err := run(ctx, nil, getenv, io.Discard, io.MultiWriter(sink, logWriter))
		_ = logWriter.Close()
		result <- err
	}()

	var address string
	scanner := bufio.NewScanner(logs)
	for address == "" && scanner.Scan() {
		var entry struct{ Address string }
		if err := json.Unmarshal(scanner.Bytes(), &entry); err != nil {
			t.Fatalf("log line %q: %v", scanner.Text(), err)
		}
		address = entry.Address
	}
	if address == "" {
		t.Fatalf("the server did not start: %v", <-result)
	}
	go func() { _, _ = io.Copy(io.Discard, logs) }()

	status = func(path string) int {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+address+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		return response.StatusCode
	}
	return status, result
}

func TestMetadataOfSAMLIsCheckedAtTheStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metadata.xml")
	if err := os.WriteFile(path, []byte("<html></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	usual := environment(t, testdb.New(t))
	for file, want := range map[string]string{path: "not metadata of SAML 2.0", path + ".missing": "no such file"} {
		err := run(t.Context(), nil, func(name string) string {
			switch name {
			case "PLOTGRES_PUBLIC_URL":
				return "https://plotgres.example"
			case "PLOTGRES_SAML_METADATA_FILE":
				return file
			default:
				return usual(name)
			}
		}, io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "invalid configuration") || !strings.Contains(err.Error(), "PLOTGRES_SAML_METADATA_FILE") || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}

func awaitReady(t *testing.T, status func(string) int) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); status("/readyz") != http.StatusOK; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the server did not become ready")
		}
	}
}

// holdMigrationLock simulates another instance that is migrating until release
// is called.
func holdMigrationLock(t *testing.T, databaseURL string) (release func()) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), "SELECT pg_advisory_lock($1)", migrationLock); err != nil {
		t.Fatal(err)
	}
	return func() { _ = conn.Close(context.Background()) }
}

func TestServerAnswersWhileMigrating(t *testing.T) {
	databaseURL := testdb.New(t)
	release := holdMigrationLock(t, databaseURL)

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	status, stopped := start(ctx, t, databaseURL)
	if got := status("/healthz"); got != http.StatusOK {
		t.Errorf("/healthz = %d while migrating", got)
	}
	for _, path := range []string{"/readyz", "/api/anything"} {
		if got := status(path); got != http.StatusServiceUnavailable {
			t.Errorf("%s = %d while migrating", path, got)
		}
	}
	release()
	awaitReady(t, status)
	stop()
	if err := <-stopped; err != nil {
		t.Errorf("shutdown: %v", err)
	}
}

func TestReadyOnlyOnceTheSetupTokenIsLogged(t *testing.T) {
	databaseURL := testdb.New(t)
	// Migrates, then stops.
	ctx, stop := context.WithCancel(t.Context())
	status, stopped := start(ctx, t, databaseURL)
	awaitReady(t, status)
	stop()
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}

	conn, err := pgx.Connect(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "SELECT FROM plotgres.instance_settings FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	ctx, stop = context.WithCancel(t.Context())
	defer stop()
	logs := &lockedBuffer{}
	status, stopped = startLogging(ctx, t, databaseURL, logs)
	// The migrations are done once the server waits for the settings.
	const waiting = `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database()
		AND wait_event_type = 'Lock' AND query LIKE '%instance_settings%')`
	for blocked, deadline := false, time.Now().Add(30*time.Second); !blocked; time.Sleep(10 * time.Millisecond) {
		// The transaction sees one snapshot of the activity unless it is cleared.
		if _, err := tx.Exec(t.Context(), "SELECT pg_stat_clear_snapshot()"); err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRow(t.Context(), waiting).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatal("the server did not prepare the setup")
		}
	}
	if got := status("/readyz"); got != http.StatusServiceUnavailable {
		t.Errorf("/readyz = %d before the setup token exists", got)
	}
	if strings.Contains(logs.String(), "setup_token") {
		t.Error("the token was logged before it was stored")
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	awaitReady(t, status)
	if !strings.Contains(logs.String(), `"setup_token":"`) {
		t.Error("ready without a setup token in the log")
	}
	stop()
	if err := <-stopped; err != nil {
		t.Errorf("shutdown: %v", err)
	}
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestStoppingWhileMigratingIsNotAFailure(t *testing.T) {
	databaseURL := testdb.New(t)
	defer holdMigrationLock(t, databaseURL)()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	_, stopped := start(ctx, t, databaseURL)
	stop()
	if err := <-stopped; err != nil {
		t.Errorf("shutdown: %v", err)
	}
}

func TestFailedMigrationStopsTheServer(t *testing.T) {
	databaseURL := testdb.New(t)
	conn, err := pgx.Connect(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	// A history table of another shape.
	if _, err := conn.Exec(t.Context(), "CREATE SCHEMA plotgres CREATE TABLE schema_migrations (id integer)"); err != nil {
		t.Fatal(err)
	}
	err = run(t.Context(), nil, environment(t, databaseURL), io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "migrate the metadata database") {
		t.Errorf("error = %v", err)
	}
}

func TestUnreachableDatabaseStopsStartup(t *testing.T) {
	err := run(t.Context(), nil, environment(t, "postgres://plotgres:hunter2@127.0.0.1:1/plotgres"), io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "connect to the metadata database") {
		t.Errorf("error = %v", err)
	}
	if err != nil && strings.Contains(err.Error(), "hunter2") {
		t.Error("the error reveals the password")
	}
}

func TestPasswordLinkCommand(t *testing.T) {
	databaseURL := testdb.New(t)
	ctx, stop := context.WithCancel(t.Context())
	status, stopped := start(ctx, t, databaseURL)
	awaitReady(t, status)
	stop()
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(t.Context(), `INSERT INTO plotgres.users (email, name, role, password_hash) VALUES ('ada@example.com', 'Ada', 'administrator', '$argon2id$none')`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), `INSERT INTO plotgres.user_identities (user_id, issuer, subject) SELECT id, 'https://login.example', 'ada' FROM plotgres.users`); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	if err := run(t.Context(), []string{"password-link", "nobody@example.com"}, environment(t, databaseURL), &output, io.Discard); err == nil || output.Len() > 0 {
		t.Errorf("for nobody: %q, %v", output.String(), err)
	}
	if err := run(t.Context(), []string{"password-link", "Ada@example.com"}, environment(t, databaseURL), &output, io.Discard); err != nil || !strings.Contains(output.String(), "/choose-password#") ||
		!strings.Contains(output.String(), "Disconnected from the account: https://login.example.") {
		t.Errorf("for Ada: %q, %v", output.String(), err)
	}
	var identities int
	if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM plotgres.user_identities").Scan(&identities); err != nil || identities != 0 {
		t.Errorf("%d identities are left, %v", identities, err)
	}
}
