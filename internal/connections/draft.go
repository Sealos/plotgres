package connections

import (
	"cmp"
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/server"
)

// Draft is a connection that something else than a person describes. It has the usual limits, no password, and nobody but
// administrators may use it.
type Draft struct {
	Name     string
	Host     string
	Port     int
	Database string
	Username string
	TLSMode  pgdial.TLSMode
	// TimeZone and FirstWeekday are the usual ones if they are empty.
	TimeZone     string
	FirstWeekday string
}

func (d Draft) input() input {
	in := input{Name: d.Name, settings: settings{
		Host: d.Host, Port: d.Port, Database: d.Database, Username: d.Username, TLSMode: d.TLSMode,
		// As in the form of the web app, see web/src/screens/connection.ts.
		MaxConnections: 5, StatementTimeoutSeconds: 60, RowLimit: 10_000, ByteLimitMegabytes: 50, TimeZone: cmp.Or(d.TimeZone, "UTC"), DefaultAccess: access.None,
	}}
	if d.FirstWeekday != "" {
		in.FirstWeekday = &d.FirstWeekday
	}
	in.complete(settings{})
	return in
}

// CheckDraft reports what is wrong with a draft.
func (s *Service) CheckDraft(ctx context.Context, d Draft) error {
	in := d.input()
	return s.validate(ctx, &in)
}

// AllowPlace counts a host and a port, with which an administrator can learn something about the network, for the limit of
// the tests of connections.
func (s *Service) AllowPlace(ctx context.Context, place string) error {
	if !s.tests.allowSaving(server.CurrentUser(ctx).ID, place) {
		return errTooManyTests
	}
	return nil
}

// CreateDraft saves a draft within a larger change of an administrator, and returns its identifier. The draft was checked.
func (s *Service) CreateDraft(ctx context.Context, tx pgx.Tx, d Draft) (string, error) {
	in := d.input()
	c := record{Name: in.Name, settings: in.settings}
	if err := tx.QueryRow(ctx, "SELECT gen_random_uuid()").Scan(&c.ID); err != nil {
		return "", err
	}
	created, err := s.insert(ctx, tx, c)
	if err != nil {
		return "", fmt.Errorf("create a connection: %w", err)
	}
	return created.ID, nil
}

// insert writes a new connection, and records that.
func (s *Service) insert(ctx context.Context, tx pgx.Tx, c record) (created record, err error) {
	err = s.write(ctx, tx, c, &created, `INSERT INTO plotgres.connections (id, name, password_ciphertext, key_id, `+settingsColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22)`)
	if err != nil {
		return created, err
	}
	everyone := string(created.DefaultAccess)
	changes := []audit.Change{{Field: "default_access", New: &everyone}}
	if created.AllowServerPrograms {
		allowed := "true"
		changes = append(changes, audit.Change{Field: "allow_server_programs", New: &allowed})
	}
	return created, recordEvent(ctx, tx, audit.ConnectionCreated, created, changes...)
}
