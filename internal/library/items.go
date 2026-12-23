package library

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// maxItems is how many can be changed with one request.
const maxItems = 500

// reference names an item.
type reference struct {
	Kind Kind   `json:"kind"`
	ID   string `json:"id"`
}

// selection is the identifiers of the items that somebody chose, by their kind.
type selection map[Kind][]string

func parseSelection(items []reference) (selection, error) {
	if len(items) == 0 || len(items) > maxItems {
		return nil, server.Invalid("invalid_items", fmt.Sprintf("Choose from 1 to %d items.", maxItems))
	}
	chosen, seen := selection{}, map[reference]bool{}
	for _, item := range items {
		if item.Kind != Question && item.Kind != Dashboard {
			return nil, server.Invalid("invalid_items", "The kind of an item must be question or dashboard.")
		}
		id, err := access.ParseID(item.ID)
		if err != nil {
			return nil, err
		}
		item.ID = id
		if !seen[item] {
			seen[item] = true
			chosen[item.Kind] = append(chosen[item.Kind], id)
		}
	}
	return chosen, nil
}

// lockForEditing makes other changes of these items wait, and checks that the user may change each of
// them: it answers like a change of a single one. Dashboards come first, as when one is saved.
func (s *Service) lockForEditing(ctx context.Context, tx pgx.Tx, chosen selection) error {
	for _, kind := range []Kind{Dashboard, Question} {
		if len(chosen[kind]) == 0 {
			continue
		}
		table, _ := kind.table()
		if _, err := tx.Exec(ctx, "SELECT FROM "+table+" WHERE id = ANY ($1) ORDER BY id FOR UPDATE", chosen[kind]); err != nil {
			return fmt.Errorf("lock items: %w", err)
		}
	}
	levels, err := access.All(ctx, tx, server.CurrentUser(ctx))
	if err != nil {
		return err
	}
	found := 0
	var questionKind, connectionID string
	rows, _ := tx.Query(ctx, "SELECT kind, connection_id::text FROM plotgres.questions WHERE id = ANY ($1)", chosen[Question])
	_, err = pgx.ForEachRow(rows, []any{&questionKind, &connectionID}, func() error {
		found++
		return levels.Of(connectionID).Check(s.editing(questionKind))
	})
	if err != nil {
		return err
	}
	var dashboards int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM plotgres.dashboards WHERE id = ANY ($1)", chosen[Dashboard]).Scan(&dashboards); err != nil {
		return fmt.Errorf("find dashboards: %w", err)
	}
	if found != len(chosen[Question]) || dashboards != len(chosen[Dashboard]) {
		return access.ErrNotFound
	}
	return nil
}

// move puts items into a folder, all of them or none.
func (s *Service) move(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items    []reference `json:"items"`
		FolderID string      `json:"folder_id"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	chosen, err := parseSelection(in.Items)
	if err == nil {
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			// First the folder, in the order of whoever deletes one.
			folderID, err := Place(ctx, tx, in.FolderID)
			if err != nil {
				return err
			}
			if err := s.lockForEditing(ctx, tx, chosen); err != nil {
				return err
			}
			for kind, ids := range chosen {
				table, _ := kind.table()
				if _, err := tx.Exec(ctx, "UPDATE "+table+" SET folder_id = $2 WHERE id = ANY ($1)", ids, folderID); err != nil {
					return fmt.Errorf("move items: %w", err)
				}
			}
			return nil
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("move items: %w", err))
		return
	}
	s.info(r.Context(), "items moved", slog.Int("count", len(chosen[Question])+len(chosen[Dashboard])))
	w.WriteHeader(http.StatusNoContent)
}
