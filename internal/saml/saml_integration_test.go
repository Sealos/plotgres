//go:build integration

package saml

import (
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/store/storetest"
)

// atProvider signs someone in at the real provider, as a browser would.
func atProvider(t *testing.T, metadataURL, address, email string) (response, state string) {
	t.Helper()
	// It calls itself by a name that only browsers and Docker know.
	reach := func(address string) string {
		parsed, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		base, err := url.Parse(metadataURL)
		if err != nil {
			t.Fatal(err)
		}
		parsed.Scheme, parsed.Host = base.Scheme, base.Host
		return parsed.String()
	}
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	redirect, err := client.Get(reach(address))
	if err != nil {
		t.Fatal(err)
	}
	redirect.Body.Close()
	login, err := url.Parse(redirect.Header.Get("Location"))
	if err != nil || redirect.StatusCode != http.StatusFound {
		t.Fatalf("the provider answers with %d, %v", redirect.StatusCode, err)
	}
	form := login.Query()
	form.Set("email", email)
	page, err := client.PostForm(reach("http://x/api/saml/auth"), form)
	if err != nil {
		t.Fatal(err)
	}
	defer page.Body.Close()
	text, err := io.ReadAll(page.Body)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, tag := range strings.Split(string(text), "<input")[1:] {
		attribute := func(name string) string {
			_, rest, _ := strings.Cut(tag, name+`="`)
			value, _, _ := strings.Cut(rest, `"`)
			return value
		}
		values[attribute("name")] = attribute("value")
	}
	if values["SAMLResponse"] == "" {
		t.Fatalf("the provider answers with %d and %s", page.StatusCode, text)
	}
	return values["SAMLResponse"], values["RelayState"]
}

func TestRealProvider(t *testing.T) {
	t.Parallel()
	metadataURL := os.Getenv("PLOTGRES_TEST_SAML_METADATA_URL")
	if metadataURL == "" {
		t.Fatal("PLOTGRES_TEST_SAML_METADATA_URL is not set. Start the provider with: make saml-up")
	}
	a := newApp(t, &config.SAMLProvider{
		MetadataURL: metadataURL, Name: "Example Inc.", EmailAttribute: "email", NameAttribute: "firstName", IDAttribute: "id",
		AllowedDomains: []string{"example.org"}, DefaultRole: "viewer",
	}, false)
	a.user("admin@example.com", "administrator")
	var response, state string
	for range 2 { // The second time, the person is known.
		b := a.browser()
		response, state = atProvider(t, metadataURL, b.begin(), "nele@example.org")
		got := b.complete(b.arrive(response, state)).want(http.StatusOK)
		if account := b.account(); got.body["return_to"] != "/questions" || account["email"] != "nele@example.org" || account["name"] != "nele" || account["role"] != "viewer" {
			t.Errorf("got %v and %v", got.body, account)
		}
		b.complete(response, state).want(http.StatusForbidden).wantError("sign_in_not_started")
	}
	if n := a.text("SELECT count(*) FROM plotgres.user_identities WHERE issuer LIKE 'saml:http://saml.localhost%' AND subject LIKE 'attribute id %'"); n != "1" {
		t.Errorf("%s identities, want 1", n)
	}

	b := a.browser()
	response, state = atProvider(t, metadataURL, b.begin(), "oskar@example.net")
	b.complete(response, state).want(http.StatusForbidden).wantError("provider_account_refused")

	// What the provider signed for someone is of no use when it is changed or for others.
	b = a.browser()
	response, _ = atProvider(t, metadataURL, b.begin(), "nele@example.org")
	other := a.browser()
	_, state = asked(t, other.begin())
	other.complete(response, state).want(http.StatusForbidden).wantError("sign_in_not_confirmed")
	if other.account() != nil {
		t.Error("someone is signed in")
	}
	// The NameID of this provider is an email, so without the attribute nobody gets in.
	a = newApp(t, &config.SAMLProvider{MetadataURL: metadataURL, Name: "Example Inc.", EmailAttribute: "email", AllowedDomains: []string{"example.org"}, DefaultRole: "viewer"}, false)
	b = a.browser()
	response, state = atProvider(t, metadataURL, b.begin(), "nele@example.org")
	b.complete(response, state).want(http.StatusForbidden).wantError("sign_in_not_confirmed")
	if !strings.Contains(a.logs.String(), "PLOTGRES_SAML_ID_ATTRIBUTE") {
		t.Errorf("the log does not say what helps: %s", a.logs)
	}
}

