package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	maxEmailLength    = 254
	maxNameLength     = 100
	minPasswordLength = 12
	maxPasswordLength = 1000

	userColumns = "id, email, name, role, active, created_at, password_hash IS NOT NULL, last_sign_in_at, connect_by_email, " +
		"ARRAY (SELECT issuer FROM plotgres.user_identities i WHERE i.user_id = users.id ORDER BY i.id), " +
		"ARRAY (SELECT coalesce(domain, '') FROM plotgres.user_identities i WHERE i.user_id = users.id ORDER BY i.id), " +
		"role_by_hand, role_held, group_account, " +
		"ARRAY (SELECT h.issuer FROM plotgres.role_holds h JOIN plotgres.group_mappings m ON m.id = h.mapping_id WHERE h.user_id = users.id AND m.provider = users.role_held " +
		"UNION SELECT i.issuer FROM plotgres.user_identities i JOIN plotgres.identity_groups g ON g.identity_id = i.id JOIN plotgres.group_mappings m ON m.id = g.mapping_id " +
		"WHERE i.user_id = users.id AND m.role IS NOT NULL AND m.provider = users.role_held), " +
		"EXISTS (SELECT FROM plotgres.second_factors f WHERE f.user_id = users.id)"
)

type userBody struct {
	ID        string      `json:"id"`
	Email     string      `json:"email"`
	Name      string      `json:"name"`
	Role      server.Role `json:"role"`
	Active    bool        `json:"active"`
	CreatedAt time.Time   `json:"created_at"`
	// HasPassword is false until the person has chosen one with a link.
	HasPassword  bool       `json:"has_password"`
	LastSignInAt *time.Time `json:"last_sign_in_at"`
	// ConnectByEmail tells whether the next sign-in with this email may connect itself.
	ConnectByEmail bool `json:"connect_by_email"`
	// Issuers and Domains are those of the identities, in the same order.
	Issuers []string `json:"-"`
	Domains []string `json:"-"`
	// HasIdentity tells whether the person can sign in through a provider with the current
	// settings. ConnectedProviders also names the others.
	HasIdentity        bool     `json:"has_identity" db:"-"`
	ConnectedProviders []string `json:"connected_providers" db:"-"`
	// CanAllowEmail tells whether letting the email connect would do anything.
	CanAllowEmail bool `json:"can_allow_email" db:"-"`
	// RoleByHand is the role that an administrator gave, while something else decides. It is null
	// if Role is that one. RoleHeld is why Role stays although no group gives it any more, see
	// standing. GroupAccount is there if the account exists only because of a group.
	RoleByHand   *server.Role `json:"role_by_hand"`
	RoleHeld     *string      `json:"role_held"`
	GroupAccount *string      `json:"group_account"`
	// HeldIssuers are the issuers that would have to confirm RoleHeld.
	HeldIssuers []string `json:"-"`
	// HasSecondFactor is whether a sign-in with the password also needs a code.
	HasSecondFactor bool `json:"has_second_factor"`
	// RoleHeldForGood is whether RoleHeld is a provider that cannot do that any more, so that no sign-in ends it:
	// its groups are not read, or it has another issuer now.
	RoleHeldForGood bool `json:"role_held_for_good" db:"-"`
	// RoleGroups are the groups that give Role. Only the answers about users have it.
	RoleGroups []roleGroup `json:"role_groups" db:"-"`
}

func (s *Service) scanUser(row pgx.CollectableRow) (userBody, error) {
	user, err := pgx.RowToStructByPos[userBody](row)
	user.ConnectedProviders, user.RoleGroups = []string{}, []roleGroup{}
	for i, issuer := range user.Issuers {
		user.HasIdentity = user.HasIdentity || s.methods.opens(issuer, user.Domains[i])
		user.ConnectedProviders = append(user.ConnectedProviders, s.methods.label(issuer))
	}
	user.RoleHeldForGood = user.RoleHeld != nil && *user.RoleHeld != heldAsLast &&
		!slices.ContainsFunc(user.HeldIssuers, func(issuer string) bool { return s.methods.confirms(*user.RoleHeld, issuer) })
	user.CanAllowEmail = user.Active && !user.ConnectByEmail && len(s.methods.connecting(user.Email, user.Issuers)) > 0
	return user, err
}

// canSignIn is the one condition for this. Someone who has not chosen a password yet cannot,
// because the link for it can expire.
func (s *Service) canSignIn(user userBody) bool {
	return user.Active && (user.HasPassword && !s.methods.PasswordsOff || user.HasIdentity)
}

