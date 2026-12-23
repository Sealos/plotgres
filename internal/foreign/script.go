// Package foreign helps administrators to combine databases with postgres_fdw. It writes the
// SQL that a database administrator runs, and checks what is there afterwards.
//
// Plotgres never runs that SQL: it only reads the databases that people connect.
package foreign

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/server"
)

const (
	// password and certificatePath stand where somebody has to write something. They have no
	// quotes, so that PostgreSQL refuses the SQL as long as they are there.
	password        = "<password>"
	certificatePath = "<path of the certificate>"

	maxNameBytes = 63
	maxTables    = 1000

	// undoTag quotes a block of code, so no name in it may contain it.
	undoTag = "$undo$"
)

// Setup is what someone chose about another database, whose tables are to appear as foreign
// tables next to those of a connection.
type Setup struct {
	// Host and Port are where the database server of the connection finds the other one,
	// which can differ from where Plotgres finds it.
	Host     string         `json:"host"`
	Port     int            `json:"port"`
	Database string         `json:"database"`
	TLSMode  pgdial.TLSMode `json:"tls_mode"`
	// CertificateFile is a file of the database server of the connection, or "system".
	CertificateFile string `json:"certificate_file"`
	// RemoteRole is made on the other server.
	RemoteRole string `json:"remote_role"`
	// Server and LocalSchema are made in the database of the connection.
	Server      string   `json:"server"`
	LocalSchema string   `json:"local_schema"`
	Schemas     []Schema `json:"schemas"`
}

// Schema is one of the other database. Without tables, all of them are meant.
type Schema struct {
	Name   string   `json:"name"`
	Tables []string `json:"tables"`
}

// here is what the SQL depends on in the database of the connection.
type here struct {
	database         string
	role             string
	version          int // such as 180001
	maxConnections   int
	statementTimeout time.Duration
	hasExtension     bool
}

// Scripts are the SQL for both sides, and what takes it back.
type Scripts struct {
	// There is for the other database and comes first, Here for that of the connection.
	There string `json:"there"`
	Here  string `json:"here"`
	// UndoHere comes before UndoThere.
	UndoHere  string `json:"undo_here"`
	UndoThere string `json:"undo_there"`
}

func (s Setup) validate() error {
	if err := server.CheckNumber("port", s.Port, 1, 65535); err != nil {
		return err
	}
	for _, name := range []struct{ field, value string }{
		{"database", s.Database}, {"remote_role", s.RemoteRole}, {"server", s.Server}, {"local_schema", s.LocalSchema},
	} {
		if err := checkName(name.field, name.value); err != nil {
			return err
		}
	}
	target := pgdial.Target{Host: s.Host, Port: uint16(s.Port), Database: s.Database, Username: s.RemoteRole, TLSMode: s.TLSMode} //nolint:gosec // Checked above.
	if err := target.Validate(); err != nil {
		return server.Invalid("invalid_host", "The host must be a name or an IP address, without a port, and the TLS mode one of the list.")
	}
	if strings.HasPrefix(s.LocalSchema, "pg_") || s.LocalSchema == "information_schema" {
		return server.Invalid("invalid_local_schema", "PostgreSQL keeps this name for itself. Choose another name for the schema.")
	}
	if strings.HasPrefix(s.RemoteRole, "pg_") || slices.Contains([]string{"public", "none"}, s.RemoteRole) {
		return server.Invalid("invalid_remote_role", "PostgreSQL keeps this name for itself. Choose another name for the user.")
	}
	if strings.Contains(s.LocalSchema+s.Server, undoTag) {
		return server.Invalid("invalid_server", "The names must not contain "+undoTag+".")
	}
	if err := server.CheckLine("certificate_file", s.CertificateFile, 0, 1000); err != nil {
		return err
	}
	return s.validateTables()
}

