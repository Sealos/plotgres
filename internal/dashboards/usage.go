package dashboards

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/parameters"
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

// listUse is a filter whose list comes from a question.
type listUse struct {
	Dashboard questions.Named `json:"dashboard"`
	// Name is what people know the filter by.
	Name string `json:"name"`
}

// findListUses returns the filters that have one of these questions as their list, of those whose source the user may know.
func findListUses(ctx context.Context, tx pgx.Tx, user server.User, questionIDs []string) ([]listUse, error) {
	uses := []listUse{}
	found, err := selectSummaries(ctx, tx, library.Listed("d", "$1")+`
		AND EXISTS (SELECT FROM plotgres.choice_lists l JOIN plotgres.dashboard_filters f ON f.id = l.filter_id
			WHERE f.dashboard_id = d.id AND l.list_question_id = ANY ($2::uuid[]))`, user.ID, questionIDs)
	if err != nil {
		return nil, err
	}
	for _, d := range found {
		dashboard, err := open(ctx, tx, user, d.ID)
		if err != nil {
			return nil, err
		}
		for _, f := range dashboard.Filters {
			if f.Choices != nil && f.Choices.From == parameters.FromQuestion && slices.Contains(questionIDs, f.Choices.QuestionID) {
				uses = append(uses, listUse{questions.Named{ID: d.ID, Name: d.Name}, f.title()})
			}
		}
	}
	return uses, nil
}

// findClickUses returns the other dashboards with a card whose click opens a question or a dashboard, of those where the user
// may know that. column has the target, and leadsTo is whether a click as the user sees it does.
func findClickUses(ctx context.Context, tx pgx.Tx, user server.User, column, id string, leadsTo func(click) bool) ([]questions.Named, error) {
	uses := []questions.Named{}
	found, err := selectSummaries(ctx, tx, library.Listed("d", "$1")+`
		AND d.id <> $2 AND EXISTS (SELECT FROM plotgres.cards c WHERE c.dashboard_id = d.id AND c.`+column+` = $2)`, user.ID, id)
	if err != nil {
		return nil, err
	}
	for _, d := range found {
		dashboard, err := open(ctx, tx, user, d.ID)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(dashboard.Cards, func(c cardBody) bool { return c.Click != nil && leadsTo(*c.Click) }) {
			uses = append(uses, questions.Named{ID: d.ID, Name: d.Name})
		}
	}
	return uses, nil
}

// usageOfQuestion answers with the dashboards that show a question, of those that the user may know about, with
// the filters that have it, or a question that reads it, as their list, with its alerts and with these questions.
func (s *Service) usageOfQuestion(w http.ResponseWriter, r *http.Request) {
	answer := struct {
		Dashboards []questions.Named `json:"dashboards"`
		Filters    []listUse         `json:"filters"`
		// Clicks are the dashboards where a click opens it.
		Clicks []questions.Named `json:"clicks"`
		Alerts []questions.Named `json:"alerts"`
		// Questions are those that read it, also through others.
		Questions []questions.Named `json:"questions"`
		// GivesEvents is whether charts show its rows as events, as far as the user knows.
		GivesEvents bool `json:"gives_events"`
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
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM plotgres.event_questions e WHERE e.question_id = $1 AND "+library.MaySeeSQL("e", "$2", "false")+")", id, user.ID).Scan(&answer.GivesEvents); err != nil {
			return fmt.Errorf("find whether a question gives events: %w", err)
		}
		readers, err := library.ReadersOf(ctx, tx, id)
		if err != nil {
			return err
		}
		if answer.Filters, err = findListUses(ctx, tx, user, append(slices.Clone(readers), id)); err != nil {
			return err
		}
		if answer.Clicks, err = findClickUses(ctx, tx, user, "click_question_id", id, func(c click) bool { return textOf(c.QuestionID) == id }); err != nil {
			return err
		}
		if answer.Alerts, err = findScheduled(ctx, tx, user, "plotgres.alerts", "question_id", id); err != nil {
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
			// As in the lists: administrators are not told either what is private to others.
			if q.MaySee(user, level) && (q.FolderID != library.Personal || q.Owner.ID == user.ID) {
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
		Reports []questions.Named `json:"reports"`
		// Clicks are the other dashboards where a click opens it.
		Clicks      []questions.Named `json:"clicks"`
		PublicLinks int               `json:"public_links"`
		// Embedded is whether other sites show it with signed tokens.
		Embedded bool `json:"embedded"`
		// VisitorEvents are the events that visitors of both see.
		VisitorEvents []library.VisitorEvent `json:"visitor_events"`
	}
	s.usage(w, r, &answer, func(ctx context.Context, tx pgx.Tx, user server.User, id string) error {
		if err := library.RequireDashboard(ctx, tx, user, id); err != nil {
			return err
		}
		var err error
		if answer.Clicks, err = findClickUses(ctx, tx, user, "click_dashboard_id", id, func(c click) bool { return textOf(c.DashboardID) == id }); err != nil {
			return err
		}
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
		answer.VisitorEvents, err = library.EventsOf(ctx, tx, "d.id = $1", id)
		return err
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
