//go:build integration

package testdb

import (
	"context"
	"crypto/rand"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Foreign is a database that the one of New can read with postgres_fdw.
type Foreign struct {
	// URL is for a superuser, from where the tests run.
	URL  string
	Name string
	// Host and Port are what the server of New uses.
	Host string
	Port int
}

// NewForeign is like New, but on the server of PLOTGRES_TEST_FOREIGN_DATABASE_URL, which CI
// gives another version. The server of New reaches it at PLOTGRES_TEST_FOREIGN_ADDRESS, or
// at the host and port of the URL. Without the first variable it is the same server, which
// then connects to itself.
func NewForeign(t *testing.T) Foreign {
	t.Helper()
	other := os.Getenv("PLOTGRES_TEST_FOREIGN_DATABASE_URL")
	if other == "" {
		databaseURL := New(t)
		conn, err := pgx.Connect(t.Context(), databaseURL)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close(context.Background()) }()
		f := Foreign{URL: databaseURL, Name: name(t, databaseURL)}
		// Not localhost, where the images of PostgreSQL ask for no password.
		if err := conn.QueryRow(t.Context(), "SELECT host(inet_server_addr()), inet_server_port()").Scan(&f.Host, &f.Port); err != nil {
			t.Fatal(err)
		}
		return f
	}
	parsed, err := url.Parse(other)
	if err != nil {
		t.Fatal("PLOTGRES_TEST_FOREIGN_DATABASE_URL is not a valid URL")
	}
	address := os.Getenv("PLOTGRES_TEST_FOREIGN_ADDRESS")
	if address == "" {
		address = parsed.Host
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatalf("the address of the other server: %v", err)
	}
	f := Foreign{Name: "plotgres_test_" + strings.ToLower(rand.Text()), Host: host}
	if f.Port, err = strconv.Atoi(port); err != nil {
		t.Fatalf("the address of the other server: %v", err)
	}
	server, err := pgx.Connect(t.Context(), other)
	if err != nil {
		t.Fatalf("connect to the other test server: %v", err)
	}
	t.Cleanup(func() {
		defer func() { _ = server.Close(context.Background()) }()
		if _, err := server.Exec(context.Background(), "DROP DATABASE IF EXISTS "+f.Name+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	if _, err := server.Exec(t.Context(), "CREATE DATABASE "+f.Name); err != nil {
		t.Fatal(err)
	}
	parsed.Path = "/" + f.Name
	f.URL = parsed.String()
	return f
}
