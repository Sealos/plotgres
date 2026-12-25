// Package groups has the groups of people that administrators make in Plotgres: who is in them, and
// what they give on connections. What that means for a person is decided in internal/access. The groups
// at sign-in providers are in internal/auth, because they come and go with sign-ins and can give a role.
package groups

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// maxAdded is how many people one request can add.
const maxAdded = 1000

var (
	errNameTaken = &server.APIError{Status: http.StatusConflict, Code: "name_taken", Message: "There is a group with this name already."}
	errAccess    = server.Invalid("invalid_access", "The access of a group must be view, explore or sql.")
	errPeople    = server.Invalid("invalid_user_ids", fmt.Sprintf("Name 1 to %d users, each once.", maxAdded))
)

// Service stores the groups.
type Service struct {
	db           *pgxpool.Pool
	logger       *slog.Logger
	checkSession func(tx pgx.Tx, r *http.Request) error
}

// New returns a Service. checkSession refuses a request whose session ended, in the transaction of its change.
func New(db *pgxpool.Pool, logger *slog.Logger, checkSession func(tx pgx.Tx, r *http.Request) error) *Service {
	return &Service{db: db, logger: logger, checkSession: checkSession}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/people-groups", Access: server.Administrator, Handler: http.HandlerFunc(s.list)},
		{Method: http.MethodPost, Path: "/api/people-groups", Access: server.Administrator, Handler: http.HandlerFunc(s.create)},
		{Method: http.MethodGet, Path: "/api/people-groups/{id}", Access: server.Administrator, Handler: http.HandlerFunc(s.get)},
		{Method: http.MethodPatch, Path: "/api/people-groups/{id}", Access: server.Administrator, Handler: http.HandlerFunc(s.rename)},
		{Method: http.MethodDelete, Path: "/api/people-groups/{id}", Access: server.Administrator, Handler: http.HandlerFunc(s.delete)},
		{Method: http.MethodPost, Path: "/api/people-groups/{id}/members", Access: server.Administrator, Handler: http.HandlerFunc(s.addMembers)},
		{Method: http.MethodDelete, Path: "/api/people-groups/{id}/members/{user_id}", Access: server.Administrator, Handler: http.HandlerFunc(s.removeMember)},
		{Method: http.MethodPut, Path: "/api/people-groups/{id}/connections/{connection_id}", Access: server.Administrator, Handler: http.HandlerFunc(s.setAccess)},
		{Method: http.MethodDelete, Path: "/api/people-groups/{id}/connections/{connection_id}", Access: server.Administrator, Handler: http.HandlerFunc(s.removeAccess)},
		{Method: http.MethodGet, Path: "/api/users/{id}/groups", Access: server.Administrator, Handler: http.HandlerFunc(s.listOfUser)},
	}
}

// group is one with what it gives.
type group struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	Members   int       `json:"members"`
	Access    []given   `json:"access" db:"-"`
}

type given struct {
	ConnectionID string       `json:"connection_id"`
	Name         string       `json:"name"`
	Access       access.Level `json:"access"`
}

type member struct {
	ID     string      `json:"id"`
	Name   string      `json:"name"`
	Email  string      `json:"email"`
	Role   server.Role `json:"role"`
	Active bool        `json:"active"`
}

