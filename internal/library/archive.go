package library

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// archiveItems moves items to the archive. They keep their folder, their cards and everything else for when they
// come back. Until then, everyone gets the answers of something that does not exist.
func (s *Service) archiveItems(ctx context.Context, tx pgx.Tx, items []item) error {
	for _, i := range items {
		action, tell := audit.DashboardArchived, s.content.DashboardArchived
		if i.Kind == Question {
			action, tell = audit.QuestionArchived, s.content.QuestionArchived
		}
		if err := tell(ctx, tx, i.ID); err != nil {
			return err
		}
		if err := record(ctx, tx, action, i); err != nil {
			return err
		}
	}
	return setArchived(ctx, tx, items, true)
}

func setArchived(ctx context.Context, tx pgx.Tx, items []item, archived bool) error {
	for kind, ids := range idsOf(items) {
		table, _ := kind.table()
		_, err := tx.Exec(ctx, "UPDATE "+table+" SET archived_at = CASE WHEN $3 THEN now() END, archived_by = CASE WHEN $3 THEN $2::uuid END WHERE id = ANY ($1)",
			ids, server.CurrentUser(ctx).ID, archived)
		if err != nil {
			return fmt.Errorf("archive or restore items: %w", err)
		}
	}
	return nil
}

func (s *Service) archive(w http.ResponseWriter, r *http.Request) {
	var in together
	if server.ReadJSON(w, r, &in) {
		s.answer(w, r, "items archived", s.changeItems(r, in, nil, s.archiveItems))
	}
}

// archiveOne is how a question or a dashboard is deleted by its own address.
func (s *Service) archiveOne(kind Kind) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		in := together{Items: []Reference{{kind, r.PathValue("id")}}}
		s.answer(w, r, string(kind)+" archived", s.changeItems(r, in, nil, s.archiveItems))
	})
}

