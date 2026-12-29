//go:build integration

package auth

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Sealos/plotgres/internal/address"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store/storetest"
)

// phone is an authenticator app.
type phone struct {
	app    *app
	secret []byte
}

// clock lets a test decide when it is.
func (a *app) clock() (advance func(time.Duration)) {
	var mu sync.Mutex
	now := time.Now()
	a.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	return func(d time.Duration) { mu.Lock(); defer mu.Unlock(); now = now.Add(d) }
}

func (p phone) code() string { return codeOf(p.secret, periodAt(p.app.now())) }

func (p phone) wrongCode() string {
	valid := map[string]bool{}
	for offset := int64(-1); offset <= 1; offset++ {
		valid[codeOf(p.secret, periodAt(p.app.now())+offset)] = true
	}
	for _, code := range []string{"000000", "111111", "222222", "333333"} {
		if !valid[code] {
			return code
		}
	}
	return ""
}

func (a *app) phoneFrom(setup object) phone {
	a.t.Helper()
	secret, err := base32Text.DecodeString(setup["secret"].(string))
	if err != nil || !strings.Contains(setup["address"].(string), setup["secret"].(string)) {
		a.t.Fatalf("setup %v: %v", setup, err)
	}
	return phone{a, secret}
}

const secondFactorPath = "/api/account/second-factor"

// protect sets up a second factor for the user of c, and returns the recovery codes too.
func (c *client) protect(password string) (phone, []string) {
	c.app.t.Helper()
	setup := c.send("POST", secondFactorPath, object{"password": password}).want(http.StatusOK).decode()
	p := c.app.phoneFrom(setup)
	var codes []string
	for _, code := range c.send("PUT", secondFactorPath, object{"ticket": setup["ticket"], "code": p.code()}).want(http.StatusOK).decode()["recovery_codes"].([]any) {
		codes = append(codes, code.(string))
	}
	return p, codes
}

func (c *client) signInWith(email, password, code string) response {
	c.app.t.Helper()
	return c.send("POST", "/api/session", object{"email": email, "password": password, "code": code})
}

func (a *app) actions(action string) int {
	return a.count("audit_events WHERE action = '" + action + "'")
}

func TestSigningInWithASecondFactor(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	advance := a.clock()
	admin := a.administrator()
	other := a.signedIn(adminEmail, adminPassword)
	p, recovery := admin.protect(adminPassword)
	if len(recovery) != recoveryCodes {
		t.Errorf("recovery codes: %v", recovery)
	}
	other.send("GET", "/api/account", nil).want(http.StatusUnauthorized) // It proved less.
	admin.send("GET", "/api/account", nil).want(http.StatusOK)

	c := a.client()
	c.signIn(adminEmail, adminPassword).wantError(http.StatusForbidden, "second_factor_required")
	if c.cookie != nil {
		t.Fatal("a session began without the code")
	}
	// Whoever goes no further has the password, so there is a trace of it.
	if a.actions("second_factor_asked") != 1 || !strings.Contains(a.logs.String(), "second factor asked for") {
		t.Error("a right password without a code left no trace")
	}
	// Nothing tells a stranger that there is a second factor.
	c.signIn(adminEmail, "wrong password").wantError(http.StatusUnauthorized, "invalid_credentials")
	c.signInWith(adminEmail, "wrong password", p.code()).wantError(http.StatusUnauthorized, "invalid_credentials")
	// The code of the setup was used then.
	c.signInWith(adminEmail, adminPassword, p.code()).wantError(http.StatusForbidden, "wrong_code")
	advance(codePeriod)
	code := p.code()
	c.signInWith(adminEmail, adminPassword, " "+code[:3]+" "+code[3:]).want(http.StatusOK)
	a.client().signInWith(adminEmail, adminPassword, code).wantError(http.StatusForbidden, "wrong_code")

	// A recovery code works once.
	a.client().signInWith(adminEmail, adminPassword, strings.ToUpper(recovery[3])).want(http.StatusOK)
	a.client().signInWith(adminEmail, adminPassword, recovery[3]).wantError(http.StatusForbidden, "wrong_code")
	if own := c.send("GET", "/api/account/identities", nil).want(http.StatusOK).decode()["second_factor"].(object); own["since"] == nil || own["recovery_codes"] != 9.0 || own["required"] != false {
		t.Errorf("second factor: %v", own)
	}
	if a.actions("second_factor_added") != 1 || a.actions("recovery_code_used") != 1 || a.actions("sign_in_failed") != 5 {
		t.Errorf("events: %d %d %d", a.actions("second_factor_added"), a.actions("recovery_code_used"), a.actions("sign_in_failed"))
	}

	// Neither the secret nor the codes can be read from the database or the log.
	var stored []byte
	if err := a.db.QueryRow(t.Context(), "SELECT secret FROM plotgres.second_factors").Scan(&stored); err != nil || strings.Contains(string(stored), string(p.secret)) {
		t.Errorf("the secret is not encrypted: %v", err)
	}
	for _, secret := range append([]string{base32Text.EncodeToString(p.secret), code}, recovery...) {
		if strings.Contains(a.logs.String(), secret) {
			t.Error("a secret is in the log")
		}
	}
}

