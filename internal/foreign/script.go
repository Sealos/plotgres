// Package foreign helps administrators to combine databases with postgres_fdw. It writes the
// SQL that a database administrator runs, and checks what is there afterwards.
//
// Plotgres never runs that SQL: it only reads the databases that people connect.
package foreign

import (
	"crypto/rand"
	"fmt"
	"regexp"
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

	// begin starts each script. Others can put functions, operators and types into schemas of
	// the usual search path, and an administrator would run them. What the scripts call has the
	// name of its schema too. Only the types of imported tables depend on this alone.
	begin = "BEGIN;\nSET LOCAL search_path = pg_catalog, pg_temp;\n\n"

	// extensionComment marks the extension if a script installed it, for the last undo.
	extensionComment = "Installed by the SQL of Plotgres"
)

var setupCode = regexp.MustCompile("^[a-z0-9]{6,16}$")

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
	// Code is part of the names and comments of what the SQL makes, so that the undo touches
	// nothing else. Without one there is a new one: only who wants the undo of a setup again
	// gives that of then.
	Code string `json:"setup"`
	// RemoteRole is made on the other server. If it is empty, complete gives it a new name.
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

// complete adds the names that nobody chose. It comes after validate.
func (s *Setup) complete(database string) {
	if s.Code == "" {
		s.Code = strings.ToLower(rand.Text())[:8]
	}
	if s.RemoteRole == "" {
		s.RemoteRole = newName(database, s.Server) + "_" + s.Code
	}
}

// owner is the role that gets the new tables here. ANALYZE and views use the user mapping of
// the owner, and that of an administrator should not have to stay.
func (s Setup) owner() string { return newName(s.Server) + "_" + s.Code + "_owner" }

// marker is the comment of everything that the undo removes.
func (s Setup) marker() string {
	return "Made by the SQL of Plotgres, setup " + s.Code + ". The SQL that undoes it looks for this comment."
}

var notSimple = regexp.MustCompile("[^a-z0-9]+")

// newName is made of others, so that people recognise what it is for.
func newName(others ...string) string {
	name := "plotgres"
	for _, other := range others {
		other = strings.Trim(notSimple.ReplaceAllString(strings.ToLower(other), "_"), "_")
		if other != "" {
			name += "_" + strings.TrimRight(other[:min(len(other), 18)], "_")
		}
	}
	return name
}

