package config

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const testURL = "postgres://plotgres:hunter2@localhost:5432/plotgres"

var testKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))

func env(overrides map[string]string) func(string) string {
	values := map[string]string{"DATABASE_URL": testURL, "PLOTGRES_ENCRYPTION_KEY": testKey}
	for name, value := range overrides {
		values[name] = value
	}
	return func(name string) string { return values[name] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(cfg.DatabaseURL.Reveal()); got != testURL {
		t.Errorf("DatabaseURL = %q", got)
	}
	if got := cfg.EncryptionKey.Reveal(); !bytes.Equal(got, bytes.Repeat([]byte{7}, 32)) {
		t.Errorf("EncryptionKey = %v", got)
	}
	if cfg.ListenAddress != ":8080" || cfg.LogLevel != slog.LevelInfo || cfg.TrustedProxies != nil {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"PLOTGRES_LISTEN_ADDRESS":  "127.0.0.1:9000",
		"PLOTGRES_TRUSTED_PROXIES": "10.1.2.3/8, 192.0.2.7,2001:db8::/32, ::ffff:198.51.100.7, ::ffff:172.16.0.0/108",
		"PLOTGRES_LOG_LEVEL":       "debug",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("192.0.2.7/32"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("198.51.100.7/32"),
		netip.MustParsePrefix("172.16.0.0/12"),
	}
	if !slices.Equal(cfg.TrustedProxies, want) {
		t.Errorf("TrustedProxies = %v", cfg.TrustedProxies)
	}
	if cfg.ListenAddress != "127.0.0.1:9000" || cfg.LogLevel != slog.LevelDebug {
		t.Errorf("unexpected values: %+v", cfg)
	}
}

func TestLoadExportLimits(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil || cfg.ExportRows != 1_000_000 || cfg.ExportMegabytes != 1000 {
		t.Errorf("defaults = %d rows, %d MB, %v", cfg.ExportRows, cfg.ExportMegabytes, err)
	}
	cfg, err = Load(env(map[string]string{"PLOTGRES_EXPORT_MAX_ROWS": "7", "PLOTGRES_EXPORT_MAX_MEGABYTES": "8"}))
	if err != nil || cfg.ExportRows != 7 || cfg.ExportMegabytes != 8 {
		t.Errorf("limits = %d rows, %d MB, %v", cfg.ExportRows, cfg.ExportMegabytes, err)
	}
}

func TestLoadRetention(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil || cfg.HistoryDays != 90 || cfg.HistoryRows != 500_000 || cfg.AuditDays != 365 {
		t.Errorf("defaults = %d days, %d rows, %d days, %v", cfg.HistoryDays, cfg.HistoryRows, cfg.AuditDays, err)
	}
	cfg, err = Load(env(map[string]string{"PLOTGRES_HISTORY_DAYS": "7", "PLOTGRES_HISTORY_MAX_ROWS": "8", "PLOTGRES_AUDIT_DAYS": "36500"}))
	if err != nil || cfg.HistoryDays != 7 || cfg.HistoryRows != 8 || cfg.AuditDays != 36_500 {
		t.Errorf("limits = %d days, %d rows, %d days, %v", cfg.HistoryDays, cfg.HistoryRows, cfg.AuditDays, err)
	}
	// 0 could mean nothing or everything, so it is refused.
	for _, name := range []string{"PLOTGRES_HISTORY_DAYS", "PLOTGRES_HISTORY_MAX_ROWS", "PLOTGRES_AUDIT_DAYS"} {
		for _, value := range []string{"0", "-1", "1.5", "forever", "99999999999"} {
			if _, err := Load(env(map[string]string{name: value})); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s=%s gives %v", name, value, err)
			}
		}
	}
	if _, err := Load(env(map[string]string{"PLOTGRES_AUDIT_DAYS": "36501"})); err == nil {
		t.Error("more than 100 years are accepted")
	}
}

func TestPublicOriginIsWrittenAsBrowsersDo(t *testing.T) {
	tests := map[string]string{
		"":                               "",
		"https://plotgres.example.com":   "https://plotgres.example.com",
		"HTTPS://Plotgres.Example.com/":  "https://plotgres.example.com",
		"https://plotgres.example:443":   "https://plotgres.example",
		"http://plotgres.example:80/":    "http://plotgres.example",
		"http://plotgres.example:443":    "http://plotgres.example:443",
		"http://192.0.2.7:8080":          "http://192.0.2.7:8080",
		"http://[2001:db8::1]:80":        "http://[2001:db8::1]",
		"https://[2001:db8::1]:8443":     "https://[2001:db8::1]:8443",
		"http://[2001:DB8:0:0:0:0:0:1]":  "http://[2001:db8::1]",
		"https://[0:0:0:0:0:0:0:1]:8443": "https://[::1]:8443",
		"http://[::ffff:192.0.2.7]":      "http://[::ffff:c000:207]",
		"https://xn--bcher-kva.example/": "https://xn--bcher-kva.example",
	}
	for value, want := range tests {
		cfg, err := Load(env(map[string]string{"PLOTGRES_PUBLIC_URL": value}))
		if err != nil || cfg.PublicOrigin != want {
			t.Errorf("PLOTGRES_PUBLIC_URL=%q gives %q, %v; want %q", value, cfg.PublicOrigin, err, want)
		}
	}
}

func TestLoadEncryptionKeyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte(testKey+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(env(map[string]string{"PLOTGRES_ENCRYPTION_KEY": "", "PLOTGRES_ENCRYPTION_KEY_FILE": path}))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.EncryptionKey.Reveal()) != 32 {
		t.Error("key was not read from the file")
	}
}

