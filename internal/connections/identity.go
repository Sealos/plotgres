package connections

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
)

var (
	errInvalidIdentityKey    = server.Invalid("invalid_identity_key", "Make the SQL for the database again.")
	errIdentityKeyUnreadable = &server.APIError{Status: http.StatusConflict, Code: "identity_key_unreadable",
		Message: "The stored key that proves who runs a query cannot be read. An administrator has to make the SQL for the database again."}
)

// hasIdentityKey is a column of a query on the connections.
const hasIdentityKey = "EXISTS (SELECT FROM plotgres.connection_identity_keys k WHERE k.connection_id = connections.id)"

// identityBinding is what the key of a connection is encrypted with. A password has a port, so neither can take the
// place of the other. The host is not in it, because the key is never sent there.
func identityBinding(connectionID string) secret.Binding {
	return secret.Binding{ConnectionID: connectionID, Username: "identity key"}
}

// setUpIdentity makes a key and the SQL for whoever owns the database. It stores neither: the form sends the key back
// when the connection is tested and saved.
func (s *Service) setUpIdentity(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	if err := checkIdentifier("username", in.Username); err != nil {
		s.fail(w, r, err)
		return
	}
	// The body can have arrived long after the session was checked.
	if err := s.asAdministrator(r, func(pgx.Tx) error { return nil }); err != nil {
		s.fail(w, r, err)
		return
	}
	text := query.NewIdentityKeyText()
	key, ok := query.ParseIdentityKey(text)
	if !ok {
		s.fail(w, r, errors.New("a new identity key cannot be read"))
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		IdentityKey string `json:"identity_key"`
		SQL         string `json:"sql"`
	}{text, key.IdentitySetup(in.Username)})
}

func (in *input) checkIdentityKey() error {
	if in.IdentityKey == nil || *in.IdentityKey == "" {
		return nil
	}
	if _, ok := query.ParseIdentityKey(*in.IdentityKey); !ok {
		return errInvalidIdentityKey
	}
	return nil
}

// identityKeyFor returns the key of a request, or the stored one if it sends none. The request was validated.
func (s *Service) identityKeyFor(ctx context.Context, connectionID string, in *input) (query.IdentityKey, error) {
	if !in.ExposeUserIdentity {
		return query.IdentityKey{}, nil
	}
	if in.IdentityKey != nil {
		key, _ := query.ParseIdentityKey(*in.IdentityKey) // The zero value is none.
		return key, nil
	}
	if connectionID == "" {
		return query.IdentityKey{}, nil
	}
	return s.storedIdentityKey(ctx, s.db, connectionID)
}

func (s *Service) storedIdentityKey(ctx context.Context, db access.DB, connectionID string) (query.IdentityKey, error) {
	stored, err := findIdentityKey(ctx, db, connectionID)
	if err != nil || stored == nil {
		return query.IdentityKey{}, err
	}
	text, err := s.keys.Decrypt(*stored, identityBinding(connectionID))
	if err != nil {
		return query.IdentityKey{}, errors.Join(errIdentityKeyUnreadable, err)
	}
	key, ok := query.ParseIdentityKey(string(text.Reveal()))
	if !ok {
		return query.IdentityKey{}, errIdentityKeyUnreadable
	}
	return key, nil
}

func findIdentityKey(ctx context.Context, db access.DB, connectionID string) (*secret.Encrypted, error) {
	rows, _ := db.Query(ctx, "SELECT key_id, ciphertext FROM plotgres.connection_identity_keys WHERE connection_id = $1", connectionID)
	stored, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[secret.Encrypted])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // There is none.
	}
	if err != nil {
		return nil, fmt.Errorf("find the identity key: %w", err)
	}
	return &stored, nil
}

// saveIdentityKey stores what the request says about the key, for a connection that exists. What it does not send
// stays, and is encrypted again if the encryption key was replaced.
func (s *Service) saveIdentityKey(ctx context.Context, tx pgx.Tx, connectionID string, in *input) error {
	if !in.ExposeUserIdentity || in.IdentityKey != nil && *in.IdentityKey == "" {
		if _, err := tx.Exec(ctx, "DELETE FROM plotgres.connection_identity_keys WHERE connection_id = $1", connectionID); err != nil {
			return fmt.Errorf("delete the identity key: %w", err)
		}
		return nil
	}
	var text config.Secret
	if in.IdentityKey != nil {
		text = config.NewSecret([]byte(*in.IdentityKey))
	} else {
		stored, err := findIdentityKey(ctx, tx, connectionID)
		if err != nil || stored == nil || !s.keys.Outdated(*stored) {
			return err
		}
		if text, err = s.keys.Decrypt(*stored, identityBinding(connectionID)); err != nil {
			return errors.Join(errIdentityKeyUnreadable, err)
		}
	}
	encrypted := s.keys.Encrypt(text, identityBinding(connectionID))
	_, err := tx.Exec(ctx, `INSERT INTO plotgres.connection_identity_keys (connection_id, ciphertext, key_id) VALUES ($1, $2, $3)
		ON CONFLICT (connection_id) DO UPDATE SET ciphertext = excluded.ciphertext, key_id = excluded.key_id`,
		connectionID, encrypted.Ciphertext, encrypted.KeyID)
	if err != nil {
		return fmt.Errorf("store the identity key: %w", err)
	}
	return nil
}

// identityChanges are the entries of the audit log about the key. It never has the key.
func identityChanges(before, after record, in *input) []audit.Change {
	switch {
	case before.signsIdentity != after.signsIdentity:
		return []audit.Change{audit.Changed("sign_user_identity", yesOrNo(before.signsIdentity), yesOrNo(after.signsIdentity))}
	case after.signsIdentity && in.IdentityKey != nil:
		return []audit.Change{{Field: "identity_key"}}
	}
	return nil
}

func yesOrNo(value bool) string { return strconv.FormatBool(value) }
