package server

import (
	"cmp"
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/Sealos/plotgres/internal/address"
)

const (
	maxBodySize = 1 << 20
	// maxPublicBodySize and publicBodyTime apply to routes that need no session, because
	// anyone can send many such bodies at once. They are enough for a form.
	maxPublicBodySize = 16 << 10
	publicBodyTime    = 10 * time.Second

	// contentSecurityPolicy allows only same-origin files, except for inline
	// styles: ECharts tooltips use style attributes and CodeMirror adds a <style>
	// element. Injected CSS could try to read the page and send it out through
	// the URLs it loads, but img-src, font-src and connect-src, with default-src
	// for the rest, leave it no other host to send to. Inline scripts stay
	// forbidden.
	contentSecurityPolicy = "default-src 'none'; " +
		"script-src 'self'; " +
		"style-src 'self' 'unsafe-inline'; " +
		"img-src 'self' data:; " +
		"font-src 'self'; " +
		"connect-src 'self'; " +
		"base-uri 'none'; " +
		"form-action 'self'; " +
		noFrames
)

type contextKey int

const (
	requestIDKey contextKey = iota
	clientIPKey
	userKey
	policyKey
	errorPageKey
)

// RequestID identifies the request in log entries and in error answers.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// ClientIP returns the address of the client, taking trusted proxies into
// account. It is empty if unknown.
func ClientIP(ctx context.Context) string {
	address, _ := ctx.Value(clientIPKey).(string)
	return address
}

// RequestAttrs identifies the request in log entries.
func RequestAttrs(ctx context.Context) []slog.Attr {
	attrs := []slog.Attr{slog.String("request_id", RequestID(ctx)), slog.String("client_ip", ClientIP(ctx))}
	if token := CurrentToken(ctx); token != nil {
		attrs = append(attrs, slog.String("token_id", token.ID))
	}
	if user, _ := ctx.Value(userKey).(User); user.Look != nil {
		attrs = append(attrs, slog.String("looked_by", user.Look.ByID))
	}
	return attrs
}

// withRequestID always creates the identifier, because one sent by the client
// could forge or confuse log entries.
func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := rand.Text()
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
	})
}

// withLogging logs the matched route instead of the path, because paths can
// carry secrets such as share link tokens.
func withLogging(logger *slog.Logger, trustedProxies []netip.Prefix, writeTimeout time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		r = r.WithContext(context.WithValue(r.Context(), clientIPKey, clientIP(r, trustedProxies)))
		rw := &responseWriter{ResponseWriter: w, head: r.Method == http.MethodHead, timeout: writeTimeout}
		returned := false
		defer func() {
			// The server flushes buffered data after the handler returns.
			rw.extendDeadline()
			level, message := slog.LevelWarn, "request aborted"
			// Without a complete response there is no outcome to report, even if a
			// status was sent.
			outcome := slog.Attr{}
			if returned && (r.Context().Err() == nil || rw.complete()) {
				status := rw.status
				if status == 0 {
					status = http.StatusOK
				}
				level, message = requestLevel(r.Pattern, status), "request"
				outcome = slog.Int("status", status)
			}
			logger.LogAttrs(r.Context(), level, message,
				outcome,
				slog.String("request_id", RequestID(r.Context())),
				slog.String("method", r.Method),
				// The mux sets Pattern on this same request while serving it.
				slog.String("route", r.Pattern),
				slog.Int64("bytes", rw.bytes),
				slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000),
				slog.String("client_ip", ClientIP(r.Context())),
			)
		}()
		next.ServeHTTP(rw, r)
		returned = true
	})
}

func requestLevel(pattern string, status int) slog.Level {
	switch {
	case pattern == startingRoute:
		// Expected, and probes repeat it for as long as a migration takes.
		return slog.LevelDebug
	case status >= http.StatusInternalServerError:
		return slog.LevelError
	case pattern == healthPattern || pattern == readyPattern:
		return slog.LevelDebug
	default:
		return slog.LevelInfo
	}
}

