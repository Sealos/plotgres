// Package openid signs people in through identity providers that speak OpenID Connect.
// It finds out who someone is. Which account they get is decided by the package auth.
package openid

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/signin"
)

// Service has the routes for signing in through a provider.
type Service struct {
	flows     *signin.Flows
	logger    *slog.Logger
	public    address.Public
	providers map[string]*provider
	clients   map[string]*http.Client
}

// New returns a Service. Without providers, its routes find nothing.
func New(authentication *auth.Service, logger *slog.Logger, keys *secret.Keyring, dialer *pgdial.Dialer, public address.Public, providers ProviderList) *Service {
	s := &Service{
		flows: signin.NewFlows(authentication, logger, keys, public), logger: logger, public: public,
		providers: map[string]*provider{}, clients: map[string]*http.Client{},
	}
	for _, p := range providers {
		s.providers[p.ID] = p
		// The operator named the provider, which is as good as listing its hosts.
		s.clients[p.ID] = signin.NewClient(dialer.Allowing(p.hosts...).Dial, p.entrance.url)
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

// answer is what the provider added to the address of the page.
type answer struct {
	Code   string `json:"code"`
	State  string `json:"state"`
	Issuer string `json:"iss"`
	Error  string `json:"error"`
}

func (s *Service) start(w http.ResponseWriter, r *http.Request) {
	if f, ok := s.flows.ReadStart(w, r); ok {
		s.begin(w, r, f)
	}
}

func (s *Service) startAdding(w http.ResponseWriter, r *http.Request) {
	if f, ok := s.flows.ReadAdding(w, r, s.providers[r.PathValue("provider")] != nil); ok {
		s.begin(w, r, f)
	}
}

func (s *Service) begin(w http.ResponseWriter, r *http.Request, f signin.Flow) {
	p := s.providers[r.PathValue("provider")]
	if p == nil {
		server.WriteFailure(w, r, s.logger, signin.ErrProviderNotFound)
		return
	}
	ctx := s.withClient(r.Context(), p)
	client, _, err := p.oauth(ctx, s.public)
	if err != nil {
		s.flows.Fail(w, r, p.ID, err)
		return
	}
	f.Prepare(p.ID)
	f.Verifier = oauth2.GenerateVerifier()
	options := []oauth2.AuthCodeOption{oidc.Nonce(f.Nonce), oauth2.S256ChallengeOption(f.Verifier)}
	if p.choose {
		options = append(options, oauth2.SetAuthURLParam("prompt", "select_account"))
	}
	if err := s.flows.Send(w, f, client.AuthCodeURL(f.State, options...)); err != nil {
		s.flows.Fail(w, r, p.ID, err)
	}
}

func (s *Service) complete(w http.ResponseWriter, r *http.Request) {
	var input answer
	if !s.flows.ReadPublic(w, r, &input) {
		return
	}
	p := s.providers[r.PathValue("provider")]
	if p == nil {
		server.WriteFailure(w, r, s.logger, signin.ErrProviderNotFound)
		return
	}
	f, err := s.flows.Take(w, r, p.ID, input.State)
	if err != nil {
		s.flows.Fail(w, r, p.ID, err)
		return
	}
	if input.Error != "" || input.Code == "" {
		s.flows.LogCancelled(r.Context(), p.ID, input.Error)
		s.flows.Fail(w, r, p.ID, signin.ErrCancelled)
		return
	}
	s.flows.Finish(w, r, f, p.Name, func(ctx context.Context) (auth.Person, error) {
		person, err := p.identify(s.withClient(ctx, p), s.public, f, input, asker{
			client:  s.clients[p.ID],
			mapped:  func(ctx context.Context) ([]string, error) { return s.flows.MappedGroups(ctx, p.ID) },
			explain: func(why error) { s.flows.LogGroups(ctx, p.ID, why) },
		})
		if err != nil {
			return auth.Person{}, s.flows.Explain(r, p.ID, err)
		}
		return person, nil
	})
}

func (s *Service) withClient(ctx context.Context, p *provider) context.Context {
	return oidc.ClientContext(ctx, s.clients[p.ID])
}
