package config

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Sharing is what the environment decides about public links. What it leaves open is up to
// an administrator in Plotgres.
type Sharing struct {
	// PublicLinks allows or forbids them. It is nil if the environment does not say it.
	PublicLinks *bool
	// EmbedOrigins are the sites that may show public links in a frame, as Origin writes
	// them. It is nil if the environment does not say it, and can be empty for none.
	EmbedOrigins []string
}

// MaxEmbedOrigins keeps the header that lists them short enough for every proxy.
const MaxEmbedOrigins = 50

// webOrigin has nothing that could end the directive of a policy or add another one.
var webOrigin = regexp.MustCompile(`^https?://([a-z0-9_-]+(\.[a-z0-9_-]+)*|\[[0-9a-f:.]+\])(:[0-9]{1,5})?$`)

// Origin returns the origin of a website as browsers write it, such as https://example.com.
// It accepts no path and no wildcard.
func Origin(value string) (origin string, ok bool) {
	origin, err := publicOrigin(func(string) string { return strings.TrimSpace(value) })
	return origin, err == nil && len(origin) <= 300 && webOrigin.MatchString(origin)
}

func sharing(getenv func(string) string) (s Sharing, err error) {
	switch value := getenv("PLOTGRES_PUBLIC_LINKS"); value {
	case "":
	case "true", "false":
		allowed := value == "true"
		s.PublicLinks = &allowed
	default:
		return s, fmt.Errorf("PLOTGRES_PUBLIC_LINKS must be true or false, got %q", value)
	}
	switch value := getenv("PLOTGRES_EMBED_ORIGINS"); value {
	case "":
		return s, nil
	case "none":
		s.EmbedOrigins = []string{}
		return s, nil
	default:
		for item := range strings.SplitSeq(value, ",") {
			origin, ok := Origin(item)
			if !ok {
				// The value is left out because it could contain a password.
				return s, errors.New("PLOTGRES_EMBED_ORIGINS must be none, or a comma-separated list of sites such as https://intranet.example.com, without a path or a *")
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
