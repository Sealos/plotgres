package library

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	// maxLevels is how deep folders can be below the one at the top.
	maxLevels  = 4
	maxFolders = 1000
)

var (
	errNoFolder   = server.Invalid("unknown_folder", "This folder does not exist any more. Choose another one.")
	errTopFolder  = server.Invalid("top_folder", "The folder at the top cannot be renamed, moved or deleted.")
	errTooDeep    = server.Invalid("folder_too_deep", fmt.Sprintf("Folders can be at most %d levels deep.", maxLevels))
	errInItself   = server.Invalid("folder_in_itself", "A folder cannot be inside of itself.")
	errNameTaken  = &server.APIError{Status: http.StatusConflict, Code: "folder_name_taken", Message: "There already is a folder with this name in the same place."}
	errManyFolder = &server.APIError{Status: http.StatusConflict, Code: "too_many_folders", Message: fmt.Sprintf("There are already %d folders, which is the limit. Delete one first.", maxFolders)}
	errNotEmpty   = &server.APIError{Status: http.StatusConflict, Code: "folder_not_empty", Message: "This folder is not empty. Say what should happen to its contents."}
)

type folder struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	ParentID *string `json:"parent_id"` // nil only at the top
}

// tree has all folders by their identifiers.
type tree map[string]folder

func readTree(ctx context.Context, db access.DB) (tree, []folder, error) {
	rows, _ := db.Query(ctx, "SELECT id::text, name, parent_id::text FROM plotgres.folders ORDER BY parent_id IS NOT NULL, lower(name), id")
	folders, err := pgx.CollectRows(rows, pgx.RowToStructByPos[folder])
	if err != nil {
		return nil, nil, fmt.Errorf("list folders: %w", err)
	}
	t := make(tree, len(folders))
	for _, f := range folders {
		t[f.ID] = f
	}
	return t, folders, nil
}

// LockFolders is for a larger change that puts things into folders later, so that it locks in the order of all others: the
// folders come before what is in them.
func LockFolders(ctx context.Context, tx pgx.Tx) error {
	_, err := lockTree(ctx, tx)
	return err
}

// lockTree makes everyone else who changes folders wait, so that two changes cannot together
// make a circle or too many levels. Saving something into a folder goes on.
func lockTree(ctx context.Context, tx pgx.Tx) (tree, error) {
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.folders WHERE id = $1 FOR NO KEY UPDATE", Top); err != nil {
		return nil, fmt.Errorf("lock the folders: %w", err)
	}
	t, _, err := readTree(ctx, tx)
	return t, err
}

// level is 0 for the folder at the top.
func (t tree) level(id string) int {
	level := 0
	for parent := t[id].ParentID; parent != nil; parent = t[*parent].ParentID {
		level++
	}
	return level
}

// contains reports whether a folder is inside of another one, or is the same.
func (t tree) contains(outer, id string) bool {
	for at := &id; at != nil; at = t[*at].ParentID {
		if *at == outer {
			return true
		}
	}
	return false
}

// height is how many levels are inside of a folder.
func (t tree) height(id string) int {
	height := 0
	for other := range t {
		if t.contains(id, other) {
			height = max(height, t.level(other)-t.level(id))
		}
	}
	return height
}

func (s *Service) listFolders(w http.ResponseWriter, r *http.Request) {
	_, folders, err := readTree(r.Context(), s.db)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteUnlessKnown(w, r, struct {
		Folders []folder `json:"folders"`
	}{folders})
}

// folderInput has only what changes. A new folder needs a name, and is at the top without a parent.
type folderInput struct {
	Name     *string `json:"name"`
	ParentID *string `json:"parent_id"`
}

func (in *folderInput) validate() error {
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		in.Name = &name
		return server.CheckLine("name", name, 1, 100)
	}
	return nil
}

// change runs f with all folders in a transaction, while nobody else changes them.
func (s *Service) change(r *http.Request, f func(ctx context.Context, tx pgx.Tx, folders tree) error) error {
	err := store.InTx(r.Context(), s.db, func(tx pgx.Tx) error {
		ctx, err := s.recheck(tx, r)
		if err != nil {
			return err
		}
		folders, err := lockTree(ctx, tx)
		if err != nil {
			return err
		}
		return f(ctx, tx, folders)
	})
	if known := new(pgconn.PgError); errors.As(err, &known) && known.ConstraintName == "folders_parent_id_name_key" {
		return errNameTaken
	}
	return err
}

func (s *Service) createFolder(w http.ResponseWriter, r *http.Request) {
	var in folderInput
	if !server.ReadJSON(w, r, &in) {
		return
	}
	created, err := s.addFolder(r, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusCreated, created)
}

func (s *Service) addFolder(r *http.Request, in folderInput) (created folder, err error) {
	if in.Name == nil {
		in.Name = new(string)
	}
	err = in.validate()
	if err == nil {
		err = s.change(r, func(ctx context.Context, tx pgx.Tx, folders tree) error {
			created, err = folders.add(ctx, tx, in)
			return err
		})
	}
	if err != nil {
		return folder{}, fmt.Errorf("create a folder: %w", err)
	}
	s.info(r.Context(), "folder created", slog.String("folder_id", created.ID))
	return created, nil
}

