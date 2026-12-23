# Security

This page is for people who run Plotgres. It says what you have to do yourself, and what Plotgres does. [Issue #22](https://github.com/Sealos/plotgres/issues/22) is the security review before the first stable version. It has not happened yet.

## The encryption key

You give Plotgres the passwords of your databases. It has to read them back to connect, so it cannot store them as hashes. It encrypts them with the key in `PLOTGRES_ENCRYPTION_KEY`. The key is never written to the database, so a copy of the database alone does not reveal the passwords.

Create a key:

```sh
openssl rand -base64 32
```

**Make a backup of the key, and keep it apart from the backups of the database.** Someone who has both can read the passwords. Someone who has only one cannot.

- If you lose the key, you have to enter the password of every connection again. Everything else survives.
- Do not commit the key to a Git repository, also not to a private one.
- To replace the key, set the new one, and move the old one to `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS`, which you have to [add as a setting](configuration.md#add-or-change-a-setting). A stored password gets the new key when its connection is saved again. Keep the old key until you saved every connection.

[ADR 6](adr/0006-credential-encryption.md) describes the encryption.

### Stored results

The key also encrypts the results of questions [with a schedule](daily-use.md#schedules), which are in the database of Plotgres. Nothing else of your data is stored.

- **Backups contain them**, encrypted. Someone who has a backup and the key can read them. To leave them out, add `--exclude-table-data='plotgres.question_result*'` to `pg_dump`. The next runs bring them back.
- If the key is lost or replaced, results that cannot be read count as missing. The questions run again, so there is nothing to do.
- The access to the connection is checked each time a result is shown. Results are deleted when the question, its defaults or the database of the connection change.
- **Tell the database who runs a query** and stored results exclude each other, because each person can get other rows.
- To have none, choose **Do not store results** in a connection. This also deletes those that are there.

[ADR 14](adr/0014-stored-results.md) describes this.

## A read-only role for your data

Plotgres reads your data and never changes it: each query runs in a read-only transaction that is rolled back. That is a second line of defence, not the first. A function in the database can have effects outside of a transaction. **What the role may do in PostgreSQL is the real limit.**

So prepare a role with as few privileges as possible, before you connect the database to Plotgres. Everyone who may write SQL on the connection can read everything that this role can read. Connect to the database that you want to explore, as an administrator. The owner of the tables and schemas can run everything except the first command, which needs a superuser or a role with `CREATEROLE`. Replace the names and the password:

```sql
CREATE ROLE plotgres_reader LOGIN PASSWORD 'change-me' CONNECTION LIMIT 10;
GRANT CONNECT ON DATABASE shop TO plotgres_reader;
GRANT USAGE ON SCHEMA public TO plotgres_reader;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO plotgres_reader;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO plotgres_reader;
```

- The last line lets the role read tables that you create later. It applies only to tables created by the role that runs it. Repeat it for every role that creates tables. For more schemas, repeat the last three lines.
- If PostgreSQL warns that "no privileges were granted", the command did nothing. The owner of the object or a superuser must run it.
- Do not use `pg_read_all_data` or a superuser. They can read far more than you want to show. [Plotgres refuses or warns about](#enter-it-in-plotgres) only some of these roles.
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

### Enter it in Plotgres

An administrator opens **Connections**, then **New connection**, and enters the host, the database and this role.

- **TLS mode** starts at `verify-full`, which encrypts the connection and checks the certificate and the host. If your own authority or your cloud provider's signed the certificate, paste the certificate of that authority. With `require`, the connection is encrypted, but someone could pretend to be your server. With `disable`, the password and the data can be read on the way.
- **Test connection** signs in and warns if the role is a superuser, can change data, can replicate, can read everything through `pg_read_all_data`, or can reach the files or programs of the server. It does not find everything that [the query above](#check-what-the-role-can-do) finds.
- Plotgres refuses a role that could read its own data, such as the hashes of passwords:
  - in the database that holds the tables of Plotgres, every role that can read them. This includes `pg_read_all_data`.
  - in every database of the same server, a superuser, and a role that can reach the files or programs of the server. On another server, Plotgres only warns about these.
- With **Tell the database who runs a query**, Plotgres also refuses every role that row-level security does not apply to: superusers and roles with `BYPASSRLS` or `REPLICATION`, on any server.
- **Default access level** starts at **None**, so that only administrators can use the connection. Give access to each person, or choose a level for everybody.
- **Limits** protect the database: the time, the rows and the size of one query, and the number of connections.
- The password is never shown again. If you change the host, the port, the user or the encryption, you have to enter it again, so that an administrator who does not know it cannot send it to another server.

By default, administrators can point Plotgres at almost every host that it can reach, also inside your network. Only addresses that cannot be a database, such as the metadata service of a cloud, are always refused. [`PLOTGRES_ALLOWED_HOSTS`](configuration.md#all-settings) limits this.

## Users and passwords

Only an administrator can add users. Plotgres sends no email, so it gives the administrator a link for each new person, who chooses a password with it. [Getting started](getting-started.md#invite-a-colleague) shows how.

- **A link works once and for 24 hours.** It is shown once. Whoever has it can take the account, so send it in a way that only this person can read. If someone else used it first, it does not work for the right person: then reset the password at once.
- A newer link, a deactivation, and a change of the email or the role end the link before.
- **Reset password** is for someone who forgot it. The old password stops working and all sessions of the person end at once, not only when the new link is used. Check that the request really comes from this person.
- **Deactivate** a person who leaves. They are signed out at once. What they made stays, and so does their access, for when you activate them again.
- Everyone can change their own password and end their own sessions, in their account.

**Create a second administrator, and check that they can sign in.** Nobody can reset their own password. If the only administrator forgets it, Plotgres has no way to set a new one. Plotgres refuses to deactivate the last administrator who has a password, or to take away their role.

## What everyone who signs in can see

- The names, descriptions and authors of **all dashboards**, and the texts and titles that were written on them. There are no private dashboards. Do not write anything secret there.
- For a card whose data they may not see, only that it exists. It shows "No access", without its title.
- The filters of a dashboard with their labels and defaults, if they act on at least one card that the person may see. Do not make a secret the default of a filter. An editor can also find out that a filter which they cannot see has a certain name, because they get an error when they use the same one.

With the level View on a connection, a person also sees its name, and its saved questions with their results, and can export them. The SQL stays hidden, but the names of parameters and columns do not.

Every editor can change and delete every dashboard. With the level Explore, an editor can read everything in the tables that the role of the connection can read, except system tables, and change and delete the questions that were built. With the level SQL, they can do so with every question, and run any SQL.

[The access levels](getting-started.md#roles-and-access-levels) are explained in Getting started.

## What is recorded

Plotgres records each query: who ran it, when, the SQL and the outcome, but not the result or the values of parameters. Queries of schedules are there too, with the owner of the schedule. A stored result that is shown is not, because no query runs. People who write SQL find their own queries in the editor. Administrators see those of everybody under **Activity**, and can cancel the ones that run.

The values of the filters of a dashboard are in the address of the page. Plotgres does not log addresses with their values, but browsers keep them, and your reverse proxy probably logs them. See [Daily use](daily-use.md#filters-of-a-dashboard).

The audit log, also under **Activity**, says who signed in or failed to, who changed users, connections, access and schedules, and who started an export or deleted something, with the time and the address. Of a changed connection it names the fields that changed, with the old and the new value only for the default access. It never has a password. An administrator of PostgreSQL can change it, so copy it elsewhere if you need proof against them.

Old entries of both are deleted. [How long they are kept](configuration.md#history-and-audit-log) is a setting.

## What Plotgres does

- **Passwords** of users are stored as Argon2id hashes. They need at least 12 characters.
- **Sessions** end after 7 days without use, and 30 days after signing in. The database holds only a hash of each session token, and of each link to choose a password.
- **Guessing passwords** gets slower after several failed attempts, for each address and for each account. No account is ever locked. An attacker with very many addresses can still keep sign-in busy. The limits are in [Development](development.md#users-and-sessions).
- **The first administrator** needs a one-time token from the log.
- **Requests from other sites** are refused, and the browser may load only files that come from Plotgres itself.
- **The container** runs as an unprivileged user, has no shell, and works with a read-only file system.

## Check what you install

Every version after 0.1.0 is signed on GitHub by the workflow that built it. With the [GitHub CLI](https://cli.github.com), you can check that an image comes from the code of its version in this repository. Replace `1.2.3`, twice:

```sh
gh attestation verify oci://ghcr.io/sealos/plotgres:1.2.3 --repo Sealos/plotgres \
  --signer-workflow Sealos/plotgres/.github/workflows/ci.yml --source-ref refs/tags/v1.2.3
```

This covers both architectures. The command fails if the image was not signed. For the Helm chart, download the package first:

```sh
helm pull oci://ghcr.io/sealos/charts/plotgres --version 1.2.3
gh attestation verify plotgres-1.2.3.tgz --repo Sealos/plotgres \
  --signer-workflow Sealos/plotgres/.github/workflows/ci.yml --source-ref refs/tags/v1.2.3
```

A tag such as `latest` moves. To run exactly what you checked, use the digest that the command prints.

## Report a vulnerability

Please do not open a public issue. Use the [private form on GitHub](https://github.com/Sealos/plotgres/security/advisories/new).
