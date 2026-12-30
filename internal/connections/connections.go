// Package connections owns the databases that Plotgres can query: their settings,
// their encrypted passwords and who may use them.
package connections

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/audit"
	"github.com/Sealos/plotgres/internal/config"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/secret"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	maxPasswordLength    = 1000
	maxCertificateLength = 200_000
	bytesPerMegabyte     = 1_000_000
)

// Service manages connections in the metadata database.
type Service struct {
	db           *pgxpool.Pool
	logger       *slog.Logger
	keys         *secret.Keyring
	queries      *query.Manager
	tests        *testLimiter
	checkSession access.CheckSession
	results      Results
	// helps is whether a language model is set up that helps with SQL. nil means never.
	helps func(context.Context) (bool, error)
	// saved wakes WatchRights.
	saved chan struct{}
	// checking is held by CheckRights.
	checking sync.Mutex
}

// UseSQLHelp sets how to know whether a language model is set up. It is asked only for connections that allow it.
func (s *Service) UseSQLHelp(helps func(context.Context) (bool, error)) { s.helps = helps }

// Results is told when the stored results of a connection must not be shown any more, in the
// transaction of the change. It is the Service of the package results.
type Results interface {
	ConnectionChanged(ctx context.Context, tx pgx.Tx, connectionID string) error
}

// New returns a Service. It tells queries and results when a connection changes.
func New(db *pgxpool.Pool, logger *slog.Logger, keys *secret.Keyring, queries *query.Manager,
	checkSession access.CheckSession, results Results) *Service {
	return &Service{db: db, logger: logger, keys: keys, queries: queries, tests: newTestLimiter(), checkSession: checkSession, results: results, saved: make(chan struct{}, 1)}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/connections", Access: server.SignedIn, WhileLooking: true, Handler: http.HandlerFunc(s.list)},
		{Method: http.MethodPost, Path: "/api/connections", Access: server.Administrator, Handler: http.HandlerFunc(s.create)},
		{Method: http.MethodPost, Path: "/api/connections/identity-setup", Access: server.Administrator, Handler: http.HandlerFunc(s.setUpIdentity)},
		{Method: http.MethodPost, Path: "/api/connections/ssh-host-key", Access: server.Administrator, Handler: http.HandlerFunc(s.readHostKey)},
		{Method: http.MethodPost, Path: "/api/connections/test", Access: server.Administrator, Handler: http.HandlerFunc(s.testUnsaved)},
		{Method: http.MethodGet, Path: "/api/connections/{id}", Access: server.SignedIn, Handler: http.HandlerFunc(s.get)},
		{Method: http.MethodPut, Path: "/api/connections/{id}", Access: server.Administrator, Handler: http.HandlerFunc(s.update)},
		{Method: http.MethodDelete, Path: "/api/connections/{id}", Access: server.Administrator, Handler: http.HandlerFunc(s.delete)},
		{Method: http.MethodPost, Path: "/api/connections/{id}/test", Access: server.Administrator, Handler: http.HandlerFunc(s.testSaved)},
		{Method: http.MethodPost, Path: "/api/connections/{id}/rights", Access: server.Administrator, Handler: http.HandlerFunc(s.lookAtRights)},
		{Method: http.MethodPut, Path: "/api/connections/{id}/rights/hidden", Access: server.Administrator, Handler: http.HandlerFunc(s.hideExcess)},
		{Method: http.MethodGet, Path: "/api/connections/{id}/grants", Access: server.Administrator, Handler: http.HandlerFunc(s.listGrants)},
		{Method: http.MethodPut, Path: "/api/connections/{id}/grants/{user_id}", Access: server.Administrator, Handler: http.HandlerFunc(s.setGrant)},
		{Method: http.MethodDelete, Path: "/api/connections/{id}/grants/{user_id}", Access: server.Administrator, Handler: http.HandlerFunc(s.deleteGrant)},
		// The same from the other side: everything that one user may use.
		{Method: http.MethodGet, Path: "/api/users/{id}/connections", Access: server.Administrator, Handler: http.HandlerFunc(s.listOfUser)},
	}
}

