package auth

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
)

type accountBody struct {
	ID    string      `json:"id"`
	Email string      `json:"email"`
	Name  string      `json:"name"`
	Role  server.Role `json:"role"`
}

func (s *Service) getAccount(w http.ResponseWriter, r *http.Request) {
	server.WriteJSON(w, http.StatusOK, accountBody(server.CurrentUser(r.Context())))
}

// updateAccount changes only the name. The email is what people sign in with, so
// administrators change it.
func (s *Service) updateAccount(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name string `json:"name"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	ctx, user := r.Context(), accountBody(server.CurrentUser(r.Context()))
	name := strings.TrimSpace(input.Name)
	err := checkName(name)
	if err == nil {
		err = s.asOneself(r, func(tx pgx.Tx) error {
			var before string
			if err := tx.QueryRow(ctx, "SELECT name FROM plotgres.users WHERE id = $1", user.ID).Scan(&before); err != nil {
				return notFoundOr(err, "find account")
			}
			err := tx.QueryRow(ctx, "UPDATE plotgres.users SET name = $2 WHERE id = $1 RETURNING email, name, role", user.ID, name).
				Scan(&user.Email, &user.Name, &user.Role)
			if err != nil {
				return notFoundOr(err, "update account")
			}
			if before == name {
				return nil
			}
			return recordOn(ctx, tx, audit.UserChanged, user.ID, name, audit.Change{Field: "name"})
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "account updated", slog.String("user_id", user.ID))
	server.WriteJSON(w, http.StatusOK, user)
}

type sessionBody struct {
	ID         string    `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	// Current marks the session of the request itself.
	Current bool `json:"current"`
}

func (s *Service) listOwnSessions(w http.ResponseWriter, r *http.Request) {
	rows, _ := s.db.Query(r.Context(), `
		SELECT id, created_at, last_seen_at, token_hash = $2 AS current
		FROM plotgres.sessions
		WHERE user_id = $1 AND expires_at > now() AND last_seen_at > now() - $3::interval
		ORDER BY current DESC, last_seen_at DESC, id`,
		server.CurrentUser(r.Context()).ID, s.sessionHash(r), sessionIdleTime)
	sessions, err := pgx.CollectRows(rows, pgx.RowToStructByPos[sessionBody])
	if err != nil {
		s.fail(w, r, fmt.Errorf("list sessions: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Sessions []sessionBody `json:"sessions"`
	}{sessions})
}

func (s *Service) endOwnSession(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	id, err := pathID(r, errSessionNotFound)
	if err == nil {
		err = s.asOneself(r, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, "DELETE FROM plotgres.sessions WHERE id = $1 AND user_id = $2", id, user.ID)
			if err != nil {
				return fmt.Errorf("end session: %w", err)
			}
			if tag.RowsAffected() == 0 {
				return errSessionNotFound
			}
			return recordOn(ctx, tx, audit.SessionsEnded, user.ID, user.Name)
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "session ended", slog.String("user_id", user.ID))
	w.WriteHeader(http.StatusNoContent)
}

// endOtherSessions keeps the session of the request.
func (s *Service) endOtherSessions(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	err := s.asOneself(r, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "DELETE FROM plotgres.sessions WHERE user_id = $1 AND token_hash <> $2", user.ID, s.sessionHash(r))
		if err != nil {
			return fmt.Errorf("end other sessions: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		return recordOn(ctx, tx, audit.SessionsEnded, user.ID, user.Name)
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "other sessions ended", slog.String("user_id", user.ID))
	w.WriteHeader(http.StatusNoContent)
}
