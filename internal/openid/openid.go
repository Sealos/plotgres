// Package openid signs people in through identity providers that speak OpenID Connect.
// It finds out who someone is. Which account they get is decided by the package auth.
package openid

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	// flowLifetime is how long someone can take at the provider.
	flowLifetime = 10 * time.Minute
	// maxReturnTo keeps the cookie well below the 4 KB that browsers accept.
	maxReturnTo = 1000
	// sealPurpose binds the cookie to what it is for.
	sealPurpose = "sign-in through a provider"
)

var (
	errProviderNotFound = &server.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such provider. The settings of the server decide which ones there are."}
	errNotStarted       = &server.APIError{Status: http.StatusForbidden, Code: "sign_in_not_started", Message: "This sign-in did not start in this browser, or it took longer than 10 minutes. Start again."}
	errCancelled        = &server.APIError{Status: http.StatusForbidden, Code: "sign_in_cancelled", Message: "The provider did not let you continue, or you cancelled."}
	errUnavailable      = &server.APIError{Status: http.StatusBadGateway, Code: "provider_failed", Message: "The provider does not answer as expected. Try again in a moment. If it happens again, the server log says why."}
)

// Service has the routes for signing in through a provider.
type Service struct {
	auth         *auth.Service
	logger       *slog.Logger
	keys         *secret.Keyring
	publicOrigin string
	providers    map[string]*provider
	clients      map[string]*http.Client
}

// New returns a Service. Without providers, its routes find nothing.
func New(authentication *auth.Service, logger *slog.Logger, keys *secret.Keyring, dialer *pgdial.Dialer, publicOrigin string, providers ProviderList) *Service {
	s := &Service{
		auth: authentication, logger: logger, keys: keys, publicOrigin: publicOrigin,
		providers: map[string]*provider{}, clients: map[string]*http.Client{},
	}
	for _, p := range providers {
		s.providers[p.ID] = p
		// The operator named the provider, which is as good as listing its hosts.
		s.clients[p.ID] = newClient(dialer.Allowing(p.hosts...).Dial, p.entrance.url)
	}
	return s
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodPost, Path: "/api/sign-in/{provider}", Access: server.Public, Handler: http.HandlerFunc(s.start)},
		// The page that the provider sends people back to calls it.
		{Method: http.MethodPost, Path: "/api/sign-in/{provider}/complete", Access: server.Public, Handler: http.HandlerFunc(s.complete)},
		{Method: http.MethodPost, Path: "/api/account/identities/{provider}", Access: server.SignedIn, Handler: http.HandlerFunc(s.startAdding)},
	}
}

// flow is a sign-in that has started. The browser keeps it in a sealed cookie, so it
// needs no memory here, and the answer of the provider is worth nothing in another browser.
type flow struct {
	Provider string `json:"provider"`
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	ReturnTo string `json:"return_to"`
	// AddTo is the user who adds the provider to their account. It is empty for a sign-in.
	AddTo   string    `json:"add_to,omitempty"`
	Expires time.Time `json:"expires"`
}

// answer is what the provider added to the address of the page.
type answer struct {
	Code   string `json:"code"`
	State  string `json:"state"`
	Issuer string `json:"iss"`
	Error  string `json:"error"`
}

func (s *Service) start(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ReturnTo string `json:"return_to"`
	}
	if !s.auth.ReadPublic(w, r, &input) {
		return
	}
	s.begin(w, r, flow{ReturnTo: safePath(input.ReturnTo)})
}

