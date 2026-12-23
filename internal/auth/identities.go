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
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Methods are the ways to sign in.
type Methods struct {
	PasswordsOff bool
	Providers    []Provider
	// Keys encrypt second factors. RequireSecondFactor is what the environment decides, or nil if
	// administrators do.
	Keys                *secret.Keyring
	RequireSecondFactor *bool
}

// Provider is an identity provider, whatever its protocol.
type Provider struct {
	ID   string
	Name string
	// Issuers are whose people the provider can sign in.
	Issuers []Issuer
	// RedirectURL is what has to be registered at the provider.
	RedirectURL string
	// EntityID is the name of Plotgres at a provider with SAML, and MetadataURL is where the
	// provider can read what it has to know. Both are empty for others.
	EntityID, MetadataURL string
	// Problem says why nobody can sign in with the provider at the moment, for administrators,
	// or nothing. It is nil for a provider that does not know.
	Problem  func() string
	Settings []config.Setting
	// Groups is empty if the groups of its people are not read.
	Groups config.Groups
}

// Issuer is whose people a provider can sign in.
type Issuer struct {
	URL string
	// Current replaces URL if the provider says itself what it is called. If it cannot be
	// reached, that is the last name that is known. It returns nothing if there is none.
	Current func() string
	// Domains are those whose people are let in. Empty means everyone.
	Domains []string
}

func (i Issuer) name() string {
	if i.Current != nil {
		return i.Current()
	}
	return i.URL
}

// accepts reports whether the provider lets someone in who has this domain. It is empty if
// it is not known.
func (i Issuer) accepts(domain string) bool {
	return len(i.Domains) == 0 || slices.Contains(i.Domains, domain)
}

// find returns nil if no provider with this issuer is configured any more. Never look for
// one by its name, which is only shown.
func (m Methods) find(issuer string) (*Provider, Issuer) {
	for n := range m.Providers {
		for _, i := range m.Providers[n].Issuers {
			if i.name() == issuer {
				return &m.Providers[n], i
			}
		}
	}
	return nil, Issuer{}
}

func (m Methods) nameOf(issuer string) *string {
	if provider, _ := m.find(issuer); provider != nil {
		return &provider.Name
	}
	return nil
}

// label is for people. Without a configured provider, only the issuer is known.
func (m Methods) label(issuer string) string {
	if name := m.nameOf(issuer); name != nil {
		return *name
	}
	return issuer
}

// connecting returns the names of the providers that may vouch for an email. Those that the
// user is connected to are left out.
func (m Methods) connecting(email string, connected []string) (names []string) {
	_, domain, _ := strings.Cut(email, "@")
	if !isASCII(email) {
		return nil
	}
	for _, p := range m.Providers {
		if slices.ContainsFunc(p.Issuers, func(i Issuer) bool {
			return slices.Contains(i.Domains, domain) && !slices.Contains(connected, i.name())
		}) {
			names = append(names, p.Name)
		}
	}
	return names
}

func isASCII(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return r > unicode.MaxASCII })
}

