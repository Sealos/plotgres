// Package store owns the metadata database: its connection pool and its schema.
package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/sockets"
	"github.com/Sealos/plotgres/internal/store/schema"
)

const (
	connectTimeout = 5 * time.Second
	minimumVersion = 140000

	// ConnectionsInURL is the parameter of the database URL with which pgx takes the number of connections.
	ConnectionsInURL = "pool_max_conns"
	// defaultConnections does not depend on the number of processors, as that of pgx does: these connections mostly
	// wait for the network, and a server with one processor would get four.
	defaultConnections = 20
	// idleInURL is the parameter with which pgx takes how long a connection stays that nobody needs.
	idleInURL = "pool_max_conn_idle_time"
	// defaultIdle is shorter than that of pgx, which is 30 minutes. A connection takes about 8 MB of the server of
	// PostgreSQL once it has its plans, and most are only needed while many people come at once.
	defaultIdle = 5 * time.Minute
	// pingInURL is the parameter with which pgx takes how long a connection that was idle for a second may take to answer.
	pingInURL = "pool_ping_timeout"
	// defaultPing is for connections that a router forgot while they were idle. pgx itself would wait until the operating
	// system gives up, which takes minutes.
	defaultPing = 3 * time.Second
)

// Options are about the pool of connections.
type Options struct {
	// Connections is how many it has at most. With 0, the URL can say it.
	Connections int32
	// CanBeSuspended is for a host that stops the program between requests. Then nobody knows how long a connection was
	// idle, so each is tried before it is used.
	CanBeSuspended bool
}

// Store gives access to the metadata database.
type Store struct {
	pool   *pgxpool.Pool
	schema string

	mu   sync.Mutex
	open map[*pgx.Conn]bool // Those of the pool, for Abandon.
}

// Open prepares the connection pool. It does not connect yet: call Migrate
// before using the store.
//
// The metadata is in the schema with the given name. SQL on the pool calls it plotgres
// all the same, see [schema.Use].
//
// The options can be left out.
func Open(ctx context.Context, databaseURL, schemaName string, options ...Options) (*Store, error) {
	var o Options
	if len(options) > 0 {
		o = options[0]
	}
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		// The parser's own message can quote the URL.
		return nil, errors.New("the metadata database URL is not valid")
	}
	if o.Connections > 0 {
		cfg.MaxConns = o.Connections
	} else if !NamesConnections(databaseURL) {
		cfg.MaxConns = defaultConnections
	}
	if !names(databaseURL, idleInURL) {
		cfg.MaxConnIdleTime = defaultIdle
	}
	if !names(databaseURL, pingInURL) {
		cfg.PingTimeout = defaultPing
	}
	if o.CanBeSuspended {
		cfg.ShouldPing = func(context.Context, pgxpool.ShouldPingParams) bool { return true }
	}
	if cfg.ConnConfig.ConnectTimeout == 0 {
		cfg.ConnConfig.ConnectTimeout = connectTimeout
	}
	if cfg.ConnConfig.RuntimeParams["application_name"] == "" {
		cfg.ConnConfig.RuntimeParams["application_name"] = "plotgres"
	}
	schema.Use(cfg.ConnConfig, schemaName)

	cfg.ConnConfig.Tracer = newVisitorShare(cfg.MaxConns)
	sockets.Use(&cfg.ConnConfig.Config)

	s := &Store{schema: schemaName, open: map[*pgx.Conn]bool{}}
	cfg.AfterConnect = func(_ context.Context, conn *pgx.Conn) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.open[conn] = true
		return nil
	}
	cfg.BeforeClose = func(conn *pgx.Conn) {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.open, conn)
	}
	if s.pool, err = pgxpool.NewWithConfig(ctx, cfg); err != nil {
		return nil, fmt.Errorf("open the metadata database: %w", err)
	}
	return s, nil
}

// NamesConnections reports whether the URL of a database says how many connections there can be.
func NamesConnections(databaseURL string) bool { return names(databaseURL, ConnectionsInURL) }

func names(databaseURL, parameter string) bool {
	parsed, err := url.Parse(databaseURL)
	return err == nil && parsed.Query().Has(parameter)
}

// Migrate brings the schema up to date, waiting for other instances that are
// doing the same.
func (s *Store) Migrate(ctx context.Context, logger *slog.Logger) error {
	var version int
	if err := s.pool.QueryRow(ctx, "SELECT current_setting('server_version_num')::integer").Scan(&version); err != nil {
		return fmt.Errorf("connect to the metadata database: %w", err)
	}
	if version < minimumVersion {
		return fmt.Errorf("the metadata database runs PostgreSQL %d, but 14 or later is required", version/10000)
	}

	migrations, err := loadMigrations(embeddedMigrations)
	if err != nil {
		return err
	}
	if err := migrate(ctx, s.pool, s.schema, migrations, logger); err != nil {
		return err
	}
	return s.warnAboutOthers(ctx, logger)
}

// warnAboutOthers logs that nobody uses this installation yet although the database has
// another one. Perhaps the setting was changed, and the data is still in the old schema.
func (s *Store) warnAboutOthers(ctx context.Context, logger *slog.Logger) error {
	const others = "SELECT nspname::text FROM pg_namespace WHERE nspname <> $1 AND oid IN (" + schema.Installations + `)
		AND NOT EXISTS (SELECT FROM plotgres.users) ORDER BY 1`
	rows, _ := s.pool.Query(ctx, others, s.schema)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("look for other installations: %w", err)
	}
	if len(names) > 0 {
		logger.WarnContext(ctx, "this installation has no users yet, but the database has the data of another Plotgres. "+
			"If you expected that data here, stop Plotgres and set PLOTGRES_DATABASE_SCHEMA to the name of its schema",
			"schema", s.schema, "other_schemas", names)
	}
	return nil
}

// Pool gives the packages that own tables access to them.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// SystemIdentifier names the PostgreSQL server that stores the metadata, so that
// a connection to the same one can be recognised.
func (s *Store) SystemIdentifier(ctx context.Context) (identifier string, err error) {
	err = s.pool.QueryRow(ctx, "SELECT system_identifier::text FROM pg_control_system()").Scan(&identifier)
	return identifier, err
}

// Ping reports whether the metadata database answers.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// Close waits for queries in progress and closes every connection.
func (s *Store) Close() { s.pool.Close() }

// Abandon cuts every connection, also one with a query that waits for a lock, so that Close does not have to wait for whoever
// has it. Call it after Close has begun, which lets nobody open another one.
func (s *Store) Abandon() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for conn := range s.open {
		_ = conn.PgConn().Conn().Close()
	}
}
