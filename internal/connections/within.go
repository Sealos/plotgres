package connections

import (
	"bytes"
	"context"
	"fmt"
	"reflect"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/secret"
)

// This is for files that declare connections. ADR 55 has the reasons.

// Settings are what an administrator chooses, except for the secrets.
type Settings = settings

// UsualSettings are those of a new connection.
func UsualSettings() Settings {
	usual := Draft{Port: 5432}.input().settings
	usual.TLSMode = "verify-full"
	return usual
}

// Secrets has those that somebody gives. What is nil stays as it is.
type Secrets struct{ Password, ClientKey, SSHKey, SSHKeyPassphrase, IdentityKey *config.Secret }

// Whole is a connection with who may use it.
type Whole struct {
	ID, Name string
	Settings Settings
	// These are whether it has the secret.
	HasPassword, HasClientKey, HasSSHKey, HasIdentityKey bool
	// Grants has the levels of people by their emails. Inactive has those of the people who are not active.
	Grants, Inactive map[string]access.Level
}

// All returns the connections for an administrator, whom the caller has checked.
func All(ctx context.Context, tx pgx.Tx) ([]Whole, error) {
	rows, _ := tx.Query(ctx, "SELECT "+recordColumns+" FROM plotgres.connections ORDER BY lower(name), id")
	records, err := pgx.CollectRows(rows, scanRecord)
	if err != nil {
		return nil, fmt.Errorf("list connections: %w", err)
	}
	all, places := make([]Whole, len(records)), map[string]int{}
	for i, c := range records {
		if c.SSHHost == "" {
			c.SSHPort = 0 // It means nothing then.
		}
		all[i] = Whole{ID: c.ID, Name: c.Name, Settings: c.settings, HasPassword: c.password != nil, HasClientKey: c.clientKey != nil, HasSSHKey: c.sshKey != nil,
			HasIdentityKey: c.identityKey != nil, Grants: map[string]access.Level{}, Inactive: map[string]access.Level{}}
		places[c.ID] = i
	}
	var (
		id, email string
		level     access.Level
		active    bool
	)
	rows, _ = tx.Query(ctx, "SELECT g.connection_id::text, u.email, g.access, u.active FROM plotgres.connection_grants g JOIN plotgres.users u ON u.id = g.user_id")
	if _, err := pgx.ForEachRow(rows, []any{&id, &email, &level, &active}, func() error {
		if active {
			all[places[id]].Grants[email] = level
		} else {
			all[places[id]].Inactive[email] = level
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("list grants: %w", err)
	}
	return all, nil
}

// Prepared is a connection that was checked.
type Prepared struct{ in input }

// Name and Settings are what is saved, in the canonical form.
func (p *Prepared) Name() string { return p.in.Name }

// Settings are those that will be saved.
func (p *Prepared) Settings() Settings {
	found := p.in.settings
	if found.SSHHost == "" {
		found.SSHPort = 0
	}
	return found
}

// Prepare checks a connection. It asks the metadata database, so it comes before a transaction, which must not need a second
// one.
func (s *Service) Prepare(ctx context.Context, name string, given Settings, secrets Secrets) (*Prepared, error) {
	in := input{Name: name, settings: given, Password: reveal(secrets.Password), ClientKey: reveal(secrets.ClientKey), SSHKey: reveal(secrets.SSHKey), IdentityKey: reveal(secrets.IdentityKey)}
	if passphrase := reveal(secrets.SSHKeyPassphrase); passphrase != nil {
		in.SSHKeyPassphrase = *passphrase
	}
	// Everything is given, so nothing is taken over from what is stored.
	in.FirstWeekday, in.AllowServerPrograms, in.ForbidStoredResults = &in.settings.FirstWeekday, &in.settings.AllowServerPrograms, &in.settings.ForbidStoredResults
	in.ForbidPublicLinks, in.ForbidValueSuggestions = &in.settings.ForbidPublicLinks, &in.settings.ForbidValueSuggestions
	first, programs, results, links, values := *in.FirstWeekday, *in.AllowServerPrograms, *in.ForbidStoredResults, *in.ForbidPublicLinks, *in.ForbidValueSuggestions
	in.FirstWeekday, in.AllowServerPrograms, in.ForbidStoredResults, in.ForbidPublicLinks, in.ForbidValueSuggestions = &first, &programs, &results, &links, &values
	if err := s.validate(ctx, &in); err != nil {
		return nil, err
	}
	return &Prepared{in}, nil
}

func reveal(given *config.Secret) *string {
	if given == nil {
		return nil
	}
	text := string(given.Reveal())
	return &text
}

// Put saves a connection for an administrator whom the caller has checked. id is empty for a new one. changed has the names of
// what is another one, also of a secret. The caller calls Forget once the transaction is done.
func (s *Service) Put(ctx context.Context, tx pgx.Tx, id string, p *Prepared) (saved string, changed []string, err error) {
	in := p.in
	if id == "" {
		if err := in.reusable(record{}); err != nil {
			return "", nil, err
		}
		if err := s.AllowPlace(ctx, in.place()); err != nil {
			return "", nil, err
		}
		c := record{Name: in.Name, settings: in.settings}
		if err := tx.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&c.ID); err != nil {
			return "", nil, fmt.Errorf("create a connection: %w", err)
		}
		if err := s.setSecrets(&c, in); err != nil {
			return "", nil, err
		}
		created, err := s.insert(ctx, tx, c, &in)
		return created.ID, nil, err
	}
	before, err := find(ctx, tx, id, "FOR UPDATE")
	if err != nil {
		return "", nil, err
	}
	if err := readIdentityKey(ctx, tx, &before); err != nil {
		return "", nil, err
	}
	// A secret that is the stored one is no change.
	for _, one := range []struct {
		given   **string
		stored  *secret.Encrypted
		was, is secret.Binding
	}{
		{&in.Password, before.password, before.binding(id), in.binding(id)},
		{&in.ClientKey, before.clientKey, before.clientKeyBinding(id), in.clientKeyBinding(id)},
		{&in.SSHKey, before.sshKey, before.tunnelSettings.binding(id), in.tunnelSettings.binding(id)},
		{&in.IdentityKey, before.identityKey, identityBinding(id), identityBinding(id)},
	} {
		if *one.given == nil || one.stored == nil || one.was != one.is {
			continue
		}
		if stored, err := s.keys.Decrypt(*one.stored, one.was); err == nil && bytes.Equal(stored.Reveal(), []byte(**one.given)) {
			*one.given = nil
		}
	}
	if in.Password == nil && in.ClientKey == nil && in.SSHKey == nil && in.IdentityKey == nil && in.Name == before.Name && reflect.DeepEqual(in.settings, before.settings) {
		return id, nil, nil
	}
	_, changes, err := s.replace(ctx, tx, id, in)
	for _, c := range changes {
		changed = append(changed, c.Field)
	}
	return id, changed, err
}

// Forget ends the queries of connections that changed.
func (s *Service) Forget(ids ...string) {
	for _, id := range ids {
		s.queries.CloseConnection(id)
	}
}

// Grant gives somebody a level on a connection, or takes it away if there is none. The caller has checked the administrator.
func Grant(ctx context.Context, tx pgx.Tx, connectionID, userID string, level *access.Level) error {
	if level != nil && !level.Valid() {
		return errInvalidAccess
	}
	return writeGrant(ctx, tx, connectionID, userID, level)
}
