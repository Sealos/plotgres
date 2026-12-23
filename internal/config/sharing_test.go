package config

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestLoadSharing(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil || cfg.Sharing.PublicLinks != nil || cfg.Sharing.EmbedOrigins != nil {
		t.Fatalf("by default: %+v, %v", cfg.Sharing, err)
	}
	cfg, err = Load(env(map[string]string{"PLOTGRES_PUBLIC_LINKS": "true",
		"PLOTGRES_EMBED_ORIGINS": "https://Intranet.example.com/, http://localhost:3000,https://intranet.example.com:443"}))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"https://intranet.example.com", "http://localhost:3000"}; !*cfg.Sharing.PublicLinks || !slices.Equal(cfg.Sharing.EmbedOrigins, want) {
		t.Errorf("got %+v", cfg.Sharing)
	}
	cfg, err = Load(env(map[string]string{"PLOTGRES_PUBLIC_LINKS": "false", "PLOTGRES_EMBED_ORIGINS": "none"}))
	if err != nil || *cfg.Sharing.PublicLinks || cfg.Sharing.EmbedOrigins == nil || len(cfg.Sharing.EmbedOrigins) != 0 {
		t.Errorf("forbidden: %+v, %v", cfg.Sharing, err)
	}
	for _, value := range []string{"yes", "1", "TRUE"} {
		if _, err := Load(env(map[string]string{"PLOTGRES_PUBLIC_LINKS": value})); err == nil {
			t.Errorf("PLOTGRES_PUBLIC_LINKS=%s was accepted", value)
		}
	}
}

// What is accepted becomes a part of a header, and must not be able to change the rest of it.
func TestOriginsCannotChangeThePolicy(t *testing.T) {
	for _, value := range []string{
		"", " ", "*", "https://*", "https://*.example.com", "https:", "https://", "example.com", "'self'", "data:", "javascript:alert(1)",
		"ftp://example.com", "https://example.com/path", "https://example.com?x", "https://user@example.com", "https://user:zebra@example.com",
		"https://example.com;script-src", "https://a;b.example.com", "https://a,b.example.com", "https://a b.example.com", "https://a'b.example.com",
		"https://example.com\r\nSet-Cookie: a=b", "https://ex\nample.com", "https://example.com:99999999", "https://exämple.com",
		"https://" + strings.Repeat("a", 400) + ".com",
	} {
		if origin, err := Origin(value); !errors.Is(err, ErrNoOrigin) {
			t.Errorf("%q was accepted as %q", value, origin)
		}
		if strings.TrimSpace(value) != "" {
			if _, err := Load(env(map[string]string{"PLOTGRES_EMBED_ORIGINS": "https://ok.example.com, " + value})); err == nil || strings.Contains(err.Error(), "zebra") {
				t.Errorf("the environment with %q: %v", value, err)
			}
		}
	}
	for value, want := range map[string]string{"https://10.0.0.5:8443": "https://10.0.0.5:8443", " https://a.example ": "https://a.example"} {
		if got, err := Origin(value); err != nil || got != want {
			t.Errorf("Origin(%q) = %q, %v", value, got, err)
		}
	}
}

// The grammar of a content security policy has no IPv6 addresses and no underscores, so a
// browser would ignore the site, and nobody would know why.
func TestOriginsThatNoPolicyCanName(t *testing.T) {
	for _, value := range []string{"http://[::1]:80", "https://[2001:db8::1]:8443", "https://my_app.example.com", "https://a.b_c", "https://_"} {
		if origin, err := Origin(value); !errors.Is(err, ErrUnnamedHost) {
			t.Errorf("Origin(%q) = %q, %v", value, origin, err)
		}
		if _, err := Load(env(map[string]string{"PLOTGRES_EMBED_ORIGINS": value})); err == nil || !strings.Contains(err.Error(), "underscore") {
			t.Errorf("the environment with %q: %v", value, err)
		}
	}
}
