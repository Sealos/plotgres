package openid

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/signin"
)

const (
	googleIssuer    = "https://accounts.google.com"
	microsoftIssuer = "https://login.microsoftonline.com"

	// metadataLifetime is how long the addresses and keys of a provider are kept. A key
	// that it withdrew is refused after this time at the latest. A new one is found at once.
	metadataLifetime = time.Hour
	// retryDelay keeps strangers from making the server ask a broken provider all the time.
	retryDelay = 5 * time.Second
)

// ProviderList are the configured providers.
type ProviderList []*provider

// provider is one identity provider. What differs between them is data and the function
// person.
type provider struct {
	config.OpenIDProvider
	// entrance has the addresses where people sign in and codes are exchanged.
	entrance *issuer
	// issuers are whose tokens are accepted. It is only the entrance, except for several
	// tenants of Microsoft, which share an entrance that issues nothing itself.
	issuers []*issuer
	// choose asks people which account they want. Otherwise the provider takes the one that
	// they use there now, and nobody could change it.
	choose bool
	// person applies the rules of the provider to a verified token.
	person func(p *provider, c claims) (signin.Proof, error)
	// hosts are where the server has to connect to.
	hosts []string
	// graph is the address of Microsoft Graph if groups are read from there, or empty.
	graph string
}

// Providers prepares the configured providers. It sends no requests.
func Providers(configured []config.OpenIDProvider) ProviderList {
	var list ProviderList
	for _, c := range configured {
		list = append(list, newProvider(c, googleIssuer, microsoftIssuer))
	}
	return list
}

// newProvider takes the addresses of Google and Microsoft from the tests.
func newProvider(c config.OpenIDProvider, google, microsoft string) *provider {
	p := &provider{OpenIDProvider: c}
	switch c.ID {
	case config.Google:
		p.entrance = newIssuer(google)
		p.issuers = []*issuer{p.entrance}
		p.choose, p.person = true, googlePerson
		p.hosts = []string{"accounts.google.com", "oauth2.googleapis.com", "www.googleapis.com"}
	case config.Microsoft:
		for _, tenant := range c.Tenants {
			p.issuers = append(p.issuers, newIssuer(microsoft+"/"+tenant+"/v2.0"))
		}
		p.entrance = p.issuers[0]
		if len(p.issuers) > 1 {
			shared := "organizations"
			if slices.Contains(c.Tenants, config.PersonalTenant) {
				shared = "common"
			}
			p.entrance = newIssuer(microsoft + "/" + shared + "/v2.0")
			p.entrance.shared = true
		}
		p.choose, p.person = true, microsoftPerson
		p.hosts = []string{"login.microsoftonline.com"}
		if c.Groups.Source == config.MicrosoftGroups {
			p.graph = graphURL
			p.hosts = append(p.hosts, signin.HostOf(graphURL))
		}
	default:
		p.entrance = newIssuer(c.Issuer)
		p.issuers = []*issuer{p.entrance}
		p.person = openIDPerson
		p.hosts = []string{signin.HostOf(c.Issuer)}
	}
	return p
}

// Methods describes the providers for the package auth.
func (l ProviderList) Methods(public address.Public) []auth.Provider {
	var providers []auth.Provider
	for _, p := range l {
		method := auth.Provider{ID: p.ID, Name: p.Name, RedirectURL: redirectURL(public, p.ID), Settings: p.Settings, Groups: p.Groups}
		for i, issuer := range p.issuers {
			domains := p.AllowedDomains
			if p.ID == config.Microsoft && p.Tenants[i] == config.PersonalTenant {
				domains = nil // See microsoftPerson.
			}
			method.Issuers = append(method.Issuers, auth.Issuer{URL: issuer.url, Domains: domains})
		}
		providers = append(providers, method)
	}
	return providers
}

// redirectURL never depends on a request, whose Host header anyone can choose.
func redirectURL(public address.Public, id string) string {
	return public.To("/sign-in/" + id + "/callback")
}

// claims are what the rules look at.
type claims struct {
	Email string `json:"email"`
	// EmailVerified is nil if the provider does not say it.
	EmailVerified   *truth `json:"email_verified"`
	Name            string `json:"name"`
	AuthorizedParty string `json:"azp"`
	// HostedDomain is the organization of a Google account.
	HostedDomain string `json:"hd"`
	// Tenant and DomainVerified are from Microsoft. The second one says that the email is
	// confirmed: by the tenant, which owns its domain, or for a guest by a personal account,
	// by Google or by a code that was sent there.
	Tenant         string `json:"tid"`
	DomainVerified truth  `json:"xms_edov"`
}

// truth is a boolean that some providers write as a text or a number. Anything else is false.
type truth bool

