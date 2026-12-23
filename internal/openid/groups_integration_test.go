//go:build integration

package openid

import (
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
)

func groupID(n int) string { return fmt.Sprintf("0760b6cf-170e-4a14-91b3-%012d", n) }

// mapGroup gives a role to a group, without an administrator.
func (a *app) mapGroup(provider, group, role string) {
	a.t.Helper()
	a.exec("INSERT INTO plotgres.group_mappings (provider, group_name, role) VALUES ($1, $2, $3)", provider, group, role)
}

func TestGroupsThatDoNotFitInTheToken(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	a := newApp(t, with(config.OpenIDProvider{ID: config.Microsoft, Tenants: []string{tenant}, AllowedDomains: []string{"example.org"},
		DefaultRole: "viewer", Groups: config.Groups{Source: config.MicrosoftGroups, Identifiers: true}}), "", i.url)
	a.user("admin@example.com", "administrator")
	issuer := i.url + "/" + tenant + "/v2.0"
	for n := range 45 {
		a.mapGroup(config.Microsoft, groupID(n), "viewer")
	}
	a.exec("UPDATE plotgres.group_mappings SET role = 'editor' WHERE group_name = $1", groupID(44))
	// From a time when the roles of the app were read. Microsoft would refuse the whole request.
	a.mapGroup(config.Microsoft, "Readers", "viewer")
	a.mapGroup(config.OpenID, "secret group of another provider", "viewer")

	person := object{"email": "ada@example.org", "xms_edov": true, "tid": tenant}
	overage := func(more object) object {
		claims := object{"_claim_names": object{"groups": "src1"}, "_claim_sources": object{"src1": object{"endpoint": i.url + "/evil"}}}
		maps.Copy(claims, person)
		maps.Copy(claims, more)
		return claims
	}
	members := func(groups ...string) func([]string) (int, any) {
		return func(asked []string) (int, any) {
			found := slices.DeleteFunc(slices.Clone(asked), func(id string) bool { return !slices.Contains(groups, id) })
			// It also names one that nobody asked about.
			return http.StatusOK, object{"value": append(found, "Readers")}
		}
	}
	i.set(func() { i.graph = members(groupID(3), groupID(44)) })
	b := a.browser()
	b.signIn(i, "microsoft", issuer, overage(nil)).want(http.StatusOK)
	if who := b.account(); who["role"] != "editor" {
		t.Errorf("signed in as %v", who)
	}
	if !strings.Contains(i.scopes, graphScope) || strings.Contains(i.scopes, "Group") || strings.Contains(i.scopes, "Directory") {
		t.Errorf("the scopes are %q", i.scopes)
	}
	// Exactly the mapped groups of this provider, at most 20 at a time.
	if len(i.asked) != 3 || len(i.asked[0]) != 20 || len(i.asked[2]) != 5 || strings.Contains(fmt.Sprint(i.asked), "ea") {
		t.Errorf("asked %v", i.asked)
	}
	if i.count("/evil") != 0 {
		t.Error("the address in the token was used")
	}

	mapped := func() string {
		return a.text(`SELECT coalesce(string_agg(right(m.group_name, 2), ' ' ORDER BY m.group_name), 'none') FROM plotgres.identity_groups g JOIN plotgres.group_mappings m ON m.id = g.mapping_id`)
	}
	if got := mapped(); got != "03 44" {
		t.Errorf("the groups are %s", got)
	}
	// Only the mapped ones were asked about, so nobody knows how many there are.
	const counted = "SELECT coalesce(group_count::text, 'not known') FROM plotgres.user_identities"
	if got := a.text(counted); got != "not known" {
		t.Errorf("the number of groups is %s", got)
	}
	// Without an answer, nobody guesses.
	for name, graph := range map[string]func([]string) (int, any){
		"refused": func([]string) (int, any) {
			return http.StatusForbidden, object{"error": object{"code": "Authorization_RequestDenied"}}
		},
		"broken":      func([]string) (int, any) { return http.StatusInternalServerError, "no" },
		"no list":     func([]string) (int, any) { return http.StatusOK, object{} },
		"wrong types": func([]string) (int, any) { return http.StatusOK, object{"value": []any{1}} },
		"only at first": func(asked []string) (int, any) {
			if asked[0] == groupID(0) {
				return http.StatusOK, object{"value": []string{groupID(1)}}
			}
			return http.StatusTooManyRequests, object{}
		},
	} {
		i.set(func() { i.graph = graph })
		b.signIn(i, "microsoft", issuer, overage(nil)).want(http.StatusOK)
		if got := mapped(); got != "03 44" || b.account()["role"] != "editor" {
			t.Errorf("%s: the groups are %s", name, got)
		}
		if got := a.text("SELECT groups_problem FROM plotgres.user_identities"); got != "not_answered" {
			t.Errorf("%s: the problem is %s", name, got)
		}
	}
	if logs := a.logs.String(); !strings.Contains(logs, "Authorization_RequestDenied") || !strings.Contains(logs, "User.Read") || strings.Contains(logs, "Bearer") {
		t.Errorf("the log is %s", logs)
	}
	// A part of them in the token is not all of them.
	i.set(func() { i.graph = members(groupID(3)) })
	b.signIn(i, "microsoft", issuer, overage(object{"groups": []string{groupID(44)}})).want(http.StatusOK)
	if got := mapped(); got != "03" || b.account()["role"] != "viewer" {
		t.Errorf("the groups are %s", got)
	}
	// If they fit, Graph is not asked.
	asked := len(i.asked)
	claims := object{"groups": []string{groupID(44)}}
	maps.Copy(claims, person)
	b.signIn(i, "microsoft", issuer, claims).want(http.StatusOK)
	if got := mapped(); got != "44" || len(i.asked) != asked {
		t.Errorf("the groups are %s, and Graph was asked %d times", got, len(i.asked)-asked)
	}
	if got := a.text(counted); got != "1" {
		t.Errorf("the number of groups in the token is %s", got)
	}
}

