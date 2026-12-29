// Package saml signs people in through an identity provider that speaks SAML 2.0. It finds
// out who someone is. Which account they get is decided by the package auth.
package saml

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/crewjam/saml"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/retention"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/signin"
)

const (
	basePath = "/api/sign-in/" + config.SAML

	// maxBody has room for the largest answer in base64, which a form makes longer.
	maxBody = 256 << 10
	// bodyTimeout is how long it can take to arrive.
	bodyTimeout = 10 * time.Second
	// maxState is the longest RelayState that the standard allows.
	maxState = 80
	// maxVerifying is how many are parsed at once, which takes many times their size.
	maxVerifying = 4
)

// What people are told.
var (
	errBusy     = &server.APIError{Status: http.StatusServiceUnavailable, Code: "busy", Message: "Too many people are signing in at the moment. Try again shortly."}
	errTooLarge = &server.APIError{Status: http.StatusRequestEntityTooLarge, Code: "body_too_large", Message: "The answer of the provider is too large."}
	// Not 408, after which a browser can send the form again by itself.
	errTooSlow    = &server.APIError{Status: http.StatusBadRequest, Code: "body_too_slow", Message: "The answer of the provider took too long to arrive. Try again."}
	errUnreadable = &server.APIError{Status: http.StatusBadRequest, Code: "invalid_form", Message: "The answer of the provider cannot be read."}
	errRefused    = &server.APIError{Status: http.StatusForbidden, Code: "provider_refused", Message: "The provider refused the request of Plotgres. An administrator can find the reason in the server log."}
)

// Provider is the configured identity provider. A nil one is none.
type Provider struct {
	config *config.SAMLProvider
	source *source
	// acsURL is where the provider sends its answers, and metadataURL has what it needs to
	// know. Both never depend on a request, whose Host header anyone can choose.
	acsURL, metadataURL url.URL
	entityID            string
}

// NewProvider prepares the provider, or returns nil if none is configured. It reads nothing.
func NewProvider(configured *config.SAMLProvider, logger *slog.Logger, db *pgxpool.Pool, dialer *pgdial.Dialer, public address.Public) (*Provider, error) {
	if configured == nil {
		return nil, nil
	}
	here, err := url.Parse(public.String())
	if err != nil {
		return nil, fmt.Errorf("public address: %w", err)
	}
	p := &Provider{config: configured, acsURL: *here.JoinPath(basePath, "acs"), metadataURL: *here.JoinPath(basePath, "metadata")}
	if p.entityID = configured.EntityID; p.entityID == "" {
		p.entityID = p.metadataURL.String()
	}
	p.source = &source{
		config: configured, logger: logger, issuers: issuers{db}, turn: make(chan struct{}, 1),
		// The operator named the address, which is as good as listing its host.
		client: signin.NewClient(dialer.Allowing(signin.HostOf(configured.MetadataURL)).Dial, configured.MetadataURL),
	}
	return p, nil
}

// Check returns an error if the metadata is in a file that cannot be read or understood. One
// that has expired is no reason to stop everything else.
func (p *Provider) Check(ctx context.Context) error {
	if p == nil || p.config.MetadataFile == "" {
		return nil
	}
	if _, err := p.source.read(ctx); err != nil {
		return fmt.Errorf("PLOTGRES_SAML_METADATA_FILE: %w", err)
	}
	return nil
}

// Load asks for the metadata, so that mistakes are in the log before anyone signs in. A
// provider that is down does not stop the start, and is known by its last name. The metadata
// database must have its schema.
func (p *Provider) Load(ctx context.Context) {
	if p == nil {
		return
	}
	if err := p.source.recall(ctx); err != nil && ctx.Err() == nil {
		p.source.logger.LogAttrs(ctx, slog.LevelError, "the last name of the provider with SAML is unknown", slog.String("error", err.Error()))
	}
	_, _ = p.source.get(ctx, false) // It logs what is wrong.
}

// Run keeps the metadata current until ctx ends, and tries again if the provider was down at
// the start. So nobody who signs in has to wait for it.
func (p *Provider) Run(ctx context.Context) {
	if p == nil {
		return
	}
	ticker := time.NewTicker(refreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			p.source.refresh(ctx)
		case <-ctx.Done():
			return
		}
	}
}

// Methods describes the provider for the package auth.
func (p *Provider) Methods() []auth.Provider {
	if p == nil {
		return nil
	}
	return []auth.Provider{{
		ID: config.SAML, Name: p.config.Name, RedirectURL: p.acsURL.String(), Settings: p.config.Settings, Groups: p.config.Groups,
		EntityID: p.entityID, MetadataURL: p.metadataURL.String(), Problem: p.source.problem,
		Issuers: []auth.Issuer{{Domains: p.config.AllowedDomains, Current: func() string {
			if issuer := p.source.issuer.Load(); issuer != nil {
				return *issuer
			}
			return ""
		}}},
	}}
}

