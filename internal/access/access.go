// Package access decides what a user may do with a connection. Every handler
// that touches a connection, or something on one, asks this package. It reads
// the current grants each time, so a change applies to the next request.
package access

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Sealos/plotgres/internal/server"
)

// Level is what a user may do with a connection. Each one includes those before.
type Level string

// The values are the ones stored in the metadata database.
const (
	None    Level = "none"
	View    Level = "view"
	Explore Level = "explore"
	SQL     Level = "sql"
)

var order = []Level{None, View, Explore, SQL}

// Valid reports whether l is one of the levels.
func (l Level) Valid() bool { return slices.Contains(order, l) }

// Allows reports whether someone with level l may do what needs the other level.
func (l Level) Allows(needed Level) bool {
	return needed.Valid() && slices.Index(order, l) >= slices.Index(order, needed)
}

var (
	// ErrNotFound answers alike for what is missing and for what the user may not
	// know about.
	ErrNotFound = &server.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "This does not exist, or you do not have access to it."}
	// ErrForbidden is for users who can see a resource, but not do this with it.
	ErrForbidden = &server.APIError{Status: http.StatusForbidden, Code: "forbidden", Message: "Your access to this connection does not allow this."}
)

// Effective applies the rules of the domain model: administrators can do
// everything, a grant overrides the default, and the role is the upper limit.
func Effective(role server.Role, byDefault Level, grant *Level) Level {
	level := byDefault
	if grant != nil {
		level = *grant
	}
	switch role {
	case server.RoleAdministrator:
		return SQL
	case server.RoleEditor:
		return level
	case server.RoleViewer:
		if level.Allows(View) {
			return View
		}
	}
	return None
}

// DB is a pool or a transaction.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Levels are those of one user by connection.
type Levels map[string]Level

// Of returns None for a connection that does not exist.
func (l Levels) Of(connectionID string) Level {
	if level, ok := l[connectionID]; ok {
		return level
	}
	return None
}

// Allowing returns the connections where the user has at least this level.
func (l Levels) Allowing(needed Level) []string {
	ids := []string{}
	for id, level := range l {
		if level.Allows(needed) {
			ids = append(ids, id)
		}
	}
	return ids
}

// All returns the levels of a user on every connection.
func All(ctx context.Context, db DB, user server.User) (Levels, error) {
	return levels(ctx, db, user, nil)
}

// On returns the level of a user on one connection.
func On(ctx context.Context, db DB, user server.User, connectionID string) (Level, error) {
	found, err := levels(ctx, db, user, &connectionID)
	return found.Of(connectionID), err
}

func levels(ctx context.Context, db DB, user server.User, only *string) (Levels, error) {
	rows, _ := db.Query(ctx, `
		SELECT c.id, c.default_access, g.access
		FROM plotgres.connections c
		LEFT JOIN plotgres.connection_grants g ON g.connection_id = c.id AND g.user_id = $1
		WHERE $2::uuid IS NULL OR c.id = $2`, user.ID, only)
	found := Levels{}
	var (
		id        string
		byDefault Level
		grant     *Level
	)
	_, err := pgx.ForEachRow(rows, []any{&id, &byDefault, &grant}, func() error {
		found[id] = Effective(user.Role, byDefault, grant)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read access levels: %w", err)
	}
	return found, nil
}

// RequireAdministrator checks, in the transaction of a change, that the user still
// is an active administrator. How they signed in does not matter: whoever takes that away
// ends their session, which the caller checks. The lock makes a change of that wait.
func RequireAdministrator(ctx context.Context, tx pgx.Tx, user server.User) error {
	tag, err := tx.Exec(ctx, `
		SELECT FROM plotgres.users
		WHERE id = $1 AND role = 'administrator' AND active
		FOR SHARE`, user.ID)
	if err != nil {
		return fmt.Errorf("check administrator: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return server.ErrRoleTooLow
	}
	return nil
}

// Require returns ErrNotFound if the user may not know about the connection, and
// ErrForbidden if their level on it is lower than needed.
func Require(ctx context.Context, db DB, user server.User, connectionID string, needed Level) error {
	level, err := On(ctx, db, user, connectionID)
	if err != nil {
		return err
	}
	return level.Check(needed)
}

// Check is Require for a level that is already known.
func (l Level) Check(needed Level) error {
	switch {
	case !l.Allows(View):
		return ErrNotFound
	case !l.Allows(needed):
		return ErrForbidden
	}
	return nil
}

// ParseID returns the canonical form of an identifier, or ErrNotFound if it
// cannot be one, because then there is nothing with it.
func ParseID(id string) (string, error) {
	var parsed pgtype.UUID
	// Scan does not look at the separators.
	if err := parsed.Scan(id); err != nil || !strings.EqualFold(parsed.String(), id) {
		return "", ErrNotFound
	}
	return parsed.String(), nil
}

// PathID is ParseID for a part of the request's path.
func PathID(r *http.Request, name string) (string, error) { return ParseID(r.PathValue(name)) }
