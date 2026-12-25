package auth

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// An administrator can look at Plotgres as somebody else, to see what they see. docs/adr/0052 has the reasons for the
// rules. While it lasts, Authenticate returns that person for the session, with server.User.Look.

const (
	// lookTime is how long a look lasts. Nothing makes it longer: somebody who needs more begins another one, which the
	// audit log has too.
	lookTime = 15 * time.Minute
	// lookCheck is how often looks are found that ended without a request.
	lookCheck = time.Minute
)

// Why a look ended, as the audit log has it.
const (
	lookEnded     = "ended" // by hand
	lookSignedOut = "signed_out"
	lookTimeOver  = "time"
	lookNoAccess  = "access" // somebody lost the role, or is not active any more
)

// lookBody is what the web app shows all the time.
type lookBody struct {
	ID string      `json:"id"`
	By audit.Named `json:"by"`
	// SecondsLeft, because the clock of a browser can be wrong.
	SecondsLeft int `json:"seconds_left"`
}

func lookOf(user server.User) *lookBody {
	if user.Look == nil {
		return nil
	}
	return &lookBody{user.Look.ID, audit.Named{ID: user.Look.ByID, Name: user.Look.ByName}, int(max(0, time.Until(user.Look.EndsAt)).Seconds())}
}

func (s *Service) beginLook(w http.ResponseWriter, r *http.Request) {
	var input struct {
		UserID string `json:"user_id"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	ctx, looker := r.Context(), server.CurrentUser(r.Context())
	id, err := access.ParseID(input.UserID)
	if err != nil {
		s.fail(w, r, errUserNotFound)
		return
	}
	var endsAt time.Time
	err = s.asAdministrator(r, func(tx pgx.Tx, _ []string) error {
		var (
			name   string
			role   server.Role
			active bool
		)
		err := tx.QueryRow(ctx, "SELECT name, role, active FROM plotgres.users WHERE id = $1 FOR SHARE", id).Scan(&name, &role, &active)
		switch {
		case err != nil:
			return notFoundOr(err, "find whom to look as")
		case !active:
			return errUserNotFound
		case role == server.RoleAdministrator:
			return errLookAsAdministrator
		}
		// What is left of an earlier one is over, or asAdministrator would have refused this.
		if err := endLooks(ctx, tx, "", "l.session_id = $1", looker.SessionID); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO plotgres.looks (session_id, looker_id, user_id, role, ends_at) VALUES ($1, $2, $3, $4, now() + $5::interval)
			RETURNING ends_at`, looker.SessionID, looker.ID, id, role, lookTime).Scan(&endsAt)
		if err != nil {
			return fmt.Errorf("begin a look: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{Action: audit.LookStarted, Actor: audit.CurrentUser(ctx), Target: audit.User(id, name)})
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "an administrator looks as somebody else", actor(r), slog.String("user_id", id))
	server.WriteJSON(w, http.StatusCreated, struct {
		EndsAt time.Time `json:"ends_at"`
	}{endsAt})
}

// endLook also answers a session without a look, so that two tabs can end it.
func (s *Service) endLook(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	err := store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		return endLooks(ctx, tx, lookEnded, "l.session_id = $1", server.CurrentUser(ctx).SessionID)
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if user := server.CurrentUser(ctx); user.Look != nil {
		s.info(r, "an administrator stopped to look as somebody else", slog.String("user_id", user.ID))
	}
	w.WriteHeader(http.StatusNoContent)
}

// endLooks deletes the looks that fit a condition about l, and records their ends. reason is for those that still worked.
// Why the others ended can be seen, because everything else that ends one leaves the row.
func endLooks(ctx context.Context, tx pgx.Tx, reason, condition string, args ...any) error {
	type ended struct {
		Looker, Person audit.Named
		Reason         string
	}
	args = append(args, reason)
	rows, err := tx.Query(ctx, fmt.Sprintf(`
		WITH found AS (
			SELECT l.id, CASE
				WHEN %[1]s THEN $%[3]d
				WHEN NOT (looker.active AND looker.role = 'administrator' AND person.active AND person.role = l.role) THEN '%[4]s'
				WHEN l.ends_at <= now() THEN '%[5]s'
				ELSE '%[6]s' END AS reason
			FROM plotgres.looks l JOIN plotgres.users looker ON looker.id = l.looker_id JOIN plotgres.users person ON person.id = l.user_id
			WHERE %[2]s
			FOR UPDATE OF l SKIP LOCKED),
		deleted AS (DELETE FROM plotgres.looks l USING found WHERE l.id = found.id RETURNING l.looker_id, l.user_id, l.started_at, found.reason)
		SELECT looker.id::text, looker.name, person.id::text, person.name, d.reason
		FROM deleted d JOIN plotgres.users looker ON looker.id = d.looker_id JOIN plotgres.users person ON person.id = d.user_id
		ORDER BY d.started_at`, access.ValidLook, condition, len(args), lookNoAccess, lookTimeOver, lookSignedOut), args...)
	if err != nil {
		return fmt.Errorf("end looks: %w", err)
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (e ended, err error) {
		return e, row.Scan(&e.Looker.ID, &e.Looker.Name, &e.Person.ID, &e.Person.Name, &e.Reason)
	})
	if err != nil {
		return fmt.Errorf("end looks: %w", err)
	}
	for _, e := range all {
		if err := audit.Record(ctx, tx, audit.Event{Action: audit.LookEnded, Actor: &e.Looker, Target: audit.User(e.Person.ID, e.Person.Name),
			Changes: []audit.Change{{Field: "reason", New: &e.Reason}}}); err != nil {
			return err
		}
	}
	return nil
}

// endLooksOf ends the looks as somebody who signs out or whom somebody signs out, and those in sessions of theirs that are
// gone. It comes after the statement that ends the sessions.
func endLooksOf(ctx context.Context, tx pgx.Tx, userIDs ...string) error {
	return endLooks(ctx, tx, lookSignedOut, "l.user_id = ANY ($1::uuid[]) OR l.session_id IS NULL AND l.looker_id = ANY ($1::uuid[])", userIDs)
}

// endBrokenLooks ends those that a change of somebody's role, or of whether they are active, has stopped. Otherwise they would
// work again if the change is taken back.
func endBrokenLooks(ctx context.Context, tx pgx.Tx, userID string) error {
	return endLooks(ctx, tx, "", "(l.user_id = $1 OR l.looker_id = $1) AND NOT "+access.ValidLook, userID)
}

// EndLooks records the ends of looks that nobody recorded yet, such as those whose time is over. They have not worked since.
func (s *Service) EndLooks(ctx context.Context) {
	err := store.InTx(ctx, s.db, func(tx pgx.Tx) error { return endLooks(ctx, tx, "", "NOT "+access.ValidLook) })
	if err != nil && ctx.Err() == nil {
		s.logger.LogAttrs(ctx, slog.LevelError, "the ends of looks could not be recorded", slog.Any("error", err))
	}
}

// WatchLooks does that until ctx ends. Every instance can run it.
func (s *Service) WatchLooks(ctx context.Context) {
	for {
		s.EndLooks(ctx)
		if sleep(ctx, lookCheck) != nil {
			return
		}
	}
}
