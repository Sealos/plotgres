package library

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// This is for a larger change, whose person was checked, and which called LockFolders before it touched anything in a folder.

// AllFolders returns the folders, the one at the top first.
func AllFolders(ctx context.Context, tx pgx.Tx) ([]Folder, error) {
	_, folders, err := readTree(ctx, tx)
	return folders, err
}

// PutFolder makes a folder, or gives one another name and place. id is empty for a new one.
func PutFolder(ctx context.Context, tx pgx.Tx, id, name, parentID string) (string, error) {
	in := folderInput{Name: &name, ParentID: &parentID}
	if err := in.validate(); err != nil {
		return "", err
	}
	folders, _, err := readTree(ctx, tx)
	if err != nil {
		return "", err
	}
	var saved folder
	if id == "" {
		saved, err = folders.add(ctx, tx, in)
	} else {
		saved, err = folders.change(ctx, tx, id, in)
	}
	if known := new(pgconn.PgError); errors.As(err, &known) && known.ConstraintName == "folders_parent_id_name_key" {
		return "", errNameTaken
	}
	return saved.ID, err
}

// SameFolder returns the folder with a name in another one, or nothing. PostgreSQL decides what is the same name.
func SameFolder(ctx context.Context, tx pgx.Tx, name, parentID string) (string, error) {
	rows, _ := tx.Query(ctx, "SELECT id::text FROM plotgres.folders WHERE parent_id = $1 AND lower(name) = lower($2)", parentID, strings.TrimSpace(name))
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", fmt.Errorf("find a folder: %w", err)
	}
	return strings.Join(found, ""), nil
}

// Relocate moves something from one folder of the team to another. It never shares what is private, and it can take events
// from visitors, see EndChoices.
func Relocate(ctx context.Context, tx pgx.Tx, kind Kind, id, folderID string) error {
	table, _ := kind.table()
	folder, err := Place(ctx, tx, folderID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "UPDATE "+table+" SET folder_id = $2 WHERE id = $1 AND folder_id IS NOT NULL AND $2::uuid IS NOT NULL", id, folder); err != nil {
		return fmt.Errorf("move an item: %w", err)
	}
	if kind == Dashboard {
		return EndChoices(ctx, tx, []string{id})
	}
	return nil
}

// Archive moves something to the archive, if the user may change it.
func (s *Service) Archive(ctx context.Context, tx pgx.Tx, kind Kind, id string) error {
	items, err := s.lockForEditing(ctx, tx, selection{kind: {id}}, false, false)
	if err != nil {
		return err
	}
	return s.archiveItems(ctx, tx, items)
}
