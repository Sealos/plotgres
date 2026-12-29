package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/address"
)

// Scope is something that a token may be used for. It only takes away from what the person, or
// the role and the access levels of a service token, allow.
type Scope string

// The values are the ones stored in the metadata database, and what people of the API see.
const (
	// ScopeReadLibrary is for finding, reading and running questions and dashboards.
	ScopeReadLibrary Scope = "library:read"
	// ScopeWriteLibrary is for making and changing them. What reads other data than before also needs ScopeRunSQL.
	ScopeWriteLibrary Scope = "library:write"
	// ScopeReadSchema is for the tables and columns that a connection can read.
	ScopeReadSchema Scope = "schema:read"
	// ScopeRunSQL is for asking the databases anything, in SQL or with the builder.
	ScopeRunSQL Scope = "sql:run"
	// ScopeSchedule is for schedules of questions and one's own alerts. They go on when the token has ended, which
	// nothing else does that a token makes.
	ScopeSchedule Scope = "schedule:write"

	// ScopeWriteFiles is for applying files with questions, dashboards, folders and events. Unlike ScopeWriteLibrary, it
	// also changes what people outside see. ADR 55 has the reasons.
	ScopeWriteFiles Scope = "files:write"
	// ScopeReadAdministration and ScopeWriteAdministration are for files with connections, groups and users. Only
	// administrators can make a token with one. See access.RequireAdministratorFor.
	ScopeReadAdministration  Scope = "admin:read"
	ScopeWriteAdministration Scope = "admin:write"
)

// Scopes are those of the public API and the MCP server.
var Scopes = []Scope{ScopeReadLibrary, ScopeWriteLibrary, ScopeReadSchema, ScopeRunSQL, ScopeSchedule}

// FileScopes are only for the commands that export and apply files. Neither a service token nor an application gets one.
var FileScopes = []Scope{ScopeWriteFiles, ScopeReadAdministration, ScopeWriteAdministration}

// Valid reports whether s is one of the scopes.
func (s Scope) Valid() bool { return slices.Contains(Scopes, s) || slices.Contains(FileScopes, s) }

// Administers reports whether only an administrator can give a token this scope.
func (s Scope) Administers() bool {
	return s == ScopeReadAdministration || s == ScopeWriteAdministration
}

// Token is an access token for the public API.
type Token struct {
	ID     string
	Name   string
	Scopes []Scope
	// Service is whether it belongs to the instance and to no person.
	Service bool
	// AlwaysOn is whether the settings of the server allow tokens, whatever an administrator
	// chose in Plotgres.
	AlwaysOn bool
	// NeedsMCP is whether the request came through the MCP server, so that it also ends when an
	// administrator turns that off. It is false if the settings of the server allow it.
	NeedsMCP bool
	// SignInDays is for how many days after a sign-in the token of somebody without a password, or with something
	// from groups, works, if the
	// settings of the server say so. 0 is for ever. It is nil if an administrator chooses that in Plotgres.
	SignInDays *int
	// PasswordsOff is whether nobody can sign in with a password, so that nobody counts as having one.
	PasswordsOff bool
	// Application is the host of the application that got the token when its person signed in. It is empty for a
	// token that somebody made. Such a token works only on routes with Route.ForApplications.
	Application string
	// ApplicationAlwaysOn is whether the settings of the server allow that host, whatever an administrator chose.
	ApplicationAlwaysOn bool
}

// Has reports whether the token has a scope.
func (t Token) Has(scope Scope) bool { return slices.Contains(t.Scopes, scope) }

// IsService reports whether the user is a service token, so that there is no person.
func (u User) IsService() bool { return u.Token != nil && u.Token.Service }

// PersonID is the identifier of the person, for what refers to people. It is nil for a service
// token.
func (u User) PersonID() *string {
	if u.IsService() {
		return nil
	}
	return &u.ID
}

// CurrentToken returns the token that the request came with, or nil. Unlike CurrentUser, it can be
// asked everywhere.
func CurrentToken(ctx context.Context) *Token {
	user, _ := ctx.Value(userKey).(User)
	return user.Token
}

// ThroughMCP marks what a token does through the MCP server. alwaysOn is whether the settings of
// the server allow that, whatever an administrator chose.
func ThroughMCP(ctx context.Context, alwaysOn bool) context.Context {
	user := CurrentUser(ctx)
	token := *user.Token
	token.NeedsMCP = !alwaysOn
	user.Token = &token
	return context.WithValue(ctx, userKey, user)
}

// tokenRole is the role of someone who uses a token. Nobody administers Plotgres with one, so an
// administrator has the role of an editor there. Package access finds the real one for the levels.
func tokenRole(role Role) Role {
	if role == RoleAdministrator {
		return RoleEditor
	}
	return role
}

