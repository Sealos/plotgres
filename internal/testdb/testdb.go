//go:build integration

// Package testdb gives each integration test its own PostgreSQL database.
package testdb

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/store/schema"
)

// New creates an empty database, drops it when the test ends and returns its
// URL. The server comes from PLOTGRES_TEST_DATABASE_URL, whose role must be
// allowed to create databases.
func New(t *testing.T) string {
	t.Helper()
	return dropped(t, Create(t))
}

// Copy is like New, but the database begins as a copy of another one, to which
// nobody may be connected.
func Copy(t *testing.T, databaseURL string) string {
	t.Helper()
	return dropped(t, create(t, " TEMPLATE "+name(t, databaseURL)))
}

func dropped(t *testing.T, databaseURL string) string {
	t.Helper()
	t.Cleanup(func() { Drop(t, databaseURL) })
	return databaseURL
}

// Create is like New, but the database stays until Remove.
func Create(t *testing.T) string {
	t.Helper()
	return create(t, "")
}

func create(t *testing.T, options string) string {
	t.Helper()
	databaseURL := serverURL(t)
	// These parameters would take precedence over the path.
	query := databaseURL.Query()
	query.Del("dbname")
	query.Del("database")
	databaseURL.RawQuery = encode(query)
	databaseURL.Path = "/plotgres_test_" + strings.ToLower(rand.Text())
	if err := execOnServer("CREATE DATABASE " + databaseURL.Path[1:] + options); err != nil {
		t.Fatal(err)
	}
	return databaseURL.String()
}

func name(t *testing.T, databaseURL string) string {
	t.Helper()
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Path[1:]
}

// Schema is the name of the metadata schema in tests that work with any. It comes from
// PLOTGRES_TEST_DATABASE_SCHEMA, so that the same tests can run with another name.
func Schema() string {
	if name := os.Getenv("PLOTGRES_TEST_DATABASE_SCHEMA"); name != "" {
		return name
	}
	return schema.Default
}

// Connect connects to a metadata database. As in Plotgres, SQL calls the schema plotgres,
// whatever its name. The connection is closed when the test ends.
func Connect(t *testing.T, databaseURL, schemaName string) *pgx.Conn {
	t.Helper()
	config, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	schema.Use(config, schemaName)
	conn, err := pgx.ConnectConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

// WithParameters sets connection parameters in the query of a database URL.
func WithParameters(t *testing.T, databaseURL string, parameters url.Values) string {
	t.Helper()
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	maps.Copy(query, parameters)
	parsed.RawQuery = encode(query)
	return parsed.String()
}

// encode exists because PostgreSQL URLs, unlike web forms, do not read + as a
// space.
func encode(query url.Values) string { return strings.ReplaceAll(query.Encode(), "+", "%20") }

// Drop removes a database made by New, closing its connections. Dropping it
// again does nothing.
func Drop(t *testing.T, databaseURL string) {
	t.Helper()
	if err := Remove(databaseURL); err != nil {
		t.Fatal(err)
	}
}

// Remove is Drop for where there is no test.
func Remove(databaseURL string) error {
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		return err
	}
	return execOnServer("DROP DATABASE IF EXISTS " + parsed.Path[1:] + " WITH (FORCE)")
}

func serverURL(t *testing.T) *url.URL {
	t.Helper()
	parsed, err := parseServerURL()
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func parseServerURL() (*url.URL, error) {
	value := os.Getenv("PLOTGRES_TEST_DATABASE_URL")
	if value == "" {
		return nil, errors.New("PLOTGRES_TEST_DATABASE_URL is not set; run the tests with: make test-integration")
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return nil, errors.New("PLOTGRES_TEST_DATABASE_URL is not a valid URL")
	}
	return parsed, nil
}

func execOnServer(sql string) error {
	server, err := parseServerURL()
	if err != nil {
		return err
	}
	// The context of a test is already cancelled during its cleanup.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, server.String())
	if err != nil {
		return fmt.Errorf("connect to the test server: %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, sql); err != nil {
		return fmt.Errorf("%s: %w", sql, err)
	}
	return nil
}
