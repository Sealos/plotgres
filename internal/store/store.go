// Package store owns the metadata database: its connection pool and its schema.
package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	connectTimeout = 5 * time.Second
	minimumVersion = 140000
)

// Store gives access to the metadata database.
type Store struct {
	pool *pgxpool.Pool
}

// Open connects to the metadata database and applies pending migrations.
func Open(ctx context.Context, databaseURL string, logger *slog.Logger) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		// The parser's own message can quote the URL.
		return nil, errors.New("the metadata database URL is not valid")
	}
	if cfg.ConnConfig.ConnectTimeout == 0 {
		cfg.ConnConfig.ConnectTimeout = connectTimeout
	}
	if cfg.ConnConfig.RuntimeParams["application_name"] == "" {
		cfg.ConnConfig.RuntimeParams["application_name"] = "plotgres"
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open the metadata database: %w", err)
	}
	if err := prepare(ctx, pool, logger); err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{pool: pool}, nil
}

func prepare(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) error {
	var version int
	if err := pool.QueryRow(ctx, "SELECT current_setting('server_version_num')::integer").Scan(&version); err != nil {
		return fmt.Errorf("connect to the metadata database: %w", err)
	}
	if version < minimumVersion {
		return fmt.Errorf("the metadata database runs PostgreSQL %d, but 14 or later is required", version/10000)
	}

	migrations, err := loadMigrations(embeddedMigrations)
	if err != nil {
		return err
	}
	return migrate(ctx, pool, migrations, logger)
}

// Pool gives the packages that own tables access to them.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// Ping reports whether the metadata database answers.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// Close waits for queries in progress and closes every connection.
func (s *Store) Close() { s.pool.Close() }
