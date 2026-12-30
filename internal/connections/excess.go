package connections

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// This looks regularly at what the user of each connection may do besides reading, and keeps the result for administrators.
// docs/adr/0067-watching-database-users.md has the reasons.

const (
	// rightsInterval is about the time between two looks at a connection.
	rightsInterval = 24 * time.Hour
	// rightsRetry is when to look again at a database that did not answer, or if the instance ended meanwhile.
	rightsRetry = 6 * time.Hour
	// rightsTimeout is for connecting and reading together.
	rightsTimeout = 30 * time.Second
	// rightsStart leaves the start of the server to people, and rightsPoll is how often to ask what is due.
	rightsStart, rightsPoll = time.Minute, 5 * time.Minute
)

// rightsTurn is a look at a connection. If its due is not the stored one any more, somebody saved the connection or looked since.
type rightsTurn struct {
	id  string
	due time.Time
}

// takeDueRights takes a connection that is due, so that no other instance does, or returns access.ErrNotFound.
func takeDueRights(ctx context.Context, tx pgx.Tx) (turn rightsTurn, err error) {
	err = tx.QueryRow(ctx, `UPDATE plotgres.connections SET rights_due_at = now() + $1 WHERE id = (
			SELECT id FROM plotgres.connections WHERE rights_due_at <= now() ORDER BY rights_due_at LIMIT 1 FOR NO KEY UPDATE SKIP LOCKED)
		RETURNING id::text, rights_due_at`, rightsRetry).Scan(&turn.id, &turn.due)
	return turn, notFoundOr(err, "take a connection whose rights are due")
}

// readRightsTurn is for somebody who looks now. It changes nothing, so a look that fails does not put off the regular one.
func readRightsTurn(ctx context.Context, tx pgx.Tx, id string) (turn rightsTurn, err error) {
	err = tx.QueryRow(ctx, "SELECT id::text, rights_due_at FROM plotgres.connections WHERE id = $1", id).Scan(&turn.id, &turn.due)
	return turn, notFoundOr(err, "find connection")
}

// rightsOf looks at the rights of a connection, and keeps what is too much. A database that does not answer changes nothing.
func (s *Service) rightsOf(ctx context.Context, turn rightsTurn) (query.RightsReport, error) {
	connection, err := s.Load(ctx, turn.id)
	if err != nil {
		return query.RightsReport{}, err
	}
	report, err := s.queries.Rights(ctx, connection)
	if err != nil {
		return query.RightsReport{}, err
	}
	return report, s.keepExcess(ctx, turn, report.Excess)
}

func (s *Service) keepExcess(ctx context.Context, turn rightsTurn, found []query.Excess) error {
	err := store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		// The times drift apart, so that connections that were made together are not looked at together for ever. It is less than
		// a day, because the route for what is due can be called only once a day.
		tag, err := tx.Exec(ctx, `UPDATE plotgres.connections SET rights_checked_at = now(), rights_due_at = now() + $3::interval * (0.75 + 0.2 * random())
			WHERE id = $1 AND rights_due_at = $2`, turn.id, turn.due, rightsInterval)
		if err != nil || tag.RowsAffected() == 0 {
			return err // What was found can be about an earlier database user.
		}
		if _, err := tx.Exec(ctx, "DELETE FROM plotgres.connection_excess_rights WHERE connection_id = $1 AND kind <> ALL ($2)", turn.id, found); err != nil {
			return err
		}
		// What is there already stays hidden if it was.
		_, err = tx.Exec(ctx, "INSERT INTO plotgres.connection_excess_rights (connection_id, kind) SELECT $1, unnest($2::text[]) ON CONFLICT DO NOTHING", turn.id, found)
		return err
	})
	if err != nil {
		return fmt.Errorf("keep the rights of a database user: %w", err)
	}
	return nil
}

// WatchRights looks at the rights of every connection about once a day, and soon after it was saved, until ctx ends. Every
// instance can run it.
func (s *Service) WatchRights(ctx context.Context) {
	wait := rightsStart
	for {
		select {
		case <-time.After(wait):
		case <-s.saved:
		case <-ctx.Done():
			return
		}
		s.CheckRights(ctx)
		wait = rightsPoll
	}
}

// CheckRights looks at the connections that are due now, one after the other. It is what WatchRights does regularly. While it
// runs already on this instance, another call does nothing.
func (s *Service) CheckRights(ctx context.Context) {
	if !s.checking.TryLock() {
		return
	}
	defer s.checking.Unlock()
	for {
		var turn rightsTurn
		err := store.InTx(ctx, s.db, func(tx pgx.Tx) (err error) {
			turn, err = takeDueRights(ctx, tx)
			return err
		})
		if errors.Is(err, access.ErrNotFound) {
			return
		}
		if err != nil {
			if ctx.Err() == nil {
				s.logger.LogAttrs(ctx, slog.LevelWarn, "the rights of database users could not be checked", slog.Any("error", err))
			}
			return
		}
		s.checkRights(ctx, turn)
	}
}

