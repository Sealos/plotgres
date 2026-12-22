package query

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/pgdial"
)

// WarningCode says what a role can do that a reporting role should not.
type WarningCode string

// Warnings.
const (
	WarnSuperuser      WarningCode = "superuser"
	WarnExecuteProgram WarningCode = "execute_server_program"
	WarnReadFiles      WarningCode = "read_server_files"
	WarnWriteFiles     WarningCode = "write_server_files"
	WarnWrite          WarningCode = "write"
	// WarnReplication means that the role can read every change to the database
	// by logical decoding, and create replication slots that fill its disk.
	WarnReplication WarningCode = "replication"
	// WarnRLSOwner is reported only for connections that expose the user's
	// identity: a table's owner is exempt from its policies unless forced.
	WarnRLSOwner WarningCode = "row_security_owner"
)

// Warning names a role with a risky ability: the connection's own, or one that
// it can switch to.
type Warning struct {
	Code WarningCode
	Role string
}

// Report describes a server and what the connection's role can do there.
type Report struct {
	ServerVersion string
	Warnings      []Warning
}

// RefusalReason says why a connection cannot be used at all.
type RefusalReason string

// Reasons.
const (
	RefusedMetadata    RefusalReason = "reads_metadata"
	RefusedServerFiles RefusalReason = "reads_metadata_files"
	RefusedIdentity    RefusalReason = "bypasses_row_security"
	RefusedVersion     RefusalReason = "server_version"
)

// RefusedError means that using the connection would defeat a protection.
type RefusedError struct {
	Reason RefusalReason
	Role   string
}

func (e *RefusedError) Error() string {
	switch e.Reason {
	case RefusedMetadata:
		return fmt.Sprintf("role %q can read the Plotgres metadata, including password hashes; use a role without that access", e.Role)
	case RefusedServerFiles:
		return fmt.Sprintf("role %q can reach the files of the server that stores the Plotgres metadata; use a role without that access", e.Role)
	case RefusedIdentity:
		return fmt.Sprintf("role %q is not subject to row-level security; use a role that is not a superuser and has neither BYPASSRLS nor REPLICATION", e.Role)
	case RefusedVersion:
		return "the server must run PostgreSQL 14 or later"
	}
	return "the connection is refused"
}

const minimumVersion = 140000

// reachableRoles lists the session's role and every role it can switch to. SET
// ROLE checks the session's role, not the current one, so one step finds them
// all. A superuser can become anyone, but nobody can do more than it already can.
//
// %s is the privilege that SET ROLE requires. From version 16 a membership can
// exclude it, and before that the name SET is an error.
const reachableRoles = `
WITH session AS (
	SELECT oid, rolsuper FROM pg_roles WHERE rolname = session_user
), reachable AS MATERIALIZED (
	SELECT r.oid, r.rolname, r.rolsuper, r.rolbypassrls, r.rolreplication, r.oid <> session.oid AS other
	FROM pg_roles r, session
	WHERE r.oid = session.oid OR NOT session.rolsuper AND pg_has_role(session.oid, r.oid, '%s')
)`

// firstRole is a subquery for one role that meets a condition, preferring the
// session's own.
func firstRole(condition string) string {
	return "(SELECT r.rolname FROM reachable r WHERE " + condition + " ORDER BY r.other, r.rolname LIMIT 1)"
}

func memberOf(role string) string {
	return "EXISTS (SELECT FROM pg_roles g WHERE g.rolname = '" + role + "' AND pg_has_role(r.oid, g.oid, 'USAGE'))"
}

const (
	// Views and materialized views over the tables count as well. USAGE on the
	// schema is ignored: relying on its absence would be fragile. Replication
	// reads changes to every table without any privilege on it.
	readsMetadata = `EXISTS (
		SELECT FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'plotgres' AND c.relkind IN ('r', 'p', 'v', 'm', 'f')
			AND EXISTS (SELECT FROM pg_class m WHERE m.relnamespace = n.oid AND m.relname = 'schema_migrations')
			AND (r.rolreplication OR has_any_column_privilege(r.oid, c.oid, 'SELECT')))`

	// These functions read any file of the database, also without membership.
	runsFileFunctions = `EXISTS (
		SELECT FROM pg_proc p
		WHERE p.pronamespace = 'pg_catalog'::regnamespace AND p.proname IN ('pg_read_file', 'pg_read_binary_file')
			AND has_function_privilege(r.oid, p.oid, 'EXECUTE'))`

	writesTables = `EXISTS (
		SELECT FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'p', 'v', 'f') AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
			AND (has_table_privilege(r.oid, c.oid, 'INSERT, UPDATE, DELETE, TRUNCATE')
				OR has_any_column_privilege(r.oid, c.oid, 'INSERT, UPDATE')))`

	ownsUnforcedTables = `EXISTS (
		SELECT FROM pg_class c
		WHERE c.relrowsecurity AND NOT c.relforcerowsecurity AND pg_has_role(r.oid, c.relowner, 'USAGE'))`
)

