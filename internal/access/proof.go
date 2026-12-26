package access

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/server"
)

// Confirm checks a password, and a code if the current user has a second factor. It answers a request that fails.
// It is auth.Service.ConfirmPassword.
type Confirm func(w http.ResponseWriter, r *http.Request, password, code string) bool

// Proof is for what opens something later without asking who it is: an access token, an application, or the key of
// another site. Whoever makes one proves first who they are, so that a stolen session does not become something that
// lasts. docs/adr/0036 has the reasons.
type Proof struct {
	confirm Confirm
	// passwords is whether people sign in with passwords.
	passwords bool
}

// NewProof returns a Proof. passwords is whether people can sign in with one.
func NewProof(confirm Confirm, passwords bool) Proof { return Proof{confirm, passwords} }

// Needs is what a person has to enter. It is a part of the answers that forms are made from.
type Needs struct {
	// Password is false for people who have none, or while nobody uses one.
	Password bool `json:"needs_password"`
	// Code is whether it also takes one of their second factor.
	Code bool `json:"needs_code"`

	hash string // of the password
}

// Needs returns what a user has to enter now.
func (p Proof) Needs(ctx context.Context, db DB, userID string) (n Needs, err error) {
	if !p.passwords {
		return n, nil
	}
	rows, _ := db.Query(ctx, `SELECT password_hash IS NOT NULL, coalesce(password_hash, ''),
		password_hash IS NOT NULL AND EXISTS (SELECT FROM plotgres.second_factors f WHERE f.user_id = u.id) FROM plotgres.users u WHERE u.id = $1`, userID)
	n, err = pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (n Needs, err error) {
		return n, row.Scan(&n.Password, &n.hash, &n.Code)
	})
	if err != nil {
		return Needs{}, fmt.Errorf("find how a user can prove who they are: %w", err)
	}
	return n, nil
}

// Confirm checks what somebody entered. It answers a request that fails. It has transactions of its own, so it comes
// before that of the change, which then calls StillHolds.
func (p Proof) Confirm(w http.ResponseWriter, r *http.Request, n Needs, password, code string) bool {
	return !n.Password || p.confirm(w, r, password, code)
}

var errPasswordChanged = &server.APIError{Status: http.StatusConflict, Code: "password_changed", Message: "Your password has changed in the meantime. Try again."}

// StillHolds returns an error if the password is another one than when Needs was asked. Someone who changes it wants to
// end what others could make with the old one. Recheck must have locked the user, so that this comes before or after it.
func (p Proof) StillHolds(ctx context.Context, tx pgx.Tx, userID string, n Needs) error {
	now, err := p.Needs(ctx, tx, userID)
	if err == nil && (now.Password != n.Password || now.hash != n.hash) {
		return errPasswordChanged
	}
	return err
}
