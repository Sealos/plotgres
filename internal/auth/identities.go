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
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Methods are the ways to sign in.
type Methods struct {
	PasswordsOff bool
	Providers    []Provider
}

// Provider is an identity provider, whatever its protocol.
type Provider struct {
	ID   string
	Name string
	// Issuers are whose people the provider can sign in.
	Issuers []string
	// RedirectURL is what has to be registered at the provider.
	RedirectURL string
	Settings    []config.Setting
}

func (m Methods) issuers() []string {
	issuers := []string{}
	for _, provider := range m.Providers {
		issuers = append(issuers, provider.Issuers...)
	}
	return issuers
}

// nameOf returns nil if no provider with this issuer is configured any more.
func (m Methods) nameOf(issuer string) *string {
	for _, provider := range m.Providers {
		if slices.Contains(provider.Issuers, issuer) {
			return &provider.Name
		}
	}
	return nil
}

func (s *Service) checkPasswordsOn() error {
	if s.methods.PasswordsOff {
		return errPasswordsOff
	}
	return nil
}

// Person is someone whom an identity provider confirmed.
type Person struct {
	Issuer, Subject string
	// Email is empty unless the provider verified it and the operator lets the provider
	// vouch for it, because it connects the person to the account that has this email.
	Email string
	Name  string
	// NewRole is for someone who has no account yet. If it is empty, they get none.
	NewRole server.Role
}

// Identify asks a provider who someone is.
type Identify func(context.Context) (Person, error)

// SignInFrom signs in someone who comes back from a provider. It answers a request that
// fails, and otherwise sets the session and returns true.
func (s *Service) SignInFrom(w http.ResponseWriter, r *http.Request, provider string, identify Identify) bool {
	attempt, ok := s.throttleAddress(w, r)
	if !ok {
		return false
	}
	defer attempt.end()

	ctx := r.Context()
	person, err := identify(ctx)
	var (
		user    accountBody
		session string
	)
	if err == nil {
		err = store.InTx(ctx, s.db, func(tx pgx.Tx) (err error) {
			if user, err = findPerson(ctx, tx, person, provider); err != nil {
				return err
			}
			if session, err = createSessionWithoutPassword(ctx, tx, user.ID); err != nil {
				return err
			}
			if err := s.endReplacedSession(tx, r); err != nil {
				return err
			}
			return audit.Record(ctx, tx, audit.Event{Action: audit.SignedIn, Actor: &audit.Named{ID: user.ID, Name: user.Name}, Changes: through(provider)})
		})
	}
	attempt.outcome(ctx, err)
	if err != nil {
		if isRejection(err) {
			attrs := []slog.Attr{slog.String("provider", provider), slog.String("reason", reasonOf(err))}
			if user.ID != "" {
				attrs = append(attrs, slog.String("user_id", user.ID))
			}
			s.warn(r, "sign-in through a provider refused", attrs...)
			s.recordFailedSignIn(r, user, through(provider)...)
		}
		s.fail(w, r, err)
		return false
	}
	s.info(r, "signed in", slog.String("user_id", user.ID), slog.String("provider", provider))
	s.setSession(w, session)
	return true
}

func through(provider string) []audit.Change {
	return []audit.Change{{Field: "provider", New: &provider}}
}

func reasonOf(err error) string {
	if expected := new(server.APIError); errors.As(err, &expected) {
		return expected.Code
	}
	return ""
}

// findPerson returns the user of a person, locked, and connects or creates one if that is
// allowed. The user is returned even with an error if they are known.
func findPerson(ctx context.Context, tx pgx.Tx, person Person, provider string) (user accountBody, err error) {
	user, err = findIdentity(ctx, tx, person)
	if !errors.Is(err, pgx.ErrNoRows) {
		return user, err
	}
	if person.Email == "" {
		return accountBody{}, errNoAccount
	}
	if err := lockIdentities(ctx, tx); err != nil {
		return accountBody{}, err
	}
	if user, err = findIdentity(ctx, tx, person); !errors.Is(err, pgx.ErrNoRows) {
		return user, err
	}

	var active, other bool
	err = tx.QueryRow(ctx, "SELECT id, email, name, role, active FROM plotgres.users WHERE email = $1 FOR UPDATE", normalizeEmail(person.Email)).
		Scan(&user.ID, &user.Email, &user.Name, &user.Role, &active)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return createPerson(ctx, tx, person, provider)
	case err != nil:
		return accountBody{}, fmt.Errorf("find the user by email: %w", err)
	case !active:
		return user, errDeactivated
	}
	// Whoever is connected already had this address before. It may have been given to
	// someone else since.
	err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM plotgres.user_identities WHERE user_id = $1 AND issuer = $2)", user.ID, person.Issuer).Scan(&other)
	if err != nil {
		return user, fmt.Errorf("find another identity: %w", err)
	}
	if other {
		return user, errOtherIdentity
	}
	// Whoever has the link is not needed any more to get in, and may be someone else.
	if err := deletePasswordLink(ctx, tx, user.ID); err != nil {
		return user, err
	}
	return user, addIdentity(ctx, tx, person, provider, user, audit.IdentityAdded)
}

