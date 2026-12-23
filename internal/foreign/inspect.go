package foreign

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/query"
)

const (
	// Reading a table for a check takes this long at most, and all of them together about
	// checkTime. The first one also connects, for which the SQL of Plotgres allows 15 seconds.
	oneTableTime = 5 * time.Second
	firstTime    = 17 * time.Second
	checkTime    = 20 * time.Second
	// maxTried is how many tables a check reads, and maxServers how many servers are listed.
	maxTried   = 50
	maxServers = 100
	// maxAnalyzed is how many tables the statement for ANALYZE names.
	maxAnalyzed = "50"
)

// Server is a foreign server of postgres_fdw in the database of a connection.
type Server struct {
	Name     string `json:"name"`
	Host     string `json:"host,omitempty"`
	Port     string `json:"port,omitempty"`
	Database string `json:"database,omitempty"`
	// Tables are its foreign tables, and Readable those that the connection can use.
	Tables   int `json:"tables"`
	Readable int `json:"readable_tables"`

	verified, limitsConnecting, estimates bool
	mapped, mappedForAll, showsPassword   bool
	keepsConnections, lacksSchema, writes bool
	// ownsIt is whether the role has the rights of the owner of the server.
	ownsIt bool
	// unmapped is an owner of tables who has no user mapping.
	unmapped string
	// uncounted has the names of some tables of which PostgreSQL knows no number of rows, for SQL.
	uncounted string
	// moreUncounted is how many others there are.
	moreUncounted int
}

// serversSQL reads only the options that it names, because others can hold secrets. It never
// reads those of a user mapping.
var serversSQL = `
SELECT s.srvname, coalesce(` + query.ServerOption("host") + `, ` + query.ServerOption("hostaddr") + `, ''),
	coalesce(` + query.ServerOption("port") + `, '5432'), coalesce(` + query.ServerOption("dbname") + `, ''),
	count(f.oid), count(f.oid) FILTER (WHERE f.readable AND f.usable),
	coalesce(` + query.ServerOption("sslmode") + ` IN ('verify-ca', 'verify-full'), false),
	-- The other one has no effect since version 16, in which cancelling ends the attempt.
	coalesce(CASE WHEN current_setting('server_version_num')::int < 160000 THEN ` + query.ServerOption("connect_timeout") + `
		ELSE ` + query.ServerOption("tcp_user_timeout") + ` END, '0') <> '0',
	coalesce(lower(` + query.ServerOption("use_remote_estimate") + `) IN ('true', 'on', 'yes', '1', 't', 'y'), false),
	EXISTS (SELECT FROM pg_user_mappings m JOIN pg_roles r ON r.oid = m.umuser WHERE m.srvid = s.oid AND r.rolname = current_user),
	EXISTS (SELECT FROM pg_user_mappings m WHERE m.srvid = s.oid AND m.umuser = 0),
	has_server_privilege(s.oid, 'USAGE'),
	coalesce(lower(` + query.ServerOption("keep_connections") + `) NOT IN ('false', 'off', 'no', '0', 'f', 'n'), true),
	coalesce(bool_or(NOT f.usable), false),
	coalesce(bool_or(f.writable), false),
	pg_has_role(s.srvowner, 'USAGE'),
	coalesce(min(f.owner) FILTER (WHERE NOT f.is_mapped), ''),
	coalesce(array_to_string((array_agg(f.name ORDER BY f.name) FILTER (WHERE f.reltuples < 0))[1:` + maxAnalyzed + `], ', '), ''),
	greatest(count(*) FILTER (WHERE f.reltuples < 0) - ` + maxAnalyzed + `, 0)
FROM pg_foreign_server s
JOIN pg_foreign_data_wrapper w ON w.oid = s.srvfdw AND w.fdwname = 'postgres_fdw'
LEFT JOIN LATERAL (
	SELECT c.oid, has_any_column_privilege(c.oid, 'SELECT') AS readable, has_schema_privilege(c.relnamespace, 'USAGE') AS usable,
		has_table_privilege(c.oid, 'INSERT, UPDATE, DELETE, TRUNCATE') AS writable,
		c.reltuples, format('%I.%I', n.nspname, c.relname) AS name, pg_get_userbyid(c.relowner)::text AS owner,
		EXISTS (SELECT FROM pg_user_mappings m WHERE m.srvid = s.oid AND m.umuser IN (0, c.relowner)) AS is_mapped
	FROM pg_foreign_table t JOIN pg_class c ON c.oid = t.ftrelid JOIN pg_namespace n ON n.oid = c.relnamespace WHERE t.ftserver = s.oid
) f ON true
WHERE $1::text = '' OR s.srvname = $1::text
GROUP BY s.oid, s.srvname, s.srvoptions, s.srvowner
ORDER BY s.srvname
LIMIT ` + fmt.Sprint(maxServers)

