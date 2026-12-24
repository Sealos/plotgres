package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Webhook is an address that gets messages. People choose it by its name.
type Webhook struct {
	Name string
	// Address is a secret, because whoever knows it can send there.
	Address Secret
	// SigningSecret is empty for Teams, which checks no signature.
	SigningSecret Secret
}

const (
	maxWebhookName    = 60
	maxWebhookAddress = 2000
	// signingPrefix and the sizes are those of https://www.standardwebhooks.com.
	signingPrefix  = "whsec_"
	minSigningSize = 24
	maxSigningSize = 64
)

// teamsHost is where Microsoft runs the workflows of Teams. The parts before it name the
// environment of the customer.
var teamsHost = regexp.MustCompile(`^([a-z0-9-]+\.)+api\.powerplatform\.com$`)

// WebhookName returns a name without spaces around it. It is written into lists with commas
// and equals signs, so it has none.
func WebhookName(value string) (name string, ok bool) {
	name = strings.TrimSpace(value)
	return name, name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= maxWebhookName && !strings.ContainsFunc(name, func(r rune) bool {
		return r == ',' || r == '=' || !unicode.IsPrint(r)
	})
}

// ValidWebhookAddress reports whether an address can be that of a webhook. It needs TLS,
// because the messages have data, and because services inside a network that trust everyone
// who reaches them usually have none.
func ValidWebhookAddress(address string) bool {
	_, ok := webhookAddress(address)
	return ok
}

func webhookAddress(address string) (*url.URL, bool) {
	parsed, err := url.Parse(address)
	if err != nil || len(address) > maxWebhookAddress || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || strings.Contains(address, "#") ||
		// The policy for addresses compares the name that is dialled, which is always ASCII.
		strings.ContainsFunc(parsed.Host, func(r rune) bool { return r > unicode.MaxASCII }) {
		return nil, false
	}
	if port := parsed.Port(); port != "" {
		if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
			return nil, false
		}
	}
	return parsed, true
}

// TeamsHost reports whether a host belongs to the workflows of Teams.
func TeamsHost(host string) bool { return teamsHost.MatchString(strings.ToLower(host)) }

// CheckTeamsAddress returns what is wrong with the address of a workflow of Teams, as the end
// of a sentence and without the address, or nothing.
func CheckTeamsAddress(address string) (problem string) {
	const example = "must be the address of a workflow in Teams, such as https://….environment.api.powerplatform.com/powerautomate/…"
	parsed, ok := webhookAddress(address)
	if !ok {
		return example
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case strings.HasSuffix(host, ".webhook.office.com"), host == "outlook.office.com":
		return "is that of a connector, which Microsoft turned off in May 2026. Create a workflow in Teams instead"
	case strings.HasSuffix(host, ".logic.azure.com"):
		return "is an old one, which Microsoft replaced in November 2025. Copy the present one from the workflow"
	case !TeamsHost(host), parsed.Port() != "" && parsed.Port() != "443":
		return example
	case parsed.Query().Get("sig") == "":
		return "has no signature (sig), so the workflow does not accept messages from anyone who has its address. Choose a template that does"
	}
	return ""
}

// SigningKey returns the bytes of a signing secret, which is whsec_ and then base64.
func SigningKey(secret string) (key []byte, ok bool) {
	encoded, found := strings.CutPrefix(secret, signingPrefix)
	key, err := base64.StdEncoding.DecodeString(encoded)
	return key, found && err == nil && len(key) >= minSigningSize && len(key) <= maxSigningSize
}

// NewSigningSecret writes a key as SigningKey reads it.
func NewSigningSecret(key []byte) string {
	return signingPrefix + base64.StdEncoding.EncodeToString(key)
}

// webhooks reads the addresses for Teams and those for other programs. Without a variable
// for one of them, an administrator can enter them in the app.
func webhooks(getenv func(string) string) (teams, others []Webhook, err error) {
	teamsSource, teams, teamsErr := namedSecrets(getenv, "PLOTGRES_TEAMS_WEBHOOKS")
	source, others, othersErr := namedSecrets(getenv, "PLOTGRES_WEBHOOKS")
	secretSource, secrets, secretsErr := namedSecrets(getenv, "PLOTGRES_WEBHOOK_SECRETS")
	if err := errors.Join(teamsErr, othersErr, secretsErr); err != nil {
		return nil, nil, err
	}
	// None of the messages has a value, not even a name: a secret can be in its place.
	var errs []error
	refuse := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	for i, w := range teams {
		if problem := CheckTeamsAddress(string(w.Address.Reveal())); problem != "" {
			refuse("%s: address %d %s", teamsSource, i+1, problem)
		}
	}
	for i := range others {
		w := &others[i]
		if !ValidWebhookAddress(string(w.Address.Reveal())) {
			refuse("%s: address %d must start with https:// and have no user, password or #; write an international host in its xn-- form", source, i+1)
		}
		at := slices.IndexFunc(secrets, func(s Webhook) bool { return strings.EqualFold(s.Name, w.Name) })
		if at < 0 {
			refuse("PLOTGRES_WEBHOOK_SECRETS must have a secret with the name of webhook %d of %s; create one with: echo whsec_$(openssl rand -base64 32)", i+1, source)
			continue
		}
		w.SigningSecret = secrets[at].Address
		if _, ok := SigningKey(string(w.SigningSecret.Reveal())); !ok {
			refuse("%s: secret %d must be whsec_ and then %d to %d bytes as base64; create one with: echo whsec_$(openssl rand -base64 32)", secretSource, at+1, minSigningSize, maxSigningSize)
		}
	}
	if len(secrets) > len(others) {
		refuse("%s has more names than PLOTGRES_WEBHOOKS", secretSource)
	}
	if teamsSource+source != "" && getenv("PLOTGRES_PUBLIC_URL") == "" {
		refuse("PLOTGRES_TEAMS_WEBHOOKS and PLOTGRES_WEBHOOKS also need PLOTGRES_PUBLIC_URL, because the links in the messages start with it")
	}
	if err := errors.Join(errs...); err != nil {
		return nil, nil, err
	}
	return teams, others, nil
}

// namedSecrets reads a list such as Sales=https://…, Stock=https://…, also with one on each
// line. The secret of each is in Address.
func namedSecrets(getenv func(string) string, variable string) (source string, all []Webhook, err error) {
	source, value, err := valueOrFile(getenv, variable)
	if err != nil || source == "" {
		return "", nil, err
	}
	for item := range strings.FieldsFuncSeq(value, func(r rune) bool { return r == ',' || r == '\n' }) {
		if strings.TrimSpace(item) == "" {
			continue
		}
		before, secret, found := strings.Cut(item, "=")
		name, ok := WebhookName(before)
		if secret = strings.TrimSpace(secret); !found || !ok || secret == "" {
			return "", nil, fmt.Errorf("%s must be a list such as Sales=…, Stock=…, with a name of at most %d characters for each; write a comma inside an address as %%2C", source, maxWebhookName)
		}
		if slices.ContainsFunc(all, func(w Webhook) bool { return strings.EqualFold(w.Name, name) }) {
			return "", nil, fmt.Errorf("%s has a name twice", source)
		}
		all = append(all, Webhook{Name: name, Address: NewSecret([]byte(secret))})
	}
	if all == nil {
		return "", nil, fmt.Errorf("%s has no entry; remove it to enter the addresses in Plotgres", source)
	}
	return source, all, nil
}
