package dashboards

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/questions"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// Everything here says what stops when a question or a dashboard is made private or deleted. The packages of
// alerts and reports are built on this one, so their tables are read here.

// findScheduled returns the alerts or reports about something: those of the user, and all for an administrator.
// That others have some is not told, as in their own lists.
func findScheduled(ctx context.Context, tx pgx.Tx, user server.User, table, column, id string) ([]questions.Named, error) {
	found := []questions.Named{}
	rows, _ := tx.Query(ctx, `
		SELECT i.schedule_id::text, i.name
		FROM `+table+` i JOIN plotgres.schedules s ON s.id = i.schedule_id
		WHERE i.`+column+` = $1 AND (s.owner_id = $2 OR $3) ORDER BY lower(i.name), i.schedule_id`, id, user.ID, user.Role == server.RoleAdministrator)
	var item questions.Named
	_, err := pgx.ForEachRow(rows, []any{&item.ID, &item.Name}, func() error {
		found = append(found, item)
		return nil
	})
	if err != nil {
		return found, fmt.Errorf("find where something is used: %w", err)
	}
	return found, nil
}

// usageOfQuestion answers with the dashboards that show a question, of those that the user may know about, and
// with its alerts.
func (s *Service) usageOfQuestion(w http.ResponseWriter, r *http.Request) {
	answer := struct {
		Dashboards []questions.Named `json:"dashboards"`
		Alerts     []questions.Named `json:"alerts"`
		// Questions are those that read it, also through others.
		Questions []questions.Named `json:"questions"`
	}{Dashboards: []questions.Named{}, Questions: []questions.Named{}}
	s.usage(w, r, &answer, func(ctx context.Context, tx pgx.Tx, user server.User, id string) error {
		if _, _, err := questions.Open(ctx, tx, user, id); err != nil {
			return err
		}
		found, err := selectSummaries(ctx, tx, library.Listed("d", "$1")+`
			AND EXISTS (SELECT FROM plotgres.cards c WHERE c.dashboard_id = d.id AND c.question_id = $2)`, user.ID, id)
		if err != nil {
			return err
		}
		for _, d := range found {
			answer.Dashboards = append(answer.Dashboards, questions.Named{ID: d.ID, Name: d.Name})
		}
		if answer.Alerts, err = findScheduled(ctx, tx, user, "plotgres.alerts", "question_id", id); err != nil {
			return err
		}
		readers, err := library.ReadersOf(ctx, tx, id)
		if err != nil {
			return err
		}
		reading, err := questions.Find(ctx, tx, readers...)
		if err != nil {
			return err
		}
		for _, reader := range readers {
			q, exists := reading[reader]
			level := access.None
			if exists {
				if level, err = access.On(ctx, tx, user, q.Connection.ID); err != nil {
					return err
				}
			}
			if q.MaySee(user, level) {
				answer.Questions = append(answer.Questions, questions.Named{ID: q.ID, Name: q.Name})
			}
		}
		return nil
	})
}

// usageOfDashboard answers with its reports, and for editors with how many public links work. That is
// also their number while public links are turned off for all, because they count again afterwards.
func (s *Service) usageOfDashboard(w http.ResponseWriter, r *http.Request) {
	var answer struct {
		Reports     []questions.Named `json:"reports"`
		PublicLinks int               `json:"public_links"`
		// Embedded is whether other sites show it with signed tokens.
		Embedded bool `json:"embedded"`
	}
	s.usage(w, r, &answer, func(ctx context.Context, tx pgx.Tx, user server.User, id string) error {
		if err := library.RequireDashboard(ctx, tx, user, id); err != nil {
			return err
		}
		var err error
		answer.Reports, err = findScheduled(ctx, tx, user, "plotgres.reports", "dashboard_id", id)
		if err != nil || user.Role == server.RoleViewer {
			return err
		}
		err = tx.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM plotgres.share_links l JOIN plotgres.users u ON u.id = l.created_by
					WHERE l.dashboard_id = $1 AND `+access.ValidLink("true")+`),
				EXISTS (SELECT FROM plotgres.embeds e JOIN plotgres.users u ON u.id = e.created_by WHERE e.dashboard_id = $1 AND `+access.ValidEmbed("true")+`)`,
			id).Scan(&answer.PublicLinks, &answer.Embedded)
		if err != nil {
			return fmt.Errorf("count the public links of a dashboard: %w", err)
		}
		return nil
	})
}

// usage sends an answer after find filled it in.
func (s *Service) usage(w http.ResponseWriter, r *http.Request, answer any, find func(ctx context.Context, tx pgx.Tx, user server.User, id string) error) {
	id, err := access.PathID(r, "id")
	if err == nil {
		err = store.InSnapshot(r.Context(), s.db, func(tx pgx.Tx) error { return find(r.Context(), tx, server.CurrentUser(r.Context()), id) })
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, answer)
}