func TestLoadPreviousEncryptionKeys(t *testing.T) {
	other := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32))
	path := filepath.Join(t.TempDir(), "keys")
	if err := os.WriteFile(path, []byte(testKey+",\n"+other+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"PLOTGRES_PREVIOUS_ENCRYPTION_KEYS":      testKey + ", " + other,
		"PLOTGRES_PREVIOUS_ENCRYPTION_KEYS_FILE": path,
	} {
		cfg, err := Load(env(map[string]string{name: value}))
		if err != nil {
			t.Fatal(err)
		}
		if keys := cfg.PreviousEncryptionKeys; len(keys) != 2 || keys[0].Reveal()[0] != 7 || keys[1].Reveal()[0] != 8 {
			t.Errorf("%s gives %d keys", name, len(keys))
		}
	}
}

func TestLoadAllowedHosts(t *testing.T) {
	cfg, err := Load(env(map[string]string{"PLOTGRES_ALLOWED_HOSTS": "db.internal., 10.1.2.3/8,::ffff:192.0.2.7,2001:db8::/32,db_2"}))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.AllowedHosts, []string{"db.internal", "db_2"}) {
		t.Errorf("AllowedHosts = %v", cfg.AllowedHosts)
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("192.0.2.7/32"),
		netip.MustParsePrefix("2001:db8::/32"),
	}
	if !slices.Equal(cfg.AllowedNetworks, want) {
		t.Errorf("AllowedNetworks = %v", cfg.AllowedNetworks)
	}
}