// settings are what an administrator chooses, except for the password.
type settings struct {
	Host                    string         `json:"host"`
	Port                    int            `json:"port"`
	Database                string         `json:"database"`
	Username                string         `json:"username"`
	TLSMode                 pgdial.TLSMode `json:"tls_mode"`
	CACertificate           string         `json:"ca_certificate"`
	MaxConnections          int            `json:"max_connections"`
	StatementTimeoutSeconds int            `json:"statement_timeout_seconds"`
	RowLimit                int            `json:"row_limit"`
	ByteLimitMegabytes      int            `json:"byte_limit_megabytes"`
	TimeZone                string         `json:"time_zone"`
	FirstWeekday            string         `json:"first_weekday"`
	DefaultAccess           access.Level   `json:"default_access"`
	ExposeUserIdentity      bool           `json:"expose_user_identity"`
	ForbidStoredResults     bool           `json:"forbid_stored_results"`
	ForbidPublicLinks       bool           `json:"forbid_public_links"`
	// ForbidValueSuggestions keeps values of the data out of the suggestions of the SQL editor.
	ForbidValueSuggestions bool `json:"forbid_value_suggestions"`
	// AllowSQLHelp lets the schema go to the language model that helps with SQL.
	AllowSQLHelp bool `json:"allow_sql_help"`
	// AllowServerPrograms accepts a role that can take over the database server.
	AllowServerPrograms bool `json:"allow_server_programs"`
	// ClientCertificate is empty if the server does not ask for one. There is a key if there is a certificate.
	ClientCertificate string `json:"client_certificate"`
	tunnelSettings
}

const settingsColumns = `host, port, database, username, tls_mode, ca_certificate, max_connections,
	statement_timeout_seconds, row_limit, byte_limit_megabytes, time_zone, first_weekday, default_access, expose_user_identity,
	forbid_stored_results, forbid_public_links, allow_server_programs, forbid_value_suggestions, allow_sql_help, client_certificate,
	ssh_host, ssh_port, ssh_username, ssh_host_key`

// fields are in the order of settingsColumns.
func (c *settings) fields() []any {
	return []any{&c.Host, &c.Port, &c.Database, &c.Username, &c.TLSMode, &c.CACertificate, &c.MaxConnections,
		&c.StatementTimeoutSeconds, &c.RowLimit, &c.ByteLimitMegabytes, &c.TimeZone, &c.FirstWeekday, &c.DefaultAccess, &c.ExposeUserIdentity,
		&c.ForbidStoredResults, &c.ForbidPublicLinks, &c.AllowServerPrograms, &c.ForbidValueSuggestions, &c.AllowSQLHelp, &c.ClientCertificate,
		&c.SSHHost, &c.SSHPort, &c.SSHUsername, &c.SSHHostKey}
}

// source is what decides which data a query reads, besides who runs it.
func (c settings) source() any {
	return []any{c.binding(""), c.Database, c.TimeZone, c.FirstWeekday, c.ExposeUserIdentity}
}

// databaseUser is whose rights were looked at.
func (c settings) databaseUser() [3]string { return [3]string{c.place(), c.Database, c.Username} }

// input is a connection as an administrator sends it.
type input struct {
	Name string `json:"name"`
	settings
	// These hide those of the settings, to know whether they were sent: tabs that are older
	// than one leave it out. See complete.
	FirstWeekday           *string `json:"first_weekday"`
	AllowServerPrograms    *bool   `json:"allow_server_programs"`
	ForbidStoredResults    *bool   `json:"forbid_stored_results"`
	ForbidPublicLinks      *bool   `json:"forbid_public_links"`
	ForbidValueSuggestions *bool   `json:"forbid_value_suggestions"`
	AllowSQLHelp           *bool   `json:"allow_sql_help"`
	// Password is nil to keep the stored one, and empty for none.
	Password *string `json:"password"`
	// IdentityKey is nil to keep the stored one, and empty for none. Without ExposeUserIdentity there is none.
	IdentityKey *string `json:"identity_key"`
	// SignUserIdentity says that the client counts on a key, sent or stored. It can be left out.
	SignUserIdentity *bool `json:"sign_user_identity"`
	// ClientKey is nil to keep the stored one. Without a certificate there is none.
	ClientKey *string `json:"client_key"`
	// SSHKey is nil to keep the stored one. Its passphrase is used once and never stored.
	SSHKey           *string `json:"ssh_key"`
	SSHKeyPassphrase string  `json:"ssh_key_passphrase"`
}

