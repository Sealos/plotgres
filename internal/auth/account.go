package auth

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/themes"
)

type accountBody struct {
	ID    string      `json:"id"`
	Email string      `json:"email"`
	Name  string      `json:"name"`
	Role  server.Role `json:"role"`
}

func accountOf(user server.User) accountBody {
	return accountBody{user.AccessID(), user.Email, user.Name, user.Role}
}

// ownAccount is what people get about themselves, with the colours that they chose.
type ownAccount struct {
	accountBody
	Theme themes.Chosen `json:"theme"`
	// Look is there while an administrator sees Plotgres as this user.
	Look *lookBody `json:"look,omitempty"`
	// DueWork is there only if schedules do not run by themselves: "route" or "off".
	DueWork config.DueWorkMode `json:"due_work,omitempty"`
}

func (s *Service) dueWork() config.DueWorkMode {
	if s.methods.DueWork == config.DueInBackground {
		return ""
	}
	return s.methods.DueWork
}

func (s *Service) getAccount(w http.ResponseWriter, r *http.Request) {
	current := server.CurrentUser(r.Context())
	user, chooser := accountOf(current), current.ID
	if current.Look != nil { // The colours stay as they are.
		chooser = current.Look.ByID
	}
	theme, err := themes.ChosenBy(r.Context(), s.db, chooser)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, ownAccount{user, theme, lookOf(current), s.dueWork()})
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
	ctx, user := r.Context(), accountOf(server.CurrentUser(r.Context()))
	name := strings.TrimSpace(input.Name)
	var theme themes.Chosen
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
			if theme, err = themes.ChosenBy(ctx, tx, user.ID); err != nil {
				return err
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
	server.WriteJSON(w, http.StatusOK, ownAccount{user, theme, nil, s.dueWork()})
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
		SELECT s.id, s.created_at, s.last_seen_at, s.id = $2 AS current
		FROM plotgres.sessions s
		WHERE s.user_id = $1 AND `+access.ValidSession+`
		ORDER BY current DESC, s.last_seen_at DESC, s.id`,
		server.CurrentUser(r.Context()).ID, server.CurrentUser(r.Context()).SessionID)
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
			deleted, valid, err := deleteSessions(ctx, tx, "id = $1 AND user_id = $2", id, user.ID)
			if err != nil {
				return err
			}
			if deleted == 0 {
				return errSessionNotFound
			}
			if valid == 0 {
				return nil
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
		_, valid, err := deleteSessions(ctx, tx, "user_id = $1 AND id <> $2", user.ID, user.SessionID)
		if err != nil || valid == 0 {
			return err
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
