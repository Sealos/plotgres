package guard

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// unguarded says how many goroutines of a file have no guard. They only wait for something, close a channel or cancel a
// context, and call nothing that could panic. Those that only a program of its own runs can panic.
var unguarded = map[string]int{
	"internal/app/app.go":           1, // Only Serve.
	"internal/app/duework.go":       1,
	"internal/app/embedded.go":      6,
	"internal/app/modules.go":       1,
	"internal/auth/mail.go":         1,
	"internal/catalog/cache.go":     1, // See safely there.
	"internal/delivery/delivery.go": 1,
	"internal/email/smtp.go":        1,
	"internal/jobs/jobs.go":         3,
	"internal/pgdial/tunnel.go":     7,
	"internal/query/manager.go":     1,
	"internal/runs/answers.go":      1,
	"internal/runs/runs.go":         2,
	"internal/runs/stored.go":       1,
	"internal/server/server.go":     1, // Only Serve.
	"internal/server/visit.go":      3, // They recover by themselves.
}

var (
	begins  = regexp.MustCompile(`\bgo (func\(|[\w.]+\()|\.Go\(|\bAfterFunc\(|\.AfterFunc\(`)
	guarded = regexp.MustCompile(`(?i)(guard(\.Of\(\w+\))?|\bg)\.Wrap\(`)
)

// In an application with Plotgres inside, a goroutine without a guard can end all of it.
func TestEveryGoroutineHasAGuard(t *testing.T) {
	t.Parallel()
	found := map[string]int{}
	err := filepath.WalkDir("../../internal", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := filepath.ToSlash(strings.TrimPrefix(path, "../../"))
		if entry.IsDir() {
			// These are not in an application with Go, or only in tests.
			if base := entry.Name(); strings.HasPrefix(base, "test") || slices.Contains([]string{"demo", "jshost", "nodehost", "nodepipe", "guard"}, base) {
				return fs.SkipDir
			}
			return nil
		}
		if filepath.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go") || strings.HasSuffix(name, "_js.go") {
			return nil
		}
		content, err := os.ReadFile(path)
		for line := range strings.Lines(string(content)) {
			if code, _, _ := strings.Cut(line, "//"); begins.MatchString(code) && !guarded.MatchString(code) {
				found[name]++
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		if found[name] != unguarded[name] {
			t.Errorf("%s has %d goroutines without a guard, not %d: use guard.Of(ctx).Wrap for a new one", name, found[name], unguarded[name])
		}
	}
	for name := range unguarded {
		if found[name] == 0 {
			t.Errorf("%s has none any more", name)
		}
	}
}