// service returns what the library needs for one sign-in. It never decrypts and signs
// nothing, so it has no key.
func (p *Provider) service(m *metadata) *saml.ServiceProvider {
	sp := &saml.ServiceProvider{
		EntityID: p.entityID, AcsURL: p.acsURL, MetadataURL: p.metadataURL,
		AuthnNameIDFormat:                saml.PersistentNameIDFormat,
		AssertionConsumerServiceBindings: []string{saml.HTTPPostBinding},
		MetadataOmitValidUntil:           true,
		RejectSHA1Signatures:             true,
		RejectUnknownConditions:          true,
		RejectExpiredIDPMetadata:         true,
	}
	if p.config.IDAttribute != "" {
		sp.AuthnNameIDFormat = saml.UnspecifiedNameIDFormat
	}
	if m != nil {
		sp.IDPMetadata = m.entity
	}
	return sp
}

// Service has the routes for signing in with SAML.
type Service struct {
	flows    *signin.Flows
	logger   *slog.Logger
	public   address.Public
	provider *Provider
	// remember notes that a request was answered, and reports whether it was the first time.
	remember func(ctx context.Context, request string) (first bool, err error)
	// bodyTimeout is a constant, except in tests.
	bodyTimeout time.Duration
	arrivals    arrivals
	// working is held while a sign-in is checked, renewing while it waits for new metadata,
	// and verifying while an answer is parsed.
	working, renewing, verifying chan struct{}
}

// New returns a Service. Without a provider, its routes find nothing.
func New(db *pgxpool.Pool, authentication *auth.Service, logger *slog.Logger, keys *secret.Keyring, public address.Public, provider *Provider) *Service {
	return &Service{
		flows: signin.NewFlows(authentication, logger, keys, public), logger: logger, public: public, provider: provider, remember: rememberIn(db),
		bodyTimeout: bodyTimeout,
		working:     make(chan struct{}, maxWorking), renewing: make(chan struct{}, maxRenewing), verifying: make(chan struct{}, maxVerifying),
	}
}

// Retention deletes the requests that were answered. They are refused for their age long
// before.
func Retention() retention.Rule {
	return retention.Rule{Name: "answers of SAML", Table: "plotgres.saml_answers", Time: "used_at", Days: 1}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	routes := []server.Route{
		{Method: http.MethodPost, Path: basePath, Access: server.Public, Handler: http.HandlerFunc(s.start)},
		{Method: http.MethodPost, Path: "/api/account/identities/" + config.SAML, Access: server.SignedIn, Handler: http.HandlerFunc(s.startAdding)},
		// The provider lets the browser send a form here, from its own site.
		{Method: http.MethodPost, Path: basePath + "/acs", Access: server.Public, Handler: http.HandlerFunc(s.receive), FormFromAnySite: true, MaxBody: maxBody, ErrorPage: s.refusalPage},
		{Method: http.MethodGet, Path: basePath + "/continue.js", Access: server.Public, Handler: http.HandlerFunc(sendScript)},
		// The page that comes next calls it.
		{Method: http.MethodPost, Path: basePath + "/complete", Access: server.Public, Handler: http.HandlerFunc(s.complete), MaxBody: maxBody},
		{Method: http.MethodGet, Path: basePath + "/metadata", Access: server.Public, Handler: http.HandlerFunc(s.sendMetadata)},
	}
	if s.provider == nil {
		for i := range routes {
			routes[i].Handler = http.HandlerFunc(s.missing)
			routes[i].MaxBody = 0
		}
	}
	return routes
}

func (s *Service) missing(w http.ResponseWriter, r *http.Request) {
	server.WriteFailure(w, r, s.logger, signin.ErrProviderNotFound)
}

func (s *Service) start(w http.ResponseWriter, r *http.Request) {
	if f, ok := s.flows.ReadStart(w, r); ok {
		s.begin(w, r, f)
	}
}

func (s *Service) startAdding(w http.ResponseWriter, r *http.Request) {
	if f, ok := s.flows.ReadAdding(w, r, true); ok {
		s.begin(w, r, f)
	}
}

func (s *Service) begin(w http.ResponseWriter, r *http.Request, f signin.Flow) {
	m, err := s.provider.source.get(r.Context(), false)
	if err != nil {
		s.flows.Fail(w, r, config.SAML, err)
		return
	}
	f.Prepare(config.SAML)
	address, err := s.provider.request(m, f)
	if err == nil {
		err = s.flows.Send(w, f, address)
	}
	if err != nil {
		s.flows.Fail(w, r, config.SAML, err)
	}
}

