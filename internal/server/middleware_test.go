package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestSecurityHeadersAreOnEveryResponse(t *testing.T) {
	options := testOptions()
	options.WebApp = webApp()
	handler := testHandler(t, options)
	for _, target := range []string{"/", "/healthz", "/api/unknown", "/assets/app-abc.js"} {
		h := request(handler, "GET", target).Header()
		for _, name := range []string{
			"Content-Security-Policy", "Cross-Origin-Opener-Policy", "Cross-Origin-Resource-Policy",
			"Permissions-Policy", "Referrer-Policy", "X-Content-Type-Options",
		} {
			if h.Get(name) == "" {
				t.Errorf("%s has no %s", target, name)
			}
		}
		// Every directive is listed, so that loosening one needs a decision here too.
		want := "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
			"img-src 'self' data:; font-src 'self'; connect-src 'self'; " +
			"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
		if got := h.Get("Content-Security-Policy"); got != want {
			t.Errorf("%s: Content-Security-Policy = %s, want %s", target, got, want)
		}
	}
}

// Browsers remember it for a year, so it must not be there unless HTTPS is certain.
func TestBrowsersAreToldToKeepHTTPS(t *testing.T) {
	for origin, want := range map[string]string{
		"https://plotgres.example.com": "max-age=31536000", "http://localhost:8080": "", "": "",
	} {
		options := testOptions()
		options.PublicAddress = addressOf(origin)
		for _, target := range []string{"/", "/healthz", "/api/unknown"} {
			if got := request(testHandler(t, options), "GET", target).Header().Get("Strict-Transport-Security"); got != want {
				t.Errorf("%q, %s: %q, want %q", origin, target, got, want)
			}
		}
	}
}

func TestRequestLogOmitsSecrets(t *testing.T) {
	var logs bytes.Buffer
	options := testOptions(Route{Method: "POST", Path: "/api/share/{token}", Access: Public, Handler: http.HandlerFunc(ok)})
	options.Logger = slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	r := httptest.NewRequest("POST", "/api/share/secret-path?q=secret-query", strings.NewReader("secret-body"))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer secret-header")
	r.Header.Set("Cookie", "session=secret-cookie")
	w := httptest.NewRecorder()
	testHandler(t, options).ServeHTTP(w, r)

	if strings.Contains(logs.String(), "secret") {
		t.Errorf("log reveals a secret: %s", logs.String())
	}
	var entry map[string]any
	if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"msg": "request", "level": "INFO", "method": "POST", "route": "POST /api/share/{token}",
		"status": 200.0, "bytes": 2.0, "client_ip": "192.0.2.1", "request_id": w.Header().Get("X-Request-Id"),
	}
	for name, value := range want {
		if entry[name] != value {
			t.Errorf("%s = %v, want %v", name, entry[name], value)
		}
	}
}

func TestAbortedRequestsAreNotLoggedAsSuccessful(t *testing.T) {
	handlers := map[string]http.HandlerFunc{
		"panic after output": func(w http.ResponseWriter, r *http.Request) { ok(w, r); panic("late") },
		"handler gives up":   func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
		"client leaves": func(_ http.ResponseWriter, r *http.Request) {
			r.Context().Value(cancelKey{}).(context.CancelFunc)()
		},
		"client leaves mid-stream": func(w http.ResponseWriter, r *http.Request) {
			ok(w, r)
			r.Context().Value(cancelKey{}).(context.CancelFunc)()
		},
	}
	for name, handler := range handlers {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			options := testOptions(Route{Method: "GET", Path: "/api/x", Access: Public, Handler: handler})
			options.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
			serveCancellable(t, testHandler(t, options))
			if !strings.Contains(logs.String(), `"msg":"request aborted"`) || strings.Contains(logs.String(), `"status":200`) {
				t.Errorf("unexpected log: %s", logs.String())
			}
		})
	}
}

func TestClientLeavingAfterTheWholeResponseIsNotAnAbort(t *testing.T) {
	var logs bytes.Buffer
	options := testOptions(Route{Method: "GET", Path: "/api/x", Access: Public,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "2")
			ok(w, r)
			r.Context().Value(cancelKey{}).(context.CancelFunc)()
		})})
	options.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	serveCancellable(t, testHandler(t, options))
	if !strings.Contains(logs.String(), `"status":200`) {
		t.Errorf("unexpected log: %s", logs.String())
	}
}

type cancelKey struct{}

// serveCancellable sends a request whose handler can act as a leaving client.
func serveCancellable(t *testing.T, handler http.Handler) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	defer func() {
		if reason := recover(); reason != nil && reason != http.ErrAbortHandler { //nolint:errorlint // The exact value matters.
			panic(reason)
		}
	}()
	r := httptest.NewRequest("GET", "/api/x", nil).WithContext(context.WithValue(ctx, cancelKey{}, cancel))
	handler.ServeHTTP(httptest.NewRecorder(), r)
}

func TestClientCannotChooseTheRequestID(t *testing.T) {
	w := request(testHandler(t, testOptions()), "GET", "/healthz", "X-Request-Id", "forged")
	if got := w.Header().Get("X-Request-Id"); got == "" || got == "forged" {
		t.Errorf("X-Request-Id = %q", got)
	}
}