// opens reports whether someone can sign in with an identity now, as far as it is known
// here: the provider can have removed them.
func (m Methods) opens(issuer, domain string) bool {
	provider, found := m.find(issuer)
	return provider != nil && found.accepts(domain)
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
	// Email is empty unless the provider verified it, because a new account gets it.
	Email string
	// MayConnect is set if the operator lets the provider vouch for the domain of Email. Only
	// then can it connect the person to the account that has this email.
	MayConnect bool
	// Domain is what the list of allowed domains is compared with, or empty if it is not known.
	Domain string
	Name   string
	// NewRole is for someone who has no account yet. If it is empty, they get none.
	NewRole server.Role
	// ProviderID is Provider.ID, whose groups these are.
	ProviderID string
	// Groups is nil if they are not read.
	Groups *Groups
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
		ended   bool
	)
	if err == nil {
		err = store.InTx(ctx, s.db, func(tx pgx.Tx) (err error) {
			groups, err := s.groupsMatter(ctx, tx)
			if err != nil {
				return err
			}
			if user, err = s.findPerson(ctx, tx, person, provider, groups); err != nil {
				return err
			}
			if groups {
				active, err := s.applyGroups(ctx, tx, &user, person, signsIn)
				if err != nil {
					return err
				}
				if ended = !active; ended {
					return nil // What the groups gave has to end, although nobody signs in.
				}
			}
			if session, err = createSessionWithoutPassword(ctx, tx, user.ID); err != nil {
				return err
			}
			if err := limitSessions(ctx, tx, &user.ID); err != nil {
				return err
			}
			if err := s.endReplacedSession(tx, r); err != nil {
				return err
			}
			return audit.Record(ctx, tx, audit.Event{Action: audit.SignedIn, Actor: &audit.Named{ID: user.ID, Name: user.Name}, Changes: through(provider)})
		})
	}
	if err == nil && ended {
		err = errNoGroup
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
// allowed. The user is returned even with an error if they are known. groups is whether their role
// can change right after this.
func (s *Service) findPerson(ctx context.Context, tx pgx.Tx, person Person, provider string, groups bool) (user accountBody, err error) {
	// Before findIdentity, which locks the user. It can find that the identity is gone, and
	// then someone new needs this lock.
	if err := lockIdentities(ctx, tx); err != nil {
		return accountBody{}, err
	}
	if groups { // They can take the role away from one.
		if _, err := lockAdministrators(ctx, tx); err != nil {
			return accountBody{}, err
		}
	}
	if user, err = findIdentity(ctx, tx, person); !errors.Is(err, pgx.ErrNoRows) {
		return user, err
	}
	// Emails are compared in lower case, and other letters can become the ones of someone else.
	if person.Email == "" || !isASCII(person.Email) {
		return accountBody{}, errNoAccount
	}

	var active, byEmail, other bool
	err = tx.QueryRow(ctx, "SELECT id, email, name, role, active, connect_by_email FROM plotgres.users WHERE email = $1 FOR UPDATE", normalizeEmail(person.Email)).
		Scan(&user.ID, &user.Email, &user.Name, &user.Role, &active, &byEmail)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return s.createPerson(ctx, tx, person, provider)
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
	if !byEmail || !person.MayConnect {
		return user, errNotByEmail
	}
	// Whoever has the link is not needed any more to get in, and may be someone else.
	if err := deletePasswordLinks(ctx, tx, user.ID); err != nil {
		return user, err
	}
	return user, addIdentity(ctx, tx, person, provider, user, audit.IdentityAdded)
}

// lockIdentities makes sign-ins through providers and additions of identities run one after
// the other. Otherwise two first sign-ins of the same person could both find nothing. It
// always comes before the lock of a user, and is held only for a few statements. The number
// stands for nothing else.
func lockIdentities(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(7203684113)"); err != nil {
		return fmt.Errorf("wait for other sign-ins through providers: %w", err)
	}
	return nil
}

