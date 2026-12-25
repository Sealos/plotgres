package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// MaxGroups is how many groups of one person are looked at.
const MaxGroups = 5000

// Groups are those of a person, as their provider says at a sign-in.
type Groups struct {
	// At is when the provider said it, by its own clock.
	At time.Time
	// Names are compared exactly with those that are mapped. Every other one is forgotten.
	Names []string
	// Partial is set if the provider was asked only about those that are mapped. Then nobody knows
	// how many there are.
	Partial bool
	// Problem says why the groups are not known. Then the person keeps what they had: nobody
	// guesses. A provider that names none has no problem, because that is how many of them say
	// that the person is in no group.
	Problem GroupProblem
}

// GroupProblem is why the groups of a person are not known. The values are stored.
type GroupProblem string

// These have words in web/src/groups/ofUser.ts.
const (
	GroupsUnreadable  GroupProblem = "unreadable"   // Not a list of texts.
	GroupsTooMany     GroupProblem = "too_many"     // More than MaxGroups.
	GroupsNotSent     GroupProblem = "not_sent"     // The provider only says that there are some.
	GroupsUnavailable GroupProblem = "not_answered" // It was asked for them and did not answer.
	GroupsOutdated    GroupProblem = "outdated"     // The answer is older than one that was used before.
)

// groupsGive reports whether groups of a provider can give a role with the current settings.
func (m Methods) groupsGive(providerID string, role server.Role) bool {
	p := m.withGroups(providerID)
	return p != nil && (role != server.RoleAdministrator || p.Groups.Administrators)
}

// withGroups returns nil if the groups of this provider are not read.
func (m Methods) withGroups(providerID string) *Provider {
	for i := range m.Providers {
		if m.Providers[i].ID == providerID && m.Providers[i].Groups.Source != "" {
			return &m.Providers[i]
		}
	}
	return nil
}

func (m Methods) readGroups() bool { return len(m.providersWithGroups()) > 0 }