// complete takes over from the stored settings what the client did not send.
func (in *input) complete(stored settings) {
	in.settings.FirstWeekday = cmp.Or(stored.FirstWeekday, "monday")
	if in.FirstWeekday != nil {
		in.settings.FirstWeekday = *in.FirstWeekday
	}
	in.settings.AllowServerPrograms = stored.AllowServerPrograms
	if in.AllowServerPrograms != nil {
		in.settings.AllowServerPrograms = *in.AllowServerPrograms
	}
	in.settings.ForbidStoredResults = stored.ForbidStoredResults
	if in.ForbidStoredResults != nil {
		in.settings.ForbidStoredResults = *in.ForbidStoredResults
	}
	in.settings.ForbidPublicLinks = stored.ForbidPublicLinks
	if in.ForbidPublicLinks != nil {
		in.settings.ForbidPublicLinks = *in.ForbidPublicLinks
	}
	in.settings.ForbidValueSuggestions = stored.ForbidValueSuggestions
	if in.ForbidValueSuggestions != nil {
		in.settings.ForbidValueSuggestions = *in.ForbidValueSuggestions
	}
	in.settings.AllowSQLHelp = stored.AllowSQLHelp
	if in.AllowSQLHelp != nil {
		in.settings.AllowSQLHelp = *in.AllowSQLHelp
	}
}

// record is a connection as it is stored.
type record struct {
	ID   string
	Name string
	settings
	password  *secret.Encrypted
	clientKey *secret.Encrypted
	sshKey    *secret.Encrypted
	created   time.Time
	updated   time.Time
	// identityKeyID names the identity key, and identityKey is that key. Without one, they are empty.
	identityKeyID string
	identityKey   *secret.Encrypted
}

const (
	writtenColumns = "id, name, password_ciphertext, key_id, client_key_ciphertext, client_key_key_id, ssh_key_ciphertext, ssh_key_key_id, " + settingsColumns
	recordColumns  = "created_at, updated_at, " + identityKeyColumns + ", " + writtenColumns
)

// written are the values of writtenColumns.
func (c *record) written() []any {
	values := []any{c.ID, c.Name}
	for _, encrypted := range []*secret.Encrypted{c.password, c.clientKey, c.sshKey} {
		if encrypted == nil {
			values = append(values, nil, nil)
		} else {
			values = append(values, encrypted.Ciphertext, encrypted.KeyID)
		}
	}
	return append(values, c.fields()...)
}

// placeholders are the parameters of written.
var placeholders = func() string {
	list := make([]string, strings.Count(writtenColumns, ",")+1)
	for i := range list {
		list[i] = fmt.Sprintf("$%d", i+1)
	}
	return strings.Join(list, ", ")
}()

func scanRecord(row pgx.CollectableRow) (record, error) {
	var c record
	var identity identityKeyRow
	targets := append(append([]any{&c.created, &c.updated}, identity.targets()...), &c.ID, &c.Name)
	stored := []struct {
		into       **secret.Encrypted
		ciphertext []byte
		keyID      *string
	}{{into: &c.password}, {into: &c.clientKey}, {into: &c.sshKey}}
	for i := range stored {
		targets = append(targets, &stored[i].ciphertext, &stored[i].keyID)
	}
	err := row.Scan(append(targets, c.fields()...)...)
	identity.into(&c)
	for _, s := range stored {
		if s.keyID != nil {
			*s.into = &secret.Encrypted{KeyID: *s.keyID, Ciphertext: s.ciphertext}
		}
	}
	return c, err
}

func find(ctx context.Context, db access.DB, id, lock string) (record, error) {
	rows, _ := db.Query(ctx, "SELECT "+recordColumns+" FROM plotgres.connections WHERE id = $1 "+lock, id)
	c, err := pgx.CollectExactlyOneRow(rows, scanRecord)
	return c, notFoundOr(err, "find connection")
}

func notFoundOr(err error, action string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return access.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("%s: %w", action, err)
	}
	return nil
}

// binding is what the password of a connection is encrypted with. Changing it
// needs the password again.
func (c settings) binding(id string) secret.Binding {
	return secret.Binding{
		ConnectionID: id, Host: c.Host, Port: uint16(c.Port), Username: c.Username, //nolint:gosec // Validated.
		TLSMode: string(c.TLSMode), CACertificate: c.CACertificate, Through: c.through(),
	}
}

// clientKeyBinding is what the client key is encrypted with. It also has where it is used, so
// that the rule is the same for every secret.
func (c settings) clientKeyBinding(id string) secret.Binding {
	binding := c.binding(id)
	binding.Kind, binding.ClientCertificate = "client key", c.ClientCertificate
	return binding
}

// secrets are what is stored encrypted.
type secrets struct{ password, clientKey, sshKey config.Secret }

func (c settings) target(s secrets) pgdial.Target {
	return pgdial.Target{
		Host: c.Host, Port: uint16(c.Port), Database: c.Database, Username: c.Username, Password: s.password, //nolint:gosec // Validated.
		TLSMode: c.TLSMode, CACertificate: c.CACertificate, ClientCertificate: c.ClientCertificate, ClientKey: s.clientKey,
		Tunnel: c.tunnel(s.sshKey),
	}
}