func TestRolesOfAnApp(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	a := newApp(t, with(config.OpenIDProvider{ID: config.Microsoft, Tenants: []string{tenant}, DefaultRole: "viewer", Groups: config.Groups{Source: config.MicrosoftRoles}}), "", i.url)
	a.user("admin@example.com", "administrator")
	a.mapGroup(config.Microsoft, "Plotgres.Write", "editor")
	b := a.browser()
	b.signIn(i, "microsoft", i.url+"/"+tenant+"/v2.0", object{"email": "ada@example.org", "xms_edov": true, "tid": tenant, "roles": []string{"Plotgres.Write"}, "hasgroups": true}).want(http.StatusOK)
	if who := b.account(); who["role"] != "editor" {
		t.Errorf("signed in as %v", who)
	}
	if strings.Contains(i.scopes, "graph") {
		t.Errorf("the scopes are %q", i.scopes)
	}
}

// What a person can send themselves, and what is about someone else, gives nothing.
func TestNobodyAddsGroupsThemselves(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	provider := openID(i.url)
	provider.Groups = config.Groups{Source: "/resource_access/plotgres/roles", Scope: "groups", Administrators: true}
	a := newApp(t, with(provider), "", "")
	a.user("admin@example.com", "administrator")
	a.mapGroup(config.OpenID, "admins", "administrator")
	good := object{"email": "eve@example.org", "email_verified": true}
	admins := object{"plotgres": object{"roles": []string{"admins"}}}
	role := func(b *browser) any { return b.account()["role"] }

	b := a.browser()
	code, state := i.approve(b.begin("oidc"), i.url, good)
	b.send("POST", "/api/sign-in/oidc/complete", object{"code": code, "state": state, "groups": []string{"admins"}, "resource_access": admins, "role": "administrator"}).wantError("invalid_json")
	b.signIn(i, "oidc", i.url, good).want(http.StatusOK)
	if role(b) != string(server.RoleViewer) {
		t.Errorf("without groups: %v", b.account())
	}
	if !strings.HasSuffix(i.scopes, " groups") {
		t.Errorf("the scopes are %q", i.scopes)
	}
	for name, claims := range map[string]object{
		"other claims with a similar name": {"resource_access.plotgres.roles": []string{"admins"}, "/resource_access/plotgres/roles": []string{"admins"}, "groups": []string{"admins"}, "roles": []string{"admins"}},
		"another client":                   {"resource_access": object{"other": object{"roles": []string{"admins"}}}},
		"a name and an email like it":      {"name": "admins", "preferred_username": "admins"},
		"a text with several":              {"resource_access": object{"plotgres": object{"roles": "admins,other"}}},
	} {
		all := maps.Clone(good)
		maps.Copy(all, claims)
		b.signIn(i, "oidc", i.url, all).want(http.StatusOK)
		if role(b) != string(server.RoleViewer) {
			t.Errorf("%s: %v", name, b.account())
		}
	}
	// UserInfo about someone else.
	i.set(func() { i.info = object{"sub": "someone else", "resource_access": admins} })
	b.signIn(i, "oidc", i.url, good).want(http.StatusOK)
	if role(b) != string(server.RoleViewer) || a.text("SELECT groups_problem FROM plotgres.user_identities") != "not_answered" {
		t.Errorf("the groups of someone else make %v", b.account())
	}
	// A token that somebody else signed.
	i.set(func() { i.signer = newKey(t) })
	forged := maps.Clone(good)
	forged["resource_access"] = admins
	b.signIn(i, "oidc", i.url, forged).wantError("sign_in_not_confirmed")
	i.set(func() { i.signer = nil })
	if role(b) != string(server.RoleViewer) {
		t.Errorf("a forged token makes %v", b.account())
	}
	// And the real ones, first in UserInfo.
	i.set(func() { i.info = object{"sub": "person", "resource_access": admins} })
	b.signIn(i, "oidc", i.url, good).want(http.StatusOK)
	if role(b) != string(server.RoleAdministrator) {
		t.Errorf("the group makes %v", b.account())
	}
	// Wrong types keep what was. Without the claim, there is nothing.
	i.set(func() { i.info = object{"sub": "person", "resource_access": "admins"} })
	b.signIn(i, "oidc", i.url, good).want(http.StatusOK)
	if role(b) != string(server.RoleAdministrator) {
		t.Errorf("a claim of the wrong type makes %v", b.account())
	}
	i.set(func() { i.info = object{"sub": "person"} })
	b.signIn(i, "oidc", i.url, good).want(http.StatusOK)
	if role(b) != string(server.RoleViewer) {
		t.Errorf("without the claim: %v", b.account())
	}
}

