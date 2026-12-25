package events

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/library"
	"github.com/Sealos/plotgres/internal/server"
)

// An editor makes an address for one folder of the team, and gives its secret to a program, which then sends events. See
// receive for what the secret can do. docs/adr/0056 has the reasons.

const (
	// secretPrefix says what a secret is, for people and for programs that look for secrets in code. It never changes.
	secretPrefix = "plotgres_evt_" //nolint:gosec // It is no secret by itself.
	// maxAddresses is how many one person can have.
	maxAddresses   = 20
	maxAddressName = 100
)

// secretForm is what every secret looks like. The last part has 52 characters of base32, so 260 bits.
var secretForm = regexp.MustCompile(`^` + secretPrefix + `[A-Z2-7]{52}$`)

func newSecret() string { return secretPrefix + rand.Text() + rand.Text() }

// hashSecret needs no salt, because nobody can guess a secret.
func hashSecret(secret string) []byte {
	hash := sha256.Sum256([]byte(secret))
	return hash[:]
}

// addressState is why an address takes nothing, or that it works.
type addressState string

const (
	addressWorks         addressState = "works"
	addressFolderDeleted addressState = "folder_deleted"
	addressPersonGone    addressState = "person_inactive"
	addressRoleTooLow    addressState = "role_too_low"
)

// stateOfAddress is SQL for the state of the address a of the person u, as it is now. Editors and administrators may write
// into every folder of the team.
var stateOfAddress = fmt.Sprintf(`CASE WHEN a.folder_id IS NULL THEN '%s' WHEN NOT u.active THEN '%s' WHEN u.role NOT IN ('%s', '%s') THEN '%s' ELSE '%s' END`,
	addressFolderDeleted, addressPersonGone, server.RoleEditor, server.RoleAdministrator, addressRoleTooLow, addressWorks)

// address is what the list says of one. Nothing in it is secret.
type address struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// FolderID is nil once the folder was deleted.
	FolderID   *string      `json:"folder_id"`
	Owner      named        `json:"owner"`
	State      addressState `json:"state"`
	Events     int          `json:"events"`
	CreatedAt  time.Time    `json:"created_at"`
	LastUsedAt *time.Time   `json:"last_used_at"`
	// MayReplace is whether the user can have a new secret. Whoever has it acts for the owner, so nobody else can.
	MayReplace bool `json:"may_replace"`
}

var selectAddresses = `
	SELECT a.id::text, a.name, a.folder_id::text, u.id::text, u.name, ` + stateOfAddress + `,
		(SELECT count(*) FROM plotgres.chart_events e WHERE e.address_id = a.id), a.created_at, a.last_used_at, a.owner_id = $1
	FROM plotgres.event_addresses a JOIN plotgres.users u ON u.id = a.owner_id
	WHERE a.secret_hash IS NOT NULL AND (a.owner_id = $1 OR $2) `

func scanAddress(row pgx.CollectableRow) (a address, err error) {
	return a, row.Scan(&a.ID, &a.Name, &a.FolderID, &a.Owner.ID, &a.Owner.Name, &a.State, &a.Events, &a.CreatedAt, &a.LastUsedAt, &a.MayReplace)
}

// seesAll reports whether somebody sees the addresses of everybody.
func seesAll(user server.User) bool { return user.Role == server.RoleAdministrator }

func (s *Service) listAddresses(r *http.Request) (any, error) {
	user := server.CurrentUser(r.Context())
	rows, _ := s.db.Query(r.Context(), selectAddresses+"ORDER BY lower(a.name), a.id", user.ID, seesAll(user))
	found, err := pgx.CollectRows(rows, scanAddress)
	if err != nil {
		return nil, fmt.Errorf("list the addresses for events: %w", err)
	}
	return struct {
		Addresses []address `json:"addresses"`
	}{append([]address{}, found...)}, nil
}

// lockAddress returns one that works or stopped, if the user may know about it.
func lockAddress(ctx context.Context, tx pgx.Tx, r *http.Request) (address, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return address{}, err
	}
	if _, err := tx.Exec(ctx, "SELECT FROM plotgres.event_addresses WHERE id = $1 FOR UPDATE", id); err != nil {
		return address{}, fmt.Errorf("lock an address for events: %w", err)
	}
	return oneAddress(ctx, tx, id)
}

func oneAddress(ctx context.Context, tx pgx.Tx, id string) (address, error) {
	user := server.CurrentUser(ctx)
	rows, _ := tx.Query(ctx, selectAddresses+"AND a.id = $3", user.ID, seesAll(user), id)
	found, err := pgx.CollectExactlyOneRow(rows, scanAddress)
	if errors.Is(err, pgx.ErrNoRows) {
		return address{}, access.ErrNotFound
	}
	if err != nil {
		return address{}, fmt.Errorf("find an address for events: %w", err)
	}
	return found, nil
}

// madeAddress has the secret, which is never there again.
type madeAddress struct {
	Address address `json:"address"`
	Secret  string  `json:"secret"`
}

var (
	errManyAddresses = &server.APIError{Status: http.StatusConflict, Code: "too_many_event_addresses",
		Message: fmt.Sprintf("You have %d addresses for events already, which is the limit. Withdraw one first.", maxAddresses)}
	errPersonalFolder = server.Invalid("personal_folder", "Choose a folder of the team. Programs cannot send events into a personal one.")
	errOnlyOwner      = &server.APIError{Status: http.StatusForbidden, Code: "not_owner",
		Message: "Only who made this address can have a new secret, because the program then writes for them. You can withdraw it."}
)