// requestID makes an ID out of the secret of a flow. An ID cannot start with a digit.
func requestID(f signin.Flow) string { return "plotgres-" + f.Nonce }

// request returns the address at the provider where the sign-in goes on. The request is not
// signed: what the provider answers goes to the registered address alone, and only the
// browser that has the flow can use it.
func (p *Provider) request(m *metadata, f signin.Flow) (string, error) {
	sp := p.service(m)
	request, err := sp.MakeAuthenticationRequest(m.signInURL, saml.HTTPRedirectBinding, saml.HTTPPostBinding)
	if err != nil {
		return "", fmt.Errorf("make the request: %w", err)
	}
	request.ID = requestID(f)
	if p.config.IDAttribute != "" {
		request.NameIDPolicy = nil // It is not used, so any will do.
	}
	address, err := request.Redirect(f.State, sp)
	if err != nil {
		return "", fmt.Errorf("make the request: %w", err)
	}
	return address.String(), nil
}

// body reads the body of a large request, which can be from anyone. If it is late or too
// large, it answers and returns false. The connection then ends, because the rest of the body
// could still come: never lift the time limit for it. net/http does that itself at the end of
// a body. The connection also ends if the content is wrong, unless the caller deletes the
// header Connection. The caller ends the arrival.
func (s *Service) body(w http.ResponseWriter, r *http.Request) (*arrival, bool) {
	connection := http.NewResponseController(w)
	// Tests have no connection, so it can fail there.
	_ = connection.SetReadDeadline(time.Now().Add(s.bodyTimeout))
	one := s.arrivals.start(server.ClientIP(r.Context()), func() {
		_ = connection.SetReadDeadline(time.Now())
		_ = connection.SetWriteDeadline(time.Now())
	})
	w.Header().Set("Connection", "close")
	content, err := io.ReadAll(r.Body)
	switch {
	case !s.arrivals.has(one):
		err = errBusy
	case errors.As(err, new(*http.MaxBytesError)):
		err = errTooLarge
	case errors.Is(err, os.ErrDeadlineExceeded):
		err = errTooSlow
	case err != nil:
		err = errUnreadable
	}
	if err != nil {
		s.refuse(w, r, err)
		return one, false
	}
	r.Body = io.NopCloser(bytes.NewReader(content))
	return one, true
}

func (s *Service) refuse(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errBusy) {
		w.Header().Set("Retry-After", "1")
	}
	server.WriteFailure(w, r, s.logger, err)
}

// receive takes the form of the provider. It comes from another site, so the browser sends
// no cookies with it, and nobody knows whom it is about. It is only handed back to the
// browser, whose next request is one of Plotgres itself. So nothing is trusted here.
func (s *Service) receive(w http.ResponseWriter, r *http.Request) {
	// Until the page is sent, which also waits for the client.
	one, ok := s.body(w, r)
	defer s.arrivals.end(one)
	if !ok {
		return
	}
	err := r.ParseForm()
	// Some providers break the lines. This is the only place where that is accepted.
	response, state := strings.Join(strings.Fields(r.PostForm.Get("SAMLResponse")), ""), r.PostForm.Get("RelayState")
	if err == nil {
		_, err = decode(response)
	}
	// So the page is never longer than what arrived.
	if err != nil || response == "" || len(state) > maxState || !isPlain(state) {
		s.refuse(w, r, errUnreadable)
		return
	}
	if !s.arrivals.has(one) {
		s.refuse(w, r, errBusy)
		return
	}
	// The connection ends here too: it can have to make room until the page is sent, and must
	// not carry another request by then.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, s.answerPage(response, state))
}

// decode reads the only form of base64 that is accepted: with padding, and without anything
// between the characters.
func decode(response string) ([]byte, error) {
	if strings.ContainsAny(response, "\r\n") { // The decoder would skip them.
		return nil, errors.New("the answer has line breaks in its base64")
	}
	document, err := base64.StdEncoding.DecodeString(response)
	if err != nil {
		return nil, errors.New("the answer is not in base64")
	}
	return document, nil
}

// isPlain reports whether text has only what a state of Plotgres can have.
func isPlain(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool {
		return (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z')
	})
}

//go:embed continue.js
var script []byte

func sendScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(script)
}

func (s *Service) sendMetadata(w http.ResponseWriter, r *http.Request) {
	encoded, err := xml.MarshalIndent(s.provider.service(nil).Metadata(), "", "  ")
	if err != nil {
		s.flows.Fail(w, r, config.SAML, err)
		return
	}
	w.Header().Set("Content-Type", "application/samlmetadata+xml")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(append([]byte(xml.Header), encoded...))
}

