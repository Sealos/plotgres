package catalog

// opaque is whether the code of a function p can read tables that nobody sees from outside. A function in C that says
// that it is immutable does not: only an administrator of the server can create one.
const opaque = `(p.proname = ANY ($4::text[]) OR p.oid >= 16384
	AND NOT (p.prokind = 'f' AND p.provolatile = 'i' AND p.prolang = (SELECT oid FROM pg_language WHERE lanname = 'c'))
	AND NOT (p.prolang IN (SELECT oid FROM pg_language WHERE lanname IN ('c', 'internal', 'sql')) AND EXISTS (
		SELECT FROM pg_depend d JOIN pg_extension e ON e.oid = d.refobjid
		WHERE d.classid = 'pg_proc'::regclass AND d.objid = p.oid AND d.deptype = 'e'
			AND d.refclassid = 'pg_extension'::regclass AND e.extname = ANY ($3::text[]))))`

// unwrittenSQL returns the functions that any query can call without a word in it: for casts, for sorting, for comparing rows, and
// for reading and writing values. $3 and $4 are those of readsSQL, and $1 and $2 are not used.
const unwrittenSQL = `
SELECT DISTINCT p.proname::text FROM pg_proc p
WHERE $1::text = $2::text AND ` + opaque + ` AND p.oid IN (
	SELECT castfunc FROM pg_cast
	UNION ALL
	SELECT amproc FROM pg_amproc
	UNION ALL
	SELECT o.oprcode FROM pg_amop a JOIN pg_operator o ON o.oid = a.amopopr JOIN pg_am m ON m.oid = a.amopmethod AND m.amname IN ('btree', 'hash')
	UNION ALL
	SELECT unnest(ARRAY[typinput, typoutput, typreceive, typsend, typmodin, typmodout, typsubscript]::oid[]) FROM pg_type
	UNION ALL
	SELECT unnest(ARRAY[rngcanonical, rngsubdiff]::oid[]) FROM pg_range)
ORDER BY 1`

