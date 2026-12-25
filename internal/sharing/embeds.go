package sharing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/dashboards"
	"github.com/Sealos/plotgres/internal/events"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// embed is the embed of a dashboard as everybody sees it who may change the dashboard.
type embed struct {
	ID string `json:"id"`
	// SavedBy is the person with whose access it runs.
	SavedBy named     `json:"saved_by"`
	SavedAt time.Time `json:"saved_at"`
	// Works says nothing about whether embedding is on at all.
	Works   bool          `json:"works"`
	Filters []embedFilter `json:"filters"`
	// LeftOut are the cards that nobody gets.
	LeftOut []dashboards.Unfiltered `json:"left_out"`
	// Events are those that visitors see on charts over time.
	Events []events.Chosen `json:"events"`
	// Removable is whether the person who asks may stop it.
	Removable bool `json:"removable"`

	owner string // of the dashboard
}

type embedFilter struct {
	// FilterID is nil if the filter was deleted.
	FilterID *string `json:"filter_id"`
	Signed   bool    `json:"signed"`
	// Name is what the token calls a signed filter.
	Name string `json:"name,omitempty"`
	// Hidden is there for a filter that the person who asks may not know of. Nothing else says which one it is.
	Hidden bool `json:"hidden,omitempty"`
}

// hide leaves out what a person may not know of the filters. known are those that the dashboard shows them. Of one that was
// deleted nobody can tell who knew it, so its name is only for whoever chose it, and administrators.
func (e *embed) hide(user server.User, known []dashboards.FilterName) {
	isKnown := func(id string) bool {
		return slices.ContainsFunc(known, func(f dashboards.FilterName) bool { return f.ID == id })
	}
	for i, f := range e.Filters {
		switch {
		case f.FilterID == nil && user.Role != server.RoleAdministrator && user.ID != e.SavedBy.ID:
			e.Filters[i].Name = ""
		case f.FilterID != nil && !isKnown(*f.FilterID):
			e.Filters[i] = embedFilter{Signed: f.Signed, Hidden: true}
		}
	}
	for i, c := range e.LeftOut {
		if seen := slices.DeleteFunc(slices.Clone(c.Filters), func(id string) bool { return !isKnown(id) }); len(seen) < len(c.Filters) {
			e.LeftOut[i].Filters, e.LeftOut[i].HasHidden = seen, true
		}
	}
}

// mayRemove is like that of a public link: whoever saved it, and administrators. The owner of the dashboard could take that away
// too. Others could not make it again, and the visitors of the other site would see nothing.
func (e *embed) mayRemove(user server.User) bool {
	return user.Role == server.RoleAdministrator || user.ID == e.SavedBy.ID || user.ID == e.owner
}

// dashboardEmbedding is what an editor needs to embed a dashboard.
type dashboardEmbedding struct {
	Enabled      bool     `json:"enabled"`
	EmbedOrigins []string `json:"embed_origins"`
	// Private is whether there cannot be one, because the dashboard is in a personal folder.
	Private bool                    `json:"private"`
	Filters []dashboards.FilterName `json:"filters"`
	Embed   *embed                  `json:"embed"`
}

func readDashboardEmbed(ctx context.Context, tx pgx.Tx, dashboardID string) (*embed, error) {
	e := &embed{Filters: []embedFilter{}}
	err := tx.QueryRow(ctx, `
		SELECT e.id::text, u.id::text, u.name, e.updated_at, `+access.ValidEmbed("true")+`, d.owner_id::text
		FROM plotgres.embeds e JOIN plotgres.users u ON u.id = e.created_by JOIN plotgres.dashboards d ON d.id = e.dashboard_id
		WHERE e.dashboard_id = $1`, dashboardID).
		Scan(&e.ID, &e.SavedBy.ID, &e.SavedBy.Name, &e.SavedAt, &e.Works, &e.owner)
	if isNoRows(err) {
		return nil, nil //nolint:nilnil // Most dashboards have none.
	}
	if err != nil {
		return nil, fmt.Errorf("find the embed of a dashboard: %w", err)
	}
	rows, _ := tx.Query(ctx, "SELECT filter_id::text, is_signed, coalesce(name, '') FROM plotgres.embed_filters WHERE embed_id = $1 AND (is_signed OR filter_id IS NOT NULL) ORDER BY name, filter_id", e.ID)
	e.Filters, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (f embedFilter, err error) {
		return f, row.Scan(&f.FilterID, &f.Signed, &f.Name)
	})
	if err != nil {
		return nil, fmt.Errorf("find the filters of an embed: %w", err)
	}
	chosen, err := events.Embeds.Of(ctx, tx, e.ID)
	if e.Events = chosen[e.ID]; e.Events == nil {
		e.Events = []events.Chosen{}
	}
	return e, err
}

