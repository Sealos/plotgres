package auth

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

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// maxMappings is for each provider. Microsoft is asked about 20 groups at a time.
	maxMappings = 200
	// maxGroupSessionHours is as long as any session.
	maxGroupSessionHours = int(sessionLifetime / time.Hour)
)

var (
	errGroupNotFound = &server.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "This group is not in the list any more."}
	errGroupTaken    = &server.APIError{Status: http.StatusConflict, Code: "group_taken", Message: "This group of the provider is in the list already. Change it there."}
	errTooManyGroups = &server.APIError{Status: http.StatusConflict, Code: "too_many_groups", Message: fmt.Sprintf("A provider can have at most %d groups here.", maxMappings)}
	errGroupProvider = server.Invalid("invalid_provider", "Choose a provider whose groups are read. The settings of the server decide which ones that are.")
	errGroupAccess   = server.Invalid("invalid_access", "Name each connection once, with the access view, explore or sql.")
	errGroupNothing  = server.Invalid("invalid_role", "Choose a role or the access to at least one connection.")
	errAdminGroups   = server.Invalid("administrators_not_allowed", "Groups of this provider may not make administrators. Whoever runs Plotgres can allow it with the setting that ends in ADMINISTRATORS_FROM_GROUPS.")
	errFixedRole     = &server.APIError{Status: http.StatusConflict, Code: "role_from_environment", Message: "An environment variable of the server gives this role, so it can be changed only there."}
	errSessionHours  = server.Invalid("invalid_session_hours", fmt.Sprintf("Choose 1 to %d hours, or no limit.", maxGroupSessionHours))
)

// mapping is what a group at a provider gives.
type mapping struct {
	ID       string       `json:"id"`
	Provider string       `json:"provider"`
	Group    string       `json:"group"`
	Role     *server.Role `json:"role"`
	// RoleFromEnvironment is whether only the settings of the server can change the role.
	RoleFromEnvironment bool `json:"role_from_environment"`
	// Members are the people in Plotgres who were in the group at their last sign-in.
	Members int            `json:"members"`
	Access  []mappedAccess `json:"access" db:"-"`
}

type mappedAccess struct {
	ConnectionID string       `json:"connection_id"`
	Name         string       `json:"name"`
	Access       access.Level `json:"access"`
}

const mappingColumns = `id::text, provider, group_name, role, role_from_environment,
	(SELECT count(DISTINCT i.user_id) FROM plotgres.identity_groups g JOIN plotgres.user_identities i ON i.id = g.identity_id WHERE g.mapping_id = m.id)::int`

