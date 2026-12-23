package saml

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const keepTimeout = 10 * time.Second

// issuers keeps what the provider at an address was called last. People are known by this
// name, so it is also needed while the provider is down.
type issuers struct{ db *pgxpool.Pool }

// recall returns nothing if the metadata was never read from this address.
func (i issuers) recall(ctx context.Context, metadataURL string) (issuer string, err error) {
	err = i.db.QueryRow(ctx, "SELECT issuer FROM plotgres.saml_provider WHERE metadata_url = $1", metadataURL).Scan(&issuer)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("find the last name of the provider: %w", err)
	}
	return issuer, nil
}

func (i issuers) keep(ctx context.Context, metadataURL, issuer string) error {
	ctx, cancel := context.WithTimeout(ctx, keepTimeout)
	defer cancel()
	_, err := i.db.Exec(ctx, `
		INSERT INTO plotgres.saml_provider (metadata_url, issuer) VALUES ($1, $2)
		ON CONFLICT (only_one) DO UPDATE SET metadata_url = excluded.metadata_url, issuer = excluded.issuer`, metadataURL, issuer)
	if err != nil {
		return fmt.Errorf("keep the name of the provider: %w", err)
	}
	return nil
}