func TestLoadRejects(t *testing.T) {
	tests := map[string]struct {
		env  map[string]string
		want string
	}{
		"missing database":          {map[string]string{"DATABASE_URL": ""}, "DATABASE_URL is required"},
		"not a URL":                 {map[string]string{"DATABASE_URL": "host=db password=hunter2"}, "must start with postgres://"},
		"malformed URL":             {map[string]string{"DATABASE_URL": "postgres://u:hunter2%zz@db/x"}, "percent-encoded"},
		"bad port in URL":           {map[string]string{"DATABASE_URL": "postgres://u:hunter2#1@db:x/y"}, "not a valid PostgreSQL URL"},
		"missing key":               {map[string]string{"PLOTGRES_ENCRYPTION_KEY": ""}, "openssl rand -base64 32"},
		"short key":                 {map[string]string{"PLOTGRES_ENCRYPTION_KEY": "aHVudGVyMg=="}, "must be 32 bytes"},
		"key not base64":            {map[string]string{"PLOTGRES_ENCRYPTION_KEY": "hunter2!"}, "must be 32 bytes"},
		"key given twice":           {map[string]string{"PLOTGRES_ENCRYPTION_KEY_FILE": "/key"}, "not both"},
		"unreadable key":            {map[string]string{"PLOTGRES_ENCRYPTION_KEY": "", "PLOTGRES_ENCRYPTION_KEY_FILE": "/does/not/exist"}, "cannot be read"},
		"key in the file variable":  {map[string]string{"PLOTGRES_ENCRYPTION_KEY": "", "PLOTGRES_ENCRYPTION_KEY_FILE": "hunter2"}, "cannot be read"},
		"address no port":           {map[string]string{"PLOTGRES_LISTEN_ADDRESS": "localhost"}, "PLOTGRES_LISTEN_ADDRESS"},
		"address port zero":         {map[string]string{"PLOTGRES_LISTEN_ADDRESS": ":0"}, "1 to 65535"},
		"bad proxy":                 {map[string]string{"PLOTGRES_TRUSTED_PROXIES": "10.0.0.0/8,proxy"}, `"proxy"`},
		"public URL no scheme":      {map[string]string{"PLOTGRES_PUBLIC_URL": "plotgres.example"}, "PLOTGRES_PUBLIC_URL"},
		"public URL bad scheme":     {map[string]string{"PLOTGRES_PUBLIC_URL": "ftp://plotgres.example"}, "PLOTGRES_PUBLIC_URL"},
		"public URL with path":      {map[string]string{"PLOTGRES_PUBLIC_URL": "https://example.com/plotgres"}, "must not have a path"},
		"public URL with password":  {map[string]string{"PLOTGRES_PUBLIC_URL": "https://u:hunter2@example.com"}, "PLOTGRES_PUBLIC_URL"},
		"public URL not ASCII":      {map[string]string{"PLOTGRES_PUBLIC_URL": "https://bücher.example"}, "xn--"},
		"proxy wider than IPv4":     {map[string]string{"PLOTGRES_TRUSTED_PROXIES": "::ffff:10.0.0.0/90"}, "PLOTGRES_TRUSTED_PROXIES"},
		"bad level":                 {map[string]string{"PLOTGRES_LOG_LEVEL": "verbose"}, "PLOTGRES_LOG_LEVEL"},
		"bad previous key":          {map[string]string{"PLOTGRES_PREVIOUS_ENCRYPTION_KEYS": testKey + ",hunter2"}, "each key in PLOTGRES_PREVIOUS_ENCRYPTION_KEYS must be 32 bytes"},
		"previous keys twice":       {map[string]string{"PLOTGRES_PREVIOUS_ENCRYPTION_KEYS": testKey, "PLOTGRES_PREVIOUS_ENCRYPTION_KEYS_FILE": "/key"}, "not both"},
		"no export rows":            {map[string]string{"PLOTGRES_EXPORT_MAX_ROWS": "0"}, "PLOTGRES_EXPORT_MAX_ROWS"},
		"huge export":               {map[string]string{"PLOTGRES_EXPORT_MAX_MEGABYTES": "9999999999"}, "PLOTGRES_EXPORT_MAX_MEGABYTES"},
		"allowlist of nothing":      {map[string]string{"PLOTGRES_ALLOWED_HOSTS": " "}, "PLOTGRES_ALLOWED_HOSTS"},
		"allowlist with a gap":      {map[string]string{"PLOTGRES_ALLOWED_HOSTS": "db.internal,"}, "PLOTGRES_ALLOWED_HOSTS"},
		"allowlist with wildcard":   {map[string]string{"PLOTGRES_ALLOWED_HOSTS": "*.internal"}, `"*.internal"`},
		"allowlist with port":       {map[string]string{"PLOTGRES_ALLOWED_HOSTS": "db:5432"}, `"db:5432"`},
		"allowlist mistyped mask":   {map[string]string{"PLOTGRES_ALLOWED_HOSTS": "10.0.0.0/33"}, `"10.0.0.0/33"`},
		"allowlist short address":   {map[string]string{"PLOTGRES_ALLOWED_HOSTS": "10.0.0"}, `"10.0.0"`},
		"allowlist wider than IPv4": {map[string]string{"PLOTGRES_ALLOWED_HOSTS": "::ffff:10.0.0.0/90"}, "PLOTGRES_ALLOWED_HOSTS"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Load(env(test.env))
			if err == nil {
				t.Fatal("no error")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("error %q does not contain %q", err, test.want)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Errorf("error reveals a secret: %q", err)
			}
		})
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	_, err := Load(func(string) string { return "" })
	if err == nil {
		t.Fatal("no error")
	}
	for _, name := range []string{"DATABASE_URL", "PLOTGRES_ENCRYPTION_KEY"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not mention %s", err, name)
		}
	}
}

