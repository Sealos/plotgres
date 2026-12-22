package server

import (
	"errors"
	"fmt"
	"net/http"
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
)

func (a Access) valid() bool { return a >= Public && a <= Administrator }

// Route is the only way to expose a handler.
type Route struct {
	// Method is an HTTP method, or empty for every method. GET includes HEAD.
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

func newMux(routes []Route) (*http.ServeMux, error) {
	var errs []error
	for _, route := range routes {
		errs = append(errs, route.validate())
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	for _, route := range routes {
		mux.Handle(route.pattern(), authorize(route.Access, route.Handler))
	}
	return mux, nil
}

// authorize enforces a route's policy. There are no sessions yet, so nobody
// can satisfy any policy but Public.
func authorize(access Access, next http.Handler) http.Handler {
	if access == Public {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, r, http.StatusUnauthorized, "sign_in_required", "Sign in to continue.")
	})
}
