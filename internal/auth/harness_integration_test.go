//go:build integration

package auth

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/store/storetest"
	"github.com/Sealos/plotgres/internal/testdb"
)

func TestMain(m *testing.M) { storetest.Main(m) }

const (
	adminEmail    = "admin@example.com"
	adminPassword = "administrator password"
)

// app is Plotgres with its real database and HTTP handler. Hashing is cheap and
// sign-in is not throttled, unless a test changes that.
type app struct {
	*Service
	t       *testing.T
	handler http.Handler
	logs    *safeBuffer
}

type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func keysOf(t *testing.T, current config.Secret, previous ...config.Secret) *secret.Keyring {
	t.Helper()
	keys, err := secret.NewKeyring(current, previous...)
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

func newApp(t *testing.T) *app { return openApp(t, storetest.New(t), address.Public{}) }

func openApp(t *testing.T, databaseURL string, public address.Public, channels ...delivery.Channel) *app {
	t.Helper()
	logs := &safeBuffer{}
	logger := slog.New(slog.NewJSONHandler(logs, nil))
	// These tests create many databases at once, which can keep a busy machine
	// from answering within the default time.
	databaseURL = testdb.WithParameters(t, databaseURL, url.Values{"connect_timeout": {"60"}})
	metadata, err := store.Open(t.Context(), databaseURL, testdb.Schema())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(metadata.Close)
	if err := metadata.Migrate(t.Context(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}

	s := New(metadata.Pool(), logger, public, delivery.New(metadata.Pool(), logger, channels...), Methods{Keys: keysOf(t, config.NewSecret(make([]byte, 32)))})
	s.hasher.params = hashParams{memory: 64, time: 1, threads: 1}
	s.addresses.free, s.accounts.free = 1_000_000, 1_000_000

	routes := s.Routes()
	for path, access := range map[string]server.Access{
		"public": server.Public, "signed-in": server.SignedIn, "editor": server.Editor, "administrator": server.Administrator,
	} {
		routes = append(routes, server.Route{Method: "GET", Path: "/api/test/" + path, Access: access,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })})
	}
	srv, err := server.New(server.Options{Logger: logger, PublicAddress: public, Authenticate: s.Authenticate, Routes: routes})
	if err != nil {
		t.Fatal(err)
	}
	return &app{Service: s, t: t, handler: srv.Handler(), logs: logs}
}

// setupToken makes a new token the way a start does, and reads it from the log.
func (a *app) setupToken() string {
	a.t.Helper()
	if err := a.PrepareSetup(a.t.Context()); err != nil {
		a.t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(a.logs.String()), "\n")
	var entry struct {
		Token string `json:"setup_token"`
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &entry); err != nil || entry.Token == "" {
		a.t.Fatalf("no setup token in %q", lines[len(lines)-1])
	}
	return entry.Token
}

// client is a browser: it keeps the session cookie.
type client struct {
	app     *app
	address string
	cookie  *http.Cookie
}

func (a *app) client() *client { return &client{app: a, address: "192.0.2.1"} }

type response struct {
	*httptest.ResponseRecorder
	t *testing.T
}

type object = map[string]any

func (c *client) send(method, path string, body any, headers ...string) response {
	c.app.t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		c.app.t.Fatal(err)
	}
	if method == http.MethodGet {
		encoded = nil // Routes without a session refuse one.
	}
	r := httptest.NewRequest(method, c.app.public.Path()+path, bytes.NewReader(encoded))
	r.RemoteAddr = c.address + ":1234"
	r.Header.Set("Content-Type", "application/json")
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	if c.cookie != nil {
		r.AddCookie(&http.Cookie{Name: c.cookie.Name, Value: c.cookie.Value})
	}
	w := httptest.NewRecorder()
	c.app.handler.ServeHTTP(w, r)
	for _, cookie := range w.Result().Cookies() {
		c.cookie = cookie
		if cookie.MaxAge < 0 {
			c.cookie = nil
		}
	}
	return response{w, c.app.t}
}

func (r response) want(status int) response {
	r.t.Helper()
	if r.Code != status {
		r.t.Fatalf("status = %d, want %d: %s", r.Code, status, r.Body)
	}
	return r
}

func (r response) wantError(status int, code string) {
	r.t.Helper()
	r.want(status)
	if got := r.errorCode(); got != code {
		r.t.Fatalf("error code = %q, want %q", got, code)
	}
}

func (r response) errorCode() string {
	var body struct{ Error struct{ Code string } }
	_ = json.Unmarshal(r.Body.Bytes(), &body)
	return body.Error.Code
}

func (r response) decode() object {
	r.t.Helper()
	var body object
	if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil {
		r.t.Fatalf("body %q: %v", r.Body, err)
	}
	return body
}

func (c *client) signIn(email, password string) response {
	c.app.t.Helper()
	return c.send("POST", "/api/session", object{"email": email, "password": password})
}

// administrator completes the setup and returns the signed-in administrator.
func (a *app) administrator() *client {
	a.t.Helper()
	c := a.client()
	c.send("POST", "/api/setup", object{
		"token": a.setupToken(), "email": adminEmail, "name": "Admin", "password": adminPassword,
	}).want(http.StatusCreated)
	return c
}

func passwordOf(email string) string { return "password of " + email }

// create adds a user, whose password is passwordOf(email), and returns the id.
func (c *client) create(email string, role server.Role) string {
	c.app.t.Helper()
	return c.send("POST", "/api/users", object{"email": email, "name": "Someone", "role": role, "password": passwordOf(email)}).
		want(http.StatusCreated).decode()["id"].(string)
}

func (a *app) signedIn(email, password string) *client {
	a.t.Helper()
	c := a.client()
	c.signIn(email, password).want(http.StatusOK)
	return c
}

func (a *app) exec(sql string, args ...any) {
	a.t.Helper()
	if _, err := a.db.Exec(a.t.Context(), sql, args...); err != nil {
		a.t.Fatalf("%s: %v", sql, err)
	}
}

func (a *app) count(from string) (n int) {
	a.t.Helper()
	if err := a.db.QueryRow(a.t.Context(), "SELECT count(*) FROM plotgres."+from).Scan(&n); err != nil {
		a.t.Fatal(err)
	}
	return n
}

// hashing records the hashes computed, and can delay them.
type hashing struct {
	mu            sync.Mutex
	params        []hashParams
	running, peak int
	during        func()
}

func (a *app) watchHashing(during func()) *hashing {
	h := &hashing{during: during}
	a.hasher.idKey = func(password, salt []byte, time, memory uint32, threads uint8, keyLen uint32) []byte {
		h.mu.Lock()
		h.params = append(h.params, hashParams{memory, time, threads})
		h.running++
		h.peak = max(h.peak, h.running)
		h.mu.Unlock()
		if h.during != nil {
			h.during()
		}
		defer func() { h.mu.Lock(); h.running--; h.mu.Unlock() }()
		return argon2.IDKey(password, salt, time, memory, threads, keyLen)
	}
	return h
}

// running counts the attempts that hold a place in the limit of their address.
// They are in a.attempts a moment earlier.
func (a *app) running(address string) int {
	a.addresses.mu.Lock()
	defer a.addresses.mu.Unlock()
	if element, ok := a.addresses.entries[AddressKey(address)]; ok {
		return element.Value.(*attempts).running
	}
	return 0
}

func eventually(t *testing.T, what string, condition func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if condition() {
			return
		}
	}
	t.Fatalf("timed out: %s", what)
}