func (t *truth) UnmarshalJSON(value []byte) error {
	*t = truth(slices.Contains([]string{`true`, `"true"`, `1`, `"1"`}, string(value)))
	return nil
}

func (c claims) emailVerified() bool { return c.EmailVerified != nil && bool(*c.EmailVerified) }

func openIDPerson(p *provider, c claims) (signin.Proof, error) {
	return signin.Vouch(p.AllowedDomains, c.Email, c.emailVerified())
}

// googlePerson goes by the organization of the account. An account with the email of a
// domain can also be a private one that somebody made with this address.
func googlePerson(p *provider, c claims) (signin.Proof, error) {
	domain := signin.LowerASCII(c.HostedDomain)
	if len(p.AllowedDomains) == 0 {
		return signin.Proof{Domain: domain}, nil
	}
	if !slices.Contains(p.AllowedDomains, domain) {
		return signin.Proof{}, fmt.Errorf("%w: the account does not belong to a domain in the list", auth.ErrNotAllowed)
	}
	// An organization can have domains that are not in the list.
	if !c.emailVerified() || !slices.Contains(p.AllowedDomains, signin.DomainOf(c.Email)) {
		return signin.Proof{Domain: domain}, nil
	}
	return signin.Proof{Email: c.Email, Domain: domain, MayConnect: true}, nil
}

// microsoftPerson believes an email only if Microsoft says that it is confirmed. Otherwise
// an administrator of any tenant could write the address of someone else. Guests of a tenant
// have confirmed addresses of anywhere, so without a list the email connects nobody to an
// account that exists. The email of a personal account proves nothing about today, and
// whoever lists consumers lets them in without one.
func microsoftPerson(p *provider, c claims) (signin.Proof, error) {
	if c.Tenant == config.PersonalTenant {
		return signin.Proof{}, nil
	}
	if !c.DomainVerified {
		if len(p.AllowedDomains) == 0 {
			return signin.Proof{}, nil
		}
		return signin.Proof{}, fmt.Errorf("%w: Microsoft does not say that the email is verified. The app registration needs the claims email and xms_edov", auth.ErrNotAllowed)
	}
	domain := signin.DomainOf(c.Email)
	if len(p.AllowedDomains) > 0 && !slices.Contains(p.AllowedDomains, domain) {
		return signin.Proof{}, fmt.Errorf("%w: the domain of the email is not in the list", auth.ErrNotAllowed)
	}
	return signin.Proof{Email: c.Email, Domain: domain, MayConnect: len(p.AllowedDomains) > 0}, nil
}

// issuer is an address that issues tokens, with what it says about itself.
type issuer struct {
	url string
	// shared is an entrance for several tenants, whose name for itself is a template.
	shared bool

	turn    chan struct{} // held while looking at the fields below
	found   *oidc.Provider
	err     error
	expires time.Time
}

func newIssuer(url string) *issuer { return &issuer{url: url, turn: make(chan struct{}, 1)} }

// discover returns the addresses and keys of the issuer. ctx has the HTTP client.
func (i *issuer) discover(ctx context.Context) (*oidc.Provider, error) {
	select {
	case i.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-i.turn }()
	if time.Now().Before(i.expires) {
		return i.found, i.err
	}
	// Whoever waits for the same answer must not lose it because the first one left.
	request := context.WithoutCancel(ctx)
	if i.shared {
		request = oidc.InsecureIssuerURLContext(request, i.url) // Its tokens are never accepted.
	}
	i.found, i.err = oidc.NewProvider(request, i.url)
	i.expires = time.Now().Add(metadataLifetime)
	if i.err != nil {
		i.err = fmt.Errorf("ask %s for its addresses: %w", i.url, i.err)
		i.expires = time.Now().Add(retryDelay)
	}
	return i.found, i.err
}

// oauth returns how to talk to the provider.
func (p *provider) oauth(ctx context.Context, public address.Public) (*oauth2.Config, metadata, error) {
	found, err := p.entrance.discover(ctx)
	if err != nil {
		return nil, metadata{}, err
	}
	var m metadata
	if err := found.Claims(&m); err != nil {
		return nil, metadata{}, fmt.Errorf("read what %s says about itself: %w", p.entrance.url, err)
	}
	endpoint := found.Endpoint()
	// The browser goes to this one, so it could otherwise be a script.
	if err := signin.CheckAddress(endpoint.AuthURL, p.entrance.url); err != nil {
		return nil, metadata{}, err
	}
	// Trying both would send the code twice. The list says what the provider can do, and not
	// what this client is registered for, which is client_secret_basic unless someone chose.
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	if slices.Contains(m.ClientAuthentication, clientSecretPost) && !slices.Contains(m.ClientAuthentication, clientSecretBasic) {
		endpoint.AuthStyle = oauth2.AuthStyleInParams
	}
	scopes := []string{oidc.ScopeOpenID, "email", "profile"}
	if p.graph != "" {
		scopes = append(scopes, graphScope)
	}
	if p.Groups.Scope != "" {
		scopes = append(scopes, p.Groups.Scope)
	}
	return &oauth2.Config{
		ClientID: p.ClientID, ClientSecret: string(p.ClientSecret.Reveal()), Endpoint: endpoint,
		RedirectURL: redirectURL(public, p.ID), Scopes: scopes,
	}, m, nil
}

