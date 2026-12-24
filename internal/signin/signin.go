// Package signin has what the sign-in through a provider needs whatever its protocol is:
// the sign-in that a browser started, requests to the provider, and what people are told.
package signin

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	// FlowLifetime is how long someone can take at the provider.
	FlowLifetime = 10 * time.Minute
	// maxReturnTo keeps the cookie well below the 4 KB that browsers accept.
	maxReturnTo = 1000
	// sealPurpose binds the cookie to what it is for.
	sealPurpose = "sign-in through a provider"
)

// What people are told.
var (
	ErrProviderNotFound = &server.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such provider. The settings of the server decide which ones there are."}
	ErrNotStarted       = &server.APIError{Status: http.StatusForbidden, Code: "sign_in_not_started", Message: "This sign-in did not start in this browser, or it took longer than 10 minutes. Start again."}
	ErrCancelled        = &server.APIError{Status: http.StatusForbidden, Code: "sign_in_cancelled", Message: "The provider did not let you continue, or you cancelled."}
	ErrUnavailable      = &server.APIError{Status: http.StatusBadGateway, Code: "provider_failed", Message: "The provider does not answer as expected. Try again in a moment. If it happens again, the server log says why."}
)

// Flow is a sign-in that has started. The browser keeps it in a sealed cookie, so it
// needs no memory here, and the answer of the provider is worth nothing in another browser.
type Flow struct {
	Provider string `json:"provider"`
	State    string `json:"state"`
	// Nonce has to be in the token of OpenID Connect. For SAML, it is the ID of the request.
	Nonce string `json:"nonce"`
	// Verifier is only for OpenID Connect.
	Verifier string `json:"verifier,omitempty"`
	ReturnTo string `json:"return_to"`
	// AddTo is the user who adds the provider to their account. It is empty for a sign-in.
	AddTo   string    `json:"add_to,omitempty"`
	Expires time.Time `json:"expires"`
}

// Flows starts and ends sign-ins.
type Flows struct {
	auth         *auth.Service
	logger       *slog.Logger
	keys         *secret.Keyring
	publicOrigin string
}

// NewFlows returns Flows for the providers of one protocol.
func NewFlows(authentication *auth.Service, logger *slog.Logger, keys *secret.Keyring, publicOrigin string) *Flows {
	return &Flows{authentication, logger, keys, publicOrigin}
}

// ReadPublic is that of the package auth, for a request without a session.
func (s *Flows) ReadPublic(w http.ResponseWriter, r *http.Request, target any) bool {
	return s.auth.ReadPublic(w, r, target)
}

// ReadStart reads a request to sign in. If it cannot, it answers and returns false.
func (s *Flows) ReadStart(w http.ResponseWriter, r *http.Request) (Flow, bool) {
	var input struct {
		ReturnTo string `json:"return_to"`
	}
	if !s.ReadPublic(w, r, &input) {
		return Flow{}, false
	}
	return Flow{ReturnTo: SafePath(input.ReturnTo)}, true
}

// ReadAdding reads a request to add a provider to the account of the current user, and
// checks their password. If something is wrong, it answers and returns false.
func (s *Flows) ReadAdding(w http.ResponseWriter, r *http.Request, exists bool) (Flow, bool) {
	var input struct {
		Password string `json:"password"`
		Code     string `json:"code"` // of the second factor, if they have one
	}
	if !server.ReadJSON(w, r, &input) {
		return Flow{}, false
	}
	if !exists {
		server.WriteFailure(w, r, s.logger, ErrProviderNotFound)
		return Flow{}, false
	}
	if !s.auth.ConfirmPassword(w, r, input.Password, input.Code) {
		return Flow{}, false
	}
	return Flow{ReturnTo: "/account", AddTo: server.CurrentUser(r.Context()).ID}, true
}

// Prepare fills in what makes a flow of a provider unique.
func (f *Flow) Prepare(provider string) {
	f.Provider, f.State, f.Nonce = provider, rand.Text(), rand.Text()
	f.Expires = time.Now().Add(FlowLifetime)
}

// Send gives the flow to the browser and answers with the address of the provider. The page
// goes there itself: the policy for its content forbids forms that lead to another site.
func (s *Flows) Send(w http.ResponseWriter, f Flow, address string) error {
	encoded, err := json.Marshal(f)
	if err != nil {
		return err
	}
	http.SetCookie(w, s.cookie(base64.RawURLEncoding.EncodeToString(s.keys.Seal(sealPurpose, encoded)), int(FlowLifetime.Seconds())))
	server.WriteJSON(w, http.StatusOK, struct {
		URL string `json:"url"`
	}{address})
	return nil
}

// Take returns the flow that an answer of a provider belongs to, and ends it: it works
// once, however it goes on.
func (s *Flows) Take(w http.ResponseWriter, r *http.Request, provider, state string) (Flow, error) {
	f, ok := s.read(r)
	// The path names the provider that answered, and the cookie the one that was asked.
	if !ok || f.Provider != provider || !Same(f.State, state) || time.Now().After(f.Expires) {
		return Flow{}, ErrNotStarted
	}
	http.SetCookie(w, s.cookie("", -1))
	return f, nil
}

