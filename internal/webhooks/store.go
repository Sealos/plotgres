package webhooks

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/secret"
)

// stored is an address that an administrator entered.
type stored struct {
	id, channel, name string
	address, signing  secret.Encrypted
}

func (w *stored) destination() delivery.Destination {
	return delivery.Destination{Channel: w.channel, Recipient: w.name}
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

const columns = "SELECT id::text, channel, name, address_ciphertext, address_key_id, secret_ciphertext, coalesce(secret_key_id, '') FROM plotgres.webhooks WHERE "

// one returns nil if there is none.
func one(ctx context.Context, db querier, where string, args ...any) (*stored, error) {
	w := &stored{}
	err := db.QueryRow(ctx, columns+where, args...).
		Scan(&w.id, &w.channel, &w.name, &w.address.Ciphertext, &w.address.KeyID, &w.signing.Ciphertext, &w.signing.KeyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find a webhook: %w", err)
	}
	return w, nil
}

// find returns an address without its secrets, or nil. Names are exact: they are chosen
// from a list. Those of the server win over what was entered in the app.
func (s *Service) find(ctx context.Context, channel, name string) (*entry, error) {
	all, err := s.list(ctx, channel)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].Name == name {
			return &all[i], nil
		}
	}
	return nil, nil
}

// withSecrets returns an address for sending, or nil.
func (s *Service) withSecrets(ctx context.Context, channel, name string) (*config.Webhook, error) {
	if s.isFixed(channel) {
		for i, w := range s.fixed[channel] {
			if w.Name == name {
				return &s.fixed[channel][i], nil
			}
		}
		return nil, nil
	}
	found, err := one(ctx, s.db, "channel = $1 AND name = $2", channel, name)
	if found == nil || err != nil {
		return nil, err
	}
	return s.decrypt(found)
}

func (s *Service) decrypt(w *stored) (*config.Webhook, error) {
	address, err := s.keys.Decrypt(w.address, binding(w.channel, w.id, "address"))
	if err != nil {
		return nil, errUnreadable
	}
	open := &config.Webhook{Name: w.name, Address: address}
	if w.signing.Ciphertext != nil {
		if open.SigningSecret, err = s.keys.Decrypt(w.signing, binding(w.channel, w.id, "signing secret")); err != nil {
			return nil, errUnreadable
		}
	}
	return open, nil
}

// binding ties a secret to its place, so that whoever can write to the database cannot give
// it to another webhook.
func binding(channel, id, what string) secret.Binding {
	return secret.Binding{ConnectionID: "webhook " + id, Host: channel, Port: 443, Username: what}
}

// entry is an address as administrators see it. ID is nil if the server sets it.
type entry struct {
	ID   *string `json:"id"`
	Name string  `json:"name"`
}

func (s *Service) list(ctx context.Context, channel string) ([]entry, error) {
	all := []entry{}
	if s.isFixed(channel) {
		for _, w := range s.fixed[channel] {
			all = append(all, entry{Name: w.Name})
		}
		return all, nil
	}
	rows, _ := s.db.Query(ctx, "SELECT id::text, name FROM plotgres.webhooks WHERE channel = $1 ORDER BY lower(name)", channel)
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (e entry, err error) {
		err = row.Scan(&e.ID, &e.Name)
		return e, err
	})
	if err != nil {
		return nil, fmt.Errorf("list the webhooks: %w", err)
	}
	return append(all, found...), nil
}

// store writes an address and, for a webhook, what signs its messages.
func (s *Service) store(ctx context.Context, tx pgx.Tx, id, channel string, w config.Webhook) error {
	address := s.keys.Encrypt(w.Address, binding(channel, id, "address"))
	var signing secret.Encrypted
	var signingKeyID *string
	if w.SigningSecret.Reveal() != nil {
		signing = s.keys.Encrypt(w.SigningSecret, binding(channel, id, "signing secret"))
		signingKeyID = &signing.KeyID
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO plotgres.webhooks (id, channel, name, address_ciphertext, address_key_id, secret_ciphertext, secret_key_id) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (id) DO UPDATE SET address_ciphertext = excluded.address_ciphertext, address_key_id = excluded.address_key_id,
			secret_ciphertext = excluded.secret_ciphertext, secret_key_id = excluded.secret_key_id, updated_at = now()`,
		id, channel, w.Name, address.Ciphertext, address.KeyID, signing.Ciphertext, signingKeyID)
	if err != nil {
		return fmt.Errorf("store a webhook: %w", err)
	}
	return nil
}

// checkAddress returns an APIError without the address.
func checkAddress(channel, address string) (config.Secret, error) {
	address = strings.TrimSpace(address)
	if channel == delivery.Teams {
		if problem := config.CheckTeamsAddress(address); problem != "" {
			return config.Secret{}, invalidAddress("The address " + problem + ".")
		}
	} else if !config.ValidWebhookAddress(address) {
		return config.Secret{}, invalidAddress("The address must start with https:// and have no user, password or #. Write an international host in its xn-- form.")
	}
	return config.NewSecret([]byte(address)), nil
}
