package runs

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// firstView notes once for the whole installation that somebody else than its owner saw a result on a dashboard of the
// team. The first steps end with that. It stores a time, and not who it was or which dashboard.
type firstView struct {
	// known is whether the time is there, so that nothing asks for it again.
	known atomic.Bool

	mu sync.Mutex
	// asked is when each person last asked about a dashboard. The answer was no then, or is on its way.
	asked map[view]time.Time
}

type view struct{ userID, dashboardID string }

// askAgain is how long a no holds, so that somebody who works alone does not cause a statement with each card. Others
// do not wait for it, and neither does the same person on another dashboard.
const askAgain = time.Minute

// mayAsk is whether nobody asked about this just now, and notes that somebody does.
func (f *firstView) mayAsk(v view, now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if at, ok := f.asked[v]; ok && now.Sub(at) < askAgain {
		return false
	}
	maps.DeleteFunc(f.asked, func(_ view, at time.Time) bool { return now.Sub(at) >= askAgain })
	f.asked[v] = now
	return true
}

// forget lets the next card ask at once, because there was no answer.
func (f *firstView) forget(v view) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.asked, v)
}

// noteFirstView returns whether the time is there now. It changes nothing if the user $2 owns the dashboard $1, or if that
// is private or in the archive.
var noteFirstView = `
	WITH noted AS (
		UPDATE plotgres.instance_settings SET dashboard_seen_at = now()
		WHERE dashboard_seen_at IS NULL AND EXISTS (
			SELECT FROM plotgres.dashboards d WHERE d.id = $1 AND ` + access.Shared("d") + ` AND ` + library.OwnerOf("d") + ` <> $2)
		RETURNING true)
	SELECT EXISTS (SELECT FROM noted) OR (SELECT dashboard_seen_at IS NOT NULL FROM plotgres.instance_settings)`

// streamCard is stream for a card on the screen of a person, whether its query runs or its result was stored.
func (s *Service) streamCard(w http.ResponseWriter, r *http.Request, j job) {
	user := server.CurrentUser(r.Context())
	if s.firstView.known.Load() || user.Look != nil || user.Token != nil || user.Link != nil || j.refreshed {
		s.stream(w, r, j)
		return
	}
	succeeded := false
	j.delivered = func() { succeeded = true }
	s.stream(w, r, j)
	if succeeded {
		s.noteView(r.Context(), user.ID, j.dashboardID)
	}
}

// noteView does not keep the answer waiting, and a failure is only logged: the next card tries again.
func (s *Service) noteView(ctx context.Context, userID, dashboardID string) {
	seen := view{userID, dashboardID}
	if !s.firstView.mayAsk(seen, time.Now()) {
		return
	}
	s.history.inBackground(ctx, func(ctx context.Context) {
		known := false
		err := store.InTx(ctx, s.db, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, noteFirstView, dashboardID, userID).Scan(&known)
		})
		if err != nil {
			s.firstView.forget(seen)
			s.logger.LogAttrs(ctx, slog.LevelWarn, "the first view of a dashboard could not be noted", slog.Any("error", err))
			return
		}
		if known {
			s.firstView.known.Store(true)
		}
	})
}
