package sharing

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// maxKeys is enough for several sites, and for replacing each key without a break.
	maxKeys = 20
	// keyPrefix lets programs find a secret that somebody published by mistake.
	keyPrefix = "plotgres_embed_"
)

// embedKey is a key as administrators see it. Nobody sees its secret again.
type embedKey struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedBy *named    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	// LastUsedAt is exact to a minute.
	LastUsedAt *time.Time `json:"last_used_at"`
	// Readable is false if it was encrypted with a key that this server does not have. Then it signs nothing.
	Readable bool `json:"readable"`
}

// listedEmbed is an embed in the list of all.
type listedEmbed struct {
	ID        string    `json:"id"`
	Dashboard named     `json:"dashboard"`
	SavedBy   named     `json:"saved_by"`
	SavedAt   time.Time `json:"saved_at"`
	Works     bool      `json:"works"`
}

// embedding is what administrators decide and see about embeds.
type embedding struct {
	Enabled       bool          `json:"enabled"`
	EnabledSource source        `json:"enabled_source"`
	EmbedOrigins  []string      `json:"embed_origins"`
	Keys          []embedKey    `json:"keys"`
	Embeds        []listedEmbed `json:"embeds"`
	access.Needs                // for a new key
}

// embeddingOn reports whether other sites can show dashboards with signed tokens.
func (s *Service) embeddingOn(ctx context.Context, db access.DB) (enabled bool, err error) {
	if s.fixed.SignedEmbedding != nil {
		return *s.fixed.SignedEmbedding, nil
	}
	return chosenEmbedding(ctx, db)
}

// chosenEmbedding is what an administrator chose, whatever the environment says.
func chosenEmbedding(ctx context.Context, db access.DB) (enabled bool, err error) {
	rows, _ := db.Query(ctx, "SELECT embedding_enabled FROM plotgres.instance_settings")
	if _, err := pgx.ForEachRow(rows, []any{&enabled}, func() error { return nil }); err != nil {
		return false, fmt.Errorf("find the settings for embedding: %w", err)
	}
	return enabled, nil
}

// keyBinding ties a secret to its row, so that nobody can put it into another one.
func keyBinding(id string) secret.Binding { return secret.Binding{ConnectionID: "embed key " + id} }

// findKey returns the secret of a key while embedding is on, or pgx.ErrNoRows, or an embedMistake if nobody can read it.
func (s *Service) findKey(ctx context.Context, id string, alwaysOn bool) ([]byte, error) {
	var stored secret.Encrypted
	err := s.db.QueryRow(ctx, `
		SELECT key_id, ciphertext FROM plotgres.embed_keys
		WHERE id = $1 AND ($2 OR (SELECT embedding_enabled FROM plotgres.instance_settings))`, id, alwaysOn).Scan(&stored.KeyID, &stored.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("find an embed key: %w", err)
	}
	opened, err := s.keys.Decrypt(stored, keyBinding(id))
	if err != nil {
		return nil, embedMistake("the key cannot be read, because this server does not have the encryption key for it")
	}
	return opened.Reveal(), nil
}

func (s *Service) readEmbedding(ctx context.Context, tx pgx.Tx) (now embedding, err error) {
	if now.Needs, err = s.proof.Needs(ctx, tx, server.CurrentUser(ctx).ID); err != nil {
		return now, err
	}
	now.EnabledSource = sourceOf(s.fixed.SignedEmbedding != nil)
	if now.Enabled, err = s.embeddingOn(ctx, tx); err != nil {
		return now, err
	}
	sites, err := s.current(ctx, tx)
	if err != nil {
		return now, err
	}
	now.EmbedOrigins = sites.EmbedOrigins
	rows, _ := tx.Query(ctx, `
		SELECT k.id::text, k.name, u.id::text, u.name, k.created_at, k.last_used_at, k.key_id, k.ciphertext
		FROM plotgres.embed_keys k LEFT JOIN plotgres.users u ON u.id = k.created_by ORDER BY k.created_at DESC, k.id`)
	now.Keys, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (k embedKey, err error) {
		var (
			makerID, maker *string
			stored         secret.Encrypted
		)
		if err := row.Scan(&k.ID, &k.Name, &makerID, &maker, &k.CreatedAt, &k.LastUsedAt, &stored.KeyID, &stored.Ciphertext); err != nil {
			return k, err
		}
		if makerID != nil {
			k.CreatedBy = &named{*makerID, *maker}
		}
		_, err = s.keys.Decrypt(stored, keyBinding(k.ID))
		k.Readable = err == nil
		return k, nil
	})
	if err != nil {
		return now, fmt.Errorf("list the embed keys: %w", err)
	}
	rows, _ = tx.Query(ctx, `
		SELECT e.id::text, d.id::text, d.name, u.id::text, u.name, e.updated_at, `+access.ValidEmbed("true")+`
		FROM plotgres.embeds e JOIN plotgres.dashboards d ON d.id = e.dashboard_id JOIN plotgres.users u ON u.id = e.created_by
		ORDER BY lower(d.name), d.id`)
	now.Embeds, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (e listedEmbed, err error) {
		return e, row.Scan(&e.ID, &e.Dashboard.ID, &e.Dashboard.Name, &e.SavedBy.ID, &e.SavedBy.Name, &e.SavedAt, &e.Works)
	})
	if err != nil {
		return now, fmt.Errorf("list the embeds: %w", err)
	}
	return now, nil
}

