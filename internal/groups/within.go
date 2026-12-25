package groups

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
)

// This is for a larger change by an administrator, whom the caller has checked. ADR 55 has the reasons.

// Whole is a group with the people in it, and what it gives.
type Whole struct {
	ID, Name string
	// Members are the emails of those who are active, and Inactive of the others.
	Members, Inactive []string
	// Access has the levels by the identifiers of the connections.
	Access map[string]access.Level
}

// All returns the groups that were made in Plotgres.
func All(ctx context.Context, tx pgx.Tx) ([]Whole, error) {
	found, err := read(ctx, tx, nil)
	if err != nil {
		return nil, err
	}
	all := make([]Whole, len(found))
	for i, g := range found {
		all[i] = Whole{ID: g.ID, Name: g.Name, Access: map[string]access.Level{}}
		for _, one := range g.Access {
			all[i].Access[one.ConnectionID] = one.Access
		}
		people, err := membersOf(ctx, tx, g.ID)
		if err != nil {
			return nil, err
		}
		for _, one := range people {
			if one.Active {
				all[i].Members = append(all[i].Members, one.Email)
			} else {
				all[i].Inactive = append(all[i].Inactive, one.Email)
			}
		}
		slices.Sort(all[i].Members)
	}
	return all, nil
}

// Put makes a group, or gives one another name. id is empty for a new one.
func Put(ctx context.Context, tx pgx.Tx, id, name string) (string, error) {
	if err := server.CheckLine("name", name, 1, 100); err != nil {
		return "", err
	}
	var taken bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM plotgres.people_groups WHERE lower(name) = lower($1) AND id IS DISTINCT FROM nullif($2, '')::uuid)", name, id).Scan(&taken); err != nil {
		return "", fmt.Errorf("find a group with a name: %w", err)
	}
	if taken {
		return "", errNameTaken
	}
	if id == "" {
		if err := tx.QueryRow(ctx, "INSERT INTO plotgres.people_groups (name) VALUES ($1) RETURNING id::text", name).Scan(&id); err != nil {
			return "", fmt.Errorf("add a group: %w", err)
		}
		return id, record(ctx, tx, audit.PeopleGroupCreated, audit.Group(id, name), nil)
	}
	before, err := lock(ctx, tx, id)
	if err != nil || before == name {
		return id, err
	}
	if _, err := tx.Exec(ctx, "UPDATE plotgres.people_groups SET name = $2 WHERE id = $1", id, name); err != nil {
		return "", fmt.Errorf("rename a group: %w", err)
	}
	return id, record(ctx, tx, audit.PeopleGroupRenamed, audit.Group(id, name), nil, audit.Changed("group", before, name))
}

func lock(ctx context.Context, tx pgx.Tx, id string) (name string, err error) {
	if err := tx.QueryRow(ctx, "SELECT name FROM plotgres.people_groups WHERE id = $1 FOR UPDATE", id).Scan(&name); err != nil {
		return "", fmt.Errorf("lock a group: %w", err)
	}
	return name, nil
}

// ChangeMembers adds and removes people by their identifiers.
func ChangeMembers(ctx context.Context, tx pgx.Tx, id string, added, removed []string) error {
	name, err := lock(ctx, tx, id)
	if err == nil && len(added) > 0 {
		err = add(ctx, tx, id, name, added)
	}
	for _, userID := range removed {
		if err == nil {
			err = remove(ctx, tx, id, name, userID)
		}
	}
	return err
}

// Give changes what a group gives on a connection. Without a level, that is nothing any more.
func Give(ctx context.Context, tx pgx.Tx, id, connectionID string, level *access.Level) error {
	if level != nil && !level.Allows(access.View) {
		return errAccess
	}
	name, err := lock(ctx, tx, id)
	if err != nil {
		return err
	}
	return give(ctx, tx, id, name, connectionID, level)
}
