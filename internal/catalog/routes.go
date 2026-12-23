package catalog

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/connections"
	engine "github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
)

// Service shows the catalogs of connections to people.
type Service struct {
	db          *pgxpool.Pool
	logger      *slog.Logger
	connections *connections.Service
	queries     *engine.Manager
	recheck     access.Recheck
	cache       *Cache
	reads       *readsCache
	values      *valuesCache
}

// New returns a Service with an empty cache.
func New(db *pgxpool.Pool, logger *slog.Logger, connections *connections.Service, queries *engine.Manager,
	recheck access.Recheck) *Service {
	return &Service{db, logger, connections, queries, recheck, NewCache(), newReadsCache(), newValuesCache()}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodPost, Path: "/api/connections/{id}/builder/json-keys", Access: server.Editor, Handler: http.HandlerFunc(s.jsonKeys)},
		{Method: http.MethodGet, Path: "/api/connections/{id}/schema", Access: server.Editor, Handler: s.handler(false)},
		{Method: http.MethodGet, Path: "/api/connections/{id}/materialized-view", Access: server.Editor, Handler: http.HandlerFunc(s.materializedView)},
		{Method: http.MethodPost, Path: "/api/connections/{id}/column-values", Access: server.Editor, Handler: http.HandlerFunc(s.columnValues)},
		{Method: http.MethodPost, Path: "/api/connections/{id}/schema/refresh", Access: server.Editor, Handler: s.handler(true)},
	}
}

// handler answers with a catalog. With anew, it is not from memory.
func (s *Service) handler(anew bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		catalog, err := s.read(r, anew)
		if err != nil {
			server.WriteFailure(w, r, s.logger, err)
			return
		}
		server.WriteJSON(w, http.StatusOK, catalog)
	})
}

func (s *Service) read(r *http.Request, anew bool) (*Catalog, error) {
	id, err := access.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	return s.readFor(r, id, anew)
}

// Get returns what the role of a connection can read, for the user who sent the request. It checks
// their access.
func (s *Service) Get(r *http.Request, connectionID string) (*Catalog, error) {
	return s.readFor(r, connectionID, false)
}

func (s *Service) readFor(r *http.Request, id string, anew bool) (catalog *Catalog, err error) {
	err = s.recheck.Read(r, s.db, access.Need{ConnectionID: id, Level: access.Explore}, func(r *http.Request, _ access.Level) (err error) {
		catalog, err = s.load(r, id, anew)
		if err == nil && server.CurrentUser(r.Context()).Role != server.RoleAdministrator {
			catalog = catalog.ForEveryone()
		}
		return err
	})
	return catalog, err
}

// Load returns what the role of a connection can read, from memory if it is known. The
// caller checks the access of the user.
func (s *Service) Load(r *http.Request, connectionID string) (*Catalog, error) {
	return s.load(r, connectionID, false)
}

// Renew is Load, but reads it from the database again.
func (s *Service) Renew(r *http.Request, connectionID string) (*Catalog, error) {
	return s.load(r, connectionID, true)
}

func (s *Service) load(r *http.Request, id string, anew bool) (*Catalog, error) {
	ctx := r.Context()
	connection, err := s.connections.Load(ctx, id)
	if err != nil {
		return nil, err
	}
	read := s.cache.Get
	if anew {
		// What queries read can be different then too, also those of another connection to the same database.
		s.reads.forget(databaseOf(connection))
		// So can the values of columns, which the role may not have been allowed to read before.
		s.values.forget(cacheKey(connection))
		read = s.cache.Refresh
	}
	catalog, err := read(ctx, cacheKey(connection), func(ctx context.Context) (catalog *Catalog, err error) {
		err = s.queries.Borrow(ctx, server.CurrentUser(ctx).Principal(), connection, func(ctx context.Context, pg *pgconn.PgConn) (err error) {
			catalog, err = Load(ctx, pg)
			return err
		})
		return catalog, err
	})
	if err != nil {
		return nil, s.explain(r, id, err)
	}
	return catalog, nil
}

// materializedView describes the view that the query of the address names. Its definition is
// SQL that a person wrote, so it needs the level for that.
func (s *Service) materializedView(w http.ResponseWriter, r *http.Request) {
	schema, name := r.URL.Query().Get("schema"), r.URL.Query().Get("name")
	var view *MaterializedView
	id, err := access.PathID(r, "id")
	if err == nil {
		// PostgreSQL would cut longer names, and find another view.
		if err = errors.Join(server.CheckText("schema", schema, 1, 63), server.CheckText("name", name, 1, 63)); err == nil &&
			(max(len(schema), len(name)) > 63 || !utf8.ValidString(schema+name)) {
			err = errNoView
		}
	}
	if err == nil {
		err = s.recheck.Read(r, s.db, access.Need{ConnectionID: id, Level: access.Explore}, func(r *http.Request, level access.Level) (err error) {
			if view, err = s.viewCalled(r, id, schema, name); err == nil && !level.Allows(access.SQL) {
				view.Definition = ""
			}
			return err
		})
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, view)
}