func (s *Service) complete(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Response string `json:"response"`
		State    string `json:"state"`
	}
	one, ok := s.body(w, r)
	// From here on nothing waits for the client, so it must not be stopped any more.
	stays := s.arrivals.end(one)
	if !ok {
		return
	}
	if !stays {
		s.refuse(w, r, errBusy)
		return
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	w.Header().Del("Connection")
	select {
	case s.working <- struct{}{}:
		defer func() { <-s.working }()
	default:
		s.refuse(w, r, errBusy)
		return
	}
	f, err := s.flows.Take(w, r, config.SAML, input.State)
	if err != nil {
		s.flows.Fail(w, r, config.SAML, err)
		return
	}
	s.flows.Finish(w, r, f, s.provider.config.Name, func(ctx context.Context) (auth.Person, error) {
		person, err := s.identify(ctx, f, input.Response)
		if err != nil {
			return auth.Person{}, s.flows.Explain(r, config.SAML, err)
		}
		return person, nil
	})
}

// identify checks an answer and returns whom it is about.
func (s *Service) identify(ctx context.Context, f signin.Flow, response string) (auth.Person, error) {
	document, err := decode(response)
	if err != nil {
		return auth.Person{}, fmt.Errorf("%w: %w", auth.ErrNotConfirmed, err)
	}
	var found outline
	if err := s.parsing(ctx, func() (err error) { found, err = inspect(document); return err }); ctx.Err() != nil {
		return auth.Person{}, ctx.Err()
	} else if err != nil {
		return auth.Person{}, fmt.Errorf("%w: %w", auth.ErrNotConfirmed, err)
	}
	if len(found.status) > 0 && found.status[0] != statusSuccess {
		if slices.Contains(found.status, statusAuthnFailed) || slices.Contains(found.status, statusRequestDenied) {
			s.flows.LogCancelled(ctx, config.SAML, fmt.Sprint(found.status))
			return auth.Person{}, signin.ErrCancelled
		}
		return auth.Person{}, fmt.Errorf("%w: the status is %q", errRefused, found.status)
	}
	if found.assertionID == "" {
		return auth.Person{}, fmt.Errorf("%w: the answer has no assertion", auth.ErrNotConfirmed)
	}
	m, err := s.provider.source.get(ctx, false)
	if err != nil {
		return auth.Person{}, err
	}
	assertion, err := s.verify(ctx, m, f, document)
	if errors.Is(err, saml.ErrInvalidSignature) {
		// The provider can have a new certificate.
		select {
		case s.renewing <- struct{}{}:
		default:
			return auth.Person{}, errBusy
		}
		renewed, renewErr := s.provider.source.get(ctx, true)
		<-s.renewing
		if renewErr == nil && renewed != m {
			assertion, err = s.verify(ctx, renewed, f, document)
		}
	}
	if err != nil {
		return auth.Person{}, err
	}
	if assertion.ID != found.assertionID {
		return auth.Person{}, fmt.Errorf("%w: another assertion was verified than the one of the answer", auth.ErrNotConfirmed)
	}
	person, err := s.provider.person(assertion)
	if err == nil && person.Groups != nil && person.Groups.Problem != "" {
		s.flows.LogGroups(ctx, config.SAML, fmt.Errorf("the attribute %q: %s. The provider sends %q", s.provider.config.Groups.Source, person.Groups.Problem, readAttributes(assertion).names()))
	}
	return person, err
}

// parsing runs work that takes much memory, when few others do. Never wait for the provider
// in it.
func (s *Service) parsing(ctx context.Context, work func() error) error {
	select {
	case s.verifying <- struct{}{}:
		defer func() { <-s.verifying }()
		return work()
	case <-ctx.Done():
		return ctx.Err()
	}
}

// verify returns the assertion of an answer, read from the bytes that the signature covers.
// The library checks signature, issuer, audience, recipient, destination, times and the
// request that is answered.
func (s *Service) verify(ctx context.Context, m *metadata, f signin.Flow, document []byte) (*saml.Assertion, error) {
	sp := s.provider.service(m)
	used := &once{remember: func() (bool, error) { return s.remember(ctx, requestID(f)) }}
	sp.ReplayCache = used
	var assertion *saml.Assertion
	err := s.parsing(ctx, func() (err error) {
		assertion, err = sp.ParseXMLResponse(document, []string{requestID(f)}, s.provider.acsURL)
		return err
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if used.err != nil {
		return nil, used.err
	}
	if invalid := new(saml.InvalidResponseError); errors.As(err, &invalid) {
		// Its own text says nothing, and it has the whole answer.
		return nil, fmt.Errorf("%w: %w", auth.ErrNotConfirmed, invalid.PrivateErr)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", auth.ErrNotConfirmed, err)
	}
	return assertion, nil
}
