package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store"
)

const (
	maxEmailLength    = 254
	maxNameLength     = 100
	minPasswordLength = 12
	maxPasswordLength = 1000

	userColumns = "id, email, name, role, active, created_at"
)

type userBody struct {
	ID        string      `json:"id"`
	Email     string      `json:"email"`
	Name      string      `json:"name"`
	Role      server.Role `json:"role"`
	Active    bool        `json:"active"`
	CreatedAt time.Time   `json:"created_at"`
}

func scanUser(row pgx.CollectableRow) (userBody, error) {
	return pgx.RowToStructByPos[userBody](row)
}

// account is a validated new user.
type account struct {
	email, name string
	role        server.Role
}

func newAccount(email, name string, role server.Role, password string) (account, error) {
	a := account{normalizeEmail(email), strings.TrimSpace(name), role}
	if !validEmail(a.email) {
		return account{}, errInvalidEmail
	}
	return a, errors.Join(checkName(a.name), checkRole(role), checkPassword(password))
}

func normalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func validEmail(email string) bool {
	parsed, err := mail.ParseAddress(email)
	return err == nil && parsed.Address == email && utf8.RuneCountInString(email) <= maxEmailLength &&
		strings.Count(email, "@") == 1 && !strings.ContainsFunc(email, isSpaceOrControl)
}

func isSpaceOrControl(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }

func checkName(name string) error {
	if name == "" || utf8.RuneCountInString(name) > maxNameLength || strings.ContainsFunc(name, unicode.IsControl) {
		return errInvalidName
	}
	return nil
}

func checkRole(role server.Role) error {
	if !role.Valid() {
		return errInvalidRole
	}
	return nil
}

func checkPassword(password string) error {
	if n := utf8.RuneCountInString(password); n < minPasswordLength || n > maxPasswordLength {
		return errInvalidPassword
	}
	return nil
}

// checkPasswordSize is for passwords that are compared, not set. A longer one
// cannot be right, and would only take memory while it waits.
func checkPasswordSize(password string) error {
	if utf8.RuneCountInString(password) > maxPasswordLength {
		return errInvalidPassword
	}
	return nil
}

func insertUser(ctx context.Context, tx pgx.Tx, a account, passwordHash string) (userBody, error) {
	rows, _ := tx.Query(ctx, `
		INSERT INTO plotgres.users (email, name, role, password_hash) VALUES ($1, $2, $3, $4)
		RETURNING `+userColumns, a.email, a.name, a.role, passwordHash)
	user, err := pgx.CollectExactlyOneRow(rows, scanUser)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "users_email_key" {
		return userBody{}, errEmailTaken
	}
	if err != nil {
		return userBody{}, fmt.Errorf("insert user: %w", err)
	}
	return user, nil
}

// asAdministrator runs a change to users. It locks the active administrators,
// which makes such changes run one after the other, and checks that the actor is
// still one of them. administrators are their identifiers.
func (s *Service) asAdministrator(ctx context.Context, change func(tx pgx.Tx, administrators []string) error) error {
	actor := server.CurrentUser(ctx).ID
	return store.InTx(ctx, s.db, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `
			SELECT id FROM plotgres.users WHERE role = 'administrator' AND active ORDER BY id FOR UPDATE`)
		administrators, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return fmt.Errorf("lock administrators: %w", err)
		}
		if !slices.Contains(administrators, actor) {
			return errNotAdministrator
		}
		return change(tx, administrators)
	})
}

func (s *Service) listUsers(w http.ResponseWriter, r *http.Request) {
	rows, _ := s.db.Query(r.Context(), "SELECT "+userColumns+" FROM plotgres.users ORDER BY lower(name), email")
	users, err := pgx.CollectRows(rows, scanUser)
	if err != nil {
		s.fail(w, r, fmt.Errorf("list users: %w", err))
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Users []userBody `json:"users"`
	}{users})
}

