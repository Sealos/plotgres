package query

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Rights are what the role of a connection may do besides reading, each with the SQL that takes it away. Plotgres never
// runs that SQL. refusal and warnings in access.go decide whether a connection can be used: this explains it to whoever
// administers the database, and also finds what is only unusual.

// RightKind is what a right is about.
type RightKind string

// Kinds.
const (
	// RightAttribute is something that a role is, such as SUPERUSER.
	RightAttribute RightKind = "attribute"
	// RightMember is membership in a role of PostgreSQL that gives something, such as pg_write_all_data.
	RightMember RightKind = "member"
	// RightOwner is for a database, schemas or tables that the role owns, so that it can do everything with them.
	RightOwner RightKind = "owner"
	// The others are privileges.
	RightDatabase RightKind = "database"
	RightSchema   RightKind = "schema"
	RightTable    RightKind = "table"
	RightSequence RightKind = "sequence"
	// RightFunction is for functions that run with the rights of their owner.
	RightFunction RightKind = "function"
	// RightFileFunction is for functions of PostgreSQL that reach the files of the server.
	RightFileFunction RightKind = "file_function"
)

// Source is where the role has a right from.
type Source string

// Sources.
const (
	FromItself Source = "itself"
	FromGroup  Source = "group"
	FromPublic Source = "public" // every role has it
)

// Right is something that the role may do, with everything that it may do the same with.
type Right struct {
	Kind RightKind
	// Can are the privileges, the attribute, the role of PostgreSQL, or what it owns: DATABASE, SCHEMA or TABLE.
	Can []string
	// Objects are written as in SQL. There are none for an attribute and a membership.
	Objects []string
	Source  Source
	// Group is there with FromGroup. It can be a group of a group.
	Group string
	// RunAs is the role that gave it, or that owns the objects. A superuser can run the SQL too.
	RunAs string
	// SQL takes it away.
	SQL string
	// GroupSQL is there with FromGroup, where there is a choice: SQL takes the role out of the group, and this one takes
	// the right from everybody in it. Nobody should run both.
	GroupSQL string
	// byOther is whether somebody else than the owner gave it. Then only that role can take it back.
	byOther bool
	// passesOn is whether the role may give it to others.
	passesOn bool
}

// RightsReport is what Rights finds.
type RightsReport struct {
	Role   string
	Rights []Right
	// Excess has the sorts of these that are too much for a role that should only read, the worst first.
	Excess []Excess
	// Cut is whether there are more than were looked at.
	Cut bool
	// Refusal is why the connection cannot be used, or nil.
	Refusal error
	// Warnings have only those about the data of Plotgres, for which no SQL is enough.
	Warnings []Warning
}

// privilegeOrder is that in which PostgreSQL names them.
var privilegeOrder = []string{"INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER", "MAINTAIN", "CREATE", "CONNECT", "TEMPORARY", "USAGE"}

// mostRights is how many privileges on objects are looked at. What can be there thousands of times comes last, the least dangerous at the end.
const mostRights = 2000

// rolesWithRights has every role whose rights the session can use: those that it can switch to, and all that one of these
// inherits from. From version 16 on, a membership can allow only one of the two, so that the way to a role can need both.
const rolesWithRights = sessionRole + `, switchable AS MATERIALIZED (` + rolesOfSession + `pg_has_role(session.oid, r.oid, '%[1]s')
), reachable AS MATERIALIZED (` + rolesOfSession + `EXISTS (SELECT FROM switchable s WHERE pg_has_role(s.oid, r.oid, 'USAGE')))`

