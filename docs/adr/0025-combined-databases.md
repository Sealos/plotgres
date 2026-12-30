# 25. Combining databases with postgres_fdw

Status: accepted

## Context

People want to join tables of several PostgreSQL databases in one question. PostgreSQL can do it with `postgres_fdw`, but setting it up safely needs knowledge that few people have, and mistakes do not show. Plotgres reads the databases that people connect and never changes them.

These facts were tried out with PostgreSQL 14 and 18 in both directions, and for connecting also with 16:

- **Read-only mode does not cross**, up to PostgreSQL 18. `postgres_fdw` begins an ordinary transaction on the other server. In a read-only transaction here, a view there whose function calls `nextval()` or writes to a table did both. The rollback undoes the table, but not the sequence. PostgreSQL 19 carries the mode over.
- **Cancelling and `statement_timeout` do cross**, while a query runs: this server sends a cancel request to the other one. So does the end of the session.
- **While connecting, versions 14 and 15 cannot be interrupted.** A query with a limit of 2 seconds took more than two minutes, until the operating system gave up. `connect_timeout` ends that. From version 16 on, cancelling works, but `connect_timeout` is ignored, because the library leaves it to the caller. `tcp_user_timeout` limits it there.
- **If the network breaks in the middle, the query there goes on**, in every version, because the cancel request does not arrive. On version 14, this server also waited more than two minutes to send it, whatever the options say.
- **Connections stay open** in the session that made them, also after `DISCARD ALL`.
- **A role with `USAGE` on the foreign server can read the password** of its own user mapping in `pg_user_mappings`. Reading foreign tables does not need `USAGE`.
- **If the other machine is there and only its PostgreSQL is silent, no option helps** from version 16 on: the network acknowledges everything, so `tcp_user_timeout` never counts. The query ends at its own time limit. If the server falls silent in the middle of a query, version 18 took 30 seconds more, because it also waits for the answer to its cancel request, and version 14 waited as long as the other server was silent.
- `IMPORT FOREIGN SCHEMA` uses the user mapping of whoever runs it. `ANALYZE` uses that of the owner of the table, whoever runs it, and a view or the refresh of a materialized view that of the owner of the view.
- **Up to version 14, and in databases that come from there, everybody may create things in `public`.** Functions there with better fitting types than those of PostgreSQL run with the rights of an administrator whose SQL calls them without a schema.

## Decision

**Plotgres writes SQL and never runs it**, also not after a confirmation. Two scripts and two that undo them come from the server, where names are quoted and the tests run them on real servers. Nothing about it is stored: the databases know what they have.

**The user on the other server is the limit.** The script makes one for this purpose, with `SELECT` on the chosen tables, `default_transaction_read_only`, limits of time and of connections. These hold when this server cannot say anything any more.

**Placeholders have no quotes**, so PostgreSQL refuses a script that nobody filled in. With quotes, a hurried administrator would create a user whose password is in our documentation. Plotgres never puts a stored password into text, nor the user of the other connection.

**The SQL finds nothing by a search path of others.** Each script begins with `SET LOCAL search_path = pg_catalog, pg_temp`. The undo also writes the schema before each function, operator, type and table, so that it is safe for someone who runs only a part of it. The types of imported tables come from the other server, and only the search path is there for them. The extension goes to `pg_catalog`, because functions of others in `public` could stop its installation.

**The tables have an owner of their own**, a role that cannot sign in. It has a user mapping and `USAGE` on the server, does the import, and makes `ANALYZE` and views possible. The role of the connection has the second mapping, without `USAGE`. Never `PUBLIC`, and never an administrator, not even during the import. We tried the other ways: with a mapping for the administrator, the password stays with a person, and `ANALYZE` breaks when that person leaves. With the role of the connection as the owner, everyone who writes SQL could change and drop the tables. Whoever runs part 2 becomes a member of the new role, because someone who is no superuser could not import or undo otherwise.

**Each setup has a random code.** It is in the name of the user there, in that of the owner here, and in the comment of these two, of the server and of the schema. The undo compares the comments and stops if one is different. So the undo of a setup that failed, because a name was taken, leaves the owner of that name alone. A code that follows from the names would be the same for a second try, and then the undo of that would remove the first. The extension has a comment too if a script installed it, and goes with the last server.

**Tables are named one by one** if they come from a connection. "All tables of the schema" would add some that this connection cannot see. For the same reason, a table with columns that this connection may not read is not offered. For a server that is typed in, a schema can be given as a whole.

**Names that could deceive are refused**: control characters, line breaks, characters that change the direction of text or that nobody sees, and spaces that look like the usual one. The message says where the character is. The names come from another database, and a line break could end a comment in the script.

**No connection is kept** (`keep_connections` off). Plotgres keeps sessions for reuse, and each would hold one on the other server. A new connection costs some milliseconds for each query, and also uses changed settings at once.

**`use_remote_estimate` is on**, because nobody runs `ANALYZE` on foreign tables from the first day. The SQL does not run it either: before version 16 it reads all of each table, in the same transaction. It costs a few more round trips. `async_capable` stays off: it helps only when partitions or parts of a `UNION ALL` are on different servers.

**A check reads one row of each table**, as the role of the connection, for at most 50 tables and about 20 seconds. It gives a finding for each thing that is missing, with what to do. It also warns about foreign servers that were set up by hand with less safe or slower settings. It cannot see what the user may do on the other server.

**Failures are recognised by the function of PostgreSQL that raised them.** Messages are translated, and codes are those of the other server. The details have the address and the user there, so only administrators get them. The reasons for a failed connection have no code, so their English text is used, and in other languages they are all "cannot be reached".

**The schema has the names of the server and of the remote table for everybody who may explore**, and the host, the port and the database only for administrators, as for a connection. Each option is read by its name, because others can hold secrets. The options of user mappings are never read.

**Joins are guessed only where a foreign table is involved.** Everywhere else, foreign keys say it better. A guess needs a name such as `customer_id` for `customers`, or a key with the same name on the other side, and the same type. Its columns are shown at once, because a person has to confirm it.

**Our own data counts as elsewhere.** A role is refused if it can read a foreign table that shows the metadata of a Plotgres, as with a table or a view. It is recognised by:

1. the schema name `plotgres` on the other server, which is reserved here too
2. the schema of this installation, on a foreign server with the host, port and database of `PLOTGRES_DATABASE_URL`, or on one that leads back to the data server itself and a database with this name. That is a server without a host, with a socket or with a local address, and the port of the data server. Both servers then say which one they are, by the identifier of their files. If the data server does not let the role ask, it is only a warning.
3. columns that no other program has, such as `setup_token_hash` in `instance_settings`. One such table gives away the others of the same server and schema.

It is only a warning where it cannot be known: the foreign server leads, or may lead, to the database of the metadata, or to a schema with the same name elsewhere, or the table is called `share_links` and has a `token_hash` and a `dashboard_id`, as in other programs with dashboards. A table in the same database is allowed for local tables too. A schema with the same name can be anything, for example `reports`. Refusing every table `users` with a `password_hash` would lock out ordinary programs.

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
- Statistics of foreign tables stay unknown until somebody runs `ANALYZE`, so the schema browser shows no number of rows. The check says so, with the statement.
- There is one more role in the database of the connection for each setup.
- A silent server holds queries of the connection until the time limit, and also the schedules of other connections, because each instance works on four at a time. The guide says how to keep that small. A limit for the schedules of one connection would solve it better.
- A query can use as many connections on the other server as run at once, for each instance of Plotgres. With many instances, the limit of the user there has to be raised.
