// Package auth owns users and sessions: first-run setup, sign-in, passwords and
// the administration of users.
package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/themes"
)

// Service implements authentication on the metadata database.
type Service struct {
	db     *pgxpool.Pool
	logger *slog.Logger
	hasher *hasher
	// plainHTTP is set when the operator configures an http:// public address.
	plainHTTP bool
	methods   Methods
	addresses *limiter
	accounts  *limiter
	// attempts holds one element for each attempt in progress.
	attempts chan struct{}
	bodies   chan struct{} // those that ReadPublic reads
	// publicOrigin is what links in messages start with. Nothing of a request is, because
	// whoever sends it can choose it.
	publicOrigin string
	outbox       *delivery.Outbox
	// resets limits how often one address can ask for a new password.
	resets    *limiter
	forgotten chan forgottenPassword
	now       func() time.Time // for second factors
}

// New returns a Service. publicOrigin is server.Options.PublicOrigin. It is required if
// outbox can send email.
func New(db *pgxpool.Pool, logger *slog.Logger, publicOrigin string, outbox *delivery.Outbox, methods Methods) *Service {
	s := &Service{
		db:        db,
		logger:    logger,
		hasher:    newHasher(),
		plainHTTP: strings.HasPrefix(publicOrigin, "http://"),
		methods:   methods,
		// People behind one address share its budget, so it is the larger one.
		addresses: newLimiter(20, time.Second, time.Minute),
		accounts:  newLimiter(5, 500*time.Millisecond, 8*time.Second),
		attempts:  make(chan struct{}, parallelAttempts),
		bodies:    make(chan struct{}, parallelAttempts),

		publicOrigin: publicOrigin,
		outbox:       outbox,
		resets:       newLimiter(10, 30*time.Second, 10*time.Minute),
		forgotten:    make(chan forgottenPassword, waitingRequests),
		now:          time.Now,
	}
	outbox.Compose(delivery.Invitation, s.composeInvitation)
	outbox.Compose(delivery.PasswordReset, s.composePasswordReset)
	outbox.Compose(delivery.PasswordForgotten, s.composePasswordForgotten)
	return s
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/setup", Access: server.Public, WhileLooking: true, Handler: http.HandlerFunc(s.getSetup)},
		{Method: http.MethodPost, Path: "/api/setup", Access: server.Public, Handler: http.HandlerFunc(s.postSetup)},

		{Method: http.MethodPost, Path: "/api/session", Access: server.Public, Handler: http.HandlerFunc(s.signIn)},
		// Public, so that signing out also works when the session has ended.
		{Method: http.MethodDelete, Path: "/api/session", Access: server.Public, EndsLooking: true, Handler: http.HandlerFunc(s.signOut)},

		{Method: http.MethodPost, Path: "/api/look", Access: server.Administrator, Handler: http.HandlerFunc(s.beginLook)},
		{Method: http.MethodDelete, Path: "/api/look", Access: server.SignedIn, EndsLooking: true, Handler: http.HandlerFunc(s.endLook)},

		{Method: http.MethodGet, Path: "/api/sign-in", Access: server.Public, WhileLooking: true, Handler: http.HandlerFunc(s.getMethods)},
		{Method: http.MethodGet, Path: "/api/sign-in/settings", Access: server.Administrator, Handler: http.HandlerFunc(s.getMethodSettings)},
		{Method: http.MethodPut, Path: "/api/sign-in/settings", Access: server.Administrator, Handler: http.HandlerFunc(s.putMethodSettings)},
		{Method: http.MethodPost, Path: "/api/second-factor", Access: server.Public, Handler: http.HandlerFunc(s.beginRequiredSetup)},

		{Method: http.MethodGet, Path: "/api/account", Access: server.SignedIn, WhileLooking: true, Handler: http.HandlerFunc(s.getAccount)},
		{Method: http.MethodPatch, Path: "/api/account", Access: server.SignedIn, Handler: http.HandlerFunc(s.updateAccount)},
		{Method: http.MethodPut, Path: "/api/account/password", Access: server.SignedIn, Handler: http.HandlerFunc(s.changePassword)},
		{Method: http.MethodGet, Path: "/api/account/sessions", Access: server.SignedIn, Handler: http.HandlerFunc(s.listOwnSessions)},
		{Method: http.MethodDelete, Path: "/api/account/sessions", Access: server.SignedIn, Handler: http.HandlerFunc(s.endOtherSessions)},
		{Method: http.MethodDelete, Path: "/api/account/sessions/{id}", Access: server.SignedIn, Handler: http.HandlerFunc(s.endOwnSession)},
		{Method: http.MethodGet, Path: "/api/account/identities", Access: server.SignedIn, Handler: http.HandlerFunc(s.getOwnMethods)},
		{Method: http.MethodDelete, Path: "/api/account/identities/{id}", Access: server.SignedIn, Handler: http.HandlerFunc(s.removeOwnIdentity)},
		{Method: http.MethodPost, Path: "/api/account/second-factor", Access: server.SignedIn, Handler: http.HandlerFunc(s.beginSetup)},
		{Method: http.MethodPut, Path: "/api/account/second-factor", Access: server.SignedIn, Handler: http.HandlerFunc(s.finishSetup)},
		{Method: http.MethodDelete, Path: "/api/account/second-factor", Access: server.SignedIn, Handler: http.HandlerFunc(s.removeOwnSecondFactor)},

		// Public, because the token in the body is what identifies the person.
		{Method: http.MethodPost, Path: "/api/password-link/check", Access: server.Public, Handler: http.HandlerFunc(s.checkPasswordLink)},
		{Method: http.MethodPost, Path: "/api/password-link", Access: server.Public, Handler: http.HandlerFunc(s.choosePassword)},
		{Method: http.MethodPost, Path: "/api/password-reset", Access: server.Public, Handler: http.HandlerFunc(s.forgotPassword)},

		{Method: http.MethodGet, Path: "/api/people", Access: server.SignedIn, Handler: http.HandlerFunc(s.listPeople)},

		{Method: http.MethodGet, Path: "/api/users", Access: server.Administrator, Handler: http.HandlerFunc(s.listUsers)},
		{Method: http.MethodPost, Path: "/api/users", Access: server.Administrator, Handler: http.HandlerFunc(s.createUser)},
		{Method: http.MethodPatch, Path: "/api/users/{id}", Access: server.Administrator, Handler: http.HandlerFunc(s.updateUser)},
		{Method: http.MethodPut, Path: "/api/users/{id}/password", Access: server.Administrator, Handler: http.HandlerFunc(s.setUserPassword)},
		{Method: http.MethodPost, Path: "/api/users/{id}/password-link", Access: server.Administrator, Handler: http.HandlerFunc(s.resetPassword)},
		{Method: http.MethodPost, Path: "/api/users/{id}/invitation", Access: server.Administrator, Handler: http.HandlerFunc(s.inviteAgain)},
		{Method: http.MethodDelete, Path: "/api/users/{id}/sessions", Access: server.Administrator, Handler: http.HandlerFunc(s.endUserSessions)},
		{Method: http.MethodDelete, Path: "/api/users/{id}/second-factor", Access: server.Administrator, Handler: http.HandlerFunc(s.resetSecondFactor)},
		{Method: http.MethodGet, Path: "/api/users/{id}/identities", Access: server.Administrator, Handler: http.HandlerFunc(s.listIdentities)},
		{Method: http.MethodDelete, Path: "/api/users/{id}/identities/{identity_id}", Access: server.Administrator, Handler: http.HandlerFunc(s.removeIdentity)},

		{Method: http.MethodGet, Path: "/api/groups", Access: server.Administrator, Handler: http.HandlerFunc(s.listMappings)},
		{Method: http.MethodPost, Path: "/api/groups", Access: server.Administrator, Handler: http.HandlerFunc(s.createMapping)},
		{Method: http.MethodGet, Path: "/api/groups/{id}", Access: server.Administrator, Handler: http.HandlerFunc(s.getMapping)},
		{Method: http.MethodPut, Path: "/api/groups/{id}", Access: server.Administrator, Handler: http.HandlerFunc(s.updateMapping)},
		{Method: http.MethodDelete, Path: "/api/groups/{id}", Access: server.Administrator, Handler: http.HandlerFunc(s.deleteMapping)},
		{Method: http.MethodPut, Path: "/api/group-settings", Access: server.Administrator, Handler: http.HandlerFunc(s.putGroupSettings)},
	}
}

