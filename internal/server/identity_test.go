package server

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPolicies(t *testing.T) {
	const nobody = Role("")
	allowed := map[Access][]Role{
		Public:        {nobody, RoleViewer, RoleEditor, RoleAdministrator},
		SignedIn:      {RoleViewer, RoleEditor, RoleAdministrator},
		Editor:        {RoleEditor, RoleAdministrator},
		Administrator: {RoleAdministrator},
	}
	for access, roles := range allowed {
		for _, role := range []Role{nobody, RoleViewer, RoleEditor, RoleAdministrator, "owner"} {
			called := false
			options := testOptions(Route{Method: "GET", Path: "/api/x", Access: access,
				Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
					called = true
					if access != Public && CurrentUser(r.Context()).Role != role {
						t.Errorf("current user = %+v, want role %q", CurrentUser(r.Context()), role)
					}
				})})
			options.Authenticate = func(*http.Request) (User, error) {
				if role == nobody {
					return User{}, ErrNotSignedIn
				}
				return User{ID: "1", Role: role}, nil
			}
			w := request(testHandler(t, options), "GET", "/api/x")

			want := access == Public
			for _, r := range roles {
				want = want || r == role
			}
			switch {
			case called != want:
				t.Errorf("policy %d with role %q: handler called = %t", access, role, called)
			case want:
			case role == nobody:
				assertError(t, w, http.StatusUnauthorized, "sign_in_required")
			default:
				assertError(t, w, http.StatusForbidden, "forbidden")
			}
		}
	}
}

func TestUnverifiableSessionIsRefused(t *testing.T) {
	options := testOptions(Route{Method: "GET", Path: "/api/x", Access: SignedIn,
		Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the handler ran") })})
	options.Authenticate = func(*http.Request) (User, error) {
		return User{Role: RoleAdministrator}, errors.New("database detail")
	}
	w := request(testHandler(t, options), "GET", "/api/x")
	assertError(t, w, http.StatusInternalServerError, "internal_error")
	if strings.Contains(w.Body.String(), "database detail") {
		t.Error("the response reveals the cause")
	}
}

func TestCurrentUserOnAPublicRouteFails(t *testing.T) {
	handler := testHandler(t, testOptions(Route{Method: "GET", Path: "/api/x", Access: Public,
		Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { CurrentUser(r.Context()) })}))
	assertError(t, request(handler, "GET", "/api/x"), http.StatusInternalServerError, "internal_error")
}

func TestOriginCheck(t *testing.T) {
	const json = "application/json"
	tests := map[string]struct {
		publicOrigin string
		method       string
		headers      []string
		status       int
		code         string
	}{
		"not a browser":            {"", "POST", nil, 200, ""},
		"same origin":              {"", "POST", []string{"Origin", "https://example.com", "Sec-Fetch-Site", "same-origin"}, 200, ""},
		"other site":               {"", "POST", []string{"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"}, 403, "cross_origin"},
		"other subdomain":          {"", "POST", []string{"Origin", "https://x.example.com", "Sec-Fetch-Site", "same-site"}, 403, "cross_origin"},
		"other site, DELETE":       {"", "DELETE", []string{"Sec-Fetch-Site", "cross-site"}, 403, "cross_origin"},
		"other site, old browser":  {"", "POST", []string{"Origin", "https://evil.example"}, 403, "cross_origin"},
		"sandboxed page":           {"", "POST", []string{"Origin", "null"}, 403, "cross_origin"},
		"other site, GET":          {"", "GET", []string{"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"}, 200, ""},
		"plain HTTP":               {"", "POST", []string{"Origin", "http://example.com"}, 403, "https_required"},
		"plain HTTP on localhost":  {"", "POST", []string{"Origin", "http://example.com", "Sec-Fetch-Site", "same-origin"}, 403, "https_required"},
		"plain HTTP, HTTPS set":    {"https://example.com", "POST", []string{"Origin", "http://example.com"}, 403, "https_required"},
		"plain HTTP allowed":       {"http://example.com", "POST", []string{"Origin", "http://example.com"}, 200, ""},
		"proxy changes the host":   {"https://public.example", "POST", []string{"Origin", "https://public.example"}, 200, ""},
		"other site with a public": {"https://public.example", "POST", []string{"Origin", "https://evil.example"}, 403, "cross_origin"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			options := testOptions(Route{Method: test.method, Path: "/api/x", Access: Public, Handler: http.HandlerFunc(ok)})
			options.PublicAddress = addressOf(test.publicOrigin)
			w := request(testHandler(t, options), test.method, "/api/x", append(test.headers, "Content-Type", json)...)
			if test.code != "" {
				assertError(t, w, test.status, test.code)
			} else if w.Code != test.status {
				t.Errorf("status = %d, want %d: %s", w.Code, test.status, w.Body)
			}
		})
	}
}