func TestOneCodeOpensOneSession(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	advance := a.clock()
	p, recovery := a.administrator().protect(adminPassword)
	advance(codePeriod)
	for _, code := range []string{p.code(), recovery[0]} {
		var attempts sync.WaitGroup
		statuses := make(chan int, 8)
		for range cap(statuses) {
			attempts.Go(func() { statuses <- a.client().signInWith(adminEmail, adminPassword, code).Code })
		}
		attempts.Wait()
		close(statuses)
		worked := 0
		for status := range statuses {
			if status == http.StatusOK {
				worked++
			}
		}
		if worked != 1 {
			t.Errorf("a code worked %d times", worked)
		}
	}
}

func TestWrongCodesStopCodes(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	advance := a.clock()
	p, recovery := a.administrator().protect(adminPassword)
	advance(codePeriod)
	try := func(code string) response { return a.client().signInWith(adminEmail, adminPassword, code) }
	for range freeFailures + 1 {
		try(p.wrongCode()).wantError(http.StatusForbidden, "wrong_code")
	}
	try(p.code()).wantError(http.StatusTooManyRequests, "codes_stopped")
	// A wrong password says nothing about it.
	a.client().signInWith(adminEmail, "wrong password", p.code()).wantError(http.StatusUnauthorized, "invalid_credentials")
	try(recovery[0]).want(http.StatusOK)
	advance(firstStop)
	try(p.wrongCode()).wantError(http.StatusForbidden, "wrong_code")
	advance(firstStop)
	try(p.code()).wantError(http.StatusTooManyRequests, "codes_stopped") // Twice as long now.
	advance(firstStop)
	try(p.code()).want(http.StatusOK)
	advance(codePeriod)
	for range freeFailures {
		try(p.wrongCode()).wantError(http.StatusForbidden, "wrong_code")
	}
	try(p.code()).want(http.StatusOK) // The count began anew.

	now := time.Now()
	for failures, want := range map[int]time.Duration{freeFailures: 0, freeFailures + 1: time.Minute, freeFailures + 3: 4 * time.Minute, freeFailures + 7: time.Hour, 1000: time.Hour} {
		if until := stopAfter(failures, now); (until == nil) != (want == 0) || until != nil && until.Sub(now) != want {
			t.Errorf("after %d: %v", failures, until)
		}
	}
}

