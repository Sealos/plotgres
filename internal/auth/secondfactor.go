package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// ticketLifetime is how long somebody can take to set up an app.
	ticketLifetime = 15 * time.Minute
	// freeFailures is how many wrong codes in a row stop nothing. Each one after them doubles
	// the time in which no code works, from firstStop to longestStop.
	freeFailures = 4
	firstStop    = time.Minute
	longestStop  = time.Hour

	// What a password is asked for, in the log.
	changeOfFactor = "a change of the second factor"
	newWayIn       = "a new way in, such as a token or a provider,"
)

var (
	// errChangedMeanwhile is for a password that was right when it was checked.
	errChangedMeanwhile = &server.APIError{Status: http.StatusConflict, Code: "password_changed",
		Message: "Your password has changed in the meantime. Try again."}
	errCodeRequired = &server.APIError{Status: http.StatusForbidden, Code: "second_factor_required",
		Message: "Enter the code from your authenticator app too."}
	errSetupRequired = &server.APIError{Status: http.StatusForbidden, Code: "second_factor_setup_required",
		Message: "This server asks everyone with a password for two-factor authentication. Set up an authenticator app first."}
	errWrongCode = &server.APIError{Status: http.StatusForbidden, Code: "wrong_code",
		Message: "This code is wrong, or it was used already. Wait for the next one, and check that the clock of your phone is right."}
	// errCodeUsed is only for somebody who is signed in. Anyone else gets errWrongCode, which does not say that the code was right.
	errCodeUsed = &server.APIError{Status: http.StatusForbidden, Code: "code_used",
		Message: "This code was used already, and each works once. Wait until the app shows the next one, and enter that."}
	errCodesStopped = &server.APIError{Status: http.StatusTooManyRequests, Code: "codes_stopped",
		Message: "Too many wrong codes. Codes from the app do not work for a while, up to an hour. A recovery code works at once. " +
			"If this was not you, someone knows your password: change it."}
	errInvalidTicket = &server.APIError{Status: http.StatusConflict, Code: "setup_expired",
		Message: "This took too long, or your password or two-factor authentication changed in the meantime. Start again."}
	errSecondFactorUnreadable = &server.APIError{Status: http.StatusConflict, Code: "second_factor_unreadable",
		Message: "The two-factor authentication cannot be read, because the server has another encryption key. Use a recovery code, or ask an administrator to reset it."}
	errNoSecondFactor     = &server.APIError{Status: http.StatusConflict, Code: "no_second_factor", Message: "Two-factor authentication is not set up."}
	errSecondFactorNeeded = &server.APIError{Status: http.StatusConflict, Code: "second_factor_is_required",
		Message: "This server asks everyone with a password for two-factor authentication, so you can only replace yours."}
	errOwnSecondFactor = &server.APIError{Status: http.StatusForbidden, Code: "own_second_factor",
		Message: "Change your own two-factor authentication on the page of your account, which asks for your password and a code."}
	errOwnSecondFactorFirst = &server.APIError{Status: http.StatusConflict, Code: "own_second_factor_first",
		Message: "Set up two-factor authentication for yourself first, on the page of your account. Otherwise you would be signed out now."}
	errSetByEnvironment = &server.APIError{Status: http.StatusConflict, Code: "set_by_environment",
		Message: "The environment variables of the server set this, so it cannot be changed here."}
)

func secretPurpose(userID string) string { return "second factor of " + userID }
func ticketPurpose(userID string) string { return "setup of a second factor of " + userID }

// factor is the second factor of a user, as it is stored.
type factor struct {
	id           string
	secret       []byte // encrypted
	lastPeriod   int64
	failures     int
	stoppedUntil *time.Time
}

// findFactor returns nil if the user has none. To change it, lock the user first.
func findFactor(ctx context.Context, db querier, userID string) (*factor, error) {
	var f factor
	err := db.QueryRow(ctx, "SELECT id::text, secret, last_period, failures, stopped_until FROM plotgres.second_factors WHERE user_id = $1", userID).
		Scan(&f.id, &f.secret, &f.lastPeriod, &f.failures, &f.stoppedUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find second factor: %w", err)
	}
	return &f, nil
}