func TestTheRequestToTheProvider(t *testing.T) {
	t.Parallel()
	i := newIDP(t)
	a := newApp(t, i.configured(), false)
	address := a.browser().begin()
	request, state := asked(t, address)
	if !strings.HasPrefix(address, "https://idp.test/sign-in?") || request.Destination != "https://idp.test/sign-in" || request.ACS != home.To("/api/sign-in/saml/acs") ||
		request.Issuer != home.To("/api/sign-in/saml/metadata") || request.Policy == nil || !strings.HasSuffix(request.Policy.Format, ":persistent") || len(state) < 20 || len(state) > 80 {
		t.Errorf("the request is %+v with the state %q at %s", request, state, address)
	}
	if again, _ := asked(t, a.browser().begin()); again.ID == request.ID || len(request.ID) < 30 {
		t.Errorf("the IDs are %s and %s", request.ID, again.ID)
	}

	configured := i.configured()
	configured.IDAttribute, configured.EntityID = "uid", "urn:example:plotgres"
	request, _ = asked(t, newApp(t, configured, false).browser().begin())
	if request.Issuer != "urn:example:plotgres" || request.Policy != nil {
		t.Errorf("the request is %+v", request)
	}
}

func TestOnlyTheBrowserThatStarted(t *testing.T) {
	t.Parallel()
	i := newIDP(t)
	a := newApp(t, i.configured(), false)
	a.user("admin@example.com", "administrator")
	good := func(address string) (string, string) {
		request, state := asked(t, address)
		return encode(i.respond(i.good(a.saml.provider, request.ID))), state
	}

	b, attacker := a.browser(), a.browser()
	response, state := good(b.begin())
	attacker.complete(response, state).want(http.StatusForbidden).wantError("sign_in_not_started")
	attacker.begin()
	attacker.complete(response, state).want(http.StatusForbidden).wantError("sign_in_not_started")
	b.complete(response, "").want(http.StatusForbidden).wantError("sign_in_not_started")
	b.complete(response, "x").want(http.StatusForbidden).wantError("sign_in_not_started")
	// An attacker gives someone their own answer, with the state of that person.
	theirs, _ := good(attacker.begin())
	b.complete(theirs, state).want(http.StatusForbidden).wantError("sign_in_not_confirmed")
	b.complete(response, state).want(http.StatusForbidden).wantError("sign_in_not_started") // It was used.

	// A sign-in that the provider started has no request.
	unasked := encode(i.respond(i.good(a.saml.provider, "")))
	_, state = asked(t, b.begin())
	b.complete(unasked, state).want(http.StatusForbidden).wantError("sign_in_not_confirmed")
	a.browser().complete(unasked, "").want(http.StatusForbidden).wantError("sign_in_not_started")

	// The cookie comes back after it was used, and on another instance.
	response, state = good(b.begin())
	stolen := a.browser()
	stolen.cookies["plotgres_sign_in"] = b.cookies["plotgres_sign_in"]
	b.complete(response, state).want(http.StatusOK)
	stolen.complete(response, state).want(http.StatusForbidden).wantError("sign_in_not_confirmed")
	if stolen.account() != nil || !strings.Contains(a.logs.String(), "already been used") {
		t.Errorf("a replay is accepted: %s", a.logs)
	}

	// Only one of many at the same time.
	response, state = good(b.begin())
	cookie := b.cookies["plotgres_sign_in"]
	var (
		wg       sync.WaitGroup
		signedIn atomic.Int32
	)
	for range 5 {
		wg.Go(func() {
			one := a.browser()
			one.cookies["plotgres_sign_in"] = cookie
			if one.complete(response, state).status == http.StatusOK {
				signedIn.Add(1)
			}
		})
	}
	wg.Wait()
	if n := signedIn.Load(); n != 1 {
		t.Errorf("one answer signed %d in", n)
	}
}

