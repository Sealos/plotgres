package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Sealos/plotgres/internal/address"
)

const page = `<!doctype html>
<html lang="en">
  <head><link rel="icon" href="/icon.svg" /><script src="/theme.js"></script>
  <script type="module" crossorigin src="/assets/app-abc.js"></script></head>
  <body><a href="https://example.org/">x</a> src="/text"</body>
</html>`

func below(t *testing.T, path string, change ...func(*Options)) http.Handler {
	t.Helper()
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.PathValue("name")+" "+r.URL.RawQuery)
	})
	options := testOptions(
		Route{Method: "GET", Path: "/api/things/{name}", Access: Public, Handler: echo},
		Route{Method: "POST", Path: "/api/things/{name}", Access: Public, Handler: echo},
		Route{Method: "GET", Path: "/.well-known/oauth-authorization-server", Access: Public, Handler: http.HandlerFunc(ok)},
		Route{Method: "GET", Path: "/.well-known/oauth-protected-resource/api/mcp", Access: Public, Handler: http.HandlerFunc(ok)},
	)
	options.PublicAddress = address.MustParse("https://example.com" + path)
	options.WebApp = fstest.MapFS{
		"index.html": {Data: []byte(page)}, "index.html.br": {Data: []byte("old")}, "index.html.gz": {Data: []byte("old")},
		"shared.html": {Data: []byte(page)}, "icon.svg": {Data: []byte("<svg/>")},
		"assets/app-abc.js": {Data: []byte("script")}, "assets/app-abc.js.br": {Data: []byte("script-br")},
	}
	for _, c := range change {
		c(&options)
	}
	return testHandler(t, options)
}

func TestRoutesBelowAPath(t *testing.T) {
	handler := below(t, "/team/analytics")
	for target, want := range map[string]string{
		"/team/analytics/api/things/x?a=/b":   "x a=/b",
		"/team/analytics/api/things/a%2Fb":    "a/b ",
		"/team/analytics/api/things/a%2F%2Fb": "a//b ",
		"/team/analytics/api/things/a%20b":    "a b ",
		"/team/analytics/assets/app-abc.js":   "script",
		"/team/analytics/icon.svg":            "<svg/>",
		// An orchestrator does not know the path.
		"/healthz": `{"status":"ok"}`, "/readyz": `{"status":"ready"}`,
		"/team/analytics/healthz": `{"status":"ok"}`, "/team/analytics/readyz": `{"status":"ready"}`,
		// Where the standards put them, and where they are found if a proxy passes on only the path.
		"/.well-known/oauth-authorization-server/team/analytics":       "ok",
		"/.well-known/oauth-protected-resource/team/analytics/api/mcp": "ok",
		"/team/analytics/.well-known/oauth-authorization-server":       "ok",
		"/team/analytics/.well-known/oauth-protected-resource/api/mcp": "ok",
	} {
		if w := request(handler, "GET", target); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != strings.TrimSpace(want) {
			t.Errorf("%s: %d %q, want %q", target, w.Code, w.Body, want)
		}
	}
}

func TestNothingIsOutsideOfThePath(t *testing.T) {
	handler := below(t, "/analytics")
	for _, target := range []string{
		"/", "/api/things/x", "/dashboards", "/icon.svg", "/assets/app-abc.js", "/embed", "/shared", "/analytic", "/analyticsx", "/analyticsx/api/things/x", "/Analytics/",
		"/%61nalytics/api/things/x", "/analytics%2Fapi/things/x", "/x/analytics/api/things/x", "/healthz/", "/healthz/x", "/api", "/api/", "/analytics/../api/things/x",
		"/analytics/../dashboards", "/.well-known/oauth-authorization-server", "/.well-known/oauth-protected-resource/api/mcp", "/.well-known/oauth-authorization-server/other",
		"/.well-known/acme-challenge/analyticsx", "//analytics.example/",
	} {
		w := request(handler, "GET", target, "Accept", "text/html")
		assertError(t, w, http.StatusNotFound, "not_found")
		if w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s has the headers %v", target, w.Header())
		}
	}
	assertError(t, request(handler, "POST", "/api/things/x", "Content-Type", "application/json"), http.StatusNotFound, "not_found")
	assertError(t, request(handler, "GET", "/analytics/api/unknown"), http.StatusNotFound, "not_found")
	assertError(t, request(handler, "DELETE", "/analytics/api/things/x", "Content-Type", "application/json"), http.StatusMethodNotAllowed, "method_not_allowed")
	assertError(t, request(handler, "POST", "/analytics/api/things/x", "Content-Type", "application/json", "Origin", "https://evil.example"), http.StatusForbidden, "cross_origin")
}

