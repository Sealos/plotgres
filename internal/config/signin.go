package config

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The identity providers. The values are part of the address that each one sends
// people back to, so they never change.
const (
	OpenID    = "oidc"
	Google    = "google"
	Microsoft = "microsoft"
	SAML      = "saml"
)

// PersonalTenant is where Microsoft keeps personal accounts. Its name is consumers.
const PersonalTenant = "9188040d-6c67-4c5b-b112-36a304b66dad"

const maxProviderName = 40

// SignIn is how people can sign in.
type SignIn struct {
	// PasswordsOff refuses every password. It needs a provider.
	PasswordsOff bool
	// RequireSecondFactor is whether everyone with a password needs one. It is nil if an
	// administrator decides.
	RequireSecondFactor *bool
	Providers           []OpenIDProvider
	// SAML is nil if it is not configured.
	SAML *SAMLProvider
}

// OpenIDProvider is an identity provider that speaks OpenID Connect.
type OpenIDProvider struct {
	// ID is OpenID, Google or Microsoft.
	ID   string
	Name string
	// Issuer is empty for Google and Microsoft, which have fixed ones.
	Issuer       string
	ClientID     string
	ClientSecret Secret
	// AllowedDomains are whose people can sign in. Empty means everyone at the provider,
	// but then an email connects nobody to an account that exists.
	AllowedDomains []string
	// Tenants are only for Microsoft, which always has one.
	Tenants []string
	// DefaultRole is editor or viewer, for people who sign in for the first time. If it
	// is empty, only people whom an administrator added can sign in.
	DefaultRole string
	// Groups is empty for Google, which does not say in which groups people are.
	Groups Groups
	// Settings are the variables that were set, to show them.
	Settings []Setting
}

// Setting is a variable that was set. Value is nil if it is a secret.
type Setting struct {
	Variable string  `json:"variable"`
	Value    *string `json:"value"`
}

func signIn(getenv func(string) string) (SignIn, error) {
	const switchName = "PLOTGRES_PASSWORD_SIGN_IN"
	var (
		s    SignIn
		errs []error
	)
	switch value := getenv(switchName); value {
	case "", "true":
	case "false":
		s.PasswordsOff = true
	default:
		errs = append(errs, fmt.Errorf("%s must be true or false, got %q", switchName, value))
	}
	var err error
	if s.RequireSecondFactor, err = choice(getenv, "PLOTGRES_REQUIRE_SECOND_FACTOR"); err != nil {
		errs = append(errs, err)
	}
	for _, id := range []string{OpenID, Google, Microsoft} {
		provider, configured, err := openIDProvider(getenv, id)
		if err != nil {
			errs = append(errs, err)
		} else if configured {
			s.Providers = append(s.Providers, provider)
		}
	}
	if s.SAML, err = samlProvider(getenv); err != nil {
		errs = append(errs, err)
	} else if s.SAML != nil && slices.ContainsFunc(s.Providers, func(p OpenIDProvider) bool { return p.Name == s.SAML.Name }) {
		errs = append(errs, fmt.Errorf("two providers are called %q, so nobody could tell their buttons apart: set PLOTGRES_SAML_NAME to another name", s.SAML.Name))
	}
	// Otherwise nobody could connect their account to a provider: without passwords, only
	// an email that the provider may vouch for does that.
	if s.PasswordsOff && len(errs) == 0 && (s.SAML == nil || len(s.SAML.AllowedDomains) == 0) &&
		!slices.ContainsFunc(s.Providers, func(p OpenIDProvider) bool { return len(p.AllowedDomains) > 0 }) {
		errs = append(errs, errors.New(switchName+" can be false only with a provider that can find the accounts of people by their email: "+
			"set PLOTGRES_OIDC_ALLOWED_DOMAINS, PLOTGRES_GOOGLE_ALLOWED_DOMAINS, PLOTGRES_MICROSOFT_ALLOWED_DOMAINS or PLOTGRES_SAML_ALLOWED_DOMAINS"))
	}
	return s, errors.Join(errs...)
}