func (c settings) connection(id string, s secrets) query.Connection {
	return query.Connection{
		ID:                  id,
		Target:              c.target(s),
		MaxConnections:      c.MaxConnections,
		StatementTimeout:    time.Duration(c.StatementTimeoutSeconds) * time.Second,
		RowLimit:            int64(c.RowLimit),
		ByteLimit:           int64(c.ByteLimitMegabytes) * bytesPerMegabyte,
		TimeZone:            c.TimeZone,
		ExposeUserIdentity:  c.ExposeUserIdentity,
		AllowServerPrograms: c.AllowServerPrograms,
	}
}

// secretsFor returns the secrets of a request, and the stored ones for those that it does not
// send but needs. Without a request, in has only the settings of c.
func (s *Service) secretsFor(c record, in input) (found secrets, err error) {
	if in.ClientCertificate == "" {
		c.clientKey = nil
	}
	if in.SSHHost == "" {
		c.sshKey = nil
	}
	if found.password, err = s.reveal(in.Password, c.password, c.binding(c.ID), errPasswordUnreadable); err != nil {
		return found, err
	}
	if found.clientKey, err = s.reveal(in.ClientKey, c.clientKey, c.clientKeyBinding(c.ID), errClientKeyUnreadable); err != nil {
		return found, err
	}
	found.sshKey, err = s.reveal(in.SSHKey, c.sshKey, c.tunnelSettings.binding(c.ID), errSSHKeyUnreadable)
	return found, err
}

func (s *Service) reveal(sent *string, stored *secret.Encrypted, binding secret.Binding, unreadable error) (config.Secret, error) {
	if sent != nil {
		return config.NewSecret([]byte(*sent)), nil
	}
	if stored == nil {
		return config.Secret{}, nil
	}
	value, err := s.keys.Decrypt(*stored, binding)
	if err != nil {
		return config.Secret{}, errors.Join(unreadable, err)
	}
	return value, nil
}

// Load returns a connection that is ready to run queries, or access.ErrNotFound.
// The caller checks the access of the user.
func (s *Service) Load(ctx context.Context, id string) (query.Connection, error) {
	batch := &pgx.Batch{}
	load := s.QueueLoad(batch, id)
	if err := s.db.SendBatch(ctx, batch).Close(); err != nil {
		return query.Connection{}, fmt.Errorf("find connection: %w", err)
	}
	return load(ctx)
}

// QueueLoad is Load in a batch. The function that it returns is for after the batch.
func (s *Service) QueueLoad(batch *pgx.Batch, id string) func(context.Context) (query.Connection, error) {
	var found []record
	batch.Queue("SELECT "+recordColumns+" FROM plotgres.connections WHERE id = $1", id).Query(func(rows pgx.Rows) (err error) {
		found, err = pgx.CollectRows(rows, scanRecord)
		return err
	})
	return func(ctx context.Context) (query.Connection, error) {
		if len(found) == 0 {
			return query.Connection{}, access.ErrNotFound
		}
		return s.ready(ctx, found[0])
	}
}

func (s *Service) ready(ctx context.Context, c record) (query.Connection, error) {
	found, err := s.secretsFor(c, input{settings: c.settings})
	if err != nil {
		s.logger.LogAttrs(ctx, slog.LevelError, "secret of a connection unreadable", append(server.RequestAttrs(ctx),
			slog.String("connection_id", c.ID), slog.Any("error", err))...)
		return query.Connection{}, err
	}
	connection := c.connection(c.ID, found)
	if connection.IdentityKey, err = s.identityKeyFor(c, &input{settings: c.settings}); err != nil {
		s.logger.LogAttrs(ctx, slog.LevelError, "identity key unreadable", append(server.RequestAttrs(ctx),
			slog.String("connection_id", c.ID), slog.Any("error", err))...)
		return query.Connection{}, err
	}
	return connection, nil
}

// validate also puts the input in its canonical form.
func (s *Service) validate(ctx context.Context, in *input) error {
	in.Name = strings.TrimSpace(in.Name)
	if err := server.CheckLine("name", in.Name, 1, 100); err != nil {
		return err
	}
	return s.validateSettings(ctx, in)
}

