package foreign

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sealos/plotgres/internal/access"
	"github.com/Sealos/plotgres/internal/catalog"
	"github.com/Sealos/plotgres/internal/connections"
	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/query"
	"github.com/Sealos/plotgres/internal/server"
	"github.com/Sealos/plotgres/internal/store/schema"
)

// Service answers administrators who combine a connection with another database.
type Service struct {
	db          *pgxpool.Pool
	logger      *slog.Logger
	connections *connections.Service
	queries     *query.Manager
	catalog     *catalog.Service
	recheck     access.Recheck
	metadata    query.Metadata
}

// New returns a Service. metadata is where this installation stores its own data.
func New(db *pgxpool.Pool, logger *slog.Logger, connections *connections.Service, queries *query.Manager, catalog *catalog.Service,
	recheck access.Recheck, metadata query.Metadata) *Service {
	return &Service{db, logger, connections, queries, catalog, recheck, metadata}
}

// Routes returns the endpoints of this package.
func (s *Service) Routes() []server.Route {
	return []server.Route{
		{Method: http.MethodGet, Path: "/api/connections/{id}/foreign-servers", Access: server.Administrator, Handler: http.HandlerFunc(s.list)},
		{Method: http.MethodPost, Path: "/api/connections/{id}/foreign-servers/sql", Access: server.Administrator, Handler: http.HandlerFunc(s.write)},
		{Method: http.MethodPost, Path: "/api/connections/{id}/foreign-servers/check", Access: server.Administrator, Handler: http.HandlerFunc(s.check)},
	}
}

// read lends a session of the connection to an administrator.
func (s *Service) read(r *http.Request, use func(context.Context, query.Connection, session) error, after func(*http.Request, string)) error {
	id, err := access.PathID(r, "id")
	if err != nil {
		return err
	}
	return s.recheck.Read(r, s.db, access.Need{ConnectionID: id, Level: access.SQL}, func(r *http.Request, _ access.Level) error {
		user := server.CurrentUser(r.Context())
		if user.Role != server.RoleAdministrator { // They can have lost it since the request began.
			return server.ErrRoleTooLow
		}
		connection, err := s.connections.Load(r.Context(), id)
		if err != nil {
			return err
		}
		lent := connection
		lent.StatementTimeout = min(lent.StatementTimeout, checkTime)
		err = s.queries.Borrow(r.Context(), user.Principal(), lent, func(ctx context.Context, pg *pgconn.PgConn) error {
			return within(ctx, pg, func(open session) error { return use(ctx, connection, open) })
		})
		if err != nil {
			return s.explain(r, id, err)
		}
		if after != nil {
			after(r, id)
		}
		return nil
	})
}

func (s *Service) explain(r *http.Request, connectionID string, err error) error {
	known := connections.FailureFor(server.CurrentUser(r.Context()), err)
	switch {
	case r.Context().Err() != nil, errors.As(err, new(*server.APIError)):
		return err
	case errors.Is(err, query.ErrTimedOut):
		return errTookTooLong
	case errors.As(err, new(*query.SQLError)):
		known = server.Invalid("foreign_servers_not_readable", "The database did not let Plotgres read its foreign servers. The server log has the details.")
	case known == nil:
		return err
	}
	s.logger.LogAttrs(r.Context(), slog.LevelWarn, "foreign servers not read", append(server.RequestAttrs(r.Context()),
		slog.String("connection_id", connectionID), slog.Any("error", err))...)
	return known
}

var errTookTooLong = server.Invalid("query_timed_out", "The database took too long to answer.")

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	var body struct {
		// Available is whether the extension is there or can be installed.
		Available bool     `json:"available"`
		Servers   []Server `json:"servers"`
	}
	err := s.read(r, func(ctx context.Context, _ query.Connection, open session) error {
		found, err := open.facts(ctx, "", "")
		if err != nil {
			return err
		}
		body.Available = found.installed || found.available
		body.Servers, err = open.servers(ctx, "")
		return err
	}, nil)
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, body)
}

func (s *Service) write(w http.ResponseWriter, r *http.Request) {
	var in Setup
	if !server.ReadJSON(w, r, &in) {
		return
	}
	var body struct {
		Scripts
		// Code is what to give for the same names again, and RemoteRole and Owner are the new users.
		Code       string `json:"setup"`
		RemoteRole string `json:"remote_role"`
		Owner      string `json:"owner"`
		// Notices are what to know before running it.
		Notices []string `json:"notices"`
	}
	err := in.validate()
	if err == nil {
		err = s.checkMetadata(in)
	}
	if err == nil {
		err = s.read(r, func(ctx context.Context, c query.Connection, open session) error {
			found, err := open.facts(ctx, in.Server, in.LocalSchema)
			if err != nil {
				return err
			}
			if err := checkVisible("connection_user", found.role); err != nil {
				return err
			}
			in.complete(found.database)
			body.Code, body.RemoteRole, body.Owner = in.Code, in.RemoteRole, in.owner()
			body.Scripts = in.scripts(here{
				database: found.database, role: found.role, version: found.version,
				maxConnections: c.MaxConnections, statementTimeout: c.StatementTimeout,
			})
			body.Notices = s.notices(in, found)
			return nil
		}, nil)
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, body)
}