// variables reads the settings of one provider and remembers those that are set.
type variables struct {
	getenv func(string) string
	prefix string
	found  []Setting
}

func (v *variables) text(name string) string {
	value := strings.TrimSpace(v.getenv(v.prefix + name))
	if value != "" {
		v.found = append(v.found, Setting{v.prefix + name, &value})
	}
	return value
}

func (v *variables) list(name string) []string {
	var items []string
	if value := v.text(name); value != "" {
		for item := range strings.SplitSeq(value, ",") {
			items = append(items, strings.ToLower(strings.TrimSpace(item)))
		}
	}
	return items
}

func (v *variables) secret(name string) (Secret, error) {
	source, value, err := valueOrFile(v.getenv, v.prefix+name)
	if err != nil {
		// It counts as set, so that the problem is reported.
		v.found = append(v.found, Setting{Variable: v.prefix + name})
		return Secret{}, err
	}
	if source == "" {
		return Secret{}, nil
	}
	v.found = append(v.found, Setting{Variable: source})
	if value = strings.TrimSpace(value); value == "" {
		return Secret{}, fmt.Errorf("%s is empty", source)
	}
	return NewSecret([]byte(value)), nil
}

func (v *variables) required(name, hint string) error {
	return fmt.Errorf("%s%s is required, because %s is set%s", v.prefix, name, v.found[0].Variable, hint)
}

// checkCommon checks what every provider has.
func (v *variables) checkCommon(name string, domains []string, role string) (errs []error) {
	if utf8.RuneCountInString(name) > maxProviderName || strings.ContainsFunc(name, unicode.IsControl) {
		errs = append(errs, fmt.Errorf("%sNAME must have at most %d characters", v.prefix, maxProviderName))
	}
	for _, domain := range domains {
		if !hostName.MatchString(domain) {
			errs = append(errs, fmt.Errorf("%sALLOWED_DOMAINS must be a comma-separated list of domains such as example.com, got %q", v.prefix, domain))
		}
	}
	switch role {
	case "", "viewer", "editor":
	case "administrator":
		errs = append(errs, errors.New(v.prefix+"DEFAULT_ROLE cannot be administrator. Choose viewer or editor, and let an administrator change the role of a person"))
	default:
		errs = append(errs, fmt.Errorf("%sDEFAULT_ROLE must be viewer or editor, got %q", v.prefix, role))
	}
	if v.getenv("PLOTGRES_PUBLIC_URL") == "" {
		errs = append(errs, fmt.Errorf("PLOTGRES_PUBLIC_URL is required, because %s is set: the provider sends people back to this address", v.found[0].Variable))
	}
	return errs
}

