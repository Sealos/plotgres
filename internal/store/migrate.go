package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"regexp"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var embeddedMigrations = mustSub(migrationFiles, "migrations")

var migrationName = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)\.sql$`)

// migrationLock is the advisory lock key shared by every Plotgres instance. It
// must never change, or two versions could migrate at the same time.
const migrationLock int64 = 0x706c6f7467726573 // "plotgres"

// migrationTimeouts replace the defaults of the server, database and role, which
// are meant for ordinary queries. Migrations and the wait for another instance
// take as long as they need, but an instance that hangs or loses its network
// while holding the lock must not block the others for long.
const migrationTimeouts = `
	SELECT set_config(name, value, true)
	FROM (VALUES
		('statement_timeout', '0'),
		('lock_timeout', '0'),
		('idle_in_transaction_session_timeout', '60s'),
		('transaction_timeout', '0') -- PostgreSQL 17 and later.
	) AS timeouts (name, value)
	WHERE name IN (SELECT name FROM pg_settings)`

// migrationLockTimeout applies once this instance is the one migrating. A table
// lock it cannot get would otherwise queue every other query on that table
// behind it, so failing and starting again is better.
const migrationLockTimeout = "SET LOCAL lock_timeout = '60s'"

type migration struct {
	version  int
	name     string
	sql      string
	checksum [sha256.Size]byte
}

func mustSub(files fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(files, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

// loadMigrations returns the migrations in order. Versions must start at 1 and
// have no gaps, which catches two branches adding the same number.
func loadMigrations(files fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	migrations := make([]migration, 0, len(entries))
	for i, entry := range entries {
		match := migrationName.FindStringSubmatch(entry.Name())
		if match == nil {
			return nil, fmt.Errorf("migration %q must be named like 0001_create_users.sql", entry.Name())
		}
		version, err := strconv.Atoi(match[1])
		if err != nil || version != i+1 {
			return nil, fmt.Errorf("migration %q should have number %04d", entry.Name(), i+1)
		}
		content, err := fs.ReadFile(files, entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read migration: %w", err)
		}
		migrations = append(migrations, migration{version, match[2], string(content), sha256.Sum256(content)})
	}
	return migrations, nil
}

// migrationTx overrides the database's defaults. Under a stricter isolation
// level, an instance that waited for the lock would not see what the other did.
var migrationTx = pgx.TxOptions{IsoLevel: pgx.ReadCommitted, AccessMode: pgx.ReadWrite}

// migrate applies pending migrations, one transaction each.
func migrate(ctx context.Context, pool *pgxpool.Pool, migrations []migration, logger *slog.Logger) error {
	for {
		var applied *migration
		err := pgx.BeginTxFunc(ctx, pool, migrationTx, func(tx pgx.Tx) (err error) {
			applied, err = applyNext(ctx, tx, migrations)
			return err
		})
		if err != nil {
			return fmt.Errorf("migrate the metadata database: %w", err)
		}
		if applied == nil {
			return nil
		}
		logger.InfoContext(ctx, "migration applied", "version", applied.version, "name", applied.name)
	}
}

// applyNext applies the first pending migration, or returns nil if there is
// none. The lock belongs to the transaction rather than the session, so it also
// works through a connection pooler and cannot be left behind.
func applyNext(ctx context.Context, tx pgx.Tx, migrations []migration) (*migration, error) {
	if _, err := tx.Exec(ctx, migrationTimeouts); err != nil {
		return nil, fmt.Errorf("set the migration timeouts: %w", err)
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", migrationLock); err != nil {
		return nil, fmt.Errorf("wait for the migration lock: %w", err)
	}
	if _, err := tx.Exec(ctx, migrationLockTimeout); err != nil {
		return nil, fmt.Errorf("set the migration timeouts: %w", err)
	}
	count, err := verifyApplied(ctx, tx, migrations)
	if err != nil || count == len(migrations) {
		return nil, err
	}

	next := &migrations[count]
	// Without arguments pgx would still prepare the statement, which allows only
	// one command. The simple protocol accepts a whole file.
	if _, err := tx.Conn().PgConn().Exec(ctx, next.sql).ReadAll(); err != nil {
		return nil, fmt.Errorf("apply %04d_%s: %w", next.version, next.name, err)
	}
	_, err = tx.Exec(ctx,
		"INSERT INTO plotgres.schema_migrations (version, name, checksum) VALUES ($1, $2, $3)",
		next.version, next.name, next.checksum[:])
	if err != nil {
		return nil, fmt.Errorf("record %04d_%s: %w", next.version, next.name, err)
	}
	return next, nil
}

// verifyApplied checks that the database's history is a prefix of the known
// migrations and returns its length.
func verifyApplied(ctx context.Context, tx pgx.Tx, migrations []migration) (int, error) {
	var exists bool
	if err := tx.QueryRow(ctx, "SELECT to_regclass('plotgres.schema_migrations') IS NOT NULL").Scan(&exists); err != nil {
		return 0, fmt.Errorf("look for the migration history: %w", err)
	}
	if !exists {
		return 0, nil
	}

	rows, err := tx.Query(ctx, "SELECT version, name, checksum FROM plotgres.schema_migrations ORDER BY version")
	if err != nil {
		return 0, fmt.Errorf("read the migration history: %w", err)
	}
	defer rows.Close()

	count := 0
	for rows.Next() {
		var (
			version  int
			name     string
			checksum []byte
		)
		if err := rows.Scan(&version, &name, &checksum); err != nil {
			return 0, fmt.Errorf("read the migration history: %w", err)
		}
		if count == len(migrations) {
			return 0, fmt.Errorf("the database has migration %04d_%s, which this version of Plotgres does not know; run a newer version or restore a backup", version, name)
		}
		known := migrations[count]
		if version != known.version || !bytes.Equal(checksum, known.checksum[:]) {
			return 0, fmt.Errorf("migration %04d_%s differs from the one already applied; applied migrations must not be edited", known.version, known.name)
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("read the migration history: %w", err)
	}
	return count, nil
}
