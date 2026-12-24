//go:build integration

package testdb

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

// NeedPostGIS skips a test if the server of New has no PostGIS. With PLOTGRES_TEST_NEEDS_POSTGIS it fails instead, so that
// CI cannot leave these tests out without a word.
func NeedPostGIS(t *testing.T) {
	t.Helper()
	server, err := pgx.Connect(t.Context(), serverURL(t).String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Close(context.Background()) }()
	var found bool
	if err := server.QueryRow(t.Context(), "SELECT EXISTS (SELECT FROM pg_available_extensions WHERE name = 'postgis')").Scan(&found); err != nil {
		t.Fatal(err)
	}
	switch {
	case found:
	case os.Getenv("PLOTGRES_TEST_NEEDS_POSTGIS") != "":
		t.Fatal("this PostgreSQL has no PostGIS, and PLOTGRES_TEST_NEEDS_POSTGIS asks for it")
	default:
		t.Skip("this PostgreSQL has no PostGIS")
	}
}
