package query

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sealos/plotgres/internal/pgdial"
	"github.com/Sealos/plotgres/internal/store/schema"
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
	// WarnReadAll means that nothing is hidden from the role, also no table that is
	// created later. A superuser has its own warning.
	WarnReadAll WarningCode = "read_all_data"
	// WarnReplication means that the role can read every change to the database
	// by logical decoding, and create replication slots that fill its disk.
	WarnReplication WarningCode = "replication"
	// WarnReadStatements means that the role sees the statements that everyone runs on the
	// server, with the values in them. A superuser has its own warning.
	WarnReadStatements WarningCode = "read_all_stats"
	// WarnMetadataFunctions means that the role can call a function that runs as someone
	// who can read the Plotgres metadata. Whether it shows them is unknown.
	WarnMetadataFunctions WarningCode = "metadata_functions"
	// WarnMetadataServer means that a foreign table leads to the database that stores the
	// metadata, or perhaps to it, or looks like one of a Plotgres. What it shows is unknown.
	WarnMetadataServer WarningCode = "metadata_server"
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
	// ChecksIdentity means that the database accepted a signature of the IdentityKey, and refused wrong ones.
	ChecksIdentity bool
	// IdentityKeys are the IDs of all keys in the database, the oldest first. Some can belong to other connections or
	// to another Plotgres.
	IdentityKeys []string
}

// RefusalReason says why a connection cannot be used at all.
type RefusalReason string

// Reasons.
const (
	RefusedMetadata    RefusalReason = "reads_metadata"
	RefusedServerFiles RefusalReason = "reads_metadata_files"
	// RefusedServerPrograms is only for connections without AllowServerPrograms.
	RefusedServerPrograms RefusalReason = "runs_server_programs"
	RefusedIdentity       RefusalReason = "bypasses_row_security"
	RefusedVersion        RefusalReason = "server_version"
	// The others are only for connections with an IdentityKey.
	RefusedIdentityMissing RefusalReason = "identity_not_set_up"
	RefusedIdentityKey     RefusalReason = "identity_key_differs"
	RefusedIdentityOpen    RefusalReason = "identity_key_open"
	RefusedIdentityOwner   RefusalReason = "identity_table_owner"
	// RefusedIdentityPlain has the policy, view or function in the place of the role.
	RefusedIdentityPlain RefusalReason = "identity_plain_setting"
)

// RefusedError means that using the connection would defeat a protection.
type RefusedError struct {
	Reason RefusalReason
	Role   string
}

// roleGuide shows how to create a role that Plotgres accepts. On managed services this is
// often the only way, because the role that they give to customers can do too much.
const roleGuide = "https://plotgres.com/security/#a-read-only-role-for-your-data"

