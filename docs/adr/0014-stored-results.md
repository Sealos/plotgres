# 14. Scheduled questions with stored results

Status: accepted. This changes the earlier rule that Plotgres never stores results.

## Context

A heavy query on a dashboard runs for each person who opens it. A schedule can run it once, and show everyone the result at once. For that, Plotgres has to keep data that until now only passed through. It must not show anyone more than running the question would, and must not become a second, forgotten copy of the database.

## Decision

**What is stored**

- Storing is a choice for each question: it happens if the question has a schedule, and removing the schedule deletes the result. Whoever may edit the question may schedule it.
- Each question has one result, for the default values of its parameters. Other values run as before.
- If a default value is a period such as "last 7 days", the day for which it was asked is stored too. The result is shown only as long as the period means the same days. See [ADR 26](0026-filters-and-parameters.md).
- Each complete run of a scheduled question with its default values replaces the result, whether the schedule or a person started it. So "Run now" is for everyone, and the first person who opens a new schedule fills it. This is safe because the result does not depend on who runs it: see below. The result whose query started last stays.
- Runs of SQL in the editor, exports and [checks of alerts](0016-alerts.md) store nothing.

**Where and how**

- Results are in PostgreSQL, in the schema of Plotgres, so they need no other storage and every instance has them. A result is a row in `question_results` and up to 256 KB of data in each row of `question_result_chunks`. The data is opaque: the columns, their types and the values in a format that only `internal/results` knows.
- Each chunk is compressed, then encrypted with AES-256-GCM. The key is derived with HKDF from `PLOTGRES_ENCRYPTION_KEY` and from what the result is about: its own identifier, the question, the connection and the versions of both. A result that someone copies to another question in the database cannot be read. Each chunk is bound to its place and to whether it is the last one, so a result cannot be cut or put together in another way.
- A chunk is written as soon as it is full, in a statement of its own, and read again one at a time. Neither storing nor showing a result keeps more than about a chunk and a row of it in memory. The result becomes visible in one short transaction at the end.

**When it is deleted**

- `questions.query_version` increases when the SQL, the definition, the parameters or the connection of a question change, but not for its name, its chart or a label. `connections.source_version` increases when the host, port, database, user, encryption, time zone or the setting for the identity change. The transaction of the change also deletes the results.
- A result is stored and shown only with the versions it was made for. So a query that was running during the change cannot leave an old result behind, and a deletion that was missed would show nothing.
- Deleting the question or the connection deletes it too.
- Results are deleted after 35 days, which is more than a month so that monthly results stay until the next run, and the oldest ones when all together have more than 1 GB. One result can have 10 MB. These sizes are those of the stored data, which is compressed. All limits are [settings](../configuration.md#stored-results).

**Who sees it**

- A stored result is delivered by the same routes as a run, after the same check of the access to the connection. It is made each time, and every second while the rows are sent, so someone who loses the access or whose session ends does not see more of it.
- Connections that tell the database who runs a query cannot have schedules, because row-level security gives each person other rows. Turning this on deletes the results.
- Administrators can turn off storing for a connection, which also deletes them.
- A share link will need the same: the result goes through the check of the card, and links never show connections with an identity.
- Exporting a stored result is an audit event, as any export. Showing one is not in the history of queries, because no query ran.

**The schedule**

- The query runs with the current access of the owner, as [ADR 11](0011-scheduled-jobs.md) says. It needs no session of theirs. Their role and access are read before each run and watched every second, so losing them ends the query. It is in the history, marked as scheduled, and not in the list of one's own recent queries.
- Whoever saves a schedule becomes its owner. So nobody decides when something runs with the access of someone else.
- An interval has at least 5 minutes. One person can have 50 scheduled questions.
- A run that fails because of the query is not tried again before its next time, and neither is one that takes too long. The database would have to do the same work again. Lost connections, conflicts and a busy connection are tried again.
- The earlier result stays after a failure, and is marked as old once the next one should be there. The owner, administrators and those who may edit the question also see the reason. It has neither a text of PostgreSQL nor its error code, which administrators find in the history of queries.
- A run waits behind people for its place, and at most 10 seconds, also if queries of its owner have all places. It gives its place back before it reads the schema again.
- Only a query that ended well replaces the result. One that was cancelled, whose reader left or whose access ended does not, even if some rows were stored already.
- An administrator can pause a schedule. Saving it again does not start it. An editor can remove it and make a new one, so pausing is for a schedule and not against a person. To forbid schedules, an administrator turns off storing for the connection.

## What this means for backups and keys

- A backup of the database contains the stored results, encrypted. Someone with the backup alone cannot read them. Someone who also has the key can, as with the passwords of connections, and then sees data as it was at the time of the backup.
- To leave them out, add `--exclude-table-data='plotgres.question_result*'` to `pg_dump`, with the [name of the schema](0019-name-of-the-schema.md) if it is another one. With a wrong name they stay in the backup without a warning. They come back with the next runs.
- With a replaced key, results stay readable as long as the old one is in `PLOTGRES_PREVIOUS_ENCRYPTION_KEYS`. Without it they count as missing: the question runs, and its result is stored with the new key. Nothing has to be entered again.
- What is deleted is gone from the tables, but older backups and the write-ahead log of PostgreSQL still have it, encrypted.

## Alternatives

- **Files or object storage**: cheaper for large results, but another thing to install, back up and clean up, and not shared by instances without more setup.
- **A materialized view in the database of the data**: needs the right to write there.
- **A cache in memory**: gone after a restart, different in each instance, and against the goal of a small server.
- **Results for each person**: would allow row-level security, but multiplies the queries that this is meant to save.
- **A trigger that deletes results**: could not be forgotten, but hides the rule in the database. The versions protect against the same mistake.
- **Storing the answers of every question**: nobody asked for it to be kept.

## Consequences

- People can look at data that is older than they think. So each result says from when it is, and a dashboard says for each card whether it is stored or live.
- An automatic refresh of a dashboard loads stored results again, but does not run their queries.
- If someone replaces a result while another person still reads it, that person gets an error and has to load it again.
- If a result is too large to be stored, each person who opens the question runs it, as without a schedule. The run of the schedule says so.
- Results that still arrive do not count within the total. That is at most the limit of one result for each query that runs.
- During an update, an instance of a version before this one does not know the versions of questions. A question that is changed there keeps its old result until the next run.