// findIdentity returns pgx.ErrNoRows if the person is new. The transaction must have called
// lockIdentities.
func findIdentity(ctx context.Context, tx pgx.Tx, person Person) (user accountBody, err error) {
	const byIdentity = "SELECT user_id FROM plotgres.user_identities WHERE issuer = $1 AND subject = $2"
	var userID string
	if err := tx.QueryRow(ctx, byIdentity, person.Issuer, person.Subject).Scan(&userID); err != nil {
		return accountBody{}, err
	}
	// Whoever removes an identity or deactivates a user locks the user first.
	var active, byGroups bool
	err = tx.QueryRow(ctx, "SELECT id, email, name, role, active, coalesce(group_account = 'ended', false) FROM plotgres.users WHERE id = $1 FOR UPDATE", userID).
		Scan(&user.ID, &user.Email, &user.Name, &user.Role, &active, &byGroups)
	if err != nil {
		return accountBody{}, err
	}
	// Someone whose account ended with their last group gets it back with the next one.
	if !active && (!byGroups || person.Groups == nil) {
		return user, errDeactivated
	}
	tag, err := tx.Exec(ctx, "UPDATE plotgres.user_identities SET last_used_at = now(), domain = nullif($4, ''), groups_ended_by_password = false WHERE issuer = $1 AND subject = $2 AND user_id = $3",
		person.Issuer, person.Subject, userID, person.Domain)
	if err != nil {
		return user, fmt.Errorf("use identity: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return accountBody{}, pgx.ErrNoRows
	}
	return user, nil
}

func (s *Service) createPerson(ctx context.Context, tx pgx.Tx, person Person, provider string) (accountBody, error) {
	role := person.NewRole
	if role == "" {
		// The groups give the role right after this. Without any, the account ends.
		given, err := s.groupsGiveRole(ctx, tx, person)
		if err != nil {
			return accountBody{}, err
		}
		if !given {
			return accountBody{}, errNoAccount
		}
		role = server.RoleViewer
	}
	if role == server.RoleAdministrator {
		return accountBody{}, errors.New("a provider cannot create administrators")
	}
	// The first user is the administrator, whom only the token from the log creates.
	if needed, err := setupNeeded(ctx, tx); err != nil {
		return accountBody{}, err
	} else if needed {
		return accountBody{}, errAdministratorFirst
	}
	a, err := newAccount(person.Email, nameFor(person), role)
	if err != nil {
		return accountBody{}, err
	}
	created, err := s.insertUser(ctx, tx, a, nil)
	if err != nil {
		return accountBody{}, err
	}
	if person.NewRole == "" {
		if _, err := tx.Exec(ctx, "UPDATE plotgres.users SET group_account = 'active' WHERE id = $1", created.ID); err != nil {
			return accountBody{}, fmt.Errorf("note that groups give the account: %w", err)
		}
	}
	user := accountBody{created.ID, created.Email, created.Name, created.Role}
	first := string(user.Role)
	return user, addIdentity(ctx, tx, person, provider, user, audit.AccountStarted, audit.Change{Field: "role", New: &first})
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
	_, err := tx.Exec(ctx, "INSERT INTO plotgres.user_identities (user_id, issuer, subject, domain, last_used_at) VALUES ($1, $2, $3, nullif($4, ''), now())",
		user.ID, person.Issuer, person.Subject, person.Domain)
	if err != nil {
		return fmt.Errorf("add identity: %w", err)
	}
	// The email connects an account once. Later it can be the address of someone else.
	if _, err := tx.Exec(ctx, "UPDATE plotgres.users SET connect_by_email = false WHERE id = $1", user.ID); err != nil {
		return fmt.Errorf("end connecting by email: %w", err)
	}
	return audit.Record(ctx, tx, audit.Event{Action: action, Actor: &audit.Named{ID: user.ID, Name: user.Name}, Changes: append(through(provider), changes...)})
}

// ConfirmPassword checks the password of the current user before they add another way in,
// such as a provider or a token. Otherwise a stolen session could open the account for ever. It
// answers a request that fails.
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
	owner, _, err := s.checkCredentials(ctx, user.Email, password)
	if err == nil && owner.ID != user.ID {
		err = errInvalidCredentials // Someone else has got the email since the request started.
	}
	attempt.outcome(ctx, err)
	if isRejection(err) {
		s.warn(r, "another way in was refused: wrong password", slog.String("user_id", user.ID))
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
	switch {
	case errors.Is(err, server.ErrNotSignedIn):
		err = errSignedOut
	case err == nil && current.ID != userID:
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
			if s.methods.readGroups() {
				if _, err := lockAdministrators(ctx, tx); err != nil {
					return err
				}
			}
			if err := lockUser(ctx, tx, userID); err != nil {
				return err
			}
			if err := checkSession(ctx, tx, current); err != nil {
				return err
			}
			user := accountOf(current)
			if err := connectIdentity(ctx, tx, person, provider, user); err != nil || person.Groups == nil {
				return err
			}
			// Now, and not only at the next sign-in, which would do the same.
			if _, err := s.applyGroups(ctx, tx, &user, person, connects); err != nil {
				return err
			}
			return limitSessions(ctx, tx, &userID)
		})
		if errors.Is(err, server.ErrSignInRequired) {
			err = errSignedOut
		}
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
	// GroupsReadAt is when the provider last said in which groups the person is, and GroupCount how
	// many it named. GroupsProblem is a GroupProblem of the last sign-in. All are null if there
	// is nothing to say.
	GroupsReadAt  *time.Time `json:"groups_read_at"`
	GroupCount    *int       `json:"group_count"`
	GroupsProblem *string    `json:"groups_problem"`
	// GroupsEnded is whether a sign-in with a password ended what the groups gave, and one through this
	// provider can bring it back.
	GroupsEnded bool `json:"groups_ended_by_password"`
}

