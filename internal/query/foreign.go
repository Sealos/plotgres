package query

import (
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/store/schema"
)

// ForeignFailure says what is wrong with another database that a query read through
// foreign tables of postgres_fdw.
type ForeignFailure string

// Failures.
const (
	// ForeignUnreachable covers everything that ends the attempt to connect and has no
	// better name below.
	ForeignUnreachable    ForeignFailure = "unreachable"
	ForeignAuthentication ForeignFailure = "authentication"
	ForeignTLS            ForeignFailure = "tls"
	ForeignNoDatabase     ForeignFailure = "no_database"
	ForeignTooMany        ForeignFailure = "too_many_connections"
	// ForeignLost means that the connection broke during the query.
	ForeignLost ForeignFailure = "connection_lost"
	// ForeignNoMapping means that the role of the connection has no user mapping.
	ForeignNoMapping  ForeignFailure = "no_user_mapping"
	ForeignNoPassword ForeignFailure = "no_password"
	// ForeignChanged means that a table or a column is not there, or not as it was.
	ForeignChanged   ForeignFailure = "table_changed"
	ForeignForbidden ForeignFailure = "forbidden"
	ForeignTimedOut  ForeignFailure = "timed_out"
	// ForeignCanceled means that someone there cancelled the query.
	ForeignCanceled ForeignFailure = "canceled"
	// ForeignFailed is any other error of the other database.
	ForeignFailed ForeignFailure = "failed"
)

// foreignFailure recognises the errors of postgres_fdw by the function of PostgreSQL that
// raised them, because messages are translated and codes are those of the other server. It
// returns nothing for errors of this server.
func foreignFailure(err *pgconn.PgError) ForeignFailure {
	switch {
	case strings.HasPrefix(err.Routine, "GetUserMapping"): // From version 19 on, it is GetUserMappingExtended.
		return ForeignNoMapping
	case strings.HasPrefix(err.Code, "22") && strings.Contains(err.Where, "of foreign table"):
		return ForeignChanged // This server could not read a value as the type of the column here.
	case !strings.HasSuffix(err.File, "connection.c"):
		return ""
	case err.Code == "2F003":
		return ForeignNoPassword
	case err.Routine == "connect_pg_server":
		return connectFailure(err.Detail)
	case !strings.HasPrefix(err.Routine, "pgfdw_"):
		return ""
	}
	switch {
	case strings.HasPrefix(err.Code, "22"):
		return "" // A value of the query, such as a division by zero. It says enough itself.
	case strings.HasPrefix(err.Code, "08"), strings.HasPrefix(err.Code, "57P"):
		return ForeignLost
	case IsCanceledByPerson(err.Code, err.Message):
		return ForeignCanceled
	case err.Code == queryCanceled:
		return ForeignTimedOut
	case err.Code == "42501":
		return ForeignForbidden
	case strings.HasPrefix(err.Code, "42"), err.Code == "3F000":
		return ForeignChanged
	}
	return ForeignFailed
}

// IsCanceledByPerson reports whether someone at a database ended a query. A time limit has the
// same code, and only the message tells them apart. In another language than English, this is
// false.
func IsCanceledByPerson(code, message string) bool {
	return code == queryCanceled && message == "canceling statement due to user request"
}

// connectFailure reads the text of libpq, which has no code. In another language than
// English it is only known that the server cannot be used.
func connectFailure(detail string) ForeignFailure {
	for _, known := range []struct {
		text    string
		failure ForeignFailure
	}{
		{"password authentication failed", ForeignAuthentication},
		{"no pg_hba.conf entry", ForeignAuthentication},
		{"is not permitted to log in", ForeignAuthentication},
		{"authentication method requirement", ForeignAuthentication},
		{"too many connections", ForeignTooMany},
		{"remaining connection slots", ForeignTooMany},
		{"too many clients", ForeignTooMany},
		{"SSL", ForeignTLS},
		{"certificate", ForeignTLS},
		{"permission denied for database", ForeignNoDatabase},
	} {
		if strings.Contains(detail, known.text) {
			return known.failure
		}
	}
	if strings.Contains(detail, `database "`) && strings.Contains(detail, "does not exist") {
		return ForeignNoDatabase
	}
	return ForeignUnreachable
}

