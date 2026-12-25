package events

import (
	"context"
	"errors"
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

// errSent is for an event that a program sent. Only the program and people in Plotgres change it.
var errSent = errors.New("a program sent this event")

// OfTeam returns the events that everybody sees and that a person wrote, the first ones first. sent is how many there are from
// programs.
func OfTeam(ctx context.Context, tx pgx.Tx) (all []Written, sent int, err error) {
	rows, _ := tx.Query(ctx, selectEvents+"e.folder_id IS NOT NULL AND e.address_id IS NULL ORDER BY e.id")
	found, err := pgx.CollectRows(rows, scanEvent)
	if err != nil {
		return nil, 0, fmt.Errorf("list the events of the team: %w", err)
	}
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM plotgres.chart_events WHERE folder_id IS NOT NULL AND address_id IS NOT NULL").Scan(&sent); err != nil {
		return nil, 0, fmt.Errorf("count the events from programs: %w", err)
	}
	all = make([]Written, len(found))
	for i, e := range found {
		all[i] = Written{e.ID, e.Name, e.Description, e.Day, e.At, e.FolderID, e.Outside}
	}
	return all, sent, nil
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
	if before.ByProgram {
		return "", errSent
	}
	return replace(ctx, tx, before, in)
}
