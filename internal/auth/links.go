package auth

import (
	"context"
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

// passwordLinkLifetime is short, because whoever has the link gets the account.
const passwordLinkLifetime = 24 * time.Hour

// passwordLink lets a person choose a password once. The user has no password
// while there is one, so it is the only way in. Only its hash is stored.
type passwordLink struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// createPasswordLink replaces an earlier link of the user.
func createPasswordLink(ctx context.Context, tx pgx.Tx, userID string) (passwordLink, error) {
	link := passwordLink{Token: newToken()}
	err := tx.QueryRow(ctx, `
		INSERT INTO plotgres.password_links (user_id, token_hash, expires_at) VALUES ($1, $2, now() + $3::interval)
		ON CONFLICT (user_id) DO UPDATE SET token_hash = excluded.token_hash, expires_at = excluded.expires_at
		RETURNING expires_at`, userID, hashToken(link.Token), passwordLinkLifetime).Scan(&link.ExpiresAt)
	if err != nil {
		return passwordLink{}, fmt.Errorf("create password link: %w", err)
	}
	return link, nil
}

func deletePasswordLink(ctx context.Context, tx pgx.Tx, userID string) error {
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.password_links WHERE user_id = $1", userID); err != nil {
		return fmt.Errorf("delete password link: %w", err)
	}
	return nil
}

// resetPassword removes the password, ends every session and returns a link to
// choose a new password. The request says whether the user has a password, so
// that someone who only wants to replace a lost link cannot remove a password
// that the person has chosen meanwhile.
func (s *Service) resetPassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		HasPassword *bool `json:"has_password"`
		// Disconnect is true by default if there is a password to reset: whoever knew it can
		// have connected a provider of their own.
		Disconnect *bool `json:"disconnect_providers"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	ctx := r.Context()
	var link passwordLink
	id, err := otherUserID(r)
	if err == nil {
		err = s.checkPasswordsOn()
	}
	if err == nil && input.HasPassword == nil {
		err = server.Invalid("invalid_has_password", "Say in has_password whether the user has a password now.")
	}
	if err == nil {
		err = s.asAdministrator(r, func(tx pgx.Tx, administrators []string) (err error) {
			if len(administrators) == 1 && administrators[0] == id {
				return errLastAdministrator // The one who asks could not sign in again.
			}
			var (
				name                string
				active, hasPassword bool
			)
			err = tx.QueryRow(ctx, "SELECT name, active, password_hash IS NOT NULL FROM plotgres.users WHERE id = $1 FOR UPDATE", id).
				Scan(&name, &active, &hasPassword)
			switch {
			case err != nil:
				return notFoundOr(err, "lock user")
			case !active:
				return errUserInactive
			case hasPassword != *input.HasPassword:
				return errPasswordChanged
			}
			if _, err := tx.Exec(ctx, "UPDATE plotgres.users SET password_hash = NULL WHERE id = $1", id); err != nil {
				return fmt.Errorf("remove password: %w", err)
			}
			if disconnect := input.Disconnect; disconnect != nil && *disconnect || disconnect == nil && hasPassword {
				_, err := s.disconnectAll(ctx, tx, id, func(changes ...audit.Change) error {
					return recordOn(ctx, tx, audit.IdentityRemoved, id, name, changes...)
				})
				if err != nil {
					return err
				}
			}
			if err := revokeSessions(ctx, tx, id); err != nil {
				return err
			}
			if link, err = createPasswordLink(ctx, tx, id); err != nil {
				return err
			}
			action := audit.PasswordLinkCreated
			if hasPassword {
				action = audit.PasswordReset
			}
			return recordOn(ctx, tx, action, id, name)
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "password reset by an administrator", actor(r), slog.String("user_id", id))
	server.WriteJSON(w, http.StatusCreated, link)
}

// Recovery is the path of a link, and which providers do not open the account any more.
type Recovery struct {
	Path         string
	ExpiresAt    time.Time
	Disconnected []string
}

// RecoverAdministrator does the same as resetPassword for whoever can run commands on
// the server. It is the way back in when no administrator can sign in.
func (s *Service) RecoverAdministrator(ctx context.Context, email string) (recovery Recovery, err error) {
	if s.methods.PasswordsOff {
		return Recovery{}, errors.New("signing in with a password is turned off. Remove PLOTGRES_PASSWORD_SIGN_IN, start Plotgres again, and repeat this command")
	}
	var link passwordLink
	err = store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		var id, name string
		err := tx.QueryRow(ctx, "UPDATE plotgres.users SET password_hash = NULL WHERE email = $1 AND role = 'administrator' AND active RETURNING id, name",
			normalizeEmail(email)).Scan(&id, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			return errors.New("no active administrator has this email")
		}
		if err != nil {
			return fmt.Errorf("remove password: %w", err)
		}
		recovery.Disconnected, err = s.disconnectAll(ctx, tx, id, func(changes ...audit.Change) error {
			return audit.Record(ctx, tx, audit.Event{Action: audit.IdentityRemoved, Target: audit.User(id, name), Changes: changes})
		})
		if err != nil {
			return err
		}
		if err := revokeSessions(ctx, tx, id); err != nil {
			return err
		}
		if link, err = createPasswordLink(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{Action: audit.PasswordReset, Target: audit.User(id, name)})
	})
	if err != nil {
		return Recovery{}, err
	}
	recovery.Path, recovery.ExpiresAt = "/choose-password#"+link.Token, link.ExpiresAt
	return recovery, nil
}

// findPasswordLink returns the user of a valid link. Every other token gets the
// same error, whatever is wrong with it.
func (s *Service) findPasswordLink(ctx context.Context, token string) (user accountBody, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT u.id, u.email, u.name, u.role
		FROM plotgres.password_links l JOIN plotgres.users u ON u.id = l.user_id
		WHERE l.token_hash = $1 AND l.expires_at > now() AND u.active`, hashToken(token)).
		Scan(&user.ID, &user.Email, &user.Name, &user.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return accountBody{}, errInvalidPasswordLink
	}
	if err != nil {
		return accountBody{}, fmt.Errorf("find password link: %w", err)
	}
	return user, nil
}

