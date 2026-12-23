package config

import (
	"errors"
	"net/url"
	"strings"
	"unicode"
)

// Maps is the server for the pictures below the places of a map. Without one, a map has the outlines that come with
// Plotgres.
type Maps struct {
	// TilesURL has {z}, {x} and {y}, and can have {r}. Browsers ask it directly, so everybody who sees a map can read it.
	TilesURL string
	// TilesOrigin is the origin of TilesURL, as Origin writes it.
	TilesOrigin string
	// Attribution names the makers of the pictures.
	Attribution string
}

const maxAttribution = 300

func mapSettings(getenv func(string) string) (m Maps, err error) {
	m.TilesURL, m.Attribution = getenv("PLOTGRES_MAP_TILES_URL"), strings.TrimSpace(getenv("PLOTGRES_MAP_ATTRIBUTION"))
	if m.TilesURL == "" {
		if m.Attribution != "" {
			return Maps{}, errors.New("PLOTGRES_MAP_ATTRIBUTION needs PLOTGRES_MAP_TILES_URL")
		}
		return Maps{}, nil
	}
	// The URL can have a key, so no error quotes it.
	const form = "PLOTGRES_MAP_TILES_URL must look like https://tiles.example.com/{z}/{x}/{y}.png, without placeholders in the host"
	parsed, err := url.Parse(m.TilesURL)
	if err != nil || parsed.User != nil {
		return Maps{}, errors.New(form)
	}
	if m.TilesOrigin, err = Origin(parsed.Scheme + "://" + parsed.Host); err != nil {
		return Maps{}, errors.New(form)
	}
	for _, placeholder := range []string{"{z}", "{x}", "{y}"} {
		if !strings.Contains(m.TilesURL, placeholder) {
			return Maps{}, errors.New(form)
		}
	}
	// The map would stop at any other placeholder.
	if strings.ContainsAny(strings.NewReplacer("{z}", "", "{x}", "", "{y}", "", "{r}", "").Replace(m.TilesURL), "{}") {
		return Maps{}, errors.New(form)
	}
	if m.Attribution == "" || len(m.Attribution) > maxAttribution || strings.ContainsFunc(m.Attribution, unicode.IsControl) {
		return Maps{}, errors.New("PLOTGRES_MAP_ATTRIBUTION must name the makers of the map in one line of at most 300 bytes, as their licence asks")
	}
	return m, nil
}
