// Package access decides what a user may do with a connection. Every handler
// that touches a connection, or something on one, asks this package. It reads
// the current grants each time, so a change applies to the next request, and to
// what still runs.
package access

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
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

// ValidSession is the condition for a row s of plotgres.sessions that is valid now. A
// session ends after 7 days without use, and at the time that it got when it started. It
// can stay in the table for a while after that, so whoever looks for one needs this.
const ValidSession = "(s.expires_at > now() AND s.last_seen_at > now() - interval '7 days')"

// Recheck checks, in the transaction of a change, that the user may still send this
// request: its body can arrive long after the session was checked, and a transaction
// can wait. It locks the user, so whoever takes the access away comes before or after the
// change. The context is that of the request, with the user as they are now. The owner of a
// schedule, see server.WithOwner, has no session, and everything else is the same for them.
type Recheck func(tx pgx.Tx, r *http.Request) (context.Context, error)

// reviewInterval is how long it can take until Recheck.Read notices that the access ended.
const reviewInterval = time.Second

var errEnded = errors.New("the access ended")

// Need is what a person needs for something that takes longer than a moment.
type Need struct {
	ConnectionID string
	Level        Level
	// QuestionID is there if it is about a saved question. That can become private to someone else, or go to the
	// archive.
	QuestionID string
}

// Now checks whether a person has what is needed at this moment. It returns the request with
// the user as they are now, and their level on the connection.
func (c Recheck) Now(r *http.Request, db *pgxpool.Pool, need Need) (now *http.Request, level Level, err error) {
	err = store.InTx(r.Context(), db, func(tx pgx.Tx) error {
		ctx, err := c(tx, r)
		if err != nil {
			return err
		}
		user := server.CurrentUser(ctx)
		if level, err = On(ctx, tx, user, need.ConnectionID); err != nil {
			return err
		}
		now = r.WithContext(ctx)
		if err := level.Check(need.Level); err != nil || need.QuestionID == "" {
			return err
		}
		ended, err := Ended(ctx, tx, map[string]Use{"": UseBy(user, need)})
		if err == nil && len(ended) > 0 { // Only the question is left as the reason.
			return ErrNotFound
		}
		return err
	})
	return now, level, err
}

// WhyEnded is what to answer to a request whose access ended while it was in progress.
func (c Recheck) WhyEnded(r *http.Request, db *pgxpool.Pool, need Need) error {
	if _, _, err := c.Now(r, db, need); err != nil {
		return err
	}
	return ErrForbidden // They have it again, but what was in progress is gone.
}

// Read runs read for a person who has what is needed. If they lose it, or their session, it cancels the context of the request that read gets, and
// returns why. The user in that request, and the level, are those of now, because the
// body can have arrived long after the session was checked.
func (c Recheck) Read(r *http.Request, db *pgxpool.Pool, need Need, read func(*http.Request, Level) error) error {
	now, level, err := c.Now(r, db, need)
	if err != nil {
		return err
	}
	use := UseBy(server.CurrentUser(now.Context()), need)
	ctx, cancel := context.WithCancelCause(now.Context())
	defer cancel(nil)
	go func() {
		ticker := time.NewTicker(reviewInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
			case <-ctx.Done():
				return
			}
			// While it cannot be known, reading goes on until its own time limit.
			if ended, err := Ended(ctx, db, map[string]Use{"": use}); err == nil && len(ended) > 0 {
				cancel(errEnded)
				return
			}
		}
	}()
	err = read(r.WithContext(ctx), level)
	if !errors.Is(context.Cause(ctx), errEnded) {
		return err
	}
	return c.WhyEnded(r, db, need)
}

// Use is something on a connection that takes longer than the request to start it.
type Use struct {
	SessionID string
	// OwnerID is there instead of a session if a schedule of this user started it.
	OwnerID string
	Need
}

// UseBy is a use by someone as server.CurrentUser returns them. Whatever is watched is made here.
func UseBy(user server.User, need Need) Use {
	use := Use{SessionID: user.SessionID, Need: need}
	if user.Scheduled {
		use.SessionID, use.OwnerID = "", user.ID
	}
	return use
}

// Ended returns the keys of the uses that would be refused now: the session ended if there was one, the
// connection is gone, the user is not active any more, their level is too low, or the question is private to
// someone else, in the archive or deleted.
func Ended(ctx context.Context, db DB, uses map[string]Use) ([]string, error) {
	var (
		keys, connections []string
		sessions, owners  []*string
		questions         []*string
	)
	for key, use := range uses {
		keys, connections = append(keys, key), append(connections, use.ConnectionID)
		sessions, owners = append(sessions, orNil(use.SessionID)), append(owners, orNil(use.OwnerID))
		questions = append(questions, orNil(use.QuestionID))
	}
	rows, _ := db.Query(ctx, `
		SELECT use.key, coalesce(u.role, ''), c.default_access, g.access,
			use.question_id IS NOT NULL AND (q.id IS NULL OR q.archived_at IS NOT NULL
				OR coalesce(q.folder_id IS NULL AND q.owner_id <> u.id AND u.role <> 'administrator', false))
		FROM unnest($1::text[], $2::uuid[], $3::uuid[], $4::uuid[], $5::uuid[]) AS use (key, session_id, owner_id, connection_id, question_id)
		LEFT JOIN plotgres.sessions s ON s.id = use.session_id AND `+ValidSession+`
		LEFT JOIN plotgres.users u ON u.id = CASE WHEN use.session_id IS NULL THEN use.owner_id ELSE s.user_id END AND u.active
		LEFT JOIN plotgres.connections c ON c.id = use.connection_id
		LEFT JOIN plotgres.connection_grants g ON g.connection_id = c.id AND g.user_id = u.id
		LEFT JOIN plotgres.questions q ON q.id = use.question_id`, keys, sessions, owners, connections, questions)
	var (
		ended     []string
		key       string
		role      server.Role
		byDefault *Level // nil if the connection is gone
		grant     *Level
		hidden    bool
	)
	_, err := pgx.ForEachRow(rows, []any{&key, &role, &byDefault, &grant, &hidden}, func() error {
		if hidden || byDefault == nil || !Effective(role, *byDefault, grant).Allows(uses[key].Level) {
			ended = append(ended, key)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find ended access: %w", err)
	}
	return ended, nil
}

func orNil(id string) *string {
	if id == "" {
		return nil
	}
	return &id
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