func TestPanicBecomesAnError(t *testing.T) {
	var logs bytes.Buffer
	options := testOptions(Route{Method: "GET", Path: "/api/x", Access: Public,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "5")
			w.Header().Set("Content-Disposition", "attachment")
			panic("internal detail")
		})})
	options.Logger = slog.New(slog.NewJSONHandler(&logs, nil))

	w := request(testHandler(t, options), "GET", "/api/x")
	assertError(t, w, http.StatusInternalServerError, "internal_error")
	for _, name := range []string{"Content-Length", "Content-Disposition"} {
		if got := w.Header().Get(name); got != "" {
			t.Errorf("%s = %q is left from the failed response", name, got)
		}
	}
	if strings.Contains(w.Body.String(), "internal detail") {
		t.Error("the response reveals the panic")
	}
	if !strings.Contains(logs.String(), "internal detail") || !strings.Contains(logs.String(), `"status":500`) {
		t.Errorf("unexpected log: %s", logs.String())
	}
}

func TestPanicAfterOutputCutsTheConnection(t *testing.T) {
	handler := testHandler(t, testOptions(Route{Method: "GET", Path: "/api/x", Access: Public,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ok(w, r); panic("late") })}))
	defer func() {
		if reason := recover(); reason != http.ErrAbortHandler { //nolint:errorlint // The exact value matters.
			t.Errorf("recovered %v", reason)
		}
	}()
	request(handler, "GET", "/api/x")
}

func TestBodyLimit(t *testing.T) {
	var (
		calls   int
		read    int
		readErr error
	)
	options := testOptions(Route{Method: "POST", Path: "/api/x", Access: SignedIn,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			body, err := io.ReadAll(r.Body)
			read, readErr = len(body), err
			w.WriteHeader(http.StatusAccepted)
		})})
	options.Authenticate = func(*http.Request) (User, error) { return User{Role: RoleViewer}, nil }
	handler := testHandler(t, options)
	send := func(size int, length int64) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/x", bytes.NewReader(make([]byte, size)))
		r.ContentLength = length
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}

	assertError(t, send(maxBodySize+1, maxBodySize+1), http.StatusRequestEntityTooLarge, "body_too_large")
	if calls != 0 {
		t.Error("the handler ran for a body announced as too large")
	}
	if w := send(maxBodySize, maxBodySize); w.Code != http.StatusAccepted || calls != 1 || read != maxBodySize || readErr != nil {
		t.Errorf("maximum size: status = %d, calls = %d, read = %d, error = %v", w.Code, calls, read, readErr)
	}
	var tooLarge *http.MaxBytesError
	if w := send(maxBodySize+1, -1); w.Code != http.StatusAccepted || calls != 2 || !errors.As(readErr, &tooLarge) {
		t.Errorf("unknown length: status = %d, calls = %d, error = %v", w.Code, calls, readErr)
	}
}

func TestHeadResponsesLogNoBytes(t *testing.T) {
	var logs bytes.Buffer
	options := testOptions(Route{Method: "GET", Path: "/api/x", Access: Public, Handler: http.HandlerFunc(ok)})
	options.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	request(testHandler(t, options), "HEAD", "/api/x")
	if !strings.Contains(logs.String(), `"status":200`) || !strings.Contains(logs.String(), `"bytes":0`) {
		t.Errorf("unexpected log: %s", logs.String())
	}
}

func TestPublicRoutesAcceptOnlySmallBodies(t *testing.T) {
	for _, access := range []Access{Public, PublicLink} {
		for _, announced := range []bool{true, false} {
			testSmallBodies(t, access, announced)
		}
	}
}

func testSmallBodies(t *testing.T, access Access, announced bool) {
	t.Helper()
	handler := testHandler(t, testOptions(Route{Method: "POST", Path: "/api/x", Access: access, OnlyReads: true,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body string
			if ReadJSON(w, r, &body) {
				w.WriteHeader(http.StatusAccepted)
			}
		})}))
	send := func(size int) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/x", strings.NewReader(`"`+strings.Repeat("x", size-2)+`"`))
		if !announced {
			r.ContentLength = -1
		}
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := send(maxPublicBodySize); w.Code != http.StatusAccepted {
		t.Errorf("the largest body: status = %d", w.Code)
	}
	assertError(t, send(maxPublicBodySize+1), http.StatusRequestEntityTooLarge, "body_too_large")
}

func TestClientIP(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	tests := map[string]struct {
		peer      string
		forwarded []string
		want      string
	}{
		"direct":                  {"198.51.100.1:1", nil, "198.51.100.1"},
		"untrusted peer":          {"198.51.100.1:1", []string{"203.0.113.9"}, "198.51.100.1"},
		"trusted proxy":           {"10.0.0.1:1", []string{"203.0.113.9"}, "203.0.113.9"},
		"mapped proxy address":    {"[::ffff:10.0.0.1]:1", []string{"203.0.113.9"}, "203.0.113.9"},
		"forged first entry":      {"10.0.0.1:1", []string{"192.0.2.66, 203.0.113.9"}, "203.0.113.9"},
		"two proxies":             {"10.0.0.1:1", []string{"203.0.113.9", "10.0.0.2"}, "203.0.113.9"},
		"proxy without header":    {"10.0.0.1:1", nil, "10.0.0.1"},
		"hop with a port":         {"10.0.0.1:1", []string{"203.0.113.9:5000, 10.0.0.2:443"}, "203.0.113.9"},
		"IPv6 hop with a port":    {"10.0.0.1:1", []string{"[2001:db8::1]:5000"}, "2001:db8::1"},
		"mapped hop with a port":  {"10.0.0.1:1", []string{"203.0.113.9, [::ffff:10.0.0.2]:443"}, "203.0.113.9"},
		"garbage from the client": {"10.0.0.1:1", []string{"nonsense"}, "10.0.0.1"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = test.peer
			r.Header["X-Forwarded-For"] = test.forwarded
			if got := clientIP(r, proxies); got != test.want {
				t.Errorf("clientIP = %q, want %q", got, test.want)
			}
		})
	}
}
