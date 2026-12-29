# 4. Metadata storage and migrations

Status: accepted

## Context

Plotgres needs durable storage for users, connections, questions and dashboards. The product targets teams that already run PostgreSQL.

## Decision

Store metadata in one schema of a PostgreSQL 14 or later database, given by `PLOTGRES_DATABASE_URL`. It can be a dedicated database or an existing one. The schema is called `plotgres` unless [another name](0019-name-of-the-schema.md) is set. Migrations are numbered, forward-only SQL files embedded in the binary. They run at startup, each in a transaction, under a PostgreSQL advisory lock so several instances can start together.

Definitions use typed columns and child tables, not JSON.

## Alternatives

- **SQLite**: removes one dependency for a trial, but adds a second SQL dialect, a volume to back up and no path to several instances.
- **JSON documents for questions and visualizations**: fewer tables, but no constraints, harder migrations and silent drift.

## Consequences

- One backup covers everything except the encryption key.
- Downgrading requires restoring a backup.
- The metadata role needs to create tables in its schema, and owns them. Data connections should use a different, read-only role.
- A data role that can read the metadata schema would expose password hashes to anyone who writes SQL. `pg_read_all_data` and superuser include that access. Plotgres refuses to use a connection whose role can read a Plotgres metadata schema.
- That check runs whenever a pooled connection is opened, not only on save, because grants change. It covers table and column privileges, for the role itself and for every role it can switch to with `SET ROLE`. A single `SELECT` can switch roles and read a table through `query_to_xml`, so checking only the current role is not enough.
- The check follows views, materialized views and table inheritance from the metadata schema into every other schema, in the directions in which its rows can be read. A table that only shares a parent with the metadata does not count. It cannot detect a `SECURITY DEFINER` function that reads the metadata, a view that reads it through a function, or a copy of the tables. Whoever creates those already had access to the metadata.
- A role with `REPLICATION` is refused in a database that holds the metadata, because logical decoding shows changes to every table without any privilege on it.
- When the data connection is on the same server as the metadata, compared by system identifier, membership in `pg_execute_server_program`, `pg_read_server_files` or `pg_write_server_files` is also refused, because it reaches the metadata through the file system. `EXECUTE` on `pg_read_file` or `pg_read_binary_file` counts too. A server that does not reveal its identifier is treated as the same one.
