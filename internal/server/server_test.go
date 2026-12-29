package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Sealos/plotgres/internal/address"
)

func testOptions(routes ...Route) Options {
	return Options{
		Logger: slog.New(slog.DiscardHandler),
		Ready:  func(context.Context) error { return nil },
		Routes: routes,
	}
}

// addressOf reads a public address, which can also be missing.
func addressOf(value string) address.Public {
	if value == "" {
		return address.Public{}
	}
	return address.MustParse(value)
}

func testHandler(t *testing.T, options Options) http.Handler {
	t.Helper()
	handler, err := newHandler(options, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func request(handler http.Handler, method, target string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	for i := 0; i < len(headers); i += 2 {
		r.Header.Add(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func assertError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if w.Code != status {
		t.Errorf("status = %d, want %d", w.Code, status)
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	var body errorBody
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", w.Body, err)
	}
	if body.Error.Code != code || body.Error.Message == "" {
		t.Errorf("error = %+v, want code %q", body.Error, code)
	}
	if id := w.Header().Get("X-Request-Id"); id == "" || body.Error.RequestID != id {
		t.Errorf("request id = %q in the body and %q in the header", body.Error.RequestID, id)
	}
}

func ok(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }

func TestIncompleteRoutesAreRejected(t *testing.T) {
	tests := map[string]struct {
		route Route
		want  string
	}{
		"no policy":                       {Route{Method: "GET", Path: "/api/x", Handler: http.HandlerFunc(ok)}, "GET /api/x\" does not declare an access policy"},
		"unknown policy":                  {Route{Method: "GET", Path: "/api/x", Access: 99, Handler: http.HandlerFunc(ok)}, "access policy"},
		"no handler":                      {Route{Method: "GET", Path: "/api/x", Access: Public}, "no handler"},
		"no method":                       {Route{Path: "/api/x", Access: Public, Handler: http.HandlerFunc(ok)}, "does not name a method"},
		"a look that changes something":   {Route{Method: "POST", Path: "/api/x", Access: SignedIn, WhileLooking: true, Handler: http.HandlerFunc(ok)}, "is not one that only reads"},
		"a look of administrators":        {Route{Method: "GET", Path: "/api/x", Access: Administrator, WhileLooking: true, Handler: http.HandlerFunc(ok)}, "cannot be for somebody who looks"},
		"a look of programs":              {Route{Method: "GET", Path: "/api/x", Access: Secret, WhileLooking: true, Handler: http.HandlerFunc(ok)}, "cannot be for somebody who looks"},
		"a visitor who changes something": {Route{Method: "POST", Path: "/api/x", Access: PublicLink, Handler: http.HandlerFunc(ok)}, "must only read"},
		"relative path":                   {Route{Method: "GET", Path: "api/x", Access: Public, Handler: http.HandlerFunc(ok)}, "must start with /"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := New(testOptions(test.route))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want %q", err, test.want)
			}
		})
	}
}

// A route that says nothing about it is refused while somebody looks as another person, whatever it is. That is so for the
// ones that nobody has written yet.
func TestRoutesAreRefusedWhileLooking(t *testing.T) {
	for _, access := range []Access{Public, SignedIn, Editor, Administrator} {
		for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
			for _, allowed := range []bool{false, true} {
				if allowed && access == Administrator {
					continue
				}
				route := Route{Method: method, Path: "/api/x", Access: access, OnlyReads: true, WhileLooking: allowed, Handler: http.HandlerFunc(ok)}
				options := testOptions(route)
				options.Authenticate = func(*http.Request) (User, error) {
					return User{ID: Nobody, Role: RoleEditor, SessionID: "session", Look: &Look{ID: "look", UserID: "person", ByID: "administrator"}}, nil
				}
				handler := testHandler(t, options)
				for _, meant := range []string{"", "person", "administrator"} {
					r := httptest.NewRequest(method, "/api/x", strings.NewReader("{}"))
					r.Header.Set("Content-Type", "application/json")
					r.Header.Set("Plotgres-User-Id", meant)
					w := httptest.NewRecorder()
					handler.ServeHTTP(w, r)
					switch {
					case meant == "administrator":
						assertError(t, w, http.StatusConflict, "other_user")
					case allowed && w.Code != http.StatusOK && method != "GET":
						t.Errorf("%s with policy %d answers %d", method, access, w.Code)
					case !allowed:
						assertError(t, w, http.StatusForbidden, "only_looking")
					}
				}
			}
		}
	}
}

// A program with a secret can send from a browser that somebody else uses to look. That must make no difference.
func TestSecretRoutesNeverAskForTheSession(t *testing.T) {
	options := testOptions(Route{Method: "POST", Path: "/api/x", Access: Secret, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if HasUser(r.Context()) {
			t.Error("somebody is signed in")
		}
		ok(w, r)
	})})
	options.Authenticate = func(*http.Request) (User, error) {
		t.Error("it asks for the session")
		return User{ID: Nobody, Role: RoleEditor, Look: &Look{ID: "look", UserID: "person", ByID: "administrator"}}, nil
	}
	r := httptest.NewRequest("POST", "/api/x", strings.NewReader("{}"))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(userHeader, "somebody")
	w := httptest.NewRecorder()
	testHandler(t, options).ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Errorf("it answers %d", w.Code)
	}
}