func (s *Service) signIn(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		// Code is from the authenticator app, or a recovery code. Everything comes at once, so there
		// is no session that is only half signed in.
		Code string `json:"code"`
		// Ticket is that of beginRequiredSetup, whose second factor the code proves.
		Ticket string `json:"ticket"`
	}
	if !s.ReadPublic(w, r, &input) {
		return
	}
	if err := errors.Join(s.checkPasswordsOn(), checkPasswordSize(input.Password)); err != nil {
		s.fail(w, r, err)
		return
	}
	email := normalizeEmail(input.Email)
	attempt, ok := s.throttle(w, r, email)
	if !ok {
		return
	}
	defer attempt.end()

	ctx := r.Context()
	user, passwordHash, err := s.checkCredentials(ctx, email, input.Password)
	var (
		session  string
		ended    bool
		passed   bool
		recovery []string
		theme    themes.Chosen
	)
	codeRefused := false
	if err == nil {
		passed, err = s.passSecondFactor(ctx, user, passwordHash, input.Code, false, func(pgx.Tx) error { return nil })
		codeRefused = refusesCode(err)
		if errors.Is(err, errChangedMeanwhile) {
			err = errInvalidCredentials // As createSession says it.
		}
	}
	if err == nil {
		err = store.InTx(ctx, s.db, func(tx pgx.Tx) (err error) {
			ends, err := s.prepareGroups(ctx, tx, user.ID)
			if err != nil {
				return err
			}
			// First, before the sessions. Revocations have the same order, and the opposite one could
			// deadlock with them.
			if err := lockUser(ctx, tx, user.ID); err != nil {
				return err
			}
			var passwordOnly bool
			if recovery, passwordOnly, err = s.settleSecondFactor(ctx, tx, user, passed, input.Ticket, input.Code); err != nil {
				return err
			}
			if session, err = createSession(ctx, tx, user.ID, passwordHash, passwordOnly); err != nil {
				return err
			}
			if err := s.endReplacedSession(tx, r); err != nil {
				return err
			}
			if recovery != nil { // The others did not prove the second factor that is there now.
				if _, _, err := deleteSessions(ctx, tx, "user_id = $1 AND token_hash <> $2", user.ID, hashToken(session)); err != nil {
					return err
				}
			}
			if ends {
				active, err := s.endWithPassword(ctx, tx, &user)
				if err != nil {
					return err
				}
				if ended = !active; ended {
					return nil // As in SignInFrom.
				}
			}
			if err := limitSessions(ctx, tx, &user.ID); err != nil {
				return err
			}
			if theme, err = themes.ChosenBy(ctx, tx, user.ID); err != nil {
				return err
			}
			return audit.Record(ctx, tx, audit.Event{Action: audit.SignedIn, Actor: &audit.Named{ID: user.ID, Name: user.Name}})
		})
	}
	if err == nil && ended {
		err = errNoGroup
	}
	attempt.outcome(ctx, err)
	if asksForFactor(err) {
		s.recordAsked(r, user)
	}
	if err != nil {
		if isRejection(err) {
			attrs := []slog.Attr{slog.Bool("known_account", user.ID != "")}
			if user.ID != "" {
				attrs = append(attrs, slog.String("user_id", user.ID))
			}
			var changes []audit.Change
			if codeRefused {
				// Somebody has the password. That is worth more attention than a wrong one.
				attrs = append(attrs, slog.String("reason", reasonOf(err)))
				changes = append(changes, audit.Change{Field: "second_factor"})
			}
			s.warn(r, "sign-in failed", attrs...)
			s.recordFailedSignIn(r, user, changes...)
		}
		s.fail(w, r, err)
		return
	}
	s.info(r, "signed in", slog.String("user_id", user.ID))
	s.setSession(w, session)
	server.WriteJSON(w, http.StatusOK, struct {
		ownAccount
		// RecoveryCodes are there only once, after a second factor was set up.
		RecoveryCodes []string `json:"recovery_codes,omitempty"`
	}{ownAccount{user, theme, nil}, recovery})
}

