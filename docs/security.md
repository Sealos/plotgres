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
- To replace the key, you will set the new one, and move the old one to `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS`. The setting exists, but has no effect until connections do.

[ADR 6](adr/0006-credential-encryption.md) describes the encryption.

## A read-only role for your data

Plotgres is designed to read your data and never change it: each query will run in a read-only transaction that is rolled back. That is a second line of defence, not the first. A function in the database can have effects outside of a transaction. **What the role may do in PostgreSQL is the real limit.**

So prepare a role that can only read. You cannot connect a database in Plotgres yet, but the role is useful with every tool. Run this in the database that you want to explore, as a role that may create roles and owns the tables. Replace the names and the password:

```sql
CREATE ROLE plotgres_reader LOGIN PASSWORD 'change-me' CONNECTION LIMIT 10;
GRANT CONNECT ON DATABASE shop TO plotgres_reader;
GRANT USAGE ON SCHEMA public TO plotgres_reader;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO plotgres_reader;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO plotgres_reader;
```

- The last line covers tables that you create later. It applies only to tables created by the role that runs it. Repeat it for every role that creates tables, or for more schemas.
- To hide a table or a column, do not grant it. For example, `GRANT SELECT (id, created_at) ON customers TO plotgres_reader` instead of the whole table.
- On PostgreSQL 14, every role may create tables in the schema `public` by default. Remove that with `REVOKE CREATE ON SCHEMA public FROM PUBLIC`.
- Do not use `pg_read_all_data` or a superuser. They can also read the tables of Plotgres itself, if those are on the same server. Plotgres will refuse such a role.
- Do not use the role from `DATABASE_URL`. It owns the data of Plotgres.

Check the result. Reading must work, and writing must fail with "permission denied":

```sh
psql 'postgres://plotgres_reader:change-me@db.example.com:5432/shop' \
  --command 'SELECT count(*) FROM orders' \
  --command 'DELETE FROM orders'
```

## What Plotgres does today

- **Passwords** of users are stored as Argon2id hashes. They need at least 12 characters.
- **Sessions** end after 7 days without use, and 30 days after signing in. An administrator can deactivate a user, which ends their sessions. The database holds only a hash of each session token.
- **Guessing passwords** gets slower after several failed attempts, for each address and for each account. No account is ever locked. An attacker with very many addresses can still keep sign-in busy. The limits are in [Development](development.md#users-and-sessions).
- **The first administrator** needs a one-time token from the log.
- **Requests from other sites** are refused, and the browser may load only files that come from Plotgres itself.
- **The container** runs as an unprivileged user, has no shell, and works with a read-only file system.

There is no email, so nobody can reset their own password if they forget it. An administrator sets a new one for them. **Create a second administrator**: if the only one forgets the password, Plotgres has no way to set a new one.

## Report a vulnerability

Please do not open a public issue. Use the [private form on GitHub](https://github.com/Sealos/plotgres/security/advisories/new).