// read returns one group, or all if id is nil.
func read(ctx context.Context, tx pgx.Tx, id *string) ([]group, error) {
	rows, _ := tx.Query(ctx, `
		SELECT g.id::text, g.name, g.created_at, (SELECT count(*) FROM plotgres.people_group_members m WHERE m.group_id = g.id)::int
		FROM plotgres.people_groups g WHERE $1::uuid IS NULL OR g.id = $1 ORDER BY lower(g.name)`, id)
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[group])
	if err != nil {
		return nil, fmt.Errorf("list the groups: %w", err)
	}
	places := map[string]int{}
	for i := range found {
		places[found[i].ID], found[i].Access = i, []given{}
	}
	rows, _ = tx.Query(ctx, `
		SELECT a.group_id::text, a.connection_id::text, c.name, a.access FROM plotgres.people_group_access a JOIN plotgres.connections c ON c.id = a.connection_id
		WHERE $1::uuid IS NULL OR a.group_id = $1 ORDER BY lower(c.name), c.id`, id)
	var (
		groupID string
		one     given
	)
	_, err = pgx.ForEachRow(rows, []any{&groupID, &one.ConnectionID, &one.Name, &one.Access}, func() error {
		found[places[groupID]].Access = append(found[places[groupID]].Access, one)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list what the groups give: %w", err)
	}
	return found, nil
}

func membersOf(ctx context.Context, tx pgx.Tx, id string) ([]member, error) {
	rows, _ := tx.Query(ctx, `
		SELECT u.id::text, u.name, u.email, u.role, u.active FROM plotgres.people_group_members m JOIN plotgres.users u ON u.id = m.user_id
		WHERE m.group_id = $1 ORDER BY lower(u.name), u.email`, id)
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[member])
	if err != nil {
		return nil, fmt.Errorf("list the people of a group: %w", err)
	}
	return found, nil
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Groups []group `json:"groups"`
	}
	err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
		body.Groups, err = read(r.Context(), tx, nil)
		return err
	})
	s.answer(w, r, http.StatusOK, body, err)
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		group
		// People are the members. The field with that name is how many there are, as in the list.
		People []member `json:"people"`
	}
	id, err := access.PathID(r, "id")
	if err == nil {
		err = store.InSnapshot(ctx, s.db, func(tx pgx.Tx) error {
			found, err := read(ctx, tx, &id)
			if err != nil {
				return err
			}
			if len(found) == 0 {
				return access.ErrNotFound
			}
			body.group = found[0]
			body.People, err = membersOf(ctx, tx, id)
			return err
		})
	}
	s.answer(w, r, http.StatusOK, body, err)
}

// ofUser is a group that somebody is in.
type ofUser struct {
	ID string `json:"id"`
	// Provider is null for a group that was made here. The others cannot be changed here.
	Provider *string `json:"provider"`
	Group    string  `json:"group"`
}

// listOfUser also has the groups that give nothing on a connection.
func (s *Service) listOfUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Groups []ofUser `json:"groups"`
	}
	id, err := access.PathID(r, "id")
	if err == nil {
		err = store.InSnapshot(ctx, s.db, func(tx pgx.Tx) error {
			var exists bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM plotgres.users WHERE id = $1)", id).Scan(&exists); err != nil {
				return fmt.Errorf("find a user: %w", err)
			}
			if !exists {
				return access.ErrNotFound
			}
			rows, _ := tx.Query(ctx, `
				SELECT g.id::text, NULL AS provider, g.name FROM plotgres.people_group_members m JOIN plotgres.people_groups g ON g.id = m.group_id WHERE m.user_id = $1
				UNION SELECT m.id::text, m.provider, m.group_name FROM plotgres.user_identities i JOIN plotgres.identity_groups g ON g.identity_id = i.id
					JOIN plotgres.group_mappings m ON m.id = g.mapping_id WHERE i.user_id = $1
				ORDER BY 2 NULLS FIRST, 3, 1`, id)
			var err error
			if body.Groups, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ofUser]); err != nil {
				return fmt.Errorf("list the groups of a user: %w", err)
			}
			return nil
		})
	}
	s.answer(w, r, http.StatusOK, body, err)
}

// change runs f in a transaction, unless the user lost the role or the session after the request was accepted.
func (s *Service) change(r *http.Request, f func(ctx context.Context, tx pgx.Tx) error) error {
	ctx := r.Context()
	err := store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		if err := access.RequireAdministrator(ctx, tx, server.CurrentUser(ctx)); err != nil {
			return err
		}
		if err := s.checkSession(tx, r); err != nil {
			return err
		}
		return f(ctx, tx)
	})
	if known := new(pgconn.PgError); errors.As(err, &known) && known.ConstraintName == "people_groups_name_key" {
		return errNameTaken
	}
	return err
}

