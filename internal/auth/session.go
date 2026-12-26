package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
	"github.com/Sealos/plotgres/internal/tokens"
)

const (
	// sessionLifetime ends a session however much it is used. access.ValidSession has the
	// other limit.
	sessionLifetime = 30 * 24 * time.Hour
	// lastSeenPrecision avoids a write for every request.
	lastSeenPrecision = time.Minute

	cleanupInterval = time.Hour
	cleanupBatch    = 1000

	recordTimeout = 10 * time.Second
)

func newToken() string {
	token := make([]byte, 32)
	_, _ = rand.Read(token) // It never fails.
	return base64.RawURLEncoding.EncodeToString(token)
}

func hashToken(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}

// sessionCookie builds the cookie. Browsers accept the __Host- prefix only on
// a Secure cookie, and then no other host or subdomain can set it.
func (s *Service) sessionCookie(token string, maxAge int) *http.Cookie {
	return &http.Cookie{ //nolint:gosec // Secure is off only when the operator configures an http:// address.
		Name:     s.cookieName(),
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   !s.plainHTTP,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}

func (s *Service) cookieName() string {
	if s.plainHTTP {
		return "plotgres_session"
	}
	return "__Host-plotgres_session"
}

func (s *Service) setSession(w http.ResponseWriter, token string) {
	http.SetCookie(w, s.sessionCookie(token, int(sessionLifetime.Seconds())))
}

func (s *Service) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, s.sessionCookie("", -1))
}

// createSession starts a session if the user is still active and still has the
// password that was checked. Updating the row, which locks it, makes a concurrent password change
// or deactivation either prevent the session or revoke it.
// passwordOnly is set if nothing else was proven.
func createSession(ctx context.Context, tx pgx.Tx, userID, passwordHash string, passwordOnly bool) (token string, err error) {
	token = newToken()
	tag, err := tx.Exec(ctx, `
		WITH signed_in AS (
			UPDATE plotgres.users SET last_sign_in_at = now()
			WHERE id = $3 AND active AND password_hash = $4
			RETURNING id)
		INSERT INTO plotgres.sessions (token_hash, user_id, expires_at, password_only)
		SELECT $1, id, now() + $2::interval, $5 FROM signed_in`,
		hashToken(token), sessionLifetime, userID, passwordHash, passwordOnly)
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return "", errInvalidCredentials
	}
	return token, nil
}

// createSessionWithoutPassword starts a session for someone whom an identity provider knows. The
// transaction must have locked the user before it checked what allows this.
func createSessionWithoutPassword(ctx context.Context, tx pgx.Tx, userID string) (token string, err error) {
	token = newToken()
	_, err = tx.Exec(ctx, `
		WITH signed_in AS (UPDATE plotgres.users SET last_sign_in_at = now() WHERE id = $3 AND active RETURNING id)
		INSERT INTO plotgres.sessions (token_hash, user_id, expires_at, password_only)
		SELECT $1, id, now() + $2::interval, false FROM signed_in`, hashToken(token), sessionLifetime, userID)
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	return token, nil
}

// renewSession gives the session of the request a new token and a new start, and ends all
// others of the user. It stays the same session, so what the tabs of this browser run
// goes on. The transaction must have locked the user, see revokeSessions. It does not last longer
// for someone with something from groups: that lasts only as long as sign-ins confirm it, and
// otherwise somebody could go on for ever with new passwords.
func (s *Service) renewSession(tx pgx.Tx, r *http.Request) (token string, err error) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	token = newToken()
	tag, err := tx.Exec(ctx, `
		UPDATE plotgres.sessions s SET token_hash = $2, created_at = now(), last_seen_at = now(),
			expires_at = CASE WHEN (SELECT `+access.HasGroups+` FROM plotgres.users u WHERE u.id = s.user_id) THEN s.expires_at ELSE now() + $3::interval END
		WHERE s.id = $1`, user.SessionID, hashToken(token), sessionLifetime)
	if err != nil {
		return "", fmt.Errorf("renew session: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return "", server.ErrSignInRequired
	}
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.sessions WHERE user_id = $1 AND id <> $2", user.ID, user.SessionID); err != nil {
		return "", fmt.Errorf("end other sessions: %w", err)
	}
	if err := endLooksOf(ctx, tx, user.ID); err != nil {
		return "", err
	}
	return token, tokens.RevokeAllOf(ctx, tx, user.ID)
}

