package openid

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/Sealos/plotgres/internal/auth"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/signin"
)

const (
	graphURL = "https://graph.microsoft.com"
	// graphScope lets a person ask in which groups they are themselves, and read their own
	// profile. Nothing else has fewer rights.
	graphScope = "https://graph.microsoft.com/User.Read"
	// graphBatch is how many groups Microsoft checks in one request.
	graphBatch = 20
	// graphTimeout is for all requests of one sign-in.
	graphTimeout = 15 * time.Second
)

// groupAnswer is a problem, or the names of the groups. why is for the log.
type groupAnswer struct {
	names []string
	// partial is set if names has only mapped groups.
	partial bool
	problem auth.GroupProblem
	why     error
}

// sources are where the groups of a person can be. Each is asked only when the one before does
// not say it.
type sources struct {
	token map[string]json.RawMessage
	// userInfo is nil if the provider has none.
	userInfo func() (map[string]json.RawMessage, error)
	// graph asks Microsoft which of the mapped groups the person is in. It is nil for others.
	graph func() ([]string, error)
}

// readGroups finds the groups of a person in what the provider signed. A claim that is missing
// means that there are none: most providers leave it out then.
func readGroups(source string, from sources) groupAnswer {
	value, found, err := claimAt(from.token, source)
	switch {
	case err != nil:
		return groupAnswer{problem: auth.GroupsUnreadable, why: err}
	case elsewhere(from.token, source):
		// There were too many for the token. What is in it can be a part of them, and the address that
		// Microsoft names is one that does not exist any more, so nothing of it is used.
		if from.graph == nil {
			return groupAnswer{problem: auth.GroupsNotSent, why: errors.New("the token says that the groups are somewhere else")}
		}
		names, err := from.graph()
		if err != nil {
			return groupAnswer{problem: auth.GroupsUnavailable, why: err}
		}
		return groupAnswer{names: names, partial: true}
	case !found && from.userInfo != nil:
		claims, err := from.userInfo()
		if err != nil {
			return groupAnswer{problem: auth.GroupsUnavailable, why: err}
		}
		if value, found, err = claimAt(claims, source); err != nil {
			return groupAnswer{problem: auth.GroupsUnreadable, why: err}
		}
		if elsewhere(claims, source) {
			return groupAnswer{problem: auth.GroupsNotSent, why: errors.New("UserInfo says that the groups are somewhere else")}
		}
	}
	if !found {
		return groupAnswer{}
	}
	names, err := textsIn(value)
	if err != nil {
		return groupAnswer{problem: auth.GroupsUnreadable, why: fmt.Errorf("the claim %q: %w", source, err)}
	}
	if len(names) > auth.MaxGroups {
		return groupAnswer{problem: auth.GroupsTooMany, why: fmt.Errorf("the claim %q has more than %d groups", source, auth.MaxGroups)}
	}
	return groupAnswer{names: names}
}

// claimAt returns a claim by its name, or one inside of others by a path as in RFC 6901, such as
// /realm_access/roles. A name without a slash at the start is never a path, whatever it contains, so
// it is always clear which claim is meant.
func claimAt(claims map[string]json.RawMessage, source string) (value json.RawMessage, found bool, err error) {
	path, nested := strings.CutPrefix(source, "/")
	if !nested {
		value, found = claims[source]
		return value, found, nil
	}
	for i, part := range strings.Split(path, "/") {
		if i > 0 {
			if isNull(value) {
				return nil, false, nil
			}
			claims = nil
			if err := json.Unmarshal(value, &claims); err != nil {
				return nil, false, fmt.Errorf("the claim %q is not inside of an object", source)
			}
		}
		if value, found = claims[strings.NewReplacer("~1", "/", "~0", "~").Replace(part)]; !found {
			return nil, false, nil
		}
	}
	return value, true, nil
}

func isNull(value json.RawMessage) bool { return string(bytes.TrimSpace(value)) == "null" }

// textsIn reads a list of texts, or a single one, which some providers send for a list of one. It
// is never split. Anything else is an error: half of a list would be a guess.
func textsIn(value json.RawMessage) ([]string, error) {
	if isNull(value) {
		return nil, nil
	}
	var one string
	if json.Unmarshal(value, &one) == nil {
		return []string{one}, nil
	}
	var several []*string
	if err := json.Unmarshal(value, &several); err != nil || slices.Contains(several, nil) {
		return nil, errors.New("it is not a list of texts")
	}
	names := make([]string, len(several))
	for i, name := range several {
		names[i] = *name
	}
	return names, nil
}

// elsewhere reports whether a token says that a claim did not fit, as OpenID Connect and Microsoft
// define it.
func elsewhere(claims map[string]json.RawMessage, source string) bool {
	var distributed map[string]json.RawMessage
	_ = json.Unmarshal(claims["_claim_names"], &distributed)
	if _, named := distributed[source]; named {
		return true
	}
	var has truth
	_ = json.Unmarshal(claims["hasgroups"], &has)
	return bool(has) && source == config.MicrosoftGroups
}

// groupsAtGraph asks Microsoft which of these groups a person is in, also through other groups.
// It asks with the token of their own sign-in, about nobody else, and for nothing else.
func groupsAtGraph(ctx context.Context, client *http.Client, address string, token *oauth2.Token, mapped []string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, graphTimeout)
	defer cancel()
	var names []string
	for batch := range slices.Chunk(mapped, graphBatch) {
		found, err := checkMemberGroups(ctx, client, address, token, batch)
		if err != nil {
			return nil, fmt.Errorf("ask Microsoft Graph for the groups: %w", err)
		}
		for _, name := range found {
			if slices.Contains(batch, name) {
				names = append(names, name)
			}
		}
	}
	return names, nil
}

func checkMemberGroups(ctx context.Context, client *http.Client, address string, token *oauth2.Token, groups []string) ([]string, error) {
	body, err := json.Marshal(struct {
		GroupIDs []string `json:"groupIds"`
	}{groups})
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address+"/v1.0/me/checkMemberGroups", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	token.SetAuthHeader(request)
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		var refusal struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(content, &refusal)
		return nil, fmt.Errorf("status %d, error %q. The app registration needs the delegated permission User.Read", response.StatusCode, signin.Brief(refusal.Error.Code))
	}
	var answer struct {
		Value *[]string `json:"value"`
	}
	if err := json.Unmarshal(content, &answer); err != nil || answer.Value == nil {
		return nil, errors.New("the answer has no list of groups")
	}
	return *answer.Value, nil
}