// endReplacedSession is for a browser that is about to forget its old session.
func (s *Service) endReplacedSession(tx pgx.Tx, r *http.Request) error {
	if old, err := r.Cookie(s.cookieName()); err == nil {
		if _, err := tx.Exec(r.Context(), "DELETE FROM plotgres.sessions WHERE token_hash = $1", hashToken(old.Value)); err != nil {
			return fmt.Errorf("replace session: %w", err)
		}
	}
	return nil
}

// recordFailedSignIn does the same work whether the account exists or not. The email
// that was tried is left out: people also type their password there.
func (s *Service) recordFailedSignIn(r *http.Request, user accountBody, changes ...audit.Change) {
	s.recordAttempt(r, user, audit.SignInFailed, changes...)
}

// recordAsked is for a right password that is not enough by itself.
func (s *Service) recordAsked(r *http.Request, user accountBody) {
	s.info(r, "right password, second factor asked for", slog.String("user_id", user.ID))
	s.recordAttempt(r, user, audit.SecondFactorAsked)
}

func (s *Service) recordAttempt(r *http.Request, user accountBody, action audit.Action, changes ...audit.Change) {
	// Whoever hangs up early must not go unnoticed.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), recordTimeout)
	defer cancel()
	err := store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		event := audit.Event{Action: action, Changes: changes}
		if user.ID != "" {
			event.Target = audit.User(user.ID, user.Name)
		}
		return audit.Record(ctx, tx, event)
	})
	if err != nil {
		s.warn(r, "an attempt to sign in could not be recorded", slog.Any("error", err))
	}
}

