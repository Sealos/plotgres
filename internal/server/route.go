package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// Access says who may call a route. The zero value is not a policy, so a route
// that forgets to declare one is rejected when the server is built.
type Access int

const (
	// Public routes need no session.
	Public Access = iota + 1
	// SignedIn routes accept any active user.
	SignedIn
	// Editor routes accept editors and administrators.
	Editor
	// Administrator routes accept administrators only.
	Administrator
	// PublicLink routes are for visitors with a public link, or of an embed, which the handler
	// checks. They never look at the session.
	PublicLink
	// Secret routes are for programs with a secret that is good for this route alone, which the handler checks. They never look
	// at the session either.
	Secret
)

func (a Access) valid() bool { return a >= Public && a <= Secret }

// Route is the only way to expose a handler.
type Route struct {
	// Method is an HTTP method. GET includes HEAD and must not change anything:
	// only other methods are protected against requests from other sites.
	Method string
	// Path uses the net/http pattern syntax, without a method or host.
	Path    string
	Access  Access
	Handler http.Handler
	// FormFromAnySite is for a form that a page of another site sends, which is refused
	// everywhere else. The handler must change nothing, and trust nothing in it. The
	// browser sends no cookies of Plotgres with it.
	FormFromAnySite bool
	// ErrorPage makes a page of HTML out of a refusal, for a route with FormFromAnySite: the
	// browser shows whatever it answers. Without it, a refusal is JSON.
	ErrorPage func(refused *APIError, requestID string) string
	// Scopes make it a route for tokens. Such a route accepts nothing else, and never looks at
	// cookies. Every other route knows no tokens. The token needs one of these scopes. Access is
	// then about the role that is behind the token.
	Scopes []Scope
	// InspectsToken is for a route with Scopes with which a token sees and stops what it runs. It
	// has limits of its own, so it also works while the token is at those for its other requests.
	InspectsToken bool
	// OnlyReads is for a route that takes a body but changes nothing, and answers with nothing secret that was made for
	// the request. Its answers are then compressed, as those of GET are.
	OnlyReads bool
	// ForApplications is for a route with Scopes that also accepts the tokens of applications for which people
	// signed in, see Token.Application. It returns the address where such an application learns how that works, or
	// nothing while it is not possible.
	ForApplications func(context.Context) string
	// Form is for a program that sends a form in place of JSON. Unlike with FormFromAnySite, pages of other sites
	// are refused as everywhere.
	Form bool
	// WhileLooking is for a route that also works while an administrator sees Plotgres as somebody else, see User.Look.
	// It must change nothing, answer with no file to keep, and hide what is private to the user, see User.AccessID. All
	// others are refused then.
	WhileLooking bool
	// EndsLooking is for the routes that end that. They work then too, and change nothing else than the session.
	EndsLooking bool
	// MaxBody replaces the limit for the body of a route without a session. The handler has to limit
	// how many such bodies are read at once.
	MaxBody int64
	// MaxTokenBody replaces the limit for the body of a route with Scopes. It counts once the token was checked. The handler
	// has to limit how many such bodies are read at once.
	MaxTokenBody int64
}

func (r Route) pattern() string { return strings.TrimSpace(r.Method + " " + r.Path) }

func (r Route) validate() error {
	switch {
	case !strings.HasPrefix(r.Path, "/"):
		return fmt.Errorf("route %q: the path must start with /", r.pattern())
	case !r.Access.valid():
		return fmt.Errorf("route %q does not declare an access policy", r.pattern())
	case r.Handler == nil:
		return fmt.Errorf("route %q has no handler", r.pattern())
	case r.FormFromAnySite && (r.Access != Public || r.Method != http.MethodPost):
		return fmt.Errorf("route %q takes a form from any site, so it must be public and POST", r.pattern())
	case len(r.Scopes) > 0 && r.Access != SignedIn && r.Access != Editor:
		return fmt.Errorf("route %q is for tokens, which nobody administers Plotgres with", r.pattern())
	case r.InspectsToken && len(r.Scopes) == 0:
		return fmt.Errorf("route %q is about what a token runs, but accepts no tokens", r.pattern())
	case slices.ContainsFunc(r.Scopes, func(s Scope) bool { return !s.Valid() }):
		return fmt.Errorf("route %q has an unknown scope", r.pattern())
	case r.ForApplications != nil && len(r.Scopes) == 0:
		return fmt.Errorf("route %q is for tokens of applications, but accepts no tokens", r.pattern())
	case r.MaxTokenBody > 0 && len(r.Scopes) == 0:
		return fmt.Errorf("route %q has a limit for tokens, but accepts none", r.pattern())
	case r.Form && (r.Access != Public || r.FormFromAnySite):
		return fmt.Errorf("route %q takes the form of a program, so it must be public, and not for any site", r.pattern())
	case r.WhileLooking && changesState(r.Method) && !r.OnlyReads && r.Method != "":
		return fmt.Errorf("route %q works while somebody looks as another person, but it is not one that only reads", r.pattern())
	case r.WhileLooking && (r.EndsLooking || len(r.Scopes) > 0 || r.Access == Administrator || r.Access == PublicLink || r.Access == Secret):
		return fmt.Errorf("route %q cannot be for somebody who looks as another person", r.pattern())
	case r.Access == PublicLink && changesState(r.Method) && !r.OnlyReads:
		return fmt.Errorf("route %q never looks at the session, so it must only read", r.pattern())
	case r.ErrorPage != nil && !r.FormFromAnySite:
		return fmt.Errorf("route %q has a page for errors, but takes no form", r.pattern())
	}
	return nil
}

// newMux serves routes, and fallbacks for the requests that match none of them.
// Fallbacks accept every method, because they only report errors or send files.
func newMux(options Options, routes, fallbacks []Route) (*http.ServeMux, error) {
	var errs []error
	for _, route := range routes {
		if route.Method == "" {
			errs = append(errs, fmt.Errorf("route %q does not name a method", route.pattern()))
		}
	}
	for _, route := range slices.Concat(routes, fallbacks) {
		errs = append(errs, route.validate())
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	for _, route := range routes {
		handler := route.Handler
		if route.compresses() {
			handler = withCompression(handler)
		}
		if changesState(route.Method) {
			mediaType := "application/json"
			if route.FormFromAnySite || route.Form {
				mediaType = "application/x-www-form-urlencoded"
			}
			handler = requireType(mediaType, handler)
		}
		if route.Access == Public || route.Access == PublicLink || route.Access == Secret {
			handler = options.limitPublicBody(cmp.Or(route.MaxBody, maxPublicBodySize), handler)
		}
		if len(route.Scopes) > 0 {
			mux.Handle(route.pattern(), options.authorizeToken(route, handler))
			continue
		}
		mux.Handle(route.pattern(), options.authorize(route, handler))
	}
	for _, route := range fallbacks {
		mux.Handle(route.pattern(), options.authorize(route, options.limitPublicBody(maxPublicBodySize, route.Handler)))
	}
	return mux, nil
}
