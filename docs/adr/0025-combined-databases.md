# 25. Combining databases with postgres_fdw

Status: accepted

## Context

People want to join tables of several PostgreSQL databases in one question. PostgreSQL can do it with `postgres_fdw`, but setting it up safely needs knowledge that few people have, and mistakes do not show. Plotgres reads the databases that people connect and never changes them.

These facts were tried out with PostgreSQL 14 and 18 in both directions, and for connecting also with 16:

- **Read-only mode does not cross.** `postgres_fdw` begins an ordinary transaction on the other server. In a read-only transaction here, a view there whose function calls `nextval()` or writes to a table did both. The rollback undoes the table, but not the sequence. PostgreSQL 19 carries the mode over.
- **Cancelling and `statement_timeout` do cross**, while a query runs: this server sends a cancel request to the other one. So does the end of the session.
- **While connecting, versions 14 and 15 cannot be interrupted.** A query with a limit of 2 seconds took more than two minutes, until the operating system gave up. `connect_timeout` ends that. From version 16 on, cancelling works, but `connect_timeout` is ignored, because the library leaves it to the caller. `tcp_user_timeout` limits it there.
- **If the network breaks in the middle, the query there goes on**, in every version, because the cancel request does not arrive. On version 14, this server also waited more than two minutes to send it, whatever the options say.
- **Connections stay open** in the session that made them, also after `DISCARD ALL`.
- **A role with `USAGE` on the foreign server can read the password** of its own user mapping in `pg_user_mappings`. Reading foreign tables does not need `USAGE`.
- `IMPORT FOREIGN SCHEMA` uses the user mapping of whoever runs it.

## Decision

**Plotgres writes SQL and never runs it**, also not after a confirmation. Two scripts and two that undo them come from the server, where names are quoted and the tests run them on real servers. Nothing about it is stored: the databases know what they have.

**The user on the other server is the limit.** The script makes one for this purpose, with `SELECT` on the chosen tables, `default_transaction_read_only`, limits of time and of connections. These hold when this server cannot say anything any more.

**Placeholders have no quotes**, so PostgreSQL refuses a script that nobody filled in. With quotes, a hurried administrator would create a user whose password is in our documentation. Plotgres never puts a stored password into text, nor the user of the other connection.

**One user mapping for the role of the connection.** Never `PUBLIC`, and no `USAGE` on the server. The administrator has a mapping only during the import, in the same transaction.

**Tables are named one by one** if they come from a connection. "All tables of the schema" would add some that this connection cannot see. For the same reason, a table with columns that this connection may not read is not offered. For a server that is typed in, a schema can be given as a whole.

**Names that could deceive are refused**: control characters, line breaks and characters that change the direction of text. The names come from another database, and a line break could end a comment in the script.

**No connection is kept** (`keep_connections` off). Plotgres keeps sessions for reuse, and each would hold one on the other server. A new connection costs some milliseconds for each query, and also uses changed settings at once.

**`use_remote_estimate` is on**, because nobody runs `ANALYZE` on foreign tables from the first day. It costs a few more round trips. `async_capable` stays off: it helps only when partitions or parts of a `UNION ALL` are on different servers.

**A check reads one row of each table**, as the role of the connection, for at most 50 tables and about 20 seconds. It gives a finding for each thing that is missing, with what to do. It also warns about foreign servers that were set up by hand with less safe or slower settings. It cannot see what the user may do on the other server.

**Failures are recognised by the function of PostgreSQL that raised them.** Messages are translated, and codes are those of the other server. The details have the address and the user there, so only administrators get them. The reasons for a failed connection have no code, so their English text is used, and in other languages they are all "cannot be reached".

**The schema has the names of the server and of the remote table for everybody who may explore**, and the host, the port and the database only for administrators, as for a connection. Each option is read by its name, because others can hold secrets. The options of user mappings are never read.

**Joins are guessed only where a foreign table is involved.** Everywhere else, foreign keys say it better. A guess needs a name such as `customer_id` for `customers`, or a key with the same name on the other side, and the same type. Its columns are shown at once, because a person has to confirm it.

**Our own data counts as elsewhere.** A role is refused if it can read a foreign table that shows the metadata of a Plotgres, as with a table or a view. It is recognised by:

1. the schema name `plotgres` on the other server, which is reserved here too
2. the schema of this installation, on a foreign server with the host, port and database of `DATABASE_URL`
3. columns that no other program has, such as `password_ciphertext` in `connections`. One such table gives away the others of the same server and schema.

It is only a warning if the foreign server leads to the database of the metadata, or to a schema with the same name elsewhere. The first is allowed for local tables too. The second can be anything, for example a schema `reports`. Refusing every table `users` with a `password_hash` would lock out ordinary programs.

## Alternatives

- **Run the SQL for the administrator**: needs a role that can change the database, and breaks the promise that Plotgres only reads.
- **Join in Plotgres**: a second query engine, with its own memory, types and limits.
- **Import `pg_settings` of the other server** to see whether its user is read-only: one more table for everybody, for something that only the check needs.
- **Generate a password in the browser**: it would then be in a page, a screenshot or a chat.
- **`dblink`**: every query would need SQL inside of a string.

## Consequences

- Access is decided by the connection that has the foreign tables. The page and the guide say so before there is any SQL. Row-level security with the identity of a person ends at the border of the server.
- Another host name for the server of the metadata, a proxy, or a view on the other side cannot be recognised. The privileges of the user there have to prevent that.
- Someone who may create foreign tables in a connected database can make Plotgres refuse a role, as with [local tables](0019-name-of-the-schema.md).
- Each query to another server connects again, which its password check makes slower than one that is kept.
- Statistics of foreign tables stay unknown until somebody runs `ANALYZE`, so the schema browser shows no number of rows.
- A query can use as many connections on the other server as run at once, for each instance of Plotgres. With many instances, the limit of the user there has to be raised.
