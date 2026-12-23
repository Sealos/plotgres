//go:build integration

package schema_test

import (
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/testdb"
)

// However pgx sends a statement, it reaches the schema with the other name, and values that
// look like SQL stay as they are.
func TestEveryWayToSendSQL(t *testing.T) {
	t.Parallel()
	const name = `My "BI" isn't`
	const value = `plotgres.notes, "plotgres".x, SCHEMA plotgres; to_regclass('plotgres.notes') -- /* '`
	databaseURL := testdb.New(t)
	for _, mode := range []string{"cache_statement", "cache_describe", "describe_exec", "exec", "simple_protocol"} {
		t.Run(mode, func(t *testing.T) {
			conn := testdb.Connect(t, testdb.WithParameters(t, databaseURL, url.Values{"default_query_exec_mode": {mode}}), name)
			ctx := t.Context()
			tx, err := conn.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			for _, sql := range []string{"CREATE SCHEMA plotgres", "CREATE TABLE plotgres.notes (note text)"} {
				if _, err := tx.Exec(ctx, sql); err != nil {
					t.Fatalf("%s: %v", sql, err)
				}
			}
			const insert = "INSERT INTO plotgres.notes VALUES ($1)"
			if _, err := tx.Exec(ctx, insert, value); err != nil {
				t.Fatal(err)
			}
			batch := &pgx.Batch{}
			batch.Queue(insert, value)
			batch.Queue(insert, value)
			if err := tx.SendBatch(ctx, batch).Close(); err != nil {
				t.Fatalf("batch: %v", err)
			}
			if _, err := tx.CopyFrom(ctx, pgx.Identifier{"plotgres", "notes"}, []string{"note"}, pgx.CopyFromRows([][]any{{value}})); err != nil {
				t.Fatalf("copy: %v", err)
			}
			if _, err := tx.Prepare(ctx, "insert", insert); err != nil {
				t.Fatalf("prepare: %v", err)
			}
			if _, err := tx.Exec(ctx, "insert", value); err != nil {
				t.Fatalf("prepared: %v", err)
			}
			// Twice, so that the second one comes from the cache.
			for range 2 {
				var count int
				var schema string
				err := tx.QueryRow(ctx, `SELECT count(*), min(n.nspname::text) FROM plotgres.notes
					JOIN pg_class c ON c.oid = to_regclass('plotgres.notes') JOIN pg_namespace n ON n.oid = c.relnamespace
					WHERE note = $1`, value).Scan(&count, &schema)
				if err != nil || count != 5 || schema != name {
					t.Errorf("%d notes in %q, %v", count, schema, err)
				}
			}
		})
	}
}
