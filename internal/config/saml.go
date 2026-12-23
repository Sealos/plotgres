package config

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"
)

// The names of attributes that are used if none is configured.
const (
	defaultEmailAttribute = "email"
	defaultNameAttribute  = "name"
)

const (
	maxEntityID      = 900 // The table of identities has room for 1,000 with a prefix.
	maxAttributeName = 150
)

// SAMLProvider is an identity provider that speaks SAML 2.0. None of its settings is secret.
type SAMLProvider struct {
	Name string
	// Either MetadataURL or MetadataFile is set. They say who the provider is, where people
	// sign in and which certificates it signs with.
	MetadataURL, MetadataFile string
	// EntityID is what Plotgres is called there. If it is empty, it is the address of its
	// own metadata.
	EntityID string
	// EmailAttribute, NameAttribute and IDAttribute are names of attributes. Without
	// IDAttribute, people are known by their persistent NameID.
	EmailAttribute, NameAttribute, IDAttribute string
	// AllowedDomains, DefaultRole and Settings are the same as for OpenIDProvider.
	AllowedDomains []string
	DefaultRole    string
	Groups         Groups
	Settings       []Setting
}

func samlProvider(getenv func(string) string) (*SAMLProvider, error) {
	v := &variables{getenv: getenv, prefix: "PLOTGRES_" + strings.ToUpper(SAML) + "_"}
	p := &SAMLProvider{
		MetadataURL: v.text("METADATA_URL"), MetadataFile: v.text("METADATA_FILE"), EntityID: v.text("ENTITY_ID"),
		Name:           cmp.Or(v.text("NAME"), "single sign-on"),
		EmailAttribute: cmp.Or(v.text("EMAIL_ATTRIBUTE"), defaultEmailAttribute),
		NameAttribute:  cmp.Or(v.text("NAME_ATTRIBUTE"), defaultNameAttribute),
		IDAttribute:    v.text("ID_ATTRIBUTE"),
		AllowedDomains: v.list("ALLOWED_DOMAINS"), DefaultRole: v.text("DEFAULT_ROLE"),
	}
	var errs []error
	p.Groups, errs = v.groups("GROUPS_ATTRIBUTE", false)
	if len(v.found) == 0 {
		return nil, nil
	}
	p.Settings = v.found

	errs = append(errs, v.checkCommon(p.Name, p.AllowedDomains, p.DefaultRole)...)
	errs = append(errs, v.checkSource("GROUPS_ATTRIBUTE", p.Groups.Source))
	switch {
	case p.MetadataURL == "" && p.MetadataFile == "":
		errs = append(errs, v.required("METADATA_URL or PLOTGRES_SAML_METADATA_FILE", ". It is where the provider describes itself"))
	case p.MetadataURL != "" && p.MetadataFile != "":
		errs = append(errs, errors.New("set either PLOTGRES_SAML_METADATA_URL or PLOTGRES_SAML_METADATA_FILE, not both"))
	case p.MetadataURL != "" && !validMetadataURL(p.MetadataURL):
		// The value is left out because it could contain a password.
		errs = append(errs, errors.New("PLOTGRES_SAML_METADATA_URL must be an address that starts with https:// and has no user, password or #. "+
			"Only localhost and names that end in .localhost can have http://"))
	}
	if p.EntityID != "" {
		parsed, err := url.Parse(p.EntityID)
		if err != nil || parsed.Scheme == "" || len(p.EntityID) > maxEntityID || strings.ContainsFunc(p.EntityID, unicode.IsSpace) {
			errs = append(errs, fmt.Errorf("PLOTGRES_SAML_ENTITY_ID must be an address or another URI, such as urn:example:plotgres, got %q", p.EntityID))
		}
	}
	for _, attribute := range []struct{ variable, name string }{{"EMAIL", p.EmailAttribute}, {"NAME", p.NameAttribute}, {"ID", p.IDAttribute}} {
		// A space separates the name from the value where people are stored.
		if len(attribute.name) > maxAttributeName || strings.ContainsFunc(attribute.name, unicode.IsSpace) {
			errs = append(errs, fmt.Errorf("PLOTGRES_SAML_%s_ATTRIBUTE must be the name of one attribute, without spaces and with at most %d characters", attribute.variable, maxAttributeName))
		}
	}
	if p.IDAttribute == p.EmailAttribute {
		errs = append(errs, errors.New("PLOTGRES_SAML_ID_ATTRIBUTE cannot be the attribute for the email: an address can be given to someone else later, who would then get the account"))
	}
	if p.DefaultRole != "" && len(p.AllowedDomains) == 0 {
		errs = append(errs, v.required("ALLOWED_DOMAINS", ": without it, anyone who has an account there could use Plotgres"))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return p, nil
}

func validMetadataURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && validIssuer(strings.TrimSuffix(value, "?"+parsed.RawQuery))
}