// tablesSQL lists the tables that a check reads. The columns are named one by one, because
// the role may be able to read only some of them.
const tablesSQL = `
SELECT n.nspname, c.relname, format('SELECT %s FROM %I.%I LIMIT 1', (
	SELECT string_agg(quote_ident(a.attname), ', ' ORDER BY a.attnum) FROM pg_attribute a
	WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped AND has_column_privilege(c.oid, a.attnum, 'SELECT')
), n.nspname, c.relname)
FROM pg_foreign_table f
JOIN pg_foreign_server s ON s.oid = f.ftserver
JOIN pg_class c ON c.oid = f.ftrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE s.srvname = $1::text AND has_schema_privilege(n.oid, 'USAGE') AND has_any_column_privilege(c.oid, 'SELECT')
ORDER BY n.nspname, c.relname
LIMIT `

const factsSQL = `
SELECT current_database(), current_user, current_setting('server_version_num'),
	EXISTS (SELECT FROM pg_extension WHERE extname = 'postgres_fdw'),
	EXISTS (SELECT FROM pg_available_extensions WHERE name = 'postgres_fdw'),
	EXISTS (SELECT FROM pg_foreign_server WHERE srvname = $1::text),
	EXISTS (SELECT FROM pg_namespace WHERE nspname = $2::text),
	current_setting('is_superuser')`

// session is a borrowed session in a read-only transaction.
type session struct{ pg *pgconn.PgConn }

// within runs use in a transaction that ends with a rollback. No schema of the database can
// put its own functions in the place of those that the statements here call.
func within(ctx context.Context, pg *pgconn.PgConn, use func(session) error) error {
	err := pg.Exec(ctx, "BEGIN READ ONLY; SET LOCAL search_path = pg_catalog, pg_temp").Close()
	if err == nil {
		err = use(session{pg})
	}
	if pg.IsClosed() {
		return err
	}
	return errors.Join(err, pg.Exec(ctx, "ROLLBACK").Close())
}

func (s session) rows(ctx context.Context, sql string, arguments ...string) ([][]string, error) {
	values := make([][]byte, len(arguments))
	for i, argument := range arguments {
		values[i] = []byte(argument)
	}
	reader := s.pg.ExecParams(ctx, sql, values, nil, nil, nil)
	var rows [][]string
	for reader.NextRow() {
		row := make([]string, len(reader.Values()))
		for i, value := range reader.Values() {
			row[i] = string(value)
		}
		rows = append(rows, row)
	}
	_, err := reader.Close()
	return rows, err
}

// facts are what the database says about the names in a Setup.
type facts struct {
	database, role           string
	version                  int
	installed, available     bool
	serverThere, schemaThere bool
	superuser                bool
}