// foundRights lists what the role has, one line for each object and place that it comes from. Names that become a part of SQL
// are quoted here.
const foundRights = rolesWithRights + `, grantee (oid, name, source) AS (
	-- Whoever owns the database is in pg_database_owner without a membership, and leaves it only with the database. So what
	-- that role has is no right of its own.
	SELECT oid, rolname, CASE WHEN other THEN 'group' ELSE 'itself' END FROM reachable WHERE rolname <> 'pg_database_owner'
	UNION ALL SELECT 0, '', 'public'
), usable AS MATERIALIZED (
	-- What is in any other schema is out of reach, whatever was given there.
	SELECT n.oid, n.nspname FROM pg_namespace n WHERE EXISTS (SELECT FROM reachable r WHERE has_schema_privilege(r.oid, n.oid, 'USAGE'))
), relation AS (
	SELECT c.oid, format('%%I.%%I', n.nspname, c.relname) AS name, c.relowner AS owner, c.relkind = 'S' AS is_sequence,
		coalesce(c.relacl, acldefault(CASE WHEN c.relkind = 'S' THEN 's' ELSE 'r' END::"char", c.relowner)) AS acl
	FROM pg_class c JOIN usable n ON n.oid = c.relnamespace
	WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f', 'S') AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
), given (kind, object, owner, acl, wanted) AS (
	SELECT 'database', quote_ident(datname), datdba, coalesce(datacl, acldefault('d', datdba)),
		CASE WHEN datname = current_database() THEN ARRAY['CREATE', 'TEMPORARY'] ELSE ARRAY['CONNECT'] END
	FROM pg_database WHERE datallowconn AND NOT datistemplate
	UNION ALL
	SELECT 'schema', quote_ident(nspname), nspowner, coalesce(nspacl, acldefault('n', nspowner)), ARRAY['CREATE']
	FROM pg_namespace WHERE nspname !~ '^pg_' AND nspname <> 'information_schema'
	UNION ALL
	SELECT CASE WHEN is_sequence THEN 'sequence' ELSE 'table' END, name, owner, acl,
		CASE WHEN is_sequence THEN ARRAY['USAGE', 'UPDATE'] ELSE ARRAY['INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'REFERENCES', 'TRIGGER', 'MAINTAIN'] END
	FROM relation
	UNION ALL
	SELECT 'table', r.name, r.owner, a.attacl, ARRAY['INSERT', 'UPDATE', 'REFERENCES']
	FROM relation r JOIN pg_attribute a ON a.attrelid = r.oid WHERE a.attacl IS NOT NULL AND NOT a.attisdropped
	UNION ALL
	SELECT CASE WHEN n.nspname = 'pg_catalog' THEN 'file_function' ELSE 'function' END, p.oid::regprocedure::text, p.proowner,
		coalesce(p.proacl, acldefault('f', p.proowner)), ARRAY['EXECUTE']
	FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
	WHERE CASE WHEN n.nspname = 'pg_catalog' THEN p.proname IN ('pg_read_file', 'pg_read_binary_file', 'lo_export', 'pg_file_write', 'pg_file_rename')
		ELSE p.prosecdef AND p.prorettype NOT IN ('trigger'::regtype, 'event_trigger'::regtype) AND n.nspname <> 'plotgres_identity' AND n.oid IN (SELECT oid FROM usable) END
), found (kind, can, object, source, holder, run_as, by_other, passes_on) AS (
	SELECT 'attribute', attribute, '', g.source, g.name, '', '', ''
	FROM reachable r JOIN grantee g ON g.oid = r.oid, LATERAL (VALUES
		('SUPERUSER', r.rolsuper), ('CREATEROLE', r.rolcreaterole), ('REPLICATION', r.rolreplication), ('BYPASSRLS', r.rolbypassrls),
		('CREATEDB', (SELECT rolcreatedb FROM pg_roles d WHERE d.oid = r.oid))) AS a (attribute, has)
	WHERE has AND r.oid IN (SELECT oid FROM switchable) -- Nobody inherits an attribute.
	UNION ALL
	SELECT 'member', p.rolname, '', g.source, g.name, CASE WHEN m.grantor = 10 THEN '' ELSE pg_get_userbyid(m.grantor) END, '', ''
	FROM pg_auth_members m JOIN grantee g ON g.oid = m.member JOIN reachable p ON p.oid = m.roleid
	WHERE g.name !~ '^pg_' AND p.rolname IN ('pg_write_all_data', 'pg_read_all_data', 'pg_execute_server_program', 'pg_read_server_files', 'pg_write_server_files',
		'pg_monitor', 'pg_read_all_stats', 'pg_signal_backend', 'pg_signal_autovacuum_worker', 'pg_maintain', 'pg_checkpoint', 'pg_create_subscription', 'pg_use_reserved_connections')
	UNION ALL
	SELECT 'owner', o.what, o.object, g.source, g.name, g.name, '', ''
	FROM grantee g JOIN (
		SELECT 'DATABASE', quote_ident(datname), datdba FROM pg_database
		UNION ALL SELECT 'SCHEMA', quote_ident(nspname), nspowner FROM pg_namespace WHERE nspname !~ '^pg_' AND nspname <> 'information_schema'
		UNION ALL SELECT 'TABLE', name, owner FROM relation) o (what, object, owner) ON o.owner = g.oid
	UNION ALL
	SELECT v.kind, a.privilege_type, v.object, g.source, g.name, pg_get_userbyid(a.grantor), CASE WHEN a.grantor <> v.owner THEN 'yes' ELSE '' END, CASE WHEN a.is_grantable THEN 'yes' ELSE '' END
	FROM given v, LATERAL aclexplode(v.acl) a JOIN grantee g ON g.oid = a.grantee
	WHERE a.privilege_type = ANY (v.wanted) AND a.grantee <> v.owner
)`