func TestTheFormFromAnotherSite(t *testing.T) {
	t.Parallel()
	i := newIDP(t)
	a := newApp(t, i.configured(), false)
	b := a.session(a.user("ada@example.com", "administrator"))
	form := func(path, body, kind string) reply {
		r := httptest.NewRequest(http.MethodPost, home.To(path), strings.NewReader(body))
		r.Header.Set("Content-Type", kind)
		r.Header.Set("Origin", "https://idp.test")
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		for name, value := range b.cookies {
			r.AddCookie(&http.Cookie{Name: name, Value: value})
		}
		return b.do(r)
	}
	const urlencoded = "application/x-www-form-urlencoded"
	hostile := `"><script>alert(1)</script>`
	for _, values := range []url.Values{{"SAMLResponse": {hostile}}, {"RelayState": {hostile}}, {"RelayState": {strings.Repeat("a", maxState+1)}}} {
		form("/api/sign-in/saml/acs", values.Encode(), urlencoded).want(http.StatusBadRequest)
	}
	got := form("/api/sign-in/saml/acs", "SAMLResponse=PHg%2B", urlencoded).want(http.StatusOK)
	if strings.Count(got.text, "<script") != 1 || got.header.Get("Set-Cookie") != "" || got.header.Get("Cache-Control") != "no-store" ||
		!strings.Contains(got.header.Get("Content-Security-Policy"), "script-src 'self';") {
		t.Errorf("the page is %s with %v", got.text, got.header)
	}
	if response, state := b.arrive("PHg+Pw==", "STATE"); response != "PHg+Pw==" || state != "STATE" {
		t.Errorf("the page hands on %q and %q", response, state)
	}
	form("/api/sign-in/saml/acs", "SAMLResponse=%zz", urlencoded).want(http.StatusBadRequest)
	form("/api/sign-in/saml/acs", "SAMLResponse="+strings.Repeat("a", maxBody), urlencoded).want(http.StatusRequestEntityTooLarge)
	form("/api/sign-in/saml/acs", "{}", "application/json").want(http.StatusUnsupportedMediaType)
	// The browser shows a refusal, wherever it comes from.
	for name, refused := range map[string]reply{
		"cannot be read": form("/api/sign-in/saml/acs", "SAMLResponse="+url.QueryEscape(hostile), urlencoded),
		"is too large":   form("/api/sign-in/saml/acs", "SAMLResponse="+strings.Repeat("a", maxBody), urlencoded),
		"content type":   form("/api/sign-in/saml/acs", "{}", "application/json"),
	} {
		if policy := refused.header.Get("Content-Security-Policy"); !strings.HasPrefix(refused.header.Get("Content-Type"), "text/html") || !strings.Contains(refused.text, name) ||
			!strings.Contains(refused.text, `<a href="`+home.Path()+`/sign-in/saml">`) || !strings.Contains(refused.text, refused.header.Get("X-Request-Id")) || strings.Contains(refused.text, "<script") ||
			policy != got.header.Get("Content-Security-Policy") || !strings.Contains(policy, "default-src 'none'") || refused.header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: the page is %s with %v", name, refused.text, refused.header)
		}
	}
	b.send("GET", "/api/sign-in/saml/acs", nil).want(http.StatusMethodNotAllowed)

	// Everything else is as strict as before.
	for _, path := range []string{"/api/sign-in/saml", "/api/sign-in/saml/complete", "/api/account/identities/saml", "/api/sign-in/saml/acs/", "/api/session", "/api/users"} {
		for _, kind := range []string{urlencoded, "application/json"} {
			if got := form(path, "{}", kind); got.status != http.StatusForbidden {
				t.Errorf("%s takes %s from another site: %d", path, kind, got.status)
			}
		}
	}
	// A place is needed to have an answer checked, but not to hand one on.
	for range maxWorking {
		a.saml.working <- struct{}{}
	}
	form("/api/sign-in/saml/acs", "SAMLResponse=PHg%2B", urlencoded).want(http.StatusOK)
	b.complete("a", "b").want(http.StatusServiceUnavailable).wantError("busy")

	script := b.send("GET", "/api/sign-in/saml/continue.js", nil).want(http.StatusOK)
	if !strings.HasPrefix(script.header.Get("Content-Type"), "text/javascript") || !strings.Contains(script.text, "/sign-in/saml/callback") {
		t.Errorf("the script is %s", script.text)
	}
}