func openIDProvider(getenv func(string) string, id string) (provider OpenIDProvider, configured bool, err error) {
	v := &variables{getenv: getenv, prefix: "PLOTGRES_" + strings.ToUpper(id) + "_"}
	p := OpenIDProvider{ID: id}
	if id == OpenID {
		p.Issuer = v.text("ISSUER")
	}
	p.ClientID = v.text("CLIENT_ID")
	var secretErr error
	p.ClientSecret, secretErr = v.secret("CLIENT_SECRET")
	switch id {
	case OpenID:
		if p.Name = v.text("NAME"); p.Name == "" {
			p.Name = "single sign-on"
		}
		p.AllowedDomains = v.list("ALLOWED_DOMAINS")
	case Google:
		p.Name = "Google"
		p.AllowedDomains = v.list("ALLOWED_DOMAINS")
	case Microsoft:
		p.Name = "Microsoft"
		p.Tenants = v.list("TENANTS")
		p.AllowedDomains = v.list("ALLOWED_DOMAINS")
	}
	p.DefaultRole = v.text("DEFAULT_ROLE")
	var groupErrs []error
	if id != Google {
		p.Groups, groupErrs = v.groups("GROUPS_CLAIM", id == Microsoft)
	}
	if id == OpenID {
		p.Groups.Scope = v.text("GROUPS_SCOPE")
	}
	p.Settings = v.found
	if len(v.found) == 0 {
		return OpenIDProvider{}, false, nil
	}

	errs := append(groupErrs, secretErr)
	require := func(name string, missing bool, hint string) {
		if missing {
			errs = append(errs, v.required(name, hint))
		}
	}
	require("CLIENT_ID", p.ClientID == "", "")
	require("CLIENT_SECRET", secretErr == nil && p.ClientSecret.Reveal() == nil, "; a file can hold it, named by "+v.prefix+"CLIENT_SECRET_FILE")
	if strings.ContainsFunc(p.ClientID, unicode.IsControl) {
		errs = append(errs, errors.New(v.prefix+"CLIENT_ID has a line break or another control character"))
	}
	errs = append(errs, v.checkCommon(p.Name, p.AllowedDomains, p.DefaultRole)...)
	if id == OpenID {
		require("ISSUER", p.Issuer == "", ", for example https://login.example.com")
		// Their emails need rules of their own.
		for host, own := range map[string]string{"accounts.google.com": "GOOGLE", "login.microsoftonline.com": "MICROSOFT"} {
			if parsed, err := url.Parse(p.Issuer); err == nil && strings.EqualFold(parsed.Hostname(), host) {
				errs = append(errs, fmt.Errorf("%sISSUER cannot be %s: use the settings that start with PLOTGRES_%s_", v.prefix, host, own))
			}
		}
		if p.Issuer != "" && !validIssuer(p.Issuer) {
			// The value is left out because it could contain a password.
			errs = append(errs, errors.New(v.prefix+"ISSUER must be an address that starts with https:// and has no ? or #. "+
				"Only localhost and names that end in .localhost can have http://"))
		}
	}
	switch {
	case id == Microsoft && !slices.Contains([]string{"", MicrosoftGroups, MicrosoftRoles}, p.Groups.Source):
		errs = append(errs, fmt.Errorf("%sGROUPS_CLAIM must be groups, or roles for the app roles of the registration, got %q", v.prefix, p.Groups.Source))
	case id == OpenID:
		errs = append(errs, v.checkSource("GROUPS_CLAIM", p.Groups.Source), v.checkSource("GROUPS_SCOPE", p.Groups.Scope))
		if p.Groups.Scope != "" && p.Groups.Source == "" {
			require("GROUPS_CLAIM", true, ". It names what has the groups of a person")
		}
	}
	if id == Microsoft {
		require("TENANTS", len(p.Tenants) == 0, ": the directory (tenant) ID of your organization")
		for i, tenant := range p.Tenants {
			if tenant == "consumers" {
				p.Tenants[i] = PersonalTenant
			} else if !tenantID.MatchString(tenant) {
				errs = append(errs, fmt.Errorf("%sTENANTS must be a comma-separated list of directory (tenant) IDs such as "+
					"72f988bf-86f1-41af-91ab-2d7cd011db47, or consumers for personal accounts, got %q", v.prefix, tenant))
			}
		}
		if len(p.AllowedDomains) > 0 && len(p.Tenants) > 0 && !slices.ContainsFunc(p.Tenants, func(tenant string) bool { return tenant != PersonalTenant }) {
			errs = append(errs, fmt.Errorf("%sALLOWED_DOMAINS needs the tenant of an organization in %sTENANTS: the email of a personal account proves nothing", v.prefix, v.prefix))
		}
	}
	if id != Microsoft {
		require("ALLOWED_DOMAINS", p.DefaultRole != "" && len(p.AllowedDomains) == 0, ": without it, anyone who has an account there could use Plotgres")
	}
	return p, true, errors.Join(errs...)
}

var tenantID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// validIssuer accepts plain HTTP only where nobody can be in between.
func validIssuer(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || strings.ContainsAny(value, "?#") {
		return false
	}
	return parsed.Scheme == "https" || parsed.Scheme == "http" && IsLocalhost(parsed.Hostname())
}

// IsLocalhost reports whether browsers take a name for the machine itself.
func IsLocalhost(host string) bool {
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}