// add makes a folder, whose name was checked. The caller has locked the folders.
func (t tree) add(ctx context.Context, tx pgx.Tx, in folderInput) (created folder, err error) {
	parent, err := t.find(in.ParentID)
	if err != nil {
		return created, err
	}
	if t.level(parent) >= maxLevels {
		return created, errTooDeep
	}
	if len(t) > maxFolders { // Without the one at the top.
		return created, errManyFolder
	}
	created = folder{Name: *in.Name, ParentID: &parent}
	err = tx.QueryRow(ctx, "INSERT INTO plotgres.folders (name, parent_id) VALUES ($1, $2) RETURNING id::text", *in.Name, parent).Scan(&created.ID)
	return created, err
}

// change renames or moves a folder, as add.
func (t tree) change(ctx context.Context, tx pgx.Tx, id string, in folderInput) (folder, error) {
	f, ok := t[id]
	if !ok {
		return f, access.ErrNotFound
	}
	if id == Top {
		return f, errTopFolder
	}
	if in.Name != nil {
		f.Name = *in.Name
	}
	if in.ParentID != nil {
		parent, err := t.find(in.ParentID)
		if err != nil {
			return f, err
		}
		if t.contains(id, parent) {
			return f, errInItself
		}
		if t.level(parent)+1+t.height(id) > maxLevels {
			return f, errTooDeep
		}
		f.ParentID = &parent
	}
	_, err := tx.Exec(ctx, "UPDATE plotgres.folders SET name = $2, parent_id = $3 WHERE id = $1", id, f.Name, f.ParentID)
	if err != nil || in.ParentID == nil {
		return f, err
	}
	return f, EndChoices(ctx, tx, nil)
}

// find returns the identifier of a folder that somebody chose, or that of the top for nil.
func (t tree) find(chosen *string) (string, error) {
	if chosen == nil {
		return Top, nil
	}
	id, err := access.ParseID(*chosen)
	if _, ok := t[id]; err != nil || !ok {
		return "", errNoFolder
	}
	return id, nil
}