func (s Setup) validateTables() error {
	if len(s.Schemas) == 0 {
		return server.Invalid("invalid_schemas", "Choose at least one schema or table.")
	}
	// All of them come into one schema here.
	from := map[string]string{}
	seen := map[string]bool{}
	for _, schema := range s.Schemas {
		if err := checkName("schemas", schema.Name); err != nil {
			return err
		}
		if seen[schema.Name] {
			return server.Invalid("invalid_schemas", fmt.Sprintf("The schema %s is there twice.", schema.Name))
		}
		seen[schema.Name] = true
		for _, table := range schema.Tables {
			if err := checkName("schemas", table); err != nil {
				return err
			}
			if other, taken := from[table]; taken {
				return server.Invalid("invalid_schemas", fmt.Sprintf("Both %s and %s have a table %s, and only one of them can be in the new schema. "+
					"Add them one after the other, with a schema and a server of their own.", other, schema.Name, table))
			}
			from[table] = schema.Name
		}
	}
	if len(from) > maxTables {
		return server.Invalid("invalid_schemas", fmt.Sprintf("Choose at most %d tables, or whole schemas.", maxTables))
	}
	return nil
}

// checkName refuses what could look like something else to the person who reads the SQL. The
// names of tables come from another database, where somebody else chose them.
func checkName(field, value string) error {
	code := "invalid_" + field
	if value == "" || len(value) > maxNameBytes {
		return server.Invalid(code, fmt.Sprintf("Each name must have 1 to %d bytes.", maxNameBytes))
	}
	if strings.ContainsFunc(value, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029'
	}) {
		return server.Invalid(code, "A name with line breaks or invisible characters has to be written by hand.")
	}
	return nil
}

func name(parts ...string) string { return pgx.Identifier(parts).Sanitize() }