// account is a validated new user.
type account struct {
	email, name string
	role        server.Role
}

func newAccount(email, name string, role server.Role) (account, error) {
	a := account{normalizeEmail(email), strings.TrimSpace(name), role}
	if !validEmail(a.email) {
		return account{}, errInvalidEmail
	}
	return a, errors.Join(checkName(a.name), checkRole(role))
}

func normalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func validEmail(email string) bool {
	parsed, err := mail.ParseAddress(email)
	return err == nil && parsed.Address == email && utf8.RuneCountInString(email) <= maxEmailLength &&
		strings.Count(email, "@") == 1 && !strings.ContainsFunc(email, isSpaceOrControl)
}

func isSpaceOrControl(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }

func checkName(name string) error {
	if name == "" || utf8.RuneCountInString(name) > maxNameLength || strings.ContainsFunc(name, unicode.IsControl) {
		return errInvalidName
	}
	return nil
}

func checkRole(role server.Role) error {
	if !role.Valid() {
		return errInvalidRole
	}
	return nil
}

func checkPassword(password string) error {
	if n := utf8.RuneCountInString(password); n < minPasswordLength || n > maxPasswordLength {
		return errInvalidPassword
	}
	return nil
}

// checkPasswordSize is for passwords that are compared, not set. A longer one
// cannot be right, and would only take memory while it waits.
func checkPasswordSize(password string) error {
	if utf8.RuneCountInString(password) > maxPasswordLength {
		return errInvalidPassword
	}
	return nil
}

// insertUser adds a user without a password if passwordHash is nil.
func (s *Service) insertUser(ctx context.Context, tx pgx.Tx, a account, passwordHash *string) (userBody, error) {
	rows, _ := tx.Query(ctx, `
		INSERT INTO plotgres.users (email, name, role, password_hash) VALUES ($1, $2, $3, $4)
		RETURNING `+userColumns, a.email, a.name, a.role, passwordHash)
	user, err := pgx.CollectExactlyOneRow(rows, s.scanUser)
	if err != nil {
		return userBody{}, emailTakenOr(err, "insert user")
	}
	return user, nil
}

func emailTakenOr(err error, action string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "users_email_key" {
		return errEmailTaken
	}
	return fmt.Errorf("%s: %w", action, err)
}

// lockUser makes changes to one user and to what belongs to them run one after
// the other.
func lockUser(ctx context.Context, tx pgx.Tx, id string) error {
	tag, err := tx.Exec(ctx, "SELECT FROM plotgres.users WHERE id = $1 FOR UPDATE", id)
	if err != nil {
		return fmt.Errorf("lock user: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errUserNotFound
	}
	return nil
}

// asAdministrator runs a change to users. It locks the administrators, which makes such
// changes run one after the other, and checks that the actor is still one of them.
// administrators are the identifiers of those who can sign in.
func (s *Service) asAdministrator(r *http.Request, change func(tx pgx.Tx, administrators []string) error) error {
	ctx := r.Context()
	if user := server.CurrentUser(ctx); user.Link != nil || user.Token != nil || user.Look != nil { // A visitor is not the maker of their link.
		return server.ErrRoleTooLow
	}
	actor := server.CurrentUser(ctx).ID
	return store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		locked, err := lockAdministrators(ctx, tx)
		if err != nil {
			return err
		}
		if !slices.Contains(locked, actor) {
			return server.ErrRoleTooLow
		}
		if err := s.CheckOwnSession(tx, r); err != nil {
			return err
		}
		// A statement of its own, to see what changed while the one above waited.
		administrators, err := s.administratorsWhoCanSignIn(ctx, tx)
		if err != nil {
			return err
		}
		return change(tx, administrators)
	})
}

type rowsQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func (s *Service) administratorsWhoCanSignIn(ctx context.Context, db rowsQuerier) ([]string, error) {
	rows, _ := db.Query(ctx, "SELECT "+userColumns+" FROM plotgres.users WHERE role = 'administrator' AND active")
	users, err := pgx.CollectRows(rows, s.scanUser)
	if err != nil {
		return nil, fmt.Errorf("find administrators: %w", err)
	}
	var administrators []string
	for _, user := range users {
		if s.canSignIn(user) {
			administrators = append(administrators, user.ID)
		}
	}
	return administrators, nil
}