const (
	clientSecretBasic = "client_secret_basic"
	clientSecretPost  = "client_secret_post"
)

// metadata is what the library does not read.
type metadata struct {
	ClientAuthentication []string `json:"token_endpoint_auth_methods_supported"`
	NamesIssuer          bool     `json:"authorization_response_iss_parameter_supported"`
}

// checkResponseIssuer refuses an answer that another provider sent. Each provider also has
// its own address for answers.
func (p *provider) checkResponseIssuer(m metadata, named string) error {
	if named == "" && !m.NamesIssuer {
		return nil
	}
	if !slices.ContainsFunc(p.issuers, func(i *issuer) bool { return i.url == named }) {
		return fmt.Errorf("%w: the answer is from another issuer", auth.ErrNotConfirmed)
	}
	return nil
}

// asker is what identify needs to find the groups of a person.
type asker struct {
	client *http.Client
	// mapped returns the groups that give something.
	mapped func(context.Context) ([]string, error)
	// explain logs why groups could not be read.
	explain func(error)
}

// identify exchanges a code and returns whom the token is about.
func (p *provider) identify(ctx context.Context, public address.Public, f signin.Flow, answer answer, ask asker) (auth.Person, error) {
	client, m, err := p.oauth(ctx, public)
	if err != nil {
		return auth.Person{}, err
	}
	if err := p.checkResponseIssuer(m, answer.Issuer); err != nil {
		return auth.Person{}, err
	}
	token, err := client.Exchange(ctx, answer.Code, oauth2.VerifierOption(f.Verifier))
	if refused := new(oauth2.RetrieveError); errors.As(err, &refused) {
		// Its text has the whole answer.
		cause := fmt.Errorf("the provider refused the code: status %d, error %q", refused.Response.StatusCode, signin.Brief(refused.ErrorCode))
		if refused.ErrorCode == "invalid_client" {
			method := clientSecretBasic
			if client.Endpoint.AuthStyle == oauth2.AuthStyleInParams {
				method = clientSecretPost
			}
			return auth.Person{}, fmt.Errorf("%w. Check the client ID and the client secret, which can have expired, "+
				"and that the client is registered at the provider with the authentication method %s", cause, method)
		}
		if refused.ErrorCode != "invalid_grant" {
			return auth.Person{}, cause // Such as a wrong secret, which is not the fault of the person.
		}
		return auth.Person{}, fmt.Errorf("%w: %w", auth.ErrNotConfirmed, cause)
	}
	if err != nil {
		return auth.Person{}, fmt.Errorf("exchange the code: %w", err)
	}
	raw, _ := token.Extra("id_token").(string)
	idToken, source, err := p.verify(ctx, raw)
	if err != nil {
		return auth.Person{}, err
	}
	if !signin.Same(idToken.Nonce, f.Nonce) {
		return auth.Person{}, fmt.Errorf("%w: the token has another nonce", auth.ErrNotConfirmed)
	}
	var c claims
	if err := idToken.Claims(&c); err != nil {
		return auth.Person{}, fmt.Errorf("%w: %w", auth.ErrNotConfirmed, err)
	}
	if c.AuthorizedParty != "" && c.AuthorizedParty != p.ClientID || c.AuthorizedParty == "" && len(idToken.Audience) > 1 {
		return auth.Person{}, fmt.Errorf("%w: the token is for another client", auth.ErrNotConfirmed)
	}
	if idToken.Subject == "" || len(idToken.Subject) > 255 {
		return auth.Person{}, fmt.Errorf("%w: the token has no usable subject", auth.ErrNotConfirmed)
	}
	userInfo := sync.OnceValues(func() (*oidc.UserInfo, error) { return readUserInfo(ctx, source, token, idToken.Subject) })
	if (c.Email == "" || c.EmailVerified == nil) && p.ID == config.OpenID && len(p.AllowedDomains) > 0 {
		if err := addUserInfo(userInfo, &c); err != nil {
			return auth.Person{}, err
		}
	}
	shown, err := p.person(p, c)
	if err != nil {
		return auth.Person{}, err
	}
	groups, err := p.groupsOf(ctx, idToken, token, userInfo, ask)
	if err != nil {
		return auth.Person{}, err
	}
	// The issuer as it is configured: Google can leave out https:// in its tokens.
	return auth.Person{
		ProviderID: p.ID, Groups: groups,
		Issuer: source.url, Subject: idToken.Subject, Name: c.Name, NewRole: server.Role(p.DefaultRole),
		Email: shown.Email, Domain: shown.Domain, MayConnect: shown.MayConnect,
	}, nil
}