func TestSecretsAreNeverPrinted(t *testing.T) {
	cfg := Config{DatabaseURL: NewSecret([]byte("hunter2")), EncryptionKey: NewSecret([]byte("hunter2"))}

	// fmt does not call methods on values in unexported fields.
	hidden := struct{ key Secret }{cfg.DatabaseURL}

	var out bytes.Buffer
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		fmt.Fprintf(&out, verb+"\n", cfg)
		fmt.Fprintf(&out, verb+"\n", cfg.DatabaseURL)
		fmt.Fprintf(&out, verb+"\n", hidden)
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	out.Write(encoded)
	slog.New(slog.NewJSONHandler(&out, nil)).Info("config", "config", cfg, "url", cfg.DatabaseURL)
	slog.New(slog.NewTextHandler(&out, nil)).Info("config", "config", cfg, "hidden", hidden, "url", cfg.DatabaseURL)

	for _, leak := range []string{"hunter2", fmt.Sprintf("%x", "hunter2"), "104 117 110", base64.StdEncoding.EncodeToString([]byte("hunter2"))} {
		if strings.Contains(out.String(), leak) {
			t.Errorf("output contains %q:\n%s", leak, out.String())
		}
	}
}

func TestLimitsOfStoredResults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil || cfg.ResultMegabytes != 10 || cfg.ResultTotalMegabytes != 1000 || cfg.ResultDays != 35 || cfg.SchedulesPerUser != 50 {
		t.Errorf("defaults: %+v, %v", cfg, err)
	}
	_, err = Load(env(map[string]string{"PLOTGRES_RESULT_MAX_MEGABYTES": "20", "PLOTGRES_RESULT_TOTAL_MEGABYTES": "10"}))
	if err == nil || !strings.Contains(err.Error(), "PLOTGRES_RESULT_TOTAL_MEGABYTES") {
		t.Errorf("one result can be larger than all together: %v", err)
	}
}

// mailEnv is a complete configuration of email.
func mailEnv(overrides map[string]string) func(string) string {
	values := map[string]string{
		"PLOTGRES_PUBLIC_URL": "https://plotgres.example.com", "PLOTGRES_SMTP_HOST": "smtp.example.com",
		"PLOTGRES_SMTP_USERNAME": "plotgres", "PLOTGRES_SMTP_PASSWORD": "hunter2", "PLOTGRES_SMTP_FROM": "Plotgres <plotgres@example.com>",
	}
	for name, value := range overrides {
		values[name] = value
	}
	return env(values)
}