func (s *Service) listUsers(w http.ResponseWriter, r *http.Request) {
	rows, _ := s.db.Query(r.Context(), "SELECT "+userColumns+" FROM plotgres.users ORDER BY lower(name), email")
	users, err := pgx.CollectRows(rows, s.scanUser)
	if err == nil {
		err = s.addRoleGroups(r.Context(), s.db, users)
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("list users: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Users []userBody `json:"users"`
	}{users})
}

// addRoleGroups fills in RoleGroups.
func (s *Service) addRoleGroups(ctx context.Context, db rowsQuerier, users []userBody) error {
	ids := make([]string, len(users))
	for i, user := range users {
		ids[i] = user.ID
	}
	groups, err := s.roleGroups(ctx, db, ids)
	if err != nil {
		return err
	}
	for i := range users {
		user := &users[i]
		for _, group := range groups[user.ID] {
			if group.Role == user.Role {
				user.RoleGroups = append(user.RoleGroups, group)
			}
		}
	}
	return nil
}

// createUser returns a link to choose a password, unless the request has one or wants
// the link to be sent. While passwords are turned off there is no link, and the email says
// how to sign in through a provider.
func (s *Service) createUser(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string      `json:"email"`
		Name     string      `json:"name"`
		Role     server.Role `json:"role"`
		Password *string     `json:"password"`
		// SendEmail sends an invitation to the person instead of returning the link.
		SendEmail bool `json:"send_email"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	var created struct {
		userBody
		PasswordLink *passwordLink `json:"password_link,omitempty"`
	}
	ctx := r.Context()
	err := func() error {
		account, err := newAccount(input.Email, input.Name, input.Role)
		if err != nil {
			return err
		}
		var passwordHash *string
		if input.Password != nil {
			if err := errors.Join(s.checkPasswordsOn(), checkPassword(*input.Password)); err != nil {
				return err
			}
			hash, err := s.hasher.hash(ctx, *input.Password)
			if err != nil {
				return err
			}
			passwordHash = &hash
		}
		if input.SendEmail {
			if passwordHash != nil {
				return server.Invalid("invalid_send_email", "Send either a password or send_email, because an email is for someone who has none.")
			}
			if err := s.checkRecipient(ctx, account.email); err != nil {
				return err
			}
		}
		if err := s.checkConnects(account.email); err != nil {
			return err
		}
		return s.asAdministrator(r, func(tx pgx.Tx, _ []string) error {
			if created.userBody, err = s.insertUser(ctx, tx, account, passwordHash); err != nil {
				return err
			}
			role := string(created.Role)
			err := recordOn(ctx, tx, audit.UserCreated, created.ID, created.Name, audit.Change{Field: "role", New: &role})
			if err != nil || passwordHash != nil {
				return err
			}
			if input.SendEmail {
				return s.addMessage(ctx, tx, delivery.Invitation, created.ID, created.Name, created.Email)
			}
			if s.methods.PasswordsOff {
				return nil
			}
			link, err := createPasswordLink(ctx, tx, linksFromAdministrators, created.ID, passwordLinkLifetime)
			if err != nil {
				return err
			}
			created.PasswordLink = &link
			return recordOn(ctx, tx, audit.PasswordLinkCreated, created.ID, created.Name)
		})
	}()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if input.SendEmail {
		s.outbox.Wake(delivery.Email)
	}
	s.info(r, "user created", actor(r), slog.String("user_id", created.ID), slog.String("role", string(created.Role)))
	server.WriteJSON(w, http.StatusCreated, created)
}

// checkConnects refuses an email that no provider can connect while passwords are turned
// off: its user would have no way in.
func (s *Service) checkConnects(email string) error {
	if s.methods.PasswordsOff && len(s.methods.connecting(email, nil)) == 0 {
		return errNoProvider
	}
	return nil
}

// userChange holds the fields to change; nil ones stay as they are.
type userChange struct {
	Email  *string      `json:"email"`
	Name   *string      `json:"name"`
	Role   *server.Role `json:"role"`
	Active *bool        `json:"active"`
	// AllowEmail lets the next sign-in through a provider that has the email connect. It is
	// that email, so that nobody allows it for one that they did not see.
	AllowEmail *string `json:"allow_email"`
}

func (c userChange) validate() error {
	if c.Email != nil {
		*c.Email = normalizeEmail(*c.Email)
		if !validEmail(*c.Email) {
			return errInvalidEmail
		}
	}
	if c.Name != nil {
		*c.Name = strings.TrimSpace(*c.Name)
		if err := checkName(*c.Name); err != nil {
			return err
		}
	}
	if c.Role != nil {
		return checkRole(*c.Role)
	}
	return nil
}

func (c userChange) endsAdministrator() bool {
	return (c.Role != nil && *c.Role != server.RoleAdministrator) || c.deactivates()
}

// connectByEmail returns whether the email can connect the user after the change. The
// address of someone who was deactivated can be given to someone else, whom activating the
// user again must not let in. An older version can have deactivated them.
func (c userChange) connectByEmail(before userBody) (bool, error) {
	active, email := before.Active, before.Email
	if c.Active != nil {
		active = *c.Active
	}
	if c.Email != nil {
		email = *c.Email
	}
	if c.AllowEmail == nil {
		return before.ConnectByEmail && before.Active && active, nil
	}
	if !active {
		return false, errUserInactive
	}
	if normalizeEmail(*c.AllowEmail) != email {
		return false, errEmailChanged
	}
	return true, nil
}

func (c userChange) deactivates() bool { return c.Active != nil && !*c.Active }

func (s *Service) updateUser(w http.ResponseWriter, r *http.Request) {
	var change userChange
	if !server.ReadJSON(w, r, &change) {
		return
	}
	user, err := s.changeUser(r, change)
	if err != nil {
		if errors.Is(err, errLastAdministrator) {
			s.warn(r, "removal of the last administrator refused", actor(r))
		}
		s.fail(w, r, err)
		return
	}
	s.info(r, "user updated", actor(r), slog.String("user_id", user.ID),
		slog.String("role", string(user.Role)), slog.Bool("active", user.Active))
	server.WriteJSON(w, http.StatusOK, user)
}

func (s *Service) changeUser(r *http.Request, change userChange) (user userBody, err error) {
	id, err := pathID(r, errUserNotFound)
	if err != nil {
		return userBody{}, err
	}
	if err := change.validate(); err != nil {
		return userBody{}, err
	}
	ctx := r.Context()
	err = s.asAdministrator(r, func(tx pgx.Tx, administrators []string) error {
		rows, _ := tx.Query(ctx, "SELECT "+userColumns+" FROM plotgres.users WHERE id = $1 FOR UPDATE", id)
		before, err := pgx.CollectExactlyOneRow(rows, s.scanUser)
		if err != nil {
			return notFoundOr(err, "lock user")
		}
		// Someone else must be able to sign in. Nobody can if passwords were turned off before
		// anyone was connected to a provider, and then every administrator has to stay.
		if before.Role == server.RoleAdministrator && before.Active && change.endsAdministrator() &&
			!slices.ContainsFunc(administrators, func(other string) bool { return other != id }) {
			return errLastAdministrator
		}
		byEmail, err := change.connectByEmail(before)
		if err != nil {
			return err
		}
		if err := s.decideByHand(ctx, tx, before, change); err != nil {
			return err
		}
		rows, _ = tx.Query(ctx, `
			UPDATE plotgres.users
			SET name = coalesce($2, name), role = coalesce($3, role), active = coalesce($4, active), email = coalesce($5, email),
				connect_by_email = $6
			WHERE id = $1
			RETURNING `+userColumns, id, change.Name, change.Role, change.Active, change.Email, byEmail)
		if user, err = pgx.CollectExactlyOneRow(rows, s.scanUser); err != nil {
			return emailTakenOr(err, "update user")
		}
		if changes := changesOf(before, user); len(changes) > 0 {
			if err := recordOn(ctx, tx, audit.UserChanged, id, user.Name, changes...); err != nil {
				return err
			}
		}
		if user.Role != before.Role || user.Active != before.Active {
			if err := endBrokenLooks(ctx, tx, id); err != nil {
				return err
			}
		}
		if change.deactivates() {
			if err := revokeAccess(ctx, tx, id); err != nil {
				return err
			}
		} else if user.Email != before.Email || user.Role != before.Role {
			// Whoever has the link got it for the address and the role of that time.
			if err := deletePasswordLinks(ctx, tx, id); err != nil {
				return err
			}
		}
		if before.RoleHeld != nil && change.Role != nil {
			// It is the chosen role or none: a group can give another one than the one that was held.
			if err := s.settleRoles(ctx, tx, []string{id}, true, recordBy(ctx, tx)); err != nil {
				return err
			}
			rows, _ = tx.Query(ctx, "SELECT "+userColumns+" FROM plotgres.users WHERE id = $1", id)
			if user, err = pgx.CollectExactlyOneRow(rows, s.scanUser); err != nil {
				return fmt.Errorf("read user: %w", err)
			}
			if user.Role != *change.Role {
				return errRoleFromGroup
			}
		}
		changed := []userBody{user}
		err = s.addRoleGroups(ctx, tx, changed)
		user = changed[0]
		return err
	})
	return user, err
}

// decideByHand notes that an administrator decides about someone for whom a group did, or refuses
// it while one still does. The update of the user follows.
func (s *Service) decideByHand(ctx context.Context, tx pgx.Tx, before userBody, change userChange) error {
	if change.Role != nil {
		if before.RoleByHand != nil && before.RoleHeld == nil {
			if *change.Role != before.Role {
				return errRoleFromGroup
			}
		} else {
			if err := s.keepAccount(ctx, tx, before); err != nil {
				return err
			}
			if err := chooseByHand(ctx, tx, before.ID); err != nil {
				return err
			}
			// Another instance can have stored groups that this one does not read. They hold a role too, see roleHolds.
			err := s.endGroups(ctx, tx, before.ID, before.Name, recordBy(ctx, tx),
				"g.identity_id IN (SELECT i.id FROM plotgres.user_identities i WHERE i.user_id = $1) AND m.role IS NOT NULL AND m.provider <> ALL ($2::text[])",
				before.ID, s.methods.providersWithGroups())
			if err != nil {
				return err
			}
		}
	}
	if before.GroupAccount == nil || change.Active == nil || *change.Active == before.Active && before.Active {
		return nil
	}
	// Activating them gives an account that no group ends, and deactivating them one that no
	// group brings back.
	var next *string
	if !*change.Active {
		active := groupAccountActive
		next = &active
	}
	if _, err := tx.Exec(ctx, "UPDATE plotgres.users SET group_account = $2 WHERE id = $1", before.ID, next); err != nil {
		return fmt.Errorf("decide about the account by hand: %w", err)
	}
	return nil
}

// keepAccount is for someone whose role was only held, for whom an administrator chooses one. If they
// have the account because of a group and are in none any more, it would end by that. But whoever
// chooses a role decides that there is an account.
func (s *Service) keepAccount(ctx context.Context, tx pgx.Tx, user userBody) error {
	if user.RoleHeld == nil || user.GroupAccount == nil || !user.Active {
		return nil
	}
	groups, err := s.roleGroups(ctx, tx, []string{user.ID})
	if err != nil || len(groups[user.ID]) > 0 {
		return err
	}
	return accountByHand(ctx, tx, user.ID)
}

// chooseByHand makes the role of a user the one that an administrator gave, also against what
// was held.
func chooseByHand(ctx context.Context, tx pgx.Tx, userID string) error {
	if _, err := tx.Exec(ctx, "UPDATE plotgres.users SET role_by_hand = NULL, role_held = NULL WHERE id = $1", userID); err != nil {
		return fmt.Errorf("give a role by hand: %w", err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.role_holds WHERE user_id = $1", userID); err != nil {
		return fmt.Errorf("end holds: %w", err)
	}
	return nil
}

// accountByHand is for someone who gets a password from an administrator: with it, they can sign in
// without the provider. So their account does not end with their groups any more. If a file made it, it is invited now.
func accountByHand(ctx context.Context, tx pgx.Tx, userID string) error {
	if _, err := tx.Exec(ctx, "UPDATE plotgres.users SET group_account = NULL, needs_invitation = false WHERE id = $1", userID); err != nil {
		return fmt.Errorf("decide about the account by hand: %w", err)
	}
	return nil
}

// changesOf has the values only of what decides what the user may do.
func changesOf(before, after userBody) []audit.Change {
	var changes []audit.Change
	if before.Name != after.Name {
		changes = append(changes, audit.Change{Field: "name"})
	}
	if before.Email != after.Email {
		changes = append(changes, audit.Change{Field: "email"})
	}
	if before.Role != after.Role {
		changes = append(changes, audit.Changed("role", string(before.Role), string(after.Role)))
	}
	if before.Active != after.Active {
		changes = append(changes, audit.Changed("active", strconv.FormatBool(before.Active), strconv.FormatBool(after.Active)))
	}
	// It always ends with a deactivation, which is recorded.
	if before.ConnectByEmail != after.ConnectByEmail && after.Active {
		changes = append(changes, audit.Changed("connect_by_email", strconv.FormatBool(before.ConnectByEmail), strconv.FormatBool(after.ConnectByEmail)))
	}
	return changes
}

// recordOn records what the current user did to a user, who can be the same.
func recordOn(ctx context.Context, tx pgx.Tx, action audit.Action, id, name string, changes ...audit.Change) error {
	event := audit.Event{Action: action, Actor: audit.CurrentUser(ctx), Changes: changes}
	if event.Actor.ID != id {
		event.Target = audit.User(id, name)
	}
	return audit.Record(ctx, tx, event)
}

func (s *Service) setUserPassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Password string `json:"password"`
		// Disconnect is true by default, for the same reason as in resetPassword.
		Disconnect *bool `json:"disconnect_providers"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	id, err := otherUserID(r)
	if err == nil {
		err = errors.Join(s.checkPasswordsOn(), checkPassword(input.Password))
	}
	if err == nil {
		err = s.replacePassword(r, id, input.Password, chosen(input.Disconnect, disconnectProviders))
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "password set by an administrator", actor(r), slog.String("user_id", id))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) replacePassword(r *http.Request, id, password string, providers providerChoice) error {
	ctx := r.Context()
	passwordHash, err := s.hasher.hash(ctx, password)
	if err != nil {
		return err
	}
	return s.asAdministrator(r, func(tx pgx.Tx, _ []string) error {
		var name string
		err := tx.QueryRow(ctx, "UPDATE plotgres.users SET password_hash = $2 WHERE id = $1 RETURNING name", id, passwordHash).Scan(&name)
		if err != nil {
			return notFoundOr(err, "set password")
		}
		if err := accountByHand(ctx, tx, id); err != nil {
			return err
		}
		if _, err := s.endAccess(ctx, tx, id, name, providers, recordBy(ctx, tx)); err != nil {
			return err
		}
		return recordOn(ctx, tx, audit.PasswordSet, id, name)
	})
}

