package events

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/library"
)

// Written is an event that somebody wrote, for a larger change that called library.LockFolders. The person was checked.
type Written struct {
	ID, Name, Description string
	Day                   *string
	At                    *time.Time
	FolderID              string
	// Outside is whether a public link or another site can show it.
	Outside bool
}

// OfTeam returns the events that everybody sees, the first ones first.
func OfTeam(ctx context.Context, tx pgx.Tx) ([]Written, error) {
	rows, _ := tx.Query(ctx, selectEvents+"e.folder_id IS NOT NULL ORDER BY e.id")
	found, err := pgx.CollectRows(rows, scanEvent)
	if err != nil {
		return nil, fmt.Errorf("list the events of the team: %w", err)
	}
	all := make([]Written, len(found))
	for i, e := range found {
		all[i] = Written{e.ID, e.Name, e.Description, e.Day, e.At, e.FolderID, e.Outside}
	}
	return all, nil
}

func (e Written) input() (eventInput, error) {
	in := eventInput{Name: e.Name, Description: e.Description, moment: moment{e.Day, e.At}, FolderID: e.FolderID}
	return in, in.validate()
}

// Clean returns the event as it would be saved, or what is wrong with it.
func (e Written) Clean() (Written, error) {
	in, err := e.input()
	e.Name, e.Description = in.Name, in.Description
	return e, err
}

// Put saves an event in a folder of the team. A new one has no ID. The answer is its identifier.
func Put(ctx context.Context, tx pgx.Tx, e Written) (string, error) {
	in, err := e.input()
	if err != nil {
		return "", err
	}
	if in.FolderID == library.Personal {
		return "", library.ErrNoPlace
	}
	if e.ID == "" {
		return insert(ctx, tx, in)
	}
	before, err := lock(ctx, tx, e.ID)
	if err != nil {
		return "", err
	}
	return replace(ctx, tx, before, in)
}