var errNoView = &server.APIError{Status: http.StatusNotFound, Code: "not_found",
	Message: "The database has no such materialized view, or the connection cannot read it."}

func (s *Service) viewCalled(r *http.Request, id, schema, name string) (view *MaterializedView, err error) {
	ctx := r.Context()
	connection, err := s.connections.Load(ctx, id)
	if err != nil {
		return nil, err
	}
	err = s.queries.Borrow(ctx, server.CurrentUser(ctx).Principal(), connection, func(ctx context.Context, pg *pgconn.PgConn) (err error) {
		view, err = LoadMaterializedView(ctx, pg, schema, name)
		return err
	})
	switch {
	case errors.Is(err, ErrNotFound):
		return nil, errNoView
	case errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil:
		return nil, server.Invalid("query_timed_out", "The database did not answer in time. The view may be refreshing right now.")
	case err != nil:
		return nil, s.explain(r, id, err)
	}
	return view, nil
}

// jsonKeys lists the keys inside a jsonb column, so that people can choose one.
func (s *Service) jsonKeys(w http.ResponseWriter, r *http.Request) {
	var in jsonPlace
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var keys *JSONKeys
	id, err := access.PathID(r, "id")
	if err == nil {
		err = s.recheck.Read(r, s.db, access.Need{ConnectionID: id, Level: access.Explore}, func(r *http.Request, _ access.Level) (err error) {
			keys, err = s.keysAt(r, id, in)
			return err
		})
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, keys)
}

// jsonPlace is where someone looks for keys.
type jsonPlace struct {
	Schema string   `json:"schema"`
	Table  string   `json:"table"`
	Column string   `json:"column"`
	Path   []string `json:"path"`
}

func (s *Service) keysAt(r *http.Request, id string, in jsonPlace) (keys *JSONKeys, err error) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	if err := checkJSONPath(in.Path); err != nil {
		return nil, err
	}
	connection, err := s.connections.Load(ctx, id)
	if err != nil {
		return nil, err
	}
	err = s.queries.Borrow(ctx, user.Principal(), connection, func(ctx context.Context, pg *pgconn.PgConn) (err error) {
		asUser := func(ctx context.Context, pg *pgconn.PgConn) error {
			return connection.ApplySettings(ctx, pg, user.Email)
		}
		keys, err = LoadJSONKeys(ctx, pg, asUser, in.Schema, in.Table, in.Column, in.Path)
		return err
	})
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrNotJSON):
		return nil, server.Invalid("no_json_keys", "The database has no such column with keys, or the connection cannot read it.")
	case errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil:
		return nil, server.Invalid("query_timed_out", "Looking for the keys took too long.")
	case err != nil:
		return nil, s.explain(r, id, err)
	}
	return keys, nil
}

// columnPlace is a column whose values someone wants to write.
type columnPlace struct {
	Schema string `json:"schema"`
	Table  string `json:"table"`
	Column string `json:"column"`
}

// columnValues suggests the values of a column that has only a few. They are data, so it needs the
// level for SQL, although the schema does not.
func (s *Service) columnValues(w http.ResponseWriter, r *http.Request) {
	var in columnPlace
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var values *ColumnValues
	id, err := access.PathID(r, "id")
	if err == nil {
		err = errors.Join(server.CheckText("schema", in.Schema, 1, 63), server.CheckText("table", in.Table, 1, 63), server.CheckText("column", in.Column, 1, 63))
	}
	if err == nil {
		err = s.recheck.Read(r, s.db, access.Need{ConnectionID: id, Level: access.SQL}, func(r *http.Request, _ access.Level) (err error) {
			values, err = s.valuesOf(r, id, in)
			return err
		})
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, values)
}

// waitForValues is how long someone waits who types meanwhile, also for a free session.
const waitForValues = 3 * time.Second