func (s *Service) validateSettings(ctx context.Context, in *input) error {
	for _, number := range []struct {
		field        string
		value, least int
		most         int
	}{
		{"port", in.Port, 1, 65535},
		{"max_connections", in.MaxConnections, 1, 100},
		{"statement_timeout_seconds", in.StatementTimeoutSeconds, 1, 86400},
		{"row_limit", in.RowLimit, 1, 500_000},
		{"byte_limit_megabytes", in.ByteLimitMegabytes, 1, 1000},
	} {
		if err := server.CheckNumber(number.field, number.value, number.least, number.most); err != nil {
			return err
		}
	}
	password, clientKey := valueOf(in.Password), valueOf(in.ClientKey)
	if err := errors.Join(
		server.CheckText("password", password, 0, maxPasswordLength),
		server.CheckText("ca_certificate", in.CACertificate, 0, maxCertificateLength),
		server.CheckText("client_certificate", in.ClientCertificate, 0, maxCertificateLength),
		server.CheckText("client_key", clientKey, 0, maxCertificateLength),
		checkIdentifier("database", in.Database),
		checkIdentifier("username", in.Username),
		in.checkIdentityKey(),
	); err != nil {
		return err
	}
	if !in.DefaultAccess.Valid() {
		return errInvalidAccess
	}
	if err := in.normalize(); err != nil {
		return err
	}
	target := in.target(secrets{password: config.NewSecret([]byte(password)), clientKey: config.NewSecret([]byte(clientKey)), sshKey: config.NewSecret([]byte(valueOf(in.SSHKey)))})
	if in.SSHKey == nil { // The same for this one. The rest of the tunnel is checked with its key.
		target.Tunnel = pgdial.Tunnel{}
	}
	if target.ClientCertificate != "" && in.ClientKey == nil {
		// The stored key fits, or reusable refuses it.
		if target.TLSMode == pgdial.TLSDisable {
			return errClientCertificateNeedsTLS
		}
		if _, err := pgdial.ParseClientCertificate(target.ClientCertificate); err != nil {
			return failure(err)
		}
		target.ClientCertificate = ""
	}
	if err := target.Validate(); err != nil {
		return failure(err)
	}
	if first := in.FirstWeekday; first != nil && !slices.Contains([]string{"monday", "saturday", "sunday"}, *first) {
		return errInvalidFirstWeekday
	}
	return s.checkTimeZone(ctx, in.TimeZone)
}

