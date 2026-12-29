package config

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Sealos/plotgres/internal/address"
)

// Sharing is what the environment decides about public links and embeds. What it leaves open is up to
// an administrator in Plotgres.
type Sharing struct {
	// PublicLinks allows or forbids them. It is nil if the environment does not say it.
	PublicLinks *bool
	// SignedEmbedding allows or forbids other sites to show dashboards with signed tokens. It is
	// nil if the environment does not say it.
	SignedEmbedding *bool
	// EmbedOrigins are the sites that may show public links and embeds in a frame, as Origin writes
	// them. It is nil if the environment does not say it, and can be empty for none.
	EmbedOrigins []string
}

// MaxEmbedOrigins keeps the header that lists them short enough for every proxy.
const MaxEmbedOrigins = 50

// Why Origin does not accept a site. They do not have the value, which could contain a password.
var (
	ErrNoOrigin = errors.New("each site must be an address such as https://intranet.example.com, without a path or a *")
	// ErrUnnamedHost is for hosts that websites can have, but that the grammar of a content
	// security policy does not know. Browsers would ignore the site without a word.
	ErrUnnamedHost = errors.New("a site cannot have an IPv6 address or a host with an underscore: browsers do not accept them in the list of sites that may show a page. Give it another name")
)

var (
	// webOrigin has nothing that could end the directive of a policy or add another one.
	webOrigin = regexp.MustCompile(`^https?://[a-z0-9-]+(\.[a-z0-9-]+)*(:[0-9]{1,5})?$`)
	// unnamedHost would be one if policies could name every host.
	unnamedHost = regexp.MustCompile(`^https?://([a-z0-9_-]+(\.[a-z0-9_-]+)*|\[[0-9a-f:.]+\])(:[0-9]{1,5})?$`)
)

// Origin returns the origin of a website as browsers write it, such as https://example.com, if
// a content security policy can name it. It accepts no path and no wildcard. The error is
// ErrNoOrigin or ErrUnnamedHost.
func Origin(value string) (string, error) {
	site, err := address.Parse(strings.TrimSpace(value))
	origin := string(site.Origin())
	switch {
	case err != nil || site.Path() != "" || len(origin) > 300:
		return "", ErrNoOrigin
	case webOrigin.MatchString(origin):
		return origin, nil
	case unnamedHost.MatchString(origin):
		return "", ErrUnnamedHost
	}
	return "", ErrNoOrigin
}

func sharing(getenv func(string) string) (s Sharing, err error) {
	if s.PublicLinks, err = choice(getenv, "PLOTGRES_PUBLIC_LINKS"); err != nil {
		return s, err
	}
	if s.SignedEmbedding, err = choice(getenv, "PLOTGRES_SIGNED_EMBEDDING"); err != nil {
		return s, err
	}
	switch value := getenv("PLOTGRES_EMBED_ORIGINS"); value {
	case "":
		return s, nil
	case "none":
		s.EmbedOrigins = []string{}
		return s, nil
	default:
		for item := range strings.SplitSeq(value, ",") {
			origin, err := Origin(item)
			if err != nil {
				return s, fmt.Errorf("PLOTGRES_EMBED_ORIGINS must be none, or a comma-separated list of sites: %w", err)
			}
			if !slices.Contains(s.EmbedOrigins, origin) {
				s.EmbedOrigins = append(s.EmbedOrigins, origin)
			}
		}
		if len(s.EmbedOrigins) > MaxEmbedOrigins {
			return s, fmt.Errorf("PLOTGRES_EMBED_ORIGINS can have at most %d sites", MaxEmbedOrigins)
		}
		return s, nil
	}
}