func (s *Service) valuesOf(r *http.Request, id string, in columnPlace) (*ColumnValues, error) {
	ctx, user := r.Context(), server.CurrentUser(r.Context())
	nothing := &ColumnValues{Values: []string{}}
	var isForbidden bool
	if err := s.db.QueryRow(ctx, "SELECT forbid_value_suggestions FROM plotgres.connections WHERE id = $1", id).Scan(&isForbidden); err != nil {
		return nil, fmt.Errorf("find the setting for suggestions: %w", err)
	}
	if isForbidden {
		return nothing, nil
	}
	connection, err := s.connections.Load(ctx, id)
	if err != nil {
		return nil, err
	}
	limited, cancel := context.WithTimeout(ctx, waitForValues)
	defer cancel()
	reader := fmt.Sprintf("%s %q %q", id, user.Principal(), user.Email)
	key := valuesKey{cacheKey(connection), reader, fmt.Sprintf("%q %q %q %q", connection.TimeZone, in.Schema, in.Table, in.Column)}
	values, err := s.values.get(limited, key, func() (values *ColumnValues, err error) {
		err = s.queries.Borrow(limited, user.Principal(), connection, func(ctx context.Context, pg *pgconn.PgConn) (err error) {
			asUser := func(ctx context.Context, pg *pgconn.PgConn) error {
				return connection.ApplySettings(ctx, pg, user.Email)
			}
			values, err = LoadColumnValues(ctx, pg, asUser, in.Schema, in.Table, in.Column)
			return err
		})
		return values, err
	})
	if limited.Err() != nil && ctx.Err() == nil {
		return nothing, nil
	}
	if err != nil {
		return nil, s.explain(r, id, err)
	}
	return values, nil
}

const maxJSONPath = 10

func checkJSONPath(path []string) error {
	if len(path) > maxJSONPath {
		return server.Invalid("invalid_path", fmt.Sprintf("A path can have at most %d keys.", maxJSONPath))
	}
	for _, key := range path {
		if err := server.CheckText("path", key, 0, 1000); err != nil {
			return err
		}
	}
	return nil
}

// cacheKey names what a catalog describes, not only the connection. Changed
// settings therefore never meet the catalog of the old role, also when another
// instance changed them, which could not call Forget here. That includes telling the
// database who asks and what the role may do, for which some roles are refused. What nobody asks for any more
// makes room for others.
func cacheKey(c engine.Connection) string {
	t := c.Target
	return fmt.Sprintf("%s %q %d %q %q %q %d %q %q %q %q %q %t %t", c.ID, t.Tunnel.Host, t.Tunnel.Port, t.Tunnel.Username, t.Tunnel.HostKey, t.Host, t.Port, t.Database, t.Username, t.TLSMode, t.CACertificate, t.ClientCertificate,
		c.ExposeUserIdentity, c.AllowServerPrograms)
}

// databaseOf names the database of a connection. Several can lead to the same one, for example with another role. The SQL
// of sharing.linkedOn compares them in the same way.
//
// Behind an SSH tunnel, a host is as that server knows it. Most names mean the same everywhere, and then the tunnel is only
// another way there. But each machine calls itself localhost.
func databaseOf(c engine.Connection) string {
	if tunnel := c.Target.Tunnel; tunnel.Used() && isOneself(c.Target.Host) {
		return fmt.Sprintf("%q %q %d %q", strings.ToLower(tunnel.Host), strings.ToLower(c.Target.Host), c.Target.Port, c.Target.Database)
	}
	return fmt.Sprintf("%q %d %q", strings.ToLower(c.Target.Host), c.Target.Port, c.Target.Database)
}

func isOneself(host string) bool {
	address, err := netip.ParseAddr(host)
	return err == nil && address.IsLoopback() || strings.EqualFold(host, "localhost")
}

// explain turns the failure of a data server into an answer.
func (s *Service) explain(r *http.Request, connectionID string, err error) error {
	if r.Context().Err() != nil {
		return err // Nobody is left to read it.
	}
	var refused *engine.RefusedError
	known := connections.FailureFor(server.CurrentUser(r.Context()), err)
	switch {
	case errors.Is(err, engine.ErrTimedOut):
		return server.Invalid("query_timed_out", "Reading the schema took longer than this connection allows.")
	case errors.As(err, &refused) && server.CurrentUser(r.Context()).Role != server.RoleAdministrator:
		// The reason names the database user, which only administrators may know.
		known = server.Invalid("connection_refused",
			"Plotgres refuses to use this connection because of what its database user can do. An administrator can test it to see why.")
	case errors.As(err, new(*engine.SQLError)):
		known = server.Invalid("schema_not_readable", "The database did not let Plotgres read its schema. The server log has the details.")
	case known == nil:
		return err
	}
	s.logger.LogAttrs(r.Context(), slog.LevelWarn, "schema not read", append(server.RequestAttrs(r.Context()),
		slog.String("connection_id", connectionID), slog.Any("error", err))...)
	return known
}