// changeOne is change for the group of the path. The lock makes its changes run one after the other.
func (s *Service) changeOne(r *http.Request, f func(ctx context.Context, tx pgx.Tx, id, name string) error) (id string, err error) {
	if id, err = access.PathID(r, "id"); err != nil {
		return "", err
	}
	return id, s.change(r, func(ctx context.Context, tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, "SELECT name FROM plotgres.people_groups WHERE id = $1 FOR UPDATE", id).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock a group: %w", err)
		}
		return f(ctx, tx, id, name)
	})
}

// lockLosers waits for changes that people of a group are just writing with what it gives them, so that none of them is stored
// after the answer. New ones wait until the transaction ends, and then see what is left. userID and connectionID say
// what it is about, and are nil for everybody and everything. The order is that of a request, which locks the person first.
func lockLosers(ctx context.Context, tx pgx.Tx, id string, userID, connectionID *string) error {
	_, err := tx.Exec(ctx, `SELECT FROM plotgres.users WHERE id IN (
		SELECT user_id FROM plotgres.people_group_members WHERE group_id = $1 AND ($2::uuid IS NULL OR user_id = $2)) ORDER BY id FOR NO KEY UPDATE`, id, userID)
	if err == nil {
		_, err = tx.Exec(ctx, `SELECT FROM plotgres.connections WHERE id IN (
			SELECT connection_id FROM plotgres.people_group_access WHERE group_id = $1 AND ($2::uuid IS NULL OR connection_id = $2)) ORDER BY id FOR NO KEY UPDATE`, id, connectionID)
	}
	if err != nil {
		return fmt.Errorf("lock what a group gives: %w", err)
	}
	return nil
}

func readName(w http.ResponseWriter, r *http.Request) (name string, ok bool, err error) {
	var in struct {
		Name string `json:"name"`
	}
	if !server.ReadJSON(w, r, &in) {
		return "", false, nil
	}
	name = strings.TrimSpace(in.Name)
	return name, true, server.CheckLine("name", name, 1, 100)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	name, ok, err := readName(w, r)
	if !ok {
		return
	}
	created := group{Name: name, Access: []given{}}
	if err == nil {
		err = s.change(r, func(ctx context.Context, tx pgx.Tx) error {
			err := tx.QueryRow(ctx, "INSERT INTO plotgres.people_groups (name) VALUES ($1) RETURNING id::text, created_at", name).Scan(&created.ID, &created.CreatedAt)
			if err != nil {
				return fmt.Errorf("add a group: %w", err)
			}
			return record(ctx, tx, audit.PeopleGroupCreated, audit.Group(created.ID, name), nil)
		})
	}
	if err == nil {
		s.info(r, "group of people added", created.ID)
	}
	s.answer(w, r, http.StatusCreated, created, err)
}

func (s *Service) rename(w http.ResponseWriter, r *http.Request) {
	name, ok, err := readName(w, r)
	if !ok {
		return
	}
	var id string
	if err == nil {
		id, err = s.changeOne(r, func(ctx context.Context, tx pgx.Tx, id, before string) error {
			if before == name {
				return nil
			}
			if _, err := tx.Exec(ctx, "UPDATE plotgres.people_groups SET name = $2 WHERE id = $1", id, name); err != nil {
				return fmt.Errorf("rename a group: %w", err)
			}
			return record(ctx, tx, audit.PeopleGroupRenamed, audit.Group(id, name), nil, audit.Changed("group", before, name))
		})
	}
	s.done(w, r, "group of people renamed", id, err)
}