func (s *Service) createUser(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string      `json:"email"`
		Name     string      `json:"name"`
		Role     server.Role `json:"role"`
		Password string      `json:"password"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	user, err := func() (user userBody, err error) {
		account, err := newAccount(input.Email, input.Name, input.Role, input.Password)
		if err != nil {
			return userBody{}, err
		}
		passwordHash, err := s.hasher.hash(r.Context(), input.Password)
		if err != nil {
			return userBody{}, err
		}
		err = s.asAdministrator(r.Context(), func(tx pgx.Tx, _ []string) error {
			user, err = insertUser(r.Context(), tx, account, passwordHash)
			return err
		})
		return user, err
	}()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "user created", actor(r), slog.String("user_id", user.ID), slog.String("role", string(user.Role)))
	server.WriteJSON(w, http.StatusCreated, user)
}

// userChange holds the fields to change; nil ones stay as they are.
type userChange struct {
	Name   *string      `json:"name"`
	Role   *server.Role `json:"role"`
	Active *bool        `json:"active"`
}

func (c userChange) validate() error {
	if c.Name != nil {
		*c.Name = strings.TrimSpace(*c.Name)
		if err := checkName(*c.Name); err != nil {
			return err
		}
	}
	if c.Role != nil {
		return checkRole(*c.Role)
	}
	return nil
}

func (c userChange) endsAdministrator() bool {
	return (c.Role != nil && *c.Role != server.RoleAdministrator) || c.deactivates()
}

func (c userChange) deactivates() bool { return c.Active != nil && !*c.Active }

func (s *Service) updateUser(w http.ResponseWriter, r *http.Request) {
	var change userChange
	if !server.ReadJSON(w, r, &change) {
		return
	}
	user, err := s.changeUser(r, change)
	if err != nil {
		if errors.Is(err, errLastAdministrator) {
			s.warn(r, "removal of the last administrator refused", actor(r))
		}
		s.fail(w, r, err)
		return
	}
	s.info(r, "user updated", actor(r), slog.String("user_id", user.ID),
		slog.String("role", string(user.Role)), slog.Bool("active", user.Active))
	server.WriteJSON(w, http.StatusOK, user)
}

func (s *Service) changeUser(r *http.Request, change userChange) (user userBody, err error) {
	id, err := pathID(r)
	if err != nil {
		return userBody{}, err
	}
	if err := change.validate(); err != nil {
		return userBody{}, err
	}
	ctx := r.Context()
	err = s.asAdministrator(ctx, func(tx pgx.Tx, administrators []string) error {
		if change.endsAdministrator() && len(administrators) == 1 && administrators[0] == id {
			return errLastAdministrator
		}
		rows, _ := tx.Query(ctx, `
			UPDATE plotgres.users
			SET name = coalesce($2, name), role = coalesce($3, role), active = coalesce($4, active)
			WHERE id = $1
			RETURNING `+userColumns, id, change.Name, change.Role, change.Active)
		if user, err = pgx.CollectExactlyOneRow(rows, scanUser); err != nil {
			return notFoundOr(err, "update user")
		}
		if change.deactivates() {
			return revokeSessions(ctx, tx, id)
		}
		return nil
	})
	return user, err
}

func (s *Service) setUserPassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Password string `json:"password"`
	}
	if !server.ReadJSON(w, r, &input) {
		return
	}
	id, err := pathID(r)
	if err == nil && id == server.CurrentUser(r.Context()).ID {
		err = errOwnPassword
	}
	if err == nil {
		err = checkPassword(input.Password)
	}
	if err == nil {
		err = s.replacePassword(r.Context(), id, input.Password)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.info(r, "password set by an administrator", actor(r), slog.String("user_id", id))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) replacePassword(ctx context.Context, id, password string) error {
	passwordHash, err := s.hasher.hash(ctx, password)
	if err != nil {
		return err
	}
	return s.asAdministrator(ctx, func(tx pgx.Tx, _ []string) error {
		tag, err := tx.Exec(ctx, "UPDATE plotgres.users SET password_hash = $2 WHERE id = $1", id, passwordHash)
		if err != nil {
			return fmt.Errorf("set password: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return errUserNotFound
		}
		return revokeSessions(ctx, tx, id)
	})
}

// pathID returns the canonical form, because the path can write a UUID in
// several ways and it is compared with others.
func pathID(r *http.Request) (string, error) {
	var id pgtype.UUID
	if err := id.Scan(r.PathValue("id")); err != nil {
		return "", errUserNotFound
	}
	return id.String(), nil
}

func notFoundOr(err error, action string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return errUserNotFound
	}
	return fmt.Errorf("%s: %w", action, err)
}