func TestLoadSMTP(t *testing.T) {
	if cfg, err := Load(env(nil)); err != nil || cfg.SMTP != nil {
		t.Errorf("without settings: %v, %v", cfg.SMTP, err)
	}
	cfg, err := Load(mailEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	c := cfg.SMTP
	if c.Host != "smtp.example.com" || c.Port != 587 || c.TLS != SMTPStartTLS || c.Username != "plotgres" || string(c.Password.Reveal()) != "hunter2" ||
		c.From.Name != "Plotgres" || c.From.Address != "plotgres@example.com" || c.AllowedDomains != nil {
		t.Errorf("SMTP = %+v", c)
	}
	if text := fmt.Sprintf("%+v", cfg) + fmt.Sprintf("%+v", *c); strings.Contains(text, "hunter2") {
		t.Errorf("the password is printed: %s", text)
	}

	path := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(path, []byte(" from file \r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(mailEnv(map[string]string{
		"PLOTGRES_SMTP_PASSWORD": "", "PLOTGRES_SMTP_PASSWORD_FILE": path, "PLOTGRES_SMTP_TLS": "tls",
		"PLOTGRES_SMTP_ALLOWED_DOMAINS": "Example.com, example.org",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c := cfg.SMTP; string(c.Password.Reveal()) != " from file " || c.Port != 465 || !slices.Equal(c.AllowedDomains, []string{"example.com", "example.org"}) {
		t.Errorf("SMTP = %+v with the password %q", c, c.Password.Reveal())
	}
	cfg, err = Load(mailEnv(map[string]string{
		"PLOTGRES_SMTP_USERNAME": "", "PLOTGRES_SMTP_PASSWORD": "", "PLOTGRES_SMTP_TLS": "disable", "PLOTGRES_SMTP_HOST": "192.0.2.1", "PLOTGRES_SMTP_PORT": "1025",
	}))
	if err != nil || cfg.SMTP.Port != 1025 {
		t.Errorf("without authentication: %+v, %v", cfg.SMTP, err)
	}
}

func TestIncompleteSMTPIsRefused(t *testing.T) {
	for want, overrides := range map[string]map[string]string{
		"PLOTGRES_SMTP_HOST is required":                             {"PLOTGRES_SMTP_HOST": ""},
		"PLOTGRES_SMTP_HOST must be only a host name":                {"PLOTGRES_SMTP_HOST": "smtp://user:hunter2@example.com"},
		"PLOTGRES_SMTP_PORT must be":                                 {"PLOTGRES_SMTP_PORT": "65536"},
		"PLOTGRES_SMTP_TLS must be":                                  {"PLOTGRES_SMTP_TLS": "maybe"},
		"PLOTGRES_SMTP_TLS=disable would send the password":          {"PLOTGRES_SMTP_TLS": "disable"},
		"PLOTGRES_SMTP_USERNAME and PLOTGRES_SMTP_PASSWORD (or":      {"PLOTGRES_SMTP_USERNAME": ""},
		"PLOTGRES_SMTP_PASSWORD (or its file) belong together":       {"PLOTGRES_SMTP_PASSWORD": ""},
		"must be one line of text":                                   {"PLOTGRES_SMTP_PASSWORD": "hunter2\nhunter2"},
		"PLOTGRES_SMTP_PASSWORD or PLOTGRES_SMTP_PASSWORD_FILE":      {"PLOTGRES_SMTP_PASSWORD_FILE": "/run/hunter2"},
		"the file named by PLOTGRES_SMTP_PASSWORD_FILE cannot":       {"PLOTGRES_SMTP_PASSWORD": "", "PLOTGRES_SMTP_PASSWORD_FILE": "/run/hunter2"},
		"PLOTGRES_SMTP_FROM must be the address":                     {"PLOTGRES_SMTP_FROM": ""},
		"PLOTGRES_SMTP_FROM must be":                                 {"PLOTGRES_SMTP_FROM": "a@example.com\r\nBcc: b@example.com"},
		"PLOTGRES_SMTP_ALLOWED_DOMAINS must be":                      {"PLOTGRES_SMTP_ALLOWED_DOMAINS": "example.com,"},
		"PLOTGRES_SMTP_ALLOWED_DOMAINS must be a":                    {"PLOTGRES_SMTP_ALLOWED_DOMAINS": "@example.com"},
		"PLOTGRES_SMTP_HOST also needs PLOTGRES_PUBLIC_URL, because": {"PLOTGRES_PUBLIC_URL": ""},
	} {
		_, err := Load(mailEnv(overrides))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v gives %v, want %q", overrides, err, want)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("a secret is in the error %v", err)
		}
	}
}
