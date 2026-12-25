package library

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Whoever shares a dashboard with people outside chooses which events they see, after reading them. The package events
// has that. The choice ends when a dashboard, a folder or an event moves so that the event is not drawn there any more:
// if it came back later, it could say something that nobody read.

// CoveredBy is SQL for whether something with this folder is drawn on what is in another folder: in the same one, or in
// one above it. Both arguments are expressions with a uuid. It is never true for what is personal.
func CoveredBy(folder, on string) string {
	return "(" + folder + ` IN (
		WITH RECURSIVE up (id, parent_id) AS (
			SELECT f.id, f.parent_id FROM plotgres.folders f WHERE f.id = ` + on + `
			UNION ALL SELECT f.id, f.parent_id FROM up JOIN plotgres.folders f ON f.id = up.parent_id)
		SELECT id FROM up))`
}

// KeepFolders makes everyone wait who changes folders or moves an event, until the transaction ends. Whoever moves a
// dashboard or chooses events calls it before locking anything else but the person. Several can do so at once.
func KeepFolders(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.folders WHERE id = $1 FOR SHARE", Top); err != nil {
		return fmt.Errorf("keep the folders: %w", err)
	}
	return nil
}

// EndChoices takes the events from public links and embeds that these dashboards do not draw any more, or of all if it is
// nil. It is for after a move, by whoever called KeepFolders or LockFolders before.
func EndChoices(ctx context.Context, tx pgx.Tx, dashboardIDs []string) error {
	for _, of := range [][3]string{{"plotgres.share_link_events", "link_id", "plotgres.share_links"}, {"plotgres.embed_events", "embed_id", "plotgres.embeds"}} {
		_, err := tx.Exec(ctx, `DELETE FROM `+of[0]+` c USING `+of[2]+` o, plotgres.dashboards d, plotgres.chart_events e
			WHERE o.id = c.`+of[1]+` AND d.id = o.dashboard_id AND e.id = c.event_id AND ($1::uuid[] IS NULL OR d.id = ANY ($1))
				AND (e.folder_id IS NOT NULL AND `+CoveredBy("e.folder_id", "d.folder_id")+`) IS NOT TRUE`, dashboardIDs)
		if err != nil {
			return fmt.Errorf("take events from visitors: %w", err)
		}
	}
	return nil
}

// VisitorEvent is an event that a public link or an embed shows. Its folder tells where a dashboard can go without losing it.
type VisitorEvent struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	FolderID string `json:"folder_id"`
}

// EventsOf returns the events that visitors see on the dashboards for which a condition with the alias d is true. It is
// for editors, who read before a move which ones end with it.
func EventsOf(ctx context.Context, tx pgx.Tx, condition string, args ...any) ([]VisitorEvent, error) {
	rows, _ := tx.Query(ctx, `
		SELECT e.id::text, e.name, e.folder_id::text FROM plotgres.chart_events e WHERE e.folder_id IS NOT NULL AND e.id IN (
			SELECT c.event_id FROM plotgres.share_link_events c JOIN plotgres.share_links l ON l.id = c.link_id JOIN plotgres.dashboards d ON d.id = l.dashboard_id
			WHERE (l.expires_at IS NULL OR l.expires_at > now()) AND `+condition+`
			UNION SELECT c.event_id FROM plotgres.embed_events c JOIN plotgres.embeds o ON o.id = c.embed_id JOIN plotgres.dashboards d ON d.id = o.dashboard_id
			WHERE `+condition+`)
		ORDER BY lower(e.name), e.id`, args...)
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[VisitorEvent])
	if err != nil {
		return nil, fmt.Errorf("find what visitors see: %w", err)
	}
	return found, nil
}

// usageOfFolder answers with the events that visitors see on the dashboards inside of a folder. Those of a folder of the
// team are no secret for an editor.
func (s *Service) usageOfFolder(w http.ResponseWriter, r *http.Request) {
	answer := struct {
		VisitorEvents []VisitorEvent `json:"visitor_events"`
	}{}
	id, err := access.PathID(r, "id")
	if err == nil {
		err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error {
			folders, _, err := readTree(r.Context(), tx)
			if err != nil {
				return err
			}
			if _, ok := folders[id]; !ok {
				return access.ErrNotFound
			}
			answer.VisitorEvents, err = EventsOf(r.Context(), tx, CoveredBy("$1::uuid", "d.folder_id"), id)
			return err
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}

// previewMove answers with the events that visitors see on dashboards which the user may move, so that they can read which
// ones end in another folder.
func (s *Service) previewMove(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []Reference `json:"items"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var answer struct {
		VisitorEvents []VisitorEvent `json:"visitor_events"`
	}
	err := s.changeItems(r, together{Items: in.Items}, nil, func(ctx context.Context, tx pgx.Tx, items []item) (err error) {
		answer.VisitorEvents, err = EventsOf(ctx, tx, "d.id = ANY ($1::uuid[])", idsOf(items)[Dashboard])
		return err
	})
	if err != nil {
		s.fail(w, r, fmt.Errorf("preview a move: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}