func valueOf(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

// checkIdentifier counts bytes, as PostgreSQL does. It cuts longer names, which
// would then mean another role or database.
func checkIdentifier(field, value string) error {
	const most = 63
	if len(value) > most {
		return server.Invalid("invalid_"+field, fmt.Sprintf("The %s can have at most %d bytes.", field, most))
	}
	return server.CheckText(field, value, 1, most)
}

// checkTimeZone asks PostgreSQL, because its list and its rules are the ones that
// count.
func (s *Service) checkTimeZone(ctx context.Context, name string) error {
	if name == "" || server.CheckLine("time_zone", name, 1, 100) != nil {
		return errInvalidTimeZone
	}
	_, err := s.db.Exec(ctx, "SELECT set_config('TimeZone', $1, true)", name)
	if invalid := new(pgconn.PgError); errors.As(err, &invalid) {
		return errInvalidTimeZone
	}
	if err != nil {
		return fmt.Errorf("check the time zone: %w", err)
	}
	return nil
}

// Summary is what everyone who may use a connection sees.
type Summary struct {
	ID     string       `json:"id"`
	Name   string       `json:"name"`
	Access access.Level `json:"access"`
}

// details are for administrators only.
type details struct {
	settings
	HasPassword bool      `json:"has_password"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// ClientCertificateExpiresAt is null without a client certificate.
	ClientCertificateExpiresAt *time.Time `json:"client_certificate_expires_at"`
	// SSHHostKeyFingerprint is empty without a tunnel.
	SSHHostKeyFingerprint string `json:"ssh_host_key_fingerprint"`
	// IdentityKeyID names the key with which the database checks who runs a query. It is empty if there is none.
	IdentityKeyID string `json:"identity_key_id"`
	// RightsCheck is not in the answer to a change.
	RightsCheck *rightsCheck `json:"rights_check,omitempty"`
}

type body struct {
	Summary
	// SQLHelp is there if this person can get help with SQL on it.
	SQLHelp bool `json:"sql_help,omitempty"`
	*details
}

// addHelp says on which of these connections the user can get help with SQL.
func (s *Service) addHelp(ctx context.Context, records []record, bodies []body) error {
	asked, on := s.helps == nil, false
	for i, c := range records {
		if !c.AllowSQLHelp || !bodies[i].Access.Allows(access.SQL) {
			continue
		}
		if !asked {
			var err error
			if on, err = s.helps(ctx); err != nil {
				return err
			}
			asked = true
		}
		bodies[i].SQLHelp = on
	}
	return nil
}

func describe(user server.User, c record, level access.Level) body {
	b := body{Summary: Summary{c.ID, c.Name, level}}
	if user.Role == server.RoleAdministrator {
		b.details = &details{settings: c.settings, HasPassword: c.password != nil, IdentityKeyID: c.identityKeyID, CreatedAt: c.created, UpdatedAt: c.updated}
		if certificate, err := pgdial.ParseClientCertificate(c.ClientCertificate); err == nil {
			b.ClientCertificateExpiresAt = &certificate.NotAfter
		}
		b.SSHHostKeyFingerprint = pgdial.HostKeyFingerprint(c.SSHHostKey)
	}
	return b
}

// List returns the connections that a user may know about, without their settings.
func (s *Service) List(ctx context.Context, user server.User) ([]Summary, error) {
	levels, err := access.All(ctx, s.db, user)
	if err != nil {
		return nil, err
	}
	rows, _ := s.db.Query(ctx, "SELECT id::text, name FROM plotgres.connections WHERE id = ANY ($1) ORDER BY lower(name), id", levels.Allowing(access.View))
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (c Summary, err error) {
		err = row.Scan(&c.ID, &c.Name)
		c.Access = levels.Of(c.ID)
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("list connections: %w", err)
	}
	return found, nil
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	levels, err := access.All(ctx, s.db, user)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows, _ := s.db.Query(ctx, "SELECT "+recordColumns+" FROM plotgres.connections WHERE id = ANY ($1) ORDER BY lower(name), id",
		levels.Allowing(access.View))
	records, err := pgx.CollectRows(rows, scanRecord)
	if err != nil {
		s.fail(w, r, fmt.Errorf("list connections: %w", err))
		return
	}
	bodies := make([]body, len(records))
	for i, c := range records {
		bodies[i] = describe(user, c, levels.Of(c.ID))
	}
	if err := errors.Join(s.addHelp(ctx, records, bodies), s.addRights(ctx, bodies)); err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, struct {
		Connections []body `json:"connections"`
	}{bodies})
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	c, level, err := func() (c record, level access.Level, err error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return c, level, err
		}
		if level, err = access.On(ctx, s.db, user, id); err != nil {
			return c, level, err
		}
		if err = level.Check(access.View); err != nil {
			return c, level, err
		}
		c, err = find(ctx, s.db, id, "")
		return c, level, err
	}()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	bodies := []body{describe(user, c, level)}
	if err := errors.Join(s.addHelp(ctx, []record{c}, bodies), s.addRights(ctx, bodies)); err != nil {
		s.fail(w, r, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, bodies[0])
}

// asAdministrator runs a change, unless the user lost the role or the session after
// the request was accepted.
func (s *Service) asAdministrator(r *http.Request, change func(tx pgx.Tx) error) error {
	return s.checkSession.AsAdministrator(r, s.db, change)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	var in input
	if !server.ReadJSON(w, r, &in) {
		return
	}
	in.complete(settings{})
	ctx := r.Context()
	if err := s.validate(ctx, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := in.reusable(record{}); err != nil {
		s.fail(w, r, err)
		return
	}
	if !s.tests.allowSaving(server.CurrentUser(ctx).ID, in.place()) {
		s.fail(w, r, errTooManyTests)
		return
	}
	var created record
	err := s.asAdministrator(r, func(tx pgx.Tx) error {
		// The password is encrypted with the identifier, so that comes first.
		var id string
		if err := tx.QueryRow(ctx, "SELECT gen_random_uuid()").Scan(&id); err != nil {
			return err
		}
		c := record{ID: id, Name: in.Name, settings: in.settings}
		if err := s.setSecrets(&c, in); err != nil {
			return err
		}
		var err error
		created, err = s.insert(ctx, tx, c, &in)
		return err
	})
	if err != nil {
		s.fail(w, r, fmt.Errorf("create connection: %w", err))
		return
	}
	s.wakeRights()
	s.info(r, "connection created", slog.String("connection_id", created.ID))
	server.WriteJSON(w, http.StatusCreated, describe(server.CurrentUser(ctx), created, access.SQL))
}

// write runs a statement whose parameters are the columns of c.
func (s *Service) write(ctx context.Context, tx pgx.Tx, c record, written *record, sql string) error {
	rows, _ := tx.Query(ctx, sql+" RETURNING "+recordColumns, c.written()...)
	var err error
	*written, err = pgx.CollectExactlyOneRow(rows, scanRecord)
	return err
}

// setSecrets encrypts what the request sends for the settings that c has now. What it does not
// send stays, see reusable, and is encrypted again if the encryption key was replaced.
func (s *Service) setSecrets(c *record, in input) (err error) {
	if c.password, err = s.protect(in.Password, c.password, c.binding(c.ID), errPasswordUnreadable); err != nil {
		return err
	}
	if c.ClientCertificate == "" {
		c.clientKey = nil
	} else if c.clientKey, err = s.protect(in.ClientKey, c.clientKey, c.clientKeyBinding(c.ID), errClientKeyUnreadable); err != nil {
		return err
	}
	if c.SSHHost == "" {
		c.sshKey = nil
		return nil
	}
	c.sshKey, err = s.protect(in.SSHKey, c.sshKey, c.tunnelSettings.binding(c.ID), errSSHKeyUnreadable)
	return err
}

func (s *Service) protect(sent *string, stored *secret.Encrypted, binding secret.Binding, unreadable error) (*secret.Encrypted, error) {
	if sent == nil && (stored == nil || !s.keys.Outdated(*stored)) {
		return stored, nil
	}
	value, err := s.reveal(sent, stored, binding, unreadable)
	if err != nil || len(value.Reveal()) == 0 {
		return nil, err
	}
	encrypted := s.keys.Encrypt(value, binding)
	return &encrypted, nil
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	var in input
	if !server.ReadJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	updated, err := func() (updated record, err error) {
		id, err := access.PathID(r, "id")
		if err != nil {
			return updated, err
		}
		if err := s.validate(ctx, &in); err != nil {
			return updated, err
		}
		err = s.asAdministrator(r, func(tx pgx.Tx) (err error) {
			updated, _, err = s.replace(ctx, tx, id, in)
			return err
		})
		return updated, err
	}()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.Forget(updated.ID)
	s.info(r, "connection updated", slog.String("connection_id", updated.ID))
	server.WriteJSON(w, http.StatusOK, describe(server.CurrentUser(ctx), updated, access.SQL))
}

// replace writes a valid input over a connection, and returns what changed, for an administrator who was checked. The caller
// closes its queries once the transaction is done.
func (s *Service) replace(ctx context.Context, tx pgx.Tx, id string, in input) (updated record, changes []audit.Change, err error) {
	c, err := find(ctx, tx, id, "FOR UPDATE")
	if err != nil {
		return updated, nil, err
	}
	if err := readIdentityKey(ctx, tx, &c); err != nil {
		return updated, nil, err
	}
	if err := in.reusable(c); err != nil {
		return updated, nil, err
	}
	if c.place() != in.place() && !s.tests.allowSaving(server.CurrentUser(ctx).ID, in.place()) {
		return updated, nil, errTooManyTests
	}
	in.complete(c.settings)
	before := c
	c.Name, c.settings = in.Name, in.settings
	if err := s.setSecrets(&c, in); err != nil {
		return updated, nil, err
	}
	if err := s.saveIdentityKey(ctx, tx, c, &in); err != nil {
		return updated, nil, err
	}
	err = s.write(ctx, tx, c, &updated, "UPDATE plotgres.connections SET (updated_at, rights_due_at, "+writtenColumns+") = (now(), now(), "+placeholders+") WHERE id = $1")
	if err != nil {
		return updated, nil, fmt.Errorf("update connection: %w", err)
	}
	if err := in.checkSigning(updated.identityKeyID); err != nil {
		return updated, nil, err
	}
	if before.databaseUser() != updated.databaseUser() {
		if err := forgetExcess(ctx, tx, updated.ID); err != nil {
			return updated, nil, err
		}
	}
	if err := s.forgetResults(ctx, tx, before, updated); err != nil {
		return updated, nil, err
	}
	changes = append(changesOf(before, updated, in), identityChanges(before, updated)...)
	if len(changes) == 0 {
		return updated, nil, nil
	}
	return updated, changes, recordEvent(ctx, tx, audit.ConnectionChanged, updated, changes...)
}

// forgetResults deletes what is stored if the connection can lead to other data now, or if
// nothing may be stored any more.
func (s *Service) forgetResults(ctx context.Context, tx pgx.Tx, before, after record) error {
	if !reflect.DeepEqual(before.source(), after.source()) {
		if _, err := tx.Exec(ctx, "UPDATE plotgres.connections SET source_version = source_version + 1 WHERE id = $1", after.ID); err != nil {
			return fmt.Errorf("count the changes of a connection: %w", err)
		}
	} else if before.ForbidStoredResults || !after.ForbidStoredResults {
		return nil
	}
	return s.results.ConnectionChanged(ctx, tx, after.ID)
}

func recordEvent(ctx context.Context, tx pgx.Tx, action audit.Action, c record, changes ...audit.Change) error {
	return audit.Record(ctx, tx, audit.Event{
		Action: action, Actor: audit.CurrentUser(ctx), Target: audit.Connection(c.ID, c.Name), Changes: changes,
	})
}

// changesOf names the fields that changed. Of the values it has only those that decide
// what people may do: the others say where the data is, and the password must never be
// recorded.
func changesOf(before, after record, in input) []audit.Change {
	var changes []audit.Change
	if before.Name != after.Name {
		changes = append(changes, audit.Change{Field: "name"})
	}
	old, current := before.fields(), after.fields()
	for i, field := range strings.Split(settingsColumns, ",") {
		switch field = strings.TrimSpace(field); {
		case reflect.DeepEqual(old[i], current[i]):
		case field == "default_access":
			changes = append(changes, audit.Changed(field, string(before.DefaultAccess), string(after.DefaultAccess)))
		case field == "forbid_public_links":
			changes = append(changes, audit.Changed(field, strconv.FormatBool(before.ForbidPublicLinks), strconv.FormatBool(after.ForbidPublicLinks)))
		case field == "forbid_value_suggestions":
			changes = append(changes, audit.Changed(field, strconv.FormatBool(before.ForbidValueSuggestions), strconv.FormatBool(after.ForbidValueSuggestions)))
		case field == "allow_sql_help":
			changes = append(changes, audit.Changed(field, strconv.FormatBool(before.AllowSQLHelp), strconv.FormatBool(after.AllowSQLHelp)))
		case field == "allow_server_programs":
			changes = append(changes, audit.Changed(field, strconv.FormatBool(before.AllowServerPrograms), strconv.FormatBool(after.AllowServerPrograms)))
		default:
			changes = append(changes, audit.Change{Field: field})
		}
	}
	// Not compared with the old one, which only the data server needs to know.
	if password := in.Password; password != nil && (*password != "" || before.password != nil) {
		changes = append(changes, audit.Change{Field: "password"})
	}
	if after.clientKey != nil && in.ClientKey != nil {
		changes = append(changes, audit.Change{Field: "client_key"})
	}
	if after.sshKey != nil && in.SSHKey != nil {
		changes = append(changes, audit.Change{Field: "ssh_key"})
	}
	return changes
}

// reusable refuses to use a stored secret with other settings, which could send it to
// someone else's server. c is empty for a connection that is not stored yet.
func (in input) reusable(c record) error {
	if in.SSHKey == nil && in.SSHHost != "" && (c.sshKey == nil || c.tunnelSettings.binding(c.ID) != in.tunnelSettings.binding(c.ID)) {
		return errSSHKeyRequired
	}
	if in.Password == nil && c.password != nil && c.binding(c.ID) != in.binding(c.ID) {
		return errPasswordRequired
	}
	if in.ClientKey == nil && in.ClientCertificate != "" &&
		(c.clientKey == nil || c.clientKeyBinding(c.ID) != in.clientKeyBinding(c.ID)) {
		return errClientKeyRequired
	}
	return nil
}

func (s *Service) delete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := access.PathID(r, "id")
	if err == nil {
		err = s.asAdministrator(r, func(tx pgx.Tx) error {
			// The lock keeps new questions out until the end.
			c, err := find(ctx, tx, id, "FOR UPDATE")
			if err != nil {
				return err
			}
			if err := readIdentityKey(ctx, tx, &c); err != nil {
				return err
			}
			var questions, archived int
			if err := tx.QueryRow(ctx, "SELECT count(*), count(archived_at) FROM plotgres.questions WHERE connection_id = $1", id).Scan(&questions, &archived); err != nil {
				return fmt.Errorf("count questions: %w", err)
			}
			if questions > 0 {
				return inUse(questions-archived, archived)
			}
			if _, err := tx.Exec(ctx, "DELETE FROM plotgres.connections WHERE id = $1", id); err != nil {
				return fmt.Errorf("delete connection: %w", err)
			}
			return recordEvent(ctx, tx, audit.ConnectionDeleted, c, identityChanges(c, record{})...)
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.queries.CloseConnection(id)
	s.info(r, "connection deleted", slog.String("connection_id", id))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) fail(w http.ResponseWriter, r *http.Request, err error) {
	server.WriteFailure(w, r, s.logger, err)
}

// info records what an administrator did.
func (s *Service) info(r *http.Request, event string, attrs ...slog.Attr) {
	s.logger.LogAttrs(r.Context(), slog.LevelInfo, event, slices.Concat(server.RequestAttrs(r.Context()),
		[]slog.Attr{slog.String("actor_id", server.CurrentUser(r.Context()).ID)}, attrs)...)
}
