package openid

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/auth"
)

func TestGroupsInAToken(t *testing.T) {
	t.Parallel()
	unavailable := errors.New("no answer")
	many := `{"groups": ["a"` + strings.Repeat(`,"b"`, auth.MaxGroups) + `]}`
	for name, test := range map[string]struct {
		source, token string
		info          string // of UserInfo: empty if there is none, and "broken" if it does not answer
		names         []string
		problem       auth.GroupProblem
	}{
		"a list":                     {"groups", `{"groups": ["Data", "data", " data"]}`, "", []string{"Data", "data", " data"}, ""},
		"one text, never split":      {"groups", `{"groups": "a,b c;d"}`, "", []string{"a,b c;d"}, ""},
		"an empty list":              {"groups", `{"groups": []}`, "", []string{}, ""},
		"null":                       {"groups", `{"groups": null}`, "", nil, ""},
		"no claim":                   {"groups", `{}`, "", nil, ""},
		"no claim anywhere":          {"groups", `{}`, `{"sub": "a"}`, nil, ""},
		"only in UserInfo":           {"groups", `{}`, `{"groups": ["a"]}`, []string{"a"}, ""},
		"the token goes first":       {"groups", `{"groups": []}`, `{"groups": ["a"]}`, []string{}, ""},
		"UserInfo does not answer":   {"groups", `{}`, "broken", nil, auth.GroupsUnavailable},
		"a number":                   {"groups", `{"groups": 1}`, "", nil, auth.GroupsUnreadable},
		"true":                       {"groups", `{"groups": true}`, "", nil, auth.GroupsUnreadable},
		"an object":                  {"groups", `{"groups": {"a": true}}`, "", nil, auth.GroupsUnreadable},
		"a list with a number":       {"groups", `{"groups": ["a", 1]}`, "", nil, auth.GroupsUnreadable},
		"a list with null":           {"groups", `{"groups": ["a", null]}`, "", nil, auth.GroupsUnreadable},
		"a list of lists":            {"groups", `{"groups": [["a"]]}`, "", nil, auth.GroupsUnreadable},
		"wrong in UserInfo":          {"groups", `{}`, `{"groups": 1}`, nil, auth.GroupsUnreadable},
		"too many":                   {"groups", many, "", nil, auth.GroupsTooMany},
		"an address as the name":     {"https://example.com/groups", `{"https://example.com/groups": ["a"]}`, "", []string{"a"}, ""},
		"nested":                     {"/realm_access/roles", `{"realm_access": {"roles": ["a"]}}`, "", []string{"a"}, ""},
		"deeper":                     {"/resource_access/plotgres/roles", `{"resource_access": {"plotgres": {"roles": ["a"]}, "other": {"roles": ["b"]}}}`, "", []string{"a"}, ""},
		"nested with a slash":        {"/a~1b/c~0d", `{"a/b": {"c~d": ["a"]}}`, "", []string{"a"}, ""},
		"nested, but not there":      {"/realm_access/roles", `{"realm_access": {}}`, "", nil, ""},
		"nested in null":             {"/realm_access/roles", `{"realm_access": null}`, "", nil, ""},
		"nested in a list":           {"/realm_access/roles", `{"realm_access": ["roles"]}`, "", nil, auth.GroupsUnreadable},
		"nested in a text":           {"/realm_access/roles", `{"realm_access": "roles"}`, "", nil, auth.GroupsUnreadable},
		"the path is not a name":     {"/realm_access/roles", `{"/realm_access/roles": ["a"], "realm_access.roles": ["b"], "realm_access/roles": ["c"]}`, "", nil, ""},
		"a name is not a path":       {"realm_access.roles", `{"realm_access": {"roles": ["a"]}}`, "", nil, ""},
		"another case":               {"groups", `{"Groups": ["a"]}`, "", nil, ""},
		"somewhere else":             {"groups", `{"_claim_names": {"groups": "src1"}, "_claim_sources": {"src1": {"endpoint": "https://evil.example"}}}`, `{"groups": ["a"]}`, nil, auth.GroupsNotSent},
		"a part, and more elsewhere": {"groups", `{"groups": ["a"], "_claim_names": {"groups": "src1"}}`, "", nil, auth.GroupsNotSent},
		"others are somewhere else":  {"groups", `{"groups": ["a"], "_claim_names": {"address": "src1"}}`, "", []string{"a"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var from sources
			if err := json.Unmarshal([]byte(test.token), &from.token); err != nil {
				t.Fatal(err)
			}
			if test.info != "" {
				from.userInfo = func() (claims map[string]json.RawMessage, err error) {
					if test.info == "broken" {
						return nil, unavailable
					}
					return claims, json.Unmarshal([]byte(test.info), &claims)
				}
			}
			got := readGroups(test.source, from)
			if got.problem != test.problem || !reflect.DeepEqual(got.names, test.names) || (got.why != nil) != (test.problem != "") {
				t.Errorf("got %q, %q, %v", got.names, got.problem, got.why)
			}
		})
	}
}
