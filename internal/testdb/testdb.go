//go:build integration

// Package testdb gives each integration test its own PostgreSQL database.
package testdb

import (
	"context"
	"crypto/rand"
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
	databaseURL := serverURL(t)
	// These parameters would take precedence over the path.
	query := databaseURL.Query()
	query.Del("dbname")
	query.Del("database")
	databaseURL.RawQuery = encode(query)
	databaseURL.Path = "/plotgres_test_" + strings.ToLower(rand.Text())
	execOnServer(t, "CREATE DATABASE "+databaseURL.Path[1:])
	t.Cleanup(func() { Drop(t, databaseURL.String()) })
	return databaseURL.String()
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
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	execOnServer(t, "DROP DATABASE IF EXISTS "+parsed.Path[1:]+" WITH (FORCE)")
}

func serverURL(t *testing.T) *url.URL {
	t.Helper()
	value := os.Getenv("PLOTGRES_TEST_DATABASE_URL")
	if value == "" {
		t.Fatal("PLOTGRES_TEST_DATABASE_URL is not set; run the tests with: make test-integration")
	}
	parsed, err := url.Parse(value)
	if err != nil {
		t.Fatal("PLOTGRES_TEST_DATABASE_URL is not a valid URL")
	}
	return parsed
}

func execOnServer(t *testing.T, sql string) {
	t.Helper()
	// t.Context is already cancelled during cleanup.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, serverURL(t).String())
	if err != nil {
		t.Fatalf("connect to the test server: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}