// providersWithGroups returns the identifiers of the providers whose groups are read.
func (m Methods) providersWithGroups() []string {
	ids := []string{}
	for _, p := range m.Providers {
		if p.Groups.Source != "" {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// groupsMatter reports whether anyone can have something from groups, or something that is left of
// them. Another instance can read them although this one does not.
func (s *Service) groupsMatter(ctx context.Context, tx pgx.Tx) (used bool, err error) {
	if s.methods.readGroups() {
		return true, nil
	}
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM plotgres.group_mappings) OR EXISTS (SELECT FROM plotgres.users WHERE role_held IS NOT NULL OR groups_confirmed_at IS NOT NULL)
		OR EXISTS (SELECT FROM plotgres.user_identities WHERE groups_problem IS NOT NULL)`).Scan(&used)
	if err != nil {
		return false, fmt.Errorf("find out whether groups are used: %w", err)
	}
	return used, nil
}

// providerName is for people. A provider that is not configured any more has only its identifier.
func (m Methods) providerName(id string) *string {
	for i := range m.Providers {
		if m.Providers[i].ID == id {
			return &m.Providers[i].Name
		}
	}
	return &id
}

// mappedGroup is a group that gives something.
type mappedGroup struct {
	ID, Name string
	Role     *server.Role
}

// MappedGroups returns the names of all groups of a provider that give something.
func (s *Service) MappedGroups(ctx context.Context, providerID string) ([]string, error) {
	mapped, err := mappedGroups(ctx, s.db, providerID)
	names := make([]string, len(mapped))
	for i, group := range mapped {
		names[i] = group.Name
	}
	return names, err
}

func mappedGroups(ctx context.Context, db rowsQuerier, providerID string) ([]mappedGroup, error) {
	rows, _ := db.Query(ctx, "SELECT id::text, group_name, role FROM plotgres.group_mappings WHERE provider = $1 ORDER BY group_name", providerID)
	mapped, err := pgx.CollectRows(rows, pgx.RowToStructByPos[mappedGroup])
	if err != nil {
		return nil, fmt.Errorf("find the groups that are mapped: %w", err)
	}
	return mapped, nil
}

// matching returns the mapped groups that a person is in.
func (s *Service) matching(ctx context.Context, tx pgx.Tx, providerID string, groups *Groups) ([]mappedGroup, error) {
	if groups == nil || groups.Problem != "" || len(groups.Names) == 0 {
		return nil, nil
	}
	mapped, err := mappedGroups(ctx, tx, providerID)
	names := make(map[string]bool, len(groups.Names))
	for _, name := range groups.Names {
		names[name] = true
	}
	return slices.DeleteFunc(mapped, func(m mappedGroup) bool { return !names[m.Name] }), err
}

// groupsGiveRole reports whether a new person gets a role from their groups.
func (s *Service) groupsGiveRole(ctx context.Context, tx pgx.Tx, person Person) (bool, error) {
	groups, err := s.matching(ctx, tx, person.ProviderID, person.Groups)
	return slices.ContainsFunc(groups, func(m mappedGroup) bool { return m.Role != nil && s.methods.groupsGive(person.ProviderID, *m.Role) }), err
}

// occasion is when groups are applied.
type occasion bool

const (
	// signsIn ends what this sign-in does not confirm.
	signsIn occasion = true
	// connects is for someone who is signed in already, and adds a provider.
	connects occasion = false
)

// applyGroups gives a person what their groups give, and takes what those gave that they are
// not in any more. What comes from groups lasts only as long as sign-ins confirm it, so a sign-in
// with a password, for which the person is empty, or through another provider ends it. The
// transaction has called lockAdministrators and then locked the user, and before both
// lockIdentities if there is a person. It reports whether they still have an account.
func (s *Service) applyGroups(ctx context.Context, tx pgx.Tx, user *accountBody, person Person, when occasion) (active bool, err error) {
	record := recordByThem(ctx, tx)
	if person.Groups != nil {
		if err := s.readGroupsOf(ctx, tx, user, person, record); err != nil {
			return false, err
		}
	}
	if when == signsIn {
		if err := s.endOtherGroups(ctx, tx, user, person, record); err != nil {
			return false, err
		}
	}
	if err := s.endOldGroups(ctx, tx, user.ID, user.Name, record); err != nil {
		return false, err
	}
	// Only a sign-in takes the mark away, see access.TokenPausesAt.
	_, err = tx.Exec(ctx, "UPDATE plotgres.users u SET groups_confirmed_at = coalesce("+access.GroupsConfirmedAt+", CASE WHEN NOT $2 THEN u.groups_confirmed_at END) WHERE u.id = $1", user.ID, bool(when))
	if err != nil {
		return false, fmt.Errorf("note whether something comes from groups: %w", err)
	}
	if err := s.settleRoles(ctx, tx, []string{user.ID}, false, record); err != nil {
		return false, err
	}
	if err := tx.QueryRow(ctx, "SELECT role, active FROM plotgres.users WHERE id = $1", user.ID).Scan(&user.Role, &active); err != nil {
		return false, fmt.Errorf("read the role: %w", err)
	}
	return active, nil
}

// endWithPassword is applyGroups for a sign-in with a password, which confirms no group. It notes for
// which identities the person lost something by it, so that their account can say why.
func (s *Service) endWithPassword(ctx context.Context, tx pgx.Tx, user *accountBody) (active bool, err error) {
	rows, _ := tx.Query(ctx, `SELECT i.id::text FROM plotgres.user_identities i
		WHERE i.user_id = $1 AND EXISTS (SELECT FROM plotgres.identity_groups g WHERE g.identity_id = i.id)`, user.ID)
	ending, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return false, fmt.Errorf("find what a password ends: %w", err)
	}
	present := server.User{ID: user.ID}
	if err := tx.QueryRow(ctx, "SELECT role FROM plotgres.users WHERE id = $1", user.ID).Scan(&present.Role); err != nil {
		return false, fmt.Errorf("read the role: %w", err)
	}
	before, err := access.All(ctx, tx, present)
	if err != nil {
		return false, err
	}
	if active, err = s.applyGroups(ctx, tx, user, Person{}, signsIn); err != nil || len(ending) == 0 {
		return active, err
	}
	after, err := access.All(ctx, tx, server.User{ID: user.ID, Role: user.Role})
	if err != nil {
		return false, err
	}
	lost := rank(user.Role) < rank(present.Role)
	for connection, level := range before {
		lost = lost || !after.Of(connection).Allows(level)
	}
	if !lost {
		return active, nil
	}
	if _, err := tx.Exec(ctx, "UPDATE plotgres.user_identities SET groups_ended_by_password = true WHERE id = ANY ($1)", ending); err != nil {
		return false, fmt.Errorf("note what a password ended: %w", err)
	}
	return active, nil
}

// readGroupsOf stores in which mapped groups a person is. If they are not known, it notes why.
func (s *Service) readGroupsOf(ctx context.Context, tx pgx.Tx, user *accountBody, person Person, record recorder) error {
	groups := person.Groups
	var (
		identity string
		last     *time.Time
	)
	err := tx.QueryRow(ctx, "SELECT id::text, groups_read_at FROM plotgres.user_identities WHERE issuer = $1 AND subject = $2 AND user_id = $3",
		person.Issuer, person.Subject, user.ID).Scan(&identity, &last)
	if err != nil {
		return fmt.Errorf("find the identity: %w", err)
	}
	attrs := append(server.RequestAttrs(ctx), slog.String("provider", person.ProviderID), slog.String("user_id", user.ID))
	if groups.Problem != "" {
		s.logger.LogAttrs(ctx, slog.LevelWarn, "the groups of a person could not be read, so they keep what the groups gave them before",
			append(attrs, slog.String("reason", string(groups.Problem)))...)
		return noteProblem(ctx, tx, identity, groups.Problem)
	}
	// Whole seconds, as in a token. The clock of the provider can be ahead of this one.
	at := groups.At
	if now := time.Now(); at.IsZero() || at.After(now) {
		at = now
	}
	at = at.Truncate(time.Second)
	if last != nil && at.Before(*last) {
		// Someone can hold an answer back while they sign in with a newer one, or two arrive in
		// the wrong order.
		s.logger.LogAttrs(ctx, slog.LevelWarn, "the groups of a person were left out, because newer ones are known", attrs...)
		return noteProblem(ctx, tx, identity, GroupsOutdated)
	}
	matching, err := s.matching(ctx, tx, person.ProviderID, groups)
	if err != nil {
		return err
	}
	ids := make([]string, len(matching))
	for i, group := range matching {
		ids[i] = group.ID
	}
	if err := s.endGroups(ctx, tx, user.ID, user.Name, record, "g.identity_id = $1 AND g.mapping_id <> ALL ($2::uuid[])", identity, ids); err != nil {
		return err
	}
	// Now it is known whether they left what was held.
	_, err = tx.Exec(ctx, "DELETE FROM plotgres.role_holds WHERE user_id = $1 AND issuer = $2 AND subject = $3", user.ID, person.Issuer, person.Subject)
	if err != nil {
		return fmt.Errorf("end holds: %w", err)
	}
	rows, _ := tx.Query(ctx, `INSERT INTO plotgres.identity_groups (identity_id, mapping_id) SELECT $1, unnest($2::uuid[])
		ON CONFLICT DO NOTHING RETURNING mapping_id::text`, identity, ids)
	added, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("store the groups: %w", err)
	}
	for _, group := range matching {
		if slices.Contains(added, group.ID) {
			err := record(user.ID, user.Name, audit.GroupJoined, audit.Change{Field: "group", New: &group.Name}, audit.Change{Field: "provider", New: s.methods.providerName(person.ProviderID)})
			if err != nil {
				return err
			}
		}
	}
	var count *int
	if !groups.Partial {
		all := len(groups.Names)
		count = &all
	}
	_, err = tx.Exec(ctx, "UPDATE plotgres.user_identities SET groups_read_at = $2, group_count = $3, groups_problem = NULL, groups_ended_by_password = false WHERE id = $1", identity, at, count)
	if err != nil {
		return fmt.Errorf("note when the groups were read: %w", err)
	}
	s.logger.LogAttrs(ctx, slog.LevelInfo, "groups read", append(attrs, slog.Int("groups", len(groups.Names)), slog.Int("mapped", len(matching)))...)
	return nil
}

func noteProblem(ctx context.Context, tx pgx.Tx, identity string, problem GroupProblem) error {
	if _, err := tx.Exec(ctx, "UPDATE plotgres.user_identities SET groups_problem = $2 WHERE id = $1", identity, problem); err != nil {
		return fmt.Errorf("note why the groups are not known: %w", err)
	}
	return nil
}

// endGroups takes a person out of the groups g that fit the condition. The caller settles the role.
func (s *Service) endGroups(ctx context.Context, tx pgx.Tx, id, name string, record recorder, condition string, args ...any) error {
	rows, _ := tx.Query(ctx, "DELETE FROM plotgres.identity_groups g USING plotgres.group_mappings m WHERE m.id = g.mapping_id AND "+condition+
		" RETURNING m.provider, m.group_name", args...)
	ended, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ Provider, Group string }])
	if err != nil {
		return fmt.Errorf("end groups: %w", err)
	}
	for _, one := range ended {
		if err := record(id, name, audit.GroupLeft, audit.Change{Field: "group", Old: &one.Group}, audit.Change{Field: "provider", Old: s.methods.providerName(one.Provider)}); err != nil {
			return err
		}
	}
	return nil
}

// endUnconfirmed is endGroups for those of an identity that end although the provider did not
// say that the person left them. That must never give anyone a higher role, so it notes them
// in role_holds. With a provider, it ends only those of that one.
func (s *Service) endUnconfirmed(ctx context.Context, tx pgx.Tx, id, name, identity string, provider *string, record recorder) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO plotgres.role_holds (user_id, issuer, subject, mapping_id)
		SELECT i.user_id, i.issuer, i.subject, m.id FROM plotgres.user_identities i JOIN plotgres.identity_groups g ON g.identity_id = i.id
		JOIN plotgres.group_mappings m ON m.id = g.mapping_id WHERE i.id = $1 AND i.user_id = $2 AND ($3::text IS NULL OR m.provider = $3) AND m.role IS NOT NULL
		ON CONFLICT DO NOTHING`, identity, id, provider)
	if err != nil {
		return fmt.Errorf("hold a role: %w", err)
	}
	return s.endGroups(ctx, tx, id, name, record, "g.identity_id = (SELECT i.id FROM plotgres.user_identities i WHERE i.id = $1 AND i.user_id = $2) AND ($3::text IS NULL OR m.provider = $3)", identity, id, provider)
}

// endOtherGroups ends what the sign-in of a person does not confirm: everything, except for what
// comes from the identity that they used, if its groups are read. If those are not known, they stay.
func (s *Service) endOtherGroups(ctx context.Context, tx pgx.Tx, user *accountBody, person Person, record recorder) error {
	rows, _ := tx.Query(ctx, `SELECT i.id::text FROM plotgres.user_identities i
		WHERE i.user_id = $1 AND NOT ($2 AND i.issuer = $3 AND i.subject = $4) AND EXISTS (SELECT FROM plotgres.identity_groups g WHERE g.identity_id = i.id)
		ORDER BY i.id`, user.ID, person.Groups != nil, person.Issuer, person.Subject)
	others, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("find groups that the sign-in does not confirm: %w", err)
	}
	// What could not be read there is gone too, so nobody has to know why.
	_, err = tx.Exec(ctx, "UPDATE plotgres.user_identities SET groups_problem = NULL WHERE user_id = $1 AND groups_problem IS NOT NULL AND NOT ($2 AND issuer = $3 AND subject = $4)",
		user.ID, person.Groups != nil, person.Issuer, person.Subject)
	if err != nil {
		return fmt.Errorf("forget why groups were not known: %w", err)
	}
	for _, identity := range others {
		if err := s.endUnconfirmed(ctx, tx, user.ID, user.Name, identity, nil, record); err != nil {
			return err
		}
	}
	return nil
}

