package dashboards

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// seenByAnother is whether somebody else than $1 got the result of a question that is on a dashboard of the team, since
// there is that dashboard. The history has it already. What an administrator ran while they looked as somebody, a job, a
// program or a visitor is not a colleague who looked. A result that was stored before leaves no trace there.
const seenByAnother = `
	SELECT EXISTS (
		SELECT FROM plotgres.users u
		JOIN plotgres.executions e ON e.user_id = u.id -- So that whoever is alone does not read their whole history.
		JOIN plotgres.cards c ON c.question_id = e.question_id
		JOIN plotgres.dashboards d ON d.id = c.dashboard_id
		WHERE u.id <> $1 AND e.status = 'succeeded' AND e.started_at >= d.created_at
			AND e.looked_as_id IS NULL AND e.share_link_id IS NULL AND e.token_id IS NULL AND NOT e.scheduled AND NOT e.for_list
			AND `

// sharing is how far the first steps of a new installation are with showing a dashboard to a colleague.
type sharing struct {
	// Seen is whether somebody else saw the result of a question on a dashboard of the team. If so, the rest is left out.
	Seen bool `json:"seen"`
	// Others is whether somebody else has an active account.
	Others bool `json:"others"`
	// Dashboard is one to show, or null if none with a question is in a folder of the team.
	Dashboard *questions.Named `json:"dashboard"`
	// HasAccess is whether somebody else may see data on it.
	HasAccess bool `json:"has_access"`
}

// firstSteps is only for administrators, because the history of others is.
func (s *Service) firstSteps(w http.ResponseWriter, r *http.Request) {
	var answer sharing
	err := store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) (err error) {
		answer, err = findSharing(r.Context(), tx, server.CurrentUser(r.Context()).ID)
		return err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}

func findSharing(ctx context.Context, tx pgx.Tx, userID string) (found sharing, err error) {
	others := 0
	if err := tx.QueryRow(ctx, seenByAnother+access.Shared("d")+`),
		(SELECT count(*) FROM plotgres.users WHERE active AND id <> $1)`, userID).Scan(&found.Seen, &others); err != nil {
		return found, fmt.Errorf("find whether a colleague saw a dashboard: %w", err)
	}
	found.Others = others > 0
	if found.Seen {
		return found, nil
	}
	type source struct {
		dashboard    questions.Named
		connectionID string
	}
	rows, _ := tx.Query(ctx, `
		SELECT d.id::text, d.name, q.connection_id::text
		FROM plotgres.dashboards d
		JOIN plotgres.cards c ON c.dashboard_id = d.id
		JOIN plotgres.questions q ON q.id = c.question_id
		WHERE `+access.Shared("d")+`
		GROUP BY d.id, q.connection_id
		ORDER BY d.created_at, d.id, q.connection_id`)
	sources, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (s source, err error) {
		err = row.Scan(&s.dashboard.ID, &s.dashboard.Name, &s.connectionID)
		return s, err
	})
	if err != nil {
		return found, fmt.Errorf("find a dashboard to show: %w", err)
	}
	if len(sources) == 0 {
		return found, nil
	}
	found.Dashboard = &sources[0].dashboard
	ids := make([]string, len(sources))
	for i, s := range sources {
		ids[i] = s.connectionID
	}
	without, err := access.WithoutView(ctx, tx, ids)
	if err != nil {
		return found, err
	}
	for _, s := range sources {
		if len(without[s.connectionID]) < others {
			found.Dashboard, found.HasAccess = &s.dashboard, true
			break
		}
	}
	return found, nil
}
