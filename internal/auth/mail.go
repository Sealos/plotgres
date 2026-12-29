package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/delivery"
	"github.com/Sealos/plotgres/internal/email"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// resetLinkLifetime is shorter than that of an invitation, because the person waits for it.
	resetLinkLifetime = time.Hour
	// resetsPerHour keeps strangers from filling the inbox of someone. Each link works for an
	// hour, so whoever gets no other one has some that work. A longer limit, such as one for
	// a day, would let strangers keep a person from getting any.
	// Only messages that arrived count for it.
	resetsPerHour = 3
	// attemptsPerHour keeps strangers from using the server to try without end while no
	// message arrives. The attempts that a waiting message makes by itself go on.
	attemptsPerHour = 10
	// waitingRequests is how many requests can wait to be looked at.
	waitingRequests = 100
	forgottenTime   = 10 * time.Second
)

// checkRecipient says whether a link can be sent to this address.
func (s *Service) checkRecipient(ctx context.Context, address string) error {
	accepted, err := s.outbox.Accepts(ctx, delivery.Destination{Channel: delivery.Email, Recipient: address})
	switch {
	case err != nil:
		return err
	case !s.outbox.Has(delivery.Email) && s.methods.PasswordsOff:
		return email.ErrNotConfigured
	case !s.outbox.Has(delivery.Email):
		return errNoEmail
	case !accepted:
		return errRecipientNotAllowed
	}
	return nil
}

// addMessage asks for a message from an administrator. A link in it is made when the message
// is sent, so that nothing stored can open the account.
func (s *Service) addMessage(ctx context.Context, tx pgx.Tx, kind delivery.Kind, userID, name, address string) error {
	err := s.outbox.Add(ctx, tx, delivery.Request{
		To: delivery.Destination{Channel: delivery.Email, Recipient: address}, Kind: kind, UserID: userID, Within: passwordLinkLifetime,
	})
	if err != nil {
		return err
	}
	action := audit.PasswordEmailAsked
	if s.methods.PasswordsOff {
		action = audit.InvitationAsked
	}
	return recordOn(ctx, tx, action, userID, name)
}

