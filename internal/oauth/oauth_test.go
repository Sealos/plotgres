package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/server"
)

var site = Site{address.MustParse("https://plotgres.example.com"), "/api/mcp"}

const (
	// Both are from appendix B of RFC 7636.
	verifier  = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	challenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
)

func asked(changes ...string) string {
	values := url.Values{"response_type": {"code"}, "client_id": {"https://app.example/client.json"}, "redirect_uri": {"https://app.example/callback"}, "state": {"s"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}, "resource": {site.Resource()}, "scope": {"library:read sql:run offline_access"}}
	for i := 0; i < len(changes); i += 2 {
		values.Del(changes[i])
		if changes[i+1] != "" {
			values.Set(changes[i], changes[i+1])
		}
	}
	return values.Encode()
}

func TestReadRequest(t *testing.T) {
	r, err := ReadRequest(asked(), site)
	if err != nil || r.Problem != nil || r.State != "s" || !slices.Equal(r.Scopes, []server.Scope{server.ScopeReadLibrary, server.ScopeRunSQL}) {
		t.Fatalf("%+v, %v", r, err)
	}
	for _, fine := range [][]string{{"scope", ""}, {"state", ""}, {"response_mode", "query"}, {"resource", "HTTPS://Plotgres.Example.com/api/mcp"}} {
		if r, err := ReadRequest(asked(fine...), site); err != nil || r.Problem != nil || len(r.Scopes) == 0 {
			t.Errorf("%v: %+v, %v", fine, r.Problem, err)
		}
	}
	for code, all := range map[string][][]string{
		"unsupported_response_type": {{"response_type", "token"}, {"response_type", ""}, {"response_type", "code token"}},
		"invalid_request":           {{"code_challenge", ""}, {"code_challenge", "short"}, {"code_challenge_method", "plain"}, {"code_challenge_method", ""}, {"response_mode", "fragment"}},
		"invalid_target": {{"resource", ""}, {"resource", "https://plotgres.example.com"}, {"resource", "https://plotgres.example.com/api/mcp/"}, {"resource", "https://plotgres.example.com/api/v1"},
			{"resource", "https://other.example/api/mcp"}, {"resource", "https://plotgres.example.com/api/mcp?x"}, {"resource", "https://a@plotgres.example.com/api/mcp"}, {"resource", "http://plotgres.example.com/api/mcp"}},
		"invalid_scope": {{"scope", "offline_access"}, {"scope", "administrator"}},
	} {
		for _, change := range all {
			if r, err := ReadRequest(asked(change...), site); err != nil || r.Problem == nil || r.Problem.Code != code {
				t.Errorf("%v: %+v, %v, want %s", change, r.Problem, err, code)
			}
		}
	}
	for name, query := range map[string]string{
		"nothing": "", "no client": asked("client_id", ""), "no redirect": asked("redirect_uri", ""), "broken": "client_id=%zz", "long": asked("state", strings.Repeat("s", maxQuery)),
		"two redirects": asked() + "&redirect_uri=https%3A%2F%2Fevil.example", "two clients": asked() + "&client_id=x", "two scopes": asked() + "&scope=sql%3Arun",
	} {
		if _, err := ReadRequest(query, site); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestAnswer(t *testing.T) {
	r := Request{RedirectURI: "https://app.example/callback?a=1", State: "x&code=forged#"}
	got, err := url.Parse(r.Answer(site, "c"))
	if err != nil {
		t.Fatal(err)
	}
	want := url.Values{"a": {"1"}, "code": {"c"}, "iss": {site.Public.String()}, "state": {r.State}}
	if got.Host != "app.example" || got.Path != "/callback" || got.Fragment != "" || got.Query().Encode() != want.Encode() {
		t.Errorf("answer = %s", got)
	}
}

func TestProves(t *testing.T) {
	if !Proves(verifier, challenge) {
		t.Error("the example of the standard does not fit")
	}
	for _, wrong := range []string{"", challenge, verifier + "a", verifier[:42], strings.Repeat("a", 129), " " + verifier} {
		if Proves(wrong, challenge) {
			t.Errorf("%q fits", wrong)
		}
	}
}

func TestIdentifiers(t *testing.T) {
	c := NewClients(site.Public)
	for _, id := range []string{"https://claude.ai/oauth/mcp-oauth-client-metadata", "https://vscode.dev/oauth/client-metadata.json", "https://app.example:8443/client", "https://app.example/client/"} {
		if host, err := c.HostOf(id); err != nil || !strings.Contains(id, "://"+host+"/") {
			t.Errorf("%s: %q, %v", id, host, err)
		}
	}
	for _, id := range []string{
		"", "claude", "https://", "https://app.example", "https://app.example/", "http://app.example/client", "http://localhost/client", "ftp://app.example/client", "file:///etc/passwd",
		"https://app.example/client?x=1", "https://app.example/client#x", "https://app.example/client?", "https://claude.ai@evil.example/client", "https://app.example/a/../client", "https://app.example/%2e%2e/client",
		"https://app.example/./client", "https://app.example//client", "https://APP.example/client", "https://app.example:443/client", "https://127.0.0.1/client", "https://[::1]/client", "https://2130706433/client",
		"https://app.example\\@evil.example/client", "https://app.example/cli ent", "https://app.example/ä", "https://äpp.example/client", "https://app_.example/client", "https://app.example./client",
		"https://app.example/" + strings.Repeat("a", maxAddress), "javascript:alert(1)",
	} {
		if host, err := c.HostOf(id); err == nil {
			t.Errorf("%q has the host %s", id, host)
		}
	}
	if _, err := NewClients(address.MustParse("http://localhost:8080")).HostOf("http://localhost:9000/client"); err != nil {
		t.Errorf("for development: %v", err)
	}
	if _, err := NewClients(address.MustParse("http://localhost:8080")).HostOf("http://app.example/client"); err == nil {
		t.Error("without TLS, another machine is possible")
	}
}

func TestRedirects(t *testing.T) {
	c := Client{Host: "app.example", redirects: []string{"https://app.example/callback", "http://localhost/callback", "http://127.0.0.1:33418/", "http://[::1]/callback",
		"https://other.example/callback", "app://callback", "http://app.example/callback", "http://10.0.0.1/callback", "http://localhost.evil.example/callback"}}
	for address, onComputer := range map[string]bool{
		"https://app.example/callback": false, "http://localhost/callback": true, "http://localhost:3118/callback": true, "http://127.0.0.1:1/": true, "http://127.0.0.1:33418/": true, "http://[::1]:5000/callback": true,
	} {
		if got, err := c.CheckRedirect(address); err != nil || got != onComputer {
			t.Errorf("%s: %v, %v", address, got, err)
		}
	}
	for _, address := range []string{
		"", "https://evil.example/callback", "https://app.example/callback/", "https://app.example/callback?x", "https://app.example/callback#x", "https://app.example/Callback", "https://app.example/call%62ack",
		"https://app.example:444/callback", "https://app.example:443/callback", "https://APP.example/callback", "https://a@app.example/callback", "https://app.example\\@evil.example/callback", "https://app.example.evil.example/callback",
		// In the document, but not of the application, or not safe.
		"https://other.example/callback", "app://callback", "http://app.example/callback", "http://10.0.0.1/callback", "http://localhost.evil.example/callback",
		// Only the port is free.
		"http://localhost:3118/", "http://localhost:3118/callback?x=1", "http://127.0.0.1:3118/callback", "http://127.0.0.2:3118/", "http://localhost:3118@evil.example/callback", "https://localhost:3118/callback",
		"http://localhost:3118/callback\n", "javascript:alert(1)", "//app.example/callback", "http://a@localhost:1/callback",
	} {
		if _, err := c.CheckRedirect(address); err == nil {
			t.Errorf("%q is accepted", address)
		}
	}
}

// host serves documents with TLS. The client under test takes it for whatever host it asks.
func host(t *testing.T, handler http.HandlerFunc) *Clients {
	t.Helper()
	web := httptest.NewTLSServer(handler)
	t.Cleanup(web.Close)
	c := newClients(false, func(ctx context.Context, _ string, _ uint16) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", web.Listener.Addr().String())
	})
	c.http.Transport.(*http.Transport).TLSClientConfig = web.Client().Transport.(*http.Transport).TLSClientConfig
	return c
}

const id = "https://example.com/client.json" // The certificate of httptest is for this host.

func TestReadDocument(t *testing.T) {
	right := map[string]any{"client_id": id, "client_name": "App", "redirect_uris": []string{"https://example.com/callback"}, "token_endpoint_auth_method": "none", "logo_uri": "https://example.com/logo.png"}
	document := func(changes ...any) string {
		changed := map[string]any{}
		for name, value := range right {
			changed[name] = value
		}
		for i := 0; i < len(changes); i += 2 {
			changed[changes[i].(string)] = changes[i+1]
			if changes[i+1] == nil {
				delete(changed, changes[i].(string))
			}
		}
		encoded, err := json.Marshal(changed)
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	for name, test := range map[string]struct {
		status          int
		mediaType, body string
		works           bool
	}{
		"right":              {200, "application/json; charset=utf-8", document(), true},
		"of its own type":    {200, "application/client+json", document(), true},
		"no method":          {200, "application/json", document("token_endpoint_auth_method", nil), true},
		"another client":     {200, "application/json", document("client_id", "https://example.com/other.json"), false},
		"no client":          {200, "application/json", document("client_id", nil), false},
		"no name":            {200, "application/json", document("client_name", nil), false},
		"several lines":      {200, "application/json", document("client_name", "App\nof Plotgres"), false},
		"written backwards":  {200, "application/json", document("client_name", "App\u202e"), false},
		"no redirects":       {200, "application/json", document("redirect_uris", nil), false},
		"a secret":           {200, "application/json", document("token_endpoint_auth_method", "client_secret_basic"), false},
		"a key":              {200, "application/json", document("token_endpoint_auth_method", "private_key_jwt"), false},
		"its secret":         {200, "application/json", document("client_secret", "x"), false},
		"a page":             {200, "text/html", document(), false},
		"missing":            {404, "application/json", document(), false},
		"too long":           {200, "application/json", document("client_uri", strings.Repeat("x", maxDocument)), false},
		"no JSON":            {200, "application/json", "x", false},
		"a list":             {200, "application/json", "[" + document() + "]", false},
		"redirects are text": {200, "application/json", document("redirect_uris", "https://example.com/callback"), false},
	} {
		c := host(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", test.mediaType)
			w.WriteHeader(test.status)
			_, _ = w.Write([]byte(test.body))
		})
		client, cause, err := c.Read(t.Context(), id, "example.com")
		if (err == nil) != test.works || (cause == nil) != test.works || test.works && (client.Name != "App" || client.Host != "example.com") {
			t.Errorf("%s: %+v, %v, %v", name, client, cause, err)
		}
		if err != nil && strings.Contains(err.Error(), cause.Error()) {
			t.Errorf("%s: people learn what the answer was: %v", name, err)
		}
	}
}

func TestARedirectIsNotFollowed(t *testing.T) {
	requests := 0
	c := host(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.Redirect(w, r, "/other.json", http.StatusFound)
	})
	if _, cause, err := c.Read(t.Context(), id, "example.com"); err == nil || cause == nil || requests != 1 {
		t.Errorf("%d requests, %v, %v", requests, cause, err)
	}
}