// Metadata is where the metadata of this installation is stored, to recognise foreign
// tables that lead there.
type Metadata struct {
	Host     string
	Port     string
	Database string
	Schema   string
}

// Is reports whether this is the address of the metadata, as far as names can tell: another
// name can lead to the same server.
func (m Metadata) Is(host string, port int, database string) bool {
	return strings.EqualFold(host, m.Host) && strconv.Itoa(port) == m.Port && database == m.Database
}

func (m Metadata) parameters() []string { return []string{m.Host, m.Port, m.Database, m.Schema} }

// ServerOption is an expression for one option of a foreign server s. Options can hold
// secrets, so each one that is read has to be named.
func ServerOption(name string) string { return option("s.srvoptions", name) }

// TableOption is the same for a foreign table f.
func TableOption(name string) string { return option("f.ftoptions", name) }

func option(options, name string) string {
	return "(SELECT o.option_value FROM pg_options_to_table(" + options + ") o WHERE o.option_name = '" + name + "')"
}

// foreignTables are the foreign tables of postgres_fdw with the names that they have on the
// other server. Whether they show a Plotgres cannot be seen from here for certain:
//
//   - by_name is for a schema with the default name, which only a Plotgres has, or the
//     schema of this installation in the database that stores it.
//   - by_columns is for columns that no other program has.
//   - perhaps is for any table of the database that stores the metadata, for any schema with
//     its name, and for columns that another program can have too. It can be harmless.
//
// A server without a host, or with a local one, leads to the machine of the data server. Only
// here is it known which that is: with the port of this server, it is this server.
//
// The parameters are those of Metadata, and whether the data server also stores the metadata:
// see inspector.aboutRoles.
var foreignTables = `, foreign_tables AS MATERIALIZED (
	SELECT c.oid, s.oid AS server, names.schema,
		(names.schema = '` + schema.Default + `' OR names.schema = $4::text AND place.is_ours) AS by_name,
		` + hasColumns(`('connections', '{password_ciphertext,key_id}'::text[]), ('instance_settings', '{setup_token_hash}'), ('users', '{password_hash,connect_by_email}'), ('second_factors', '{secret,last_period}')`) + ` AS by_columns,
		(place.is_ours OR place.can_be_ours OR names.schema = $4::text
			OR ` + hasColumns(`('connections', '{password_ciphertext}'::text[]), ('share_links', '{token_hash,dashboard_id}')`) + `) AS perhaps
	FROM pg_foreign_table f
	JOIN pg_class c ON c.oid = f.ftrelid
	JOIN pg_namespace n ON n.oid = c.relnamespace
	JOIN pg_foreign_server s ON s.oid = f.ftserver
	JOIN pg_foreign_data_wrapper w ON w.oid = s.srvfdw AND w.fdwname = 'postgres_fdw'
	CROSS JOIN LATERAL (SELECT
		coalesce(` + TableOption("schema_name") + `, n.nspname::text) AS schema,
		coalesce(` + TableOption("table_name") + `, c.relname::text) AS name) names
	-- Of several hosts, each can be the one. An address takes the place of the name.
	CROSS JOIN LATERAL (SELECT
		string_to_array(translate(lower(concat_ws(',', ` + ServerOption("host") + `, ` + ServerOption("hostaddr") + `)), ' ', ''), ',') AS names,
		string_to_array(lower(coalesce(nullif(` + ServerOption("hostaddr") + `, ''), ` + ServerOption("host") + `, '')), ',') AS used,
		string_to_array(translate(` + ServerOption("port") + `, ' ', ''), ',') AS ports,
		` + ServerOption("service") + ` IS NOT NULL AS by_service, -- A file on the server says where.
		` + ServerOption("dbname") + ` AS database) option
	CROSS JOIN LATERAL (SELECT
		option.used = '{}' OR EXISTS (SELECT FROM unnest(option.used) h WHERE btrim(h) ~ '^(|[/@].*|localhost[.]?|(::ffff:)?127[.][0-9.]+|0[.]0[.]0[.]0|[0:]*:[0:]*1?)$') AS local,
		coalesce($2::text = ANY (option.ports), option.ports IS NULL AND $2::text = '5432') AS our_port,
		coalesce(current_setting('port') = ANY (option.ports), true) AS this_port,
		EXISTS (SELECT FROM pg_database d WHERE d.datname = $3::text) AS database_here) known
	CROSS JOIN LATERAL (SELECT
		lower($1::text) = ANY (option.names) AND known.our_port AS by_address,
		known.local AND known.this_port AND known.database_here AS by_this_server,
		option.by_service OR known.local AND known.our_port AND NOT known.this_port AS unknown) address
	-- Without a database, it is the one with the name of the user there.
	CROSS JOIN LATERAL (SELECT
		coalesce((address.by_address OR address.by_this_server AND $5::text = 'yes') AND option.database = $3::text, false) AS is_ours,
		(address.by_address OR address.by_this_server OR address.unknown) AND coalesce(option.database = $3::text, true) AS can_be_ours) place
)`