func deleteFactor(ctx context.Context, tx pgx.Tx, userID string) (deleted bool, err error) {
	tag, err := tx.Exec(ctx, "DELETE FROM plotgres.second_factors WHERE user_id = $1", userID)
	if err != nil {
		return false, fmt.Errorf("delete second factor: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// passSecondFactor checks and uses up a code, for someone whose password was just checked. passed
// is false if they have no second factor. It has a transaction of its own, because a wrong code
// has to be counted although nothing else happens. check runs before a code is used up, once the
// user is locked. signedIn is whether it is for somebody with a session, see errCodeUsed.
func (s *Service) passSecondFactor(ctx context.Context, user accountBody, passwordHash, code string, signedIn bool, check func(pgx.Tx) error) (passed bool, err error) {
	var refusal error
	err = store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		passed, refusal = false, nil // It can run again.
		if err := lockUser(ctx, tx, user.ID); err != nil {
			return err
		}
		if err := check(tx); err != nil {
			return err
		}
		// Only someone with the present password may count wrong codes.
		var same bool
		if err := tx.QueryRow(ctx, "SELECT active AND password_hash IS NOT DISTINCT FROM $2 FROM plotgres.users WHERE id = $1", user.ID, passwordHash).Scan(&same); err != nil {
			return fmt.Errorf("check password: %w", err)
		}
		if !same {
			return errChangedMeanwhile
		}
		found, err := findFactor(ctx, tx, user.ID)
		if err != nil || found == nil {
			return err
		}
		switch code = normalizeCode(code); {
		case code == "":
			return errCodeRequired
		case recoveryCode.MatchString(code):
			refusal, err = s.useRecoveryCode(ctx, tx, user, code)
		case appCode.MatchString(code):
			refusal, err = s.useAppCode(ctx, tx, user.ID, *found, code, signedIn)
		default:
			refusal = errWrongCode // It can be neither, so it is no guess to count.
		}
		passed = err == nil && refusal == nil
		return err
	})
	return passed, errors.Join(err, refusal)
}

// refusesCode reports whether an error of passSecondFactor means that somebody has the password but
// no valid code. That is in the activity log, wherever it happens.
func refusesCode(err error) bool {
	return errors.Is(err, errWrongCode) || errors.Is(err, errCodesStopped)
}

// asksForFactor reports whether an error means that the password was right, and that it takes more.
func asksForFactor(err error) bool {
	return errors.Is(err, errCodeRequired) || errors.Is(err, errSetupRequired)
}

func (s *Service) useRecoveryCode(ctx context.Context, tx pgx.Tx, user accountBody, code string) (refusal, err error) {
	tag, err := tx.Exec(ctx, "DELETE FROM plotgres.recovery_codes WHERE user_id = $1 AND code_hash = $2", user.ID, hashToken(code))
	if err != nil {
		return nil, fmt.Errorf("use recovery code: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errWrongCode, nil // Not counted: nobody can guess one.
	}
	return nil, audit.Record(ctx, tx, audit.Event{Action: audit.RecoveryCodeUsed, Actor: &audit.Named{ID: user.ID, Name: user.Name}})
}

func (s *Service) useAppCode(ctx context.Context, tx pgx.Tx, userID string, f factor, code string, signedIn bool) (refusal, err error) {
	now := s.now()
	if f.stoppedUntil != nil && now.Before(*f.stoppedUntil) {
		return errCodesStopped, nil
	}
	secret, ok := s.methods.Keys.Open(secretPurpose(userID), f.secret)
	if !ok {
		return errSecondFactorUnreadable, nil
	}
	period, ok := matchCode(secret, code, now, f.lastPeriod)
	if !ok && signedIn && wasUsed(secret, code, now, f.lastPeriod) {
		// Usually they signed in with it a moment ago, for example to allow an application. It is no guess, so it does
		// not count, and is no sign that somebody else has the password.
		return errCodeUsed, nil
	}
	if !ok {
		_, err := tx.Exec(ctx, "UPDATE plotgres.second_factors SET failures = failures + 1, stopped_until = $2 WHERE user_id = $1", userID, stopAfter(f.failures+1, now))
		return errWrongCode, err
	}
	// Encrypted again, so that a former key is needed only until everyone has signed in.
	_, err = tx.Exec(ctx, "UPDATE plotgres.second_factors SET last_period = $2, failures = 0, stopped_until = NULL, secret = $3 WHERE user_id = $1",
		userID, period, s.methods.Keys.Seal(secretPurpose(userID), secret))
	return nil, err
}

// stopAfter returns until when no code works after some wrong ones in a row.
func stopAfter(failures int, now time.Time) *time.Time {
	over := failures - freeFailures
	if over <= 0 {
		return nil
	}
	stop := longestStop
	if over < 10 { // Beyond that the shift could overflow.
		stop = min(firstStop<<(over-1), longestStop)
	}
	until := now.Add(stop)
	return &until
}

// setupBody is what an authenticator app needs, and what brings the proof that it has it.
type setupBody struct {
	Secret string `json:"secret"`
	// Address is for the QR code.
	Address string `json:"address"`
	// Ticket has the secret for the server, which stores nothing until a code comes with it.
	Ticket string `json:"ticket"`
}

// stateOf changes with the password and with the second factor. A ticket is worth nothing in
// another state than that in which it was made.
func stateOf(passwordHash string, f *factor) []byte {
	id := ""
	if f != nil {
		id = f.id
	}
	hash := sha256.Sum256([]byte(id + "\x00" + passwordHash))
	return hash[:]
}

func (s *Service) newSetup(user accountBody, passwordHash string, f *factor) setupBody {
	secret := newCodeSecret()
	content := binary.BigEndian.AppendUint64(nil, uint64(s.now().Add(ticketLifetime).Unix())) //nolint:gosec // Never negative.
	content = append(append(content, stateOf(passwordHash, f)...), secret...)
	return setupBody{
		Secret: base32Text.EncodeToString(secret), Address: codeAddress(secret, user.Email, s.publicOrigin),
		Ticket: base32Text.EncodeToString(s.methods.Keys.Seal(ticketPurpose(user.ID), content)),
	}
}

// addFactor stores the second factor of a ticket if the code proves that an app has it, in place
// of the one that is there. The user must be locked. The recovery codes are shown only now.
func (s *Service) addFactor(ctx context.Context, tx pgx.Tx, user accountBody, ticket, code string) (recovery []string, err error) {
	var passwordHash *string
	if err := tx.QueryRow(ctx, "SELECT password_hash FROM plotgres.users WHERE id = $1", user.ID).Scan(&passwordHash); err != nil {
		return nil, fmt.Errorf("find password: %w", err)
	}
	before, err := findFactor(ctx, tx, user.ID)
	if err != nil {
		return nil, err
	}
	sealed, err := base32Text.DecodeString(ticket)
	content, ok := s.methods.Keys.Open(ticketPurpose(user.ID), sealed)
	const head = 8 + sha256.Size
	if err != nil || !ok || len(content) != head+codeSecretLength || passwordHash == nil {
		return nil, errInvalidTicket
	}
	now := s.now()
	if ends := binary.BigEndian.Uint64(content); uint64(now.Unix()) >= ends || !bytes.Equal(content[8:head], stateOf(*passwordHash, before)) { //nolint:gosec // Never negative.
		return nil, errInvalidTicket
	}
	secret := content[head:]
	period, ok := matchCode(secret, normalizeCode(code), now, 0)
	if !ok {
		return nil, errWrongCode
	}
	if _, err := deleteFactor(ctx, tx, user.ID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO plotgres.second_factors (user_id, secret, last_period) VALUES ($1, $2, $3)",
		user.ID, s.methods.Keys.Seal(secretPurpose(user.ID), secret), period); err != nil {
		return nil, fmt.Errorf("store second factor: %w", err)
	}
	recovery = newRecoveryCodes()
	hashes := make([][]byte, len(recovery))
	for i, one := range recovery {
		hashes[i] = hashToken(normalizeCode(one))
	}
	if _, err := tx.Exec(ctx, "INSERT INTO plotgres.recovery_codes (user_id, code_hash) SELECT $1, unnest($2::bytea[])", user.ID, hashes); err != nil {
		return nil, fmt.Errorf("store recovery codes: %w", err)
	}
	return recovery, audit.Record(ctx, tx, audit.Event{Action: audit.SecondFactorAdded, Actor: &audit.Named{ID: user.ID, Name: user.Name}})
}

// secondFactorRequired is whether everyone with a password needs one.
func (s *Service) secondFactorRequired(ctx context.Context, db querier) (required bool, err error) {
	if fixed := s.methods.RequireSecondFactor; fixed != nil {
		return *fixed, nil
	}
	if err := db.QueryRow(ctx, "SELECT second_factor_required FROM plotgres.instance_settings").Scan(&required); err != nil {
		return false, fmt.Errorf("find whether a second factor is required: %w", err)
	}
	return required, nil
}

// holdSecondFactorRequired is the same for a change that depends on it: until its end, nobody can
// begin to require one, so whoever does so sees the sessions that it made. Lock the user first.
func (s *Service) holdSecondFactorRequired(ctx context.Context, tx pgx.Tx) (bool, error) {
	if s.methods.RequireSecondFactor == nil {
		if _, err := tx.Exec(ctx, "SELECT FROM plotgres.instance_settings FOR SHARE"); err != nil {
			return false, fmt.Errorf("lock settings: %w", err)
		}
	}
	return s.secondFactorRequired(ctx, tx)
}

// settleSecondFactor decides, for a sign-in with a password, whether what was proven is enough
// now. The user must be locked. With a ticket, it stores the second factor of it.
func (s *Service) settleSecondFactor(ctx context.Context, tx pgx.Tx, user accountBody, passed bool, ticket, code string) (recovery []string, passwordOnly bool, err error) {
	// It can have been added since the password was checked.
	found, err := findFactor(ctx, tx, user.ID)
	switch {
	case err != nil:
		return nil, false, err
	case found != nil && !passed:
		return nil, false, errCodeRequired
	case found != nil:
		return nil, false, nil
	}
	required, err := s.holdSecondFactorRequired(ctx, tx)
	switch {
	case err != nil:
		return nil, false, err
	case !required:
		return nil, true, nil
	case ticket == "":
		return nil, false, errSetupRequired
	}
	recovery, err = s.addFactor(ctx, tx, user, ticket, code)
	return recovery, false, err
}

// beginRequiredSetup is for someone who cannot sign in before they have a second factor. The
// password is what they have, so it is asked for here and once more with the code.
func (s *Service) beginRequiredSetup(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !s.ReadPublic(w, r, &input) {
		return
	}
	if err := errors.Join(s.checkPasswordsOn(), checkPasswordSize(input.Password)); err != nil {
		s.fail(w, r, err)
		return
	}
	ctx := r.Context()
	// Before the password. Otherwise this would tell whether it is right, without a trace of that.
	required, err := s.secondFactorRequired(ctx, s.db)
	if err == nil && !required {
		err = errNoSecondFactor
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	email := normalizeEmail(input.Email)
	attempt, ok := s.throttle(w, r, email)
	if !ok {
		return
	}
	defer attempt.end()
	setup, user, err := func() (setup setupBody, user accountBody, err error) {
		user, passwordHash, err := s.checkCredentials(ctx, email, input.Password)
		if err != nil {
			return setup, user, err
		}
		found, err := findFactor(ctx, s.db, user.ID)
		if err != nil {
			return setup, user, err
		}
		if found != nil {
			return setup, user, errCodeRequired
		}
		return s.newSetup(user, passwordHash, nil), user, nil
	}()
	attempt.outcome(ctx, err)
	if err == nil || asksForFactor(err) {
		s.recordAsked(r, user)
	}
	if err != nil {
		if isRejection(err) {
			s.recordFailedSignIn(r, user)
		}
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, setup)
}

// confirmBoth checks the password of the current user, and a code if they have a second factor.
// what says in the log what it was for. It answers a request that fails.
func (s *Service) confirmBoth(w http.ResponseWriter, r *http.Request, what, password, code string) (passwordHash string, passed, ok bool) {
	if err := errors.Join(s.checkPasswordsOn(), checkPasswordSize(password)); err != nil {
		s.fail(w, r, err)
		return "", false, false
	}
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	attempt, ok := s.throttle(w, r, user.Email)
	if !ok {
		return "", false, false
	}
	defer attempt.end()
	owner, passwordHash, err := s.checkCredentials(ctx, user.Email, password)
	if err == nil && owner.ID != user.ID {
		err = errInvalidCredentials // Someone else has got the email since the request started.
	}
	if err == nil {
		passed, err = s.passSecondFactor(ctx, owner, passwordHash, code, true, func(tx pgx.Tx) error { return s.CheckOwnSession(tx, r) })
	}
	attempt.outcome(ctx, err)
	if asksForFactor(err) {
		s.recordAsked(r, owner)
	}
	if refusesCode(err) {
		s.recordFailedSignIn(r, owner, audit.Change{Field: "second_factor"})
	}
	if errors.Is(err, errInvalidCredentials) {
		err = errWrongPassword
	}
	if err != nil {
		s.warn(r, what+" was refused", slog.String("user_id", user.ID), slog.String("reason", reasonOf(err)))
		s.fail(w, r, err)
		return "", false, false
	}
	return passwordHash, passed, true
}

func (s *Service) beginSetup(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Password string `json:"password"`
		// Code is needed to replace a second factor.
		Code string `json:"code"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	passwordHash, _, ok := s.confirmBoth(w, r, changeOfFactor, input.Password, input.Code)
	if !ok {
		return
	}
	user := accountOf(server.CurrentUser(r.Context()))
	found, err := findFactor(r.Context(), s.db, user.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, s.newSetup(user, passwordHash, found))
}

// finishSetup ends every other session, because those did not prove the second factor.
func (s *Service) finishSetup(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Ticket string `json:"ticket"`
		Code   string `json:"code"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	ctx, user := r.Context(), accountOf(server.CurrentUser(r.Context()))
	var body struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	err := s.checkPasswordsOn()
	if err == nil {
		err = s.asOneself(r, func(tx pgx.Tx) (err error) {
			if body.RecoveryCodes, err = s.addFactor(ctx, tx, user, input.Ticket, input.Code); err != nil {
				return err
			}
			return keepOnlySession(ctx, tx, false)
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "second factor set up", slog.String("user_id", user.ID))
	server.WriteJSON(w, http.StatusOK, body)
}

// keepOnlySession ends the other sessions of the current user, and notes what this one proved.
func keepOnlySession(ctx context.Context, tx pgx.Tx, passwordOnly bool) error {
	user := server.CurrentUser(ctx)
	if _, _, err := deleteSessions(ctx, tx, "user_id = $1 AND id <> $2", user.ID, user.SessionID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE plotgres.sessions SET password_only = $2 WHERE id = $1", user.SessionID, passwordOnly); err != nil {
		return fmt.Errorf("mark session: %w", err)
	}
	return nil
}

func (s *Service) removeOwnSecondFactor(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	required, err := s.secondFactorRequired(ctx, s.db)
	if err == nil && required {
		err = errSecondFactorNeeded
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	_, passed, ok := s.confirmBoth(w, r, changeOfFactor, input.Password, input.Code)
	if !ok {
		return
	}
	if !passed {
		s.fail(w, r, errNoSecondFactor)
		return
	}
	err = s.asOneself(r, func(tx pgx.Tx) error {
		// Again, because checking the password takes a while.
		if required, err := s.holdSecondFactorRequired(ctx, tx); err != nil {
			return err
		} else if required {
			return errSecondFactorNeeded
		}
		deleted, err := deleteFactor(ctx, tx, user.ID)
		if err != nil {
			return err
		}
		if !deleted {
			return errNoSecondFactor
		}
		if err := keepOnlySession(ctx, tx, true); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{Action: audit.SecondFactorRemoved, Actor: audit.CurrentUser(ctx)})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "second factor removed", slog.String("user_id", user.ID))
	w.WriteHeader(http.StatusNoContent)
}

// resetSecondFactor is for somebody who lost their phone and their recovery codes.
func (s *Service) resetSecondFactor(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := pathID(r, errUserNotFound)
	if err == nil && id == server.CurrentUser(ctx).ID {
		err = errOwnSecondFactor // Otherwise a stolen session could do it.
	}
	if err == nil {
		err = s.asAdministrator(r, func(tx pgx.Tx, _ []string) error {
			var name string
			if err := tx.QueryRow(ctx, "SELECT name FROM plotgres.users WHERE id = $1 FOR UPDATE", id).Scan(&name); err != nil {
				return notFoundOr(err, "lock user")
			}
			deleted, err := deleteFactor(ctx, tx, id)
			if err != nil {
				return err
			}
			if !deleted {
				return errNoSecondFactor
			}
			if _, _, err := deleteSessions(ctx, tx, "user_id = $1", id); err != nil {
				return err
			}
			return recordOn(ctx, tx, audit.SecondFactorReset, id, name)
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "second factor reset by an administrator", actor(r), slog.String("user_id", id))
	w.WriteHeader(http.StatusNoContent)
}

// ownSecondFactor is what people see about theirs.
type ownSecondFactor struct {
	// Since is null without one.
	Since         *time.Time `json:"since"`
	RecoveryCodes int        `json:"recovery_codes"`
	Required      bool       `json:"required"`
}

func (s *Service) ownSecondFactor(ctx context.Context, userID string) (own ownSecondFactor, err error) {
	if own.Required, err = s.secondFactorRequired(ctx, s.db); err != nil {
		return own, err
	}
	err = s.db.QueryRow(ctx, `
		SELECT (SELECT created_at FROM plotgres.second_factors WHERE user_id = $1), (SELECT count(*) FROM plotgres.recovery_codes WHERE user_id = $1)`, userID).
		Scan(&own.Since, &own.RecoveryCodes)
	if err != nil {
		return own, fmt.Errorf("find second factor: %w", err)
	}
	return own, nil
}

// putMethodSettings changes what administrators decide about signing in.
func (s *Service) putMethodSettings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Required *bool `json:"second_factor_required"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	ctx := r.Context()
	var ended int
	err := func() error {
		switch {
		case input.Required == nil:
			return server.Invalid("invalid_second_factor_required", "Say in second_factor_required whether everyone with a password needs two-factor authentication.")
		case s.methods.RequireSecondFactor != nil:
			return errSetByEnvironment
		}
		return s.asAdministrator(r, func(tx pgx.Tx, _ []string) error {
			var before bool
			if err := tx.QueryRow(ctx, "SELECT second_factor_required FROM plotgres.instance_settings FOR UPDATE").Scan(&before); err != nil {
				return fmt.Errorf("lock settings: %w", err)
			}
			if before == *input.Required {
				return nil
			}
			if *input.Required {
				var passwordOnly bool
				if err := tx.QueryRow(ctx, "SELECT password_only FROM plotgres.sessions WHERE id = $1", server.CurrentUser(ctx).SessionID).Scan(&passwordOnly); err != nil {
					return fmt.Errorf("find session: %w", err)
				}
				if passwordOnly {
					return errOwnSecondFactorFirst
				}
				var err error
				if _, ended, err = deleteSessions(ctx, tx, "password_only"); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, "UPDATE plotgres.instance_settings SET second_factor_required = $1", *input.Required); err != nil {
				return fmt.Errorf("save settings: %w", err)
			}
			return audit.Record(ctx, tx, audit.Event{Action: audit.SignInSettingsChanged, Actor: audit.CurrentUser(ctx),
				Changes: []audit.Change{audit.Changed("second_factor_required", fmt.Sprint(before), fmt.Sprint(*input.Required))}})
		})
	}()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "sign-in configured", actor(r), slog.Bool("second_factor_required", *input.Required), slog.Int("sessions_ended", ended))
	s.getMethodSettings(w, r)
}

// endWeakSessions ends the sessions that were started with only a password, while that is not
// enough. The switch does it at once, and this for the environment variable, and for an
// instance that did not know of either yet.
func (s *Service) endWeakSessions(ctx context.Context) error {
	required, err := s.secondFactorRequired(ctx, s.db)
	if err != nil || !required {
		return err
	}
	return store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		// Not those that others lock: revocations lock the user first.
		tag, err := tx.Exec(ctx, "DELETE FROM plotgres.sessions WHERE id IN (SELECT id FROM plotgres.sessions WHERE password_only FOR UPDATE SKIP LOCKED)")
		if err == nil && tag.RowsAffected() > 0 {
			s.logger.LogAttrs(ctx, slog.LevelInfo, "sessions without a second factor ended", slog.Int64("count", tag.RowsAffected()))
		}
		return err
	})
}
