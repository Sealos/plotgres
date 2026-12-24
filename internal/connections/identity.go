package connections

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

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
	errInvalidReplacedKeys   = server.Invalid("invalid_replaces", "The SQL can replace at most 20 keys, by their identifiers.")
	errIdentityKeyRequired   = server.Invalid("identity_key_required", "Someone removed the key of this connection since. Write the SQL again, and let the owner of the database run it.")
	errIdentityKeyUnreadable = &server.APIError{Status: http.StatusConflict, Code: "identity_key_unreadable",
		Message: "The stored key that proves who runs a query cannot be read. An administrator has to make the SQL for the database again."}
)

const maxReplacedKeys = 20

// identityKeyID is a column of a query on the connections. It is empty without a key.
const identityKeyID = "coalesce((SELECT k.name FROM plotgres.connection_identity_keys k WHERE k.connection_id = connections.id), '')"

// identityBinding is what the key of a connection is encrypted with. A password has a port, so neither can take the
// place of the other. The host is not in it, because the key is never sent there.
func identityBinding(connectionID string) secret.Binding {
	return secret.Binding{ConnectionID: connectionID, Username: "identity key"}
}

// setUpIdentity makes a key and the SQL for whoever owns the database. It stores neither: the form sends the key back
// when the connection is tested and saved.
func (s *Service) setUpIdentity(w http.ResponseWriter, r *http.Request) {
	var in struct {
		// Replaces has the keys that the SQL takes away: that of the connection, and those of earlier SQL that was not
		// saved.
		Replaces []string `json:"replaces"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	if len(in.Replaces) > maxReplacedKeys || slices.ContainsFunc(in.Replaces, func(id string) bool { return !query.IdentityKeyID.MatchString(id) }) {
		s.fail(w, r, errInvalidReplacedKeys)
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
		IdentityKey   string `json:"identity_key"`
		IdentityKeyID string `json:"identity_key_id"`
		SQL           string `json:"sql"`
	}{text, key.ID(), key.IdentitySetup(in.Replaces...)})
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
	key := query.IdentityKey{}
	switch {
	case !in.ExposeUserIdentity:
	case in.IdentityKey != nil:
		key, _ = query.ParseIdentityKey(*in.IdentityKey) // The zero value is none.
	case connectionID != "":
		var err error
		if key, err = s.storedIdentityKey(ctx, s.db, connectionID); err != nil {
			return key, err
		}
	}
	return key, in.checkSigning(key.ID())
}

// checkSigning refuses a request that counts on a key which is not there, for example because somebody else removed it
// while the form was open. Otherwise the connection would look safer than it is.
func (in *input) checkSigning(keyID string) error {
	if in.SignUserIdentity != nil && *in.SignUserIdentity && keyID == "" {
		return errIdentityKeyRequired
	}
	return nil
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

// readIdentityKeyID reads the name of the key again, once the connection is locked. The statement that waited for the
// lock can have the one from before.
func readIdentityKeyID(ctx context.Context, tx pgx.Tx, c *record) error {
	err := tx.QueryRow(ctx, "SELECT "+identityKeyID+" FROM plotgres.connections WHERE id = $1", c.ID).Scan(&c.identityKeyID)
	if err != nil {
		return fmt.Errorf("find the name of the identity key: %w", err)
	}
	return nil
}

// unusedIdentityKeys returns those of the keys in a database that no connection has, except for the tested one. They are
// from SQL that somebody ran and never saved, from a connection that is gone, or of another Plotgres.
func (s *Service) unusedIdentityKeys(ctx context.Context, found []string, tested string) ([]string, error) {
	rows, _ := s.db.Query(ctx, `SELECT id FROM unnest($1::text[]) WITH ORDINALITY found (id, place)
		WHERE id <> $2 AND NOT EXISTS (SELECT FROM plotgres.connection_identity_keys k WHERE k.name = id) ORDER BY place LIMIT 20`, found, tested)
	unused, err := pgx.AppendRows([]string{}, rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("find the unused identity keys: %w", err)
	}
	return unused, nil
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
	var text config.Secret // Its name comes from the key.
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
	key, ok := query.ParseIdentityKey(string(text.Reveal()))
	if !ok {
		return errInvalidIdentityKey
	}
	encrypted := s.keys.Encrypt(text, identityBinding(connectionID))
	_, err := tx.Exec(ctx, `INSERT INTO plotgres.connection_identity_keys (connection_id, name, ciphertext, key_id) VALUES ($1, $2, $3, $4)
		ON CONFLICT (connection_id) DO UPDATE SET name = excluded.name, ciphertext = excluded.ciphertext, key_id = excluded.key_id`,
		connectionID, key.ID(), encrypted.Ciphertext, encrypted.KeyID)
	if err != nil {
		return fmt.Errorf("store the identity key: %w", err)
	}
	return nil
}

// identityChanges is the entry of the audit log about the key. It has only its name, which whoever owns the database
// needs to remove it there.
func identityChanges(before, after record) []audit.Change {
	if before.identityKeyID != after.identityKeyID {
		return []audit.Change{audit.Changed("identity_key", before.identityKeyID, after.identityKeyID)}
	}
	return nil
}
