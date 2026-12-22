# Security

This page is for people who run Plotgres. It says what you have to do yourself, and what Plotgres does. [Issue #22](https://github.com/Sealos/plotgres/issues/22) is the security review before the first stable version. It has not happened yet.

## The encryption key

You will give Plotgres the passwords of your databases. It has to read them back to connect, so it cannot store them as hashes. It encrypts them with the key in `PLOTGRES_ENCRYPTION_KEY`. The key is never written to the database, so a copy of the database alone does not reveal the passwords.

The image of today has no connections yet. It requires the key and checks it, but does not use it. Set a real key anyway, so that nothing changes later.

Create a key:

```sh
openssl rand -base64 32
```

**Make a backup of the key, and keep it apart from the backups of the database.** Someone who has both can read the passwords. Someone who has only one cannot.

- If you lose the key, you have to enter the password of every connection again. Everything else survives.
- Do not commit the key to a Git repository, also not to a private one.
- To replace the key, set the new one, and move the old one to `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS`. A stored password gets the new key when its connection is saved again. Keep the old key until you saved every connection.

[ADR 6](adr/0006-credential-encryption.md) describes the encryption.

## A read-only role for your data

Plotgres is designed to read your data and never change it: each query runs in a read-only transaction that is rolled back. That is a second line of defence, not the first. A function in the database can have effects outside of a transaction. **What the role may do in PostgreSQL is the real limit.**

So prepare a role with as few privileges as possible. There is no page for connecting a database in Plotgres yet, but the role is useful with every tool. Connect to the database that you want to explore, as an administrator or as the owner of its tables and schemas. Replace the names and the password:

```sql
CREATE ROLE plotgres_reader LOGIN PASSWORD 'change-me' CONNECTION LIMIT 10;
GRANT CONNECT ON DATABASE shop TO plotgres_reader;
GRANT USAGE ON SCHEMA public TO plotgres_reader;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO plotgres_reader;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO plotgres_reader;
```

- The last line lets the role read tables that you create later. It applies only to tables created by the role that runs it. Repeat it for every role that creates tables. For more schemas, repeat the last three lines.
- If PostgreSQL warns that "no privileges were granted", the command did nothing. The owner of the object or a superuser must run it.
- Do not use `pg_read_all_data` or a superuser. They can read far more than you want to show, and also the tables of Plotgres itself, if those are on the same server. There, Plotgres refuses such a role. Elsewhere it only warns about a superuser.
- Do not use the role from `DATABASE_URL`. It owns the data of Plotgres.

### Hide a table or a column

Privileges add up. The commands above let the role read every table, so granting less afterwards hides nothing. Take the privilege away first, then give back the columns that may be seen:

```sql
REVOKE SELECT ON customers FROM plotgres_reader;
GRANT SELECT (id, created_at) ON customers TO plotgres_reader;
```

To hide the whole table, leave out the second line. Then check a hidden column. The answer must be `false`:

```sql
SELECT has_column_privilege('plotgres_reader', 'customers', 'email', 'SELECT');
```

- New tables get the default privileges, so the role can read them at once. If a new table has secrets, revoke `SELECT` in the same transaction that creates it. Or leave out `ALTER DEFAULT PRIVILEGES`, and grant each new table yourself.
- A view shows what its owner can read. Hide the views of a hidden table too.
- `GRANT SELECT ON ALL TABLES` makes everything visible again. Do not repeat it after you hid something.

### Check what the role can do

This query lists what the role may do besides reading, itself or through another role. It only reads the system catalogs, so it changes nothing, even if the role can do too much. Run it as an administrator, in the same database:

```sql
WITH role AS (
  SELECT * FROM pg_roles WHERE pg_has_role('plotgres_reader', oid, 'MEMBER')
), relation AS (
  SELECT c.oid, c.relkind, format('%I.%I', n.nspname, c.relname) AS name
  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE c.relkind IN ('r', 'p', 'v', 'f', 'S') AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
), finding AS (
  SELECT 'member of' AS object, rolname::text AS name, 'everything that role can do' AS can
  FROM role WHERE rolname <> 'plotgres_reader'
  UNION ALL
  SELECT 'role', rolname, attribute
  FROM role, LATERAL (VALUES
    ('SUPERUSER', rolsuper), ('CREATEROLE', rolcreaterole), ('CREATEDB', rolcreatedb),
    ('REPLICATION', rolreplication), ('BYPASSRLS', rolbypassrls)) AS a (attribute, has)
  WHERE has
  UNION ALL
  SELECT 'database', datname, privilege
  FROM role, pg_database d, unnest(ARRAY['CONNECT', 'CREATE', 'TEMPORARY']) AS privilege
  WHERE datallowconn AND has_database_privilege(role.oid, d.oid, 'CONNECT')
    AND has_database_privilege(role.oid, d.oid, privilege)
    AND (datname <> current_database() OR privilege <> 'CONNECT')
  UNION ALL
  SELECT 'schema', nspname, 'CREATE'
  FROM role, pg_namespace n WHERE has_schema_privilege(role.oid, n.oid, 'CREATE')
  UNION ALL
  SELECT CASE relkind WHEN 'S' THEN 'sequence' ELSE 'table' END, relation.name, privilege
  FROM role, relation,
    unnest(ARRAY['INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'REFERENCES', 'TRIGGER', 'USAGE']) AS privilege
  WHERE CASE
    WHEN relkind = 'S' THEN
      CASE WHEN privilege IN ('USAGE', 'UPDATE') THEN has_sequence_privilege(role.oid, relation.oid, privilege) END
    WHEN privilege = 'USAGE' THEN false
    WHEN privilege IN ('INSERT', 'UPDATE', 'REFERENCES') THEN has_any_column_privilege(role.oid, relation.oid, privilege)
    ELSE has_table_privilege(role.oid, relation.oid, privilege)
  END
  UNION ALL
  SELECT 'function', p.oid::regprocedure::text, 'run with the privileges of ' || pg_get_userbyid(proowner)
  FROM role, pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
  WHERE prosecdef AND prorettype NOT IN ('trigger'::regtype, 'event_trigger'::regtype)
    AND has_function_privilege(role.oid, p.oid, 'EXECUTE') AND has_schema_privilege(role.oid, n.oid, 'USAGE')
)
SELECT object, name, string_agg(DISTINCT can, ', ') AS can FROM finding GROUP BY object, name
UNION ALL
SELECT 'checked', current_database(), 'what the other rows say'
ORDER BY object, name;
```

The row `checked` names the database that you looked at. For the others:

| Row | What to do |
|---|---|
| `member of`, `role` | There must be none. Start again with a new role instead of repairing this one |
| `table`, `sequence` | There must be none. Revoke the privilege from the role, or from `PUBLIC` if everybody has it |
| `schema`, `database`, `function` | PostgreSQL gives some of these to everybody. [See below](#what-everybody-may-do) |

Then check that the role can sign in and read. `psql` asks for the password:

```sh
psql 'postgres://plotgres_reader@db.example.com:5432/shop?sslmode=verify-full&sslrootcert=system' \
  --command 'SELECT 1 FROM orders LIMIT 1'
```

`sslrootcert=system` uses the certificate authorities of your system and needs `psql` 16 or later. With an older one, or with a private authority, give the path of a certificate file instead. **Never test with a real `DELETE` or `UPDATE`.** If the role can write after all, your data is gone.

### What everybody may do

Every role belongs to `PUBLIC`, and PostgreSQL gives `PUBLIC` some privileges by itself. You cannot take them away from one role, only from everybody. Other applications may need them, so first grant them to the roles of those applications.

| The role can | Take it away from everybody | Who must run it |
|---|---|---|
| Create tables in the schema `public`. This is so on PostgreSQL 14, and in databases that were upgraded or restored from version 14 or older | `REVOKE CREATE ON SCHEMA public FROM PUBLIC` | Owner of the schema |
| Create temporary tables, which can fill the disk | `REVOKE TEMPORARY ON DATABASE shop FROM PUBLIC` | Owner of the database |
| Connect to the other databases of the server | `REVOKE CONNECT ON DATABASE other FROM PUBLIC` | Owner of that database |
| Run functions. One that is marked `SECURITY DEFINER` has the privileges of its owner, so it can write | `REVOKE EXECUTE ON FUNCTION name(arguments) FROM PUBLIC` | Owner of the function |

A superuser can run all of them. If anyone else does, PostgreSQL may only warn that "no privileges could be revoked", and nothing changes. So run the query again afterwards. Run it again after you create functions too, because everybody may run a new function.

Some things remain that the query does not show. The role can change its own password, create large objects, and slow down the server with heavy queries. Functions of extensions such as `dblink` can reach other servers, so install such extensions only where you need them.

## What Plotgres does today

- **Passwords** of users are stored as Argon2id hashes. They need at least 12 characters.
- **Sessions** end after 7 days without use, and 30 days after signing in. An administrator can deactivate a user, which ends their sessions. The database holds only a hash of each session token.
- **Guessing passwords** gets slower after several failed attempts, for each address and for each account. No account is ever locked. An attacker with very many addresses can still keep sign-in busy. The limits are in [Development](development.md#users-and-sessions).
- **The first administrator** needs a one-time token from the log.
- **The audit log** says who signed in, who changed users, access and connections, and who exported or deleted something. Administrators find it under **Activity**, with all queries and those that run now. It does not contain passwords, and of a changed connection only which fields changed. An administrator of PostgreSQL can change it, so copy it elsewhere if you need proof against them. [How long it is kept](configuration.md#history-and-audit-log) is a setting.
- **Requests from other sites** are refused, and the browser may load only files that come from Plotgres itself.
- **The container** runs as an unprivileged user, has no shell, and works with a read-only file system.

There is no email, so nobody can reset their own password if they forget it. An administrator sets a new one for them. **Create a second administrator**: if the only one forgets the password, Plotgres has no way to set a new one.

## Report a vulnerability

Please do not open a public issue. Use the [private form on GitHub](https://github.com/Sealos/plotgres/security/advisories/new).