// lockIdentities makes additions of identities, which are rare, run one after the other.
// Otherwise two first sign-ins of the same person could both find nothing. It comes
// before the lock of a user. The number stands for nothing else.
func lockIdentities(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(7203684113)"); err != nil {
		return fmt.Errorf("wait for other first sign-ins: %w", err)
	}
	return nil
}

// findIdentity returns pgx.ErrNoRows if the person is new.
func findIdentity(ctx context.Context, tx pgx.Tx, person Person) (user accountBody, err error) {
	const byIdentity = "SELECT user_id FROM plotgres.user_identities WHERE issuer = $1 AND subject = $2"
	var userID string
	if err := tx.QueryRow(ctx, byIdentity, person.Issuer, person.Subject).Scan(&userID); err != nil {
		return accountBody{}, err
	}
	// Whoever removes an identity or deactivates a user locks the user first.
	var active bool
	err = tx.QueryRow(ctx, "SELECT id, email, name, role, active FROM plotgres.users WHERE id = $1 FOR UPDATE", userID).
		Scan(&user.ID, &user.Email, &user.Name, &user.Role, &active)
	if err != nil {
		return accountBody{}, err
	}
	if !active {
		return user, errDeactivated
	}
	tag, err := tx.Exec(ctx, "UPDATE plotgres.user_identities SET last_used_at = now() WHERE issuer = $1 AND subject = $2 AND user_id = $3",
		person.Issuer, person.Subject, userID)
	if err != nil {
		return user, fmt.Errorf("use identity: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return accountBody{}, pgx.ErrNoRows
	}
	return user, nil
}

func createPerson(ctx context.Context, tx pgx.Tx, person Person, provider string) (accountBody, error) {
	if person.NewRole == "" {
		return accountBody{}, errNoAccount
	}
	if person.NewRole == server.RoleAdministrator {
		return accountBody{}, errors.New("a provider cannot create administrators")
	}
	// The first user is the administrator, whom only the token from the log creates.
	if needed, err := setupNeeded(ctx, tx); err != nil {
		return accountBody{}, err
	} else if needed {
		return accountBody{}, errAdministratorFirst
	}
	a, err := newAccount(person.Email, nameFor(person), person.NewRole)
	if err != nil {
		return accountBody{}, err
	}
	created, err := insertUser(ctx, tx, a, nil)
	if err != nil {
		return accountBody{}, err
	}
	user := accountBody{created.ID, created.Email, created.Name, created.Role}
	role := string(user.Role)
	return user, addIdentity(ctx, tx, person, provider, user, audit.AccountStarted, audit.Change{Field: "role", New: &role})
}

// nameFor makes a name that users can have from what the provider says.
func nameFor(person Person) string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, person.Name)
	if name = strings.TrimSpace(name); name == "" {
		name, _, _ = strings.Cut(person.Email, "@")
	}
	if runes := []rune(name); len(runes) > maxNameLength {
		name = strings.TrimSpace(string(runes[:maxNameLength]))
	}
	return name
}

func addIdentity(ctx context.Context, tx pgx.Tx, person Person, provider string, user accountBody, action audit.Action, changes ...audit.Change) error {
	_, err := tx.Exec(ctx, "INSERT INTO plotgres.user_identities (user_id, issuer, subject, last_used_at) VALUES ($1, $2, $3, now())",
		user.ID, person.Issuer, person.Subject)
	if err != nil {
		return fmt.Errorf("add identity: %w", err)
	}
	return audit.Record(ctx, tx, audit.Event{Action: action, Actor: &audit.Named{ID: user.ID, Name: user.Name}, Changes: append(through(provider), changes...)})
}

// ConfirmPassword checks the password of the current user before they add another way to
// sign in. Otherwise a stolen session could open the account for ever. It answers a
// request that fails.
func (s *Service) ConfirmPassword(w http.ResponseWriter, r *http.Request, password string) bool {
	if err := errors.Join(s.checkPasswordsOn(), checkPasswordSize(password)); err != nil {
		s.fail(w, r, err)
		return false
	}
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	attempt, ok := s.throttle(w, r, user.Email)
	if !ok {
		return false
	}
	defer attempt.end()
	_, _, err := s.checkCredentials(ctx, user.Email, password)
	attempt.outcome(ctx, err)
	if isRejection(err) {
		s.warn(r, "connecting a provider refused: wrong password", slog.String("user_id", user.ID))
		err = errWrongPassword
	}
	if err != nil {
		s.fail(w, r, err)
		return false
	}
	return true
}