func TestWhoGetsWhichAccount(t *testing.T) {
	t.Parallel()
	i := newIDP(t)
	a := newApp(t, i.configured(), false)
	a.browser().signIn(i, nil).want(http.StatusForbidden) // The first user is not one of a provider.
	ada := a.user("ada@example.com", "administrator")

	b := a.browser()
	b.signIn(i, as("1", "Ada@Example.com")).want(http.StatusOK)
	if account := b.account(); account["id"] != ada || account["role"] != "administrator" {
		t.Errorf("the email leads to %v", account)
	}
	// The address of Ada belongs to someone else now.
	a.browser().signIn(i, as("2", "ada@example.com")).want(http.StatusConflict).wantError("other_identity")
	// Ada has another address now, also one of another person.
	bob := a.user("bob@example.com", "editor")
	b = a.browser()
	b.signIn(i, as("1", "bob@example.com")).want(http.StatusOK)
	if account := b.account(); account["id"] != ada {
		t.Errorf("a changed email leads to %v", account)
	}
	// Another domain is refused, also for someone who is known.
	a.browser().signIn(i, as("1", "ada@other.test")).want(http.StatusForbidden).wantError("provider_account_refused")
	// Letters that become others in lower case.
	a.browser().signIn(i, as("3", "bob@example.com")).want(http.StatusOK)
	a.browser().signIn(i, as("4", "\u212Aim@example.com")).want(http.StatusForbidden)
	a.browser().signIn(i, as("5", "x@exa\u017Fple.com")).want(http.StatusForbidden)

	b = a.browser()
	b.signIn(i, as("6", "new@example.com")).want(http.StatusOK)
	if account := b.account(); account["role"] != "viewer" || account["name"] != "Someone" {
		t.Errorf("someone new is %v", account)
	}
	a.exec("UPDATE plotgres.users SET active = false WHERE id = $1", bob)
	a.browser().signIn(i, as("3", "bob@example.com")).want(http.StatusForbidden)
}

func TestPasswordsOff(t *testing.T) {
	t.Parallel()
	i := newIDP(t)
	configured := i.configured()
	configured.DefaultRole = ""
	a := newApp(t, configured, true)
	ada, bob := a.user("ada@example.com", "administrator"), a.user("bob@example.com", "administrator")
	a.browser().signIn(i, as("9", "new@example.com")).want(http.StatusForbidden).wantError("no_account")
	b := a.browser()
	b.signIn(i, as("1", "ada@example.com")).want(http.StatusOK)
	other := a.browser()
	other.signIn(i, as("2", "bob@example.com")).want(http.StatusOK)

	b.send("PATCH", "/api/users/"+bob, object{"role": "viewer"}).want(http.StatusOK)
	// Now Ada is the last one.
	identity := a.text("SELECT id::text FROM plotgres.user_identities WHERE user_id = $1", ada)
	b.send("DELETE", "/api/account/identities/"+identity, nil).want(http.StatusConflict).wantError("only_way_in")
	b.send("DELETE", "/api/users/"+ada+"/identities/"+identity, nil).want(http.StatusConflict)
	b.send("PATCH", "/api/users/"+ada, object{"role": "viewer"}).want(http.StatusConflict).wantError("last_administrator")
	// A new user is possible, because the provider can connect the email.
	b.send("POST", "/api/users", object{"email": "cy@example.com", "name": "Cy", "role": "viewer"}).want(http.StatusCreated)
	b.send("POST", "/api/users", object{"email": "cy@other.test", "name": "Cy", "role": "viewer"}).want(http.StatusUnprocessableEntity)
}