// hasColumns is a condition for a foreign table with the name and all the columns of one of
// the known ones, whatever it is called here.
func hasColumns(known string) string {
	return `EXISTS (
			SELECT FROM (VALUES ` + known + `) known (name, columns)
			WHERE known.name = names.name AND known.columns <@ ARRAY(
				SELECT coalesce((SELECT o.option_value FROM pg_options_to_table(a.attfdwoptions) o WHERE o.option_name = 'column_name'), a.attname::text)
				FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped))`
}

// exposedForeignTables are those that show a Plotgres. One table that is recognised by its
// columns gives away the others of its schema.
const exposedForeignTables = `
	SELECT t.oid, true FROM foreign_tables t
	WHERE t.by_name OR EXISTS (SELECT FROM foreign_tables o WHERE o.by_columns AND o.server = t.server AND o.schema = t.schema)`

const readsMetadataServer = `EXISTS (
	SELECT FROM foreign_tables t WHERE t.perhaps AND has_any_column_privilege(r.oid, t.oid, 'SELECT'))`

// ForeignFailureOf returns what is wrong with another database, or nothing if err is not
// about one. It is for errors of statements in a borrowed session.
func ForeignFailureOf(err error) ForeignFailure {
	if server := new(pgconn.PgError); errors.As(err, &server) {
		return foreignFailure(server)
	}
	return ""
}

var foreignMessages = map[ForeignFailure]string{
	ForeignUnreachable:    "The database server cannot reach the other database.",
	ForeignAuthentication: "The other database refused the user or the password.",
	ForeignTLS:            "The database server could not make an encrypted connection to the other database, or did not trust its certificate.",
	ForeignNoDatabase:     "The other server does not have this database, or its user may not connect to it.",
	ForeignTooMany:        "The other database has no free connections for this user.",
	ForeignLost:           "The connection to the other database was lost during the query.",
	ForeignNoMapping:      "A user mapping for the other database is missing: that of the user of this connection, or of the owner of a view.",
	ForeignNoPassword:     "The user mapping for the other database has no password, or the other database did not ask for it.",
	ForeignChanged:        "A table of the other database is not there any more, or it changed since it was imported.",
	ForeignForbidden:      "The user on the other database may not read one of the tables.",
	ForeignTimedOut:       "The other database stopped the query, because it took longer than that database allows.",
	ForeignCanceled:       "Someone cancelled the query on the other database.",
	ForeignFailed:         "The other database could not answer the query.",
}

// Message says what happened without a name or an address, so that anyone can read it.
func (f ForeignFailure) Message() string { return foreignMessages[f] }

// IsPassing reports whether the same query can work a little later without a change.
func (f ForeignFailure) IsPassing() bool {
	return f == ForeignUnreachable || f == ForeignTooMany || f == ForeignLost
}