// endOldGroups ends what no provider confirmed within the time that administrators set.
func (s *Service) endOldGroups(ctx context.Context, tx pgx.Tx, id, name string, record recorder) error {
	rows, _ := tx.Query(ctx, `SELECT i.id::text FROM plotgres.user_identities i, plotgres.instance_settings
		WHERE i.user_id = $1 AND i.groups_read_at + make_interval(hours => group_session_hours) <= now() ORDER BY i.id`, id)
	old, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("find groups that are too old: %w", err)
	}
	for _, identity := range old {
		if err := s.endUnconfirmed(ctx, tx, id, name, identity, nil, record); err != nil {
			return err
		}
	}
	return nil
}

// limitSessions makes the sessions of one user, or of all if it is nil, end when their groups have
// to be confirmed again. It never makes one longer.
func limitSessions(ctx context.Context, tx pgx.Tx, userID *string) error {
	const limits = "WITH limits AS (SELECT u.id, " + access.GroupsUntil + " AS until FROM plotgres.users u WHERE $1::uuid IS NULL OR u.id = $1) "
	if _, err := tx.Exec(ctx, limits+"DELETE FROM plotgres.sessions s USING limits l WHERE s.user_id = l.id AND l.until <= greatest(now(), s.created_at)", userID); err != nil {
		return fmt.Errorf("end sessions whose groups are too old: %w", err)
	}
	if _, err := tx.Exec(ctx, limits+"UPDATE plotgres.sessions s SET expires_at = l.until FROM limits l WHERE s.user_id = l.id AND l.until < s.expires_at", userID); err != nil {
		return fmt.Errorf("limit sessions: %w", err)
	}
	return nil
}