func TestAddingTheProviderToAnAccount(t *testing.T) {
	t.Parallel()
	i := newIDP(t)
	configured := i.configured()
	configured.AllowedDomains, configured.DefaultRole = nil, ""
	a := newApp(t, configured, false)
	ada := a.user("ada@example.com", "editor")
	a.browser().signIn(i, nil).want(http.StatusForbidden).wantError("no_account") // The email proves nothing.
	b := a.session(ada)
	// After the password, which other tests check, the flow names the user.
	adding := func(b *browser) (address string) {
		w := httptest.NewRecorder()
		f := newFlow()
		f.AddTo, f.ReturnTo = ada, "/account"
		m, err := a.saml.provider.source.get(t.Context(), false)
		if err != nil {
			t.Fatal(err)
		}
		if address, err = a.saml.provider.request(m, f); err != nil {
			t.Fatal(err)
		}
		if err := a.saml.flows.Send(w, f, address); err != nil {
			t.Fatal(err)
		}
		b.cookies["plotgres_sign_in"] = w.Result().Cookies()[0].Value
		return address
	}
	someoneElse := a.session(a.user("bob@example.com", "editor"))
	someoneElse.answer(i, adding(someoneElse), nil).want(http.StatusForbidden).wantError("other_person")
	nobody := a.browser()
	nobody.answer(i, adding(nobody), nil).want(http.StatusUnauthorized)
	b.answer(i, adding(b), nil).want(http.StatusOK)

	again := a.browser()
	again.signIn(i, nil).want(http.StatusOK)
	if account := again.account(); account["id"] != ada {
		t.Errorf("the provider leads to %v", account)
	}
	methods := b.send("GET", "/api/account/identities", nil).want(http.StatusOK)
	if !strings.Contains(methods.text, `"can_connect":false`) || !strings.Contains(methods.text, `"provider":"Example Inc."`) {
		t.Errorf("the account shows %s", methods.text)
	}
}

// TestOpenIDConnectIsApart has a provider with the same name in both protocols, as Keycloak.
func TestOpenIDConnectIsApart(t *testing.T) {
	t.Parallel()
	i := newIDP(t)
	a := newApp(t, i.configured(), false)
	victim := a.user("victim@example.com", "administrator")
	a.exec("INSERT INTO plotgres.user_identities (user_id, issuer, subject) VALUES ($1, $2, 'ada'), ($1, 'https://other.test', 'persistent ada')", victim, i.entityID)
	b := a.browser()
	b.signIn(i, as("ada", "new@example.com")).want(http.StatusOK)
	if account := b.account(); account["id"] == victim {
		t.Error("the identifier of SAML opens the account of someone with OpenID Connect")
	}
}

func TestMetadataOfPlotgres(t *testing.T) {
	t.Parallel()
	i := newIDP(t)
	configured := i.configured()
	configured.EntityID = "urn:example:plotgres"
	a := newApp(t, configured, false)
	got := a.browser().send("GET", "/api/sign-in/saml/metadata", nil).want(http.StatusOK)
	var described struct {
		EntityID string `xml:"entityID,attr"`
		Role     struct {
			Signed   string     `xml:"AuthnRequestsSigned,attr"`
			Keys     []struct{} `xml:"KeyDescriptor"`
			Format   string     `xml:"NameIDFormat"`
			Services []struct {
				Binding, Location string `xml:",attr"`
			} `xml:"AssertionConsumerService"`
		} `xml:"SPSSODescriptor"`
	}
	if err := xml.Unmarshal([]byte(got.text), &described); err != nil {
		t.Fatal(err)
	}
	if role := described.Role; described.EntityID != "urn:example:plotgres" || role.Signed != "false" || len(role.Keys) != 0 || !strings.HasSuffix(role.Format, ":persistent") ||
		len(role.Services) != 1 || role.Services[0].Location != home.To("/api/sign-in/saml/acs") || !strings.HasSuffix(role.Services[0].Binding, ":HTTP-POST") {
		t.Errorf("the metadata is %s", got.text)
	}

	admin := a.session(a.user("ada@example.com", "administrator"))
	settings := admin.send("GET", "/api/sign-in/settings", nil).want(http.StatusOK)
	for _, want := range []string{`"entity_id":"urn:example:plotgres"`, `"redirect_url":"` + home.String() + `/api/sign-in/saml/acs"`, `"metadata_url":"` + home.String() + `/api/sign-in/saml/metadata"`} {
		if !strings.Contains(settings.text, want) {
			t.Errorf("the settings are %s, without %s", settings.text, want)
		}
	}

	none := newApp(t, nil, false)
	none.browser().send("GET", "/api/sign-in/saml/metadata", nil).want(http.StatusNotFound)
	none.browser().send("POST", "/api/sign-in/saml", object{"return_to": "/"}).want(http.StatusNotFound)
	none.browser().complete("a", "b").want(http.StatusNotFound)
}