// revokeSessions also ends the tokens of the user, because someone who knew the old password, or could sign
// in as them in another way, can have made one. It must run after the statement that changes the
// user, so that it sees sessions created while that statement waited for the row.
func revokeSessions(ctx context.Context, tx pgx.Tx, userID string) error {
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.sessions WHERE user_id = $1", userID); err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	if err := endLooksOf(ctx, tx, userID); err != nil {
		return err
	}
	return tokens.RevokeAllOf(ctx, tx, userID)
}

// deleteSessions deletes the sessions that fit the condition. valid is how many of them
// had not expired yet: only those end by it, the others are waiting for the cleanup.
func deleteSessions(ctx context.Context, tx pgx.Tx, condition string, args ...any) (deleted, valid int, err error) {
	var people []string
	err = tx.QueryRow(ctx, fmt.Sprintf(`
		WITH deleted AS (DELETE FROM plotgres.sessions s WHERE %s RETURNING s.user_id::text, %s AS valid)
		SELECT count(*), count(*) FILTER (WHERE valid), coalesce(array_agg(DISTINCT user_id) FILTER (WHERE valid), '{}') FROM deleted`, condition, access.ValidSession), args...).Scan(&deleted, &valid, &people)
	if err != nil {
		return 0, 0, fmt.Errorf("end sessions: %w", err)
	}
	if valid == 0 {
		return deleted, valid, nil
	}
	return deleted, valid, endLooksOf(ctx, tx, people...)
}

// CheckOwnSession refuses a request whose session ended after it was accepted.
// Otherwise a session that was just ended could still end others or change its
// user. The transaction must have locked the user, as whoever ends sessions does.
func (s *Service) CheckOwnSession(tx pgx.Tx, r *http.Request) error {
	return checkSession(r.Context(), tx, server.CurrentUser(r.Context()))
}

// checkSession is the same for a public route, which finds the user itself.
func checkSession(ctx context.Context, tx pgx.Tx, user server.User) error {
	if user.SessionID == "" {
		return server.ErrSignInRequired
	}
	batch := &pgx.Batch{}
	check := queueSession(batch, user)
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("check session: %w", err)
	}
	return check()
}

// queueSession is checkSession in a batch, after a statement that locks the user. The function that it returns is
// for after the batch.
func queueSession(batch *pgx.Batch, user server.User) (check func() error) {
	if user.Look != nil { // Whoever only looks changes nothing. No route with a change lets them come so far.
		return func() error { return server.ErrOnlyLooking }
	}
	valid, looks := false, false
	if user.SessionID != "" { // A visitor with a public link has none, for example.
		// Not by the token: it changes with the password, see renewSession.
		batch.Queue(`
			SELECT EXISTS (SELECT FROM plotgres.looks l WHERE l.session_id = s.id AND `+access.ValidLook+`)
			FROM plotgres.sessions s JOIN plotgres.users u ON u.id = s.user_id
			WHERE s.id = $1 AND u.id = $2 AND u.active AND `+access.ValidSession, user.SessionID, user.ID).
			Query(func(rows pgx.Rows) error {
				_, err := pgx.ForEachRow(rows, []any{&looks}, func() error { valid = true; return nil })
				return err
			})
	}
	return func() error {
		switch {
		case !valid:
			return server.ErrSignInRequired
		case looks: // It began after this request, in another tab. The request was not sent as that person.
			return access.ErrLookChanged
		}
		return nil
	}
}

