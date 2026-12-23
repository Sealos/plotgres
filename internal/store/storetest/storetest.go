//go:build integration

// Package storetest gives each integration test its own metadata database. It applies
// the migrations once for each package under test, and copies the result.
package storetest

import (
	"fmt"
	"log/slog"
	"os"
	"sync"
	"testing"

	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/testdb"
)

var template struct {
	hasMain  bool
	once     sync.Once
	url      string
	migrated bool
}

// Main runs the tests of a package that calls New, and then removes the database that
// the others were copied from: func TestMain(m *testing.M) { storetest.Main(m) }
func Main(m *testing.M) {
	template.hasMain = true
	code := m.Run()
	if template.url != "" {
		if err := testdb.Remove(template.url); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = max(code, 1)
		}
	}
	os.Exit(code)
}

// New creates a database that has every migration, drops it when the test ends and
// returns its URL. For a database without migrations there is testdb.New.
func New(t *testing.T) string {
	t.Helper()
	if !template.hasMain {
		t.Fatal("the package needs a TestMain that calls storetest.Main")
	}
	template.once.Do(func() { prepare(t) })
	if !template.migrated {
		t.Fatal("the first test could not apply the migrations")
	}
	return testdb.Copy(t, template.url)
}

func prepare(t *testing.T) {
	t.Helper()
	template.url = testdb.Create(t)
	metadata, err := store.Open(t.Context(), template.url, testdb.Schema())
	if err != nil {
		t.Fatal(err)
	}
	// PostgreSQL copies only databases that nobody uses.
	defer metadata.Close()
	if err := metadata.Migrate(t.Context(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	template.migrated = true
}
