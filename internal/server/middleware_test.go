package server

import (
	"bytes"
	"encoding/json"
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
		if policy := h.Get("Content-Security-Policy"); strings.Contains(policy, "unsafe") {
			t.Errorf("weak policy: %s", policy)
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
	var readErr error
	handler := testHandler(t, testOptions(Route{Method: "POST", Path: "/api/x", Access: Public,
		Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { _, readErr = io.ReadAll(r.Body) })}))
	send := func(size int, length int64) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/x", bytes.NewReader(make([]byte, size)))
		r.ContentLength = length
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}

	assertError(t, send(maxBodySize+1, maxBodySize+1), http.StatusRequestEntityTooLarge, "body_too_large")
	if send(maxBodySize, maxBodySize); readErr != nil {
		t.Errorf("a body of the maximum size failed: %v", readErr)
	}
	if send(maxBodySize+1, -1); readErr == nil {
		t.Error("a body of unknown length passed the limit")
	}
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