func (s *Service) readDashboardEmbedding(ctx context.Context, tx pgx.Tx, dashboardID string) (now dashboardEmbedding, err error) {
	user := server.CurrentUser(ctx)
	if err := library.RequireDashboard(ctx, tx, user, dashboardID); err != nil {
		return now, err
	}
	if err := tx.QueryRow(ctx, "SELECT folder_id IS NULL FROM plotgres.dashboards WHERE id = $1", dashboardID).Scan(&now.Private); err != nil {
		return now, err
	}
	if now.Enabled, err = s.embeddingOn(ctx, tx); err != nil {
		return now, err
	}
	sites, err := s.current(ctx, tx)
	if err != nil {
		return now, err
	}
	now.EmbedOrigins = sites.EmbedOrigins
	if now.Filters, err = dashboards.FilterNames(ctx, tx, user, dashboardID); err != nil {
		return now, err
	}
	if now.Embed, err = readDashboardEmbed(ctx, tx, dashboardID); err != nil || now.Embed == nil {
		return now, err
	}
	now.Embed.LeftOut, now.Embed.Removable = []dashboards.Unfiltered{}, now.Embed.mayRemove(user)
	if !now.Private { // Otherwise nobody sees any of it.
		if now.Embed.LeftOut, err = dashboards.FindUnfiltered(ctx, tx, visitorOf(now.Embed.SavedBy.ID), dashboardID, now.Embed.signed()); err != nil {
			return now, err
		}
	}
	now.Embed.hide(user, now.Filters)
	return now, nil
}

// signed returns the filters that have a signed value.
func (e *embed) signed() (ids []string) {
	for _, f := range e.Filters {
		if f.Signed && f.FilterID != nil {
			ids = append(ids, *f.FilterID)
		}
	}
	return ids
}

func (s *Service) getEmbed(w http.ResponseWriter, r *http.Request) {
	var now dashboardEmbedding
	id, err := access.PathID(r, "id")
	if err == nil {
		err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
			now, err = s.readDashboardEmbedding(r.Context(), tx, id)
			return err
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, now)
}

var (
	errEmbeddingOff = &server.APIError{Status: http.StatusForbidden, Code: "embedding_off",
		Message: "Embedding with signed tokens is turned off. An administrator can turn it on in the settings."}
	errEmbedPrivate = &server.APIError{Status: http.StatusConflict, Code: "private_dashboard",
		Message: "This dashboard is private. Move it to a folder of the team before another site shows it."}
	errEmbedNoAccess = server.Invalid("share_no_access",
		"You do not have access to every card of this dashboard. Only someone who has can let another site show it.")
	errEmbedOfOthers = &server.APIError{Status: http.StatusForbidden, Code: "embed_of_others",
		Message: "Only the person who saved this, the owner of the dashboard and administrators can stop it."}
	errEmbedNothing = server.Invalid("share_nothing",
		"There is nothing that another site could show. The connections of these cards do not allow it, or their questions are gone.")
	errNothingSigned = server.Invalid("nothing_signed",
		"Choose at least one filter whose value the other site signs. Without one, every visitor would see the same.")
	errEmbedFilter = server.Invalid("invalid_filter", "Choose filters of this dashboard, each of them once.")
)