func TestMetadataFromAnAddress(t *testing.T) {
	t.Parallel()
	i, next := newIDP(t), newIDP(t)
	next.entityID = i.entityID
	var (
		mu       sync.Mutex
		status   = http.StatusInternalServerError
		document = i.metadata("https://idp.test/sign-in", i.cert)
		requests int
	)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		requests++
		if status == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, document)
	}))
	t.Cleanup(web.Close)
	set := func(newStatus int, newDocument string) {
		mu.Lock()
		defer mu.Unlock()
		status, document = newStatus, newDocument
	}
	configured := i.configured()
	configured.MetadataFile, configured.MetadataURL = "", strings.Replace(web.URL, "127.0.0.1", "localhost", 1)+"/metadata"
	databaseURL := storetest.New(t)
	a := openApp(t, databaseURL, configured, false, pgdial.NewDialer(nil, nil))
	source := a.saml.provider.source
	later := func(age time.Duration) { // Time goes by.
		source.mu.Lock()
		defer source.mu.Unlock()
		source.asked = time.Now().Add(-age)
		if source.known != nil {
			source.known.read = time.Now().Add(-age)
		}
	}
	start := func(want int) reply {
		t.Helper()
		return a.browser().send("POST", "/api/sign-in/saml", object{"return_to": "/"}).want(want)
	}

	// A provider that is down does not stop the start, and is not asked all the time.
	a.saml.provider.Load(t.Context())
	if !strings.Contains(a.logs.String(), "status 500") {
		t.Errorf("the log is %s", a.logs)
	}
	start(http.StatusBadGateway).wantError("provider_failed")
	if requests != 1 {
		t.Errorf("%d requests, want 1", requests)
	}
	later(firstRetryDelay)
	set(http.StatusFound, document)
	start(http.StatusBadGateway)
	later(firstRetryDelay)
	set(http.StatusOK, strings.Repeat(" ", maxMetadata+1))
	start(http.StatusBadGateway)
	later(firstRetryDelay)
	set(http.StatusOK, i.metadata("https://idp.test/sign-in", i.cert))
	start(http.StatusOK)
	a.user("admin@example.com", "administrator")
	a.browser().signIn(i, nil).want(http.StatusOK)
	before := requests

	// It is read again after an hour, and at once for a new certificate.
	later(30 * time.Minute)
	source.refresh(t.Context())
	start(http.StatusOK)
	if requests != before {
		t.Error("the metadata is read too often")
	}
	set(http.StatusOK, i.metadata("https://idp.test/sign-in", next.cert))
	a.browser().signIn(next, nil).want(http.StatusOK)
	a.browser().signIn(i, nil).want(http.StatusForbidden)

	// While it cannot be read, the last one is used, but not for ever.
	set(http.StatusInternalServerError, "")
	later(2 * metadataLifetime)
	source.refresh(t.Context())
	a.browser().signIn(next, nil).want(http.StatusOK)
	later(longestUse)
	start(http.StatusBadGateway)

	// Another provider at the same address would make everyone new.
	set(http.StatusOK, next.metadata("https://idp.test/sign-in", next.cert))
	later(2 * metadataLifetime)
	source.refresh(t.Context())
	start(http.StatusOK)
	stranger := newIDP(t)
	stranger.entityID = "https://stranger.test"
	set(http.StatusOK, stranger.metadata("https://idp.test/sign-in", stranger.cert))
	later(2 * metadataLifetime)
	source.refresh(t.Context())
	a.browser().signIn(next, nil).want(http.StatusOK)
	if !strings.Contains(a.logs.String(), "another entity ID") {
		t.Errorf("the log does not name the other provider: %s", a.logs)
	}
}

