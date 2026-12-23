package config

import (
	"maps"
	"reflect"
	"strings"
	"testing"
)

func groupSettings(more map[string]string) map[string]string {
	settings := map[string]string{
		"PLOTGRES_PUBLIC_URL": "https://plotgres.example", "PLOTGRES_OIDC_ISSUER": "https://login.example.com", "PLOTGRES_OIDC_CLIENT_ID": "a", "PLOTGRES_OIDC_CLIENT_SECRET": "hunter2",
		"PLOTGRES_MICROSOFT_CLIENT_ID": "a", "PLOTGRES_MICROSOFT_CLIENT_SECRET": "hunter2", "PLOTGRES_MICROSOFT_TENANTS": "72f988bf-86f1-41af-91ab-2d7cd011db47",
		"PLOTGRES_SAML_METADATA_URL": "https://login.example.com/metadata", "PLOTGRES_SAML_NAME": "SAML",
	}
	maps.Copy(settings, more)
	return settings
}

func TestLoadGroups(t *testing.T) {
	cfg, err := Load(env(groupSettings(nil)))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range cfg.SignIn.Providers {
		if !reflect.DeepEqual(p.Groups, Groups{}) {
			t.Errorf("without settings, %s has %+v", p.ID, p.Groups)
		}
	}
	cfg, err = Load(env(groupSettings(map[string]string{
		"PLOTGRES_OIDC_GROUPS_CLAIM": "/realm_access/roles", "PLOTGRES_OIDC_GROUPS_SCOPE": "groups", "PLOTGRES_OIDC_ADMINISTRATORS_FROM_GROUPS": "true",
		"PLOTGRES_OIDC_VIEWER_GROUPS": "Data Team; cn=a,ou=b ;;", "PLOTGRES_OIDC_ADMINISTRATOR_GROUPS": "bosses",
		"PLOTGRES_MICROSOFT_GROUPS_CLAIM": "groups", "PLOTGRES_MICROSOFT_EDITOR_GROUPS": "0760b6cf-170e-4a14-91b3-4b78e0739963",
		"PLOTGRES_SAML_GROUPS_ATTRIBUTE": "memberOf",
	})))
	if err != nil {
		t.Fatal(err)
	}
	got := []Groups{cfg.SignIn.Providers[0].Groups, cfg.SignIn.Providers[1].Groups, cfg.SignIn.SAML.Groups}
	want := []Groups{
		{Source: "/realm_access/roles", Scope: "groups", Roles: map[string]string{"Data Team": "viewer", "cn=a,ou=b": "viewer", "bosses": "administrator"}, Administrators: true},
		{Source: "groups", Roles: map[string]string{"0760b6cf-170e-4a14-91b3-4b78e0739963": "editor"}, Identifiers: true},
		{Source: "memberOf"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestGroupSettingsThatStopTheStart(t *testing.T) {
	for name, test := range map[string]struct {
		change map[string]string
		want   string
	}{
		"roles without a claim":         {map[string]string{"PLOTGRES_OIDC_VIEWER_GROUPS": "a"}, "PLOTGRES_OIDC_GROUPS_CLAIM is required"},
		"a scope without a claim":       {map[string]string{"PLOTGRES_OIDC_GROUPS_SCOPE": "groups"}, "PLOTGRES_OIDC_GROUPS_CLAIM is required"},
		"without an attribute":          {map[string]string{"PLOTGRES_SAML_EDITOR_GROUPS": "a"}, "PLOTGRES_SAML_GROUPS_ATTRIBUTE is required"},
		"administrators without yes":    {map[string]string{"PLOTGRES_OIDC_GROUPS_CLAIM": "groups", "PLOTGRES_OIDC_ADMINISTRATOR_GROUPS": "a"}, "needs PLOTGRES_OIDC_ADMINISTRATORS_FROM_GROUPS=true"},
		"a switch with another word":    {map[string]string{"PLOTGRES_OIDC_GROUPS_CLAIM": "groups", "PLOTGRES_OIDC_ADMINISTRATORS_FROM_GROUPS": "yes"}, "must be true or false"},
		"a group with two roles":        {map[string]string{"PLOTGRES_OIDC_GROUPS_CLAIM": "groups", "PLOTGRES_OIDC_VIEWER_GROUPS": "a", "PLOTGRES_OIDC_EDITOR_GROUPS": "b;a"}, `the group "a" is in the lists`},
		"a group twice in one list":     {map[string]string{"PLOTGRES_OIDC_GROUPS_CLAIM": "groups", "PLOTGRES_OIDC_VIEWER_GROUPS": "a;b; a"}, `the group "a" is more than once in PLOTGRES_OIDC_VIEWER_GROUPS`},
		"names in place of identifiers": {map[string]string{"PLOTGRES_MICROSOFT_GROUPS_CLAIM": "groups", "PLOTGRES_MICROSOFT_VIEWER_GROUPS": "Data"}, "object ID"},
		"commas between identifiers":    {map[string]string{"PLOTGRES_MICROSOFT_GROUPS_CLAIM": "groups", "PLOTGRES_MICROSOFT_VIEWER_GROUPS": "0760b6cf-170e-4a14-91b3-4b78e0739963,0760b6cf-170e-4a14-91b3-4b78e0739964"}, "object ID"},
		"another claim of Microsoft":    {map[string]string{"PLOTGRES_MICROSOFT_GROUPS_CLAIM": "wids"}, "PLOTGRES_MICROSOFT_GROUPS_CLAIM must be groups, or roles"},
		"two claims":                    {map[string]string{"PLOTGRES_OIDC_GROUPS_CLAIM": "groups roles"}, "PLOTGRES_OIDC_GROUPS_CLAIM must be one name"},
		"a long name":                   {map[string]string{"PLOTGRES_OIDC_GROUPS_CLAIM": "groups", "PLOTGRES_OIDC_VIEWER_GROUPS": strings.Repeat("a", 501)}, "1 to 500 characters"},
		"a line break in the name":      {map[string]string{"PLOTGRES_OIDC_GROUPS_CLAIM": "groups", "PLOTGRES_OIDC_VIEWER_GROUPS": "a\nb"}, "line breaks"},
		"too many":                      {map[string]string{"PLOTGRES_OIDC_GROUPS_CLAIM": "groups", "PLOTGRES_OIDC_VIEWER_GROUPS": strings.Repeat("x;", 201)}, "at most 200"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(env(groupSettings(test.change))); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got %v, want %q", err, test.want)
			}
		})
	}
}