func TestFormFromAnySite(t *testing.T) {
	form := Route{Method: "POST", Path: "/api/form", Access: Public, Handler: http.HandlerFunc(ok), FormFromAnySite: true, MaxBody: maxPublicBodySize + 1}
	handler := testHandler(t, testOptions(form, Route{Method: "POST", Path: "/api/x", Access: Public, Handler: http.HandlerFunc(ok)}))
	evil := []string{"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site", "Content-Type", "application/x-www-form-urlencoded"}
	if w := request(handler, "POST", "/api/form", evil...); w.Code != http.StatusOK {
		t.Errorf("the form is refused with %d: %s", w.Code, w.Body)
	}
	assertError(t, request(handler, "POST", "/api/form", "Content-Type", "application/json"), http.StatusUnsupportedMediaType, "form_required")
	for _, path := range []string{"/api/x", "/api/form/", "/api/form/x", "/api/%66orm/", "/api/FORM"} {
		if w := request(handler, "POST", path, evil...); w.Code != http.StatusForbidden {
			t.Errorf("%s takes a form from another site: %d", path, w.Code)
		}
	}
	assertError(t, request(handler, "DELETE", "/api/form", evil...), http.StatusForbidden, "cross_origin")

	for _, wrong := range []Route{
		{Method: "POST", Path: "/api/form", Access: SignedIn, Handler: http.HandlerFunc(ok), FormFromAnySite: true},
		{Method: "PUT", Path: "/api/form", Access: Public, Handler: http.HandlerFunc(ok), FormFromAnySite: true},
		{Method: "POST", Path: "/api/form", Access: Public, Handler: http.HandlerFunc(ok), ErrorPage: func(*APIError, string) string { return "" }},
	} {
		if _, err := New(testOptions(wrong)); err == nil {
			t.Errorf("%+v is accepted", wrong)
		}
	}
}

func TestStateChangingRequestsMustBeJSON(t *testing.T) {
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		handler := testHandler(t, testOptions(Route{Method: method, Path: "/api/x", Access: Public, Handler: http.HandlerFunc(ok)}))
		for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded", "multipart/form-data", "text/plain; application/json"} {
			assertError(t, request(handler, method, "/api/x", "Content-Type", contentType), http.StatusUnsupportedMediaType, "json_required")
		}
		if w := request(handler, method, "/api/x", "Content-Type", "application/json; charset=utf-8"); w.Code != http.StatusOK {
			t.Errorf("%s with JSON = %d", method, w.Code)
		}
	}
}

func TestReadJSON(t *testing.T) {
	handler := testHandler(t, testOptions(Route{Method: "POST", Path: "/api/x", Access: Public,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var input struct{ Name string }
			if ReadJSON(w, r, &input) {
				_, _ = io.WriteString(w, input.Name)
			}
		})}))
	send := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/x", strings.NewReader(body))
		r.ContentLength = -1
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := send(` {"name": "x"} `); w.Body.String() != "x" {
		t.Errorf("response = %d %s", w.Code, w.Body)
	}
	for _, body := range []string{"", "{", `{"name": 1}`, `{"nam": "x"}`, `{"name": "x"} {}`, `{"name": "x"} x`} {
		assertError(t, send(body), http.StatusBadRequest, "invalid_json")
	}
	assertError(t, send(`{"name": "`+strings.Repeat("x", maxBodySize)+`"}`), http.StatusRequestEntityTooLarge, "body_too_large")
}

// Many small values take far more memory than text.
func TestReadJSONLimitsTheNumberOfValues(t *testing.T) {
	read := func(items int) int {
		body := `{"items":[` + strings.Repeat("{},", items-1) + "{}]}"
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		var input struct {
			Items []struct{ A, B, C, D string } `json:"items"`
		}
		if ReadJSON(w, r, &input) != (len(input.Items) == items) {
			t.Errorf("%d items were read of %d", len(input.Items), items)
		}
		return w.Code
	}
	if got := read(9_000); got != http.StatusOK {
		t.Errorf("status = %d", got)
	}
	if got := read(300_000); got != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d for too many values", got)
	}
}

// TestErrorPage refuses a form in each place that comes before the handler, and in it.
func TestErrorPage(t *testing.T) {
	started := true
	options := testOptions(
		Route{
			Method: "POST", Path: "/api/form", Access: Public, FormFromAnySite: true,
			Handler:   http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("test") }),
			ErrorPage: func(refused *APIError, requestID string) string { return "page " + refused.Code + " " + requestID },
		},
		Route{Method: "POST", Path: "/api/x", Access: Public, Handler: http.HandlerFunc(ok)},
	)
	options.Started = func() bool { return started }
	handler := testHandler(t, options)
	for _, test := range []struct {
		method, code string
		status, size int
		headers      []string
		starting     bool
	}{
		{"POST", "internal_error", 500, 0, []string{"Content-Type", "application/x-www-form-urlencoded"}, false},
		{"POST", "form_required", 415, 0, nil, false},
		{"POST", "body_too_large", 413, maxPublicBodySize + 1, nil, false},
		{"POST", "body_too_large", 413, maxBodySize + 1, nil, false},
		{"GET", "method_not_allowed", 405, 0, nil, false},
		{"POST", "starting", 503, 0, nil, true},
	} {
		started = !test.starting
		r := httptest.NewRequest(test.method, "/api/form", strings.NewReader(strings.Repeat("a", test.size)))
		for i := 0; i < len(test.headers); i += 2 {
			r.Header.Set(test.headers[i], test.headers[i+1])
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if want := "page " + test.code + " " + w.Header().Get("X-Request-Id"); w.Code != test.status || w.Body.String() != want ||
			w.Header().Get("Content-Type") != "text/html; charset=utf-8" || w.Header().Get("Content-Security-Policy") != contentSecurityPolicy {
			t.Errorf("got %d %q with %v, want %d %q", w.Code, w.Body, w.Header(), test.status, want)
		}
	}
	started = true
	assertError(t, request(handler, "POST", "/api/x"), http.StatusUnsupportedMediaType, "json_required")
}