func (s session) facts(ctx context.Context, server, schema string) (f facts, err error) {
	rows, err := s.rows(ctx, factsSQL, server, schema)
	if err != nil {
		return f, fmt.Errorf("read what the database has: %w", err)
	}
	row := rows[0]
	if f.version, err = strconv.Atoi(row[2]); err != nil {
		return f, fmt.Errorf("read the server version: %w", err)
	}
	f.database, f.role = row[0], row[1]
	f.installed, f.available, f.serverThere, f.schemaThere = row[3] == "t", row[4] == "t", row[5] == "t", row[6] == "t"
	f.superuser = row[7] == "on"
	return f, nil
}

// servers lists all of them, or the one with this name.
func (s session) servers(ctx context.Context, only string) ([]Server, error) {
	rows, err := s.rows(ctx, serversSQL, only)
	if err != nil {
		return nil, fmt.Errorf("list foreign servers: %w", err)
	}
	servers := make([]Server, len(rows))
	for i, row := range rows {
		found := Server{Name: row[0], Host: row[1], Port: row[2], Database: row[3]}
		if found.Tables, err = strconv.Atoi(row[4]); err == nil {
			found.Readable, err = strconv.Atoi(row[5])
		}
		if err != nil {
			return nil, fmt.Errorf("list foreign servers: %w", err)
		}
		for at, flag := range []*bool{&found.verified, &found.limitsConnecting, &found.estimates, &found.mapped, &found.mappedForAll,
			&found.showsPassword, &found.keepsConnections, &found.lacksSchema, &found.writes, &found.ownsIt} {
			*flag = row[6+at] == "t"
		}
		found.unmapped, found.uncounted = row[16], row[17]
		if found.moreUncounted, err = strconv.Atoi(row[18]); err != nil {
			return nil, fmt.Errorf("list foreign servers: %w", err)
		}
		servers[i] = found
	}
	return servers, nil
}

// table is what came of reading one row of a foreign table.
type table struct {
	schema, name string
	failure      query.ForeignFailure // or empty
	err          *pgconn.PgError      // nil if it can be read
}

// readTables reads one row of each table and forgets it. It ends early when the other server
// cannot be used at all, or when it takes long.
func (s session) readTables(ctx context.Context, server string, limit time.Duration) (tried []table, err error) {
	rows, err := s.rows(ctx, tablesSQL+fmt.Sprint(maxTried), server)
	if err != nil {
		return nil, fmt.Errorf("list foreign tables: %w", err)
	}
	started := time.Now()
	anyWorked := false
	for i, row := range rows {
		if time.Since(started) > limit {
			break
		}
		most := oneTableTime
		if i == 0 {
			most = firstTime
		}
		if err := s.pg.Exec(ctx, fmt.Sprintf("SAVEPOINT one; SET LOCAL statement_timeout = %d", min(most, limit).Milliseconds())).Close(); err != nil {
			return nil, fmt.Errorf("prepare to read a foreign table: %w", err)
		}
		found := table{schema: row[0], name: row[1]}
		reader := s.pg.ExecParams(ctx, row[2], nil, nil, nil, nil)
		_, err := reader.Close()
		if err != nil && !errors.As(err, &found.err) {
			return nil, fmt.Errorf("read a foreign table: %w", err) // The session of this server is lost.
		}
		found.failure = query.ForeignFailureOf(err)
		tried = append(tried, found)
		if err := s.pg.Exec(ctx, "ROLLBACK TO SAVEPOINT one; RELEASE SAVEPOINT one").Close(); err != nil {
			return nil, fmt.Errorf("end reading a foreign table: %w", err)
		}
		anyWorked = anyWorked || found.err == nil
		if found.failure != "" && !aboutOneTable(found.failure) || i > 0 && !anyWorked && found.isSlow() {
			break
		}
	}
	return tried, nil
}

// isSlow is whether this server ended the reading. It is not known if it waited for the
// connection or for the row.
func (t table) isSlow() bool { return t.failure == "" && t.err != nil && t.err.Code == "57014" }

func aboutOneTable(f query.ForeignFailure) bool {
	return f == query.ForeignChanged || f == query.ForeignForbidden || f == query.ForeignTimedOut || f == query.ForeignCanceled || f == query.ForeignFailed
}
