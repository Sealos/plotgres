# 67. Watching what database users may do

Status: accepted

## Context

Plotgres needs a database user that can only read. The test of a connection warns once if that is not so, and the tab **Database user** has the details. Nobody saw either of them later, and nothing noticed a right that was given afterwards.

## Decision

**Plotgres looks by itself**: a minute after its start, soon after a connection was saved, and then about once a day. It uses the code of the tab, so both say the same. The result is a time and up to four kinds of rights, and pages about the connection read only that.

**Every instance can do it, and one does.** `rights_due_at` says when to look next. An instance moves it into the future before it begins, and skips rows that somebody else has locked. When the result is stored, the time must still be the one from the beginning. Otherwise somebody saved the connection or looked in the meantime, and the result could be about another user, so it is thrown away. Schedules of `internal/jobs` belong to a person, with whose access they run and to whom failures are shown. This has neither.

**Where nothing runs by itself** ([ADR 65](0065-due-work-by-a-route.md)), a call of the route looks at what is due, with the same code. With `off`, each start does. If a call ends in the middle of a look, the connection is due again with the next call. A database that needs longer than a very short call is only looked at when somebody opens the tab. Nothing looks right after saving there, but the test of the connection and the tab do.

**It takes little from the database**: one session at a time in each instance, as background work that waits for people, 30 seconds at most, and only the system catalogs. The next look is after 18 to 23 hours. The time varies so that connections that were made together drift apart, and is below a day so that one call a day of the route is enough.

**A database that does not answer changes nothing.** The last result stays with its time, the log has a line only at the level `debug`, and the next attempt is after six hours. Whoever uses the connection hears of the failure anyway.

**Opening the tab stores what it finds.** The route is therefore a `POST`: a `GET` must not change anything.

### What counts

A warning that is always there is worth nothing. So these are the kinds, and only the worst one is named:

| Kind | What it has |
|---|---|
| `controls_server` | Superusers, members of `pg_execute_server_program` or `pg_write_server_files`, functions that write files, and `CREATEROLE` before PostgreSQL 16. These are the roles that Plotgres [refuses unless somebody allows them](../security.md#roles-that-control-the-server). It includes the others, which are then not listed |
| `changes_data` | `INSERT`, `UPDATE`, `DELETE` or `TRUNCATE` on a table, `pg_write_all_data`, and everything that the user owns, because an owner can delete it |
| `creates_objects` | `CREATE` on a schema or the database, `TEMPORARY`, `CREATEDB`, `CREATEROLE` from version 16 on, and `TRIGGER` and `REFERENCES` on a table |
| `other` | The rest, such as `REPLICATION`, reading files of the server, stopping the queries of others, locking tables, and the numbers of sequences |

- **What every role has through `PUBLIC` counts only for the first two kinds.** PostgreSQL itself lets everybody create temporary tables and, before version 15, tables in the schema `public`. It never lets everybody change data or write files, so somebody did that.
- **What only reads does not count**: `pg_read_all_data`, `pg_monitor`, `BYPASSRLS` and `CONNECT` on another database. The test of a connection warns about some of them, because they can show more than somebody wanted. That is another question.
- **A function that runs with the rights of its owner does not count** if somebody gave it to this user. Only a person can know whether it does more than read. The tab lists it.
- **A table in a schema that the user cannot use does not count**, because it cannot reach it. Some extensions give everybody rights on such tables.
- The tab lists 2,000 rights at most. If there are more, a second query asks for the kinds of all of them, so the warning misses none.

### Hiding it

An administrator can hide the warning. Each kind that was found is then marked as known. A kind that is found later is not, so the warning comes back. More tables of a known kind do not bring it back: new tables are made every day. A kind that went away and returns has a warning again, and so has a connection with another host, database or user. Hiding is in the activity log.

**Allow a user that can control the database server** does not hide the warning. That setting is about using the connection at all, and was turned on by an update for those that existed before it.

## Alternatives

- **A row for each right** would tell what is new exactly. It would copy the names of tables into the metadata, and needs a rule for each new table.
- **A message to administrators** could come. A mark in the list costs nobody anything if the user is meant to be like that.
- **To look with each query** is too much for the database, and too late for a warning.

## Consequences

- A right that somebody gives is noticed within about a day.
- Some extensions give everybody a right to delete rows of a table of their own. That is a warning, and can be hidden.
