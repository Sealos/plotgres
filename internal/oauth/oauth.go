// Package oauth is the part of OAuth 2.1 with which an application connects to the MCP server: what it may ask for,
// who it is, and what the server says about itself. It stores nothing and knows no people: package tokens does that.
// docs/adr/0034-sign-in-for-applications.md has the reasons for every rule.
package oauth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	// AuthorizePath is the page of the web app where people agree.
	AuthorizePath = "/connect"
	// TokenPath is where an application fetches tokens.
	TokenPath = "/api/oauth/token" //nolint:gosec // An address, and no token.
	// ServerPath is where the description of the authorization server is.
	ServerPath = "/.well-known/oauth-authorization-server"
	// resourcePrefix is what comes before the path of a resource, for its description.
	resourcePrefix = "/.well-known/oauth-protected-resource"
)

// maxQuery is the longest request. That of an application has less than 1 KB, and most of it is state.
const maxQuery = 4 << 10

// Site is where people open Plotgres, with the path of the MCP server. The issuer is the whole address of Plotgres.
type Site struct {
	Public  address.Public
	MCPPath string
}

// Resource is the address of the MCP server, for which every token is.
func (s Site) Resource() string { return s.Public.To(s.MCPPath) }

// ResourcePath is where its description is, without that of Plotgres itself: package server finds it.
func (s Site) ResourcePath() string { return resourcePrefix + s.MCPPath }

// ResourceMetadata is the address of its description. The standard puts the name of the description before the whole path.
func (s Site) ResourceMetadata() string {
	return string(s.Public.Origin()) + resourcePrefix + s.Public.Path() + s.MCPPath
}

// ResourceMetadata is the description of the MCP server, see RFC 9728.
type ResourceMetadata struct {
	Resource             string         `json:"resource"`
	AuthorizationServers []string       `json:"authorization_servers"`
	ScopesSupported      []server.Scope `json:"scopes_supported"`
	BearerMethods        []string       `json:"bearer_methods_supported"`
	ResourceName         string         `json:"resource_name"`
}

// DescribeResource returns the description of the MCP server.
func (s Site) DescribeResource() ResourceMetadata {
	return ResourceMetadata{s.Resource(), []string{s.Public.String()}, server.Scopes, []string{"header"}, "Plotgres"}
}

// ServerMetadata is the description of what gives out tokens, see RFC 8414.
type ServerMetadata struct {
	Issuer                string         `json:"issuer"`
	AuthorizationEndpoint string         `json:"authorization_endpoint"`
	TokenEndpoint         string         `json:"token_endpoint"`
	ScopesSupported       []server.Scope `json:"scopes_supported"`
	ResponseTypes         []string       `json:"response_types_supported"`
	ResponseModes         []string       `json:"response_modes_supported"`
	GrantTypes            []string       `json:"grant_types_supported"`
	AuthMethods           []string       `json:"token_endpoint_auth_methods_supported"`
	ChallengeMethods      []string       `json:"code_challenge_methods_supported"`
	// ClientDocuments is for draft-ietf-oauth-client-id-metadata-document.
	ClientDocuments bool `json:"client_id_metadata_document_supported"`
	// NamesIssuer is for RFC 9207: every answer has the parameter iss.
	NamesIssuer bool `json:"authorization_response_iss_parameter_supported"`
}

// DescribeServer returns the description of the authorization server.
func (s Site) DescribeServer() ServerMetadata {
	return ServerMetadata{
		Issuer: s.Public.String(), AuthorizationEndpoint: s.Public.To(AuthorizePath), TokenEndpoint: s.Public.To(TokenPath), ScopesSupported: server.Scopes,
		ResponseTypes: []string{"code"}, ResponseModes: []string{"query"}, GrantTypes: []string{"authorization_code", "refresh_token"},
		AuthMethods: []string{"none"}, ChallengeMethods: []string{"S256"}, ClientDocuments: true, NamesIssuer: true,
	}
}

// Error is one that the standard has a code for. The description is for whoever builds the application.
type Error struct{ Code, Description string }

func (e *Error) Error() string { return e.Description }