// clientIP returns the address of the client. X-Forwarded-For is read from the
// right, and only while each hop is a trusted proxy, because everything to the
// left of an untrusted hop can be forged.
func clientIP(r *http.Request, trustedProxies []netip.Prefix) string {
	// It always has a port, unless middleware of an application put another address there.
	address, ok := parseHop(r.RemoteAddr)
	if !ok {
		return ""
	}
	trusted := func(a netip.Addr) bool {
		return slices.ContainsFunc(trustedProxies, func(p netip.Prefix) bool { return p.Contains(a) })
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for _, hop := range slices.Backward(hops) {
		if !trusted(address) {
			break
		}
		next, ok := parseHop(strings.TrimSpace(hop))
		if !ok {
			break
		}
		address = next
	}
	return address.String()
}

// parseHop accepts an address with or without a port, because some proxies
// add one.
func parseHop(hop string) (netip.Addr, bool) {
	if address, err := netip.ParseAddr(hop); err == nil {
		return address.Unmap(), true
	}
	withPort, err := netip.ParseAddrPort(hop)
	return withPort.Addr().Unmap(), err == nil
}

// withRecovery turns a panic into a 500 response, or cuts the connection when
// part of the response was already sent, so the client cannot take it as whole.
func withRecovery(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			reason := recover()
			if reason == nil {
				return
			}
			if reason == http.ErrAbortHandler { //nolint:errorlint // The value is compared, as net/http does.
				panic(reason)
			}
			logger.LogAttrs(r.Context(), slog.LevelError, "panic",
				slog.String("request_id", RequestID(r.Context())),
				slog.String("reason", fmt.Sprint(reason)),
				slog.String("stack", string(debug.Stack())),
			)
			if rw, ok := w.(*responseWriter); ok && rw.status != 0 {
				panic(http.ErrAbortHandler)
			}
			// These describe the response that failed.
			for _, name := range []string{"Content-Disposition", "Content-Encoding", "Content-Length", "ETag", "Last-Modified"} {
				w.Header().Del(name)
			}
			writeInternalError(w, r)
		}()
		next.ServeHTTP(w, r)
	})
}

// strictTransportSecurity makes browsers use only HTTPS for this host for a year. Other
// hosts of the domain are not Plotgres's business.
const strictTransportSecurity = "max-age=31536000"

func withSecurityHeaders(public address.Public, policy string, next http.Handler) http.Handler {
	https := public.IsHTTPS()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", policy)
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=()")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Content-Type-Options", "nosniff")
		if https {
			h.Set("Strict-Transport-Security", strictTransportSecurity)
		}
		next.ServeHTTP(w, r)
	})
}

// withErrorPages lets WriteError answer with the page of a route, whatever refuses the
// request. It is outside of withLogging, which needs the request that the mux gets.
func withErrorPages(routes []Route, next http.Handler) http.Handler {
	pages := map[string]func(*APIError, string) string{}
	for _, route := range routes {
		if route.ErrorPage != nil {
			pages[route.Path] = route.ErrorPage
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if page := pages[r.URL.Path]; page != nil {
			r = r.WithContext(context.WithValue(r.Context(), errorPageKey, page))
		}
		next.ServeHTTP(w, r)
	})
}

func writeBodyTooLarge(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "The request is too large.")
}

// withBodyLimits is withBodyLimit with the usual limit, or with that of a route that has one of its own for tokens. Such a body
// is only read by the handler, after the token was checked.
func withBodyLimits(routes []Route, next http.Handler) http.Handler {
	usual, larger := withBodyLimit(maxBodySize, next), map[string]http.Handler{}
	for _, route := range routes {
		if route.MaxTokenBody > 0 {
			larger[route.Path] = withBodyLimit(route.MaxTokenBody, next)
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if limited := larger[r.URL.Path]; limited != nil {
			limited.ServeHTTP(w, r)
			return
		}
		usual.ServeHTTP(w, r)
	})
}

func withBodyLimit(limit int64, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > limit {
			writeBodyTooLarge(w, r)
			return
		}
		// MaxBytesReader closes the connection after an oversized body, but only
		// if it gets the server's own writer.
		original := w
		if rw, ok := w.(*responseWriter); ok {
			original = rw.ResponseWriter
		}
		r.Body = http.MaxBytesReader(original, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

// limitPublicBody bounds what someone without a session can send, and for how long. Nothing is
// read here: the handler does that, once its own limits let the request in. One for larger bodies
// can replace the deadline. GET has no body.
func (o Options) limitPublicBody(size int64, next http.Handler) http.Handler {
	limit := cmp.Or(o.publicBodyTime, publicBodyTime)
	limited := withBodyLimit(size, next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength == 0 { // It is -1 if the length is not known.
			next.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			closeAfter(w)
			writeBodyTooLarge(w, r)
			return
		}
		// Only while there is a body: net/http removes the deadline at its end. Later it would
		// end the request. Test recorders do not support deadlines.
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(limit))
		limited.ServeHTTP(w, r)
	})
}

// closeAfter makes the answer the last one of the connection. Otherwise net/http would wait for
// the rest of the body, before it sends the answer and after it.
func closeAfter(w http.ResponseWriter) {
	w.Header().Set("Connection", "close")
	_ = http.NewResponseController(w).SetReadDeadline(time.Now())
}