// Finish signs in whom identify returns, or adds them to the account that asked for it, and
// answers.
func (s *Flows) Finish(w http.ResponseWriter, r *http.Request, f Flow, name string, identify auth.Identify) {
	var ok bool
	if f.AddTo != "" {
		ok = s.auth.AddIdentityFrom(w, r, f.AddTo, name, identify)
	} else {
		ok = s.auth.SignInFrom(w, r, name, identify)
	}
	if ok {
		server.WriteJSON(w, http.StatusOK, struct {
			ReturnTo string `json:"return_to"`
		}{f.ReturnTo})
	}
}

// Fail answers a request that failed.
func (s *Flows) Fail(w http.ResponseWriter, r *http.Request, provider string, err error) {
	server.WriteFailure(w, r, s.logger, s.Explain(r, provider, err))
}

// Explain logs what the person is not told, and returns what they are.
func (s *Flows) Explain(r *http.Request, provider string, err error) error {
	expected := ErrUnavailable
	known := errors.As(err, &expected)
	if known && err.Error() == expected.Message || r.Context().Err() != nil {
		return err // There is nothing more to say.
	}
	level := slog.LevelError
	if known {
		level = slog.LevelWarn
	}
	s.logger.LogAttrs(r.Context(), level, "sign-in through a provider failed",
		append(server.RequestAttrs(r.Context()), slog.String("provider", provider), slog.String("error", strings.TrimPrefix(Why(err), expected.Message+": ")))...)
	return expected
}

// Why describes an error for the log.
func Why(err error) string {
	if refused := new(pgdial.Error); errors.As(err, &refused) {
		return Brief(refused.Detail())
	}
	return Brief(err.Error())
}

// LogCancelled notes that the provider sent someone back who is not signed in there.
func (s *Flows) LogCancelled(ctx context.Context, provider, why string) {
	s.logger.LogAttrs(ctx, slog.LevelInfo, "the provider sent someone back without signing them in",
		append(server.RequestAttrs(ctx), slog.String("provider", provider), slog.String("error", Brief(why)))...)
}

// MappedGroups returns the groups of a provider that give something, see auth.Service.
func (s *Flows) MappedGroups(ctx context.Context, provider string) ([]string, error) {
	return s.auth.MappedGroups(ctx, provider)
}

// LogGroups notes why the groups of someone could not be read. The person is not told, and keeps
// what they had.
func (s *Flows) LogGroups(ctx context.Context, provider string, why error) {
	s.logger.LogAttrs(ctx, slog.LevelWarn, "the groups of a person are not known",
		append(server.RequestAttrs(ctx), slog.String("provider", provider), slog.String("error", Why(why)))...)
}

// Brief cuts texts that can be from a provider, or have its whole answer.
func Brief(text string) string {
	runes := []rune(text)
	if len(runes) > 500 {
		return string(runes[:500]) + "…"
	}
	return text
}

// Same compares two secrets. An empty one is never the same.
func Same(a, b string) bool {
	return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// cookie is only sent with requests of Plotgres itself: the page that the provider sends
// people back to makes one.
func (s *Flows) cookie(value string, maxAge int) *http.Cookie {
	plainHTTP := strings.HasPrefix(s.publicOrigin, "http://")
	name := "__Host-plotgres_sign_in"
	if plainHTTP {
		name = "plotgres_sign_in"
	}
	return &http.Cookie{ //nolint:gosec // Secure is off only when the operator configures an http:// address.
		Name: name, Value: value, Path: "/", MaxAge: maxAge, Secure: !plainHTTP, HttpOnly: true, SameSite: http.SameSiteStrictMode,
	}
}

func (s *Flows) read(r *http.Request) (f Flow, ok bool) {
	cookie, err := r.Cookie(s.cookie("", 0).Name)
	if err != nil {
		return Flow{}, false
	}
	value, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		return Flow{}, false
	}
	opened, ok := s.keys.Open(sealPurpose, value)
	return f, ok && json.Unmarshal(opened, &f) == nil
}

// SafePath returns path if it leads to a page of Plotgres, and otherwise the start page.
// Browsers read \ as /, and leave out some control characters.
func SafePath(path string) string {
	parsed, err := url.Parse(path)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || len(path) > maxReturnTo ||
		!strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") ||
		strings.Contains(path, `\`) || strings.ContainsFunc(path, unicode.IsControl) {
		return "/"
	}
	return path
}

// LowerASCII returns nothing for other letters: in lower case, some of them become ones
// that look like those of another domain.
func LowerASCII(text string) string {
	if strings.ContainsFunc(text, func(r rune) bool { return r > unicode.MaxASCII }) {
		return ""
	}
	return strings.ToLower(text)
}

// DomainOf returns the domain of an email in lower case.
func DomainOf(email string) string {
	_, domain, _ := strings.Cut(email, "@")
	return LowerASCII(domain)
}

// Proof is what an answer of a provider shows about someone, see auth.Person.
type Proof struct {
	Email, Domain string
	MayConnect    bool
}

// Vouch applies the rule for providers that have none of their own: they vouch only for the
// domains that the operator listed.
func Vouch(domains []string, email string, verified bool) (Proof, error) {
	if !verified {
		if len(domains) == 0 {
			return Proof{}, nil
		}
		return Proof{}, fmt.Errorf("%w: the provider does not say that the email is verified, so the domain is unknown", auth.ErrNotAllowed)
	}
	domain := DomainOf(email)
	if len(domains) == 0 {
		return Proof{Domain: domain}, nil
	}
	if !slices.Contains(domains, domain) {
		return Proof{}, fmt.Errorf("%w: the domain of the email is not in the list", auth.ErrNotAllowed)
	}
	return Proof{email, domain, true}, nil
}