func (s *Service) startAdding(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Password string `json:"password"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	if s.providers[r.PathValue("provider")] == nil {
		server.WriteFailure(w, r, s.logger, errProviderNotFound)
		return
	}
	if s.auth.ConfirmPassword(w, r, input.Password) {
		s.begin(w, r, flow{ReturnTo: "/account", AddTo: server.CurrentUser(r.Context()).ID})
	}
}

// begin answers with the address of the provider. The page goes there itself: the policy
// for its content forbids forms that lead to another site.
func (s *Service) begin(w http.ResponseWriter, r *http.Request, f flow) {
	p := s.providers[r.PathValue("provider")]
	if p == nil {
		server.WriteFailure(w, r, s.logger, errProviderNotFound)
		return
	}
	ctx := s.withClient(r.Context(), p)
	client, _, err := p.oauth(ctx, s.publicOrigin)
	if err != nil {
		s.fail(w, r, p, err)
		return
	}
	f.Provider, f.State, f.Nonce, f.Verifier = p.ID, rand.Text(), rand.Text(), oauth2.GenerateVerifier()
	f.Expires = time.Now().Add(flowLifetime)
	encoded, err := json.Marshal(f)
	if err != nil {
		s.fail(w, r, p, err)
		return
	}
	options := []oauth2.AuthCodeOption{oidc.Nonce(f.Nonce), oauth2.S256ChallengeOption(f.Verifier)}
	if p.choose {
		options = append(options, oauth2.SetAuthURLParam("prompt", "select_account"))
	}
	http.SetCookie(w, s.cookie(base64.RawURLEncoding.EncodeToString(s.keys.Seal(sealPurpose, encoded)), int(flowLifetime.Seconds())))
	server.WriteJSON(w, http.StatusOK, struct {
		URL string `json:"url"`
	}{client.AuthCodeURL(f.State, options...)})
}

func (s *Service) complete(w http.ResponseWriter, r *http.Request) {
	var input answer
	if !s.auth.ReadPublic(w, r, &input) {
		return
	}
	p := s.providers[r.PathValue("provider")]
	if p == nil {
		server.WriteFailure(w, r, s.logger, errProviderNotFound)
		return
	}
	f, ok := s.readFlow(r)
	// The path names the provider that answered, and the cookie the one that was asked.
	if !ok || f.Provider != p.ID || !same(f.State, input.State) || time.Now().After(f.Expires) {
		s.fail(w, r, p, errNotStarted)
		return
	}
	// It works once, however it ends.
	http.SetCookie(w, s.cookie("", -1))
	if input.Error != "" || input.Code == "" {
		s.logger.LogAttrs(r.Context(), slog.LevelInfo, "the provider sent someone back without a code",
			append(server.RequestAttrs(r.Context()), slog.String("provider", p.ID), slog.String("error", brief(input.Error)))...)
		s.fail(w, r, p, errCancelled)
		return
	}
	identify := func(ctx context.Context) (auth.Person, error) {
		person, err := p.identify(s.withClient(ctx, p), s.publicOrigin, f, input)
		if err != nil {
			return auth.Person{}, s.explain(r, p, err)
		}
		return person, nil
	}
	if f.AddTo != "" {
		ok = s.auth.AddIdentityFrom(w, r, f.AddTo, p.Name, identify)
	} else {
		ok = s.auth.SignInFrom(w, r, p.Name, identify)
	}
	if ok {
		server.WriteJSON(w, http.StatusOK, struct {
			ReturnTo string `json:"return_to"`
		}{f.ReturnTo})
	}
}

func (s *Service) withClient(ctx context.Context, p *provider) context.Context {
	return oidc.ClientContext(ctx, s.clients[p.ID])
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, p *provider, err error) {
	server.WriteFailure(w, r, s.logger, s.explain(r, p, err))
}

// explain logs what the person is not told, and returns what they are.
func (s *Service) explain(r *http.Request, p *provider, err error) error {
	expected := errUnavailable
	known := errors.As(err, &expected)
	if known && err.Error() == expected.Message || r.Context().Err() != nil {
		return err // There is nothing more to say.
	}
	level := slog.LevelError
	if known {
		level = slog.LevelWarn
	}
	why := strings.TrimPrefix(err.Error(), expected.Message+": ")
	if refused := new(pgdial.Error); errors.As(err, &refused) {
		why = refused.Detail()
	}
	s.logger.LogAttrs(r.Context(), level, "sign-in through a provider failed",
		append(server.RequestAttrs(r.Context()), slog.String("provider", p.ID), slog.String("error", brief(why)))...)
	return expected
}

// brief cuts texts that can be from a provider, or have its whole answer.
func brief(text string) string {
	runes := []rune(text)
	if len(runes) > 500 {
		return string(runes[:500]) + "…"
	}
	return text
}

func same(a, b string) bool {
	return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// cookie is only sent with requests of Plotgres itself: the page that the provider sends
// people back to makes one.
func (s *Service) cookie(value string, maxAge int) *http.Cookie {
	plainHTTP := strings.HasPrefix(s.publicOrigin, "http://")
	name := "__Host-plotgres_sign_in"
	if plainHTTP {
		name = "plotgres_sign_in"
	}
	return &http.Cookie{ //nolint:gosec // Secure is off only when the operator configures an http:// address.
		Name: name, Value: value, Path: "/", MaxAge: maxAge, Secure: !plainHTTP, HttpOnly: true, SameSite: http.SameSiteStrictMode,
	}
}

func (s *Service) readFlow(r *http.Request) (f flow, ok bool) {
	cookie, err := r.Cookie(s.cookie("", 0).Name)
	if err != nil {
		return flow{}, false
	}
	value, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		return flow{}, false
	}
	opened, ok := s.keys.Open(sealPurpose, value)
	return f, ok && json.Unmarshal(opened, &f) == nil
}

// safePath returns path if it leads to a page of Plotgres, and otherwise the start page.
// Browsers read \ as /, and leave out some control characters.
func safePath(path string) string {
	parsed, err := url.Parse(path)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || len(path) > maxReturnTo ||
		!strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") ||
		strings.Contains(path, `\`) || strings.ContainsFunc(path, unicode.IsControl) {
		return "/"
	}
	return path
}
