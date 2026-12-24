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

// groupGrant is what a group gives on a connection.
type groupGrant struct {
	ID string `json:"id"`
	// Provider is null for a group that was made in Plotgres.
	Provider *string      `json:"provider"`
	Group    string       `json:"group"`
	Access   access.Level `json:"access"`
}

// groupMember is a person in such a group. For one at a provider, that is since their last sign-in.
type groupMember struct {
	groupGrant
	UserID string      `json:"user_id"`
	Name   string      `json:"name"`
	Email  string      `json:"email"`
	Role   server.Role `json:"role"`
	Active bool        `json:"active"`
}

// groupColumns are those of a groupGrant, and groupsOf has the groups of both kinds that a row a names. The
// rest of what people get from groups is in access.GroupAccess, so these pages cannot say something else than what applies.
const (
	groupColumns = "coalesce(m.id, p.id)::text, m.provider, coalesce(m.group_name, p.name), a.access"
	groupsOf     = " LEFT JOIN plotgres.group_mappings m ON m.id = a.mapping_id LEFT JOIN plotgres.people_groups p ON p.id = a.group_id "
	// Each person once for a group, also if two accounts of theirs at the provider are in it.
	membersOfGroups = " FROM (SELECT DISTINCT user_id, connection_id, access, mapping_id, group_id FROM " + access.GroupAccess + " t) a" + groupsOf
	orderOfGroups   = "lower(coalesce(m.group_name, p.name)), coalesce(m.id, p.id)"
)

func (s *Service) listGrants(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Grants []grantBody `json:"grants"`
		// Groups give access too, and Members are the people in them. Both are apart from the grants,
		// which administrators made.
		Groups  []groupGrant  `json:"groups"`
		Members []groupMember `json:"members"`
	}
	err := func() error {
		id, err := access.PathID(r, "id")
		if err != nil {
			return err
		}
		if _, err := find(ctx, s.db, id, ""); err != nil {
			return err
		}
		rows, _ := s.db.Query(ctx, `
			SELECT u.id, u.name, u.email, u.role, g.access
			FROM plotgres.connection_grants g JOIN plotgres.users u ON u.id = g.user_id
			WHERE g.connection_id = $1 ORDER BY lower(u.name), u.email`, id)
		if body.Grants, err = pgx.CollectRows(rows, pgx.RowToStructByPos[grantBody]); err != nil {
			return fmt.Errorf("list grants: %w", err)
		}
		// Also those that nobody is in.
		rows, _ = s.db.Query(ctx, "SELECT "+groupColumns+` FROM (SELECT connection_id, access, mapping_id, NULL::uuid AS group_id FROM plotgres.group_mapping_access
			UNION ALL SELECT connection_id, access, NULL, group_id FROM plotgres.people_group_access) a`+groupsOf+"WHERE a.connection_id = $1 ORDER BY "+orderOfGroups, id)
		if body.Groups, err = pgx.CollectRows(rows, pgx.RowToStructByPos[groupGrant]); err != nil {
			return fmt.Errorf("list the groups with access: %w", err)
		}
		rows, _ = s.db.Query(ctx, "SELECT "+groupColumns+", u.id::text, u.name, u.email, u.role, u.active"+membersOfGroups+`
			JOIN plotgres.users u ON u.id = a.user_id WHERE a.connection_id = $1 ORDER BY lower(u.name), u.email, `+orderOfGroups, id)
		if body.Members, err = pgx.CollectRows(rows, pgx.RowToStructByPos[groupMember]); err != nil {
			return fmt.Errorf("list who has access from a group: %w", err)
		}
		return nil
	}()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, body)
}

// userConnection is what a user may do with a connection, and why.
type userConnection struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Default access.Level `json:"default_access"`
	// Grant is null if the default applies.
	Grant *access.Level `json:"grant"`
	// Groups are those of the user that give something here.
	Groups []groupGrant `json:"groups"`
	Access access.Level `json:"access"`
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
			rows, _ := tx.Query(ctx, "SELECT a.connection_id::text, "+groupColumns+membersOfGroups+"WHERE a.user_id = $1 ORDER BY "+orderOfGroups, id)
			type given struct {
				Connection string
				groupGrant
			}
			all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[given])
			if err != nil {
				return err
			}
			groups := map[string][]groupGrant{}
			for _, one := range all {
				groups[one.Connection] = append(groups[one.Connection], one.groupGrant)
			}
			rows, _ = tx.Query(ctx, `
				SELECT c.id, c.name, c.default_access, g.access
				FROM plotgres.connections c
				LEFT JOIN plotgres.connection_grants g ON g.connection_id = c.id AND g.user_id = $1
				ORDER BY lower(c.name), c.id`, id)
			var c userConnection
			_, err = pgx.ForEachRow(rows, []any{&c.ID, &c.Name, &c.Default, &c.Grant}, func() error {
				c.Groups = append([]groupGrant{}, groups[c.ID]...)
				levels := make([]access.Level, len(c.Groups))
				for i, group := range c.Groups {
					levels[i] = group.Access
				}
				c.Access = access.Effective(role, c.Default, c.Grant, levels...)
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