// delete ends what the group gave. The log then also has who lost it.
func (s *Service) delete(w http.ResponseWriter, r *http.Request) {
	id, err := s.changeOne(r, func(ctx context.Context, tx pgx.Tx, id, name string) error {
		found, err := read(ctx, tx, &id)
		if err != nil {
			return err
		}
		people, err := membersOf(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := lockLosers(ctx, tx, id, nil, nil); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM plotgres.people_groups WHERE id = $1", id); err != nil {
			return fmt.Errorf("delete a group: %w", err)
		}
		for _, one := range found[0].Access {
			if err := recordAccess(ctx, tx, id, name, audit.Named{ID: one.ConnectionID, Name: one.Name}, &one.Access, nil); err != nil {
				return err
			}
		}
		for _, one := range people {
			if err := record(ctx, tx, audit.PeopleGroupMemberRemoved, audit.User(one.ID, one.Name), nil, audit.Change{Field: "group", Old: &name}); err != nil {
				return err
			}
		}
		return record(ctx, tx, audit.PeopleGroupDeleted, audit.Group(id, name), nil)
	})
	s.done(w, r, "group of people deleted", id, err)
}

func (s *Service) addMembers(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserIDs []string `json:"user_ids"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	ids, err := parseIDs(in.UserIDs)
	var id string
	if err == nil {
		id, err = s.changeOne(r, func(ctx context.Context, tx pgx.Tx, id, name string) error {
			return add(ctx, tx, id, name, ids)
		})
	}
	s.done(w, r, "people added to a group", id, err)
}

// add puts people into a group, whose row is locked.
func add(ctx context.Context, tx pgx.Tx, id, name string, ids []string) error {
	// Who is in the group already stays, and is no event.
	rows, _ := tx.Query(ctx, "SELECT id::text, name FROM plotgres.users WHERE id = ANY ($1::uuid[]) ORDER BY id FOR KEY SHARE", ids)
	people, err := pgx.CollectRows(rows, pgx.RowToStructByPos[audit.Named])
	if err != nil {
		return fmt.Errorf("find the people for a group: %w", err)
	}
	if len(people) < len(ids) {
		return access.ErrNotFound
	}
	rows, _ = tx.Query(ctx, `INSERT INTO plotgres.people_group_members (group_id, user_id) SELECT $1, unnest($2::uuid[])
		ON CONFLICT DO NOTHING RETURNING user_id::text`, id, ids)
	added, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("add people to a group: %w", err)
	}
	for _, one := range people {
		if !slices.Contains(added, one.ID) {
			continue
		}
		if err := record(ctx, tx, audit.PeopleGroupMemberAdded, audit.User(one.ID, one.Name), nil, audit.Change{Field: "group", New: &name}); err != nil {
			return err
		}
	}
	return nil
}

func parseIDs(given []string) ([]string, error) {
	if len(given) == 0 || len(given) > maxAdded {
		return nil, errPeople
	}
	ids := make([]string, len(given))
	for i, one := range given {
		id, err := access.ParseID(one)
		if err != nil || slices.Contains(ids[:i], id) {
			return nil, errPeople
		}
		ids[i] = id
	}
	return ids, nil
}

func (s *Service) removeMember(w http.ResponseWriter, r *http.Request) {
	userID, err := access.PathID(r, "user_id")
	var id string
	if err == nil {
		id, err = s.changeOne(r, func(ctx context.Context, tx pgx.Tx, id, name string) error {
			return remove(ctx, tx, id, name, userID)
		})
	}
	s.done(w, r, "person taken out of a group", id, err)
}

// remove takes somebody out of a group, whose row is locked.
func remove(ctx context.Context, tx pgx.Tx, id, name, userID string) error {
	if err := lockLosers(ctx, tx, id, &userID, nil); err != nil {
		return err
	}
	var person string
	err := tx.QueryRow(ctx, `DELETE FROM plotgres.people_group_members m USING plotgres.users u
		WHERE m.group_id = $1 AND m.user_id = $2 AND u.id = m.user_id RETURNING u.name`, id, userID).Scan(&person)
	if errors.Is(err, pgx.ErrNoRows) {
		return access.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("take somebody out of a group: %w", err)
	}
	return record(ctx, tx, audit.PeopleGroupMemberRemoved, audit.User(userID, person), nil, audit.Change{Field: "group", Old: &name})
}

func (s *Service) setAccess(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Access access.Level `json:"access"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	if !in.Access.Allows(access.View) {
		server.WriteFailure(w, r, s.logger, errAccess)
		return
	}
	s.changeAccess(w, r, &in.Access)
}

