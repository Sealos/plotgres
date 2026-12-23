package config

import "testing"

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