// prepareGroups is for a sign-in with a password, before it locks the user. It reports whether
// something can end by it: what comes from groups, which a password does not confirm, or a role
// that was only kept for lack of another administrator, or the mark that they signed in with groups.
func (s *Service) prepareGroups(ctx context.Context, tx pgx.Tx, userID string) (ends bool, err error) {
	if used, err := s.groupsMatter(ctx, tx); err != nil || !used {
		return false, err
	}
	// First, so that it waits for a sign-in through a provider that is about to store groups.
	if _, err := lockAdministrators(ctx, tx); err != nil {
		return false, err
	}
	err = tx.QueryRow(ctx, "SELECT "+access.HasGroups+` OR u.groups_confirmed_at IS NOT NULL OR coalesce(u.role_held = '`+heldAsLast+`', false)
		OR EXISTS (SELECT FROM plotgres.user_identities i WHERE i.user_id = u.id AND i.groups_problem IS NOT NULL) FROM plotgres.users u WHERE u.id = $1`, userID).Scan(&ends)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("find what comes from groups: %w", err)
	}
	return ends, nil
}

// ApplyGroupSettings makes the database fit the settings of the server at its start: the roles that
// environment variables give, and what ends because a provider is gone or its groups are not
// read any more. The metadata database must have its schema.
func (s *Service) ApplyGroupSettings(ctx context.Context) error {
	err := store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		if used, err := s.groupsMatter(ctx, tx); err != nil || !used {
			return err
		}
		if err := lockIdentities(ctx, tx); err != nil {
			return err
		}
		if _, err := lockAdministrators(ctx, tx); err != nil {
			return err
		}
		for _, id := range config.ProvidersWithGroups {
			// Without the claim there can be no roles in the environment, which says nothing about
			// the people whose role is held.
			if p := s.methods.withGroups(id); p != nil {
				if err := applyEnvironmentRoles(ctx, tx, id, p.Groups.Roles); err != nil {
					return err
				}
			}
		}
		record := recordByNobody(ctx, tx)
		if err := s.endUnreadGroups(ctx, tx, record); err != nil {
			return err
		}
		changed, err := s.unsettled(ctx, tx)
		if err != nil || len(changed) == 0 {
			return err
		}
		s.logger.LogAttrs(ctx, slog.LevelInfo, "roles change, because the groups that give them changed in the settings", slog.Int("users", len(changed)))
		return s.settleRoles(ctx, tx, changed, false, record)
	})
	if err != nil {
		return fmt.Errorf("apply the settings for groups: %w", err)
	}
	return nil
}