const rightsSQL = foundRights + `
SELECT * FROM (SELECT DISTINCT kind, can, object, source, holder, run_as, by_other, passes_on FROM found) once
ORDER BY can = 'CONNECT', kind IN ('owner', 'table', 'sequence', 'function'), kind NOT IN ('owner', 'table'), kind, object, source, holder, run_as, can LIMIT ` // mostRights follows.

// sortsOfRightsSQL has all of them without their objects, which is a short list however many there are. Only of the functions
// that reach files the name counts.
const sortsOfRightsSQL = foundRights + `
SELECT DISTINCT kind, can, CASE kind WHEN 'file_function' THEN object ELSE '' END, source FROM found LIMIT `

// mostSorts is far above what there can be.
const mostSorts = 1000

// waysSQL says through which memberships of its own the role reaches each group.
const waysSQL = rolesWithRights + `
SELECT DISTINCT g.rolname, d.rolname, CASE WHEN m.grantor = 10 THEN '' ELSE pg_get_userbyid(m.grantor) END
FROM session s JOIN pg_auth_members m ON m.member = s.oid JOIN reachable d ON d.oid = m.roleid JOIN reachable g ON g.oid = d.oid OR pg_has_role(d.oid, g.oid, 'MEMBER')
WHERE NOT s.rolsuper
ORDER BY 1, 2, 3 LIMIT 500`

// membership is one of the role itself, which leads to a group.
type membership struct{ role, grantor string }

// rights reads what the role has.
func (in inspector) rights(ctx context.Context) (role string, rights []Right, cut bool, err error) {
	name, err := in.row(ctx, "SELECT session_user::text", 1)
	if err != nil {
		return "", nil, false, err
	}
	role = name[0]
	lines, err := ownQuery(ctx, in.pg, fmt.Sprintf(waysSQL, in.switching()), 3, 500)
	if err != nil {
		return "", nil, false, err
	}
	ways := map[string][]membership{}
	for _, line := range lines {
		ways[line[0]] = append(ways[line[0]], membership{line[1], line[2]})
	}
	lines, err = ownQuery(ctx, in.pg, fmt.Sprintf(rightsSQL, in.switching())+fmt.Sprint(mostRights+1), 8, mostRights+1)
	if err != nil {
		return "", nil, false, err
	}
	if cut = len(lines) > mostRights; cut {
		lines = lines[:mostRights]
	}
	// First what may be done with one object, and then the objects for which that is the same.
	type place struct{ kind, object, source, holder, runAs, byOther, passesOn string }
	var places []place
	can := map[place][]string{}
	for _, line := range lines {
		at := place{line[0], line[2], line[3], line[4], line[5], line[6], line[7]}
		one := []string{"attribute", "member", "owner"}
		if slices.Contains(one, at.kind) { // Each of these is a right of its own.
			at.object = line[1] + " " + at.object
		}
		if can[at] == nil {
			places = append(places, at)
		}
		can[at] = append(can[at], line[1])
	}
	known := map[string]int{}
	for _, at := range places {
		slices.SortFunc(can[at], func(a, b string) int { return slices.Index(privilegeOrder, a) - slices.Index(privilegeOrder, b) })
		_, object, isOne := strings.Cut(at.object, " ")
		if !slices.Contains([]string{"attribute", "member", "owner"}, at.kind) {
			object, isOne = at.object, false
		}
		right := Right{Kind: RightKind(at.kind), Can: can[at], Source: Source(at.source), RunAs: at.runAs, byOther: at.byOther != "", passesOn: at.passesOn != ""}
		if right.Source == FromGroup {
			right.Group = at.holder
		}
		key := fmt.Sprintf("%q", []string{at.kind, strings.Join(right.Can, " "), at.source, at.holder, at.runAs, at.byOther, at.passesOn})
		i, isKnown := known[key]
		if !isKnown {
			i = len(rights)
			known[key] = i
			rights = append(rights, right)
		}
		if !isOne || object != "" {
			rights[i].Objects = append(rights[i].Objects, object)
		}
	}
	for i := range rights {
		rights[i].SQL, rights[i].GroupSQL = rights[i].takeAway(role, ways[rights[i].Group], in.version >= 160000)
	}
	slices.SortStableFunc(rights, func(a, b Right) int { return a.weight() - b.weight() })
	return role, rights, cut, nil
}

// excess returns the sorts of rights that are too much, see excessOf. If not all rights were read, it asks for all sorts.
func (in inspector) excess(ctx context.Context, rights []Right, cut bool) ([]Excess, error) {
	if cut {
		lines, err := ownQuery(ctx, in.pg, fmt.Sprintf(sortsOfRightsSQL, in.switching())+fmt.Sprint(mostSorts), 4, mostSorts)
		if err != nil {
			return nil, err
		}
		rights = make([]Right, len(lines))
		for i, line := range lines {
			rights[i] = Right{Kind: RightKind(line[0]), Can: line[1:2], Objects: line[2:3], Source: Source(line[3])}
		}
	}
	return excessOf(rights, in.version < 160000), nil
}