// checkPasswordLink tells whose password a link is for. It takes a POST to keep
// the token out of the address, and changes nothing.
func (s *Service) checkPasswordLink(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token string `json:"token"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	if err := s.checkPasswordsOn(); err != nil {
		s.fail(w, r, err)
		return
	}
	user, ok := s.withPasswordLink(w, r, func(ctx context.Context) (accountBody, error) {
		return s.findPasswordLink(ctx, input.Token)
	})
	if ok {
		server.WriteJSON(w, http.StatusOK, struct {
			Email string `json:"email"`
			Name  string `json:"name"`
		}{user.Email, user.Name})
	}
}

// choosePassword does not sign in: the browser may have the session of someone
// else, such as the administrator who made the link.
func (s *Service) choosePassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	if err := errors.Join(s.checkPasswordsOn(), checkPassword(input.Password)); err != nil {
		s.fail(w, r, err)
		return
	}
	user, ok := s.withPasswordLink(w, r, func(ctx context.Context) (accountBody, error) {
		return s.usePasswordLink(ctx, input.Token, input.Password)
	})
	if ok {
		s.info(r, "password chosen with a link", slog.String("user_id", user.ID))
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Service) usePasswordLink(ctx context.Context, token, password string) (accountBody, error) {
	// Checked again below. This one keeps strangers from causing hashing work.
	user, err := s.findPasswordLink(ctx, token)
	if err != nil {
		return accountBody{}, err
	}
	passwordHash, err := s.hasher.hash(ctx, password)
	if err != nil {
		return accountBody{}, err
	}
	err = store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		// First, as in every other change of a user. What happened while this waited
		// is visible to the next statement: another use, a new link, a deactivation.
		if err := lockUser(ctx, tx, user.ID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "DELETE FROM plotgres.password_links WHERE user_id = $1 AND token_hash = $2 AND expires_at > now()",
			user.ID, hashToken(token))
		if err != nil {
			return fmt.Errorf("use password link: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return errInvalidPasswordLink
		}
		if _, err := tx.Exec(ctx, "UPDATE plotgres.users SET password_hash = $2 WHERE id = $1", user.ID, passwordHash); err != nil {
			return fmt.Errorf("choose password: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{Action: audit.PasswordChosen, Actor: &audit.Named{ID: user.ID, Name: user.Name}})
	})
	return user, err
}

// withPasswordLink limits the attempts and answers those that fail.
func (s *Service) withPasswordLink(w http.ResponseWriter, r *http.Request, use func(context.Context) (accountBody, error)) (accountBody, bool) {
	attempt, ok := s.throttleAddress(w, r)
	if !ok {
		return accountBody{}, false
	}
	defer attempt.end()
	user, err := use(r.Context())
	attempt.outcome(r.Context(), err)
	if err != nil {
		if isRejection(err) {
			s.warn(r, "password link refused")
		}
		s.fail(w, r, err)
		return accountBody{}, false
	}
	return user, true
}