func (s *Service) identitiesOf(ctx context.Context, userID string) ([]identityBody, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT id, NULL::text, issuer, created_at, last_used_at, groups_read_at, group_count, groups_problem, groups_ended_by_password
		FROM plotgres.user_identities WHERE user_id = $1 ORDER BY created_at, id`, userID)
	identities, err := pgx.CollectRows(rows, pgx.RowToStructByPos[identityBody])
	if err != nil {
		return nil, fmt.Errorf("list identities: %w", err)
	}
	for i := range identities {
		provider, _ := s.methods.find(identities[i].Issuer)
		if provider != nil {
			identities[i].Provider = &provider.Name
		}
		identities[i].GroupsEnded = identities[i].GroupsEnded && provider != nil && provider.Groups.Source != ""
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
		"One who was never connected to a provider is connected when they sign in there, if it confirms their email. Otherwise see https://sealos.github.io/plotgres/sign-in/")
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
func (s *Service) getMethodSettings(w http.ResponseWriter, r *http.Request) {
	type settingsBody struct {
		providerBody
		RedirectURL string           `json:"redirect_url"`
		EntityID    string           `json:"entity_id,omitempty"`
		MetadataURL string           `json:"metadata_url,omitempty"`
		Problem     string           `json:"problem,omitempty"`
		Settings    []config.Setting `json:"settings"`
	}
	providers := []settingsBody{}
	for _, p := range s.methods.Providers {
		problem := ""
		if p.Problem != nil {
			problem = p.Problem()
		}
		providers = append(providers, settingsBody{providerBody{p.ID, p.Name}, p.RedirectURL, p.EntityID, p.MetadataURL, problem, p.Settings})
	}
	required, err := s.secondFactorRequired(r.Context(), s.db)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Password  bool           `json:"password"`
		Providers []settingsBody `json:"providers"`
		// SecondFactorRequired is for everyone with a password. If the environment decides it, nobody
		// can change it here.
		SecondFactorRequired bool `json:"second_factor_required"`
		SecondFactorFixed    bool `json:"second_factor_set_by_environment"`
	}{!s.methods.PasswordsOff, providers, required, s.methods.RequireSecondFactor != nil})
}

func (s *Service) getOwnMethods(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	type ownProvider struct {
		providerBody
		// CanConnect is false once the user is connected to each issuer of the provider.
		CanConnect bool `json:"can_connect"`
	}
	body := struct {
		Password    bool           `json:"password"`
		HasPassword bool           `json:"has_password"`
		Providers   []ownProvider  `json:"providers"`
		Identities  []identityBody `json:"identities"`
		// SecondFactor is only for the password.
		SecondFactor ownSecondFactor `json:"second_factor"`
	}{Password: !s.methods.PasswordsOff, Providers: []ownProvider{}}
	err := s.db.QueryRow(ctx, "SELECT password_hash IS NOT NULL FROM plotgres.users WHERE id = $1", user.ID).Scan(&body.HasPassword)
	if err == nil {
		body.Identities, err = s.identitiesOf(ctx, user.ID)
	}
	if err == nil {
		body.SecondFactor, err = s.ownSecondFactor(ctx, user.ID)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, p := range s.methods.Providers {
		free := slices.ContainsFunc(p.Issuers, func(issuer Issuer) bool {
			return !slices.ContainsFunc(body.Identities, func(identity identityBody) bool { return identity.Issuer == issuer.name() })
		})
		body.Providers = append(body.Providers, ownProvider{providerBody{p.ID, p.Name}, free})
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

// hasIdentity reports whether a user, who must be locked, is connected to any provider.
func hasIdentity(ctx context.Context, tx pgx.Tx, userID string) (connected bool, err error) {
	err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM plotgres.user_identities WHERE user_id = $1)", userID).Scan(&connected)
	if err != nil {
		return false, fmt.Errorf("find identities: %w", err)
	}
	return connected, nil
}

// deleteIdentity also ends what the groups there gave. The caller settles the role. A lower one
// stays, whoever disconnects the provider: that says nothing about the role.
func (s *Service) deleteIdentity(ctx context.Context, tx pgx.Tx, id, userID, name string, record recorder) (issuer string, err error) {
	if err := s.endUnconfirmed(ctx, tx, userID, name, id, nil, record); err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, "DELETE FROM plotgres.user_identities WHERE id = $1 AND user_id = $2 RETURNING issuer", id, userID).Scan(&issuer)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errIdentityNotFound
	}
	if err != nil {
		return "", fmt.Errorf("remove identity: %w", err)
	}
	// It can have been allowed again while the user was connected.
	if _, err := tx.Exec(ctx, "UPDATE plotgres.users SET connect_by_email = false WHERE id = $1", userID); err != nil {
		return "", fmt.Errorf("end connecting by email: %w", err)
	}
	return issuer, nil
}

// removed is what an event says about an identity.
func (s *Service) removed(issuer string) []audit.Change {
	name := s.methods.label(issuer)
	return []audit.Change{{Field: "provider", Old: &name}}
}

// disconnectAll removes every identity of a user, who must be locked, and returns the names
// of the providers. record gets each one. The transaction has called lockAdministrators, because
// the role can change with it.
func (s *Service) disconnectAll(ctx context.Context, tx pgx.Tx, userID, name string, record recorder) ([]string, error) {
	rows, _ := tx.Query(ctx, "SELECT id::text FROM plotgres.user_identities WHERE user_id = $1 ORDER BY created_at, id", userID)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("list identities: %w", err)
	}
	var names []string
	for _, id := range ids {
		issuer, err := s.deleteIdentity(ctx, tx, id, userID, name, record)
		if err != nil {
			return nil, err
		}
		if err := record(userID, name, audit.IdentityRemoved, s.removed(issuer)...); err != nil {
			return nil, err
		}
		names = append(names, s.methods.label(issuer))
	}
	return names, s.settleRoles(ctx, tx, []string{userID}, false, record)
}

// removeOwnIdentity keeps the sessions: whoever removes it is signed in, and can end the
// others.
func (s *Service) removeOwnIdentity(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	id, err := pathID(r, errIdentityNotFound)
	if err == nil {
		err = s.asOneselfWithRole(r, func(tx pgx.Tx) error {
			record := recordBy(ctx, tx)
			issuer, err := s.deleteIdentity(ctx, tx, id, user.ID, user.Name, record)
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
			if err := recordOn(ctx, tx, audit.IdentityRemoved, user.ID, user.Name, s.removed(issuer)...); err != nil {
				return err
			}
			return s.settleRoles(ctx, tx, []string{user.ID}, false, record)
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "provider disconnected", slog.String("user_id", user.ID))
	w.WriteHeader(http.StatusNoContent)
}

// checkWayIn refuses a change after which a user could not sign in again.
func (s *Service) checkWayIn(ctx context.Context, tx pgx.Tx, userID string) error {
	rows, _ := tx.Query(ctx, "SELECT "+userColumns+" FROM plotgres.users WHERE id = $1", userID)
	user, err := pgx.CollectExactlyOneRow(rows, s.scanUser)
	if err != nil {
		return notFoundOr(err, "find user")
	}
	if !s.canSignIn(user) {
		return errOnlyIdentity
	}
	return nil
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
			record := recordBy(ctx, tx)
			issuer, err := s.deleteIdentity(ctx, tx, id.String(), userID, name, record)
			if err != nil {
				return err
			}
			if err := s.settleRoles(ctx, tx, []string{userID}, true, record); err != nil {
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
			if userID == server.CurrentUser(ctx).ID {
				if err := s.checkWayIn(ctx, tx, userID); err != nil {
					return err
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