func (s *Service) removeAccess(w http.ResponseWriter, r *http.Request) { s.changeAccess(w, r, nil) }

// changeAccess makes the level of the group on the connection of the path another one, or removes it if it is nil.
func (s *Service) changeAccess(w http.ResponseWriter, r *http.Request, level *access.Level) {
	connectionID, err := access.PathID(r, "connection_id")
	var id string
	if err == nil {
		id, err = s.changeOne(r, func(ctx context.Context, tx pgx.Tx, id, name string) error {
			return give(ctx, tx, id, name, connectionID, level)
		})
	}
	s.done(w, r, "access of a group changed", id, err, slog.String("connection_id", connectionID))
}

// give makes the level of a group on a connection another one, or removes it if it is nil. The row of the group is locked.
func give(ctx context.Context, tx pgx.Tx, id, name, connectionID string, level *access.Level) error {
	connection := audit.Named{ID: connectionID}
	err := tx.QueryRow(ctx, "SELECT name FROM plotgres.connections WHERE id = $1 FOR KEY SHARE", connectionID).Scan(&connection.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return access.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("find a connection: %w", err)
	}
	var before *access.Level
	if err := tx.QueryRow(ctx, "SELECT (SELECT access FROM plotgres.people_group_access WHERE group_id = $1 AND connection_id = $2)", id, connectionID).Scan(&before); err != nil {
		return fmt.Errorf("read the access of a group: %w", err)
	}
	if before != nil {
		if err := lockLosers(ctx, tx, id, nil, &connectionID); err != nil {
			return err
		}
	}
	switch {
	case level == nil && before == nil:
		return access.ErrNotFound
	case level == nil:
		_, err = tx.Exec(ctx, "DELETE FROM plotgres.people_group_access WHERE group_id = $1 AND connection_id = $2", id, connectionID)
	case before != nil && *before == *level:
		return nil
	default:
		_, err = tx.Exec(ctx, `INSERT INTO plotgres.people_group_access (group_id, connection_id, access) VALUES ($1, $2, $3)
			ON CONFLICT (group_id, connection_id) DO UPDATE SET access = excluded.access`, id, connectionID, *level)
	}
	if err != nil {
		return fmt.Errorf("change the access of a group: %w", err)
	}
	return recordAccess(ctx, tx, id, name, connection, before, level)
}

func record(ctx context.Context, tx pgx.Tx, action audit.Action, target *audit.Target, connection *audit.Named, changes ...audit.Change) error {
	return audit.Record(ctx, tx, audit.Event{Action: action, Actor: audit.CurrentUser(ctx), Target: target, Connection: connection, Changes: changes})
}

func recordAccess(ctx context.Context, tx pgx.Tx, id, name string, connection audit.Named, before, after *access.Level) error {
	return record(ctx, tx, audit.PeopleGroupAccessChanged, audit.Group(id, name), &connection, audit.Change{Field: "access", Old: (*string)(before), New: (*string)(after)})
}

func (s *Service) answer(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, status, body)
}

// done answers a change that has nothing to say.
func (s *Service) done(w http.ResponseWriter, r *http.Request, event, id string, err error, attrs ...slog.Attr) {
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	s.info(r, event, id, attrs...)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) info(r *http.Request, event, id string, attrs ...slog.Attr) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, slices.Concat(server.RequestAttrs(r.Context()),
		[]slog.Attr{slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("group_id", id)}, attrs)...)
}
