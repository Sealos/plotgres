package config

import (
	"strings"
	"testing"
)

func TestMaps(t *testing.T) {
	const makers = "© OpenStreetMap contributors https://www.openstreetmap.org/copyright"
	load := func(tiles, attribution string) (Maps, error) {
		return mapSettings(func(name string) string {
			return map[string]string{"PLOTGRES_MAP_TILES_URL": tiles, "PLOTGRES_MAP_ATTRIBUTION": attribution}[name]
		})
	}
	if m, err := load("", ""); err != nil || m != (Maps{}) {
		t.Errorf("without a server: %+v, %v", m, err)
	}
	for tiles, origin := range map[string]string{
		"https://tiles.example.com/{z}/{x}/{y}{r}.png?key=zebra": "https://tiles.example.com",
		"http://localhost:8080/{z}/{y}/{x}":                      "http://localhost:8080",
	} {
		if m, err := load(tiles, makers); err != nil || m != (Maps{tiles, origin, makers}) {
			t.Errorf("%s: %+v, %v", tiles, m, err)
		}
	}
	for _, wrong := range [][2]string{
		{"", makers}, {"https://tiles.example.com/{z}/{x}/{y}?key=zebra", ""}, {"https://tiles.example.com/{z}/{x}?key=zebra", makers},
		{"https://{s}.example.com/{z}/{x}/{y}?key=zebra", makers}, {"https://*.example.com/{z}/{x}/{y}", makers}, {"ftp://tiles.example.com/{z}/{x}/{y}", makers},
		{"https://zebra:zebra@tiles.example.com/{z}/{x}/{y}", makers}, {"/{z}/{x}/{y}", makers}, {"https://tiles.example.com/{z}/{x}/{y}?key={zebra}", makers}, {"https://a.example.com;script-src/{z}/{x}/{y}", makers},
		{"https://tiles.example.com/{z}/{x}/{y}", "a\nb"}, {"https://tiles.example.com/{z}/{x}/{y}", strings.Repeat("a", 301)},
	} {
		if m, err := load(wrong[0], wrong[1]); err == nil || m != (Maps{}) || strings.Contains(err.Error(), "zebra") {
			t.Errorf("%q: %+v, %v", wrong, m, err)
		}
	}
}