// inviteAgain tells someone once more how to sign in while passwords are turned off.
// Otherwise resetPassword does this, with a new link.
func (s *Service) inviteAgain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := pathID(r, errUserNotFound)
	if err == nil && !s.methods.PasswordsOff {
		err = errPasswordsOn
	}
	if err == nil {
		err = s.asAdministrator(r, func(tx pgx.Tx, _ []string) error {
			rows, _ := tx.Query(ctx, "SELECT "+userColumns+" FROM plotgres.users WHERE id = $1 FOR UPDATE", id)
			user, err := pgx.CollectExactlyOneRow(rows, s.scanUser)
			switch {
			case err != nil:
				return notFoundOr(err, "lock user")
			case !user.Active:
				return errUserInactive
			case user.LastSignInAt != nil || len(user.Issuers) > 0:
				return errSignedInBefore
			case !user.ConnectByEmail:
				return errEmailUsed
			}
			if err := errors.Join(s.checkRecipient(ctx, user.Email), s.checkConnects(user.Email)); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "UPDATE plotgres.users SET needs_invitation = false WHERE id = $1", id); err != nil {
				return fmt.Errorf("note an invitation: %w", err)
			}
			// One that still waits would say the same.
			if err := delivery.Cancel(ctx, tx, id); err != nil {
				return err
			}
			return s.addMessage(ctx, tx, delivery.Invitation, id, user.Name, user.Email)
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.outbox.Wake(delivery.Email)
	s.info(r, "user invited again", actor(r), slog.String("user_id", id))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) composeInvitation(ctx context.Context, tx pgx.Tx, r delivery.Request) (delivery.Message, error) {
	userID, recipient := r.UserID, r.To.Recipient
	if s.methods.PasswordsOff {
		return s.composeInvitationToProvider(ctx, tx, userID, recipient)
	}
	name, link, err := s.linkFor(ctx, tx, linksFromAdministrators, userID, recipient, passwordLinkLifetime)
	return delivery.Message{
		Title:      "Welcome to Plotgres: choose your password",
		Paragraphs: []string{"Hello " + name + ",", "An account was created for you on Plotgres at " + s.public.String() + ". Choose a password, and then sign in with the email " + recipient + "."},
		Link:       link,
		Note:       "The link works once, within 24 hours. A newer link replaces it. If you did not expect this email, you can ignore it.",
	}, err
}

// composeInvitationToProvider says how to sign in while passwords are turned off. Its link
// opens nothing by itself.
func (s *Service) composeInvitationToProvider(ctx context.Context, tx pgx.Tx, userID, recipient string) (delivery.Message, error) {
	name, _, err := lockRecipient(ctx, tx, userID, recipient)
	if err != nil {
		return delivery.Message{}, err
	}
	var byEmail bool
	if err := tx.QueryRow(ctx, "SELECT connect_by_email FROM plotgres.users WHERE id = $1", userID).Scan(&byEmail); err != nil {
		return delivery.Message{}, fmt.Errorf("find how the user can connect: %w", err)
	}
	providers := s.methods.connecting(recipient, nil)
	if !byEmail || len(providers) == 0 {
		return delivery.Message{}, delivery.ErrObsolete // They could not sign in as it says.
	}
	return delivery.Message{
		Title: "You have an account on Plotgres",
		Paragraphs: []string{"Hello " + name + ",", "An account was created for you on Plotgres at " + s.public.String() + ". You do not need a password. Sign in with " +
			strings.Join(providers, " or ") + ", using your account there with the email " + recipient + "."},
		Link: &delivery.Link{Label: "Open Plotgres", URL: s.public.String()},
		Note: "If you did not expect this email, you can ignore it.",
	}, nil
}

func (s *Service) composePasswordReset(ctx context.Context, tx pgx.Tx, r delivery.Request) (delivery.Message, error) {
	userID, recipient := r.UserID, r.To.Recipient
	name, link, err := s.linkFor(ctx, tx, linksFromAdministrators, userID, recipient, passwordLinkLifetime)
	return delivery.Message{
		Title:      "Choose a new password for Plotgres",
		Paragraphs: []string{"Hello " + name + ",", "An administrator reset your password for Plotgres at " + s.public.String() + ". The old one does not work any more. Choose a new one to sign in."},
		Link:       link,
		Note:       "The link works once, within 24 hours. A newer link replaces it.",
	}, err
}

func (s *Service) composePasswordForgotten(ctx context.Context, tx pgx.Tx, r delivery.Request) (delivery.Message, error) {
	userID, recipient := r.UserID, r.To.Recipient
	name, link, err := s.linkFor(ctx, tx, linksOnRequest, userID, recipient, resetLinkLifetime)
	return delivery.Message{
		Title:      "Choose a new password for Plotgres",
		Paragraphs: []string{"Hello " + name + ",", "Someone asked for a new password for your account on Plotgres at " + s.public.String() + ". If it was you, choose one now."},
		Link:       link,
		Note:       "The link works once, within one hour. If it was not you, ignore this email: your password stays as it is.",
	}, err
}

// linkFor makes a link and returns the name of the user, unless the reason for it is gone.
func (s *Service) linkFor(ctx context.Context, tx pgx.Tx, table linkTable, userID, recipient string, lifetime time.Duration) (name string, link *delivery.Link, err error) {
	if s.methods.PasswordsOff {
		return "", nil, delivery.ErrObsolete // It was asked for before the settings changed.
	}
	name, hasPassword, err := lockRecipient(ctx, tx, userID, recipient)
	if err != nil {
		return name, nil, err
	}
	if table == linksFromAdministrators && hasPassword {
		return name, nil, delivery.ErrObsolete
	}
	if table == linksOnRequest && !hasPassword {
		if refused, err := hasNoPasswordToForget(ctx, tx, userID); err != nil {
			return name, nil, err
		} else if refused {
			return name, nil, delivery.ErrObsolete
		}
	}
	made, err := createPasswordLink(ctx, tx, table, userID, lifetime)
	if err != nil {
		return name, nil, err
	}
	// After the #, so that it reaches neither the log of a proxy nor another site.
	return name, &delivery.Link{Label: "Choose a password", URL: s.public.To("/choose-password#" + made.Token)}, nil
}

// lockRecipient returns ErrObsolete if the user is not active or has another address now. It
// waits for changes of the user, and Outbox then sees whether they cancelled the message.
func lockRecipient(ctx context.Context, tx pgx.Tx, userID, recipient string) (name string, hasPassword bool, err error) {
	var (
		address string
		active  bool
	)
	err = tx.QueryRow(ctx, "SELECT name, email, active, password_hash IS NOT NULL FROM plotgres.users WHERE id = $1 FOR UPDATE", userID).
		Scan(&name, &address, &active, &hasPassword)
	if err != nil {
		return name, false, fmt.Errorf("lock user: %w", err)
	}
	if !active || address != recipient {
		return name, false, delivery.ErrObsolete
	}
	return name, hasPassword, nil
}

// forgottenPassword is a request that was accepted.
type forgottenPassword struct {
	// ctx has what the log and the audit events say about the request. It does not end with it.
	ctx   context.Context //nolint:containedctx // The request is answered before the work starts.
	email string
	// end tells that nothing of it goes on any more, see delivery.Outbox.Afterwards.
	end func()
}

// forgotPassword gives the same answer for every address, and before anything looks
// whether it has an account. So neither the answer nor its time can tell.
func (s *Service) forgotPassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email string `json:"email"`
	}
	if err := s.checkPasswordsOn(); err != nil {
		s.fail(w, r, err)
		return
	}
	if !s.outbox.Has(delivery.Email) {
		s.fail(w, r, errNoEmail)
		return
	}
	finish, retryAfter, refusal := s.resets.start(AddressKey(server.ClientIP(r.Context())), parallelPerAddress)
	if refusal != nil {
		s.warn(r, "request for a new password refused", slog.String("reason", errTooManyResets.Code))
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retryAfter.Seconds()))))
		s.fail(w, r, errTooManyResets)
		return
	}
	finish(true) // Every request counts, before anything of it is read.
	if !server.ReadJSON(w, r, &input) {
		return
	}
	address := normalizeEmail(input.Email)
	if !validEmail(address) {
		s.fail(w, r, errInvalidEmail)
		return
	}
	end := s.outbox.Afterwards.Begin()
	select {
	case s.forgotten <- forgottenPassword{context.WithoutCancel(r.Context()), address, end}:
		w.WriteHeader(http.StatusNoContent)
	default:
		end()
		w.Header().Set("Retry-After", "1")
		s.fail(w, r, errBusy)
	}
}

