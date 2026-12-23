package config

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	testWebhook = "https://hooks.slack.com/services/T000/B000/hunter2"
	testToken   = "xoxb-1-hunter2"
)

func slackEnv(changes map[string]string) func(string) string {
	values := map[string]string{"PLOTGRES_PUBLIC_URL": "https://plotgres.example.com"}
	maps.Copy(values, changes)
	return env(values)
}

func TestLoadSlack(t *testing.T) {
	if cfg, err := Load(env(nil)); err != nil || cfg.Slack != nil {
		t.Errorf("without settings: %v, %v", cfg.Slack, err)
	}
	cfg, err := Load(slackEnv(map[string]string{"PLOTGRES_SLACK_WEBHOOK_URL": testWebhook}))
	if err != nil {
		t.Fatal(err)
	}
	if c := cfg.Slack; c.Method != SlackWebhook || string(c.Secret.Reveal()) != testWebhook || c.Channels != nil || c.DefaultChannel != "" {
		t.Errorf("a webhook = %+v", c)
	}
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(testToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(slackEnv(map[string]string{
		"PLOTGRES_SLACK_BOT_TOKEN_FILE": path, "PLOTGRES_SLACK_DEFAULT_CHANNEL": "alerts", "PLOTGRES_SLACK_CHANNELS": "#größe-1, #alerts,C0123456789",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c := cfg.Slack; c.Method != SlackBotToken || string(c.Secret.Reveal()) != testToken || c.DefaultChannel != "#alerts" ||
		!slices.Equal(c.Channels, []string{"#alerts", "#größe-1", "C0123456789"}) {
		t.Errorf("a token = %+v", c)
	}
}

func TestIncompleteSlackIsRefused(t *testing.T) {
	hook, token := map[string]string{"PLOTGRES_SLACK_WEBHOOK_URL": testWebhook}, map[string]string{"PLOTGRES_SLACK_BOT_TOKEN": testToken, "PLOTGRES_SLACK_DEFAULT_CHANNEL": "#alerts"}
	for _, test := range []struct {
		base, changes map[string]string
		want          string
	}{
		{hook, map[string]string{"PLOTGRES_SLACK_WEBHOOK_URL": "https://hooks.slack.com.example.com/services/T/B/hunter2"}, "PLOTGRES_SLACK_WEBHOOK_URL must be the address"},
		{hook, map[string]string{"PLOTGRES_SLACK_WEBHOOK_URL": "http://hooks.slack.com/services/T/B/hunter2"}, "PLOTGRES_SLACK_WEBHOOK_URL must be the address"},
		{hook, map[string]string{"PLOTGRES_SLACK_WEBHOOK_URL": "https://hooks.slack.com/services/T/B/hunter2?a=b"}, "PLOTGRES_SLACK_WEBHOOK_URL must be the address"},
		{hook, map[string]string{"PLOTGRES_SLACK_WEBHOOK_URL": "https://a@hooks.slack.com/services/T/B/hunter2"}, "PLOTGRES_SLACK_WEBHOOK_URL must be the address"},
		{hook, map[string]string{"PLOTGRES_SLACK_WEBHOOK_URL": testToken}, "PLOTGRES_SLACK_WEBHOOK_URL must be the address"},
		{hook, map[string]string{"PLOTGRES_SLACK_DEFAULT_CHANNEL": "#alerts"}, "a webhook has one channel"},
		{hook, map[string]string{"PLOTGRES_SLACK_BOT_TOKEN": testToken}, "set either PLOTGRES_SLACK_WEBHOOK_URL or PLOTGRES_SLACK_BOT_TOKEN, not both"},
		{hook, map[string]string{"PLOTGRES_SLACK_WEBHOOK_URL_FILE": "/run/hunter2"}, "PLOTGRES_SLACK_WEBHOOK_URL or PLOTGRES_SLACK_WEBHOOK_URL_FILE"},
		{hook, map[string]string{"PLOTGRES_PUBLIC_URL": ""}, "PLOTGRES_SLACK_WEBHOOK_URL also needs PLOTGRES_PUBLIC_URL"},
		{token, map[string]string{"PLOTGRES_SLACK_BOT_TOKEN": "xoxp-hunter2"}, "starts with xoxb-"},
		{token, map[string]string{"PLOTGRES_SLACK_BOT_TOKEN": testWebhook}, "starts with xoxb-"},
		{token, map[string]string{"PLOTGRES_SLACK_BOT_TOKEN": testToken + "\nhunter2"}, "starts with xoxb-"},
		{token, map[string]string{"PLOTGRES_SLACK_BOT_TOKEN": ""}, "PLOTGRES_SLACK_BOT_TOKEN is required"},
		{token, map[string]string{"PLOTGRES_SLACK_BOT_TOKEN": "", "PLOTGRES_SLACK_BOT_TOKEN_FILE": "/run/hunter2"}, "the file named by PLOTGRES_SLACK_BOT_TOKEN_FILE cannot"},
		{token, map[string]string{"PLOTGRES_SLACK_DEFAULT_CHANNEL": ""}, "PLOTGRES_SLACK_DEFAULT_CHANNEL is required"},
		{token, map[string]string{"PLOTGRES_SLACK_DEFAULT_CHANNEL": "xoxb-hunter2 "}, ""}, // It has the form of a name.
		{token, map[string]string{"PLOTGRES_SLACK_DEFAULT_CHANNEL": "#Alerts"}, "PLOTGRES_SLACK_DEFAULT_CHANNEL is required"},
		{token, map[string]string{"PLOTGRES_SLACK_CHANNELS": "#a,"}, "PLOTGRES_SLACK_CHANNELS must be"},
		{token, map[string]string{"PLOTGRES_SLACK_CHANNELS": "@Hunter2"}, "PLOTGRES_SLACK_CHANNELS must be"},
		{token, map[string]string{"PLOTGRES_PUBLIC_URL": ""}, "PLOTGRES_SLACK_BOT_TOKEN also needs PLOTGRES_PUBLIC_URL"},
	} {
		values := maps.Clone(test.base)
		maps.Copy(values, test.changes)
		_, err := Load(slackEnv(values))
		if test.want == "" {
			if err != nil {
				t.Errorf("%v: %v", test.changes, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(strings.ToLower(err.Error()), "hunter2") {
			t.Errorf("%v: %v, want %q", test.changes, err, test.want)
		}
	}
}