func TestSettingUpNeedsThePasswordAndTheCode(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	advance := a.clock()
	admin := a.administrator()
	admin.send("POST", secondFactorPath, object{"password": "wrong password"}).wantError(http.StatusForbidden, "wrong_password")
	early := admin.send("POST", secondFactorPath, object{"password": adminPassword}).want(http.StatusOK).decode()
	first := a.phoneFrom(early)
	admin.send("PUT", secondFactorPath, object{"ticket": early["ticket"], "code": first.wrongCode()}).wantError(http.StatusForbidden, "wrong_code")
	admin.send("PUT", secondFactorPath, object{"ticket": "nonsense", "code": first.code()}).wantError(http.StatusConflict, "setup_expired")
	if a.count("second_factors") != 0 {
		t.Fatal("something was stored without a proof")
	}

	p, _ := admin.protect(adminPassword)
	// What was begun before must not replace it, for example by someone with a stolen session.
	admin.send("PUT", secondFactorPath, object{"ticket": early["ticket"], "code": first.code()}).wantError(http.StatusConflict, "setup_expired")
	admin.send("POST", secondFactorPath, object{"password": adminPassword}).wantError(http.StatusForbidden, "second_factor_required")
	advance(codePeriod)
	next := admin.send("POST", secondFactorPath, object{"password": adminPassword, "code": p.code()}).want(http.StatusOK).decode()
	advance(ticketLifetime)
	admin.send("PUT", secondFactorPath, object{"ticket": next["ticket"], "code": a.phoneFrom(next).code()}).wantError(http.StatusConflict, "setup_expired")
	next = admin.send("POST", secondFactorPath, object{"password": adminPassword, "code": p.code()}).want(http.StatusOK).decode()
	// The ticket of one is nothing for another.
	admin.create("bo@example.com", server.RoleViewer)
	bo := a.signedIn("bo@example.com", passwordOf("bo@example.com"))
	bo.send("PUT", secondFactorPath, object{"ticket": next["ticket"], "code": a.phoneFrom(next).code()}).wantError(http.StatusConflict, "setup_expired")
	admin.send("PUT", secondFactorPath, object{"ticket": next["ticket"], "code": a.phoneFrom(next).code()}).want(http.StatusOK)
	advance(codePeriod)
	a.client().signInWith(adminEmail, adminPassword, p.code()).wantError(http.StatusForbidden, "wrong_code")
	p = a.phoneFrom(next)
	a.client().signInWith(adminEmail, adminPassword, p.code()).want(http.StatusOK)

	advance(codePeriod)
	warnings := a.count("audit_event_changes WHERE field = 'second_factor'")
	admin.send("DELETE", secondFactorPath, object{"password": adminPassword, "code": p.wrongCode()}).wantError(http.StatusForbidden, "wrong_code")
	if a.count("audit_event_changes WHERE field = 'second_factor'") != warnings+1 {
		t.Error("a wrong code in the account is not recorded")
	}
	admin.send("DELETE", secondFactorPath, object{"password": adminPassword}).wantError(http.StatusForbidden, "second_factor_required")
	admin.send("DELETE", secondFactorPath, object{"password": adminPassword, "code": p.code()}).want(http.StatusNoContent)
	a.client().signIn(adminEmail, adminPassword).want(http.StatusOK)
	bo.send("DELETE", secondFactorPath, object{"password": passwordOf("bo@example.com")}).wantError(http.StatusConflict, "no_second_factor")
	if a.actions("second_factor_removed") != 1 {
		t.Error("the removal is not recorded")
	}
}

func TestRequiringASecondFactor(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	advance := a.clock()
	admin := a.administrator()
	admin.create("bo@example.com", server.RoleEditor)
	bo := a.signedIn("bo@example.com", passwordOf("bo@example.com"))
	const settings = "/api/sign-in/settings"
	a.client().send("POST", "/api/second-factor", object{"email": "bo@example.com", "password": passwordOf("bo@example.com")}).
		wantError(http.StatusConflict, "no_second_factor")
	// The same for a wrong password, so that nobody can try some there.
	a.client().send("POST", "/api/second-factor", object{"email": "bo@example.com", "password": "wrong password"}).
		wantError(http.StatusConflict, "no_second_factor")
	bo.send("PUT", settings, object{"second_factor_required": true}).want(http.StatusForbidden)
	admin.send("PUT", settings, object{"second_factor_required": true}).wantError(http.StatusConflict, "own_second_factor_first")
	p, _ := admin.protect(adminPassword)
	if got := admin.send("PUT", settings, object{"second_factor_required": true}).want(http.StatusOK).decode()["second_factor_required"]; got != true {
		t.Errorf("required = %v", got)
	}
	admin.send("GET", "/api/account", nil).want(http.StatusOK)
	bo.send("GET", "/api/account", nil).want(http.StatusUnauthorized)

	// Whoever has none sets it up before there is a session.
	c, credentials := a.client(), object{"email": "bo@example.com", "password": passwordOf("bo@example.com")}
	c.send("POST", "/api/session", credentials).wantError(http.StatusForbidden, "second_factor_setup_required")
	c.send("POST", "/api/second-factor", object{"email": "bo@example.com", "password": "wrong password"}).wantError(http.StatusUnauthorized, "invalid_credentials")
	setup := c.send("POST", "/api/second-factor", credentials).want(http.StatusOK).decode()
	if n := a.actions("second_factor_asked"); n != 2 {
		t.Errorf("%d traces of a right password without a second factor", n)
	}
	phoneOfBo := a.phoneFrom(setup)
	with := func(code string) object {
		return object{"email": credentials["email"], "password": credentials["password"], "ticket": setup["ticket"], "code": code}
	}
	c.send("POST", "/api/session", with(phoneOfBo.wrongCode())).wantError(http.StatusForbidden, "wrong_code")
	if c.cookie != nil {
		t.Fatal("a session began without a second factor")
	}
	// A mistake there is no sign that somebody else has the password.
	if n := a.count("audit_event_changes WHERE field = 'second_factor'"); n != 0 {
		t.Errorf("%d warnings about a second factor that was not there", n)
	}
	if codes := c.send("POST", "/api/session", with(phoneOfBo.code())).want(http.StatusOK).decode()["recovery_codes"].([]any); len(codes) != recoveryCodes {
		t.Errorf("recovery codes: %v", codes)
	}
	c.send("GET", "/api/account", nil).want(http.StatusOK)
	// It is nobody else's way in: from now on, the code is needed.
	a.client().send("POST", "/api/second-factor", credentials).wantError(http.StatusForbidden, "second_factor_required")
	advance(codePeriod)
	a.client().send("POST", "/api/session", with(phoneOfBo.wrongCode())).wantError(http.StatusForbidden, "wrong_code")
	c.send("DELETE", secondFactorPath, object{"password": passwordOf("bo@example.com"), "code": phoneOfBo.code()}).wantError(http.StatusConflict, "second_factor_is_required")

	admin.send("PUT", settings, object{"second_factor_required": false}).want(http.StatusOK)
	a.client().signInWith(adminEmail, adminPassword, p.code()).want(http.StatusOK) // Those who have one are still asked.
	if a.actions("sign_in_settings_changed") != 2 {
		t.Error("the changes are not recorded")
	}
}

