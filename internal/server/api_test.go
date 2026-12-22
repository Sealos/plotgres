package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"testing"
)

func TestWrongMethodOnAnAPIRoute(t *testing.T) {
	handler := testHandler(t, testOptions(
		Route{Method: "GET", Path: "/api/things/{id}", Access: SignedIn, Handler: http.HandlerFunc(ok)},
		Route{Method: "DELETE", Path: "/api/things/{id}", Access: Editor, Handler: http.HandlerFunc(ok)},
		Route{Method: "POST", Path: "/api/things", Access: Editor, Handler: http.HandlerFunc(ok)},
	))
	for target, allow := range map[string]string{"/api/things/1": "DELETE, GET, HEAD", "/api/things": "POST"} {
		w := request(handler, "PUT", target)
		assertError(t, w, http.StatusMethodNotAllowed, "method_not_allowed")
		if got := w.Header().Get("Allow"); got != allow {
			t.Errorf("%s: Allow = %q, want %q", target, got, allow)
		}
	}
	assertError(t, request(handler, "PUT", "/api/other"), http.StatusNotFound, "not_found")
	assertError(t, request(handler, "GET", "/api/things/1/more"), http.StatusNotFound, "not_found")
}

func TestOnlyHealthAndTheWebAppWorkDuringStartup(t *testing.T) {
	started := false
	options := testOptions(Route{Method: "GET", Path: "/api/x", Access: Public, Handler: http.HandlerFunc(ok)})
	options.WebApp = webApp()
	options.Started = func() bool { return started }
	var logs bytes.Buffer
	options.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	handler := testHandler(t, options)

	for _, target := range []string{"/readyz", "/api/x", "/%61pi/x", "/api/unknown"} {
		assertError(t, request(handler, "GET", target), http.StatusServiceUnavailable, "starting")
	}
	if logs.Len() > 0 {
		t.Errorf("expected answers during startup were logged: %s", &logs)
	}
	for _, target := range []string{"/healthz", "/"} {
		if w := request(handler, "GET", target); w.Code != http.StatusOK {
			t.Errorf("%s = %d during startup", target, w.Code)
		}
	}

	started = true
	for _, target := range []string{"/readyz", "/api/x"} {
		if w := request(handler, "GET", target); w.Code != http.StatusOK {
			t.Errorf("%s = %d after startup", target, w.Code)
		}
	}
}
