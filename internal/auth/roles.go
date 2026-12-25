package auth

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
)

// heldAsLast is why the last administrator keeps the role. The other reasons are the
// identifiers of providers.
const heldAsLast = "last_administrator"

// The states of an account that exists only because of a group.
const (
	groupAccountActive = "active"
	groupAccountEnded  = "ended"
)

var roleOrder = []server.Role{server.RoleViewer, server.RoleEditor, server.RoleAdministrator}

func rank(role server.Role) int { return slices.Index(roleOrder, role) }

// roleGroup is a group that a person is in, and which gives a role.
type roleGroup struct {
	Provider string      `json:"provider"`
	Group    string      `json:"group"`
	Role     server.Role `json:"-"`
}

// standing is what a user may do in general, and why.
type standing struct {
	ID, Name string
	Role     server.Role
	// ByHand is nil if Role is the one that an administrator gave.
	ByHand *server.Role
	Held   *string
	Active bool
	// GroupAccount is nil if an administrator, or the default role of a provider, decided that
	// there is an account.
	GroupAccount *string
}

// after returns the standing that follows from the groups: the highest role that one gives, or
// nil, and the one that is only held, see roleHolds. The second can never give more than
// the role by hand.
func (u standing) after(by, hold *roleGroup) standing {
	byHand := u.Role
	if u.ByHand != nil {
		byHand = *u.ByHand
	}
	next := u
	switch {
	case by != nil:
		next.Role, next.ByHand, next.Held = by.Role, &byHand, nil
		if u.GroupAccount != nil && *u.GroupAccount == groupAccountEnded {
			active := groupAccountActive
			next.Active, next.GroupAccount = true, &active
		}
	case u.GroupAccount != nil && *u.GroupAccount == groupAccountActive:
		next.Role, next.ByHand, next.Held = byHand, nil, nil
		if u.Active { // Otherwise an administrator deactivated them, which no group ends.
			ended := groupAccountEnded
			next.Active, next.GroupAccount = false, &ended
		}
	case hold != nil && rank(hold.Role) < rank(byHand):
		next.Role, next.ByHand, next.Held = hold.Role, &byHand, &hold.Provider
	default:
		next.Role, next.ByHand, next.Held = byHand, nil, nil
	}
	return next
}

func (u standing) administers() bool { return u.Active && u.Role == server.RoleAdministrator }

// lockAdministrators makes changes to who is one run one after the other. It comes before the
// lock of any other user, and after lockIdentities.
func lockAdministrators(ctx context.Context, tx pgx.Tx) ([]string, error) {
	rows, _ := tx.Query(ctx, "SELECT id FROM plotgres.users WHERE role = 'administrator' AND active ORDER BY id FOR UPDATE")
	locked, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("lock administrators: %w", err)
	}
	return locked, nil
}

// settleRoles gives the users with these identifiers the role that their groups decide, or the
// one by hand if none does. The transaction must have called lockAdministrators. If the last
// administrator would lose the role, they keep it, or that is an error: refuse is for changes
// that somebody can take back.
func (s *Service) settleRoles(ctx context.Context, tx pgx.Tx, users []string, refuse bool, record recorder) error {
	rows, _ := tx.Query(ctx, `
		SELECT id::text, name, role, role_by_hand, role_held, active, group_account FROM plotgres.users
		WHERE id = ANY ($1) ORDER BY created_at DESC, id FOR UPDATE`, users)
	people, err := pgx.CollectRows(rows, pgx.RowToStructByPos[standing])
	if err != nil {
		return fmt.Errorf("read roles: %w", err)
	}
	groups, err := s.roleGroups(ctx, tx, users)
	if err != nil {
		return err
	}
	holds, err := s.roleHolds(ctx, tx, users)
	if err != nil {
		return err
	}
	for _, before := range people {
		by := first(groups[before.ID])
		if err := s.settleRole(ctx, tx, before, before.after(by, holds[before.ID]), by, refuse, record); err != nil {
			return err
		}
	}
	return nil
}

