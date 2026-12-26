# 5. Query execution

Status: accepted

## Context

Users run arbitrary SQL. Results may be huge, queries may run forever, and SQL text cannot be reliably classified as safe.

## Decision

- Use the extended query protocol, which accepts one statement per request. Parameters are always bound. Their declared type validates the input, but PostgreSQL infers the type it binds: declaring `text` makes a comparison with a `uuid` column fail, and `numeric` prevents the use of an `int8` index.
- Use unnamed statements through pgx's low-level `pgconn` interface. The default pgx mode caches named statements, which `DISCARD ALL` removes on the server, so the next run would fail.
- Run inside `BEGIN READ ONLY` with `statement_timeout`, `lock_timeout` and `idle_in_transaction_session_timeout`, then roll back and `DISCARD ALL` before reuse. A connection that cannot be reset is closed.
- Stream rows to the browser as they arrive, up to the row and byte limits. The result says when it was truncated.
- Cancel with PostgreSQL's own cancel protocol, on request and when the client disconnects. A merged query is cancelled only when its last reader leaves. Its rows are kept until it ends, up to a small limit, so that no reader waits for another. The query context must be cancelled before the rows are closed, because closing them first reads the rest of the result.
- Bound concurrent queries per connection, per user, and per user and dashboard, so opening a large dashboard does not flood the database. The limit of a dashboard counts for each person. It was one for everybody at first, and then ten people with the same dashboard shared six places, whatever the connection allowed. Extra requests wait briefly for the queries of others, and longer for their own, then fail with a clear message. A client that asks for it is told at once what its query waits for, and hears from it every 15 seconds until the end.
- Set `application_name` to identify Plotgres and the execution, so a database administrator can trace a query in `pg_stat_activity` back to its history entry.
- Set `DateStyle`, `IntervalStyle`, `bytea_output`, `extra_float_digits` and `client_encoding` for each transaction, because servers and roles can change them and they alter text results. The time zone is a connection setting shown to the user.
- Turn `standard_conforming_strings` on for each transaction too, whatever the server or the role says. Plotgres has to know where strings and comments are, to find the [parameters and lists](0049-pasted-lists.md) outside of them. With this setting off, PostgreSQL reads `'\'` in another way. A parameter in the wrong place is only an error, because `$1` has nothing that somebody chose. A list has names. So SQL that relies on a backslash in a plain string has to write `E'…'`.
- Request results in PostgreSQL's text format and send them with their PostgreSQL type. One code path then covers every type without losing precision, and the measured prototype used about half the CPU of decoding and encoding again.

Plotgres does not parse SQL to decide whether it is allowed. `COPY` is the one exception, because `COPY ... TO PROGRAM` has run its program before the server says what it is. It is recognized exactly and without parsing: PostgreSQL has this word only as the first of a statement, after spaces, comments and semicolons. This keeps an accident away, not an attack: a `DO` block can contain `COPY` too.

## Alternatives

- **Block statements by parsing**: easy to bypass and gives false confidence.
- **Server-side cursors**: useful for paging back and forth, but hold a transaction and a connection while the user thinks.
- **Store results for later pages**: needs storage, expiry and its own access control.

## Consequences

