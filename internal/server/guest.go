package server

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The http.Server of an application belongs to the application, with its limits. This file has what a request needs there
// that Server.Serve does for a whole connection otherwise. See docs/adr/0069-in-a-go-program.md.

// ReadTimeout is how long a body can take.
const ReadTimeout = readTimeout

// AsGuest returns the handler for an http.Server of somebody else. The limits on the time of a request are the same as with
// Serve, whatever that server has.
func (s *Server) AsGuest() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		controller := http.NewResponseController(w)
		// Every write gets a time limit of its own. One for the whole answer would cut long queries, and HTTP/2 does not take
		// another one once it is over. Writers that support no deadlines are those of tests and of some middleware.
		_ = controller.SetWriteDeadline(time.Time{})
		if r.ContentLength != 0 { // It is -1 if the length is not known. net/http removes the deadline at the end of the body.
			_ = controller.SetReadDeadline(time.Now().Add(s.http.ReadTimeout))
		}
		next := r.WithContext(r.Context())
		next.Pattern = "" // That of the application is no route of Plotgres, and the log would name it.
		next.URL = wholeAddress(s.path, r)
		if _, known := parseHop(r.RemoteAddr); !known && isSocket(r) {
			next.RemoteAddr = "127.0.0.1:0" // Someone on this machine, such as a proxy that can be trusted by this address.
		}
		s.http.Handler.ServeHTTP(w, next)
	})
}

// wholeAddress puts the path below which Plotgres is back if http.StripPrefix, or a router, has taken exactly that off, with or
// without the slash after it. The address as it was sent says so.
func wholeAddress(path string, r *http.Request) *url.URL {
	asked, _, _ := strings.Cut(r.RequestURI, "?")
	left := r.URL.EscapedPath()
	before := path
	if !strings.HasPrefix(left, "/") && asked != path {
		before += "/"
	}
	if path == "" || asked != before+left {
		return r.URL
	}
	whole := *r.URL
	whole.Path = before + r.URL.Path
	if r.URL.RawPath != "" {
		whole.RawPath = before + r.URL.RawPath
	}
	return &whole
}

// HasClientAddress reports whether a request says who sent it. Otherwise all clients share the limits on wrong passwords.
func HasClientAddress(r *http.Request) bool {
	_, ok := parseHop(r.RemoteAddr)
	return ok || isSocket(r)
}

// isSocket reports whether a request came through a Unix socket, where a connection has no address.
func isSocket(r *http.Request) bool {
	local, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	return ok && local.Network() == "unix"
}

// IsHealthCheck reports whether a request below path, or at the root, asks for one of the two health checks.
func IsHealthCheck(path string, r *http.Request) bool {
	asked := strings.TrimPrefix(wholeAddress(path, r).Path, path)
	return asked == healthPath || asked == readyPath
}