func TestPersonalDataStaysOutOfTheLog(t *testing.T) {
	t.Parallel()
	i := newIDP(t)
	a := newApp(t, i.configured(), false)
	a.user("admin@example.com", "administrator")
	const marker = "zanzibar"
	a.browser().signIn(i, as(marker, marker+"@example.com")).want(http.StatusOK)
	a.browser().signIn(i, as(marker, marker+"@other.test")).want(http.StatusForbidden)
	a.browser().signIn(i, func(a *answer) { as(marker, marker+"@example.com")(a); a.audience = "x" }).want(http.StatusForbidden)
	a.browser().signIn(i, func(a *answer) { as(marker, marker+"@example.com")(a); a.format = "" }).want(http.StatusForbidden)
	if strings.Contains(a.logs.String(), marker) || strings.Contains(a.logs.String(), "SAMLResponse") {
		t.Errorf("the log has the person: %s", a.logs)
	}
}

func TestDialerDecidesWhereTheMetadataIs(t *testing.T) {
	t.Parallel()
	i := newIDP(t)
	configured := i.configured()
	// An address that no setting allows.
	configured.MetadataFile, configured.MetadataURL = "", "https://169.254.169.254/latest/meta-data"
	a := newApp(t, configured, false)
	a.browser().send("POST", "/api/sign-in/saml", object{"return_to": "/"}).want(http.StatusBadGateway)
	if !strings.Contains(a.logs.String(), "169.254.169.254") {
		t.Errorf("the log does not say why: %s", a.logs)
	}
}

// TestTheProviderIsDownAtTheStart has people who came from it before.
func TestTheProviderIsDownAtTheStart(t *testing.T) {
	t.Parallel()
	i := newIDP(t)
	var down atomic.Bool
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, i.metadata("https://idp.test/sign-in", i.cert))
	}))
	t.Cleanup(web.Close)
	configured := i.configured()
	configured.MetadataFile, configured.MetadataURL = "", strings.Replace(web.URL, "127.0.0.1", "localhost", 1)+"/metadata"
	databaseURL := storetest.New(t)
	open := func() *app { return openApp(t, databaseURL, configured, true, pgdial.NewDialer(nil, nil)) }
	warned := func(a *app) bool {
		a.auth.WarnIfLockedOut(t.Context())
		return strings.Contains(a.logs.String(), "no administrator can sign in")
	}
	a := open()
	ada, bob := a.user("ada@example.com", "administrator"), a.user("bob@example.com", "administrator")
	a.browser().signIn(i, as("1", "ada@example.com")).want(http.StatusOK)

	down.Store(true)
	a = open()
	a.browser().send("POST", "/api/sign-in/saml", object{"return_to": "/"}).want(http.StatusBadGateway)
	if warned(a) {
		t.Error("the log says that nobody can sign in, but it is only the provider that is down")
	}
	b := a.session(bob)
	users := b.send("GET", "/api/users", nil).want(http.StatusOK)
	if !strings.Contains(users.text, `"connected_providers":["Example Inc."]`) || strings.Count(users.text, `"has_identity":true`) != 1 {
		t.Errorf("the users are %s", users.text)
	}
	if settings := b.send("GET", "/api/sign-in/settings", nil); !strings.Contains(settings.text, "metadata cannot be read") {
		t.Errorf("the settings are %s", settings.text)
	}
	// Ada is the only one who can sign in, so Bob can go and she cannot.
	b.send("PATCH", "/api/users/"+ada, object{"role": "viewer"}).want(http.StatusConflict).wantError("last_administrator")
	a.session(ada).send("PATCH", "/api/users/"+bob, object{"role": "viewer"}).want(http.StatusOK)

	// If the database does not answer at the start, the name is found later.
	source := a.saml.provider.source
	source.issuer.Store(nil)
	source.refresh(t.Context())
	if source.issuer.Load() == nil {
		t.Error("the name of the provider is not looked for again")
	}

	// The name belongs to the address. Another provider would not let Ada in.
	configured.MetadataURL += "/other"
	if a = open(); !warned(a) {
		t.Error("a provider that was never seen has the name of another one")
	}
	down.Store(false)
	a = open()
	if name := a.text("SELECT metadata_url || ' ' || issuer FROM plotgres.saml_provider"); name != configured.MetadataURL+" saml:https://idp.test/entity" {
		t.Errorf("stored is %s", name)
	}
}
