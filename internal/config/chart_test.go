package config

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestChartHasEverySetting fails when the server reads a variable that the Helm
// chart cannot set or that its guide does not explain.
func TestChartHasEverySetting(t *testing.T) {
	names := settingNames(t)
	if !slices.Contains(names, "DATABASE_URL") || !slices.Contains(names, "PLOTGRES_ENCRYPTION_KEY_FILE") {
		t.Fatalf("the settings were not found, only %q", names)
	}
	for path, format := range map[string]string{
		"../../charts/plotgres/templates/_env.tpl": "- name: %s\n",
		"../../charts/plotgres/values.yaml":        "%s",
		"../../docs/kubernetes.md":                 "`%s`",
	} {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			// A longer name, such as the one of the file, must not count.
			pattern := strings.ReplaceAll(regexp.QuoteMeta(format), "%s", `\b`+name+`\b`)
			if !regexp.MustCompile(pattern).Match(content) {
				t.Errorf("%s has no %s", path, name)
			}
		}
	}
	// This list makes the chart refuse a setting in extraEnv.
	template, err := os.ReadFile("../../charts/plotgres/templates/_env.tpl")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if !strings.Contains(string(template), "\n"+name+": ") {
			t.Errorf("plotgres.settingNames in _env.tpl has no %s", name)
		}
	}
}

// settingNames returns the variables that Load asks for, which includes names put
// together at run time, and those written out anywhere in the server, which
// includes the ones that are only read in some cases.
func settingNames(t *testing.T) []string {
	t.Helper()
	names := map[string]bool{}
	// These are for the commands that talk to a server, and the last one begins the names that files choose.
	notOfTheServer := []string{"PLOTGRES_URL", "PLOTGRES_TOKEN", "PLOTGRES_TOKEN_FILE", "PLOTGRES_SECRET_"}
	for _, getenv := range []func(string) string{env(nil), func(string) string { return "" }} {
		_, _ = Load(func(name string) string {
			names[name] = true
			return getenv(name)
		})
	}

	literal := regexp.MustCompile(`"(DATABASE_URL|PLOTGRES_[A-Z0-9_]+)"`)
	for _, root := range []string{"../../cmd", "../../internal"} {
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			// Their variables are only for the tests.
			if entry.IsDir() && (entry.Name() == "testdb" || entry.Name() == "addresstest") {
				return filepath.SkipDir
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			content, err := os.ReadFile(path)
			for _, match := range literal.FindAllSubmatch(content, -1) {
				names[string(match[1])] = true
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range notOfTheServer {
		delete(names, name)
	}
	return slices.Sorted(maps.Keys(names))
}
