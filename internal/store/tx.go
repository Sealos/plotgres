package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const maxAttempts = 3

// InTx runs f in a transaction. It overrides the database's default isolation:
// code that locks rows relies on each statement seeing what was committed while
// the previous one waited, and a stricter level would fail instead.
//
// f runs again if PostgreSQL ended its transaction to resolve a deadlock, so it
// must not have effects elsewhere that cannot be repeated.
func InTx(ctx context.Context, pool *pgxpool.Pool, f func(pgx.Tx) error) error {
	for attempt := 1; ; attempt++ {
		err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted, AccessMode: pgx.ReadWrite}, f)
		deadlock := new(pgconn.PgError)
		if attempt == maxAttempts || !errors.As(err, &deadlock) || deadlock.Code != "40P01" { // deadlock_detected
			return err
		}
	}
}

// InSnapshot runs f in a transaction where every statement sees the same state
// of the database. It is for reading something that is spread over tables.
func InSnapshot(ctx context.Context, pool *pgxpool.Pool, f func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, f)
}