func (s *Service) getEmbedding(w http.ResponseWriter, r *http.Request) {
	var now embedding
	err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
		now, err = s.readEmbedding(r.Context(), tx)
		return err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, now)
}

func (s *Service) putEmbedding(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var now embedding
	err := store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		if in.Enabled != nil {
			if s.fixed.SignedEmbedding != nil {
				return errFixed
			}
			if err := saveEmbedding(ctx, tx, *in.Enabled); err != nil {
				return err
			}
		}
		now, err = s.readEmbedding(ctx, tx)
		return err
	})
	if err != nil {
		s.fail(w, r, fmt.Errorf("save the settings for embedding: %w", err))
		return
	}
	s.embed.forget()
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, "embedding configured", append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.Bool("enabled", now.Enabled))...)
	server.WriteJSON(w, http.StatusOK, now)
}

func saveEmbedding(ctx context.Context, tx pgx.Tx, enabled bool) error {
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.instance_settings FOR UPDATE"); err != nil {
		return err
	}
	before, err := chosenEmbedding(ctx, tx)
	if err != nil || before == enabled {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE plotgres.instance_settings SET embedding_enabled = $1", enabled); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Event{Action: audit.EmbeddingChanged, Actor: audit.CurrentUser(ctx),
		Changes: []audit.Change{audit.Changed("signed_embedding", strconv.FormatBool(before), strconv.FormatBool(enabled))}})
}

var errTooManyKeys = server.Invalid("too_many_keys", fmt.Sprintf("There can be at most %d keys. Delete one first.", maxKeys))

// createKey answers with the secret of a new key. This is the only time that anyone sees it. The key opens every embed
// without a session, so it needs the same proof as a token.
func (s *Service) createKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	random := make([]byte, tokenBytes)
	_, _ = rand.Read(random) // It never fails.
	text := keyPrefix + base64.RawURLEncoding.EncodeToString(random)
	made := embedKey{Name: strings.TrimSpace(in.Name), Readable: true}
	userID := server.CurrentUser(r.Context()).ID
	var needs access.Needs
	err := server.CheckLine("name", made.Name, 1, 200)
	if err == nil {
		needs, err = s.proof.Needs(r.Context(), s.db, userID)
	}
	if err == nil {
		if !s.proof.Confirm(w, r, needs, in.Password, in.Code) {
			return
		}
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			if err := s.proof.StillHolds(ctx, tx, userID, needs); err != nil {
				return err
			}
			// The lock keeps two administrators from going over the limit together. Only a statement after it sees what the other did.
			if _, err := tx.Exec(ctx, "SELECT FROM plotgres.instance_settings FOR UPDATE"); err != nil {
				return err
			}
			var count int
			if err := tx.QueryRow(ctx, "SELECT count(*), gen_random_uuid()::text FROM plotgres.embed_keys").Scan(&count, &made.ID); err != nil {
				return err
			}
			if count >= maxKeys {
				return errTooManyKeys
			}
			encrypted, user := s.keys.Encrypt(config.NewSecret([]byte(text)), keyBinding(made.ID)), server.CurrentUser(ctx)
			made.CreatedBy = &named{user.ID, user.Name}
			err = tx.QueryRow(ctx, `INSERT INTO plotgres.embed_keys (id, name, ciphertext, key_id, created_by) VALUES ($1, $2, $3, $4, $5) RETURNING created_at`,
				made.ID, made.Name, encrypted.Ciphertext, encrypted.KeyID, user.ID).Scan(&made.CreatedAt)
			if err != nil {
				return err
			}
			return recordKey(ctx, tx, audit.EmbedKeyCreated, made.ID, made.Name)
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("create an embed key: %w", err))
		return
	}
	s.infoKey(r, "embed key created", made.ID)
	server.WriteJSON(w, http.StatusCreated, struct {
		Key    embedKey `json:"key"`
		Secret string   `json:"secret"`
	}{made, text})
}

// deleteKey stops what the key signed, within a second.
func (s *Service) deleteKey(w http.ResponseWriter, r *http.Request) {
	id, err := access.PathID(r, "id")
	if err == nil {
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			var name string
			err = tx.QueryRow(ctx, "DELETE FROM plotgres.embed_keys WHERE id = $1 RETURNING name", id).Scan(&name)
			if isNoRows(err) {
				return access.ErrNotFound
			}
			if err != nil {
				return err
			}
			return recordKey(ctx, tx, audit.EmbedKeyDeleted, id, name)
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("delete an embed key: %w", err))
		return
	}
	s.infoKey(r, "embed key deleted", id)
	w.WriteHeader(http.StatusNoContent)
}

func recordKey(ctx context.Context, tx pgx.Tx, action audit.Action, id, name string) error {
	return audit.Record(ctx, tx, audit.Event{Action: action, Actor: audit.CurrentUser(ctx),
		Changes: []audit.Change{{Field: "embed_key", New: &name}, {Field: "embed_key_id", New: &id}}})
}

func (s *Service) infoKey(r *http.Request, event, id string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("embed_key_id", id))...)
}
