package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	teamsAddress  = "https://hunter2.01.environment.api.powerplatform.com:443/powerautomate/automations/direct/workflows/1/triggers/manual/paths/invoke?api-version=1&sig=hunter2"
	signingSecret = "whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"
)

func TestLoadWebhooks(t *testing.T) {
	if cfg, err := Load(slackEnv(nil)); err != nil || cfg.TeamsWebhooks != nil || cfg.Webhooks != nil {
		t.Errorf("without settings: %v", err)
	}
	path := filepath.Join(t.TempDir(), "teams")
	if err := os.WriteFile(path, []byte("Sales="+teamsAddress+"\n\nLager Süd = "+teamsAddress+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(slackEnv(map[string]string{
		"PLOTGRES_TEAMS_WEBHOOKS_FILE": path,
		"PLOTGRES_WEBHOOKS":            "Stock=https://n8n.internal:5678/hunter2?a=b%2Cc, Orders=https://10.0.0.5/",
		"PLOTGRES_WEBHOOK_SECRETS":     "orders=" + signingSecret + ",Stock=" + signingSecret,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if w := cfg.TeamsWebhooks; len(w) != 2 || w[0].Name != "Sales" || w[1].Name != "Lager Süd" || string(w[1].Address.Reveal()) != teamsAddress {
		t.Errorf("Teams = %+v", w)
	}
	if w := cfg.Webhooks; len(w) != 2 || string(w[0].Address.Reveal()) != "https://n8n.internal:5678/hunter2?a=b%2Cc" || string(w[1].SigningSecret.Reveal()) != signingSecret {
		t.Errorf("webhooks = %+v", w)
	}
}

func TestWrongWebhooksAreRefused(t *testing.T) {
	teams := func(value string) map[string]string { return map[string]string{"PLOTGRES_TEAMS_WEBHOOKS": value} }
	hook := func(address, secrets string) map[string]string {
		return map[string]string{"PLOTGRES_WEBHOOKS": address, "PLOTGRES_WEBHOOK_SECRETS": secrets}
	}
	for _, test := range []struct {
		values map[string]string
		want   string
	}{
		{teams(teamsAddress), "PLOTGRES_TEAMS_WEBHOOKS must be a list"},
		{teams("Sales"), "PLOTGRES_TEAMS_WEBHOOKS must be a list"},
		{teams("Sales=" + teamsAddress + ",sales=" + teamsAddress), "a name twice"},
		{teams(" , "), "has no entry"},
		{teams("Sales=https://hunter2.webhook.office.com/webhookb2/hunter2"), "turned off in May 2026"},
		{teams("Sales=https://prod-1.westeurope.logic.azure.com:443/workflows/hunter2?sig=hunter2"), "replaced in November 2025"},
		{teams("Sales=" + strings.Replace(teamsAddress, "&sig=", "&other=", 1)), "has no signature"},
		{teams("Sales=" + strings.Replace(teamsAddress, "https", "http", 1)), "must be the address of a workflow"},
		{teams("Sales=" + strings.Replace(teamsAddress, ":443", ":8443", 1)), "must be the address of a workflow"},
		{teams("Sales=" + strings.Replace(teamsAddress, "platform.com", "platform.com.example.com", 1)), "must be the address of a workflow"},
		{teams("Sales=" + strings.Replace(teamsAddress, ".com:443", ".com@example.com", 1)), "must be the address of a workflow"},
		{hook("Stock=http://hunter2.example.com/", "Stock="+signingSecret), "must start with https://"},
		{hook("Stock=https://hunter2@example.com/", "Stock="+signingSecret), "must start with https://"},
		{hook("Stock=https://example.com:0/", "Stock="+signingSecret), "must start with https://"},
		{hook("Stock=https://example.com/#hunter2", "Stock="+signingSecret), "must start with https://"},
		{hook("Stock=https://hünter2.example/hunter2", "Stock="+signingSecret), "xn-- form"},
		{hook("Stock=https:///hunter2", "Stock="+signingSecret), "must start with https://"},
		{hook("Stock=https://example.com/", ""), "must have a secret with the name"},
		{hook("Stock=https://example.com/", "Orders="+signingSecret), "must have a secret with the name"},
		{hook("Stock=https://example.com/", "Stock=hunter2"), "must be whsec_"},
		{hook("Stock=https://example.com/", "Stock=whsec_aHVudGVyMg=="), "must be whsec_"},
		{hook("", "Stock="+signingSecret), "has more names"},
		{map[string]string{"PLOTGRES_TEAMS_WEBHOOKS": "Sales=" + teamsAddress, "PLOTGRES_PUBLIC_URL": ""}, "also need PLOTGRES_PUBLIC_URL"},
	} {
		_, err := Load(slackEnv(test.values))
		if err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%v: %v, want %q", test.values, err, test.want)
		}
	}
}
