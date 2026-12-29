package address

import (
	"net/http"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for value, want := range map[string]struct {
		origin Origin
		path   string
	}{
		"https://example.com":                      {"https://example.com", ""},
		"https://example.com/":                     {"https://example.com", ""},
		"https://example.com//":                    {"https://example.com", ""},
		"https://example.com/analytics":            {"https://example.com", "/analytics"},
		"https://example.com/analytics/":           {"https://example.com", "/analytics"},
		"HTTPS://Example.com:443/Team/analytics":   {"https://example.com", "/Team/analytics"},
		"http://[2001:DB8::1]:8080/a_b/c-d/e.f/~g": {"http://[2001:db8::1]:8080", "/a_b/c-d/e.f/~g"},
		"https://example.com/api":                  {"https://example.com", "/api"},
		"https://example.com/healthz/plotgres":     {"https://example.com", "/healthz/plotgres"},
		"https://example.com/a/.well-known":        {"https://example.com", "/a/.well-known"},
	} {
		got, err := Parse(value)
		if err != nil || got.Origin() != want.origin || got.Path() != want.path || got.String() != string(want.origin)+want.path {
			t.Errorf("%s: %q and %q, %v", value, got.Origin(), got.Path(), err)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	for value, want := range map[string]error{
		"":                                      errForm,
		"example.com/analytics":                 errForm,
		"ftp://example.com/analytics":           errForm,
		"https://ada:zebra@example.com/a":       errForm,
		"https://example.com/a?b=c":             errQuery,
		"https://example.com/a#b":               errQuery,
		"https://bücher.example/a":              errASCII,
		"https://[fe80::1%25en0]/a":             errIPv6,
		"https://example.com/../a":              errPath,
		"https://example.com/a/..":              errPath,
		"https://example.com/a/./b":             errPath,
		"https://example.com/...":               errPath,
		"https://example.com/%2e%2e/a":          errPath,
		"https://example.com/a%2Fb":             errPath,
		"https://example.com/a%5Cb":             errPath,
		"https://example.com/a%20b":             errPath,
		"https://example.com/a//b":              errPath,
		"https://example.com//a":                errPath,
		"https://example.com/a//":               errPath,
		"https://example.com/a;b":               errPath,
		"https://example.com/a\"b":              errPath,
		"https://example.com/é":                 errPath,
		"https://example.com/{id}":              errPath,
		"https://example.com/healthz":           errHealth,
		"https://example.com/readyz/":           errHealth,
		"https://example.com/.well-known":       errKnown,
		"https://example.com/.well-known/a/":    errKnown,
		"https://a/" + strings.Repeat("a", 200): errPath,
	} {
		if got, err := Parse(value); err != want { //nolint:errorlint // They are never wrapped.
			t.Errorf("%s: %q, %v, want %v", value, got, err, want)
		}
	}
}

func TestAddressesAndCookies(t *testing.T) {
	for _, test := range []struct {
		at             Public
		to, name, path string
		secure         bool
	}{
		{Public{}, "/questions/1", "__Host-x", "/", true},
		{MustParse("https://example.com"), "https://example.com/questions/1", "__Host-x", "/", true},
		{MustParse("http://example.com"), "http://example.com/questions/1", "x", "/", false},
		{MustParse("https://example.com/analytics"), "https://example.com/analytics/questions/1", "__Secure-x", "/analytics", true},
		{MustParse("http://localhost:8080/analytics"), "http://localhost:8080/analytics/questions/1", "x", "/analytics", false},
	} {
		c := test.at.Cookie("x", "secret", 60, http.SameSiteLaxMode)
		if got := test.at.To("/questions/1"); got != test.to || c.Name != test.name || c.Path != test.path || c.Secure != test.secure || !c.HttpOnly || c.Valid() != nil {
			t.Errorf("%q: %s and %s", test.at, got, c)
		}
	}
	if (Public{}).IsKnown() || !MustParse("http://a").IsKnown() {
		t.Error("IsKnown is wrong")
	}
}