func TestTheEnvironmentRequiresASecondFactor(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.clock()
	admin := a.administrator()
	required := true
	a.methods.RequireSecondFactor = &required
	admin.send("PUT", "/api/sign-in/settings", object{"second_factor_required": false}).wantError(http.StatusConflict, "set_by_environment")
	if got := admin.send("GET", "/api/sign-in/settings", nil).want(http.StatusOK).decode(); got["second_factor_required"] != true || got["second_factor_set_by_environment"] != true {
		t.Errorf("settings: %v", got)
	}
	// Someone who came from a provider is not asked.
	admin.create("bo@example.com", server.RoleViewer)
	a.exec("INSERT INTO plotgres.sessions (token_hash, user_id, expires_at, password_only) SELECT sha256('x'), id, now() + interval '1 day', false FROM plotgres.users WHERE email = 'bo@example.com'")
	if err := a.endWeakSessions(t.Context()); err != nil {
		t.Fatal(err)
	}
	admin.send("GET", "/api/account", nil).want(http.StatusUnauthorized)
	if a.count("sessions") != 1 {
		t.Error("the session from the provider ended too")
	}
}

func TestSetupWhereASecondFactorIsRequired(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.clock()
	required := true
	a.methods.RequireSecondFactor = &required
	c := a.administrator()
	if c.cookie != nil || a.count("sessions") != 0 {
		t.Error("the first administrator is signed in without a second factor")
	}
	c.signIn(adminEmail, adminPassword).wantError(http.StatusForbidden, "second_factor_setup_required")
}