// AddIdentityFrom connects someone who comes back from a provider to the user who asked
// for it, and who must still be the one of the session. It answers a request that fails.
func (s *Service) AddIdentityFrom(w http.ResponseWriter, r *http.Request, userID, provider string, identify Identify) bool {
	attempt, ok := s.throttleAddress(w, r)
	if !ok {
		return false
	}
	defer attempt.end()
	ctx := r.Context()
	current, err := s.Authenticate(r)
	if errors.Is(err, server.ErrNotSignedIn) || err == nil && current.ID != userID {
		err = errNotForThem
	}
	var person Person
	if err == nil {
		person, err = identify(ctx)
	}
	if err == nil {
		err = store.InTx(ctx, s.db, func(tx pgx.Tx) error {
			if err := lockIdentities(ctx, tx); err != nil {
				return err
			}
			if err := lockUser(ctx, tx, userID); err != nil {
				return err
			}
			if err := s.checkSession(tx, r, userID); err != nil {
				return err
			}
			return connectIdentity(ctx, tx, person, provider, accountBody(current))
		})
	}
	attempt.outcome(ctx, err)
	if err != nil {
		if isRejection(err) {
			s.warn(r, "connecting a provider refused", slog.String("provider", provider), slog.String("reason", reasonOf(err)), slog.String("user_id", userID))
		}
		s.fail(w, r, err)
		return false
	}
	s.info(r, "provider connected", slog.String("user_id", userID), slog.String("provider", provider))
	return true
}

func connectIdentity(ctx context.Context, tx pgx.Tx, person Person, provider string, user accountBody) error {
	rows, _ := tx.Query(ctx, "SELECT user_id::text, subject FROM plotgres.user_identities WHERE issuer = $1 AND (subject = $2 OR user_id = $3)",
		person.Issuer, person.Subject, user.ID)
	existing, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ UserID, Subject string }])
	if err != nil {
		return fmt.Errorf("find identities: %w", err)
	}
	for _, identity := range existing {
		switch {
		case identity.UserID != user.ID:
			return errIdentityTaken
		case identity.Subject != person.Subject:
			return errOtherIdentity
		default:
			return nil
		}
	}
	return addIdentity(ctx, tx, person, provider, user, audit.IdentityAdded)
}

type identityBody struct {
	ID string `json:"id"`
	// Provider is null if it is not configured any more.
	Provider   *string    `json:"provider"`
	Issuer     string     `json:"issuer"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

func (s *Service) identitiesOf(ctx context.Context, userID string) ([]identityBody, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT id, NULL::text, issuer, created_at, last_used_at FROM plotgres.user_identities WHERE user_id = $1 ORDER BY created_at, id`, userID)
	identities, err := pgx.CollectRows(rows, pgx.RowToStructByPos[identityBody])
	if err != nil {
		return nil, fmt.Errorf("list identities: %w", err)
	}
	for i := range identities {
		identities[i].Provider = s.methods.nameOf(identities[i].Issuer)
	}
	return identities, nil
}

// WarnIfLockedOut says in the log that no administrator can sign in, for example because
// passwords were turned off before anyone was connected to a provider.
func (s *Service) WarnIfLockedOut(ctx context.Context) {
	administrators, err := s.administratorsWhoCanSignIn(ctx, s.db)
	if err != nil || len(administrators) > 0 {
		return
	}
	if needed, err := setupNeeded(ctx, s.db); err != nil || needed {
		return
	}
	s.logger.LogAttrs(ctx, slog.LevelWarn, "no administrator can sign in yet with the current settings. "+
		"One whose email the provider confirms is connected when they sign in. Otherwise see https://sealos.github.io/plotgres/sign-in/")
}

type providerBody struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *Service) providers() []providerBody {
	providers := []providerBody{}
	for _, provider := range s.methods.Providers {
		providers = append(providers, providerBody{provider.ID, provider.Name})
	}
	return providers
}

// getMethods tells everyone what the page to sign in shows.
func (s *Service) getMethods(w http.ResponseWriter, _ *http.Request) {
	server.WriteJSON(w, http.StatusOK, struct {
		Password  bool           `json:"password"`
		Providers []providerBody `json:"providers"`
	}{!s.methods.PasswordsOff, s.providers()})
}