- Read-only transactions do not stop every side effect: functions that reach outside the transaction can still act. The database role is the real boundary, so Plotgres recommends a read-only role.
- On PostgreSQL 14 and 15 a query, or a function that it runs, can leave read-only mode with `set_config('transaction_read_only', NULL, true)`. Version 16 and later refuse this. The rollback still undoes every change to tables, but a sequence keeps its new value if the role may change it. This holds for every query that Plotgres runs, including those that describe the database, because views and row-level security policies can call functions that other people wrote. Plotgres cannot prevent it: only the privileges of the role can.
- A role that is not a superuser can still run shell commands on the database server inside a read-only transaction, if it belongs to `pg_execute_server_program`. This was confirmed on PostgreSQL 18. Plotgres therefore refuses a role if it, or any role it can switch to, is a superuser, belongs to `pg_execute_server_program` or `pg_write_server_files`, or may run `lo_export`. An administrator can allow it for one connection. On PostgreSQL 14 and 15 this includes `CREATEROLE`: one `DO` block can leave read-only mode, join `pg_execute_server_program` and run a program, which was confirmed on version 15. Testing a connection warns about all of these, and when the role can write or belongs to `pg_read_server_files` or `pg_read_all_stats`.
- In the database of the metadata, a `SECURITY DEFINER` function can show what the role cannot read. Whether it does is not knowable, and refusing the role would also refuse harmless functions of extensions, so the test only warns.
- Everyone who writes SQL on a connection shares its database role. They can see each other's running queries in `pg_stat_activity` and cancel them with `pg_cancel_backend`. Teams that need isolation use separate connections with separate roles; an administrator can also revoke `EXECUTE` on that function.
- One person can have about half of the places of a connection, at least one, so nobody can keep all others from working. With one place that is not possible. Whoever has their share waits for their own queries, and nobody else is in the way. So such a request waits for minutes and not for seconds, and a dashboard with slow cards fills up one after the other. This is so as soon as one of the limits is reached by the person's own queries alone. The number of requests that wait for one person is limited, including those that wait for the answer of an identical query.
- Whoever waits for a place gets one in turn: nobody gets a second one before everybody who waits has had one. See [ADR 31](0031-many-questions-and-small-servers.md).
- A query that needs another attempt, with another form of its parameters or with SQL that was built again, keeps its place or at least its turn. It gives the place back before and after the schema is read, because that needs one too. Someone who waits already can get it in between, and then it is next.
- An answer that began before the query had its place has the status 200, so errors such as an ended session are in its last line. An export keeps the HTTP status and is silent while it waits, because a file cannot say what it waits for.
- Reading the schema counts as one of the person who asked first, but does not need a free place in their share. Others who wait for the same schema then wait as long.
- For row-level security, the user's identity, which is their email, is the transaction-local setting `plotgres.user`, bound as a parameter. It holds for saved questions and builder questions, and when the builder looks for the keys inside a JSON column. It does not hold against someone with `sql` access, who can change the setting inside their query. A connection can sign the identity in its place, which does: see [ADR 44](0044-firm-row-level-security.md). Enabling it is refused when the role, or one it can switch to, is a superuser or has `BYPASSRLS`, and warns when the role owns tables that do not force row-level security.
- `REPLICATION` counts like `BYPASSRLS`, because logical decoding ignores row-level security.
- A bound value is sent once for each place that uses it, so a short query could multiply a long value. The number of places and the bytes of all of them together are limited, before anything is copied.
- A row is held in memory as a whole. The result therefore ends before a row that is larger than the byte limit or than 4 MiB, and says so.
- PostgreSQL does not confirm which query a cancel request stopped, and a late one would stop the next query. A session is therefore closed after a cancel request, including when a result reaches its row or byte limit.
- PL/pgSQL can catch a cancel request, and PostgreSQL does not notice that a socket was closed while it calculates or waits. So if a statement goes on after its connection was given up, another session of the same role ends its process with `pg_terminate_backend`. It finds it by its process and the beginning of its transaction, because behind a pooler neither is known from the connection. The execution keeps its slot until the process is gone, or for a minute if it cannot be ended, whatever the reason. Behind an address that leads to several servers, that session can be on another one and does not find the process.
- `ROLLBACK`, `DISCARD ALL` and the check of what is left go to the server in one round trip, each with a `Sync` of its own, because `DISCARD ALL` does not run in a block with others. The place is given back only after that, and not as soon as the query is done. Otherwise there could be more sessions than the connection allows.
- `DISCARD ALL` keeps the state of `random()`, so each session gets a new random seed before it is used again.
- `DISCARD ALL` does not close the connections of `postgres_fdw` either. They belong to the role and have no state that a query can change, so the session is used again. See [ADR 25](0025-combined-databases.md).
- `DISCARD ALL` does not close `dblink` connections or clear the global variables of languages such as PL/Perl. In a database with a known extension of this kind, or with any language besides SQL and PL/pgSQL, a session is closed after each query.
- `PREPARE TRANSACTION`, which works only if the server enables `max_prepared_transactions`, leaves a prepared transaction behind.
- Paging through a large table means another query. Export covers full results.
