package plotgres

import (
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Sealos/plotgres/internal/config"
)

const testKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

// clean leaves out what the environment of the tests has.
func clean(t *testing.T) {
	t.Helper()
	for _, pair := range os.Environ() {
		if name, value, _ := strings.Cut(pair, "="); strings.HasPrefix(name, "PLOTGRES_") || name == "DATABASE_URL" {
			t.Setenv(name, value) // So that it comes back.
			_ = os.Unsetenv(name)
		}
	}
}

func read(options ...Option) (*settings, error) {
	s := &settings{given: map[string]string{}}
	for _, option := range options {
		option(s)
	}
	_, err := s.load()
	return s, err
}

func required() Option {
	return func(s *settings) {
		maps.Copy(s.given, map[string]string{"PLOTGRES_DATABASE_URL": "postgres://a@b/c", "PLOTGRES_ENCRYPTION_KEY": testKey, "PLOTGRES_PUBLIC_URL": "https://example.com/analytics"})
	}
}

func TestWhatIsMissingIsNamed(t *testing.T) {
	clean(t)
	t.Setenv("DATABASE_URL", "postgres://application:hunter2@b/c")
	_, err := New(t.Context())
	if err == nil {
		t.Fatal("it starts without settings")
	}
	for _, want := range []string{"PLOTGRES_DATABASE_URL is required", "PLOTGRES_ENCRYPTION_KEY", "PLOTGRES_PUBLIC_URL is required", "there is a DATABASE_URL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q is not in %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Error("the error has the password")
	}
}

func TestCodeComesBeforeTheEnvironment(t *testing.T) {
	clean(t)
	file := filepath.Join(t.TempDir(), "url")
	if err := os.WriteFile(file, []byte("postgres://from@file/c\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	load := func(options ...Option) (url, schema, listen string) {
		t.Helper()
		s := settings{given: map[string]string{}}
		for _, option := range options {
			option(&s)
		}
		cfg, err := s.load()
		if err != nil {
			t.Fatal(err)
		}
		return string(cfg.DatabaseURL.Reveal()), cfg.DatabaseSchema, cfg.ListenAddress
	}
	t.Setenv("PLOTGRES_ENCRYPTION_KEY", testKey)
	t.Setenv("PLOTGRES_PUBLIC_URL", "https://example.com/analytics")
	t.Setenv("PLOTGRES_DATABASE_URL_FILE", file)
	t.Setenv("PLOTGRES_LISTEN_ADDRESS", "nonsense") // It is for the program.
	if url, schema, _ := load(); url != "postgres://from@file/c" || schema != "plotgres" {
		t.Errorf("from the environment: %s, %s", url, schema)
	}
	// The file is the same setting, so it does not count beside the value.
	if url, _, _ := load(WithDatabaseURL("postgres://from@code/c")); url != "postgres://from@code/c" {
		t.Errorf("from code: %s", url)
	}
	t.Setenv("PLOTGRES_DATABASE_SCHEMA", "one")
	if _, schema, _ := load(WithSettings(map[string]string{"PLOTGRES_DATABASE_SCHEMA": "two"})); schema != "two" {
		t.Errorf("the schema is %s", schema)
	}
	if _, err := read(required(), WithSettings(map[string]string{"PLOTGRES_DATABASE_SCHEMA": ""})); err == nil {
		t.Error("an empty name of the schema is taken for the default")
	}
	t.Setenv("PLOTGRES_DATABASE_URL", "postgres://a@b/c")
	if _, err := read(); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Errorf("with a value and a file: %v", err)
	}
}

func TestSettingsThatDoNotExist(t *testing.T) {
	clean(t)
	for name, want := range map[string]string{
		"PLOTGRES_SMTP_HOTS": "there is no setting PLOTGRES_SMTP_HOTS", "PLOTGRES_DATABASE_URL": "Use WithDatabaseURL",
		"PLOTGRES_LISTEN_ADDRESS": "Your application listens", "PLOTGRES_MEMORY_LIMIT_MEGABYTES": "GOMEMLIMIT", "PGPASSWORD": "there is no setting PGPASSWORD",
	} {
		if _, err := read(required(), WithSettings(map[string]string{name: "1"})); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := read(required(), WithSettings(map[string]string{"PLOTGRES_SECRET_SHOP": "x"})); err != nil {
		t.Error(err)
	}
}

// The npm packages have a list of all settings, which a test there compares with docs/configuration.md.
func TestEverySettingIsKnown(t *testing.T) {
	clean(t)
	if _, err := os.Stat("../go.mod"); err != nil {
		t.Skip("the rest of the repository is not here")
	}
	content, err := os.ReadFile("../node/packages/core/src/settings.ts")
	if err != nil {
		t.Fatal(err)
	}
	list, _, _ := strings.Cut(string(content), "] as const")
	names := regexp.MustCompile(`"(PLOTGRES_\w+)"`).FindAllStringSubmatch(list, -1)
	if len(names) < 90 {
		t.Fatalf("there are only %d", len(names))
	}
	for _, name := range names {
		asked := name[1] == databaseFile
		_, _ = config.Load(func(one string) string { // The value is wrong for most, which does not matter here.
			if one == name[1] {
				asked = true
				return "x"
			}
			return ""
		})
		if !asked {
			t.Errorf("WithSettings would refuse %s", name[1])
		}
	}
}

func TestOptionsAreTheSettingsOfTheEnvironment(t *testing.T) {
	clean(t)
	s := settings{given: map[string]string{}}
	for _, option := range []Option{required(), WithDueWork(DueByRoute), WithCronSecret("0123456789abcdef"), WithCronSeconds(20), WithLogger(slog.New(slog.DiscardHandler))} {
		option(&s)
	}
	cfg, err := s.load()
	if err != nil || cfg.DueWork.Mode != "route" || cfg.DueWork.Time.Seconds() != 20 || cfg.PublicAddress.Path() != "/analytics" || s.logger == nil {
		t.Errorf("%+v, %v", cfg.DueWork, err)
	}
	// Files with connections name variables. Those of the application are not for them.
	t.Setenv("PLOTGRES_SECRET_A", "a")
	t.Setenv("PASSWORD", "of the application")
	if cfg.Getenv("PLOTGRES_SECRET_A") != "a" || cfg.Getenv("PASSWORD") != "" {
		t.Error("another environment")
	}
}
