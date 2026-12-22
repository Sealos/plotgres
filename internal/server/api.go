package server

import (
	"net/http"
	"slices"
	"strings"
)

func isAPI(path string) bool { return path == "/api" || strings.HasPrefix(path, "/api/") }

// unknownAPI answers API requests that match no route: 405 if the path exists
// with other methods, otherwise 404.
func unknownAPI(routes []Route) (http.Handler, error) {
	known, err := newMux(Options{}, routes, nil)
	if err != nil {
		return nil, err
	}
	var methods []string
	for _, route := range routes {
		methods = append(methods, route.Method)
		if route.Method == http.MethodGet {
			methods = append(methods, http.MethodHead)
		}
	}
	slices.Sort(methods)
	methods = slices.Compact(methods)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var allowed []string
		for _, method := range methods {
			probe := *r
			probe.Method = method
			if _, pattern := known.Handler(&probe); pattern != "" {
				allowed = append(allowed, method)
			}
		}
		if len(allowed) == 0 {
			notFound(w, r)
			return
		}
		methodNotAllowed(w, r, allowed...)
	}), nil
}

// startingRoute replaces the route in the log for requests answered before
// routing, while the server starts.
const startingRoute = "starting"

// withStartup keeps requests away from the modules until the metadata database
// has its current schema. A nil started means that it already has.
func withStartup(started func() bool, next http.Handler) http.Handler {
	if started == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (isAPI(r.URL.Path) || r.URL.Path == readyPath) && !started() {
			r.Pattern = startingRoute
			w.Header().Set("Retry-After", "1")
			WriteError(w, r, http.StatusServiceUnavailable, "starting", "Plotgres is starting. Try again in a moment.")
			return
		}
		next.ServeHTTP(w, r)
	})
}
