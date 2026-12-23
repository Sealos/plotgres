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
	"github.com/Sealos/plotgres/internal/delivery"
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

// linkTable is where the hash of a link is.
type linkTable string

const (
	// linksFromAdministrators are for users without a password. A new one replaces the last.
	linksFromAdministrators linkTable = "plotgres.password_links"
	// linksOnRequest can be asked for by anyone. So the password stays until one is used, and
	// a new one ends no other: a stranger could take the link away that someone needs.
	linksOnRequest linkTable = "plotgres.password_reset_links"
)

// createPasswordLink stores a new link of the user.
func createPasswordLink(ctx context.Context, tx pgx.Tx, table linkTable, userID string, lifetime time.Duration) (passwordLink, error) {
	link := passwordLink{Token: newToken()}
	replace := ""
	if table == linksFromAdministrators {
		replace = "ON CONFLICT (user_id) DO UPDATE SET token_hash = excluded.token_hash, expires_at = excluded.expires_at"
	}
	err := tx.QueryRow(ctx, `
		INSERT INTO `+string(table)+` (user_id, token_hash, expires_at) VALUES ($1, $2, now() + $3::interval)
		`+replace+`
		RETURNING expires_at`, userID, hashToken(link.Token), lifetime).Scan(&link.ExpiresAt)
	if err != nil {
		return passwordLink{}, fmt.Errorf("create password link: %w", err)
	}
	return link, nil
}

// deletePasswordLinks also ends the messages that would bring another one. The user must
// be locked, by a change or with lockUser: composers of messages wait for that.
func deletePasswordLinks(ctx context.Context, tx pgx.Tx, userID string) error {
	for _, table := range []linkTable{linksFromAdministrators, linksOnRequest} {
		if _, err := tx.Exec(ctx, "DELETE FROM "+string(table)+" WHERE user_id = $1", userID); err != nil {
			return fmt.Errorf("delete password link: %w", err)
		}
	}
	return delivery.Cancel(ctx, tx, userID)
}

// resetPassword removes the password, ends every session and returns a link to
// choose a new password, or sends it if the request asks for that. The request says
// whether the user has a password, so that someone who only wants to replace a lost
// link cannot remove a password that the person has chosen meanwhile.
func (s *Service) resetPassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		HasPassword *bool `json:"has_password"`
		// Disconnect is true by default if there is a password to reset: whoever knew it can
		// have connected a provider of their own.
		Disconnect *bool `json:"disconnect_providers"`
		SendEmail  bool  `json:"send_email"`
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
				name, email         string
				active, hasPassword bool
			)
			err = tx.QueryRow(ctx, "SELECT name, email, active, password_hash IS NOT NULL FROM plotgres.users WHERE id = $1 FOR UPDATE", id).
				Scan(&name, &email, &active, &hasPassword)
			switch {
			case err != nil:
				return notFoundOr(err, "lock user")
			case !active:
				return errUserInactive
			case hasPassword != *input.HasPassword:
				return errPasswordChanged
			}
			if input.SendEmail {
				if err := s.checkRecipient(email); err != nil {
					return err
				}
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
			if err := revokeAccess(ctx, tx, id); err != nil {
				return err
			}
			if hasPassword {
				if err := recordOn(ctx, tx, audit.PasswordReset, id, name); err != nil {
					return err
				}
			}
			if input.SendEmail {
				kind := delivery.Invitation
				if hasPassword {
					kind = delivery.PasswordReset
				}
				return s.addMessage(ctx, tx, kind, id, name, email)
			}
			if link, err = createPasswordLink(ctx, tx, linksFromAdministrators, id, passwordLinkLifetime); err != nil || hasPassword {
				return err
			}
			return recordOn(ctx, tx, audit.PasswordLinkCreated, id, name)
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "password reset by an administrator", actor(r), slog.String("user_id", id))
	if input.SendEmail {
		s.outbox.Wake(delivery.Email)
		w.WriteHeader(http.StatusNoContent)
		return
	}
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
		if err := revokeAccess(ctx, tx, id); err != nil {
			return err
		}
		if link, err = createPasswordLink(ctx, tx, linksFromAdministrators, id, passwordLinkLifetime); err != nil {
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
func findPasswordLink(ctx context.Context, db querier, token string) (user accountBody, err error) {
	err = db.QueryRow(ctx, `
		SELECT u.id, u.email, u.name, u.role
		FROM (SELECT * FROM plotgres.password_links UNION ALL SELECT * FROM plotgres.password_reset_links) l
		JOIN plotgres.users u ON u.id = l.user_id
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
		return findPasswordLink(ctx, s.db, input.Token)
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
	user, err := findPasswordLink(ctx, s.db, token)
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
		if _, err := findPasswordLink(ctx, tx, token); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE plotgres.users SET password_hash = $2 WHERE id = $1", user.ID, passwordHash); err != nil {
			return fmt.Errorf("choose password: %w", err)
		}
		// Whoever forgot the password can still have sessions, and so can someone else.
		if err := revokeAccess(ctx, tx, user.ID); err != nil {
			return err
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