// Recheck is an access.Recheck. It asks everything in one round trip. That is the same as one after the other: each
// statement sees what was committed when it begins, and the ones after the first begin once that has the lock.
func (s *Service) Recheck(tx pgx.Tx, r *http.Request, also ...func(*pgx.Batch)) (context.Context, error) {
	ctx := r.Context()
	asked := server.CurrentUser(ctx)
	user := server.User{SessionID: asked.SessionID, Scheduled: asked.Scheduled, Link: asked.Link, Token: asked.Token, Look: asked.Look}
	batch := &pgx.Batch{}
	send := func() error {
		if len(also) == 0 {
			return tx.SendBatch(ctx, batch).Close()
		}
		for _, queue := range also {
			queue(batch)
		}
		return store.SendLast(ctx, tx, batch)
	}
	if asked.IsService() {
		check := access.QueueToken(batch, asked)
		if err := send(); err != nil {
			return nil, fmt.Errorf("check a token: %w", err)
		}
		role, err := check()
		if err != nil {
			return nil, err
		}
		user.ID, user.Name, user.Role = asked.ID, asked.Name, role
		return server.WithCurrentUser(ctx, user)
	}
	if asked.Look != nil { // First, as asAdministrator does.
		batch.Queue("SELECT FROM plotgres.users WHERE id = $1 FOR SHARE", asked.Look.ByID)
	}
	batch.Queue("SELECT id, email, name, role FROM plotgres.users WHERE id = $1 AND active FOR SHARE", asked.AccessID()).Query(func(rows pgx.Rows) error {
		_, err := pgx.ForEachRow(rows, []any{&user.ID, &user.Email, &user.Name, &user.Role}, func() error { return nil })
		return err
	})
	check := func() error { return nil }
	switch {
	case asked.Link != nil:
		check = access.QueueLink(batch, asked.ID, *asked.Link)
	case asked.Token != nil:
		role := access.QueueToken(batch, asked)
		check = func() error {
			_, err := role()
			return err
		}
	case asked.Look != nil:
		check = access.QueueLook(batch, asked)
	case !asked.Scheduled:
		check = queueSession(batch, asked)
	}
	if err := send(); err != nil {
		return nil, fmt.Errorf("check user: %w", err)
	}
	if user.ID == "" { // There is no such person, or not any more.
		if asked.Token != nil {
			return nil, server.ErrTokenRequired
		}
		if asked.Look != nil { // The administrator is still there.
			return nil, access.ErrLookChanged
		}
		return nil, server.ErrSignInRequired
	}
	if err := check(); err != nil {
		return nil, err
	}
	if user.Look != nil {
		user.ID = server.Nobody
	}
	return server.WithCurrentUser(ctx, user)
}

// asOneself runs a change that a user makes to their own account.
func (s *Service) asOneself(r *http.Request, change func(tx pgx.Tx) error) error {
	ctx := r.Context()
	return store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockUser(ctx, tx, server.CurrentUser(ctx).ID); err != nil {
			return err
		}
		if err := s.CheckOwnSession(tx, r); err != nil {
			return err
		}
		return change(tx)
	})
}

// asOneselfWithRole is asOneself for a change that can also change the role.
func (s *Service) asOneselfWithRole(r *http.Request, change func(tx pgx.Tx) error) error {
	ctx := r.Context()
	return store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := lockAdministrators(ctx, tx); err != nil {
			return err
		}
		if err := lockUser(ctx, tx, server.CurrentUser(ctx).ID); err != nil {
			return err
		}
		if err := s.CheckOwnSession(tx, r); err != nil {
			return err
		}
		return change(tx)
	})
}