// Whatever a name leads to, nothing inside of a network gets a request.
func TestOnlyTheInternetIsReached(t *testing.T) {
	reached := false
	web := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer web.Close()
	_, port, _ := net.SplitHostPort(web.Listener.Addr().String())
	_, cause, err := NewClients(site.Public).Read(t.Context(), "https://localhost:"+port+"/client", "localhost:"+port)
	if err == nil || cause == nil || !strings.Contains(cause.Error(), "not an address of the internet") || reached {
		t.Errorf("reached = %v, %v, %v", reached, cause, err)
	}
}

func TestOnlyAFewAtOnce(t *testing.T) {
	arrived, finish := make(chan struct{}), make(chan struct{})
	c := host(t, func(http.ResponseWriter, *http.Request) {
		arrived <- struct{}{}
		<-finish
	})
	done := make(chan struct{})
	for range parallelDocuments {
		go func() {
			_, _, _ = c.Read(t.Context(), id, "example.com")
			done <- struct{}{}
		}()
		<-arrived
	}
	if _, _, err := c.Read(t.Context(), id, "example.com"); !errors.Is(err, errBusy) {
		t.Errorf("one more: %v", err)
	}
	close(finish)
	for range parallelDocuments {
		<-done
	}
}

// RFC 8414 and RFC 9728 put the name of a description between the host and the path. The issuer and the resource keep the path.
func TestBelowAPath(t *testing.T) {
	below := Site{address.MustParse("https://example.com/team/analytics"), "/api/mcp"}
	about, resource := below.DescribeServer(), below.DescribeResource()
	for got, want := range map[string]string{
		about.Issuer:                     "https://example.com/team/analytics",
		about.AuthorizationEndpoint:      "https://example.com/team/analytics/connect",
		about.TokenEndpoint:              "https://example.com/team/analytics/api/oauth/token",
		resource.Resource:                "https://example.com/team/analytics/api/mcp",
		resource.AuthorizationServers[0]: "https://example.com/team/analytics",
		below.ResourceMetadata():         "https://example.com/.well-known/oauth-protected-resource/team/analytics/api/mcp",
		site.ResourceMetadata():          "https://plotgres.example.com/.well-known/oauth-protected-resource/api/mcp",
	} {
		if got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
	if below.SameResource("https://example.com/api/mcp") || !below.SameResource("https://EXAMPLE.com/team/analytics/api/mcp") {
		t.Error("the path makes no difference for the resource")
	}
}