// checkCredentials returns errInvalidCredentials for an unknown account, one
// without a password, a wrong password and an inactive user alike, after the same
// work. The user is returned
// even then if it exists, for the log and the audit events only.
func (s *Service) checkCredentials(ctx context.Context, email, password string) (user accountBody, passwordHash string, err error) {
	var (
		active bool
		stored *string
	)
	err = pgx.ErrNoRows
	if validEmail(email) {
		err = s.db.QueryRow(ctx, "SELECT id, email, name, role, active, password_hash FROM plotgres.users WHERE email = $1", email).
			Scan(&user.ID, &user.Email, &user.Name, &user.Role, &active, &stored)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return accountBody{}, "", fmt.Errorf("find user: %w", err)
	}
	if stored == nil {
		if err := s.hasher.verifyNothing(ctx, password); err != nil {
			return user, "", err
		}
		return user, "", errInvalidCredentials
	}
	valid, err := s.hasher.verify(ctx, password, *stored)
	if err != nil {
		return user, "", err
	}
	if !valid || !active {
		return user, "", errInvalidCredentials
	}
	return user, *stored, nil
}

// signOut always removes the cookie. A session that had already expired does not end by it.
func (s *Service) signOut(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(s.cookieName()); err == nil {
		ctx, user, valid := r.Context(), audit.Named{}, false
		err := store.InTx(ctx, s.db, func(tx pgx.Tx) error {
			// First, so that nobody begins to look as them meanwhile.
			if _, err := tx.Exec(ctx, "SELECT FROM plotgres.users WHERE id = (SELECT user_id FROM plotgres.sessions WHERE token_hash = $1) FOR UPDATE", hashToken(cookie.Value)); err != nil {
				return err
			}
			err := tx.QueryRow(ctx, `
				DELETE FROM plotgres.sessions s USING plotgres.users u
				WHERE s.token_hash = $1 AND u.id = s.user_id
				RETURNING u.id, u.name, `+access.ValidSession, hashToken(cookie.Value)).Scan(&user.ID, &user.Name, &valid)
			if err != nil || !valid {
				return err
			}
			if err := endLooksOf(ctx, tx, user.ID); err != nil {
				return err
			}
			return audit.Record(ctx, tx, audit.Event{Action: audit.SignedOut, Actor: &user})
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			s.fail(w, r, fmt.Errorf("delete session: %w", err))
			return
		}
		if err == nil && valid {
			s.info(r, "signed out", slog.String("user_id", user.ID))
		}
	}
	s.clearSession(w)
	w.WriteHeader(http.StatusNoContent)
}

// changePassword ends every other session of the user, and starts that of the browser
// that asked anew.
func (s *Service) changePassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	if err := errors.Join(s.checkPasswordsOn(), checkPassword(input.NewPassword), checkPasswordSize(input.CurrentPassword)); err != nil {
		s.fail(w, r, err)
		return
	}
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	// A stolen session must not allow guessing the password faster than sign-in.
	attempt, ok := s.throttle(w, r, user.Email)
	if !ok {
		return
	}
	defer attempt.end()
	session, err := func() (session string, err error) {
		_, oldHash, err := s.checkCredentials(ctx, user.Email, input.CurrentPassword)
		if err != nil {
			return "", err
		}
		newHash, err := s.hasher.hash(ctx, input.NewPassword)
		if err != nil {
			return "", err
		}
		err = s.asOneself(r, func(tx pgx.Tx) error {
			// For someone who signed in with something from groups it is no sign-in, because it does not confirm those. Otherwise the
			// tokens that they make next would last longer.
			tag, err := tx.Exec(ctx, `
				UPDATE plotgres.users u SET password_hash = $3, last_sign_in_at = CASE WHEN u.groups_confirmed_at IS NOT NULL OR `+access.HasGroups+` THEN last_sign_in_at ELSE now() END
				WHERE id = $1 AND password_hash = $2`, user.ID, oldHash, newHash)
			if err != nil {
				return fmt.Errorf("change password: %w", err)
			}
			if tag.RowsAffected() == 0 {
				return errInvalidCredentials
			}
			// Someone else can have asked for a link, or have one.
			if err := deletePasswordLinks(ctx, tx, user.ID); err != nil {
				return err
			}
			if session, err = s.renewSession(tx, r); err != nil {
				return err
			}
			if err := limitSessions(ctx, tx, &user.ID); err != nil {
				return err
			}
			return audit.Record(ctx, tx, audit.Event{Action: audit.PasswordChanged, Actor: audit.CurrentUser(ctx)})
		})
		return session, err
	}()
	attempt.outcome(ctx, err)
	if err != nil {
		if isRejection(err) {
			s.warn(r, "password change refused: wrong current password", slog.String("user_id", user.ID))
			// Not 401, which would mean that the session has ended.
			err = errWrongPassword
		}
		s.fail(w, r, err)
		return
	}
	s.info(r, "password changed", slog.String("user_id", user.ID))
	s.setSession(w, session)
	w.WriteHeader(http.StatusNoContent)
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func actor(r *http.Request) slog.Attr {
	return slog.String("actor_id", server.CurrentUser(r.Context()).ID)
}

func (s *Service) info(r *http.Request, event string, attrs ...slog.Attr) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(server.RequestAttrs(r.Context()), attrs...)...)
}

func (s *Service) warn(r *http.Request, event string, attrs ...slog.Attr) {
	s.logger.LogAttrs(r.Context(), slog.LevelWarn, event, append(server.RequestAttrs(r.Context()), attrs...)...)
}
