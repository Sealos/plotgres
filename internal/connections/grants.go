package connections

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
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

// userConnection is what a user may do with a connection, and why.
type userConnection struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Default access.Level `json:"default_access"`
	// Grant is null if the default applies.
	Grant  *access.Level `json:"grant"`
	Access access.Level  `json:"access"`
}

func (s *Service) listOfUser(w http.ResponseWriter, r *http.Request) {
	ctx, found := r.Context(), []userConnection{}
	id, err := access.PathID(r, "id")
	if err == nil {
		err = store.InSnapshot(ctx, s.db, func(tx pgx.Tx) error {
			var role server.Role
			if err := tx.QueryRow(ctx, "SELECT role FROM plotgres.users WHERE id = $1", id).Scan(&role); err != nil {
				return notFoundOr(err, "find user")
			}
			rows, _ := tx.Query(ctx, `
				SELECT c.id, c.name, c.default_access, g.access
				FROM plotgres.connections c
				LEFT JOIN plotgres.connection_grants g ON g.connection_id = c.id AND g.user_id = $1
				ORDER BY lower(c.name), c.id`, id)
			var c userConnection
			_, err := pgx.ForEachRow(rows, []any{&c.ID, &c.Name, &c.Default, &c.Grant}, func() error {
				c.Access = access.Effective(role, c.Default, c.Grant)
				found = append(found, c)
				return nil
			})
			return err
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("list the connections of a user: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Connections []userConnection `json:"connections"`
	}{found})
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
	s.changeGrant(w, r, &in.Access)
}

func (s *Service) deleteGrant(w http.ResponseWriter, r *http.Request) { s.changeGrant(w, r, nil) }

// changeGrant gives the user of the path a level, or removes their grant if it is nil.
func (s *Service) changeGrant(w http.ResponseWriter, r *http.Request, level *access.Level) {
	ctx := r.Context()
	connectionID, err := access.PathID(r, "id")
	var userID string
	if err == nil {
		userID, err = access.PathID(r, "user_id")
	}
	if err == nil {
		err = s.asAdministrator(r, func(tx pgx.Tx) error { return writeGrant(ctx, tx, connectionID, userID, level) })
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("change grant: %w", err))
		return
	}
	event, attrs := "grant removed", []slog.Attr{slog.String("connection_id", connectionID), slog.String("user_id", userID)}
	if level != nil {
		event, attrs = "access granted", append(attrs, slog.String("access", string(*level)))
	}
	s.info(r, event, attrs...)
	w.WriteHeader(http.StatusNoContent)
}

func writeGrant(ctx context.Context, tx pgx.Tx, connectionID, userID string, level *access.Level) error {
	// The locks make changes of these grants run one after the other, and keep both
	// from being deleted.
	var connection, user string
	err := tx.QueryRow(ctx, `
		SELECT c.name, u.name FROM plotgres.connections c, plotgres.users u WHERE c.id = $1 AND u.id = $2
		FOR NO KEY UPDATE OF c FOR KEY SHARE OF u`, connectionID, userID).Scan(&connection, &user)
	if err != nil {
		return notFoundOr(err, "find the connection and the user")
	}
	var before *access.Level
	err = tx.QueryRow(ctx, "SELECT (SELECT access FROM plotgres.connection_grants WHERE connection_id = $1 AND user_id = $2)",
		connectionID, userID).Scan(&before)
	if err != nil {
		return err
	}
	action := audit.AccessGranted
	if level != nil {
		_, err = tx.Exec(ctx, `
			INSERT INTO plotgres.connection_grants (connection_id, user_id, access) VALUES ($1, $2, $3)
			ON CONFLICT (connection_id, user_id) DO UPDATE SET access = excluded.access`, connectionID, userID, *level)
	} else {
		if before == nil {
			return access.ErrNotFound
		}
		action = audit.AccessRemoved
		_, err = tx.Exec(ctx, "DELETE FROM plotgres.connection_grants WHERE connection_id = $1 AND user_id = $2", connectionID, userID)
	}
	if err != nil {
		return err
	}
	if before != nil && level != nil && *before == *level {
		return nil // Nothing changed.
	}
	return audit.Record(ctx, tx, audit.Event{
		Action: action, Actor: audit.CurrentUser(ctx), Target: audit.User(userID, user),
		Connection: &audit.Named{ID: connectionID, Name: connection},
		Changes:    []audit.Change{{Field: "access", Old: (*string)(before), New: (*string)(level)}},
	})
}