// readMappings returns one mapping, or all if id is nil.
func readMappings(ctx context.Context, db rowsQuerier, id *string) ([]mapping, error) {
	rows, _ := db.Query(ctx, "SELECT "+mappingColumns+" FROM plotgres.group_mappings m WHERE $1::uuid IS NULL OR id = $1 ORDER BY provider, lower(group_name), group_name", id)
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[mapping])
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	places := map[string]int{}
	for i := range found {
		places[found[i].ID], found[i].Access = i, []mappedAccess{}
	}
	rows, _ = db.Query(ctx, `
		SELECT a.mapping_id::text, a.connection_id::text, c.name, a.access FROM plotgres.group_mapping_access a JOIN plotgres.connections c ON c.id = a.connection_id
		WHERE $1::uuid IS NULL OR a.mapping_id = $1 ORDER BY lower(c.name), c.id`, id)
	var (
		mappingID string
		one       mappedAccess
	)
	_, err = pgx.ForEachRow(rows, []any{&mappingID, &one.ConnectionID, &one.Name, &one.Access}, func() error {
		if i, known := places[mappingID]; known {
			found[i].Access = append(found[i].Access, one)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list the access of groups: %w", err)
	}
	return found, nil
}

func (s *Service) listMappings(w http.ResponseWriter, r *http.Request) {
	type groupProvider struct {
		providerBody
		// Source is the claim or the attribute that has the groups.
		Source string `json:"source"`
		// Identifiers is whether groups have identifiers in place of names.
		Identifiers bool `json:"identifiers"`
		// Administrators is whether groups may make administrators.
		Administrators bool `json:"administrators"`
	}
	type member struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	body := struct {
		Providers []groupProvider `json:"providers"`
		Groups    []mapping       `json:"groups"`
		// SessionHours is null if there is no limit but that of every session.
		SessionHours *int `json:"session_hours"`
		// Unread are people whose groups could not be read at their last sign-in, and Kept those
		// who are administrator only because nobody else could sign in as one.
		Unread []member `json:"unread"`
		Kept   []member `json:"kept"`
	}{Providers: []groupProvider{}}
	for _, p := range s.methods.Providers {
		if p.Groups.Source != "" {
			body.Providers = append(body.Providers, groupProvider{providerBody{p.ID, p.Name}, p.Groups.Source, p.Groups.Identifiers, p.Groups.Administrators})
		}
	}
	ctx := r.Context()
	err := store.InSnapshot(ctx, s.db, func(tx pgx.Tx) (err error) {
		if body.Groups, err = readMappings(ctx, tx, nil); err != nil {
			return err
		}
		for i := range body.Groups {
			body.Groups[i].RoleFromEnvironment = s.fixedRole(body.Groups[i])
		}
		if err := tx.QueryRow(ctx, "SELECT group_session_hours FROM plotgres.instance_settings").Scan(&body.SessionHours); err != nil {
			return err
		}
		const people = "SELECT u.id::text, u.name FROM plotgres.users u WHERE %s ORDER BY lower(u.name), u.id LIMIT 100"
		rows, _ := tx.Query(ctx, fmt.Sprintf(people, "EXISTS (SELECT FROM plotgres.user_identities i WHERE i.user_id = u.id AND i.groups_problem IS NOT NULL)"))
		if body.Unread, err = pgx.CollectRows(rows, pgx.RowToStructByPos[member]); err != nil {
			return err
		}
		rows, _ = tx.Query(ctx, fmt.Sprintf(people, "u.role_held = '"+heldAsLast+"'"))
		body.Kept, err = pgx.CollectRows(rows, pgx.RowToStructByPos[member])
		return err
	})
	if err != nil {
		s.fail(w, r, fmt.Errorf("list groups: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, body)
}

// getMapping also says who was in the group at their last sign-in.
func (s *Service) getMapping(w http.ResponseWriter, r *http.Request) {
	type member struct {
		ID     string      `json:"id"`
		Name   string      `json:"name"`
		Email  string      `json:"email"`
		Role   server.Role `json:"role"`
		Active bool        `json:"active"`
	}
	var body struct {
		mapping
		People []member `json:"people"`
	}
	ctx := r.Context()
	id, err := pathID(r, errGroupNotFound)
	if err == nil {
		err = store.InSnapshot(ctx, s.db, func(tx pgx.Tx) error {
			found, err := readMappings(ctx, tx, &id)
			if err != nil {
				return err
			}
			if len(found) == 0 {
				return errGroupNotFound
			}
			body.mapping = found[0]
			body.RoleFromEnvironment = s.fixedRole(found[0])
			rows, _ := tx.Query(ctx, `SELECT u.id::text, u.name, u.email, u.role, u.active FROM plotgres.users u
				WHERE EXISTS (SELECT FROM plotgres.identity_groups g JOIN plotgres.user_identities i ON i.id = g.identity_id WHERE g.mapping_id = $1 AND i.user_id = u.id)
				ORDER BY lower(u.name), u.email`, id)
			if body.People, err = pgx.CollectRows(rows, pgx.RowToStructByPos[member]); err != nil {
				return fmt.Errorf("list the people of a group: %w", err)
			}
			return nil
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, body)
}

type mappingInput struct {
	Role   *server.Role `json:"role"`
	Access []struct {
		ConnectionID string       `json:"connection_id"`
		Access       access.Level `json:"access"`
	} `json:"access"`
}

// check returns the levels by connection.
func (in mappingInput) check() (map[string]access.Level, error) {
	levels := map[string]access.Level{}
	for _, one := range in.Access {
		id, err := access.ParseID(one.ConnectionID)
		if err != nil || !one.Access.Allows(access.View) || levels[id] != "" {
			return nil, errGroupAccess
		}
		levels[id] = one.Access
	}
	if in.Role != nil {
		return levels, checkRole(*in.Role)
	}
	if len(levels) == 0 {
		return nil, errGroupNothing
	}
	return levels, nil
}

// checkMappedRole refuses a role that groups of the provider may not give now.
func (s *Service) checkMappedRole(p *Provider, role *server.Role) error {
	if role != nil && *role == server.RoleAdministrator && (p == nil || !p.Groups.Administrators) {
		return errAdminGroups
	}
	return nil
}

func (s *Service) createMapping(w http.ResponseWriter, r *http.Request) {
	var in struct {
		mappingInput
		Provider string `json:"provider"`
		Group    string `json:"group"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	created, err := func() (created mapping, err error) {
		levels, err := in.check()
		if err != nil {
			return mapping{}, err
		}
		p := s.methods.withGroups(in.Provider)
		if p == nil {
			return mapping{}, errGroupProvider
		}
		if err := p.Groups.CheckGroup(in.Group); err != nil {
			message := err.Error()
			return mapping{}, server.Invalid("invalid_group", strings.ToUpper(message[:1])+message[1:]+".")
		}
		if err := s.checkMappedRole(p, in.Role); err != nil {
			return mapping{}, err
		}
		ctx := r.Context()
		err = s.asAdministrator(r, func(tx pgx.Tx, _ []string) error {
			var (
				id    string
				count int
			)
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM plotgres.group_mappings WHERE provider = $1", p.ID).Scan(&count); err != nil {
				return err
			}
			if count >= maxMappings {
				return errTooManyGroups
			}
			err := tx.QueryRow(ctx, "INSERT INTO plotgres.group_mappings (provider, group_name, role) VALUES ($1, $2, $3) RETURNING id::text", p.ID, in.Group, in.Role).Scan(&id)
			if pgErr := new(pgconn.PgError); errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return errGroupTaken
			}
			if err != nil {
				return fmt.Errorf("add a group: %w", err)
			}
			event := audit.Event{Action: audit.GroupMappingCreated, Actor: audit.CurrentUser(ctx), Target: audit.Group(id, in.Group), Changes: []audit.Change{{Field: "provider", New: &p.Name}}}
			if in.Role != nil {
				event.Changes = append(event.Changes, audit.Change{Field: "role", New: (*string)(in.Role)})
			}
			if err := audit.Record(ctx, tx, event); err != nil {
				return err
			}
			created, err = writeMappedAccess(ctx, tx, mapping{ID: id, Group: in.Group}, levels)
			return err
		})
		return created, err
	}()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "group added", actor(r), slog.String("mapping_id", created.ID))
	server.WriteJSON(w, http.StatusCreated, created)
}

// writeMappedAccess makes the levels of a group those that are given, records what changes, and
// returns the group as it is then.
func writeMappedAccess(ctx context.Context, tx pgx.Tx, before mapping, levels map[string]access.Level) (after mapping, err error) {
	record := func(id, name string, old, current *access.Level) error {
		return audit.Record(ctx, tx, audit.Event{
			Action: audit.GroupMappingChanged, Actor: audit.CurrentUser(ctx), Target: audit.Group(before.ID, before.Group), Connection: &audit.Named{ID: id, Name: name},
			Changes: []audit.Change{{Field: "access", Old: (*string)(old), New: (*string)(current)}},
		})
	}
	known := map[string]access.Level{}
	for _, one := range before.Access {
		known[one.ConnectionID] = one.Access
		if levels[one.ConnectionID] != "" {
			continue
		}
		if _, err := tx.Exec(ctx, "DELETE FROM plotgres.group_mapping_access WHERE mapping_id = $1 AND connection_id = $2", before.ID, one.ConnectionID); err != nil {
			return mapping{}, fmt.Errorf("take the access from a group: %w", err)
		}
		if err := record(one.ConnectionID, one.Name, &one.Access, nil); err != nil {
			return mapping{}, err
		}
	}
	ids := make([]string, 0, len(levels))
	for id := range levels {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		level := levels[id]
		if known[id] == level {
			continue
		}
		var name string
		err := tx.QueryRow(ctx, "SELECT name FROM plotgres.connections WHERE id = $1 FOR KEY SHARE", id).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return mapping{}, access.ErrNotFound
		}
		if err == nil {
			_, err = tx.Exec(ctx, `INSERT INTO plotgres.group_mapping_access (mapping_id, connection_id, access) VALUES ($1, $2, $3)
				ON CONFLICT (mapping_id, connection_id) DO UPDATE SET access = excluded.access`, before.ID, id, level)
		}
		if err != nil {
			return mapping{}, fmt.Errorf("give access to a group: %w", err)
		}
		var old *access.Level
		if known[id] != "" {
			value := known[id]
			old = &value
		}
		if err := record(id, name, old, &level); err != nil {
			return mapping{}, err
		}
	}
	found, err := readMappings(ctx, tx, &before.ID)
	if err != nil || len(found) == 0 {
		return mapping{}, errors.Join(err, errGroupNotFound)
	}
	return found[0], nil
}

// fixedRole is whether only the environment can change the role of a group. While the groups of the
// provider are not read, the environment says nothing about it.
func (s *Service) fixedRole(m mapping) bool {
	return m.RoleFromEnvironment && s.methods.withGroups(m.Provider) != nil
}

// lockMapping returns a group and the people whose role can depend on it: those who are in it, and
// those for whom it is only held.
func (s *Service) lockMapping(ctx context.Context, tx pgx.Tx, id string) (mapping, []string, error) {
	tag, err := tx.Exec(ctx, "SELECT FROM plotgres.group_mappings WHERE id = $1 FOR UPDATE", id)
	if err != nil {
		return mapping{}, nil, fmt.Errorf("lock a group: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return mapping{}, nil, errGroupNotFound
	}
	found, err := readMappings(ctx, tx, &id)
	if err != nil {
		return mapping{}, nil, err
	}
	found[0].RoleFromEnvironment = s.fixedRole(found[0])
	rows, _ := tx.Query(ctx, `
		SELECT i.user_id::text FROM plotgres.identity_groups g JOIN plotgres.user_identities i ON i.id = g.identity_id WHERE g.mapping_id = $1
		UNION SELECT user_id::text FROM plotgres.role_holds WHERE mapping_id = $1`, id)
	members, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return mapping{}, nil, fmt.Errorf("find the people of a group: %w", err)
	}
	return found[0], members, nil
}

// updateMapping replaces what a group gives. It applies at once to those who were in the group
// at their last sign-in.
func (s *Service) updateMapping(w http.ResponseWriter, r *http.Request) {
	var in mappingInput
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var changed mapping
	ctx := r.Context()
	id, err := pathID(r, errGroupNotFound)
	var levels map[string]access.Level
	if err == nil {
		levels, err = in.check()
	}
	if err == nil {
		err = s.asAdministrator(r, func(tx pgx.Tx, _ []string) error {
			before, members, err := s.lockMapping(ctx, tx, id)
			if err != nil {
				return err
			}
			if !same(before.Role, in.Role) {
				if before.RoleFromEnvironment {
					return errFixedRole
				}
				if err := s.checkMappedRole(s.methods.withGroups(before.Provider), in.Role); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, "UPDATE plotgres.group_mappings SET role = $2, role_from_environment = false WHERE id = $1", id, in.Role); err != nil {
					return fmt.Errorf("change the role of a group: %w", err)
				}
				err := audit.Record(ctx, tx, audit.Event{
					Action: audit.GroupMappingChanged, Actor: audit.CurrentUser(ctx), Target: audit.Group(id, before.Group),
					Changes: []audit.Change{{Field: "role", Old: (*string)(before.Role), New: (*string)(in.Role)}},
				})
				if err != nil {
					return err
				}
			}
			changed, err = writeMappedAccess(ctx, tx, before, levels)
			changed.RoleFromEnvironment = s.fixedRole(changed)
			if err != nil || same(before.Role, in.Role) {
				return err
			}
			return s.settleRoles(ctx, tx, members, true, recordBy(ctx, tx))
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "group changed", actor(r), slog.String("mapping_id", id))
	server.WriteJSON(w, http.StatusOK, changed)
}

func (s *Service) deleteMapping(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := pathID(r, errGroupNotFound)
	if err == nil {
		err = s.asAdministrator(r, func(tx pgx.Tx, _ []string) error {
			before, members, err := s.lockMapping(ctx, tx, id)
			if err != nil {
				return err
			}
			if before.RoleFromEnvironment {
				return errFixedRole
			}
			if _, err := writeMappedAccess(ctx, tx, before, nil); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "DELETE FROM plotgres.group_mappings WHERE id = $1", id); err != nil {
				return fmt.Errorf("remove a group: %w", err)
			}
			event := audit.Event{Action: audit.GroupMappingDeleted, Actor: audit.CurrentUser(ctx), Target: audit.Group(id, before.Group), Changes: []audit.Change{{Field: "provider", Old: s.methods.providerName(before.Provider)}}}
			if before.Role != nil {
				event.Changes = append(event.Changes, audit.Change{Field: "role", Old: (*string)(before.Role)})
			}
			if err := audit.Record(ctx, tx, event); err != nil {
				return err
			}
			return s.settleRoles(ctx, tx, members, true, recordBy(ctx, tx))
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "group removed", actor(r), slog.String("mapping_id", id))
	w.WriteHeader(http.StatusNoContent)
}

// putGroupSettings sets after how long people whose access comes from groups sign in again. A
// shorter time applies at once, also to the one who sets it.
func (s *Service) putGroupSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SessionHours *int `json:"session_hours"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	var err error
	if in.SessionHours != nil && (*in.SessionHours < 1 || *in.SessionHours > maxGroupSessionHours) {
		err = errSessionHours
	}
	if err == nil {
		err = s.asAdministrator(r, func(tx pgx.Tx, _ []string) error {
			var before *int
			if err := tx.QueryRow(ctx, "SELECT group_session_hours FROM plotgres.instance_settings FOR UPDATE").Scan(&before); err != nil {
				return fmt.Errorf("read the settings for groups: %w", err)
			}
			if same(before, in.SessionHours) {
				return nil
			}
			if _, err := tx.Exec(ctx, "UPDATE plotgres.instance_settings SET group_session_hours = $1", in.SessionHours); err != nil {
				return fmt.Errorf("change the settings for groups: %w", err)
			}
			if err := limitSessions(ctx, tx, nil); err != nil {
				return err
			}
			text := func(hours *int) *string {
				if hours == nil {
					return nil
				}
				value := fmt.Sprint(*hours)
				return &value
			}
			return audit.Record(ctx, tx, audit.Event{Action: audit.GroupSettingsChanged, Actor: audit.CurrentUser(ctx),
				Changes: []audit.Change{{Field: "group_session_hours", Old: text(before), New: text(in.SessionHours)}}})
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "settings for groups changed", actor(r))
	w.WriteHeader(http.StatusNoContent)
}