func (s *Service) checkRights(caller context.Context, turn rightsTurn) {
	ctx, cancel := context.WithTimeout(query.InBackground(caller), rightsTimeout)
	defer cancel()
	if _, err := s.rightsOf(ctx, turn); err != nil {
		if caller.Err() != nil {
			s.giveBackRights(caller, turn)
		}
		// Whoever uses the connection hears of it anyway. Nobody has to act because of this check.
		s.logger.LogAttrs(ctx, slog.LevelDebug, "the rights of a database user were not checked",
			slog.String("connection_id", turn.id), slog.Any("error", err))
	}
}

// giveBackRights is for a look that was cut off because a call for due work ended, or the server stops. The connection is due
// again, behind all others that are.
func (s *Service) giveBackRights(ended context.Context, turn rightsTurn) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ended), time.Second)
	defer cancel()
	if _, err := s.db.Exec(ctx, "UPDATE plotgres.connections SET rights_due_at = now() WHERE id = $1 AND rights_due_at = $2", turn.id, turn.due); err != nil {
		s.logger.LogAttrs(ctx, slog.LevelWarn, "a check of the rights of a database user could not be given back", slog.String("connection_id", turn.id), slog.Any("error", err))
	}
}

// wakeRights lets WatchRights look at a connection that was just saved.
func (s *Service) wakeRights() {
	select {
	case s.saved <- struct{}{}:
	default:
	}
}

// forgetExcess is for a connection that has another database user now.
func forgetExcess(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, "DELETE FROM plotgres.connection_excess_rights WHERE connection_id = $1", id)
	if err == nil {
		_, err = tx.Exec(ctx, "UPDATE plotgres.connections SET rights_checked_at = NULL WHERE id = $1", id)
	}
	if err != nil {
		return fmt.Errorf("forget the rights of a database user: %w", err)
	}
	return nil
}

type excessBody struct {
	Kind   query.Excess `json:"kind"`
	Hidden bool         `json:"hidden"`
}

// rightsCheck is the result of the last look.
type rightsCheck struct {
	// CheckedAt is null until the database answered once.
	CheckedAt *time.Time `json:"checked_at"`
	// Excess is empty if the user can only read. The worst comes first.
	Excess []excessBody `json:"excess"`
}

// rightsChecks returns the last result for each of these connections.
func rightsChecks(ctx context.Context, db access.DB, ids ...string) (map[string]*rightsCheck, error) {
	rows, _ := db.Query(ctx, `SELECT c.id::text, c.rights_checked_at, e.kind, e.hidden
		FROM plotgres.connections c LEFT JOIN plotgres.connection_excess_rights e ON e.connection_id = c.id
		WHERE c.id = ANY ($1) ORDER BY array_position($2::text[], e.kind)`, ids, query.ExcessKinds)
	var (
		id      string
		checked *time.Time
		kind    *query.Excess
		hidden  *bool
	)
	found := map[string]*rightsCheck{}
	_, err := pgx.ForEachRow(rows, []any{&id, &checked, &kind, &hidden}, func() error {
		if found[id] == nil {
			found[id] = &rightsCheck{checked, []excessBody{}}
		}
		if kind != nil {
			found[id].Excess = append(found[id].Excess, excessBody{*kind, *hidden})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read what database users may do: %w", err)
	}
	return found, nil
}

// addRights gives administrators the last look at the rights of these connections.
func (s *Service) addRights(ctx context.Context, bodies []body) error {
	var ids []string
	for _, b := range bodies {
		if b.details != nil {
			ids = append(ids, b.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	found, err := rightsChecks(ctx, s.db, ids...)
	if err != nil {
		return err
	}
	for _, b := range bodies {
		if b.details != nil {
			b.RightsCheck = found[b.ID]
		}
	}
	return nil
}

// hiddenOf returns the sorts without a warning, for the activity log.
func hiddenOf(ctx context.Context, tx pgx.Tx, id string) (string, error) {
	found, err := rightsChecks(ctx, tx, id)
	if err != nil {
		return "", err
	}
	var hidden []string
	for _, e := range found[id].Excess {
		if e.Hidden {
			hidden = append(hidden, string(e.Kind))
		}
	}
	return strings.Join(hidden, ", "), nil
}

// hideExcess decides for which sorts of rights there is no warning any more. A sort that is found later has one again.
func (s *Service) hideExcess(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kinds []query.Excess `json:"kinds"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	id, err := access.PathID(r, "id")
	if err == nil && slices.ContainsFunc(in.Kinds, func(kind query.Excess) bool { return !slices.Contains(query.ExcessKinds, kind) }) {
		err = errInvalidExcess
	}
	if err == nil {
		err = s.asAdministrator(r, func(tx pgx.Tx) error { return writeHidden(ctx, tx, id, in.Kinds) })
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeHidden(ctx context.Context, tx pgx.Tx, id string, kinds []query.Excess) error {
	c, err := find(ctx, tx, id, "FOR NO KEY UPDATE")
	if err != nil {
		return err
	}
	was, err := hiddenOf(ctx, tx, id)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE plotgres.connection_excess_rights SET hidden = kind = ANY ($2) WHERE connection_id = $1", id, append([]query.Excess{}, kinds...))
	if err != nil {
		return fmt.Errorf("hide the rights of a database user: %w", err)
	}
	is, err := hiddenOf(ctx, tx, id)
	if err != nil || was == is {
		return err
	}
	return recordEvent(ctx, tx, audit.ConnectionChanged, c, audit.Changed("hidden_rights", was, is))
}
