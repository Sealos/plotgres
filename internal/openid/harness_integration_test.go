//go:build integration

package openid

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/address/addresstest"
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

const (
	clientID     = "plotgres"
	clientSecret = "made-up-client-secret"
	password     = "a password of a person"
)

// home is where Plotgres is.
var home = addresstest.At("http://plotgres.test")

type object = map[string]any

// issuerServer is an identity provider whose tokens say what the test wants. It stands for
// as many issuers as a test asks for, each below a path of its own.
type issuerServer struct {
	t      *testing.T
	url    string
	mu     sync.Mutex
	key    *rsa.PrivateKey
	keyID  string
	signer *rsa.PrivateKey // Another key than the published one, if it is not nil.
	codes  map[string]object
	info   object
	// requests counts them by path.
	requests map[string]int
	broken   bool
	post     bool // The client is registered for client_secret_post.
	metadata object
	// answering runs before a code is exchanged, if it is set.
	answering func()
	// graph answers in the place of Microsoft Graph with the groups that are asked about.
	graph func(asked []string) (status int, body any)
	// asked are those of each request, and scopes what the last sign-in asked for.
	asked  [][]string
	scopes string
}

func newKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func newIssuerServer(t *testing.T) *issuerServer {
	t.Helper()
	i := &issuerServer{t: t, key: newKey(t), keyID: "one", codes: map[string]object{}, requests: map[string]int{}}
	web := httptest.NewServer(i)
	t.Cleanup(web.Close)
	i.url = strings.Replace(web.URL, "127.0.0.1", "localhost", 1)
	return i
}