// Someone who connects a provider to their account gets what its groups give at once.
func TestConnectingAProviderReadsTheGroups(t *testing.T) {
	t.Parallel()
	i := newIssuerServer(t)
	provider := openID(i.url)
	provider.Groups = config.Groups{Source: "groups"}
	a := newApp(t, with(provider), "", "")
	admin := a.session(a.user("admin@example.com", "administrator"))
	id := admin.send("POST", "/api/users", object{"email": "ada@example.com", "name": "Ada", "role": "viewer", "password": password}).want(http.StatusCreated).body["id"].(string)
	a.mapGroup(config.OpenID, "writers", "editor")
	b := a.session(id)
	address := b.send("POST", "/api/account/identities/oidc", object{"password": password}).want(http.StatusOK).body["url"].(string)
	code, state := i.approve(address, i.url, object{"groups": []string{"writers"}, "email": "x@example.org", "email_verified": true})
	b.complete("oidc", code, state).want(http.StatusOK)
	if who := b.account(); who["id"] != id || who["role"] != "editor" {
		t.Errorf("the account is %v", who)
	}
}

// Dex leaves the claim out for someone without groups, as many providers do.
func TestGroupsOfARealServer(t *testing.T) {
	t.Parallel()
	provider := openID(os.Getenv("PLOTGRES_TEST_OIDC_ISSUER"))
	provider.Groups = config.Groups{Source: "groups", Scope: "groups"}
	a := newApp(t, with(provider), "", "")
	a.user("admin@example.com", "administrator")
	a.mapGroup(config.OpenID, "Data Team", "editor")
	for email, want := range map[string]string{"greta@example.org": "editor 2", "nele@example.org": "viewer 0"} {
		b := a.browser()
		code, state := atDex(t, b.begin("oidc"), email)
		b.complete("oidc", code, state).want(http.StatusOK)
		got := a.text("SELECT u.role || ' ' || i.group_count FROM plotgres.users u JOIN plotgres.user_identities i ON i.user_id = u.id WHERE u.email = $1", email)
		if got != want {
			t.Errorf("%s: %s, want %s", email, got, want)
		}
	}
}