// checkMetadata refuses to write SQL that opens a way to the data of a Plotgres.
func (s *Service) checkMetadata(in Setup) error {
	for _, remote := range in.Schemas {
		if remote.Name == schema.Default || remote.Name == s.metadata.Schema && s.metadata.Is(in.Host, in.Port, in.Database) {
			return server.Invalid("foreign_metadata", fmt.Sprintf("The schema %s has the data of Plotgres itself, such as password hashes. "+
				"It must not be reachable from a connection.", remote.Name))
		}
	}
	return nil
}

func isLoopback(host string) bool {
	address, err := netip.ParseAddr(host)
	return err == nil && address.Unmap().IsLoopback() || strings.EqualFold(host, "localhost")
}

func (s *Service) notices(in Setup, found facts) []string {
	notices := []string{}
	add := func(text string, arguments ...any) { notices = append(notices, fmt.Sprintf(text, arguments...)) }
	switch {
	case s.metadata.Is(in.Host, in.Port, in.Database):
		add("Plotgres stores its own data in this database, in the schema %s. Never give the new user access to it.", s.metadata.Schema)
	case isLoopback(in.Host) && in.Database == s.metadata.Database:
		add("If the database server of this connection is also that of Plotgres, then Plotgres stores its own data in this database, in the schema %s. Never give the new user access to it.", s.metadata.Schema)
	}
	if !found.installed && !found.available {
		add("The database server of this connection does not have the extension postgres_fdw. Install the additional modules of PostgreSQL there first, or allow it in the settings of your provider.")
	}
	if found.serverThere {
		add("This database already has a foreign server %s. If it is from an earlier try, undo that first, with the SQL of that time. Otherwise choose another name.", in.Server)
	}
	if found.schemaThere {
		add("This database already has a schema %s. If it is from an earlier try, undo that first, with the SQL of that time. Otherwise choose another name.", in.LocalSchema)
	}
	if isLoopback(in.Host) {
		add("%s is the machine of the database server of this connection, and not that of Plotgres.", in.Host)
	}
	switch in.TLSMode {
	case pgdial.TLSDisable:
		add("Rows go from one server to the other without encryption. Use verify-full unless the network between them is private.")
	case pgdial.TLSRequire:
		add("The certificate is not verified, so someone in the network could pretend to be the other server. Use verify-full if you can.")
	case pgdial.TLSVerifyCA, pgdial.TLSVerifyFull:
		if in.CertificateFile == "system" && (found.version < 160000 || in.TLSMode != pgdial.TLSVerifyFull) {
			add("Only PostgreSQL 16 and later know the certificate file \"system\", and only with verify-full. Enter the path of a file.")
		}
	}
	return notices
}

func (s *Service) check(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Server string `json:"server"`
	}
	if !server.ReadJSON(w, r, &in) {
		return
	}
	report := Report{Findings: []Finding{}}
	reading, hasTables := false, false
	err := checkName("server", in.Server)
	if err == nil {
		err = s.read(r, func(ctx context.Context, c query.Connection, open session) error {
			report, reading = Report{Findings: []Finding{}}, false // It can be called again.
			found, err := open.facts(ctx, "", "")
			if err != nil {
				return err
			}
			servers, err := open.servers(ctx, in.Server)
			if err != nil {
				return err
			}
			if report.missing(found, in.Server, servers) {
				reading = true
				tried, err := open.readTables(ctx, in.Server, min(c.StatementTimeout, checkTime))
				if err != nil {
					return err
				}
				reading = false
				report.tables(servers[0], tried)
			}
			if len(servers) > 0 {
				hasTables = servers[0].Tables > 0
				report.settings(servers[0], found)
			}
			return nil
		}, func(r *http.Request, id string) {
			if hasTables {
				// The new tables are then in the schema browser, also if one of them fails. The
				// check is right without it.
				_, _ = s.catalog.Renew(r, id)
			}
		})
	}
	if reading && errors.Is(err, errTookTooLong) {
		// The server of the connection was stuck, for example because it cannot stop connecting.
		report.Findings = append(report.Findings, Finding{State: Failed, Message: query.ForeignUnreachable.Message(), Advice: advice[query.ForeignUnreachable] +
			" Set connect_timeout and tcp_user_timeout too."})
		err = nil
	}
	if err != nil {
		server.WriteFailure(w, r, s.logger, err)
		return
	}
	server.WriteJSON(w, http.StatusOK, report)
}