// literal quotes a text whatever standard_conforming_strings says.
func literal(text string) string {
	quoted := "'" + strings.ReplaceAll(text, "'", "''") + "'"
	if strings.Contains(text, `\`) {
		return "E" + strings.ReplaceAll(quoted, `\`, `\\`)
	}
	return quoted
}

// comment puts a text into the line of a comment, which it must not end.
func comment(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
}

// seconds is a time as a setting of PostgreSQL.
func seconds(d time.Duration) string { return fmt.Sprintf("'%ds'", int(d.Seconds())) }

// scripts writes the SQL. ADR 25 has the reason for each setting.
func (s Setup) scripts(h here) Scripts {
	return Scripts{There: s.there(h), Here: s.here(h), UndoHere: s.undoHere(h), UndoThere: s.undoThere()}
}

func (s Setup) place() string {
	return fmt.Sprintf("the database %s on %s, port %d", s.Database, s.Host, s.Port)
}

func (s Setup) there(h here) string {
	role := name(s.RemoteRole)
	// The transaction waits there while this side works on what it has, so this limit has to
	// be longer than a query may take. It is for a server that disappeared.
	idle := h.statementTimeout + time.Minute
	var b strings.Builder
	fmt.Fprintf(&b, "-- Part 1 of 2: run this in %s, as an administrator.\n", s.place())
	fmt.Fprintf(&b, "-- Put a new password in single quotes in the place of %s.\n", password)
	b.WriteString("BEGIN;\n\n")
	b.WriteString("-- A user for this purpose only. Each query here uses one of its connections.\n")
	fmt.Fprintf(&b, "CREATE ROLE %s LOGIN CONNECTION LIMIT %d PASSWORD %s;\n\n", role, 2*h.maxConnections, password)
	b.WriteString("-- A read-only query on the other side does not make this side read-only, but this does.\n")
	fmt.Fprintf(&b, "ALTER ROLE %s SET default_transaction_read_only = on;\n", role)
	b.WriteString("-- What ends here if the other side cannot end it.\n")
	fmt.Fprintf(&b, "ALTER ROLE %s SET statement_timeout = %s;\n", role, seconds(h.statementTimeout))
	fmt.Fprintf(&b, "ALTER ROLE %s SET lock_timeout = '5s';\n", role)
	fmt.Fprintf(&b, "ALTER ROLE %s SET idle_in_transaction_session_timeout = %s;\n\n", role, seconds(idle))
	b.WriteString("-- Everyone who may use the connection in Plotgres can read what is granted here.\n")
	fmt.Fprintf(&b, "GRANT CONNECT ON DATABASE %s TO %s;\n", name(s.Database), role)
	for _, schema := range s.Schemas {
		fmt.Fprintf(&b, "GRANT USAGE ON SCHEMA %s TO %s;\n", name(schema.Name), role)
		fmt.Fprintf(&b, "GRANT SELECT ON %s TO %s;\n", schema.all(), role)
	}
	b.WriteString("\nCOMMIT;\n")
	return b.String()
}

// all names the tables for GRANT and REVOKE.
func (s Schema) all() string {
	if len(s.Tables) == 0 {
		return "ALL TABLES IN SCHEMA " + name(s.Name)
	}
	names := make([]string, len(s.Tables))
	for i, table := range s.Tables {
		names[i] = name(s.Name, table)
	}
	return strings.Join(names, ",\n    ")
}

type serverOption struct{ name, value string }

func (s Setup) options(h here) string {
	options := []serverOption{
		{"host", literal(s.Host)},
		{"port", literal(fmt.Sprint(s.Port))},
		{"dbname", literal(s.Database)},
		{"sslmode", literal(string(s.TLSMode))},
	}
	verified := s.TLSMode == pgdial.TLSVerifyFull || s.TLSMode == pgdial.TLSVerifyCA
	switch {
	case verified && s.CertificateFile == "":
		options = append(options, serverOption{"sslrootcert", certificatePath})
	case verified:
		options = append(options, serverOption{"sslrootcert", literal(s.CertificateFile)})
	case h.version >= 160000:
		// Whoever pretends to be the server must not get the password itself.
		options = append(options, serverOption{"require_auth", "'scram-sha-256,md5'"})
	}
	options = append(options,
		serverOption{"connect_timeout", "'10'"}, // From PostgreSQL 16 on, only tcp_user_timeout ends connecting.
		serverOption{"keepalives_idle", "'30'"},
		serverOption{"keepalives_interval", "'10'"},
		serverOption{"keepalives_count", "'3'"},
		serverOption{"tcp_user_timeout", "'15000'"},
		serverOption{"keep_connections", "'off'"},
		serverOption{"use_remote_estimate", "'true'"},
		serverOption{"fetch_size", "'1000'"},
		serverOption{"updatable", "'false'"},
		serverOption{"truncatable", "'false'"},
	)
	lines := make([]string, len(options))
	for i, o := range options {
		lines[i] = "    " + o.name + " " + o.value
	}
	return strings.Join(lines, ",\n")
}

func (s Setup) here(h here) string {
	server, schema, role := name(s.Server), name(s.LocalSchema), name(h.role)
	credentials := fmt.Sprintf("OPTIONS (user %s, password %s)", literal(s.RemoteRole), password)
	var b strings.Builder
	fmt.Fprintf(&b, "-- Part 2 of 2: run this in the database %s of this connection, as an administrator.\n", comment(h.database))
	fmt.Fprintf(&b, "-- Put the password from part 1 in single quotes in the place of %s. It is there twice.\n", password)
	if strings.Contains(s.options(h), certificatePath) {
		fmt.Fprintf(&b, "-- Put the path of a file on this database server in single quotes in the place of\n-- %s. It has the certificates that this server trusts.\n", certificatePath)
	}
	b.WriteString("BEGIN;\n\n")
	b.WriteString("CREATE EXTENSION IF NOT EXISTS postgres_fdw;\n\n")
	fmt.Fprintf(&b, "CREATE SERVER %s FOREIGN DATA WRAPPER postgres_fdw OPTIONS (\n%s\n);\n\n", server, s.options(h))
	b.WriteString("-- Only for the import, so it is removed again below.\n")
	fmt.Fprintf(&b, "CREATE USER MAPPING FOR CURRENT_USER SERVER %s\n    %s;\n", server, credentials)
	fmt.Fprintf(&b, "CREATE SCHEMA %s;\n", schema)
	for _, remote := range s.Schemas {
		fmt.Fprintf(&b, "IMPORT FOREIGN SCHEMA %s", name(remote.Name))
		if len(remote.Tables) > 0 {
			tables := make([]string, len(remote.Tables))
			for i, table := range remote.Tables {
				tables[i] = name(table)
			}
			fmt.Fprintf(&b, " LIMIT TO (\n    %s\n)", strings.Join(tables, ",\n    "))
		}
		fmt.Fprintf(&b, "\n    FROM SERVER %s INTO %s;\n", server, schema)
	}
	fmt.Fprintf(&b, "DROP USER MAPPING FOR CURRENT_USER SERVER %s;\n\n", server)
	b.WriteString("-- For the user of the connection, and nobody else. Do not grant it USAGE on the server:\n-- everyone who writes SQL on the connection could then read the password.\n")
	fmt.Fprintf(&b, "CREATE USER MAPPING FOR %s SERVER %s\n    %s;\n", role, server, credentials)
	fmt.Fprintf(&b, "GRANT USAGE ON SCHEMA %s TO %s;\n", schema, role)
	fmt.Fprintf(&b, "GRANT SELECT ON ALL TABLES IN SCHEMA %s TO %s;\n", schema, role)
	b.WriteString("\nCOMMIT;\n")
	return b.String()
}

// undoHere stops if something that was made later needs the tables, such as a view.
func (s Setup) undoHere(h here) string {
	server, schema := name(s.Server), name(s.LocalSchema)
	var b strings.Builder
	fmt.Fprintf(&b, "-- Undo, part 1 of 2: run this in the database %s of this connection, as an administrator.\n", comment(h.database))
	b.WriteString("-- It stops, and changes nothing, if a view or something else still uses the tables.\nBEGIN;\n\n")
	fmt.Fprintf(&b, `DO %[1]s
DECLARE
    imported regclass;
BEGIN
    FOR imported IN
        SELECT c.oid FROM pg_foreign_table f
        JOIN pg_foreign_server s ON s.oid = f.ftserver
        JOIN pg_class c ON c.oid = f.ftrelid
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE s.srvname = %[2]s AND n.nspname = %[3]s
    LOOP
        EXECUTE format('DROP FOREIGN TABLE %%s', imported);
    END LOOP;
END
%[1]s;
`, undoTag, literal(s.Server), literal(s.LocalSchema))
	fmt.Fprintf(&b, "DROP SCHEMA %s;\n", schema)
	fmt.Fprintf(&b, "DROP USER MAPPING IF EXISTS FOR %s SERVER %s;\n", name(h.role), server)
	fmt.Fprintf(&b, "DROP SERVER %s;\n", server)
	if h.hasExtension {
		b.WriteString("-- The extension was there already. If nothing else needs it:\n-- DROP EXTENSION postgres_fdw;\n")
	} else {
		// Another database can have been added since this was written.
		b.WriteString(`DO ` + undoTag + `
BEGIN
    IF NOT EXISTS (
        SELECT FROM pg_foreign_server s JOIN pg_foreign_data_wrapper w ON w.oid = s.srvfdw
        WHERE w.fdwname = 'postgres_fdw'
    ) THEN
        DROP EXTENSION postgres_fdw;
    END IF;
END
` + undoTag + ";\n")
	}
	b.WriteString("\nCOMMIT;\n")
	return b.String()
}

func (s Setup) undoThere() string {
	role := name(s.RemoteRole)
	var b strings.Builder
	fmt.Fprintf(&b, "-- Undo, part 2 of 2: run this in %s, as an administrator.\nBEGIN;\n\n", s.place())
	for _, schema := range s.Schemas {
		fmt.Fprintf(&b, "REVOKE SELECT ON %s FROM %s;\n", schema.all(), role)
		fmt.Fprintf(&b, "REVOKE USAGE ON SCHEMA %s FROM %s;\n", name(schema.Name), role)
	}
	fmt.Fprintf(&b, "REVOKE CONNECT ON DATABASE %s FROM %s;\n", name(s.Database), role)
	fmt.Fprintf(&b, "DROP ROLE %s;\n\nCOMMIT;\n", role)
	return b.String()
}
