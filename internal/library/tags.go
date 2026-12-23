package library

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

// maxTags keeps the lists short, which have the tags of everything.
const maxTags = 20

// CleanTags returns the tags of an item as they are stored: in lower case, sorted and each one once.
func CleanTags(tags []string) ([]string, error) {
	clean := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag, err := cleanTag(tag)
		if err != nil {
			return nil, err
		}
		clean = append(clean, tag)
	}
	slices.Sort(clean)
	clean = slices.Compact(clean)
	if len(clean) > maxTags {
		return nil, server.Invalid("invalid_tags", fmt.Sprintf("There can be at most %d tags.", maxTags))
	}
	return clean, nil
}

func cleanTag(tag string) (string, error) {
	tag = strings.ToLower(strings.TrimSpace(tag))
	if server.CheckLine("tags", tag, 1, 50) != nil {
		return "", server.Invalid("invalid_tags", "A tag must be one line of 1 to 50 characters.")
	}
	return tag, nil
}

// TagsOf is SQL for the tags of an item, whose identifier is the given SQL.
func TagsOf(kind Kind, id string) string {
	return "ARRAY(SELECT t.name FROM plotgres." + string(kind) + "_tags t WHERE t." + string(kind) + "_id = " + id + ` ORDER BY t.name COLLATE "C")`
}

// WriteTags replaces the tags of an item. They must be clean. known are those from which the person began, or nil if
// the client does not say. A known one that is gone since got another name or was removed, so it does not come back,
// and one that the item got since stays. For a new item, what nothing has that the
// person may see is gone, so that nobody learns which tags hidden items have.
func WriteTags(ctx context.Context, tx pgx.Tx, kind Kind, id string, isNew bool, tags, known []string) error {
	_, reference := kind.table()
	table := "plotgres." + string(kind) + "_tags"
	if known != nil {
		now, args := "SELECT name FROM "+table+" WHERE "+reference+" = $1", []any{id}
		if isNew {
			user := server.CurrentUser(ctx)
			levels, err := access.All(ctx, tx, user)
			if err != nil {
				return err
			}
			now = `
				SELECT t.name FROM plotgres.question_tags t JOIN plotgres.questions i ON i.id = t.question_id
				WHERE i.connection_id = ANY ($3) AND (i.folder_id IS NOT NULL OR i.owner_id = $1 OR $2)
				UNION
				SELECT t.name FROM plotgres.dashboard_tags t JOIN plotgres.dashboards i ON i.id = t.dashboard_id
				WHERE i.folder_id IS NOT NULL OR i.owner_id = $1 OR $2`
			args = []any{user.ID, user.Role == server.RoleAdministrator, levels.Allowing(access.View)}
		}
		rows, _ := tx.Query(ctx, now, args...)
		present, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return fmt.Errorf("find the present tags: %w", err)
		}
		merged := []string{}
		for _, tag := range tags {
			if slices.Contains(present, tag) || !slices.Contains(known, tag) {
				merged = append(merged, tag)
			}
		}
		for _, tag := range present {
			if !isNew && !slices.Contains(known, tag) {
				merged = append(merged, tag)
			}
		}
		if tags, err = CleanTags(merged); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, "DELETE FROM "+table+" WHERE "+reference+" = $1", id); err != nil {
		return fmt.Errorf("remove tags: %w", err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO "+table+" ("+reference+", name) SELECT $1, unnest($2::text[])", id, tags); err != nil {
		return fmt.Errorf("add tags: %w", err)
	}
	return nil
}

// renameTag gives a tag another name wherever it is. If something has that name already, the two
// become one, which the administrator has to want.
func (s *Service) renameTag(w http.ResponseWriter, r *http.Request) {
	var in struct {
		From  string `json:"from"`
		To    string `json:"to"`
		Merge bool   `json:"merge"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	from, err := cleanTag(in.From)
	to, invalid := cleanTag(in.To)
	if err == nil {
		err = invalid
	}
	if err == nil && from != to {
		err = store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
			ctx, err := s.recheck(tx, r)
			if err != nil {
				return err
			}
			return renameTag(ctx, tx, from, to, in.Merge)
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("rename a tag: %w", err))
		return
	}
	s.info(r.Context(), "tag renamed", slog.Bool("merged", in.Merge))
	w.WriteHeader(http.StatusNoContent)
}

func renameTag(ctx context.Context, tx pgx.Tx, from, to string, merge bool) error {
	exists := func(name string) (found bool, err error) {
		err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM plotgres.question_tags WHERE name = $1) OR EXISTS (SELECT FROM plotgres.dashboard_tags WHERE name = $1)", name).Scan(&found)
		return found, err
	}
	if known, err := exists(from); err != nil {
		return fmt.Errorf("find a tag: %w", err)
	} else if !known {
		return access.ErrNotFound
	}
	if taken, err := exists(to); err != nil {
		return fmt.Errorf("find a tag: %w", err)
	} else if taken && !merge {
		return &server.APIError{Status: http.StatusConflict, Code: "tag_exists", Message: "There already is a tag with this name. Merge the two if they mean the same."}
	}
	for _, kind := range []Kind{Question, Dashboard} {
		_, reference := kind.table()
		_, err := tx.Exec(ctx, `
			WITH old AS (DELETE FROM plotgres.`+string(kind)+`_tags WHERE name = $1 RETURNING `+reference+`)
			INSERT INTO plotgres.`+string(kind)+`_tags (`+reference+`, name) SELECT `+reference+`, $2 FROM old ON CONFLICT DO NOTHING`, from, to)
		if err != nil {
			return fmt.Errorf("rename a tag: %w", err)
		}
	}
	return audit.Record(ctx, tx, audit.Event{
		Action: audit.TagRenamed, Actor: audit.CurrentUser(ctx), Changes: []audit.Change{audit.Changed("tag", from, to)},
	})
}
