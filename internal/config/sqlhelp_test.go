package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadSQLHelp(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil || cfg.SQLHelp != nil || cfg.SQLHelpLimits != (SQLHelpLimits{PerUser: 30, Total: 1000, Bytes: 40_000, Time: 2 * time.Minute}) {
		t.Errorf("without settings: %+v %+v %v", cfg.SQLHelp, cfg.SQLHelpLimits, err)
	}
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte("hunter2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(env(map[string]string{"PLOTGRES_SQL_HELP_PROVIDER": "anthropic", "PLOTGRES_SQL_HELP_MODEL": "made-up", "PLOTGRES_SQL_HELP_KEY_FILE": path,
		"PLOTGRES_SQL_HELP_PER_USER": "3", "PLOTGRES_SQL_HELP_TOTAL": "5", "PLOTGRES_SQL_HELP_MAX_KILOBYTES": "8", "PLOTGRES_SQL_HELP_TIMEOUT_SECONDS": "10"}))
	if err != nil {
		t.Fatal(err)
	}
	if c := cfg.SQLHelp; c.Provider != SQLHelpAnthropic || c.Address != "https://api.anthropic.com" || c.Model != "made-up" || string(c.Key.Reveal()) != "hunter2" {
		t.Errorf("Anthropic = %+v", c)
	}
	if cfg.SQLHelpLimits != (SQLHelpLimits{3, 5, 8000, 10 * time.Second}) {
		t.Errorf("limits = %+v", cfg.SQLHelpLimits)
	}
	// A model on one's own network often has neither TLS nor a key.
	cfg, err = Load(env(map[string]string{"PLOTGRES_SQL_HELP_PROVIDER": "chat_completions", "PLOTGRES_SQL_HELP_URL": "http://models:11434/v1/", "PLOTGRES_SQL_HELP_MODEL": "llama3.2:3b"}))
	if err != nil {
		t.Fatal(err)
	}
	if c := cfg.SQLHelp; c.Address != "http://models:11434/v1" || c.Key.Reveal() != nil {
		t.Errorf("chat completions = %+v", c)
	}
}

func TestLoadRefusesSQLHelp(t *testing.T) {
	own := map[string]string{"PLOTGRES_SQL_HELP_PROVIDER": "chat_completions", "PLOTGRES_SQL_HELP_URL": "https://models.example.com/v1", "PLOTGRES_SQL_HELP_MODEL": "made-up"}
	for name, test := range map[string]struct {
		change map[string]string
		want   string
	}{
		"no provider":           {map[string]string{"PLOTGRES_SQL_HELP_PROVIDER": ""}, "PLOTGRES_SQL_HELP_PROVIDER is required"},
		"another provider":      {map[string]string{"PLOTGRES_SQL_HELP_PROVIDER": "hunter2"}, "PLOTGRES_SQL_HELP_PROVIDER must be"},
		"no address":            {map[string]string{"PLOTGRES_SQL_HELP_URL": ""}, "PLOTGRES_SQL_HELP_URL must start"},
		"another protocol":      {map[string]string{"PLOTGRES_SQL_HELP_URL": "file:///hunter2"}, "PLOTGRES_SQL_HELP_URL must start"},
		"a password in it":      {map[string]string{"PLOTGRES_SQL_HELP_URL": "https://me:hunter2@models.example.com"}, "PLOTGRES_SQL_HELP_URL must start"},
		"a query in it":         {map[string]string{"PLOTGRES_SQL_HELP_URL": "https://models.example.com?key=hunter2"}, "PLOTGRES_SQL_HELP_URL must start"},
		"no model":              {map[string]string{"PLOTGRES_SQL_HELP_MODEL": ""}, "PLOTGRES_SQL_HELP_MODEL must be"},
		"a model of two lines":  {map[string]string{"PLOTGRES_SQL_HELP_MODEL": "a\nhunter2"}, "PLOTGRES_SQL_HELP_MODEL must be"},
		"a key of two lines":    {map[string]string{"PLOTGRES_SQL_HELP_KEY": "a\nhunter2"}, "PLOTGRES_SQL_HELP_KEY (or its file) must be"},
		"Anthropic without key": {map[string]string{"PLOTGRES_SQL_HELP_PROVIDER": "anthropic"}, "PLOTGRES_SQL_HELP_KEY (or its file) is required"},
		"no size":               {map[string]string{"PLOTGRES_SQL_HELP_MAX_KILOBYTES": "0"}, "PLOTGRES_SQL_HELP_MAX_KILOBYTES must be"},
	} {
		values := map[string]string{}
		for _, from := range []map[string]string{own, test.change} {
			for key, value := range from {
				values[key] = value
			}
		}
		_, err := Load(env(values))
		if err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Each part of the settings has an error of its own, or one would hide another.
func TestEveryErrorIsReported(t *testing.T) {
	_, err := Load(env(map[string]string{"PLOTGRES_SECRETS_DIRECTORY": "secrets", "PLOTGRES_SQL_HELP_PER_USER": "none"}))
	for _, name := range []string{"PLOTGRES_SECRETS_DIRECTORY", "PLOTGRES_SQL_HELP_PER_USER"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s is not in %v", name, err)
		}
	}
}