// providerChoice is what happens to the providers of a user when their password changes.
type providerChoice bool

const (
	keepProviders       providerChoice = false
	disconnectProviders providerChoice = true
)

// chosen returns what a request says, or byDefault if it says nothing.
func chosen(disconnect *bool, byDefault providerChoice) providerChoice {
	if disconnect == nil {
		return byDefault
	}
	return providerChoice(*disconnect)
}

// endAccess ends what could open the account of a user before their password changed. It
// returns the names of the providers that it disconnected, see disconnectAll. As
// revokeAccess, it must run after the statement that changes the user.
func (s *Service) endAccess(
	ctx context.Context, tx pgx.Tx, userID, name string, providers providerChoice, record recorder,
) (disconnected []string, err error) {
	if providers == disconnectProviders {
		if disconnected, err = s.disconnectAll(ctx, tx, userID, name, record); err != nil {
			return nil, err
		}
	}
	return disconnected, revokeAccess(ctx, tx, userID)
}

// revokeAccess ends the sessions of a user and the links to choose a password. As
// revokeSessions, it must run after the statement that changes the user.
func revokeAccess(ctx context.Context, tx pgx.Tx, id string) error {
	if err := deletePasswordLinks(ctx, tx, id); err != nil {
		return err
	}
	return revokeSessions(ctx, tx, id)
}

