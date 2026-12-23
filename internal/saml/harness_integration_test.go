//go:build integration

package saml

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/store/storetest"
	"github.com/Sealos/plotgres/internal/testdb"
)

func TestMain(m *testing.M) { storetest.Main(m) }

type object = map[string]any

type app struct {
	t       *testing.T
	db      *pgxpool.Pool
	auth    *auth.Service
	saml    *Service
	handler http.Handler
	logs    *bytes.Buffer
}

// configured returns settings for a provider whose metadata is in a file.
func (i *idp) configured() *config.SAMLProvider {
	i.t.Helper()
	path := filepath.Join(i.t.TempDir(), "metadata.xml")
	if err := os.WriteFile(path, []byte(i.metadata("https://idp.test/sign-in", i.cert)), 0o600); err != nil {
		i.t.Fatal(err)
	}
	return &config.SAMLProvider{MetadataFile: path, Name: "Example Inc.", EmailAttribute: "email", NameAttribute: "name", AllowedDomains: []string{"example.com"}, DefaultRole: "viewer"}
}

func newApp(t *testing.T, configured *config.SAMLProvider, passwordsOff bool) *app {
	t.Helper()
	return openApp(t, storetest.New(t), configured, passwordsOff, pgdial.NewDialer(nil, nil))
}

func openApp(t *testing.T, databaseURL string, configured *config.SAMLProvider, passwordsOff bool, dialer *pgdial.Dialer) *app {
	t.Helper()
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(logs, nil))
	metadata, err := store.Open(t.Context(), testdb.WithParameters(t, databaseURL, url.Values{"connect_timeout": {"60"}}), testdb.Schema())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(metadata.Close)
	if err := metadata.Migrate(t.Context(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	keys, err := secret.NewKeyring(config.NewSecret(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	provider, err := NewProvider(configured, logger, metadata.Pool(), dialer, testOrigin)
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	provider.Load(t.Context())
	a := &app{t: t, db: metadata.Pool(), logs: logs}
	a.auth = auth.New(a.db, logger, testOrigin, delivery.New(a.db, logger), auth.Methods{PasswordsOff: passwordsOff, Providers: provider.Methods()})
	a.saml = New(a.db, a.auth, logger, keys, testOrigin, provider)
	srv, err := server.New(server.Options{Logger: logger, PublicOrigin: testOrigin, Authenticate: a.auth.Authenticate, Routes: append(a.auth.Routes(), a.saml.Routes()...)})
	if err != nil {
		t.Fatal(err)
	}
	a.handler = srv.Handler()
	return a
}

// browser keeps its cookies.
type browser struct {
	a       *app
	cookies map[string]string
}

func (a *app) browser() *browser { return &browser{a, map[string]string{}} }

type reply struct {
	t      *testing.T
	status int
	text   string
	body   object
	header http.Header
}

func (b *browser) send(method, path string, body any) reply {
	b.a.t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		b.a.t.Fatal(err)
	}
	if method == http.MethodGet {
		encoded = nil // Routes without a session refuse one.
	}
	r := httptest.NewRequest(method, testOrigin+path, bytes.NewReader(encoded))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", testOrigin)
	for name, value := range b.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	return b.do(r)
}

func (b *browser) do(r *http.Request) reply {
	b.a.t.Helper()
	w := httptest.NewRecorder()
	b.a.handler.ServeHTTP(w, r)
	for _, cookie := range w.Result().Cookies() {
		if b.cookies[cookie.Name] = cookie.Value; cookie.MaxAge < 0 {
			delete(b.cookies, cookie.Name)
		}
	}
	got := reply{t: b.a.t, status: w.Code, text: w.Body.String(), header: w.Header()}
	_ = json.Unmarshal(w.Body.Bytes(), &got.body)
	return got
}

func (r reply) want(status int) reply {
	r.t.Helper()
	if r.status != status {
		r.t.Fatalf("status = %d, want %d: %s", r.status, status, r.text)
	}
	return r
}

func (r reply) wantError(code string) {
	r.t.Helper()
	failure, _ := r.body["error"].(object)
	if failure["code"] != code {
		r.t.Fatalf("status %d, %s, want the error %s", r.status, r.text, code)
	}
}

// begin starts a sign-in and returns the address at the provider.
func (b *browser) begin() string {
	b.a.t.Helper()
	return b.send("POST", "/api/sign-in/saml", object{"return_to": "/questions"}).want(http.StatusOK).body["url"].(string)
}

var formValue = regexp.MustCompile(`name="(\w+)" value="([^"]*)"`)

// arrive is the form that the browser sends to Plotgres on behalf of the provider. No cookie
// goes with it. It returns what the page then hands on.
func (b *browser) arrive(response, state string) (string, string) {
	b.a.t.Helper()
	form := url.Values{"SAMLResponse": {response}, "RelayState": {state}}
	r := httptest.NewRequest(http.MethodPost, testOrigin+"/api/sign-in/saml/acs", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "https://idp.test")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	page := b.do(r).want(http.StatusOK)
	values := map[string]string{}
	for _, match := range formValue.FindAllStringSubmatch(page.text, -1) {
		values[match[1]] = html.UnescapeString(match[2])
	}
	return values["response"], values["state"]
}

func (b *browser) complete(response, state string) reply {
	b.a.t.Helper()
	return b.send("POST", "/api/sign-in/saml/complete", object{"response": response, "state": state})
}

// signIn goes all the way, with an answer that the test can change.
func (b *browser) signIn(i *idp, change func(*answer)) reply {
	b.a.t.Helper()
	return b.answer(i, b.begin(), change)
}

func (b *browser) answer(i *idp, address string, change func(*answer)) reply {
	b.a.t.Helper()
	request, state := asked(b.a.t, address)
	a := i.good(b.a.saml.provider, request.ID)
	if change != nil {
		change(&a)
	}
	return b.complete(b.arrive(encode(i.respond(a)), state))
}

// as makes an answer about someone.
func as(id, email string) func(*answer) {
	return func(a *answer) { a.nameID, a.attributes = id, [][2]string{{"email", email}, {"name", "Someone"}} }
}

// account is who the session of the browser belongs to, or nil.
func (b *browser) account() object {
	b.a.t.Helper()
	got := b.send("GET", "/api/account", nil)
	if got.status != http.StatusOK {
		return nil
	}
	return got.body
}

// user adds a user with a password, without the setup.
func (a *app) user(email, role string) string {
	a.t.Helper()
	return a.text(`INSERT INTO plotgres.users (email, name, role, password_hash) VALUES ($1, 'Someone', $2, '$argon2id$none') RETURNING id::text`, email, role)
}

// session signs a user in without a password.
func (a *app) session(user string) *browser {
	a.t.Helper()
	b, token := a.browser(), rand.Text()
	hash := sha256.Sum256([]byte(token))
	a.exec("INSERT INTO plotgres.sessions (token_hash, user_id, expires_at) VALUES ($1, $2, now() + interval '1 day')", hash[:], user)
	b.cookies["plotgres_session"] = token
	return b
}

func (a *app) exec(sql string, args ...any) {
	a.t.Helper()
	if _, err := a.db.Exec(a.t.Context(), sql, args...); err != nil {
		a.t.Fatalf("%s: %v", sql, err)
	}
}

func (a *app) text(sql string, args ...any) string {
	a.t.Helper()
	var value any
	if err := a.db.QueryRow(a.t.Context(), sql, args...).Scan(&value); err != nil {
		a.t.Fatalf("%s: %v", sql, err)
	}
	return fmt.Sprint(value)
}