func TestRedirectsKeepThePath(t *testing.T) {
	handler := below(t, "/analytics")
	for target, want := range map[string]string{
		"/analytics": "/analytics/", "/analytics?a=b%26": "/analytics/?a=b%26",
		"/analytics//api/things/x": "/analytics/api/things/x", "/analytics/api//things/a%2F%2Fb?c": "/analytics/api/things/a%2F%2Fb?c",
		"//analytics//evil.example/": "/analytics/evil.example/", "/x/../analytics": "/analytics/", "/analytics/a/..": "/analytics/",
	} {
		w := request(handler, "GET", target)
		if got := w.Header().Get("Location"); w.Code != http.StatusTemporaryRedirect || got != want {
			t.Errorf("%s: %d %q, want %q", target, w.Code, got, want)
		}
	}
}

func TestPagesBelowAPath(t *testing.T) {
	handler := below(t, "/analytics")
	want := strings.NewReplacer(`<html `, `<html data-path="/analytics" `, `href="/icon`, `href="/analytics/icon`, `src="/theme`, `src="/analytics/theme`, `src="/assets`, `src="/analytics/assets`,
		`src="/text"`, `src="/analytics/text"`).Replace(page)
	for _, target := range []string{"/analytics/", "/analytics/dashboards/1", "/analytics/shared", "/analytics/embed", "/analytics/embed/signed"} {
		if w := request(handler, "GET", target, "Accept-Encoding", "identity"); w.Body.String() != want {
			t.Errorf("%s: %s", target, w.Body)
		}
		w := request(handler, "GET", target, "Accept-Encoding", "br, gzip")
		reader, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
		if err != nil {
			t.Fatalf("%s: %v in %v", target, err, w.Header())
		}
		if content, err := io.ReadAll(reader); err != nil || string(content) != want || w.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("%s: %q, %v", target, content, err)
		}
	}
	first := request(handler, "GET", "/analytics/", "Accept-Encoding", "gzip")
	if w := request(handler, "GET", "/analytics/", "Accept-Encoding", "gzip", "If-None-Match", first.Header().Get("ETag")); w.Code != http.StatusNotModified {
		t.Errorf("status = %d for %v", w.Code, first.Header())
	}
	if other := request(below(t, "/other"), "GET", "/other/", "Accept-Encoding", "gzip"); other.Header().Get("ETag") == first.Header().Get("ETag") {
		t.Error("the page below another path has the same ETag")
	}
	// Whatever has a hash in its name stays as it was built.
	if w := request(handler, "GET", "/analytics/assets/app-abc.js", "Accept-Encoding", "br"); w.Body.String() != "script-br" || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("the script is %q with %v", w.Body, w.Header())
	}
	// At the root, everything does.
	root := below(t, "")
	if w := request(root, "GET", "/", "Accept-Encoding", "identity"); w.Body.String() != page {
		t.Errorf("at the root: %s", w.Body)
	}
	if w := request(root, "GET", "/", "Accept-Encoding", "br"); w.Body.String() != "old" {
		t.Errorf("at the root, compressed: %s", w.Body)
	}
}

func TestAPageThatIsNoneStopsTheStart(t *testing.T) {
	options := testOptions()
	options.WebApp, options.PublicAddress = webApp(), address.MustParse("https://example.com/analytics")
	if _, err := newHandler(options, 0); err == nil || !strings.Contains(err.Error(), "is not a page") {
		t.Errorf("error = %v", err)
	}
}

// A path outside can be anything, also a secret of another application of the host.
func TestTheLogHasNoPathOutside(t *testing.T) {
	var logs bytes.Buffer
	handler := below(t, "/analytics", func(o *Options) { o.Logger = slog.New(slog.NewJSONHandler(&logs, nil)) })
	request(handler, "GET", "/zebra?zebra")
	request(handler, "GET", "/analytics/api/things/zebra")
	if got := logs.String(); strings.Contains(got, "zebra") || strings.Count(got, `"msg":"request"`) != 2 || !strings.Contains(got, `"route":"GET /api/things/{name}"`) {
		t.Errorf("log = %s", got)
	}
}