func (s Setup) validate() error {
	if err := server.CheckNumber("port", s.Port, 1, 65535); err != nil {
		return err
	}
	if s.Code != "" && !setupCode.MatchString(s.Code) {
		return server.Invalid("invalid_setup", "The code of a setup has 6 to 16 small letters and digits.")
	}
	names := []struct{ field, value string }{{"database", s.Database}, {"server", s.Server}, {"local_schema", s.LocalSchema}}
	if s.RemoteRole != "" {
		names = append(names, struct{ field, value string }{"remote_role", s.RemoteRole})
	}
	for _, name := range names {
		if err := checkName(name.field, name.value); err != nil {
			return err
		}
	}
	target := pgdial.Target{Host: s.Host, Port: uint16(s.Port), Database: s.Database, Username: "any", TLSMode: s.TLSMode} //nolint:gosec // Checked above.
	if err := target.Validate(); err != nil {
		return server.Invalid("invalid_host", "The host must be a name or an IP address, without a port, and the TLS mode one of the list.")
	}
	if strings.HasPrefix(s.LocalSchema, "pg_") || s.LocalSchema == "information_schema" {
		return server.Invalid("invalid_local_schema", "PostgreSQL keeps this name for itself. Choose another name for the schema.")
	}
	if strings.HasPrefix(s.RemoteRole, "pg_") || slices.Contains([]string{"public", "none"}, s.RemoteRole) {
		return server.Invalid("invalid_remote_role", "PostgreSQL keeps this name for itself. Choose another name for the user.")
	}
	if strings.Contains(s.LocalSchema+" "+s.Server+" "+s.RemoteRole, undoTag) {
		return server.Invalid("invalid_server", "The names must not contain "+undoTag+".")
	}
	if err := server.CheckLine("certificate_file", s.CertificateFile, 0, 1000); err != nil {
		return err
	}
	if err := checkVisible("certificate_file", s.CertificateFile); err != nil {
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
			other, taken := from[table]
			if taken && other == schema.Name {
				return server.Invalid("invalid_schemas", fmt.Sprintf("The table %s of %s is there twice.", table, schema.Name))
			}
			if taken {
				return server.Invalid("invalid_schemas", fmt.Sprintf("Both %s and %s have a table %s, and only one of them can be in the new schema. "+
					"Add them one after the other. Each time needs another schema and another server, and gets a user of its own on the other side.", other, schema.Name, table))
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
	return checkVisible(field, value)
}

// checkVisible says where a text has a character that nobody sees. Two names that look the
// same would otherwise be two different tables.
func checkVisible(field, value string) error {
	at := 0
	for _, r := range value {
		at++
		if isInvisible(r) {
			return server.Invalid("invalid_"+field, fmt.Sprintf("Character %d of “%s” is invisible (U+%04X). SQL for such a name has to be written by hand, "+
				"after someone has made sure that it is the right one.", at, visible(value), r))
		}
	}
	return nil
}

// isInvisible is also about characters that change the order of others, line breaks, and
// spaces that look like the usual one.
func isInvisible(r rune) bool {
	return r != ' ' && unicode.In(r, unicode.Cc, unicode.Cf, unicode.Z, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// visible writes such characters as their numbers.
func visible(text string) string {
	var b strings.Builder
	for _, r := range text {
		if isInvisible(r) {
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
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
	b.WriteString(begin)
	b.WriteString("-- A user for this purpose only. Each query here uses one of its connections.\n")
	fmt.Fprintf(&b, "CREATE ROLE %s LOGIN CONNECTION LIMIT %d PASSWORD %s;\n", role, 2*h.maxConnections, password)
	fmt.Fprintf(&b, "COMMENT ON ROLE %s IS %s;\n\n", role, literal(s.marker()))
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
	server, schema, role, owner := name(s.Server), name(s.LocalSchema), name(h.role), name(s.owner())
	credentials := fmt.Sprintf("OPTIONS (user %s, password %s)", literal(s.RemoteRole), password)
	marker := literal(s.marker())
	var b strings.Builder
	fmt.Fprintf(&b, "-- Part 2 of 2: run this in the database %s of this connection, as an administrator.\n", visible(h.database))
	fmt.Fprintf(&b, "-- Put the password from part 1 in single quotes in the place of %s. It is there twice.\n", password)
	if strings.Contains(s.options(h), certificatePath) {
		fmt.Fprintf(&b, "-- Put the path of a file on this database server in single quotes in the place of\n-- %s. It has the certificates that this server trusts.\n", certificatePath)
	}
	b.WriteString(begin)
	fmt.Fprintf(&b, `DO %[1]s
BEGIN
    IF NOT EXISTS (SELECT FROM pg_catalog.pg_extension e WHERE e.extname OPERATOR(pg_catalog.=) 'postgres_fdw') THEN
        CREATE EXTENSION postgres_fdw SCHEMA pg_catalog;
        BEGIN
            COMMENT ON EXTENSION postgres_fdw IS '%[2]s';
        EXCEPTION WHEN insufficient_privilege THEN
            NULL; -- It belongs to the provider of the database. Then the undo leaves it here.
        END;
    END IF;
END
%[1]s;

`, undoTag, extensionComment)
	b.WriteString("-- The owner of the new tables, as which nobody can sign in. ANALYZE and views use the user\n-- mapping of an owner, so you do not need one.\n")
	fmt.Fprintf(&b, "CREATE ROLE %s NOLOGIN;\n", owner)
	fmt.Fprintf(&b, "COMMENT ON ROLE %s IS %s;\n", owner, marker)
	fmt.Fprintf(&b, "GRANT %s TO CURRENT_USER;\n\n", owner)
	fmt.Fprintf(&b, "CREATE SERVER %s FOREIGN DATA WRAPPER postgres_fdw OPTIONS (\n%s\n);\n", server, s.options(h))
	fmt.Fprintf(&b, "COMMENT ON SERVER %s IS %s;\n", server, marker)
	fmt.Fprintf(&b, "GRANT USAGE ON FOREIGN SERVER %s TO %s;\n", server, owner)
	fmt.Fprintf(&b, "CREATE USER MAPPING FOR %s SERVER %s\n    %s;\n\n", owner, server, credentials)
	b.WriteString("-- For the user of the connection. Do not grant it USAGE on the server: everyone who writes\n-- SQL on the connection could then read the password.\n")
	fmt.Fprintf(&b, "CREATE USER MAPPING FOR %s SERVER %s\n    %s;\n\n", role, server, credentials)
	fmt.Fprintf(&b, "CREATE SCHEMA %s AUTHORIZATION %s;\n", schema, owner)
	fmt.Fprintf(&b, "COMMENT ON SCHEMA %s IS %s;\n\n", schema, marker)
	b.WriteString("-- The rest happens as the owner, until the end of the transaction.\n")
	fmt.Fprintf(&b, "SET LOCAL ROLE %s;\n", owner)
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
	fmt.Fprintf(&b, "GRANT USAGE ON SCHEMA %s TO %s;\n", schema, role)
	fmt.Fprintf(&b, "GRANT SELECT ON ALL TABLES IN SCHEMA %s TO %s;\n", schema, role)
	b.WriteString("\nCOMMIT;\n")
	return b.String()
}

// undoHere stops if one of the names belongs to something else, or if something that was made
// later needs the tables, such as a view.
func (s Setup) undoHere(h here) string {
	server, schema, owner := name(s.Server), name(s.LocalSchema), name(s.owner())
	var b strings.Builder
	fmt.Fprintf(&b, "-- Undo, part 1 of 2: run this in the database %s of this connection, as an administrator.\n", visible(h.database))
	b.WriteString("-- It stops, and changes nothing, if a view or something else still uses the tables, or if\n-- the server, the schema or the owner is not of this setup.\n")
	b.WriteString(begin)
	fmt.Fprintf(&b, `DO %[1]s
DECLARE
    command pg_catalog.text;
BEGIN
    IF NOT EXISTS (
        SELECT FROM pg_catalog.pg_foreign_server s, pg_catalog.pg_namespace n, pg_catalog.pg_roles r
        WHERE s.srvname OPERATOR(pg_catalog.=) %[2]s
            AND pg_catalog.obj_description(s.oid, 'pg_foreign_server') OPERATOR(pg_catalog.=) %[5]s
            AND n.nspname OPERATOR(pg_catalog.=) %[3]s
            AND pg_catalog.obj_description(n.oid, 'pg_namespace') OPERATOR(pg_catalog.=) %[5]s
            AND r.rolname OPERATOR(pg_catalog.=) %[4]s
            AND pg_catalog.shobj_description(r.oid, 'pg_authid') OPERATOR(pg_catalog.=) %[5]s
    ) THEN
        RAISE EXCEPTION 'This database does not have the setup %[6]s, so nothing was changed.'
            USING HINT = 'If part 2 of the setup failed, there is nothing to undo here. Names that are there belong to something else, or somebody changed their comments.';
    END IF;
    FOR command IN
        SELECT pg_catalog.format('DROP FOREIGN TABLE %%I.%%I', n.nspname, c.relname)
        FROM pg_catalog.pg_foreign_table f
        JOIN pg_catalog.pg_foreign_server s ON s.oid OPERATOR(pg_catalog.=) f.ftserver
        JOIN pg_catalog.pg_class c ON c.oid OPERATOR(pg_catalog.=) f.ftrelid
        JOIN pg_catalog.pg_namespace n ON n.oid OPERATOR(pg_catalog.=) c.relnamespace
        WHERE s.srvname OPERATOR(pg_catalog.=) %[2]s AND n.nspname OPERATOR(pg_catalog.=) %[3]s
    LOOP
        EXECUTE command;
    END LOOP;
END
%[1]s;
`, undoTag, literal(s.Server), literal(s.LocalSchema), literal(s.owner()), literal(s.marker()), s.Code)
	fmt.Fprintf(&b, "DROP SCHEMA %s;\n", schema)
	fmt.Fprintf(&b, "DROP USER MAPPING IF EXISTS FOR %s SERVER %s;\n", name(h.role), server)
	fmt.Fprintf(&b, "DROP USER MAPPING IF EXISTS FOR %s SERVER %s;\n", owner, server)
	fmt.Fprintf(&b, "DROP SERVER %s;\n", server)
	fmt.Fprintf(&b, `-- What somebody granted to the owner later goes too, but nothing that it owns.
DO %[1]s
BEGIN
    IF EXISTS (
        SELECT FROM pg_catalog.pg_shdepend d
        JOIN pg_catalog.pg_roles r ON r.oid OPERATOR(pg_catalog.=) d.refobjid
        WHERE d.refclassid OPERATOR(pg_catalog.=) 'pg_catalog.pg_authid'::pg_catalog.regclass
            AND d.deptype OPERATOR(pg_catalog.=) 'o' AND r.rolname OPERATOR(pg_catalog.=) %[2]s
    ) THEN
        RAISE EXCEPTION 'The owner of the tables still owns something else, so nothing was changed.'
            USING HINT = 'Drop it, such as a view, or give it another owner.';
    END IF;
END
%[1]s;
DROP OWNED BY %[3]s;
DROP ROLE %[3]s;

`, undoTag, literal(s.owner()), owner)
	fmt.Fprintf(&b, `-- The extension goes with the last server, if SQL of Plotgres installed it.
DO %[1]s
BEGIN
    IF EXISTS (
        SELECT FROM pg_catalog.pg_extension e
        WHERE e.extname OPERATOR(pg_catalog.=) 'postgres_fdw'
            AND pg_catalog.obj_description(e.oid, 'pg_extension') OPERATOR(pg_catalog.=) '%[2]s'
    ) THEN
        DROP EXTENSION postgres_fdw;
    END IF;
EXCEPTION WHEN dependent_objects_still_exist OR insufficient_privilege THEN
    NULL; -- Something else uses it, or somebody else installed it.
END
%[1]s;
`, undoTag, extensionComment)
	b.WriteString("\nCOMMIT;\n")
	return b.String()
}

func (s Setup) undoThere() string {
	role := name(s.RemoteRole)
	var b strings.Builder
	fmt.Fprintf(&b, "-- Undo, part 2 of 2: run this in %s, as an administrator.\n", s.place())
	b.WriteString("-- It stops, and changes nothing, if the user is not of this setup.\n")
	b.WriteString(begin)
	fmt.Fprintf(&b, `DO %[1]s
BEGIN
    IF NOT EXISTS (
        SELECT FROM pg_catalog.pg_roles r
        WHERE r.rolname OPERATOR(pg_catalog.=) %[2]s
            AND pg_catalog.shobj_description(r.oid, 'pg_authid') OPERATOR(pg_catalog.=) %[3]s
    ) THEN
        RAISE EXCEPTION 'This server does not have the user of the setup %[4]s, so nothing was changed.'
            USING HINT = 'If part 1 of the setup failed, there is nothing to undo here. A user with this name belongs to something else, or somebody changed its comment.';
    END IF;
END
%[1]s;
`, undoTag, literal(s.RemoteRole), literal(s.marker()), s.Code)
	for _, schema := range s.Schemas {
		fmt.Fprintf(&b, "REVOKE SELECT ON %s FROM %s;\n", schema.all(), role)
		fmt.Fprintf(&b, "REVOKE USAGE ON SCHEMA %s FROM %s;\n", name(schema.Name), role)
	}
	fmt.Fprintf(&b, "REVOKE CONNECT ON DATABASE %s FROM %s;\n", name(s.Database), role)
	fmt.Fprintf(&b, "DROP ROLE %s;\n\nCOMMIT;\n", role)
	return b.String()
}
