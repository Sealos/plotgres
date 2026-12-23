package config

import (
	"encoding/json"
	"maps"
	"reflect"
	"strings"
	"testing"
)

func samlSettings(more map[string]string) map[string]string {
	settings := map[string]string{"PLOTGRES_PUBLIC_URL": "https://plotgres.example", "PLOTGRES_SAML_METADATA_URL": "https://login.example.com/metadata?app=1"}
	maps.Copy(settings, more)
	return settings
}

func TestLoadSAML(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil || cfg.SignIn.SAML != nil {
		t.Errorf("without settings: %+v, %v", cfg.SignIn.SAML, err)
	}
	cfg, err = Load(env(samlSettings(nil)))
	if err != nil {
		t.Fatal(err)
	}
	address := "https://login.example.com/metadata?app=1"
	want := &SAMLProvider{Name: "single sign-on", MetadataURL: address, EmailAttribute: "email", NameAttribute: "name", Settings: []Setting{{"PLOTGRES_SAML_METADATA_URL", &address}}}
	if !reflect.DeepEqual(cfg.SignIn.SAML, want) {
		t.Errorf("the defaults are %+v", cfg.SignIn.SAML)
	}
	cfg, err = Load(env(map[string]string{
		"PLOTGRES_PUBLIC_URL": "https://plotgres.example", "PLOTGRES_SAML_METADATA_FILE": "/metadata.xml", "PLOTGRES_SAML_ENTITY_ID": "urn:example:plotgres", "PLOTGRES_SAML_NAME": "Example",
		"PLOTGRES_SAML_EMAIL_ATTRIBUTE": "mail", "PLOTGRES_SAML_NAME_ATTRIBUTE": "displayName", "PLOTGRES_SAML_ID_ATTRIBUTE": "uid",
		"PLOTGRES_SAML_ALLOWED_DOMAINS": "Example.com, example.org", "PLOTGRES_SAML_DEFAULT_ROLE": "editor", "PLOTGRES_PASSWORD_SIGN_IN": "false",
	}))
	if err != nil {
		t.Fatal(err)
	}
	got := *cfg.SignIn.SAML
	if shown, err := json.Marshal(got.Settings); err != nil || len(got.Settings) != 8 || !strings.Contains(string(shown), `{"variable":"PLOTGRES_SAML_ID_ATTRIBUTE","value":"uid"}`) {
		t.Errorf("the settings are shown as %s, %v", shown, err)
	}
	got.Settings = nil
	if !reflect.DeepEqual(got, SAMLProvider{Name: "Example", MetadataFile: "/metadata.xml", EntityID: "urn:example:plotgres", EmailAttribute: "mail", NameAttribute: "displayName",
		IDAttribute: "uid", AllowedDomains: []string{"example.com", "example.org"}, DefaultRole: "editor"}) || !cfg.SignIn.PasswordsOff {
		t.Errorf("got %+v", got)
	}
}

func TestSAMLSettingsThatStopTheStart(t *testing.T) {
	for name, test := range map[string]struct {
		change map[string]string
		want   string
	}{
		"no public address":       {map[string]string{"PLOTGRES_PUBLIC_URL": ""}, "PLOTGRES_PUBLIC_URL is required, because PLOTGRES_SAML_METADATA_URL is set"},
		"no metadata":             {map[string]string{"PLOTGRES_SAML_METADATA_URL": "", "PLOTGRES_SAML_NAME": "a"}, "PLOTGRES_SAML_METADATA_URL or PLOTGRES_SAML_METADATA_FILE is required, because PLOTGRES_SAML_NAME is set"},
		"two sources":             {map[string]string{"PLOTGRES_SAML_METADATA_FILE": "/a"}, "not both"},
		"an address without TLS":  {map[string]string{"PLOTGRES_SAML_METADATA_URL": "http://login.example.com"}, "PLOTGRES_SAML_METADATA_URL must be"},
		"a password":              {map[string]string{"PLOTGRES_SAML_METADATA_URL": "https://a:hunter2@login.example.com"}, "PLOTGRES_SAML_METADATA_URL must be"},
		"a fragment":              {map[string]string{"PLOTGRES_SAML_METADATA_URL": "https://login.example.com/?a#b"}, "PLOTGRES_SAML_METADATA_URL must be"},
		"no address":              {map[string]string{"PLOTGRES_SAML_METADATA_URL": "/metadata.xml"}, "PLOTGRES_SAML_METADATA_URL must be"},
		"an entity ID with words": {map[string]string{"PLOTGRES_SAML_ENTITY_ID": "our plotgres"}, "PLOTGRES_SAML_ENTITY_ID must be"},
		"an entity ID of a word":  {map[string]string{"PLOTGRES_SAML_ENTITY_ID": "plotgres"}, "PLOTGRES_SAML_ENTITY_ID must be"},
		"a long name":             {map[string]string{"PLOTGRES_SAML_NAME": strings.Repeat("x", 41)}, "PLOTGRES_SAML_NAME"},
		"two attributes":          {map[string]string{"PLOTGRES_SAML_EMAIL_ATTRIBUTE": "mail email"}, "PLOTGRES_SAML_EMAIL_ATTRIBUTE must be"},
		"people by their email":   {map[string]string{"PLOTGRES_SAML_ID_ATTRIBUTE": "email"}, "PLOTGRES_SAML_ID_ATTRIBUTE cannot be the attribute for the email"},
		"a role without domains":  {map[string]string{"PLOTGRES_SAML_DEFAULT_ROLE": "viewer"}, "PLOTGRES_SAML_ALLOWED_DOMAINS is required"},
		"administrators":          {map[string]string{"PLOTGRES_SAML_DEFAULT_ROLE": "administrator", "PLOTGRES_SAML_ALLOWED_DOMAINS": "example.com"}, "cannot be administrator"},
		"a domain with an @":      {map[string]string{"PLOTGRES_SAML_ALLOWED_DOMAINS": "@example.com"}, "PLOTGRES_SAML_ALLOWED_DOMAINS must be"},
		"nobody can connect":      {map[string]string{"PLOTGRES_PASSWORD_SIGN_IN": "false"}, "PLOTGRES_SAML_ALLOWED_DOMAINS"},
		"two buttons alike": {map[string]string{"PLOTGRES_OIDC_ISSUER": "https://login.example.com", "PLOTGRES_OIDC_CLIENT_ID": "a", "PLOTGRES_OIDC_CLIENT_SECRET": "hunter2"},
			`two providers are called "single sign-on"`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(env(samlSettings(test.change)))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got %v, want %q", err, test.want)
			}
			if err != nil && strings.Contains(err.Error(), "hunter2") {
				t.Errorf("the error reveals a secret: %v", err)
			}
		})
	}
}