// changeFolder renames a folder, moves it with everything in it, or both.
func (s *Service) changeFolder(w http.ResponseWriter, r *http.Request) {
	var in folderInput
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var changed folder
	id, err := access.PathID(r, "id")
	if err == nil {
		err = in.validate()
	}
	if err == nil {
		err = s.change(r, func(ctx context.Context, tx pgx.Tx, folders tree) error {
			changed, err = folders.change(ctx, tx, id, in)
			return err
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("change a folder: %w", err))
		return
	}
	s.info(r.Context(), "folder changed", slog.String("folder_id", id))
	server.WriteJSON(w, http.StatusOK, changed)
}

// deleteFolder deletes a folder. If something is in it, contents=move moves that to the folder above, and
// contents=archive archives all questions and dashboards in it and in the folders inside, which are deleted too.
// What the person may not change moves to the folder above also then. The folder can have questions that the person may not see, so the answer does not say what is in it.
func (s *Service) deleteFolder(w http.ResponseWriter, r *http.Request) {
	id, err := access.PathID(r, "id")
	contents := r.URL.Query().Get("contents")
	if err == nil && contents != "" && contents != "move" && contents != "archive" {
		err = server.Invalid("invalid_contents", "The contents of a folder can only be moved or archived.")
	}
	if err == nil {
		err = s.change(r, func(ctx context.Context, tx pgx.Tx, folders tree) error {
			f, ok := folders[id]
			if !ok {
				return access.ErrNotFound
			}
			if id == Top {
				return errTopFolder
			}
			// Whoever saves something into it now waits, and then finds that it is gone.
			if _, err := tx.Exec(ctx, "SELECT FROM plotgres.folders WHERE id = $1 FOR UPDATE", id); err != nil {
				return fmt.Errorf("lock a folder: %w", err)
			}
			if contents == "" {
				var filled bool
				err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM plotgres.folders WHERE parent_id = $1)
					OR EXISTS (SELECT FROM plotgres.questions WHERE folder_id = $1) OR EXISTS (SELECT FROM plotgres.dashboards WHERE folder_id = $1)
					OR EXISTS (SELECT FROM plotgres.chart_events WHERE folder_id = $1) OR EXISTS (SELECT FROM plotgres.event_questions WHERE folder_id = $1)`, id).Scan(&filled)
				if err != nil {
					return fmt.Errorf("look into a folder: %w", err)
				}
				if filled {
					return errNotEmpty
				}
			}
			if contents == "archive" {
				if err := s.archiveContents(ctx, tx, folders, id); err != nil {
					return err
				}
			}
			for _, sql := range []string{
				"UPDATE plotgres.dashboards SET folder_id = $2 WHERE folder_id = $1",
				"UPDATE plotgres.questions SET folder_id = $2 WHERE folder_id = $1",
				// Events have no archive, so they always move.
				"UPDATE plotgres.chart_events SET folder_id = $2 WHERE folder_id = $1",
				"UPDATE plotgres.event_questions SET folder_id = $2 WHERE folder_id = $1",
				// A folder inside can have the same name as the one that is deleted.
				"UPDATE plotgres.folders SET name = id::text WHERE id = $1 AND $2::uuid IS NOT NULL",
				"UPDATE plotgres.folders SET parent_id = $2 WHERE parent_id = $1",
			} {
				if _, err := tx.Exec(ctx, sql, id, f.ParentID); err != nil {
					return fmt.Errorf("move the contents of a folder: %w", err)
				}
			}
			if _, err := tx.Exec(ctx, "DELETE FROM plotgres.folders WHERE id = $1", id); err != nil {
				return fmt.Errorf("delete a folder: %w", err)
			}
			if err := EndChoices(ctx, tx, nil); err != nil {
				return err
			}
			return audit.Record(ctx, tx, audit.Event{Action: audit.FolderDeleted, Actor: audit.CurrentUser(ctx), Target: audit.Folder(id, f.Name)})
		})
	}
	if errors.Is(err, errNameTaken) {
		err = &server.APIError{Status: http.StatusConflict, Code: "folder_name_taken",
			Message: "The folder above already has a folder with the same name as one in this folder. Rename one of them first."}
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("delete a folder: %w", err))
		return
	}
	s.info(r.Context(), "folder deleted", slog.String("folder_id", id))
	w.WriteHeader(http.StatusNoContent)
}

// archiveContents archives what is in a folder and in those inside, as far as the user may, and deletes
// the folders inside. Everything is in the folder itself afterwards.
func (s *Service) archiveContents(ctx context.Context, tx pgx.Tx, folders tree, id string) error {
	inside := []string{}
	for other := range folders {
		if other != id && folders.contains(id, other) {
			inside = append(inside, other)
		}
	}
	// As with the folder itself: nobody saves into them from now on.
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.folders WHERE id = ANY ($1) ORDER BY id FOR UPDATE", inside); err != nil {
		return fmt.Errorf("lock folders: %w", err)
	}
	slices.SortFunc(inside, func(a, b string) int { return folders.level(b) - folders.level(a) })
	levels, err := access.All(ctx, tx, server.CurrentUser(ctx))
	if err != nil {
		return err
	}
	chosen := selection{}
	var found Reference
	var questionKind, connectionID string
	rows, _ := tx.Query(ctx, `
		SELECT 'dashboard', id::text, '', '' FROM plotgres.dashboards WHERE folder_id = ANY ($1) AND archived_at IS NULL
		UNION ALL
		SELECT 'question', id::text, kind, connection_id::text FROM plotgres.questions WHERE folder_id = ANY ($1) AND archived_at IS NULL`, append([]string{id}, inside...))
	_, err = pgx.ForEachRow(rows, []any{&found.Kind, &found.ID, &questionKind, &connectionID}, func() error {
		if found.Kind == Dashboard || levels.Of(connectionID).Allows(s.editing(questionKind)) {
			chosen[found.Kind] = append(chosen[found.Kind], found.ID)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("look into a folder: %w", err)
	}
	items, err := s.lockForEditing(ctx, tx, chosen, false, false)
	if err != nil {
		return err
	}
	if err := s.archiveItems(ctx, tx, items); err != nil {
		return err
	}
	for _, folderID := range inside { // The deepest first.
		for _, sql := range []string{
			"UPDATE plotgres.dashboards SET folder_id = $2 WHERE folder_id = $1", "UPDATE plotgres.questions SET folder_id = $2 WHERE folder_id = $1",
			"UPDATE plotgres.chart_events SET folder_id = $2 WHERE folder_id = $1", "UPDATE plotgres.event_questions SET folder_id = $2 WHERE folder_id = $1",
			"DELETE FROM plotgres.folders WHERE id = $1 AND $2::uuid IS NOT NULL",
		} {
			if _, err := tx.Exec(ctx, sql, folderID, id); err != nil {
				return fmt.Errorf("empty a folder: %w", err)
			}
		}
	}
	return nil
}

// Place returns the folder in which something is saved, and keeps it from being deleted until
// the transaction ends. Without a choice it is the one at the top. It is nil for Personal, and the
// item then needs an owner.
func Place(ctx context.Context, tx pgx.Tx, chosen string) (*string, error) {
	if chosen == Personal {
		return nil, nil //nolint:nilnil // That is how it is stored.
	}
	if chosen == "" {
		chosen = Top
	}
	id, err := access.ParseID(chosen)
	if err != nil {
		return nil, errNoFolder
	}
	tag, err := tx.Exec(ctx, "SELECT FROM plotgres.folders WHERE id = $1 FOR KEY SHARE", id)
	if err != nil {
		return nil, fmt.Errorf("find a folder: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, errNoFolder
	}
	return &id, nil
}