// roleGroups returns the groups of users that give a role, the highest first.
func (s *Service) roleGroups(ctx context.Context, db rowsQuerier, users []string) (map[string][]roleGroup, error) {
	rows, _ := db.Query(ctx, `
		SELECT i.user_id::text, m.provider, m.group_name, m.role
		FROM plotgres.user_identities i JOIN plotgres.identity_groups g ON g.identity_id = i.id JOIN plotgres.group_mappings m ON m.id = g.mapping_id
		WHERE m.role IS NOT NULL AND ($1::uuid[] IS NULL OR i.user_id = ANY ($1)) ORDER BY m.provider, m.group_name`, users)
	found := map[string][]roleGroup{}
	var (
		user string
		one  roleGroup
	)
	_, err := pgx.ForEachRow(rows, []any{&user, &one.Provider, &one.Group, &one.Role}, func() error {
		if s.methods.groupsGive(one.Provider, one.Role) {
			found[user] = append(found[user], one)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find the groups that give a role: %w", err)
	}
	for _, groups := range found {
		slices.SortStableFunc(groups, func(a, b roleGroup) int { return rank(b.Role) - rank(a.Role) })
	}
	return found, nil
}

func first(groups []roleGroup) *roleGroup {
	if len(groups) == 0 {
		return nil
	}
	return &groups[0]
}

// roleHolds returns what limits the role of users although no group gives it now: groups that
// ended without a word of the provider, and those that only another instance reads, which has
// other settings. Within one identity, the highest role counts, as it did while the groups gave
// it. Of several identities, the lowest one does: the role was never confirmed for all of them, and
// must not get higher by that.
func (s *Service) roleHolds(ctx context.Context, db rowsQuerier, users []string) (map[string]*roleGroup, error) {
	rows, _ := db.Query(ctx, `
		SELECT held.user_id::text, held.issuer, held.subject, m.provider, m.group_name, m.role
		FROM (
			SELECT user_id, issuer, subject, mapping_id, false AS unread FROM plotgres.role_holds
			UNION ALL SELECT i.user_id, i.issuer, i.subject, g.mapping_id, true FROM plotgres.user_identities i JOIN plotgres.identity_groups g ON g.identity_id = i.id) held
		JOIN plotgres.group_mappings m ON m.id = held.mapping_id
		WHERE m.role IS NOT NULL AND ($1::uuid[] IS NULL OR held.user_id = ANY ($1)) AND (NOT held.unread OR m.provider <> ALL ($2::text[]))
		ORDER BY m.provider, m.group_name, held.issuer, held.subject`, users, s.methods.providersWithGroups())
	type identity struct{ user, issuer, subject string }
	var (
		of    identity
		one   roleGroup
		order []identity
	)
	highest := map[identity]roleGroup{}
	_, err := pgx.ForEachRow(rows, []any{&of.user, &of.issuer, &of.subject, &one.Provider, &one.Group, &one.Role}, func() error {
		// Without the setting, a group makes nobody administrator, so it did not raise the role.
		if one.Role == server.RoleAdministrator && !s.methods.groupsGive(one.Provider, one.Role) {
			return nil
		}
		before, known := highest[of]
		if !known {
			order = append(order, of)
		}
		if !known || rank(one.Role) > rank(before.Role) {
			highest[of] = one
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find the roles that are held: %w", err)
	}
	found := map[string]*roleGroup{}
	for _, of := range order {
		hold := highest[of]
		if lowest := found[of.user]; lowest == nil || rank(hold.Role) < rank(lowest.Role) {
			found[of.user] = &hold
		}
	}
	return found, nil
}

func (s *Service) settleRole(ctx context.Context, tx pgx.Tx, before, after standing, by *roleGroup, refuse bool, record recorder) error {
	kept := false
	if before.administers() && !after.administers() {
		able, err := s.administratorsWhoCanSignIn(ctx, tx)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(able, func(id string) bool { return id != before.ID }) {
			// Whoever is kept already loses nothing by this change, so there is nothing to refuse.
			if refuse && (before.Held == nil || *before.Held != heldAsLast) {
				return errLastAdministrator
			}
			byHand, reason := before.Role, heldAsLast
			if before.ByHand != nil {
				byHand = *before.ByHand
			}
			after = before
			after.ByHand, after.Held, kept = &byHand, &reason, true
		}
	}
	if same(before.ByHand, after.ByHand) && same(before.Held, after.Held) && same(before.GroupAccount, after.GroupAccount) &&
		before.Role == after.Role && before.Active == after.Active {
		return nil
	}
	_, err := tx.Exec(ctx, "UPDATE plotgres.users SET role = $2, role_by_hand = $3, role_held = $4, active = $5, group_account = $6 WHERE id = $1",
		after.ID, after.Role, after.ByHand, after.Held, after.Active, after.GroupAccount)
	if err != nil {
		return fmt.Errorf("change the role because of groups: %w", err)
	}
	if err := endBrokenLooks(ctx, tx, after.ID); err != nil {
		return err
	}
	var because []audit.Change
	if by != nil {
		because = []audit.Change{{Field: "group", New: &by.Group}, {Field: "provider", New: s.methods.providerName(by.Provider)}}
	}
	if before.Role != after.Role {
		// Whoever has a link got it for the role of that time.
		if err := deletePasswordLinks(ctx, tx, after.ID); err != nil {
			return err
		}
		changes := append([]audit.Change{audit.Changed("role", string(before.Role), string(after.Role))}, because...)
		if err := record(before.ID, before.Name, audit.GroupRoleChanged, changes...); err != nil {
			return err
		}
	}
	switch {
	case before.Active && !after.Active:
		if err := revokeAccess(ctx, tx, after.ID); err != nil {
			return err
		}
		return record(before.ID, before.Name, audit.GroupAccountEnded)
	case !before.Active && after.Active:
		return record(before.ID, before.Name, audit.GroupAccountReturned, because...)
	case after.Held != nil && !same(before.Held, after.Held):
		if kept {
			s.logger.LogAttrs(ctx, slog.LevelWarn, "the last administrator keeps the role, although no group gives it any more. Make someone else an administrator",
				append(server.RequestAttrs(ctx), slog.String("user_id", after.ID))...)
		}
		role := string(after.Role)
		return record(before.ID, before.Name, audit.GroupRoleKept, audit.Change{Field: "role", New: &role})
	}
	return nil
}

func same[T comparable](a, b *T) bool { return a == b || a != nil && b != nil && *a == *b }

// recorder records what happened to a user because of their groups.
type recorder func(id, name string, action audit.Action, changes ...audit.Change) error

// recordBy is for what the current user causes, who can be the person.
func recordBy(ctx context.Context, tx pgx.Tx) recorder {
	return func(id, name string, action audit.Action, changes ...audit.Change) error {
		return recordOn(ctx, tx, action, id, name, changes...)
	}
}

// recordByThem is for a sign-in, where the person is the one who acts.
func recordByThem(ctx context.Context, tx pgx.Tx) recorder {
	return func(id, name string, action audit.Action, changes ...audit.Change) error {
		return audit.Record(ctx, tx, audit.Event{Action: action, Actor: &audit.Named{ID: id, Name: name}, Changes: changes})
	}
}

// recordByNobody is for what follows from the settings of the server.
func recordByNobody(ctx context.Context, tx pgx.Tx) recorder {
	return func(id, name string, action audit.Action, changes ...audit.Change) error {
		return audit.Record(ctx, tx, audit.Event{Action: action, Target: audit.User(id, name), Changes: changes})
	}
}