// errUnfiltered names the cards that would show everything.
func errUnfiltered(cards []dashboards.Unfiltered, filters []dashboards.FilterName) error {
	var lines []string
	for _, c := range cards {
		var titles []string
		for _, id := range c.Filters {
			i := slices.IndexFunc(filters, func(f dashboards.FilterName) bool { return f.ID == id })
			titles = append(titles, filters[i].Title)
		}
		lines = append(lines, fmt.Sprintf("%s (%s)", c.Title, strings.Join(titles, ", ")))
	}
	return server.Invalid("cards_not_filtered", "These cards would show the rows of everybody, because a signed filter does not always act on them: "+strings.Join(lines, "; ")+
		". Let the filter act on them, or remove them from the dashboard. A condition in an optional part, [[ … ]], must not depend on another filter that can be empty, and a filter of a built question must not be joined with others by or, and has to compare with the whole value, such as is or is any of.")
}

type embedInput struct {
	// Signed and Open are identifiers of filters.
	Signed []string `json:"signed"`
	Open   []string `json:"open"`
	// Events are those that visitors see. They stay as they are if it is left out.
	Events *[]events.Read `json:"events"`
}

// putEmbed makes the embed of a dashboard, or changes it. From then on it runs with the access of whoever asked.
func (s *Service) putEmbed(w http.ResponseWriter, r *http.Request) {
	var in embedInput
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var now dashboardEmbedding
	id, err := access.PathID(r, "id")
	if err == nil && len(in.Signed) == 0 {
		err = errNothingSigned
	}
	if err == nil {
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			if err := s.saveEmbed(ctx, tx, id, in); err != nil {
				return err
			}
			now, err = s.readDashboardEmbedding(ctx, tx, id)
			return err
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("save an embed: %w", err))
		return
	}
	s.infoEmbed(r, "embed saved", now.Embed.ID)
	server.WriteJSON(w, http.StatusOK, now)
}

func (s *Service) saveEmbed(ctx context.Context, tx pgx.Tx, dashboardID string, in embedInput) error {
	enabled, err := s.embeddingOn(ctx, tx)
	if err != nil {
		return err
	}
	if !enabled {
		return errEmbeddingOff
	}
	if in.Events != nil {
		if err := library.KeepFolders(ctx, tx); err != nil {
			return err
		}
	}
	// The lock keeps its cards and filters as they are, and others from saving at the same time.
	name, isPrivate, err := lockDashboard(ctx, tx, dashboardID)
	if err != nil {
		return err
	}
	if isPrivate {
		return errEmbedPrivate
	}
	switch err := checkCards(ctx, tx, dashboardID, nil); {
	case errors.Is(err, errNoAccess):
		return errEmbedNoAccess
	case errors.Is(err, errNothing):
		return errEmbedNothing
	case err != nil:
		return err
	}
	user := server.CurrentUser(ctx)
	filters, err := dashboards.FilterNames(ctx, tx, user, dashboardID)
	if err != nil {
		return err
	}
	if err := in.check(filters); err != nil {
		return err
	}
	cards, err := dashboards.FindUnfiltered(ctx, tx, visitorOf(user.ID), dashboardID, in.Signed)
	if err != nil {
		return err
	}
	cards = slices.DeleteFunc(cards, func(c dashboards.Unfiltered) bool { return len(c.Filters) == 0 })
	if len(cards) > 0 {
		return errUnfiltered(cards, filters)
	}
	before, err := readDashboardEmbed(ctx, tx, dashboardID)
	if err != nil {
		return err
	}
	names, err := namesInToken(in.Signed, filters, before)
	if err != nil {
		return err
	}
	return writeEmbed(ctx, tx, *audit.Dashboard(dashboardID, name), in, names)
}

// lockDashboard returns its name, and whether it is private. The user has to see it.
func lockDashboard(ctx context.Context, tx pgx.Tx, id string) (name string, isPrivate bool, err error) {
	err = tx.QueryRow(ctx, "SELECT name, folder_id IS NULL FROM plotgres.dashboards WHERE id = $1 FOR NO KEY UPDATE", id).Scan(&name, &isPrivate)
	if isNoRows(err) {
		return "", false, access.ErrNotFound
	}
	if err == nil {
		err = library.RequireDashboard(ctx, tx, server.CurrentUser(ctx), id)
	}
	return name, isPrivate, err
}