// verify checks signature, issuer, audience and time.
func (p *provider) verify(ctx context.Context, raw string) (*oidc.IDToken, *issuer, error) {
	source := p.issuers[0]
	if len(p.issuers) > 1 {
		// Each tenant is checked with its own name and keys. This only finds out which one
		// to ask: the token has to pass there.
		claimed := claimedIssuer(raw)
		i := slices.IndexFunc(p.issuers, func(i *issuer) bool { return i.url == claimed })
		if i < 0 {
			return nil, nil, fmt.Errorf("%w: the tenant is not in the list", auth.ErrNotAllowed)
		}
		source = p.issuers[i]
	}
	found, err := source.discover(ctx)
	if err != nil {
		return nil, nil, err
	}
	token, err := found.Verifier(&oidc.Config{ClientID: p.ClientID}).Verify(ctx, raw)
	// The library has no type for this error. The person cannot help that the keys do not arrive.
	if err != nil && strings.Contains(err.Error(), "fetching keys") {
		return nil, nil, fmt.Errorf("verify the token: %w", err)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", auth.ErrNotConfirmed, err)
	}
	return token, source, nil
}

func claimedIssuer(token string) string {
	_, rest, _ := strings.Cut(token, ".")
	payload, _, _ := strings.Cut(rest, ".")
	decoded, _ := base64.RawURLEncoding.DecodeString(payload)
	var c struct {
		Issuer string `json:"iss"`
	}
	_ = json.Unmarshal(decoded, &c)
	return c.Issuer
}

// groupsOf returns nil if groups are not read. That they are not known is no error: the person
// can sign in all the same.
func (p *provider) groupsOf(ctx context.Context, idToken *oidc.IDToken, token *oauth2.Token, userInfo func() (*oidc.UserInfo, error), ask asker) (*auth.Groups, error) {
	if p.Groups.Source == "" {
		return nil, nil
	}
	var from sources
	if err := idToken.Claims(&from.token); err != nil {
		return nil, fmt.Errorf("%w: %w", auth.ErrNotConfirmed, err)
	}
	if p.ID == config.OpenID {
		from.userInfo = func() (claims map[string]json.RawMessage, err error) {
			info, err := userInfo()
			if err != nil || info == nil {
				return nil, err
			}
			err = info.Claims(&claims)
			return claims, err
		}
	}
	if p.graph != "" {
		from.graph = func() ([]string, error) {
			mapped, err := ask.mapped(ctx)
			if err != nil {
				return nil, err
			}
			// One that is no identifier makes Microsoft refuse all of them.
			mapped = slices.DeleteFunc(mapped, func(name string) bool { return p.Groups.CheckGroup(name) != nil })
			return groupsAtGraph(ctx, ask.client, p.graph, token, mapped)
		}
	}
	found := readGroups(p.Groups.Source, from)
	if found.why != nil {
		ask.explain(found.why)
	}
	return &auth.Groups{At: idToken.IssuedAt, Names: found.names, Partial: found.partial, Problem: found.problem}, nil
}

// readUserInfo asks for what some providers leave out of the token. It returns nil if the provider
// has nothing like that.
func readUserInfo(ctx context.Context, source *issuer, token *oauth2.Token, subject string) (*oidc.UserInfo, error) {
	found, err := source.discover(ctx)
	if err != nil {
		return nil, err
	}
	if found.UserInfoEndpoint() == "" {
		return nil, nil
	}
	info, err := found.UserInfo(ctx, oauth2.StaticTokenSource(token))
	if err != nil {
		return nil, fmt.Errorf("ask for the details of the person: %w", err)
	}
	if info.Subject != subject {
		return nil, fmt.Errorf("%w: the details are about someone else", auth.ErrNotConfirmed)
	}
	return info, nil
}

func addUserInfo(userInfo func() (*oidc.UserInfo, error), c *claims) error {
	info, err := userInfo()
	if err != nil || info == nil {
		return err
	}
	// Both from the same answer, because the token can have another address.
	if info.Email != "" {
		verified := truth(info.EmailVerified)
		c.Email, c.EmailVerified = info.Email, &verified
	}
	if c.Name == "" {
		var more struct {
			Name string `json:"name"`
		}
		_ = info.Claims(&more)
		c.Name = more.Name
	}
	return nil
}
