package sharing

import (
	"context"
	"encoding/base64"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/runs"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// linkHeader has the token. It is never in an address, because servers, proxies and browsers
// write those down.
const linkHeader = "Plotgres-Link"

// showTime is how long a visitor can take to receive the dashboard without its rows.
const showTime = 30 * time.Second

// visitedLink is what a visitor's link is for.
type visitedLink struct {
	server.Link
	dashboardID string
	cardID      *string
	maker       server.User
}

// forVisitor finds the link of a request, and keeps the requests within the limits. Whatever
// is wrong with a link, the answer is the same.
func (s *Service) forVisitor(next func(http.ResponseWriter, *http.Request, visitedLink)) http.Handler {
	return s.visitedBy(func(r *http.Request) (visitedLink, error) { return s.find(r.Context(), r.Header.Get(linkHeader)) }, next)
}

func (s *Service) visitedBy(find func(*http.Request) (visitedLink, error), next func(http.ResponseWriter, *http.Request, visitedLink)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Referrer-Policy", "no-referrer")
		// Nothing of the body is read before the link is known to work. Then its own limit keeps
		// those who send it slowly from having all places.
		leave, retryAfter := s.limits.enter(server.ClientIP(r.Context()))
		if leave == nil {
			s.refuseBusy(w, r, retryAfter)
			return
		}
		defer leave()
		r = r.WithContext(store.ForVisitor(r.Context()))
		visited, err := find(r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		leaveLink, retryAfter := s.limits.use(visited.Principal())
		if leaveLink == nil {
			s.refuseBusy(w, r, retryAfter)
			return
		}
		defer leaveLink()
		next(w, r.WithContext(server.WithVisitor(r.Context(), visited.maker, visited.Link)), visited)
	})
}

// ForVisitors makes a handler answer only to visitors whose link works, within their limits.
func (s *Service) ForVisitors(next http.Handler) http.Handler {
	return s.forVisitor(func(w http.ResponseWriter, r *http.Request, _ visitedLink) { next.ServeHTTP(w, r) })
}

// ForEmbedded is ForVisitors for whoever has a token of another site.
func (s *Service) ForEmbedded(next http.Handler) http.Handler {
	return s.forEmbedded(func(w http.ResponseWriter, r *http.Request, _ visitedLink) { next.ServeHTTP(w, r) })
}

func (s *Service) refuseBusy(w http.ResponseWriter, r *http.Request, retryAfter float64) {
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retryAfter))))
	s.fail(w, r, runs.ErrBusy)
}

// find returns the link with this token if it works now, or access.ErrLinkGone.
func (s *Service) find(ctx context.Context, token string) (visitedLink, error) {
	v := visitedLink{Link: server.Link{AlwaysOn: s.alwaysOn()}}
	// What cannot be a token is not worth a question to the database.
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if s.isForbidden() || err != nil || len(decoded) != tokenBytes {
		return v, access.ErrLinkGone
	}
	err = s.db.QueryRow(ctx, `
		SELECT l.id::text, l.dashboard_id::text, l.card_id::text, l.show_lists, u.id::text, u.email, u.name, u.role
		FROM plotgres.share_links l JOIN plotgres.users u ON u.id = l.created_by
		WHERE l.token_hash = $1 AND `+access.ValidLink("$2::boolean"), hashToken(token), v.AlwaysOn).
		Scan(&v.ID, &v.dashboardID, &v.cardID, &v.ShowLists, &v.maker.ID, &v.maker.Email, &v.maker.Name, &v.maker.Role)
	if isNoRows(err) {
		return v, access.ErrLinkGone
	}
	if err != nil {
		return v, fmt.Errorf("find a public link: %w", err)
	}
	return v, nil
}

// show answers with everything of the dashboard except for the rows.
func (s *Service) show(w http.ResponseWriter, r *http.Request, visited visitedLink) {
	answer := struct {
		dashboards.VisitorView
		// EmbedOrigins are the sites whose page around this one may learn its height.
		EmbedOrigins []string `json:"embed_origins"`
	}{}
	err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
		now, err := s.current(r.Context(), tx)
		if err != nil {
			return err
		}
		answer.EmbedOrigins = now.EmbedOrigins
		answer.VisitorView, err = dashboards.OpenForVisitor(r.Context(), tx, visited.dashboardID, visited.cardID)
		return err
	})
	if err != nil {
		s.failVisitor(w, r, err)
		return
	}
	server.FinishBy(w, time.Now().Add(showTime))
	server.WriteJSON(w, http.StatusOK, answer)
}

func (s *Service) run(w http.ResponseWriter, r *http.Request, visited visitedLink) {
	var in struct {
		Filters dashboards.FilterValues `json:"filters"`
		// Version is that of the dashboard on the screen.
		Version int `json:"version"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	cardID, err := dashboards.CardForVisitor(r.Context(), s.db, visited.Link, visited.dashboardID, visited.cardID, r.PathValue("key"))
	if err != nil {
		s.failVisitor(w, r, err)
		return
	}
	s.runner.RunForVisitor(w, r, runs.Visit{DashboardID: visited.dashboardID, CardID: cardID, Version: in.Version, Filters: in.Filters})
}

// list answers with the values of a filter, if the link shows them.
func (s *Service) list(w http.ResponseWriter, r *http.Request, visited visitedLink) {
	var in struct {
		runs.ListSearch
		Filters dashboards.FilterValues `json:"filters"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	s.runner.ListForVisitor(w, r, runs.VisitedList{DashboardID: visited.dashboardID, CardID: visited.cardID, Filter: r.PathValue("name"), Search: in.ListSearch, Filters: in.Filters})
}

// failVisitor hides that something else than the link is missing, such as a dashboard that was
// deleted a moment ago.
func (s *Service) failVisitor(w http.ResponseWriter, r *http.Request, err error) {
	if known, ok := asAPIError(err); ok && known.Status == http.StatusNotFound {
		if user := server.CurrentUser(r.Context()); user.Link.Signed != nil {
			s.logRefusal(r, "nothing on the dashboard can be shown", user.Link.LogAttr())
		}
		err = access.ErrLinkGone
	}
	s.fail(w, r, err)
}