func (s *Service) endUserSessions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := pathID(r, errUserNotFound)
	if err == nil {
		err = s.asAdministrator(r, func(tx pgx.Tx, _ []string) error {
			var name string
			if err := tx.QueryRow(ctx, "SELECT name FROM plotgres.users WHERE id = $1 FOR UPDATE", id).Scan(&name); err != nil {
				return notFoundOr(err, "lock user")
			}
			_, valid, err := deleteSessions(ctx, tx, "user_id = $1", id)
			if err != nil || valid == 0 {
				return err
			}
			return recordOn(ctx, tx, audit.SessionsEnded, id, name)
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "sessions ended by an administrator", actor(r), slog.String("user_id", id))
	w.WriteHeader(http.StatusNoContent)
}

// pathID returns the canonical form, because the path can write a UUID in
// several ways and it is compared with others.
func pathID(r *http.Request, missing error) (string, error) {
	var id pgtype.UUID
	if err := id.Scan(r.PathValue("id")); err != nil {
		return "", missing
	}
	return id.String(), nil
}

// otherUserID is for changes of a password without the current one, which a
// stolen session must not be able to make to its own user.
func otherUserID(r *http.Request) (string, error) {
	id, err := pathID(r, errUserNotFound)
	if err == nil && id == server.CurrentUser(r.Context()).ID {
		return "", errOwnPassword
	}
	return id, err
}

func notFoundOr(err error, action string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return errUserNotFound
	}
	return fmt.Errorf("%s: %w", action, err)
}
