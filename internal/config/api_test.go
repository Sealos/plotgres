package config

import (
	"strings"
	"testing"
)

func TestAPI(t *testing.T) {
	t.Parallel()
	cfg, err := Load(env(nil))
	if err != nil || cfg.API.Tokens != nil || cfg.API.TokenMaxDays != nil || cfg.API.MCP != nil || cfg.API.TokenSignInDays != nil {
		t.Errorf("without settings: %+v, %v", cfg.API, err)
	}
	cfg, err = Load(env(map[string]string{"PLOTGRES_API_TOKENS": "true", "PLOTGRES_API_TOKEN_MAX_DAYS": "30", "PLOTGRES_MCP": "false", "PLOTGRES_API_TOKEN_SIGN_IN_DAYS": "0"}))
	if err != nil {
		t.Fatal(err)
	}
	if !*cfg.API.Tokens || *cfg.API.TokenMaxDays != 30 || *cfg.API.MCP || *cfg.API.TokenSignInDays != 0 {
		t.Errorf("with settings: %+v", cfg.API)
	}
	for name, values := range map[string][]string{
		"PLOTGRES_API_TOKENS":             {"yes", "1", "TRUE"},
		"PLOTGRES_MCP":                    {"on"},
		"PLOTGRES_API_TOKEN_MAX_DAYS":     {"0", "-1", "3651", "1.5", "never"},
		"PLOTGRES_API_TOKEN_SIGN_IN_DAYS": {"-1", "3651", "never"},
	} {
		for _, value := range values {
			if _, err := Load(env(map[string]string{name: value})); err == nil {
				t.Errorf("%s=%s was accepted", name, value)
			}
		}
	}
}

func TestApplicationHosts(t *testing.T) {
	with := func(value, publicURL string) ([]string, error) {
		cfg, err := Load(env(map[string]string{"PLOTGRES_MCP_APPLICATION_HOSTS": value, "PLOTGRES_PUBLIC_URL": publicURL}))
		return cfg.API.ApplicationHosts, err
	}
	const public = "https://plotgres.example.com"
	if hosts, err := with("", ""); err != nil || hosts != nil {
		t.Errorf("not set: %v, %v", hosts, err)
	}
	if hosts, err := with("none", ""); err != nil || hosts == nil || len(hosts) != 0 {
		t.Errorf("none: %v, %v", hosts, err)
	}
	for _, origin := range []string{public, "http://localhost:8080"} {
		if hosts, err := with("Claude.ai, vscode.dev:443,claude.ai,app.example:8443", origin); err != nil || strings.Join(hosts, " ") != "claude.ai vscode.dev app.example:8443" {
			t.Errorf("%s: %v, %v", origin, hosts, err)
		}
	}
	for _, origin := range []string{"", "http://plotgres.example.com"} {
		if _, err := with("claude.ai", origin); err == nil {
			t.Errorf("with the public address %q: no error", origin)
		}
	}
	for _, wrong := range []string{"https://claude.ai", "claude.ai/", "*.claude.ai", "*", "claude", "127.0.0.1", "::1", "[::1]", "claude.ai:", "claude.ai:0", "a..b", "-a.b", "a b.c", ",", "a@claude.ai", "claude.ai."} {
		if hosts, err := with(wrong, public); err == nil {
			t.Errorf("%q is accepted as %v", wrong, hosts)
		}
	}
}
