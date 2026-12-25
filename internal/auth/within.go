package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/server"
)

// This is for files that declare people. A file neither makes nor changes an administrator, because a token that got lost could
// make an account that opens everything, and it never ends an account. ADR 55 has the reasons.

// Account is that of a person.
type Account struct {
	ID, Email, Name string
	Role            server.Role
	Active          bool
	// FromGroup is whether a group at a provider decides about the role.
	FromGroup bool
}

// People returns everybody by their emails.
func People(ctx context.Context, tx pgx.Tx) (map[string]Account, error) {
	rows, _ := tx.Query(ctx, "SELECT id::text, email, name, role, active, role_by_hand IS NOT NULL OR role_held IS NOT NULL FROM plotgres.users")
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Account])
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	all := make(map[string]Account, len(found))
	for _, p := range found {
		all[p.Email] = p
	}
	return all, nil
}

// CheckPerson returns the canonical email and name, or what is wrong with them.
func CheckPerson(email, name string, role server.Role) (Account, error) {
	a, err := newAccount(email, name, role)
	return Account{Email: a.email, Name: a.name, Role: a.role}, err
}

var errAdministrators = errors.New("files do not make or change administrators")

// AddPerson makes an account without a password, for an administrator whom the caller has checked. Its person cannot ask for one
// either until an administrator invites them, see hasNoPasswordToForget.
func (s *Service) AddPerson(ctx context.Context, tx pgx.Tx, p Account) (id string, err error) {
	if p.Role == server.RoleAdministrator {
		return "", errAdministrators
	}
	if err := s.checkConnects(p.Email); err != nil {
		return "", err
	}
	created, err := s.insertUser(ctx, tx, account{p.Email, p.Name, p.Role}, nil)
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, "UPDATE plotgres.users SET needs_invitation = true WHERE id = $1", created.ID); err != nil {
		return "", fmt.Errorf("note that an account waits for an invitation: %w", err)
	}
	role := string(created.Role)
	return created.ID, recordOn(ctx, tx, audit.UserCreated, created.ID, created.Name, audit.Change{Field: "role", New: &role})
}

// ChangePerson gives somebody another name or role, unless they administer Plotgres or a group decides about the role.
func (s *Service) ChangePerson(ctx context.Context, tx pgx.Tx, id, name string, role server.Role) error {
	rows, _ := tx.Query(ctx, "SELECT "+userColumns+" FROM plotgres.users WHERE id = $1 FOR UPDATE", id)
	before, err := pgx.CollectExactlyOneRow(rows, s.scanUser)
	if err != nil {
		return notFoundOr(err, "lock user")
	}
	if role != before.Role && (role == server.RoleAdministrator || before.Role == server.RoleAdministrator) {
		return errAdministrators
	}
	if role != before.Role && (before.RoleByHand != nil || before.RoleHeld != nil) {
		return errRoleFromGroup
	}
	rows, _ = tx.Query(ctx, "UPDATE plotgres.users SET name = $2, role = $3 WHERE id = $1 RETURNING "+userColumns, id, name, role)
	after, err := pgx.CollectExactlyOneRow(rows, s.scanUser)
	if err != nil {
		return fmt.Errorf("update user: %w", err)
	}
	if after.Role != before.Role {
		// Whoever has the link got it for the role of that time.
		if err := deletePasswordLinks(ctx, tx, id); err != nil {
			return err
		}
		if err := endBrokenLooks(ctx, tx, id); err != nil {
			return err
		}
	}
	return recordOn(ctx, tx, audit.UserChanged, id, after.Name, changesOf(before, after)...)
}
