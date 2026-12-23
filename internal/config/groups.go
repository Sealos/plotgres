package config

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxGroupName is the longest name of a group that can be mapped. Those of a directory can
	// have the whole path to the group.
	MaxGroupName = 500
	// maxRoleGroups keeps the environment to what somebody can read.
	maxRoleGroups = 200
	// groupSeparator is not a comma, which the names of a directory have: cn=data,ou=groups.
	groupSeparator = ";"
)

// The claims of Microsoft that can be read. The first one has the identifiers of groups, and
// the second one the roles that the app registration defines.
const (
	MicrosoftGroups = "groups"
	MicrosoftRoles  = "roles"
)

// ProvidersWithGroups are those that can say in which groups people are. Google does not: its
// tokens have none, and to ask for them takes rights on all groups.
var ProvidersWithGroups = []string{OpenID, Microsoft, SAML}

// Groups is how the groups of people are read from what a provider says, and which roles they
// give.
type Groups struct {
	// Source is the claim or the attribute. If it is empty, groups are not read.
	Source string
	// Scope is asked for in addition, only for OpenID Connect.
	Scope string
	// Roles are by the name of the group.
	Roles map[string]string
	// Administrators lets groups make people administrators.
	Administrators bool
	// Identifiers is set if the provider sends identifiers in place of names.
	Identifiers bool
}

// CheckGroup returns why no group can have this name, or nil.
func (g Groups) CheckGroup(name string) error {
	switch {
	case name == "" || utf8.RuneCountInString(name) > MaxGroupName:
		return fmt.Errorf("the name of a group has 1 to %d characters", MaxGroupName)
	case strings.TrimSpace(name) != name:
		return errors.New("the name of a group has no spaces around it")
	case strings.ContainsFunc(name, unicode.IsControl) || strings.ContainsRune(name, utf8.RuneError) || !utf8.ValidString(name):
		return errors.New("the name of a group has no line breaks or other control characters")
	case g.Identifiers && !tenantID.MatchString(name):
		return errors.New("a group of Microsoft has an object ID here, and not its name. Enter it in lower case, such as 0760b6cf-170e-4a14-91b3-4b78e0739963")
	}
	return nil
}

// groups reads what every provider has whose groups can be read. source is the last part of the
// variable that names where they are. microsoft is set for that provider.
func (v *variables) groups(source string, microsoft bool) (g Groups, errs []error) {
	g.Source = v.text(source)
	g.Identifiers = microsoft && g.Source == MicrosoftGroups
	const switchName = "ADMINISTRATORS_FROM_GROUPS"
	switch value := v.text(switchName); value {
	case "", "false":
	case "true":
		g.Administrators = true
	default:
		errs = append(errs, fmt.Errorf("%s%s must be true or false, got %q", v.prefix, switchName, value))
	}
	set := g.Administrators
	for _, role := range []string{"viewer", "editor", "administrator"} {
		variable := strings.ToUpper(role) + "_GROUPS"
		value := v.text(variable)
		set = set || value != ""
		names := 0
		for name := range strings.SplitSeq(value, groupSeparator) {
			if name = strings.TrimSpace(name); name == "" {
				continue
			}
			names++
			if err := g.CheckGroup(name); err != nil {
				errs = append(errs, fmt.Errorf("%s%s, a list with %q between the names, has %q: %w", v.prefix, variable, groupSeparator, name, err))
			}
			if other := g.Roles[name]; other == role {
				errs = append(errs, fmt.Errorf("the group %q is more than once in %s%s. Leave it there once", name, v.prefix, variable))
			} else if other != "" {
				errs = append(errs, fmt.Errorf("the group %q is in the lists of %s for %s and for %s. Leave it in one", name, v.prefix, other, role))
			}
			if g.Roles == nil {
				g.Roles = map[string]string{}
			}
			g.Roles[name] = role
		}
		if names > maxRoleGroups {
			errs = append(errs, fmt.Errorf("%s%s can have at most %d groups", v.prefix, variable, maxRoleGroups))
		}
		if role == "administrator" && names > 0 && !g.Administrators {
			errs = append(errs, fmt.Errorf("%s%s needs %s%s=true: whoever manages the groups at the provider then decides who is administrator of Plotgres", v.prefix, variable, v.prefix, switchName))
		}
	}
	if set && g.Source == "" {
		errs = append(errs, v.required(source, ". It names what has the groups of a person"))
	}
	return g, errs
}

// checkSource refuses names that cannot be right. An address and a path such as
// /realm_access/roles are fine.
func (v *variables) checkSource(name, source string) error {
	if len(source) > maxAttributeName || strings.ContainsFunc(source, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return fmt.Errorf("%s%s must be one name, without spaces and with at most %d characters", v.prefix, name, maxAttributeName)
	}
	return nil
}