func (s *Service) createAddress(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		FolderID string `json:"folder_id"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	made := madeAddress{Secret: newSecret()}
	in.Name = strings.TrimSpace(in.Name)
	err := checkOutside("name", in.Name, 1, maxAddressName, false)
	if err == nil && in.FolderID == library.Personal {
		err = errPersonalFolder
	}
	if err == nil {
		err = s.change(r, func(ctx context.Context, tx pgx.Tx) error {
			folder, err := library.Place(ctx, tx, in.FolderID)
			if err != nil {
				return err
			}
			if err := checkOwn(ctx, tx, "plotgres.event_addresses WHERE secret_hash IS NOT NULL", maxAddresses, errManyAddresses); err != nil {
				return err
			}
			var id string
			err = tx.QueryRow(ctx, "INSERT INTO plotgres.event_addresses (name, folder_id, owner_id, secret_hash) VALUES ($1, $2, $3, $4) RETURNING id::text",
				in.Name, folder, server.CurrentUser(ctx).ID, hashSecret(made.Secret)).Scan(&id)
			if err != nil {
				return err
			}
			if made.Address, err = oneAddress(ctx, tx, id); err != nil {
				return err
			}
			return recordAddress(ctx, tx, audit.EventAddressCreated, made.Address)
		})
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("make an address for events: %w", err))
		return
	}
	s.infoAddress(r, "address for events made", made.Address.ID)
	server.WriteJSON(w, http.StatusCreated, made)
}

func recordAddress(ctx context.Context, tx pgx.Tx, action audit.Action, a address, changes ...audit.Change) error {
	return audit.Record(ctx, tx, audit.Event{Action: action, Actor: audit.CurrentUser(ctx), Target: audit.EventAddress(a.ID, a.Name), Changes: changes})
}

// replaceSecret gives an address another secret. The one before stops at once.
func (s *Service) replaceSecret(w http.ResponseWriter, r *http.Request) {
	made := madeAddress{Secret: newSecret()}
	if !server.ReadJSON(w, r, &struct{}{}) {
		return
	}
	err := s.change(r, func(ctx context.Context, tx pgx.Tx) (err error) {
		if made.Address, err = lockAddress(ctx, tx, r); err != nil {
			return err
		}
		if !made.Address.MayReplace {
			return errOnlyOwner
		}
		if _, err := tx.Exec(ctx, "UPDATE plotgres.event_addresses SET secret_hash = $2 WHERE id = $1", made.Address.ID, hashSecret(made.Secret)); err != nil {
			return err
		}
		return recordAddress(ctx, tx, audit.EventAddressReplaced, made.Address)
	})
	if err != nil {
		s.fail(w, r, fmt.Errorf("replace the secret of an address for events: %w", err))
		return
	}
	s.infoAddress(r, "secret of an address for events replaced", made.Address.ID)
	server.WriteJSON(w, http.StatusOK, made)
}

// withdrawAddress ends an address. With events=delete, everything that it sent goes too, for a secret that somebody misused.
func (s *Service) withdrawAddress(w http.ResponseWriter, r *http.Request) {
	var id string
	err := s.change(r, func(ctx context.Context, tx pgx.Tx) error {
		which := r.URL.Query().Get("events")
		if which != "" && which != "keep" && which != "delete" {
			return server.Invalid("invalid_events", "The events are either keep or delete.")
		}
		found, err := lockAddress(ctx, tx, r)
		if err != nil {
			return err
		}
		id = found.ID
		if which == "delete" {
			if err := deleteOf(ctx, tx, nil, "e.address_id = $1", found.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "DELETE FROM plotgres.event_addresses WHERE id = $1", id); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, "UPDATE plotgres.event_addresses SET secret_hash = NULL WHERE id = $1", id); err != nil {
			return err
		}
		var changes []audit.Change
		if which == "delete" {
			changes = append(changes, audit.Change{Field: "events_deleted"})
		}
		return recordAddress(ctx, tx, audit.EventAddressWithdrawn, found, changes...)
	})
	if err != nil {
		s.fail(w, r, fmt.Errorf("withdraw an address for events: %w", err))
		return
	}
	s.infoAddress(r, "address for events withdrawn", id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) infoAddress(r *http.Request, message, id string) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, message, append(server.RequestAttrs(r.Context()),
		slog.String("actor_id", server.CurrentUser(r.Context()).ID), slog.String("event_address_id", id))...)
}

// deleteOf deletes the events e for which a condition is true. What visitors see of them is recorded, as when somebody deletes one, with why
// that is.
func deleteOf(ctx context.Context, tx pgx.Tx, why []audit.Change, condition string, args ...any) error {
	rows, _ := tx.Query(ctx, "SELECT e.id::text FROM plotgres.chart_events e WHERE "+condition+" ORDER BY e.id FOR UPDATE", args...)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("lock events: %w", err)
	}
	rows, _ = tx.Query(ctx, "SELECT e.id::text, e.name FROM plotgres.chart_events e WHERE e.id = ANY ($1::uuid[]) AND "+outside+" ORDER BY e.id", ids)
	seen, err := pgx.CollectRows(rows, pgx.RowToStructByPos[named])
	if err != nil {
		return fmt.Errorf("find events that visitors see: %w", err)
	}
	for _, one := range seen {
		if err := record(ctx, tx, one.Name, one.ID, why...); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, "DELETE FROM plotgres.chart_events WHERE id = ANY ($1::uuid[])", ids); err != nil {
		return fmt.Errorf("delete events: %w", err)
	}
	return nil
}
