package server

import (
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
	// PublicLink routes are for visitors with a public link, which the handler checks. They
	// never look at the session.
	PublicLink
)

func (a Access) valid() bool { return a >= Public && a <= PublicLink }

// Route is the only way to expose a handler.
type Route struct {
	// Method is an HTTP method. GET includes HEAD and must not change anything:
	// only other methods are protected against requests from other sites.
	Method string
	// Path uses the net/http pattern syntax, without a method or host.
	Path    string
	Access  Access
	Handler http.Handler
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
		takesBody := changesState(route.Method)
		if takesBody {
			handler = requireJSON(handler)
		}
		if route.Access == Public || route.Access == PublicLink {
			handler = options.limitPublicBody(takesBody, handler)
		}
		mux.Handle(route.pattern(), options.authorize(route.Access, handler))
	}
	for _, route := range fallbacks {
		mux.Handle(route.pattern(), options.authorize(route.Access, options.limitPublicBody(true, route.Handler)))
	}
	return mux, nil
}