// weight sorts what is worst first, and what every role has last: it is there unless somebody took it away.
func (r Right) weight() int {
	order := []RightKind{RightAttribute, RightMember, RightFileFunction, RightOwner, RightTable, RightSequence, RightSchema, RightFunction, RightDatabase}
	weight := slices.Index(order, r.Kind)
	if r.Source == FromPublic {
		weight += len(order)
	}
	return weight
}

func quoteName(name string) string { return pgx.Identifier{name}.Sanitize() }

func leave(group, member, grantor string, namesGrantor bool) string {
	sql := "REVOKE " + quoteName(group) + " FROM " + quoteName(member)
	if namesGrantor && grantor != "" { // Otherwise only what the one who runs it gave would end, from version 16 on.
		sql += " GRANTED BY " + quoteName(grantor)
	}
	return sql + ";"
}

// takeAway writes the SQL. Its comments have no names: a name can have a line break, which would end the comment.
func (r Right) takeAway(role string, ways []membership, namesGrantor bool) (sql, ofGroup string) {
	holder := quoteName(role)
	switch r.Source {
	case FromGroup:
		holder = quoteName(r.Group)
	case FromPublic:
		holder = "PUBLIC"
	case FromItself:
	}
	switch objects := strings.Join(r.Objects, ", "); r.Kind {
	case RightAttribute:
		sql = "ALTER ROLE " + holder + " NO" + r.Can[0] + ";"
	case RightMember:
		member := role
		if r.Source == FromGroup {
			member = r.Group
		}
		sql = leave(r.Can[0], member, r.RunAs, namesGrantor)
	case RightOwner:
		lines := []string{"-- Write the name of another role in the place of new_owner."}
		for _, object := range r.Objects {
			lines = append(lines, "ALTER "+r.Can[0]+" "+object+" OWNER TO new_owner;")
		}
		sql = strings.Join(lines, "\n")
	case RightFunction, RightFileFunction:
		sql = "REVOKE EXECUTE ON ROUTINE " + objects + " FROM " + holder + ";"
	case RightDatabase, RightSchema, RightTable, RightSequence:
		sql = "REVOKE " + strings.Join(r.Can, ", ") + " ON " + strings.ToUpper(string(r.Kind)) + " " + objects + " FROM " + holder + ";"
	}
	if r.byOther { // A superuser acts as the owner, and would take away nothing.
		sql = "SET ROLE " + quoteName(r.RunAs) + ";\n" + sql + "\nRESET ROLE;"
	}
	if r.passesOn {
		sql = "-- It may be given on to others. If PostgreSQL says that dependent privileges exist, add CASCADE to take those away too.\n" + sql
	}
	switch r.Source {
	case FromPublic:
		return "-- This takes it away from every role. Give it to the roles that need it first, with GRANT.\n" + sql, ""
	case FromGroup:
		out := []string{}
		for _, way := range ways {
			out = append(out, leave(way.role, role, way.grantor, namesGrantor))
		}
		return strings.Join(out, "\n"), sql
	case FromItself:
	}
	return sql, ""
}

// Rights lists what the role of a connection may do too much. It also works for a connection that is refused, which has the
// most to say. Nothing but the system catalogs is read, and the session is closed afterwards.
func (m *Manager) Rights(ctx context.Context, c Connection) (report RightsReport, err error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	leave, err := m.enterCheck(ctx, c, cancel)
	if err != nil {
		return RightsReport{}, err
	}
	defer leave()
	session, err := m.pools.connectWith(ctx, c, func(ctx context.Context, in inspector) (err error) {
		if report.Role, report.Rights, report.Cut, err = in.rights(ctx); err != nil {
			return err
		}
		if report.Excess, err = in.excess(ctx, report.Rights, report.Cut); err != nil {
			return err
		}
		if report.Warnings, err = in.warnings(ctx, c.ExposeUserIdentity); err != nil {
			return err
		}
		report.Warnings = slices.DeleteFunc(report.Warnings, func(w Warning) bool {
			return w.Code != WarnMetadataFunctions && w.Code != WarnMetadataServer
		})
		// The last one, because an error of the server ends the transaction.
		refusal := in.refusal(ctx, c, m.options.MetadataSystem)
		if errors.As(refusal, new(*RefusedError)) {
			report.Refusal = refusal
			return nil
		}
		return refusal
	})
	if err != nil {
		return RightsReport{}, classifySetup(ctx, err)
	}
	closeSession(session.pg)
	return report, nil
}