// Authenticate finds the user of the request's session. If that is an administrator who looks as somebody else, it is that person,
// with server.User.Look.
func (s *Service) Authenticate(r *http.Request) (server.User, error) {
	cookie, err := r.Cookie(s.cookieName())
	if err != nil || cookie.Value == "" {
		return server.User{}, server.ErrNotSignedIn
	}
	ctx, tokenHash := r.Context(), hashToken(cookie.Value)

	var (
		user  server.User
		stale bool
		// These are null without a look.
		lookID, asID, asEmail, asName *string
		asRole                        *server.Role
		endsAt                        *time.Time
	)
	err = s.db.QueryRow(ctx, `
		SELECT u.id, u.email, u.name, u.role, s.id, s.last_seen_at < now() - $2::interval,
			l.id, l.ends_at, person.id, person.email, person.name, person.role
		FROM plotgres.sessions s
		JOIN plotgres.users u ON u.id = s.user_id
		LEFT JOIN plotgres.looks l ON l.session_id = s.id AND `+access.ValidLook+`
		LEFT JOIN plotgres.users person ON person.id = l.user_id
		WHERE s.token_hash = $1 AND u.active AND `+access.ValidSession, tokenHash, lastSeenPrecision).
		Scan(&user.ID, &user.Email, &user.Name, &user.Role, &user.SessionID, &stale, &lookID, &endsAt, &asID, &asEmail, &asName, &asRole)
	if errors.Is(err, pgx.ErrNoRows) {
		return server.User{}, server.ErrNotSignedIn
	}
	if err != nil {
		return server.User{}, fmt.Errorf("find session: %w", err)
	}
	if stale {
		err := store.InTx(ctx, s.db, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `
				UPDATE plotgres.sessions SET last_seen_at = now()
				WHERE token_hash = $1 AND last_seen_at < now() - $2::interval`, tokenHash, lastSeenPrecision)
			return err
		})
		if err != nil {
			// The session is valid, and the next request tries again.
			s.warn(r, "session refresh failed", slog.Any("error", err))
		}
	}
	if lookID != nil {
		user.Look = &server.Look{ID: *lookID, ByID: user.ID, ByName: user.Name, UserID: *asID, EndsAt: *endsAt}
		user.ID, user.Email, user.Name, user.Role = server.Nobody, *asEmail, *asName, *asRole
	}
	return user, nil
}

// CleanUp deletes ended sessions and expired password links until ctx ends. Every instance can run it.
func (s *Service) CleanUp(ctx context.Context) {
	for {
		deleted, err := s.deleteEndedSessions(ctx)
		if err != nil && ctx.Err() == nil {
			s.logger.LogAttrs(ctx, slog.LevelError, "session cleanup failed", slog.Any("error", err))
		} else if deleted > 0 {
			s.logger.LogAttrs(ctx, slog.LevelInfo, "ended sessions deleted", slog.Int64("count", deleted))
		}
		if err := s.endWeakSessions(ctx); err != nil && ctx.Err() == nil {
			s.logger.LogAttrs(ctx, slog.LevelError, "sessions without a second factor not ended", slog.Any("error", err))
		}
		if err := s.deleteExpiredLinks(ctx); err != nil && ctx.Err() == nil {
			s.logger.LogAttrs(ctx, slog.LevelError, "password link cleanup failed", slog.Any("error", err))
		}
		if sleep(ctx, cleanupInterval) != nil {
			return
		}
	}
}

func (s *Service) deleteEndedSessions(ctx context.Context) (total int64, err error) {
	for {
		var deleted int64
		err := store.InTx(ctx, s.db, func(tx pgx.Tx) error {
			// Skipping locked rows lets instances share the work without deadlocks.
			tag, err := tx.Exec(ctx, `
				DELETE FROM plotgres.sessions WHERE id IN (
					SELECT s.id FROM plotgres.sessions s WHERE NOT `+access.ValidSession+`
					LIMIT $1 FOR UPDATE SKIP LOCKED)`, cleanupBatch)
			deleted = tag.RowsAffected()
			return err
		})
		if err != nil {
			return total, fmt.Errorf("delete ended sessions: %w", err)
		}
		total += deleted
		if deleted < cleanupBatch {
			return total, nil
		}
	}
}

func (s *Service) deleteExpiredLinks(ctx context.Context) error {
	return store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		for _, table := range []linkTable{linksFromAdministrators, linksOnRequest} {
			_, err := tx.Exec(ctx, "DELETE FROM "+string(table)+` WHERE token_hash IN (
				SELECT token_hash FROM `+string(table)+` WHERE expires_at <= now() FOR UPDATE SKIP LOCKED)`)
			if err != nil {
				return err
			}
		}
		return nil
	})
}
