package saml

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/crewjam/saml"

	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/signin"
)

const maxSubject = 255 // The table of identities has room for this.

// scopedIdentifiers are attributes whose standard says that a value is never given to
// someone else, although it looks like an email.
var scopedIdentifiers = []string{
	"urn:oasis:names:tc:SAML:attribute:subject-id",
	"urn:oasis:names:tc:SAML:attribute:pairwise-id",
	"urn:oid:1.3.6.1.4.1.5923.1.1.1.13", // eduPersonUniqueId
}

// verifiedAttributes say whether the email is verified. SAML has no standard for it, so they
// only count if the provider sends one.
var verifiedAttributes = []string{"email_verified", "emailVerified"}

// person returns whom an assertion is about. It must have been verified.
func (p *Provider) person(assertion *saml.Assertion) (auth.Person, error) {
	for _, statement := range assertion.AuthnStatements {
		if end := statement.SessionNotOnOrAfter; end != nil && !time.Now().Before(end.Add(saml.MaxClockSkew)) {
			return auth.Person{}, fmt.Errorf("%w: the session at the provider has ended", auth.ErrNotConfirmed)
		}
	}
	attributes := readAttributes(assertion)
	subject, err := p.subject(assertion, attributes)
	if err != nil {
		return auth.Person{}, fmt.Errorf("%w: %w", auth.ErrNotConfirmed, err)
	}
	email, err := attributes.one(p.config.EmailAttribute)
	if err != nil {
		return auth.Person{}, fmt.Errorf("%w: %w", auth.ErrNotConfirmed, err)
	}
	if email == "" && len(p.config.AllowedDomains) > 0 {
		return auth.Person{}, fmt.Errorf("%w: the provider sends no attribute %q with the email, so the domain is unknown. It sends %q",
			auth.ErrNotAllowed, p.config.EmailAttribute, attributes.names())
	}
	proof, err := signin.Vouch(p.config.AllowedDomains, email, email != "" && attributes.vouched())
	if err != nil {
		return auth.Person{}, err
	}
	name := ""
	if names := attributes[p.config.NameAttribute]; len(names) > 0 {
		name = names[0]
	}
	return auth.Person{
		ProviderID: config.SAML, Groups: p.groups(assertion),
		Issuer: issuerPrefix + assertion.Issuer.Value, Subject: subject, Name: name, NewRole: server.Role(p.config.DefaultRole),
		Email: proof.Email, Domain: proof.Domain, MayConnect: proof.MayConnect,
	}, nil
}

// subject returns what someone is known by. It starts with where it is from, so that a value
// of one kind is never taken for one of another after the settings changed.
func (p *Provider) subject(assertion *saml.Assertion, attributes attributes) (string, error) {
	if name := p.config.IDAttribute; name != "" {
		value, err := attributes.one(name)
		if err != nil {
			return "", err
		}
		if value == "" {
			return "", fmt.Errorf("the provider sends no attribute %q, which PLOTGRES_SAML_ID_ATTRIBUTE names. It sends %q", name, attributes.names())
		}
		if strings.Contains(value, "@") && !slices.Contains(scopedIdentifiers, name) {
			return "", fmt.Errorf("the attribute %q looks like an email, which can be given to someone else later. Name another one in PLOTGRES_SAML_ID_ATTRIBUTE", name)
		}
		return identifier("attribute "+name, value)
	}
	id := assertion.Subject.NameID
	const instead = "Let the provider send a persistent one, or name an attribute in PLOTGRES_SAML_ID_ATTRIBUTE"
	switch {
	case id == nil || id.Value == "":
		return "", errors.New("the assertion has no NameID. " + instead)
	case id.Format == string(saml.TransientNameIDFormat):
		return "", errors.New("the NameID is transient, so it is another one at each sign-in. " + instead)
	case id.Format != string(saml.PersistentNameIDFormat):
		return "", fmt.Errorf("the NameID has the format %q. It can be an email or a name, which can be given to someone else later. %s", id.Format, instead)
	case strings.Contains(id.Value, "@"):
		return "", errors.New("the NameID is called persistent but looks like an email, which can be given to someone else later. " + instead)
	case id.NameQualifier != "" && id.NameQualifier != assertion.Issuer.Value, id.SPNameQualifier != "" && id.SPNameQualifier != p.entityID:
		// The same value can stand for someone else there.
		return "", errors.New("the NameID belongs to another provider or another application")
	}
	return identifier("persistent", id.Value)
}

func identifier(kind, value string) (string, error) {
	if strings.TrimSpace(value) != value || strings.ContainsFunc(value, unicode.IsControl) {
		return "", errors.New("the identifier of the person has spaces around it or a control character")
	}
	whole := kind + " " + value
	if utf8.RuneCountInString(whole) > maxSubject {
		return "", errors.New("the identifier of the person is too long")
	}
	return whole, nil
}

// Microsoft sends groupsLink in place of the groups of someone who is in more than 150. Its
// name does not depend on that of the groups. It can also send groups as roles.
const (
	groupsLink     = "http://schemas.microsoft.com/claims/groups.link"
	microsoftRoles = "http://schemas.microsoft.com/ws/2008/06/identity/claims/role"
)

// groups returns nil if groups are not read. Their names are taken as they are, also with spaces
// around them: " admins" is another group than "admins". Without the attribute there are none, as
// most providers mean it.
func (p *Provider) groups(assertion *saml.Assertion) *auth.Groups {
	source := p.config.Groups.Source
	if source == "" {
		return nil
	}
	found, linked := &auth.Groups{At: assertion.IssueInstant}, false
	for _, statement := range assertion.AttributeStatements {
		for _, attribute := range statement.Attributes {
			linked = linked || attribute.Name == groupsLink
			if attribute.Name != source {
				continue
			}
			for _, value := range attribute.Values {
				switch {
				case value.NameID != nil:
					found.Problem = auth.GroupsUnreadable
				case value.Value != "" && !value.Nil:
					found.Names = append(found.Names, value.Value)
				}
			}
		}
	}
	// With the roles of an application, there can be a link beside them for groups that nobody
	// asked for.
	if linked && (source != microsoftRoles || len(found.Names) == 0) {
		found.Problem = auth.GroupsNotSent
	}
	if len(found.Names) > auth.MaxGroups {
		found.Problem = auth.GroupsTooMany
	}
	return found
}

// attributes are the values by the name of the attribute.
type attributes map[string][]string

// readAttributes puts together what is there several times: Keycloak sends each role of a
// person as an attribute of its own.
func readAttributes(assertion *saml.Assertion) attributes {
	found := attributes{}
	for _, statement := range assertion.AttributeStatements {
		for _, attribute := range statement.Attributes {
			values := found[attribute.Name]
			for _, value := range attribute.Values {
				if text := strings.TrimSpace(value.Value); text != "" {
					values = append(values, text)
				}
			}
			found[attribute.Name] = values
		}
	}
	return found
}

// one returns nothing if the attribute is missing, and an error if it has several values:
// nobody knows which one is meant.
func (a attributes) one(name string) (string, error) {
	switch values := a[name]; len(values) {
	case 0:
		return "", nil
	case 1:
		return values[0], nil
	default:
		return "", fmt.Errorf("the attribute %q has several values", name)
	}
}

func (a attributes) vouched() bool {
	for _, name := range verifiedAttributes {
		if values, exists := a[name]; exists && (len(values) != 1 || !strings.EqualFold(values[0], "true")) {
			return false
		}
	}
	return true
}

// names helps to find a wrong setting. Values are never logged.
func (a attributes) names() []string {
	return slices.Sorted(maps.Keys(a))
}