var (
	refusalSQL = reachableRoles + " SELECT " +
		firstRole(readsMetadata) + ", " +
		firstRole("r.rolsuper OR "+memberOf("pg_execute_server_program")+" OR "+memberOf("pg_read_server_files")+
			" OR "+memberOf("pg_write_server_files")+" OR "+runsFileFunctions) + ", " +
		firstRole("r.rolsuper OR r.rolbypassrls OR r.rolreplication")

	warningSQL = reachableRoles + " SELECT " +
		firstRole("r.rolsuper") + ", " +
		firstRole(memberOf("pg_execute_server_program")) + ", " +
		firstRole(memberOf("pg_read_server_files")+" OR "+runsFileFunctions) + ", " +
		firstRole(memberOf("pg_write_server_files")) + ", " +
		firstRole("r.rolsuper OR "+memberOf("pg_write_all_data")+" OR "+writesTables) + ", " +
		firstRole("r.rolsuper OR r.rolreplication") + ", " +
		firstRole(ownsUnforcedTables)

	// In the order of the columns of warningSQL.
	warningCodes = []WarningCode{WarnSuperuser, WarnExecuteProgram, WarnReadFiles, WarnWriteFiles, WarnWrite, WarnReplication, WarnRLSOwner}
)

// inspector examines one open connection inside a read-only transaction.
type inspector struct {
	pg      *pgconn.PgConn
	version int
}

// inspect runs examine with a search path that no schema of the database can
// influence. Otherwise anyone who may create objects in a schema of the role's
// search path could define operators and functions that PostgreSQL prefers to its
// own, and that lie or act with the rights of the connection.
func inspect(ctx context.Context, pg *pgconn.PgConn, examine func(inspector) error) error {
	if err := pg.Exec(ctx, "BEGIN READ ONLY; SET LOCAL search_path = pg_catalog, pg_temp; SET LOCAL statement_timeout = '10s'").Close(); err != nil {
		return err
	}
	in := inspector{pg: pg}
	version, err := in.row(ctx, "SELECT current_setting('server_version_num')")
	if err != nil {
		return err
	}
	if in.version, err = strconv.Atoi(version[0]); err != nil {
		return fmt.Errorf("read the server version: %w", err)
	}
	if in.version < minimumVersion {
		return &RefusedError{Reason: RefusedVersion}
	}
	if err := examine(in); err != nil {
		return err
	}
	return pg.Exec(ctx, "ROLLBACK").Close()
}

// row returns the only row of a query. NULL becomes an empty string.
func (in inspector) row(ctx context.Context, sql string) ([]string, error) {
	result := in.pg.ExecParams(ctx, sql, nil, nil, nil, nil).Read()
	if result.Err != nil {
		return nil, result.Err
	}
	if len(result.Rows) != 1 {
		return nil, fmt.Errorf("expected one row, got %d", len(result.Rows))
	}
	values := make([]string, len(result.Rows[0]))
	for i, value := range result.Rows[0] {
		values[i] = string(value)
	}
	return values, nil
}

func (in inspector) aboutRoles(ctx context.Context, sql string) ([]string, error) {
	privilege := "MEMBER"
	if in.version >= 160000 {
		privilege = "SET"
	}
	return in.row(ctx, fmt.Sprintf(sql, privilege))
}

// refusal returns a *RefusedError if the connection must not be used.
func (in inspector) refusal(ctx context.Context, exposesIdentity bool, metadataSystem func(context.Context) (string, error)) error {
	roles, err := in.aboutRoles(ctx, refusalSQL)
	if err != nil {
		return err
	}
	metadata, files, bypass := roles[0], roles[1], roles[2]
	if metadata != "" {
		return &RefusedError{RefusedMetadata, metadata}
	}
	if exposesIdentity && bypass != "" {
		return &RefusedError{RefusedIdentity, bypass}
	}
	if files == "" {
		return nil
	}
	expected, err := metadataSystem(ctx)
	if err != nil {
		return pgdial.NewError(pgdial.Unchecked, fmt.Errorf("identify the metadata server: %w", err))
	}
	system, err := in.row(ctx, "SELECT system_identifier::text FROM pg_control_system()")
	if server := new(pgconn.PgError); err != nil && (!errors.As(err, &server) || server.Code != "42501") {
		return err
	}
	// A server that does not say which one it is could be the same.
	if err != nil || system[0] == expected {
		return &RefusedError{RefusedServerFiles, files}
	}
	return nil
}

func (in inspector) warnings(ctx context.Context, exposesIdentity bool) ([]Warning, error) {
	roles, err := in.aboutRoles(ctx, warningSQL)
	if err != nil {
		return nil, err
	}
	var warnings []Warning
	for i, role := range roles {
		if role != "" {
			warnings = append(warnings, Warning{warningCodes[i], role})
		}
	}
	if !exposesIdentity {
		warnings = slices.DeleteFunc(warnings, func(w Warning) bool { return w.Code == WarnRLSOwner })
	}
	return warnings, nil
}
