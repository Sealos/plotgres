package library

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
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