// check also puts the identifiers in their canonical form.
func (in *embedInput) check(filters []dashboards.FilterName) error {
	seen := map[string]bool{}
	for _, ids := range [][]string{in.Signed, in.Open} {
		for i, given := range ids {
			id, err := access.ParseID(given)
			if err != nil || seen[id] || !slices.ContainsFunc(filters, func(f dashboards.FilterName) bool { return f.ID == id }) {
				return errEmbedFilter
			}
			seen[id], ids[i] = true, id
		}
	}
	return nil
}

// namesInToken returns what the token calls each signed filter. One that was signed before keeps its name, because the other
// site uses it.
func namesInToken(signed []string, filters []dashboards.FilterName, before *embed) ([]string, error) {
	names := make([]string, len(signed))
	if before != nil {
		for _, f := range before.Filters {
			if f.Signed && f.FilterID != nil {
				if i := slices.Index(signed, *f.FilterID); i >= 0 {
					names[i] = f.Name
				}
			}
		}
	}
	for i, id := range signed {
		if names[i] != "" {
			continue
		}
		at := slices.IndexFunc(filters, func(f dashboards.FilterName) bool { return f.ID == id })
		if slices.Contains(names, filters[at].Name) {
			return nil, server.Invalid("filter_name_taken", fmt.Sprintf(
				"The other site already uses the name %s for another signed filter, which had it before. Give this filter another name first.", filters[at].Name))
		}
		names[i] = filters[at].Name
	}
	return names, nil
}

func writeEmbed(ctx context.Context, tx pgx.Tx, dashboard audit.Target, in embedInput, names []string) error {
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO plotgres.embeds (dashboard_id, created_by) VALUES ($1, $2)
		ON CONFLICT (dashboard_id) DO UPDATE SET created_by = excluded.created_by, updated_at = now() RETURNING id::text`,
		dashboard.ID, server.CurrentUser(ctx).ID).Scan(&id)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.embed_filters WHERE embed_id = $1", id); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO plotgres.embed_filters (embed_id, is_signed, name, filter_id)
		SELECT $1::uuid, true, name, filter_id FROM unnest($2::text[], $3::uuid[]) AS s (name, filter_id)
		UNION ALL SELECT $1::uuid, false, NULL, filter_id FROM unnest($4::uuid[]) AS o (filter_id)`, id, names, in.Signed, in.Open)
	if err != nil {
		return err
	}
	if in.Events != nil {
		if err := events.Embeds.Choose(ctx, tx, id, dashboard.ID, *in.Events); err != nil {
			return err
		}
	}
	signed := strings.Join(names, ", ")
	changes := []audit.Change{{Field: "embed", New: &id}, {Field: "signed_filters", New: &signed}}
	if in.Events != nil {
		count := strconv.Itoa(len(*in.Events))
		changes = append(changes, audit.Change{Field: "share_events", New: &count})
	}
	return audit.Record(ctx, tx, audit.Event{Action: audit.EmbedSaved, Actor: audit.CurrentUser(ctx), Target: &dashboard, Changes: changes})
}

// deleteEmbed stops an embed. What runs for its visitors ends within a second.
func (s *Service) deleteEmbed(w http.ResponseWriter, r *http.Request) {
	var embedID string
	id, err := access.PathID(r, "id")
	if err == nil {
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			name, _, err := lockDashboard(ctx, tx, id)
			if err != nil {
				return err
			}
			found, err := readDashboardEmbed(ctx, tx, id)
			switch {
			case err != nil:
				return err
			case found == nil:
				return access.ErrNotFound
			case !found.mayRemove(server.CurrentUser(ctx)):
				return errEmbedOfOthers
			}
			embedID = found.ID
			if _, err := tx.Exec(ctx, "DELETE FROM plotgres.embeds WHERE id = $1", embedID); err != nil {
				return err
			}
			return audit.Record(ctx, tx, audit.Event{Action: audit.EmbedRemoved, Actor: audit.CurrentUser(ctx), Target: audit.Dashboard(id, name),
				Changes: []audit.Change{{Field: "embed", New: &embedID}}})
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("remove an embed: %w", err))
		return
	}
	s.infoEmbed(r, "embed removed", embedID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) infoEmbed(r *http.Request, event, id string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("embed_id", id))...)
}