func (e *RefusedError) Error() string {
	const advice = "See " + roleGuide + " for how to create a role that can only read"
	switch e.Reason {
	case RefusedMetadata:
		return fmt.Sprintf("role %q can read the Plotgres metadata, including password hashes. "+advice, e.Role)
	case RefusedServerFiles:
		return fmt.Sprintf("role %q can reach the files of the server that stores the Plotgres metadata, or give itself that right. "+advice, e.Role)
	case RefusedServerPrograms:
		return fmt.Sprintf("role %q can run programs or write files on the database server, or give itself that right. "+advice+". Or allow this one in the settings of the connection, under More rules", e.Role)
	case RefusedIdentity:
		return fmt.Sprintf("role %q is not subject to row-level security; use a role that is not a superuser and has neither BYPASSRLS nor REPLICATION. "+advice, e.Role)
	case RefusedIdentityMissing:
		return "the database cannot check yet who runs a query. Its owner has to run the SQL that the form of the connection shows"
	case RefusedIdentityKey:
		return "the database does not accept the key with which Plotgres proves who runs a query, so nothing was read. An administrator has to make the SQL again in the form of the connection, let the owner of the database run it, and save"
	case RefusedIdentityOpen:
		return fmt.Sprintf("role %q could get the key with which the database checks who runs a query, or give itself that right. "+advice, e.Role)
	case RefusedIdentityPlain:
		return fmt.Sprintf("the %s in this database reads plotgres.user or plotgres.signed_user itself, which everyone who writes SQL can change. Use plotgres_identity.email() there", e.Role)
	case RefusedIdentityOwner:
		return fmt.Sprintf("role %q owns tables with row-level security, so it can turn their policies off. "+advice, e.Role)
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
// The parameter is the privilege that SET ROLE requires. From version 16 a membership can
// exclude it, and before that the name SET is an error.
const reachableRoles = sessionRole + `, reachable AS MATERIALIZED (` + rolesOfSession + `pg_has_role(session.oid, r.oid, '%[1]s'))`

const (
	sessionRole = `
WITH RECURSIVE session AS (
	SELECT oid, rolsuper FROM pg_roles WHERE rolname = session_user
)`

	// rolesOfSession needs another condition for the roles besides the session's own.
	rolesOfSession = `
	SELECT r.oid, r.rolname, r.rolsuper, r.rolbypassrls, r.rolreplication, r.rolcreaterole, r.oid <> session.oid AS other
	FROM pg_roles r, session
	WHERE r.oid = session.oid OR NOT session.rolsuper AND `
)

// exposedRelations are those that give the content of a Plotgres metadata schema, that of
// this installation or of any other: its own, foreign tables that lead to one, the views on them in any
// schema, the views on those, and tables related by inheritance. Without such a schema it ends at once.
//
// Reading a table reads its children, so every ancestor of an exposed table is
// exposed. In the other direction, the children of a metadata table hold part of
// its rows, and so do their children. But the children of a mere ancestor, such
// as a parent that the metadata shares with other tables, hold only their own.
var exposedRelations = foreignTables + `, exposed (oid, holds_rows) AS (
	SELECT c.oid, true FROM (` + schema.Installations + `) metadata (schema)
		JOIN pg_class c ON c.relnamespace = metadata.schema
	WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f')
	UNION` + exposedForeignTables + `
	UNION
	SELECT next.oid, next.holds_rows FROM exposed e CROSS JOIN LATERAL (
		SELECT w.ev_class, false FROM pg_depend d JOIN pg_rewrite w ON w.oid = d.objid
		WHERE d.refclassid = 'pg_class'::regclass AND d.refobjid = e.oid AND d.classid = 'pg_rewrite'::regclass AND w.ev_type = '1'
		UNION ALL SELECT inhparent, false FROM pg_inherits WHERE inhrelid = e.oid
		UNION ALL SELECT inhrelid, true FROM pg_inherits WHERE inhparent = e.oid AND e.holds_rows
	) next (oid, holds_rows)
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
	// USAGE on the schema is ignored: relying on its absence would be fragile.
	// Replication reads changes to every table without any privilege on it.
	readsMetadata = `EXISTS (
		SELECT FROM exposed e WHERE r.rolreplication OR has_any_column_privilege(r.oid, e.oid, 'SELECT'))`

	// These functions read any file of the database, also without membership.
	runsFileFunctions = `EXISTS (
		SELECT FROM pg_proc p
		WHERE p.pronamespace = 'pg_catalog'::regnamespace AND p.proname IN ('pg_read_file', 'pg_read_binary_file')
			AND has_function_privilege(r.oid, p.oid, 'EXECUTE'))`

	// lo_export writes any file, also without membership. The others belong to adminpack.
	writesFileFunctions = `EXISTS (
		SELECT FROM pg_proc p
		WHERE p.pronamespace = 'pg_catalog'::regnamespace AND p.proname IN ('lo_export', 'pg_file_write', 'pg_file_rename')
			AND has_function_privilege(r.oid, p.oid, 'EXECUTE'))`

	// Before version 16, CREATEROLE lets a role join pg_execute_server_program, even in
	// the block that then runs the program: see docs/adr/0005 about read-only mode there.
	createsAnyRole = "r.rolcreaterole AND current_setting('server_version_num')::int < 160000"

	// A function shows what its owner can read. Those of triggers cannot be called.
	runsMetadataFunctions = `EXISTS (
		SELECT FROM pg_proc p
		WHERE p.prosecdef AND p.prorettype NOT IN ('trigger'::regtype, 'event_trigger'::regtype)
			AND has_function_privilege(r.oid, p.oid, 'EXECUTE') AND has_schema_privilege(r.oid, p.pronamespace, 'USAGE')
			AND EXISTS (SELECT FROM exposed e WHERE has_any_column_privilege(p.proowner, e.oid, 'SELECT')))`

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
	runsPrograms = memberOf("pg_execute_server_program") + " OR " + createsAnyRole
	readsFiles   = memberOf("pg_read_server_files") + " OR " + runsFileFunctions
	writesFiles  = memberOf("pg_write_server_files") + " OR " + writesFileFunctions

	refusalSQL = reachableRoles + exposedRelations + " SELECT " +
		firstRole(readsMetadata) + ", " +
		firstRole("r.rolsuper OR "+runsPrograms+" OR "+readsFiles+" OR "+writesFiles) + ", " +
		firstRole("r.rolsuper OR "+runsPrograms+" OR "+writesFiles) + ", " +
		firstRole("r.rolsuper OR r.rolbypassrls OR r.rolreplication")

	warningSQL = reachableRoles + exposedRelations + " SELECT " +
		firstRole("r.rolsuper") + ", " +
		firstRole(runsPrograms) + ", " +
		firstRole(readsFiles) + ", " +
		firstRole(writesFiles) + ", " +
		firstRole("r.rolsuper OR "+memberOf("pg_write_all_data")+" OR "+writesTables) + ", " +
		firstRole("NOT r.rolsuper AND "+memberOf("pg_read_all_data")) + ", " +
		firstRole("r.rolsuper OR r.rolreplication") + ", " +
		firstRole("NOT r.rolsuper AND "+memberOf("pg_read_all_stats")) + ", " +
		firstRole(runsMetadataFunctions) + ", " +
		firstRole(readsMetadataServer) + ", " +
		firstRole(ownsUnforcedTables)

	// In the order of the columns of warningSQL.
	warningCodes = []WarningCode{WarnSuperuser, WarnExecuteProgram, WarnReadFiles, WarnWriteFiles, WarnWrite, WarnReadAll,
		WarnReplication, WarnReadStatements, WarnMetadataFunctions, WarnMetadataServer, WarnRLSOwner}
)

// inspector examines one open connection inside a read-only transaction.
type inspector struct {
	pg       *pgconn.PgConn
	version  int
	metadata Metadata
}

// inspect runs examine with a search path that no schema of the database can
// influence. Otherwise anyone who may create objects in a schema of the role's
// search path could define operators and functions that PostgreSQL prefers to its
// own, and that lie or act with the rights of the connection.
func inspect(ctx context.Context, pg *pgconn.PgConn, metadata Metadata, examine func(context.Context, inspector) error) error {
	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()
	if err := pg.Exec(ctx, "BEGIN READ ONLY; SET LOCAL search_path = pg_catalog, pg_temp; SET LOCAL statement_timeout = '10s'").Close(); err != nil {
		return err
	}
	in := inspector{pg: pg, metadata: metadata}
	version, err := in.row(ctx, "SELECT current_setting('server_version_num')", 1)
	if err != nil {
		return err
	}
	if in.version, err = strconv.Atoi(version[0]); err != nil {
		return fmt.Errorf("read the server version: %w", err)
	}
	if in.version < minimumVersion {
		return &RefusedError{Reason: RefusedVersion}
	}
	if err := examine(ctx, in); err != nil {
		return err
	}
	return pg.Exec(ctx, "ROLLBACK").Close()
}

// row returns the only row of a query.
func (in inspector) row(ctx context.Context, sql string, columns int, parameters ...string) ([]string, error) {
	rows, err := ownQuery(ctx, in.pg, sql, columns, 1, parameters...)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errUnwanted
	}
	return rows[0], nil
}

// aboutRoles runs refusalSQL or warningSQL. isOurs is whether to take this server for the one
// that stores the metadata. It matters only for foreign tables that lead back to this server.
func (in inspector) aboutRoles(ctx context.Context, sql string, columns int, isOurs bool) ([]string, error) {
	answer := "no"
	if isOurs {
		answer = "yes"
	}
	return in.row(ctx, fmt.Sprintf(sql, in.switching()), columns, append(in.metadata.parameters(), answer)...)
}

// switching is the privilege that SET ROLE requires, see reachableRoles.
func (in inspector) switching() string {
	if in.version >= 160000 {
		return "SET"
	}
	return "MEMBER"
}

// refusal returns a *RefusedError if the connection must not be used.
func (in inspector) refusal(ctx context.Context, c Connection, metadataSystem func(context.Context) (string, error)) error {
	roles, err := in.aboutRoles(ctx, refusalSQL, 4, true)
	if err != nil {
		return err
	}
	if roles[0] != "" {
		// Which server this is matters only if nothing else gives the metadata away. If it stays
		// unknown, there is a warning.
		others, err := in.aboutRoles(ctx, refusalSQL, 4, false)
		if err != nil {
			return err
		}
		if others[0] == "" {
			same, _, err := in.isMetadataServer(ctx, metadataSystem)
			if err != nil {
				return err
			}
			if !same {
				roles = others
			}
		}
	}
	metadata, files, programs, bypass := roles[0], roles[1], roles[2], roles[3]
	if metadata != "" {
		return &RefusedError{RefusedMetadata, metadata}
	}
	if c.ExposeUserIdentity && bypass != "" {
		return &RefusedError{RefusedIdentity, bypass}
	}
	if c.signs() {
		if err := in.checkIdentity(ctx, c.IdentityKey); err != nil {
			return err
		}
	}
	if files == "" {
		return nil
	}
	same, known, err := in.isMetadataServer(ctx, metadataSystem)
	if err != nil {
		return err
	}
	// A server that does not say which one it is could be the same.
	if same || !known {
		return &RefusedError{RefusedServerFiles, files}
	}
	if programs != "" && !c.AllowServerPrograms {
		return &RefusedError{RefusedServerPrograms, programs}
	}
	return nil
}

// isMetadataServer compares this server with the one that stores the metadata. It is not known
// if this one does not let the role ask.
func (in inspector) isMetadataServer(ctx context.Context, metadataSystem func(context.Context) (string, error)) (same, known bool, err error) {
	expected, err := metadataSystem(ctx)
	if err != nil {
		return false, false, pgdial.NewError(pgdial.Unchecked, fmt.Errorf("identify the metadata server: %w", err))
	}
	// A refusal would otherwise end the transaction, in which more is asked.
	allowed, err := in.row(ctx, "SELECT has_function_privilege('pg_control_system()', 'EXECUTE')::text", 1)
	if err != nil || allowed[0] != "true" {
		return false, false, err
	}
	system, err := in.row(ctx, "SELECT system_identifier::text FROM pg_control_system()", 1)
	if err != nil {
		return false, false, err
	}
	return system[0] == expected, true, nil
}

// checkTimeZone returns ErrTimeZone if the server refuses the time zone. Each
// server has its own list, which depends on how it was built and on its system.
func (in inspector) checkTimeZone(ctx context.Context, name string) error {
	if name == "" {
		return nil
	}
	_, err := ownQuery(ctx, in.pg, "SELECT set_config('TimeZone', $1, true)", 1, 1, name)
	if server := new(pgconn.PgError); errors.As(err, &server) && server.Code == "22023" { // invalid_parameter_value
		return ErrTimeZone
	}
	return err
}

func (in inspector) warnings(ctx context.Context, exposesIdentity bool) ([]Warning, error) {
	roles, err := in.aboutRoles(ctx, warningSQL, len(warningCodes), false)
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
