package connections

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

type grantBody struct {
	UserID string       `json:"user_id"`
	Name   string       `json:"name"`
	Email  string       `json:"email"`
	Role   server.Role  `json:"role"`
	Access access.Level `json:"access"`
}

func (s *Service) listGrants(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	grants, err := func() ([]grantBody, error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return nil, err
		}
		if _, err := find(ctx, s.db, id, ""); err != nil {
			return nil, err
		}
		rows, _ := s.db.Query(ctx, `
			SELECT u.id, u.name, u.email, u.role, g.access
			FROM plotgres.connection_grants g JOIN plotgres.users u ON u.id = g.user_id
			WHERE g.connection_id = $1 ORDER BY lower(u.name), u.email`, id)
		grants, err := pgx.CollectRows(rows, pgx.RowToStructByPos[grantBody])
		if err != nil {
			return nil, fmt.Errorf("list grants: %w", err)
		}
		return grants, nil
	}()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Grants []grantBody `json:"grants"`
	}{grants})
}

func (s *Service) setGrant(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Access access.Level `json:"access"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	if !in.Access.Valid() {
		s.fail(w, r, errInvalidAccess)
		return
	}
	s.changeGrant(w, r, "access granted", func(ctx context.Context, tx pgx.Tx, connectionID, userID string) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO plotgres.connection_grants (connection_id, user_id, access) VALUES ($1, $2, $3)
			ON CONFLICT (connection_id, user_id) DO UPDATE SET access = excluded.access`, connectionID, userID, in.Access)
		if missing := new(pgconn.PgError); errors.As(err, &missing) && missing.Code == "23503" { // foreign_key_violation
			return access.ErrNotFound
		}
		return err
	}, slog.String("access", string(in.Access)))
}

func (s *Service) deleteGrant(w http.ResponseWriter, r *http.Request) {
	s.changeGrant(w, r, "grant removed", func(ctx context.Context, tx pgx.Tx, connectionID, userID string) error {
		tag, err := tx.Exec(ctx, "DELETE FROM plotgres.connection_grants WHERE connection_id = $1 AND user_id = $2", connectionID, userID)
		if err == nil && tag.RowsAffected() == 0 {
			return access.ErrNotFound
		}
		return err
	})
}

func (s *Service) changeGrant(w http.ResponseWriter, r *http.Request, event string,
	change func(ctx context.Context, tx pgx.Tx, connectionID, userID string) error, attrs ...slog.Attr) {
	connectionID, err := access.PathID(r, "id")
	var userID string
	if err == nil {
		userID, err = access.PathID(r, "user_id")
	}
	if err == nil {
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error { return change(r.Context(), tx, connectionID, userID) })
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("change grant: %w", err))
		return
	}
	s.info(r, event, append(attrs, slog.String("connection_id", connectionID), slog.String("user_id", userID))...)
	w.WriteHeader(http.StatusNoContent)
}