// Request is what an application asks for.
type Request struct {
	ClientID, RedirectURI, State string
	// Challenge is the hash of what the application has to send with the code.
	Challenge string
	Scopes    []server.Scope
	// Problem is what is wrong apart from the client and the redirect. It can be told to the application, once these
	// two are known to be right.
	Problem *Error
}

// ReadRequest reads the query of the page where people agree. The error is about what makes it impossible to answer
// the application.
func ReadRequest(query string, site Site) (r Request, err error) {
	values, err := url.ParseQuery(query)
	if err != nil || len(query) > maxQuery {
		return r, errUnreadable
	}
	for name, all := range values {
		if len(all) > 1 {
			return r, server.Invalid("invalid_request", "The application sent "+quoted(name)+" more than once.")
		}
	}
	r = Request{ClientID: values.Get("client_id"), RedirectURI: values.Get("redirect_uri"), State: values.Get("state"), Challenge: values.Get("code_challenge")}
	if r.ClientID == "" || r.RedirectURI == "" {
		return r, errUnreadable
	}
	r.Scopes, r.Problem = readScopes(values.Get("scope"))
	switch {
	case values.Get("response_type") != "code":
		r.Problem = &Error{"unsupported_response_type", "The response_type must be code."}
	case values.Get("code_challenge_method") != "S256" || !challengeForm.MatchString(r.Challenge):
		r.Problem = &Error{"invalid_request", "PKCE is required, with the code_challenge_method S256."}
	case values.Get("response_mode") != "" && values.Get("response_mode") != "query":
		r.Problem = &Error{"invalid_request", "The response_mode must be query."}
	case !site.isResource(values.Get("resource")):
		r.Problem = &Error{"invalid_target", "The resource must be " + site.Resource() + "."}
	}
	return r, nil
}

var errUnreadable = server.Invalid("invalid_request", "This address is not one that an application makes. Start again in the application.")

// quoted shortens a name that somebody else chose.
func quoted(name string) string {
	return "“" + strings.ToValidUTF8(name[:min(len(name), 40)], "") + "”"
}

// readScopes leaves out what is not known here, such as offline_access. Whoever asks for nothing can get anything.
func readScopes(value string) ([]server.Scope, *Error) {
	asked := strings.Fields(value)
	if len(asked) == 0 {
		return server.Scopes, nil
	}
	known := []server.Scope{}
	for _, scope := range server.Scopes {
		if slices.Contains(asked, string(scope)) {
			known = append(known, scope)
		}
	}
	if len(known) == 0 {
		return nil, &Error{"invalid_scope", "None of these scopes is known. There are " + server.JoinScopes(server.Scopes, ", ") + "."}
	}
	return known, nil
}

// isResource compares an address with that of the MCP server. Upper case makes no difference in the host.
func (s Site) isResource(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	parsed.Host = strings.ToLower(parsed.Host)
	return parsed.String() == s.Resource()
}

// SameResource reports whether the resource of a request for tokens is the MCP server. Nothing is also right there,
// because the code and the refresh token are for nothing else.
func (s Site) SameResource(value string) bool { return value == "" || s.isResource(value) }

// Answer returns the address with which the browser goes back to the application, with a code.
func (r Request) Answer(site Site, code string) string {
	return r.answer(site, url.Values{"code": {code}})
}

func (r Request) answer(site Site, added url.Values) string {
	target, err := url.Parse(r.RedirectURI)
	if err != nil {
		return "" // It was checked before.
	}
	added.Set("iss", site.Public.String())
	if r.State != "" {
		added.Set("state", r.State)
	}
	if target.RawQuery != "" {
		target.RawQuery += "&"
	}
	target.RawQuery += added.Encode()
	return target.String()
}

// Refusal is Answer for an error.
func (r Request) Refusal(site Site, err *Error) string {
	return r.answer(site, url.Values{"error": {err.Code}, "error_description": {err.Description}})
}

var (
	// challengeForm is the SHA-256 of something in base64url, without padding.
	challengeForm = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	verifierForm  = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
)

// Proves reports whether a verifier belongs to the challenge of the request, see RFC 7636.
func Proves(verifier, challenge string) bool {
	hash := sha256.Sum256([]byte(verifier))
	return verifierForm.MatchString(verifier) && subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(hash[:])), []byte(challenge)) == 1
}
