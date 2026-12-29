package auth

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/themes"
)

// PrepareSetup logs a new setup token if there is no user yet. It replaces the
// previous token, also for other instances.
func (s *Service) PrepareSetup(ctx context.Context) error {
	token, logged := newToken(), false
	err := store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockSettings(ctx, tx); err != nil {
			return err
		}
		if needed, err := setupNeeded(ctx, tx); err != nil || !needed {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE plotgres.instance_settings SET setup_token_hash = $1", hashToken(token)); err != nil {
			return err
		}
		// Logged before the lock is released. Otherwise another instance could log
		// its newer token first, and the last line would hold an invalid one.
		// This is not an error, but no log level may hide it: the token is nowhere
		// else.
		s.logger.LogAttrs(ctx, slog.LevelError,
			"setup needed: open Plotgres and create the administrator with this token. It is valid until used or until the next start",
			slog.String("setup_token", token))
		logged = true
		return nil
	})
	if err != nil {
		if logged {
			s.logger.LogAttrs(ctx, slog.LevelError,
				"the setup token just logged is not valid, because it could not be stored. Start Plotgres again to get a new one")
		}
		return fmt.Errorf("prepare the setup: %w", err)
	}
	return nil
}

// lockSettings makes setups and starts run one after the other.
func lockSettings(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "SELECT FROM plotgres.instance_settings FOR UPDATE")
	return err
}

func setupNeeded(ctx context.Context, db querier) (needed bool, err error) {
	err = db.QueryRow(ctx, "SELECT NOT EXISTS (SELECT FROM plotgres.users)").Scan(&needed)
	return needed, err
}

// checkSetup reads both facts in one statement. Otherwise a setup completed in
// between would be reported as a wrong token.
func checkSetup(ctx context.Context, db querier, token string) error {
	var needed, valid bool
	err := db.QueryRow(ctx, `
		SELECT NOT EXISTS (SELECT FROM plotgres.users), setup_token_hash IS NOT DISTINCT FROM $1
		FROM plotgres.instance_settings`, hashToken(token)).Scan(&needed, &valid)
	switch {
	case err != nil:
		return err
	case !needed:
		return errSetupComplete
	case !valid:
		return errInvalidSetupToken
	}
	return nil
}

func (s *Service) getSetup(w http.ResponseWriter, r *http.Request) {
	needed, err := setupNeeded(r.Context(), s.db)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Needed bool `json:"needed"`
		// PasswordReset is whether people can ask for a new password by email.
		PasswordReset bool `json:"password_reset"`
	}{needed, !s.methods.PasswordsOff && s.outbox.Has(delivery.Email)})
}

type setupInput struct {
	Token    string `json:"token"`
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

func (s *Service) postSetup(w http.ResponseWriter, r *http.Request) {
	var input setupInput
	if !s.ReadPublic(w, r, &input) {
		return
	}
	if err := checkPasswordSize(input.Password); err != nil {
		s.fail(w, r, err)
		return
	}
	attempt, ok := s.throttleAddress(w, r)
	if !ok {
		return
	}
	defer attempt.end()
	user, session, err := s.setUp(r.Context(), input)
	attempt.outcome(r.Context(), err)
	if err != nil {
		if isRejection(err) {
			s.warn(r, "setup refused: wrong token")
		}
		s.fail(w, r, err)
		return
	}
	s.info(r, "setup completed", slog.String("user_id", user.ID))
	if session != "" {
		s.setSession(w, session)
	}
	server.WriteJSON(w, http.StatusCreated, struct {
		ownAccount
		// SignedIn is false if they need a second factor, which they set up when they sign in.
		SignedIn bool `json:"signed_in"`
	}{ownAccount{accountBody{user.ID, user.Email, user.Name, user.Role}, themes.Default(), nil, s.dueWork()}, session != ""})
}

func (s *Service) setUp(ctx context.Context, input setupInput) (user userBody, session string, err error) {
	token := strings.TrimSpace(input.Token)
	// Checked again below. This one keeps strangers from causing hashing work.
	if err := checkSetup(ctx, s.db, token); err != nil {
		return userBody{}, "", err
	}
	account, err := newAccount(input.Email, input.Name, server.RoleAdministrator)
	if err != nil {
		return userBody{}, "", err
	}
	if err := checkPassword(input.Password); err != nil {
		return userBody{}, "", err
	}
	passwordHash, err := s.hasher.hash(ctx, input.Password)
	if err != nil {
		return userBody{}, "", err
	}
	err = store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockSettings(ctx, tx); err != nil {
			return err
		}
		if err := checkSetup(ctx, tx, token); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE plotgres.instance_settings SET setup_token_hash = NULL"); err != nil {
			return err
		}
		if user, err = s.insertUser(ctx, tx, account, &passwordHash); err != nil {
			return err
		}
		required, err := s.secondFactorRequired(ctx, tx)
		if err != nil {
			return err
		}
		if !required {
			if session, err = createSession(ctx, tx, user.ID, passwordHash, true); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Event{Action: audit.SetupCompleted, Actor: &audit.Named{ID: user.ID, Name: user.Name}})
	})
	return user, session, err
}
