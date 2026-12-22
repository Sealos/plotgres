//go:build integration

package testdb

import (
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestNewIgnoresTheDatabaseInTheServerURL(t *testing.T) {
	server := serverURL(t).String()
	for _, name := range []string{"dbname", "database"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("PLOTGRES_TEST_DATABASE_URL", WithParameters(t, server, url.Values{name: {"postgres"}}))
			databaseURL := New(t)
			conn, err := pgx.Connect(t.Context(), databaseURL)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close(t.Context()) }()
			parsed, err := url.Parse(databaseURL)
			if err != nil {
				t.Fatal(err)
			}
			var got string
			if err := conn.QueryRow(t.Context(), "SELECT current_database()").Scan(&got); err != nil {
				t.Fatal(err)
			}
			if want := parsed.Path[1:]; got != want {
				t.Errorf("connected to %q, want %q", got, want)
			}
		})
	}
}

func TestWithParameters(t *testing.T) {
	const want = "postgres://db/x?a=read%20committed"
	if got := WithParameters(t, "postgres://db/x", url.Values{"a": {"read committed"}}); got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
}