func TestOnlyPublicRoutesAreOpenWithoutAuthentication(t *testing.T) {
	policies := map[string]Access{"public": Public, "signed-in": SignedIn, "editor": Editor, "administrator": Administrator, "public link": PublicLink, "secret": Secret}
	for name, access := range policies {
		t.Run(name, func(t *testing.T) {
			called := false
			handler := testHandler(t, testOptions(Route{Method: "GET", Path: "/api/x", Access: access,
				Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true })}))
			w := request(handler, "GET", "/api/x")
			if access == Public || access == PublicLink || access == Secret {
				if !called || w.Code != http.StatusOK {
					t.Errorf("called = %t, status = %d", called, w.Code)
				}
				return
			}
			if called {
				t.Error("the handler ran")
			}
			assertError(t, w, http.StatusUnauthorized, "sign_in_required")
		})
	}
}

func TestHealthAndReadiness(t *testing.T) {
	var logs bytes.Buffer
	options := testOptions()
	options.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	options.Ready = func(context.Context) error { return errors.New("connection refused") }
	handler := testHandler(t, options)

	if w := request(handler, "GET", "/healthz"); w.Code != http.StatusOK {
		t.Errorf("/healthz = %d with the database down", w.Code)
	}
	w := request(handler, "GET", "/readyz")
	assertError(t, w, http.StatusServiceUnavailable, "database_unavailable")
	if strings.Contains(w.Body.String(), "refused") {
		t.Error("/readyz reveals the cause to the client")
	}
	if !strings.Contains(logs.String(), "refused") {
		t.Error("the cause is not logged")
	}

	w = request(testHandler(t, testOptions()), "GET", "/readyz")
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"status":"ready"}` {
		t.Errorf("/readyz = %d %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
}

func webApp() fs.FS {
	return fstest.MapFS{
		"shared.html":          {Data: []byte("<!doctype html>shared")},
		"index.html":           {Data: []byte("<!doctype html>app")},
		"index.html.br":        {Data: []byte("index-br")},
		"index.html.gz":        {Data: []byte("index-gz")},
		"icon.svg":             {Data: []byte("<svg/>")},
		"assets/app-abc.js":    {Data: []byte("script")},
		"assets/app-abc.js.br": {Data: []byte("script-br")},
	}
}

func TestStaticFiles(t *testing.T) {
	options := testOptions()
	options.WebApp = webApp()
	handler := testHandler(t, options)

	const immutable = "public, max-age=31536000, immutable"
	tests := []struct {
		path, accept                         string
		body, encoding, contentType, caching string
	}{
		{"/", "", "<!doctype html>app", "", "text/html; charset=utf-8", "no-cache"},
		{"/", "gzip, deflate, br", "index-br", "br", "text/html; charset=utf-8", "no-cache"},
		{"/", "br;q=0, gzip;q=0.5", "index-gz", "gzip", "text/html; charset=utf-8", "no-cache"},
		{"/", "*", "index-br", "br", "text/html; charset=utf-8", "no-cache"},
		{"/", "br;q=0, *", "index-gz", "gzip", "text/html; charset=utf-8", "no-cache"},
		{"/", "br; Q=0", "<!doctype html>app", "", "text/html; charset=utf-8", "no-cache"},
		{"/", "br;level=5;q=0, gzip;level=5;q=1", "index-gz", "gzip", "text/html; charset=utf-8", "no-cache"},
		{"/", "identity;q=0, gzip", "index-gz", "gzip", "text/html; charset=utf-8", "no-cache"},
		{"/dashboards/42", "br", "index-br", "br", "text/html; charset=utf-8", "no-cache"},
		{"/icon.svg", "br", "<svg/>", "", "image/svg+xml", "no-cache"},
		{"/assets/app-abc.js", "br", "script-br", "br", "text/javascript; charset=utf-8", immutable},
		{"/assets/app-abc.js", "gzip", "script", "", "text/javascript; charset=utf-8", immutable},
	}
	for _, test := range tests {
		t.Run(test.path+" "+test.accept, func(t *testing.T) {
			w := request(handler, "GET", test.path, "Accept-Encoding", test.accept)
			if w.Code != http.StatusOK || w.Body.String() != test.body {
				t.Errorf("response = %d %q", w.Code, w.Body)
			}
			want := map[string]string{
				"Content-Encoding": test.encoding, "Content-Type": test.contentType, "Cache-Control": test.caching,
				"Vary": "Accept-Encoding", "Content-Length": fmt.Sprint(len(test.body)),
			}
			for name, value := range want {
				if got := w.Header().Get(name); got != value {
					t.Errorf("%s = %q, want %q", name, got, value)
				}
			}

			etag := w.Header().Get("ETag")
			w = request(handler, "GET", test.path, "Accept-Encoding", test.accept, "If-None-Match", `"other"`, "If-None-Match", "W/"+etag)
			if w.Code != http.StatusNotModified || w.Body.Len() != 0 {
				t.Errorf("conditional response = %d %q", w.Code, w.Body)
			}
		})
	}
}

func TestMissingAddresses(t *testing.T) {
	options := testOptions(Route{Method: "GET", Path: "/api/known", Access: Public, Handler: http.HandlerFunc(ok)})
	options.WebApp = webApp()
	handler := testHandler(t, options)

	for _, target := range []string{
		"/api", "/api/", "/api/unknown", "/api/known/child",
		"/assets/old-123.js", "/assets/", "/favicon.ico", "/index.html.br",
	} {
		t.Run(target, func(t *testing.T) {
			assertError(t, request(handler, "GET", target), http.StatusNotFound, "not_found")
		})
	}
	assertError(t, request(handler, "POST", "/"), http.StatusMethodNotAllowed, "method_not_allowed")
	assertError(t, request(handler, "POST", "/healthz"), http.StatusMethodNotAllowed, "method_not_allowed")
	withoutWebApp := testHandler(t, testOptions())
	assertError(t, request(withoutWebApp, "GET", "/"), http.StatusNotFound, "web_app_missing")
	assertError(t, request(withoutWebApp, "POST", "/"), http.StatusMethodNotAllowed, "method_not_allowed")
}

func TestPageLoadsMayContainDots(t *testing.T) {
	options := testOptions()
	options.WebApp = webApp()
	handler := testHandler(t, options)
	const accept = "text/html,application/xhtml+xml,*/*;q=0.8"

	if w := request(handler, "GET", "/tables/public.users", "Accept", accept); w.Code != http.StatusOK {
		t.Errorf("page load = %d", w.Code)
	}
	assertError(t, request(handler, "GET", "/tables/public.users", "Accept", "*/*"), http.StatusNotFound, "not_found")
	assertError(t, request(handler, "GET", "/assets/old.js", "Accept", accept), http.StatusNotFound, "not_found")
}

func TestNoAcceptableEncoding(t *testing.T) {
	options := testOptions()
	options.WebApp = webApp()
	for _, accept := range []string{"identity;q=0", "*;q=0"} {
		w := request(testHandler(t, options), "GET", "/", "Accept-Encoding", accept)
		assertError(t, w, http.StatusNotAcceptable, "encoding_not_acceptable")
	}
}

func TestStaticHead(t *testing.T) {
	options := testOptions()
	options.WebApp = webApp()
	w := request(testHandler(t, options), "HEAD", "/")
	if w.Code != http.StatusOK || w.Body.Len() != 0 || w.Header().Get("Content-Length") != "18" {
		t.Errorf("response = %d %q %v", w.Code, w.Body, w.Header())
	}
}

func TestWebAppWithoutIndexIsRejected(t *testing.T) {
	options := testOptions()
	options.WebApp = fstest.MapFS{"icon.svg": {}}
	if _, err := New(options); err == nil {
		t.Error("no error")
	}
}

// serveOn runs the server on a real connection, which deadlines need.
func serveOn(t *testing.T, readTimeout, writeTimeout time.Duration, routes ...Route) string {
	t.Helper()
	server, err := newServer(testOptions(routes...), readTimeout, writeTimeout)
	if err != nil {
		t.Fatal(err)
	}
	testServer := httptest.NewUnstartedServer(nil)
	testServer.Config = server.http
	testServer.Start()
	t.Cleanup(testServer.Close)
	return testServer.URL
}

func TestStreamsOutliveTheTimeouts(t *testing.T) {
	t.Parallel()
	const timeout = 100 * time.Millisecond
	received := make(chan struct{})
	url := serveOn(t, timeout, timeout, Route{Method: "POST", Path: "/api/stream", Access: Public,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, err := io.ReadAll(r.Body); err != nil {
				t.Errorf("read body: %v", err)
			}
			for i := range 3 {
				if i == 1 {
					// Go on only when the client has the first row.
					select {
					case <-received:
					case <-time.After(10 * time.Second):
						t.Error("the first row did not arrive while the handler was running")
					}
				}
				time.Sleep(2 * timeout)
				if r.Context().Err() != nil {
					t.Error("the request was cancelled while streaming")
				}
				_, _ = io.WriteString(w, "row\n")
				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Errorf("flush: %v", err)
				}
			}
			_, _ = io.WriteString(w, "buffered\n")
			time.Sleep(2 * timeout)
		})})

	response, err := http.Post(url+"/api/stream", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	first := make([]byte, len("row\n"))
	if _, err := io.ReadFull(response.Body, first); err != nil || string(first) != "row\n" {
		t.Errorf("first row = %q, error = %v", first, err)
	}
	close(received)
	body, err := io.ReadAll(response.Body)
	if err != nil || string(body) != "row\nrow\nbuffered\n" {
		t.Errorf("body = %q, error = %v", body, err)
	}
}

func TestClientsThatStopReadingAreDropped(t *testing.T) {
	t.Parallel()
	done := make(chan struct{})
	url := serveOn(t, time.Minute, 200*time.Millisecond, Route{Method: "GET", Path: "/api/stream", Access: Public,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			chunk := make([]byte, 1<<20)
			for {
				if _, err := w.Write(chunk); err != nil {
					close(done)
					return
				}
			}
		})})
	response, err := http.Get(url + "/api/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Error("the write never timed out")
	}
}

func TestSlowBodiesTimeOut(t *testing.T) {
	t.Parallel()
	result := make(chan error, 1)
	url := serveOn(t, 100*time.Millisecond, time.Minute, Route{Method: "POST", Path: "/api/x", Access: Public,
		Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			_, err := io.ReadAll(r.Body)
			result <- err
		})})
	conn, err := new(net.Dialer).DialContext(t.Context(), "tcp", strings.TrimPrefix(url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, "POST /api/x HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 10\r\n\r\n{"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err == nil {
			t.Error("an incomplete body was accepted")
		}
	case <-time.After(30 * time.Second):
		t.Error("the read never timed out")
	}
}

func TestTooLargeBodiesCloseTheConnection(t *testing.T) {
	t.Parallel()
	url := serveOn(t, time.Minute, time.Minute, Route{Method: "POST", Path: "/api/x", Access: Public,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, err := io.Copy(io.Discard, r.Body); err != nil {
				WriteError(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "The request is too large.")
			}
		})})
	// A reader of unknown type has no length, so only reading finds the limit.
	body := io.LimitReader(neverEnding{}, maxBodySize+1)
	response, err := http.Post(url+"/api/x", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusRequestEntityTooLarge || !response.Close {
		t.Errorf("status = %d, closes the connection = %t", response.StatusCode, response.Close)
	}
}

type neverEnding struct{}

func (neverEnding) Read(p []byte) (int, error) { return len(p), nil }

func TestShutdownFinishesRequestsInProgress(t *testing.T) {
	t.Parallel()
	started, release := make(chan struct{}), make(chan struct{})
	server, err := New(testOptions(Route{Method: "GET", Path: "/api/slow", Access: Public,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			<-release
			ok(w, r)
		})}))
	if err != nil {
		t.Fatal(err)
	}
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- server.Serve(ctx, listener) }()

	conn, err := new(net.Dialer).DialContext(t.Context(), "tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, "GET /api/slow HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	<-started
	stop()
	select {
	case err := <-served:
		t.Fatalf("Serve returned with a request in progress: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)

	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if body, _ := io.ReadAll(response.Body); string(body) != "ok" {
		t.Errorf("body = %q", body)
	}
	if err := <-served; err != nil {
		t.Errorf("Serve = %v", err)
	}
}

func TestShutdownCancelsRequestsAfterTheGracePeriod(t *testing.T) {
	t.Parallel()
	started, cancelled := make(chan struct{}), make(chan struct{})
	server, err := New(testOptions(Route{Method: "POST", Path: "/api/slow", Access: Public,
		Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			// net/http notices a closed connection only once the body is read.
			_, _ = r.Body.Read(make([]byte, 1))
			close(started)
			<-r.Context().Done()
			close(cancelled)
		})}))
	if err != nil {
		t.Fatal(err)
	}
	server.gracePeriod = 50 * time.Millisecond
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	served := make(chan error, 1)
	go func() { served <- server.Serve(ctx, listener) }()

	conn, err := new(net.Dialer).DialContext(t.Context(), "tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, "POST /api/slow HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 10\r\n\r\n{"); err != nil {
		t.Fatal(err)
	}
	<-started
	stop()
	if err := <-served; err != nil {
		t.Errorf("Serve = %v", err)
	}
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Error("the request is still running")
	}
}

// Only the page for other sites can be in a frame, and only of the sites that are listed now.
func TestOnlyTheEmbeddedPageCanBeFramed(t *testing.T) {
	sites := []string{"https://a.example", "http://localhost:3000"}
	started := true
	options := testOptions()
	options.WebApp = webApp()
	options.Started = func() bool { return started }
	options.EmbedOrigins = func(context.Context) []string { return sites }
	options.Authenticate = func(*http.Request) (User, error) {
		t.Error("someone looked at the session")
		return User{}, ErrNotSignedIn
	}
	handler := testHandler(t, options)
	const strict = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; " +
		"base-uri 'none'; form-action 'self'; "
	policy := func(target string) string {
		return request(handler, "GET", target, "Accept", "text/html", "Cookie", "plotgres_session=x", userHeader, "someone").Header().Get("Content-Security-Policy")
	}
	if got := policy("/embed?theme=dark"); got != strict+"frame-ancestors https://a.example http://localhost:3000" {
		t.Errorf("/embed: %s", got)
	}
	options.Authenticate = nil
	handler = testHandler(t, options)
	for _, target := range []string{"/", "/shared", "/shared.html", "/embed/", "/embed/x", "/Embed", "/dashboards/1", "/api/public/dashboard", "/api/unknown", "/healthz", "/assets/app-abc.js", "/icon.svg", "//embed"} {
		if got := policy(target); got != strict+noFrames {
			t.Errorf("%s: %s", target, got)
		}
	}
	// Anything can change at any time, so nobody may keep the page.
	w := request(handler, "GET", "/embed", "If-None-Match", "*", "Accept-Encoding", "identity")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" || w.Body.String() != "<!doctype html>shared" {
		t.Errorf("/embed = %d %v %q", w.Code, w.Header(), w.Body)
	}
	for _, target := range []string{"/embed", "/shared"} {
		h := request(handler, "GET", target).Header()
		if h.Get("X-Robots-Tag") != "noindex, nofollow" || h.Get("Referrer-Policy") != "no-referrer" || h.Get("Set-Cookie") != "" {
			t.Errorf("%s has the headers %v", target, h)
		}
	}
	if w := request(handler, "GET", "/shared.html", "Accept", "text/html"); w.Body.String() != "<!doctype html>app" {
		t.Errorf("/shared.html = %q", w.Body)
	}
	assertError(t, request(handler, "POST", "/embed", "Content-Type", "application/json"), http.StatusMethodNotAllowed, "method_not_allowed")

	// One other origin for images, and nothing else. Both pages for other sites have it too.
	options.ImageOrigin, options.SignedEmbedOrigins = "https://tiles.example.com", options.EmbedOrigins
	handler = testHandler(t, options)
	const withImages = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https://tiles.example.com; font-src 'self'; connect-src 'self'; " +
		"base-uri 'none'; form-action 'self'; "
	if app, page := policy("/"), policy("/embed"); app != withImages+noFrames || page != withImages+"frame-ancestors https://a.example http://localhost:3000" {
		t.Errorf("with another origin for images: %s, %s", app, page)
	}
	if signed := policy("/embed/signed"); signed != withImages+"frame-ancestors https://a.example http://localhost:3000" {
		t.Errorf("/embed/signed with another origin for images: %s", signed)
	}
	options.ImageOrigin, options.SignedEmbedOrigins = "", nil
	handler = testHandler(t, options)
	// The other page has a switch of its own.
	if got := policy("/embed/signed"); got != strict+noFrames {
		t.Errorf("/embed/signed without embeds: %s", got)
	}
	options.SignedEmbedOrigins, options.EmbedOrigins = options.EmbedOrigins, nil
	signedOnly := testHandler(t, options)
	for target, want := range map[string]string{"/embed/signed?theme=dark": "frame-ancestors https://a.example http://localhost:3000", "/embed": noFrames, "/embed/signed/": noFrames} {
		if got := request(signedOnly, "GET", target, "Accept", "text/html").Header().Get("Content-Security-Policy"); got != strict+want {
			t.Errorf("%s with embeds only: %s", target, got)
		}
	}

	sites = nil
	if got := policy("/embed"); got != strict+noFrames {
		t.Errorf("without sites: %s", got)
	}
	sites, started = []string{"https://a.example"}, false
	if got := policy("/embed"); got != strict+noFrames {
		t.Errorf("while the server starts: %s", got)
	}
}
