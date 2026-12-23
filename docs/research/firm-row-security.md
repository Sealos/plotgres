# Row-level security that holds for people who write SQL

Status: work in progress for issue 114, stopped on 24 December 2026. Nothing is built, and ADR 44 is not written.

## What was tried

Only the preparation. On PostgreSQL 14 and 18, a schema with the candidates below was created without errors, including the function that checks a signature. It needs no extension. PgBouncer 1.26.1 started in transaction mode, but nothing was sent through it.

**No attempt to get around any of the ways was run.** Everything below comes from reading the code of Plotgres and from knowledge of PostgreSQL. It has to be confirmed.

## Expectations to test

| Way | Expected | Why |
|---|---|---|
| Sign in to PostgreSQL as a role for each person | holds | The session has no other role. Needs a password and sessions for each person, also in the pooler |
| One role signs in, then `SET ROLE` | does not hold | `RESET ROLE` and `SET ROLE` are allowed to the statement too |
| A `SECURITY DEFINER` function for each person that runs the text | perhaps | PostgreSQL refuses `SET ROLE` inside. A cursor that is read outside would run functions as the role that signed in |
| A signed value, bound to the transaction | holds against acting as someone else | The secret is in a table that the role cannot read |
| Refuse SQL that changes the setting | does not hold | `DO` with composed text, `set_config` inside `query_to_xml`, `UPDATE pg_settings` |

## The candidate: a signed value

- Plotgres and the database share a random key. The database has it in `plotgres_identity.keys`, as the two padded halves of HMAC-SHA-256, so `sha256()` is enough.
- Plotgres begins the transaction, reads `pg_backend_pid()` and `transaction_timestamp()`, signs both with the email, and sets `plotgres.signed_user`. This costs one more round trip. The process number of the protocol cannot be used, because a pooler invents it.
- Policies compare with `(SELECT plotgres_identity.email())`, which gives NULL if the signature is wrong.

What the function needs:

- `SECURITY DEFINER`, a fixed `search_path`, and a body with `RETURN`, which is parsed when it is created.
- `PARALLEL RESTRICTED`: a parallel worker has another process number.
- The secret never in a variable or parameter. `debug_print_plan` with `client_min_messages = log` could show it to the person who asks. To test, with a PL/pgSQL function that does it wrong.
- A comparison of hashes of the signatures, so that its duration says nothing.

What the check of a connection needs:

- A right signature gives the email, a wrong one NULL.
- The role, and each that it can switch to, cannot read the keys and owns neither the schema, the table nor the function.
- A warning for policies and functions that still read `plotgres.user`.
- A stricter rule for owners of tables on PostgreSQL 14 and 15, where a statement can leave the read-only mode.

## What it would not close

- **SQL that somebody else wrote.** It runs as the person who opens it, and could pass their rows on, for example through `application_name` in `pg_stat_activity`, advisory locks or `dblink`. A role for each person probably does not close this either. To test.
- A copy of the database has the key too.
- Foreign tables do not know who asks.

## Runs without a person

As an addition to the present option, all its rules stay: no schedules, alerts, reports, stored results or public links on such a connection, and no service tokens. Personal tokens and AI applications act as their person.

## Next

1. Run the attempts on 14 and 18, directly and through PgBouncer, also with a value that is used again in another session.
2. Write ADR 44 with the results.
3. If it holds, build it as an addition to `expose_user_identity`: an encrypted key for each connection, an address that makes a key and the SQL to show, the check, the form, documents and tests.