// readsSQL describes the query $1 that was parsed right before in this transaction. $2 are the schemas in which its
// names were looked for. $3 and $4 are trustedExtensions and readingFunctions. $5, $6 and $7 are the relations of a
// stored result, see KeptRelation. $8 is Query.Every.
//
// PostgreSQL locks each relation that a query names, until the end of the transaction, and also those behind its views.
// So the locks are the answer of its own parser: joins that the planner would remove are there, and no privilege is
// needed. What a materialized view was made of is not locked, and comes from its dependencies.
//
// A continuous aggregate of TimescaleDB is a view on a table that TimescaleDB fills, and only a view that it keeps
// beside that, with the same number, names the tables that it was made of.
//
// The rows of a table are also those of the tables above it that it is a part of, or inherits from, and those of the
// tables below. The partitions of a table that the role can read are left out, as in Load, and so are the chunks of
// TimescaleDB. See Relation.Whole.
//
// The kind of a function that is named says how it can be called without parentheses, see mayCall.
const readsSQL = `
WITH RECURSIVE stored AS (
	-- A part of another one is found from there, as long as it is one.
	SELECT * FROM unnest($5::oid[], $6::text[], $7::text[]) s(oid, schema, name)
	WHERE NOT EXISTS (SELECT FROM pg_inherits i WHERE i.inhrelid = s.oid AND i.inhparent = ANY ($5::oid[]))
), behind(oid) AS (
	(
		SELECT l.relation FROM pg_locks l
		WHERE l.locktype = 'relation' AND l.pid = pg_backend_pid()
			AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database())
		UNION
		SELECT c.oid FROM stored JOIN pg_class c ON c.oid = stored.oid
		UNION
		-- Somebody can have made it again since, or read a backup.
		SELECT c.oid FROM stored JOIN pg_namespace n ON n.nspname = stored.schema::name
		JOIN pg_class c ON c.relnamespace = n.oid AND c.relname = stored.name::name
	)
	UNION
	SELECT next.oid
	FROM behind CROSS JOIN LATERAL (
		SELECT d.refobjid
		FROM pg_rewrite r JOIN pg_depend d ON d.classid = 'pg_rewrite'::regclass AND d.objid = r.oid AND d.refclassid = 'pg_class'::regclass
		WHERE r.ev_class = behind.oid AND r.ev_type = '1'
		UNION ALL
		SELECT source.oid
		FROM pg_class kept JOIN pg_namespace n ON n.oid = kept.relnamespace AND n.nspname = '_timescaledb_internal'
		JOIN pg_class source ON source.relnamespace = n.oid AND source.relname = replace(kept.relname, '_materialized_hypertable_', '_direct_view_')
		WHERE kept.oid = behind.oid AND kept.relname ~ '^_materialized_hypertable_[0-9]+$'
	) next(oid)
), chunks AS (
	SELECT c.oid FROM pg_class c
	WHERE c.relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = '_timescaledb_internal') AND c.relname ~ '^_hyper_[0-9]+_[0-9]+_chunk$'
), below(oid) AS (
	SELECT oid FROM behind
	UNION
	SELECT i.inhrelid
	FROM below
	JOIN pg_class c ON c.oid = below.oid
	JOIN pg_namespace n ON n.oid = c.relnamespace AND ($8::boolean OR NOT (c.relkind = 'p' AND ` + usableSchemas + ` AND ` + readableRelations + `))
	JOIN pg_inherits i ON i.inhparent = below.oid AND i.inhrelid NOT IN (SELECT oid FROM chunks)
), family(oid) AS (
	SELECT oid FROM below
	UNION
	SELECT i.inhparent FROM family JOIN pg_inherits i ON i.inhrelid = family.oid
), telling AS (
	SELECT c.oid FROM pg_class c WHERE c.relnamespace = 'pg_catalog'::regnamespace
		AND c.relname IN ('pg_statistic', 'pg_stats', 'pg_statistic_ext_data', 'pg_stats_ext', 'pg_stats_ext_exprs', 'pg_largeobject')
), rules AS (
	SELECT 'pg_rewrite'::regclass AS class, r.oid, r.ev_action::text AS action
	FROM behind JOIN pg_rewrite r ON r.ev_class = behind.oid AND r.ev_type = '1'
	WHERE behind.oid >= 16384
	UNION ALL
	-- Policies decide which rows are seen. A view reads with the rights of its owner, to whom others can apply.
	SELECT 'pg_policy'::regclass, p.oid, concat(p.polqual, p.polwithcheck)
	FROM behind JOIN pg_class c ON c.oid = behind.oid AND c.relrowsecurity JOIN pg_policy p ON p.polrelid = c.oid
	WHERE row_security_active(c.oid) OR EXISTS (SELECT FROM behind b JOIN pg_class v ON v.oid = b.oid WHERE v.relkind IN ('v', 'm') AND v.oid >= 16384)
	UNION ALL
	-- Columns that are computed when they are read. One that is stored is as if somebody had written it.
	SELECT 'pg_attrdef'::regclass, d.oid, d.adbin::text
	FROM below JOIN pg_attribute a ON a.attrelid = below.oid AND a.attgenerated = 'v'
	JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
), checked(oid, function) AS (
	-- The domains whose values are checked by such a function, and all types that have one of them inside.
	SELECT c.contypid, p.proname::text
	FROM pg_constraint c CROSS JOIN pg_proc p
	WHERE c.contypid <> 0 AND ` + opaque + ` AND (
		p.oid IN (SELECT d.refobjid FROM pg_depend d WHERE d.classid = 'pg_constraint'::regclass AND d.objid = c.oid AND d.refclassid = 'pg_proc'::regclass)
		OR p.oid IN (SELECT o.oprcode FROM pg_depend d JOIN pg_operator o ON o.oid = d.refobjid
			WHERE d.classid = 'pg_constraint'::regclass AND d.objid = c.oid AND d.refclassid = 'pg_operator'::regclass)
		OR p.oid < 16384 AND strpos(c.conbin::text, ':funcid ' || p.oid || ' ') > 0)
	UNION
	SELECT outside.oid, checked.function
	FROM checked CROSS JOIN LATERAL (
		SELECT t.oid FROM pg_type t WHERE t.typbasetype = checked.oid
		UNION ALL
		SELECT t.typarray FROM pg_type t WHERE t.oid = checked.oid AND t.typarray <> 0
		UNION ALL
		SELECT c.reltype FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
		WHERE a.atttypid = checked.oid AND NOT a.attisdropped AND c.reltype <> 0
		UNION ALL
		SELECT r.rngtypid FROM pg_range r WHERE r.rngsubtype = checked.oid
		UNION ALL
		SELECT r.rngmultitypid FROM pg_range r WHERE r.rngtypid = checked.oid
	) outside
)
SELECT 'relation' AS what, n.nspname::text AS schema, c.relname::text AS name, c.relkind::text AS kind,
	coalesce(` + usableSchemas + ` AND ` + readableRelations + `, false) AS flag,
	c.oid::text AS oid, c.oid IN (SELECT oid FROM behind) OR $8::boolean AND c.oid IN (SELECT oid FROM below) AS direct,
	CASE
		WHEN c.oid NOT IN (SELECT oid FROM below) THEN ''
		WHEN EXISTS (SELECT FROM pg_inherits i WHERE i.inhparent = c.oid AND i.inhrelid IN (SELECT oid FROM chunks)) THEN 'chunks'
		WHEN c.relkind = 'p' THEN 'partitions'
		ELSE ''
	END AS whole
FROM family JOIN pg_class c ON c.oid = family.oid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f') AND n.nspname <> 'information_schema' AND n.nspname !~ '^pg_'
	AND NOT EXISTS (SELECT FROM pg_depend d WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e')
UNION ALL
SELECT what, place, name, kind, flag, '', false, ''
FROM (
	SELECT 'missing' AS what, '' AS place, '' AS name, '' AS kind, false AS flag FROM behind WHERE oid NOT IN (SELECT oid FROM pg_class)
	UNION ALL
	SELECT 'statistics', '', '', '', false FROM behind
	WHERE behind.oid IN (SELECT oid FROM telling) OR behind.oid IN (SELECT c.oid FROM pg_class c WHERE c.relkind = 't')
	UNION ALL
	SELECT 'statistics', '', '', '', false FROM rules
	WHERE EXISTS (SELECT FROM telling WHERE strpos(rules.action, ':relid ' || telling.oid || ' ') > 0)
	UNION ALL
	SELECT 'called', '', p.proname::text, '', false FROM pg_proc p
	WHERE ` + opaque + ` AND (
		p.oid IN (SELECT d.refobjid FROM rules JOIN pg_depend d ON d.classid = rules.class AND d.objid = rules.oid AND d.refclassid = 'pg_proc'::regclass)
		OR p.oid IN (SELECT o.oprcode FROM rules JOIN pg_depend d ON d.classid = rules.class AND d.objid = rules.oid AND d.refclassid = 'pg_operator'::regclass
			JOIN pg_operator o ON d.refobjid IN (o.oid, o.oprcom, o.oprnegate))
		OR p.oid < 16384 AND EXISTS (SELECT FROM rules WHERE strpos(rules.action, ':funcid ' || p.oid || ' ') > 0))
	UNION ALL
	-- Calls in the query itself are found by their names, because PostgreSQL does not tell them. Namesakes count too.
	-- With a cast from a row that happens by itself, a row can be any argument.
	SELECT 'named', '', p.proname::text,
		CASE
			WHEN p.pronargs = 0 THEN ''
			WHEN p.provariadic <> 0 OR p.proargtypes[0] IN (SELECT oid FROM pg_type WHERE typtype IN ('c', 'p', 'd'))
				OR EXISTS (SELECT FROM pg_cast k JOIN pg_type t ON t.oid = k.castsource WHERE k.oid >= 16384 AND k.castcontext = 'i' AND t.typtype IN ('c', 'p', 'd'))
				THEN 'row'
			ELSE 'value'
		END, false
	FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
	WHERE ` + opaque + ` AND p.prorettype NOT IN ('trigger'::regtype, 'event_trigger'::regtype)
		AND strpos(lower($1), lower(replace(p.proname, '"', '""'))) > 0
		AND (n.nspname::text = ANY ($2::text[]) OR strpos(lower($1), lower(replace(n.nspname, '"', '""'))) > 0)
	UNION ALL
	-- Words such as LIKE and BETWEEN are operators too. The planner can put the negation or the mirror image of one in its place.
	SELECT 'called', '', p.proname::text, '', false FROM pg_operator o JOIN pg_proc p ON p.oid = o.oprcode
	WHERE ` + opaque + ` AND EXISTS (
		SELECT FROM pg_operator written WHERE written.oid IN (o.oid, o.oprcom, o.oprnegate) AND (
			strpos($1, written.oprname) > 0 OR written.oprname IN ('=', '<>', '<', '<=', '>', '>=', '~~', '!~~', '~~*', '!~~*', '~', '!~')))
	UNION ALL
	-- In the text, an array has the name of what is in it. flag is whether the type belongs to a table, whose name usually means that.
	SELECT 'checked', t.typname::text, checked.function, '', EXISTS (SELECT FROM pg_class c WHERE c.oid = t.typrelid AND c.relkind <> 'c')
	FROM checked JOIN pg_type t ON t.oid = checked.oid
	WHERE strpos(lower($1), lower(replace(t.typname, '"', '""'))) > 0
	UNION ALL
	SELECT 'called', '', checked.function, '', false FROM checked
	WHERE checked.oid IN (SELECT d.refobjid FROM rules JOIN pg_depend d ON d.classid = rules.class AND d.objid = rules.oid AND d.refclassid = 'pg_type'::regclass)
	UNION ALL
	-- The same in a view that fills the rows of a table from JSON. It does not depend on their type.
	SELECT 'called', '', checked.function, '', false
	FROM checked JOIN pg_class c ON c.reltype = checked.oid AND c.oid IN (SELECT oid FROM behind)
	WHERE EXISTS (SELECT FROM rules JOIN pg_proc p ON p.proname LIKE '%populate_record%' AND strpos(rules.action, ':funcid ' || p.oid || ' ') > 0)
) other`