// ErrTokenRequired answers alike for every token that does not work, whatever the reason.
var ErrTokenRequired = &APIError{http.StatusUnauthorized, "invalid_token",
	"Send a token that works in the header Authorization: Bearer. This one is missing or wrong, has expired or was revoked, or an administrator has not allowed the API."}

// ErrTokenPaused says why a token does not work that is right otherwise. Whoever has it learns nothing else.
var ErrTokenPaused = &APIError{http.StatusUnauthorized, "token_paused",
	"This token is paused, because the person whose access it has has not signed in to Plotgres for too long. It works again as soon as they sign in. If they get access from a group of their company, they have to do that with the account of the company, and not with a password."}

// ErrScope is for a token without what a request needs, see ChallengeScope.
func ErrScope(needed ...Scope) *APIError {
	return &APIError{http.StatusForbidden, "insufficient_scope", "This token does not have the scope for this. It needs " + JoinScopes(needed, " or ") + "."}
}

// RequireScope returns ErrScope if the request came with a token that does not have the scope. It is for what depends
// on the request, where Route.Scopes is not enough.
func RequireScope(ctx context.Context, scope Scope) error {
	if token := CurrentToken(ctx); token != nil && !token.Has(scope) {
		return ErrScope(scope)
	}
	return nil
}

// ErrPersonRequired is for what belongs to a person, which a service token is not. what is such as "A question".
func ErrPersonRequired(what string) *APIError {
	return &APIError{http.StatusForbidden, "person_required", what + " belongs to a person, and a service token is nobody. Use a personal token for this."}
}

// JoinScopes is strings.Join for scopes.
func JoinScopes(scopes []Scope, separator string) string {
	texts := make([]string, len(scopes))
	for i, scope := range scopes {
		texts[i] = string(scope)
	}
	return strings.Join(texts, separator)
}

// ChallengeScope adds the header that tells a client which scopes are missing.
func ChallengeScope(w http.ResponseWriter, needed ...Scope) {
	w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="`+JoinScopes(needed, " ")+`"`)
}

// challenge says in a header why there is no access, and to an application where its person can sign in. It names no
// scopes: the application would ask for exactly these, and the person could not choose others.
func challenge(w http.ResponseWriter, r *http.Request, route Route, err error) {
	parts := []string{}
	if errors.Is(err, ErrTokenPaused) {
		parts = append(parts, `error="invalid_token"`, `error_description="The token is paused until its owner signs in to Plotgres"`)
	}
	if route.ForApplications != nil {
		if address := route.ForApplications(r.Context()); address != "" {
			if len(parts) == 0 && r.Header.Get("Authorization") != "" {
				parts = append(parts, `error="invalid_token"`)
			}
			parts = append(parts, `resource_metadata="`+address+`"`)
		}
	}
	w.Header().Set("WWW-Authenticate", strings.TrimSpace("Bearer "+strings.Join(parts, ", ")))
}

// authorizeToken enforces the policy of a route for tokens. A browser never sends a token by itself,
// so no other site can use someone's. All the same, pages have no business here: whatever says that
// a page sent it is refused, unless it is one of Plotgres itself.
func (o Options) authorizeToken(route Route, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && address.Origin(origin) != o.PublicAddress.Origin() {
			WriteError(w, r, http.StatusForbidden, "cross_origin", "This address is for programs, and not for pages of other sites.")
			return
		}
		user, leave, err := User{}, func() {}, ErrNotSignedIn
		if o.EnterToken != nil {
			user, leave, err = o.EnterToken(w, r, route.InspectsToken)
		}
		if err == nil && user.Token.Application != "" && route.ForApplications == nil {
			leave()
			err = ErrNotSignedIn // It was given for another resource.
		}
		if errors.Is(err, ErrTokenPaused) || errors.Is(err, ErrNotSignedIn) {
			challenge(w, r, route, err)
		}
		if errors.Is(err, ErrNotSignedIn) {
			err = ErrTokenRequired
		}
		if err != nil {
			WriteFailure(w, r, o.Logger, err)
			return
		}
		defer leave()
		user.Role = tokenRole(user.Role)
		refuse := func(err error) {
			o.Logger.LogAttrs(r.Context(), slog.LevelWarn, "access denied to a token", append(RequestAttrs(r.Context()),
				slog.String("token_id", user.Token.ID), slog.String("route", r.Pattern))...)
			WriteFailure(w, r, o.Logger, err)
		}
		switch {
		case !slices.ContainsFunc(route.Scopes, user.Token.Has):
			ChallengeScope(w, route.Scopes...)
			refuse(ErrScope(route.Scopes...))
		case !route.Access.permits(user.Role):
			refuse(ErrRoleTooLow)
		default:
			ctx := context.WithValue(r.Context(), policyKey, route.Access)
			next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, userKey, user)))
		}
	})
}