func (s *Service) restore(w http.ResponseWriter, r *http.Request) {
	var in struct {
		together
		// PrivateQuestions is what to do with private questions on dashboards that others see by now: share or
		// remove. Without it, they are refused.
		PrivateQuestions string `json:"private_questions"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	in.archived = true
	s.answer(w, r, "items restored", s.changeItems(r, in.together, func(ctx context.Context, tx pgx.Tx) error {
		switch in.PrivateQuestions {
		case "", "share":
			return nil
		case "remove":
			return lockDashboardsOf(ctx, tx, in.Items)
		}
		return server.Invalid("invalid_private_questions", "Private questions can only be shared or removed.")
	}, func(ctx context.Context, tx pgx.Tx, items []item) error {
		for _, i := range items {
			action, tell := audit.DashboardRestored, s.content.DashboardRestored
			if i.Kind == Question {
				action, tell = audit.QuestionRestored, s.content.QuestionRestored
			}
			if err := tell(ctx, tx, i.ID); err != nil {
				return err
			}
			if err := record(ctx, tx, action, i); err != nil {
				return err
			}
		}
		if err := setArchived(ctx, tx, items, false); err != nil {
			return err
		}
		if err := s.settlePrivate(ctx, tx, items, in.PrivateQuestions); err != nil {
			return err
		}
		if err := checkPrivacy(ctx, tx, server.CurrentUser(ctx), idsOf(items)); err != nil {
			return err
		}
		return CheckReaders(ctx, tx, server.CurrentUser(ctx), idsOf(items)[Question]...)
	}))
}

// lockDashboardsOf locks the dashboards that show questions, before these, in the order of whoever saves one.
func lockDashboardsOf(ctx context.Context, tx pgx.Tx, items []Reference) error {
	questions := []string{}
	for _, i := range items {
		if i.Kind == Question {
			questions = append(questions, i.ID)
		}
	}
	_, err := tx.Exec(ctx, `
		SELECT FROM plotgres.dashboards WHERE id IN (SELECT dashboard_id FROM plotgres.cards WHERE question_id = ANY ($1)) ORDER BY id FOR UPDATE`, questions)
	if err != nil {
		return fmt.Errorf("lock the dashboards of questions: %w", err)
	}
	return nil
}

// settlePrivate does what the person chose with private questions that come back to a dashboard which was shared
// meanwhile: share puts each into the folder of its dashboard, the first one by name if there are several, and
// remove takes it off all of them.
func (s *Service) settlePrivate(ctx context.Context, tx pgx.Tx, items []item, choice string) error {
	var (
		question, dashboard, name, folder string
		first, dashboards                 = "", []string{}
		folders                           = map[string]string{} // by question
	)
	rows, _ := tx.Query(ctx, `
		SELECT q.id::text, d.id::text, d.name, d.folder_id::text
		FROM plotgres.cards c JOIN plotgres.questions q ON q.id = c.question_id JOIN plotgres.dashboards d ON d.id = c.dashboard_id
		WHERE q.id = ANY ($1) AND q.folder_id IS NULL AND d.folder_id IS NOT NULL
		ORDER BY lower(q.name), q.id, d.archived_at IS NOT NULL, lower(d.name), d.id`, idsOf(items)[Question])
	_, err := pgx.ForEachRow(rows, []any{&question, &dashboard, &name, &folder}, func() error {
		if first == "" {
			first = name
		}
		if _, known := folders[question]; !known {
			folders[question] = folder
		}
		dashboards = append(dashboards, dashboard)
		return nil
	})
	if err != nil {
		return fmt.Errorf("look for private questions on shared dashboards: %w", err)
	}
	if len(folders) == 0 {
		return nil
	}
	private := []item{}
	for _, i := range items {
		if _, found := folders[i.ID]; found {
			private = append(private, i)
		}
	}
	switch choice {
	case "share":
		for _, i := range private {
			if _, err := tx.Exec(ctx, "UPDATE plotgres.questions SET folder_id = $2 WHERE id = $1", i.ID, folders[i.ID]); err != nil {
				return fmt.Errorf("share a restored question: %w", err)
			}
			if _, err := tx.Exec(ctx, "UPDATE plotgres.imported_items SET was_private = false WHERE question_id = $1", i.ID); err != nil {
				return fmt.Errorf("remember that an imported question was shared: %w", err)
			}
			if err := record(ctx, tx, audit.LibraryShared, i); err != nil {
				return err
			}
		}
		return nil
	case "remove":
		slices.Sort(dashboards)
		dashboards = slices.Compact(dashboards)
		for _, id := range dashboards {
			if err := s.content.DashboardChanging(ctx, tx, id); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, "DELETE FROM plotgres.cards WHERE question_id = ANY ($1) AND dashboard_id = ANY ($2)", idsOf(private)[Question], dashboards)
		if err == nil {
			_, err = tx.Exec(ctx, "UPDATE plotgres.dashboards SET version = version + 1, updated_at = now(), updated_by = $2, updated_with_token = false, restored_from = NULL WHERE id = ANY ($1)", dashboards, server.CurrentUser(ctx).ID)
		}
		if err != nil {
			return fmt.Errorf("take restored questions off dashboards: %w", err)
		}
		return nil
	}
	message := fmt.Sprintf("%s is private, and the dashboard %s that has it was shared in the meantime.", private[0].name, first)
	if len(private) > 1 {
		message = fmt.Sprintf("%d of these questions are private, and dashboards that have them were shared in the meantime. The first is %s on %s.", len(private), private[0].name, first)
	}
	return &server.APIError{Status: http.StatusConflict, Code: "restored_question_private",
		Message: message + " Share what is private too, or keep it private and take it off the dashboard."}
}

// deleteForGood deletes what is in the archive. A card of a question stays, and says that it is gone.
func (s *Service) deleteForGood(w http.ResponseWriter, r *http.Request) {
	var in together
	if !server.ReadJSON(w, r, &in) {
		return
	}
	in.archived = true
	s.answer(w, r, "items deleted", s.changeItems(r, in, nil, func(ctx context.Context, tx pgx.Tx, items []item) error {
		for _, i := range items {
			if !i.belongsTo(server.CurrentUser(ctx)) {
				return errNotOwner(i)
			}
			action, tell := audit.DashboardDeleted, s.content.DashboardDeleted
			if i.Kind == Question {
				action, tell = audit.QuestionDeleted, s.content.QuestionDeleted
			}
			if err := tell(ctx, tx, i.ID); err != nil {
				return err
			}
			if err := record(ctx, tx, action, i); err != nil {
				return err
			}
		}
		for kind, ids := range idsOf(items) {
			table, _ := kind.table()
			if kind == Question {
				// The history then knows nothing of the question any more, but what it asked stays private.
				if _, err := tx.Exec(ctx, `
					UPDATE plotgres.executions e SET private_to = `+OwnerOf("q")+`
					FROM plotgres.questions q WHERE q.id = e.question_id AND q.id = ANY ($1) AND q.folder_id IS NULL`, ids); err != nil {
					return fmt.Errorf("hide the queries of private questions: %w", err)
				}
			}
			if _, err := tx.Exec(ctx, "DELETE FROM "+table+" WHERE id = ANY ($1)", ids); err != nil {
				return fmt.Errorf("delete items: %w", err)
			}
		}
		return nil
	}))
}

// listArchive has what the user may restore, the latest first.
func (s *Service) listArchive(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	items, err := summaries(ctx, s.db, "i.archived_at IS NOT NULL")
	var levels access.Levels
	if err == nil {
		levels, err = access.All(ctx, s.db, user)
	}
	allowed := []summary{}
	for _, i := range items {
		if MaySee(user, i.folder, i.Owner.ID) && (i.Connection == nil || levels.Of(i.Connection.ID).Allows(s.editing(i.questionKind))) {
			allowed = append(allowed, i)
		}
	}
	s.writeItems(w, r, allowed, err)
}

// FavouriteOf is SQL for whether a user marked an item. The arguments are SQL too.
func FavouriteOf(kind Kind, id, user string) string {
	return "EXISTS (SELECT FROM plotgres." + string(kind) + "_favourites f WHERE f." + string(kind) + "_id = " + id + " AND f.user_id = " + user + ")"
}

// favourite marks something for the user alone, or ends that.
func (s *Service) favourite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reference
		Favourite bool `json:"favourite"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	chosen, err := parseSelection([]Reference{in.Reference})
	if err == nil {
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			user, id := server.CurrentUser(ctx), chosen[in.Kind][0]
			if err := require(ctx, tx, user, in.Kind, id); err != nil {
				return err
			}
			if in.Kind == Question {
				var connectionID string
				if err := tx.QueryRow(ctx, "SELECT connection_id::text FROM plotgres.questions WHERE id = $1", id).Scan(&connectionID); err != nil {
					return fmt.Errorf("find the connection of a question: %w", err)
				}
				if err := access.Require(ctx, tx, user, connectionID, access.View); err != nil {
					return err
				}
			}
			table, column := "plotgres."+string(in.Kind)+"_favourites", string(in.Kind)+"_id"
			sql := "DELETE FROM " + table + " WHERE user_id = $1 AND " + column + " = $2"
			if in.Favourite {
				sql = "INSERT INTO " + table + " (user_id, " + column + ") VALUES ($1, $2) ON CONFLICT DO NOTHING"
			}
			if _, err := tx.Exec(ctx, sql, user.ID, id); err != nil {
				return fmt.Errorf("change a favourite: %w", err)
			}
			return nil
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("change a favourite: %w", err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
