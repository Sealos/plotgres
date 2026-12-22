# 5. Query execution

Status: accepted

## Context

Users run arbitrary SQL. Results may be huge, queries may run forever, and SQL text cannot be reliably classified as safe.

## Decision

- Use the extended query protocol, which accepts one statement per request. Parameters are always bound.
- Run inside `BEGIN READ ONLY` with `statement_timeout`, `lock_timeout` and `idle_in_transaction_session_timeout`, then roll back and `DISCARD ALL` before reuse. A connection that cannot be reset is closed.
- Stream rows to the browser as they arrive, up to the row and byte limits. The result says when it was truncated.
- Cancel with PostgreSQL's own cancel protocol, on request and when the client disconnects. The query context must be cancelled before the rows are closed, because closing them first reads the rest of the result.
- Bound concurrent queries per connection, per user and per dashboard, so opening a large dashboard does not flood the database. Extra requests wait briefly, then fail with a clear message.
- Set `application_name` to identify Plotgres and the execution, so a database administrator can trace a query in `pg_stat_activity` back to its history entry.
- Request results in PostgreSQL's text format and send them with their PostgreSQL type. One code path then covers every type without losing precision, and the measured prototype used about half the CPU of decoding and encoding again.

Plotgres does not parse SQL to decide whether it is allowed.

## Alternatives

- **Block statements by parsing**: easy to bypass and gives false confidence.
- **Server-side cursors**: useful for paging back and forth, but hold a transaction and a connection while the user thinks.
- **Store results for later pages**: needs storage, expiry and its own access control.

## Consequences

- Read-only transactions do not stop every side effect: functions that reach outside the transaction can still act. The database role is the real boundary, so Plotgres recommends a read-only role and warns when a role can write.
- Paging through a large table means another query. Export covers full results.