func applyEnvironmentRoles(ctx context.Context, tx pgx.Tx, providerID string, roles map[string]string) error {
	names, given := make([]string, 0, len(roles)), make([]string, 0, len(roles))
	for name, role := range roles {
		names, given = append(names, name), append(given, role)
	}
	_, err := tx.Exec(ctx, `UPDATE plotgres.group_mappings SET role = NULL, role_from_environment = false
		WHERE provider = $1 AND role_from_environment AND group_name <> ALL ($2::text[])`, providerID, names)
	if err != nil {
		return fmt.Errorf("remove roles that the environment does not give any more: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO plotgres.group_mappings (provider, group_name, role, role_from_environment)
		SELECT $1, given.name, given.role, true FROM unnest($2::text[], $3::text[]) AS given (name, role)
		ON CONFLICT (provider, group_name) DO UPDATE SET role = excluded.role, role_from_environment = true`, providerID, names, given)
	if err != nil {
		return fmt.Errorf("store the roles of the environment: %w", err)
	}
	return nil
}

// endUnreadGroups ends what came from providers that cannot confirm it any more. The mappings stay,
// for when they come back. A lower role stays too: nobody said that the person left the group.
func (s *Service) endUnreadGroups(ctx context.Context, tx pgx.Tx, record recorder) error {
	rows, _ := tx.Query(ctx, `
		SELECT DISTINCT u.id::text, u.name, i.id::text, i.issuer, m.provider
		FROM plotgres.identity_groups g JOIN plotgres.group_mappings m ON m.id = g.mapping_id
		JOIN plotgres.user_identities i ON i.id = g.identity_id JOIN plotgres.users u ON u.id = i.user_id ORDER BY 1, 3`)
	members, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ UserID, Name, Identity, Issuer, Provider string }])
	if err != nil {
		return fmt.Errorf("find the groups of people: %w", err)
	}
	for _, member := range members {
		if s.methods.confirms(member.Provider, member.Issuer) {
			continue
		}
		if err := s.endUnconfirmed(ctx, tx, member.UserID, member.Name, member.Identity, &member.Provider, record); err != nil {
			return err
		}
	}
	return s.forgetProblems(ctx, tx)
}

// forgetProblems is for people whose groups are not read any more: that they could not be read once
// is no news then.
func (s *Service) forgetProblems(ctx context.Context, tx pgx.Tx) error {
	rows, _ := tx.Query(ctx, "SELECT DISTINCT issuer FROM plotgres.user_identities WHERE groups_problem IS NOT NULL")
	issuers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("find groups that could not be read: %w", err)
	}
	unread := slices.DeleteFunc(issuers, func(issuer string) bool {
		return slices.ContainsFunc(s.methods.Providers, func(p Provider) bool { return s.methods.confirms(p.ID, issuer) })
	})
	if _, err := tx.Exec(ctx, "UPDATE plotgres.user_identities SET groups_problem = NULL WHERE groups_problem IS NOT NULL AND issuer = ANY ($1)", unread); err != nil {
		return fmt.Errorf("forget why groups were not known: %w", err)
	}
	return nil
}

// confirms reports whether people with this issuer can sign in through the provider so that their
// groups are read. A provider whose name is not known now may be the one.
func (m Methods) confirms(providerID, issuer string) bool {
	p := m.withGroups(providerID)
	return p != nil && slices.ContainsFunc(p.Issuers, func(i Issuer) bool { return i.name() == issuer || i.name() == "" })
}

// unsettled returns the users whose role is not the one that follows from their groups.
func (s *Service) unsettled(ctx context.Context, tx pgx.Tx) ([]string, error) {
	groups, err := s.roleGroups(ctx, tx, nil)
	if err != nil {
		return nil, err
	}
	holds, err := s.roleHolds(ctx, tx, nil)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, "SELECT id::text, name, role, role_by_hand, role_held, active, group_account FROM plotgres.users")
	people, err := pgx.CollectRows(rows, pgx.RowToStructByPos[standing])
	if err != nil {
		return nil, fmt.Errorf("read roles: %w", err)
	}
	var changed []string
	for _, u := range people {
		if next := u.after(first(groups[u.ID]), holds[u.ID]); next.Role != u.Role || next.Active != u.Active || (next.ByHand == nil) != (u.ByHand == nil) || !same(next.Held, u.Held) {
			changed = append(changed, u.ID)
		}
	}
	return changed, nil
}