func TestResettingASecondFactor(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	advance := a.clock()
	admin := a.administrator()
	id := admin.create("bo@example.com", server.RoleEditor)
	bo := a.signedIn("bo@example.com", passwordOf("bo@example.com"))
	path := "/api/users/" + id + "/second-factor"
	admin.send("DELETE", path, nil).wantError(http.StatusConflict, "no_second_factor")
	bo.protect(passwordOf("bo@example.com"))
	// Another password changes nothing about it, also not by a link.
	link := admin.send("POST", "/api/users/"+id+"/password-link", object{"has_password": true}).want(http.StatusCreated).decode()["token"]
	a.client().send("POST", "/api/password-link", object{"token": link, "password": passwordOf("bo@example.com")}).want(http.StatusNoContent)
	a.client().signIn("bo@example.com", passwordOf("bo@example.com")).wantError(http.StatusForbidden, "second_factor_required")
	bo.send("DELETE", path, nil).want(http.StatusUnauthorized)

	admin.send("DELETE", path, nil).want(http.StatusNoContent)
	a.client().signIn("bo@example.com", passwordOf("bo@example.com")).want(http.StatusOK)
	if a.actions("second_factor_reset") != 1 {
		t.Error("the reset is not recorded")
	}
	admin.protect(adminPassword)
	own := admin.send("GET", "/api/account", nil).want(http.StatusOK).decode()["id"].(string)
	admin.send("DELETE", "/api/users/"+own+"/second-factor", nil).wantError(http.StatusForbidden, "own_second_factor")

	// The way back for the last administrator.
	advance(codePeriod)
	recovered, err := a.RecoverAdministrator(t.Context(), adminEmail)
	if err != nil || !recovered.SecondFactor {
		t.Fatalf("recovery: %+v, %v", recovered, err)
	}
	_, token, _ := strings.Cut(recovered.Path, "#")
	a.client().send("POST", "/api/password-link", object{"token": token, "password": adminPassword}).want(http.StatusNoContent)
	a.client().signIn(adminEmail, adminPassword).want(http.StatusOK)
}

func TestSecondFactorsAfterAChangeOfTheKey(t *testing.T) {
	t.Parallel()
	database := storetest.New(t)
	a := openApp(t, database, address.Public{})
	advance := a.clock()
	p, recovery := a.administrator().protect(adminPassword)
	next := config.NewSecret([]byte(strings.Repeat("k", 32)))
	former := config.NewSecret(make([]byte, 32))
	use := func(current config.Secret, previous ...config.Secret) {
		a.methods.Keys = keysOf(t, current, previous...)
		advance(codePeriod)
	}
	use(next)
	a.client().signInWith(adminEmail, adminPassword, p.code()).wantError(http.StatusConflict, "second_factor_unreadable")
	a.client().signInWith(adminEmail, adminPassword, recovery[0]).want(http.StatusOK)
	use(next, former)
	a.client().signInWith(adminEmail, adminPassword, p.code()).want(http.StatusOK)
	use(next) // Signing in encrypted it with the new key.
	a.client().signInWith(adminEmail, adminPassword, p.code()).want(http.StatusOK)

	// The secret of one user is nothing for another.
	a.exec("UPDATE plotgres.second_factors SET secret = '\\x00'")
	advance(codePeriod)
	a.client().signInWith(adminEmail, adminPassword, p.code()).wantError(http.StatusConflict, "second_factor_unreadable")
}

// Whoever signs in to allow an application is asked for a code again a moment later, and the app still shows the same one.
func TestACodeThatWasJustUsedIsNoWrongOne(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	advance := a.clock()
	p, _ := a.administrator().protect(adminPassword)
	advance(codePeriod)
	c := a.client()
	used := p.code()
	c.signInWith(adminEmail, adminPassword, used).want(http.StatusOK)
	confirm := func(code string) response {
		return c.send("POST", secondFactorPath, object{"password": adminPassword, "code": code})
	}
	for range freeFailures + 2 { // More than would stop all codes.
		confirm(used).wantError(http.StatusForbidden, "code_used")
	}
	if n := a.actions("sign_in_failed"); n != 0 {
		t.Errorf("%d failed sign-ins are recorded", n)
	}
	if n := a.count("second_factors WHERE failures <> 0 OR stopped_until IS NOT NULL"); n != 0 {
		t.Error("a used code counts as a wrong one")
	}

	// Nobody learns without a session that the code was right, and there it is a warning.
	a.client().signInWith(adminEmail, adminPassword, used).wantError(http.StatusForbidden, "wrong_code")
	if a.count("audit_event_changes WHERE field = 'second_factor'") != 1 || a.count("second_factors WHERE failures = 1") != 1 {
		t.Error("a used code at the sign-in is not recorded and counted")
	}
	confirm(p.wrongCode()).wantError(http.StatusForbidden, "wrong_code")
	if a.count("second_factors WHERE failures = 2") != 1 {
		t.Error("a wrong code in the account does not count")
	}

	advance(codePeriod)
	confirm(p.code()).want(http.StatusOK)
	confirm(p.code()).wantError(http.StatusForbidden, "code_used")
	// One that is too old is a wrong one again.
	advance(2 * codePeriod)
	confirm(used).wantError(http.StatusForbidden, "wrong_code")
}