// getMethodSettings shows administrators what the server was started with. Secrets are
// named, but have no value.
func (s *Service) getMethodSettings(w http.ResponseWriter, _ *http.Request) {
	type settingsBody struct {
		providerBody
		RedirectURL string           `json:"redirect_url"`
		Settings    []config.Setting `json:"settings"`
	}
	providers := []settingsBody{}
	for _, p := range s.methods.Providers {
		providers = append(providers, settingsBody{providerBody{p.ID, p.Name}, p.RedirectURL, p.Settings})
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Password  bool           `json:"password"`
		Providers []settingsBody `json:"providers"`
	}{!s.methods.PasswordsOff, providers})
}

func (s *Service) getOwnMethods(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	body := struct {
		Password    bool           `json:"password"`
		HasPassword bool           `json:"has_password"`
		Providers   []providerBody `json:"providers"`
		Identities  []identityBody `json:"identities"`
	}{Password: !s.methods.PasswordsOff, Providers: s.providers()}
	err := s.db.QueryRow(ctx, "SELECT password_hash IS NOT NULL FROM plotgres.users WHERE id = $1", user.ID).Scan(&body.HasPassword)
	if err == nil {
		body.Identities, err = s.identitiesOf(ctx, user.ID)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, body)
}

func (s *Service) listIdentities(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, errUserNotFound)
	var (
		exists     bool
		identities []identityBody
	)
	if err == nil {
		err = s.db.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM plotgres.users WHERE id = $1)", id).Scan(&exists)
		if err == nil && !exists {
			err = errUserNotFound
		}
	}
	if err == nil {
		identities, err = s.identitiesOf(r.Context(), id)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Identities []identityBody `json:"identities"`
	}{identities})
}

func deleteIdentity(ctx context.Context, tx pgx.Tx, id, userID string) (issuer string, err error) {
	err = tx.QueryRow(ctx, "DELETE FROM plotgres.user_identities WHERE id = $1 AND user_id = $2 RETURNING issuer", id, userID).Scan(&issuer)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errIdentityNotFound
	}
	if err != nil {
		return "", fmt.Errorf("remove identity: %w", err)
	}
	return issuer, nil
}

// removed is what an event says about an identity.
func (s *Service) removed(issuer string) []audit.Change {
	name := &issuer
	if configured := s.methods.nameOf(issuer); configured != nil {
		name = configured
	}
	return []audit.Change{{Field: "provider", Old: name}}
}

// removeOwnIdentity keeps the sessions: whoever removes it is signed in, and can end the
// others.
func (s *Service) removeOwnIdentity(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	id, err := pathID(r, errIdentityNotFound)
	if err == nil {
		err = s.asOneself(r, func(tx pgx.Tx) error {
			issuer, err := deleteIdentity(ctx, tx, id, user.ID)
			if err != nil {
				return err
			}
			var hasPassword bool
			if err := tx.QueryRow(ctx, "SELECT password_hash IS NOT NULL FROM plotgres.users WHERE id = $1", user.ID).Scan(&hasPassword); err != nil {
				return fmt.Errorf("find password: %w", err)
			}
			if !hasPassword || s.methods.PasswordsOff {
				return errOnlyIdentity
			}
			return recordOn(ctx, tx, audit.IdentityRemoved, user.ID, user.Name, s.removed(issuer)...)
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "provider disconnected", slog.String("user_id", user.ID))
	w.WriteHeader(http.StatusNoContent)
}

// removeIdentity also ends the sessions of the user, because it is not known which of
// them started with the identity.
func (s *Service) removeIdentity(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userID, err := pathID(r, errUserNotFound)
	var id pgtype.UUID
	if err == nil && id.Scan(r.PathValue("identity_id")) != nil {
		err = errIdentityNotFound
	}
	if err == nil {
		err = s.asAdministrator(r, func(tx pgx.Tx, administrators []string) error {
			var name string
			if err := tx.QueryRow(ctx, "SELECT name FROM plotgres.users WHERE id = $1 FOR UPDATE", userID).Scan(&name); err != nil {
				return notFoundOr(err, "lock user")
			}
			issuer, err := deleteIdentity(ctx, tx, id.String(), userID)
			if err != nil {
				return err
			}
			if len(administrators) > 0 {
				left, err := s.administratorsWhoCanSignIn(ctx, tx)
				if err != nil {
					return err
				}
				if len(left) == 0 {
					return errLastAdministrator
				}
			}
			if err := revokeSessions(ctx, tx, userID); err != nil {
				return err
			}
			return recordOn(ctx, tx, audit.IdentityRemoved, userID, name, s.removed(issuer)...)
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "provider disconnected by an administrator", actor(r), slog.String("user_id", userID))
	w.WriteHeader(http.StatusNoContent)
}