// SendResetLinks works on requests for a new password until ctx ends.
func (s *Service) SendResetLinks(ctx context.Context) {
	for {
		select {
		case request := <-s.forgotten:
			s.sendResetLink(ctx, request)
			request.end()
		case <-ctx.Done():
			return
		}
	}
}

// hasNoPasswordToForget is for somebody without a password who cannot ask for one. Whoever signs in only through a provider gets
// none, because it would be another way in, which the provider does not control. Neither does somebody whose account a file made,
// until an administrator invites them.
func hasNoPasswordToForget(ctx context.Context, tx pgx.Tx, userID string) (bool, error) {
	var waits bool
	if err := tx.QueryRow(ctx, "SELECT needs_invitation FROM plotgres.users WHERE id = $1", userID).Scan(&waits); err != nil {
		return false, fmt.Errorf("find whether an account was invited: %w", err)
	}
	if waits {
		return true, nil
	}
	return hasIdentity(ctx, tx, userID)
}

func (s *Service) sendResetLink(ctx context.Context, request forgottenPassword) {
	to := delivery.Destination{Channel: delivery.Email, Recipient: request.email}
	if accepted, err := s.outbox.Accepts(ctx, to); err != nil || !accepted {
		return // Email has no error here.
	}
	// The values are those of the request, and the end is that of the server.
	working, cancel := context.WithTimeout(request.ctx, forgottenTime)
	defer cancel()
	defer context.AfterFunc(ctx, cancel)()

	var userID string
	added, hurried, refused := false, false, false
	err := store.InTx(working, s.db, func(tx pgx.Tx) error {
		var (
			name        string
			hasPassword bool
		)
		added, hurried, refused = false, false, false
		err := tx.QueryRow(working, "SELECT id, name, password_hash IS NOT NULL FROM plotgres.users WHERE email = $1 AND active FOR UPDATE", request.email).
			Scan(&userID, &name, &hasPassword)
		if err != nil {
			return err
		}
		if !hasPassword {
			if refused, err = hasNoPasswordToForget(working, tx, userID); err != nil || refused {
				return err
			}
		}
		var waiting, sent, attempts int
		err = tx.QueryRow(working, `
			SELECT count(*) FILTER (WHERE status = 'waiting'),
				count(*) FILTER (WHERE status = 'sent' AND finished_at > now() - interval '1 hour'),
				coalesce(sum(attempts)
					FILTER (WHERE status = 'waiting' OR status = 'failed' AND finished_at > now() - interval '1 hour'), 0)
			FROM plotgres.deliveries
			WHERE user_id = $1 AND kind = 'password_forgotten' AND created_at > now() - interval '1 day'`, userID).Scan(&waiting, &sent, &attempts)
		if err != nil {
			return fmt.Errorf("count earlier requests: %w", err)
		}
		switch {
		case sent >= resetsPerHour || attempts >= attemptsPerHour:
			return nil
		case waiting > 0:
			if hurried, err = s.outbox.Hurry(working, tx, delivery.PasswordForgotten, userID); err != nil || !hurried {
				return err
			}
		default:
			added = true
			err = s.outbox.Add(working, tx, delivery.Request{
				To: to, Kind: delivery.PasswordForgotten, UserID: userID, Within: resetLinkLifetime,
			})
			if err != nil {
				return err
			}
		}
		return audit.Record(working, tx, audit.Event{Action: audit.PasswordForgotten, Target: audit.User(userID, name)})
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.logger.LogAttrs(working, slog.LevelError, "request for a new password failed", append(server.RequestAttrs(working), slog.Any("error", err))...)
		return
	}
	attrs := append(server.RequestAttrs(working), slog.Bool("known_account", err == nil), slog.Bool("message_added", added), slog.Bool("message_hurried", hurried),
		slog.Bool("no_password_to_forget", refused))
	if err == nil {
		attrs = append(attrs, slog.String("user_id", userID))
	}
	s.logger.LogAttrs(working, slog.LevelInfo, "new password requested", attrs...)
	if added || hurried {
		s.outbox.Wake(delivery.Email)
	}
}