func (i *issuerServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.requests[r.URL.Path]++
	if i.broken {
		http.Error(w, "broken "+strings.Repeat("x", 10_000), http.StatusInternalServerError)
		return
	}
	reply := func(status int, body any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
	base, _, isMetadata := strings.Cut(r.URL.Path, "/.well-known/openid-configuration")
	switch {
	case isMetadata:
		issuer := i.url + base
		named := issuer
		if strings.Contains(base, "organizations") || strings.Contains(base, "common") {
			named = i.url + "/{tenantid}/v2.0"
		}
		metadata := object{
			"issuer": named, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token",
			"jwks_uri": issuer + "/keys", "userinfo_endpoint": issuer + "/userinfo",
			"id_token_signing_alg_values_supported": []string{"RS256", "HS256", "none"},
		}
		maps.Copy(metadata, i.metadata)
		reply(http.StatusOK, metadata)
	case strings.HasSuffix(r.URL.Path, "/keys"):
		reply(http.StatusOK, object{"keys": []object{{
			"kty": "RSA", "use": "sig", "alg": "RS256", "kid": i.keyID,
			"n": base64.RawURLEncoding.EncodeToString(i.key.N.Bytes()), "e": "AQAB",
		}}})
	case strings.HasSuffix(r.URL.Path, "/userinfo"):
		reply(http.StatusOK, i.info)
	case r.URL.Path == "/v1.0/me/checkMemberGroups":
		var body struct {
			GroupIDs []string `json:"groupIds"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer access" {
			i.t.Errorf("Graph gets %s with %q, %v", r.Method, r.Header.Get("Authorization"), err)
		}
		i.asked = append(i.asked, body.GroupIDs)
		reply(i.graph(body.GroupIDs))
	case strings.HasSuffix(r.URL.Path, "/token"):
		if i.answering != nil {
			i.answering()
		}
		id, given, _ := r.BasicAuth()
		if i.post {
			id, given = r.PostFormValue("client_id"), r.PostFormValue("client_secret")
		}
		claims, known := i.codes[r.PostFormValue("code")]
		delete(i.codes, r.PostFormValue("code"))
		digest := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
		switch {
		case id != clientID || given != clientSecret:
			reply(http.StatusUnauthorized, object{"error": "invalid_client"})
		case !known || claims["challenge"] != base64.RawURLEncoding.EncodeToString(digest[:]) || r.PostFormValue("redirect_uri") != claims["redirect"]:
			reply(http.StatusBadRequest, object{"error": "invalid_grant"})
		default:
			delete(claims, "challenge")
			delete(claims, "redirect")
			encoded, _ := json.Marshal(claims)
			signer := i.key
			if i.signer != nil {
				signer = i.signer
			}
			reply(http.StatusOK, object{"access_token": "access", "token_type": "Bearer", "id_token": oidctest.SignIDToken(signer, i.keyID, oidc.RS256, string(encoded))})
		}
	default:
		http.NotFound(w, r)
	}
}

// approve is what happens at the provider: someone signs in there. claims replace those of
// a normal token, and nil removes one. It returns the code.
func (i *issuerServer) approve(address, issuer string, claims object) (code, state string) {
	i.t.Helper()
	parsed, err := url.Parse(address)
	if err != nil {
		i.t.Fatal(err)
	}
	query := parsed.Query()
	if query.Get("code_challenge_method") != "S256" || query.Get("response_type") != "code" {
		i.t.Errorf("the request is %s", address)
	}
	token := object{
		"iss": issuer, "aud": query.Get("client_id"), "sub": "person", "nonce": query.Get("nonce"),
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(),
		"challenge": query.Get("code_challenge"), "redirect": query.Get("redirect_uri"),
	}
	for name, value := range claims {
		if token[name] = value; value == nil {
			delete(token, name)
		}
	}
	code = rand.Text()
	i.mu.Lock()
	defer i.mu.Unlock()
	i.codes[code], i.scopes = token, query.Get("scope")
	return code, query.Get("state")
}

func (i *issuerServer) set(change func()) {
	i.mu.Lock()
	defer i.mu.Unlock()
	change()
}

func (i *issuerServer) count(path string) int {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.requests[path]
}

type app struct {
	t       *testing.T
	db      *pgxpool.Pool
	auth    *auth.Service
	openid  *Service
	handler http.Handler
	logs    *bytes.Buffer
}

func newApp(t *testing.T, methods config.SignIn, google, microsoft string) *app {
	t.Helper()
	return openApp(t, storetest.New(t), methods, google, microsoft, pgdial.NewDialer(nil, nil))
}

func openApp(t *testing.T, databaseURL string, methods config.SignIn, google, microsoft string, dialer *pgdial.Dialer) *app {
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
	var providers ProviderList
	for _, c := range methods.Providers {
		c.ClientID, c.ClientSecret = clientID, config.NewSecret([]byte(clientSecret))
		if c.Name == "" {
			c.Name = c.ID
		}
		p := newProvider(c, google, microsoft)
		if p.graph != "" {
			p.graph = microsoft
		}
		providers = append(providers, p)
	}
	a := &app{t: t, db: metadata.Pool(), logs: logs}
	a.auth = auth.New(a.db, logger, home, delivery.New(a.db, logger), auth.Methods{PasswordsOff: methods.PasswordsOff, Providers: providers.Methods(home)})
	a.openid = New(a.auth, logger, keys, dialer, home, providers)
	srv, err := server.New(server.Options{Logger: logger, PublicAddress: home, Authenticate: a.auth.Authenticate, Routes: append(a.auth.Routes(), a.openid.Routes()...)})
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
	r := httptest.NewRequest(method, home.To(path), bytes.NewReader(encoded))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", string(home.Origin()))
	for name, value := range b.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	w := httptest.NewRecorder()
	b.a.handler.ServeHTTP(w, r)
	for _, cookie := range w.Result().Cookies() {
		if b.cookies[cookie.Name] = cookie.Value; cookie.MaxAge < 0 {
			delete(b.cookies, cookie.Name)
		}
	}
	got := reply{t: b.a.t, status: w.Code, header: w.Header()}
	_ = json.Unmarshal(w.Body.Bytes(), &got.body)
	return got
}

func (r reply) want(status int) reply {
	r.t.Helper()
	if r.status != status {
		r.t.Fatalf("status = %d, want %d: %v", r.status, status, r.body)
	}
	return r
}

func (r reply) wantError(code string) {
	r.t.Helper()
	failure, _ := r.body["error"].(object)
	if failure["code"] != code {
		r.t.Fatalf("status %d, %v, want the error %s", r.status, r.body, code)
	}
}

// wantSignedOut is for someone whose session ended while they were at the provider.
func (r reply) wantSignedOut() {
	r.t.Helper()
	r.want(http.StatusUnauthorized).wantError("sign_in_required")
	if message := r.body["error"].(object)["message"].(string); !strings.HasPrefix(message, "You are signed out") {
		r.t.Errorf("the message is %q", message)
	}
}

// begin starts a sign-in and returns the address at the provider.
func (b *browser) begin(provider string) string {
	b.a.t.Helper()
	return b.send("POST", "/api/sign-in/"+provider, object{"return_to": "/questions"}).want(http.StatusOK).body["url"].(string)
}

func (b *browser) complete(provider, code, state string) reply {
	b.a.t.Helper()
	return b.send("POST", "/api/sign-in/"+provider+"/complete", object{"code": code, "state": state})
}

// signIn goes all the way, with a token that has these claims.
func (b *browser) signIn(i *issuerServer, provider, issuer string, claims object) reply {
	b.a.t.Helper()
	code, state := i.approve(b.begin(provider), issuer, claims)
	return b.complete(provider, code, state)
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
	var id string
	err := a.db.QueryRow(a.t.Context(), `INSERT INTO plotgres.users (email, name, role, password_hash)
		VALUES ($1, 'Someone', $2, '$argon2id$none') RETURNING id::text`, email, role).Scan(&id)
	if err != nil {
		a.t.Fatal(err)
	}
	return id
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
