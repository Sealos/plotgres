# 44. Row-level security that holds for people who write SQL

Status: accepted

## Context

A connection can tell its database who runs a query, with the setting `plotgres.user`. Policies then show each person their own rows. That holds for saved questions. Someone who writes SQL can change the setting inside of their statement and act as somebody else. See [ADR 5](0005-query-execution.md).

"Harder" is not enough here. A way counts only if a person who can write any SQL cannot name someone else with it.

## What was tried

Each way ran on PostgreSQL 14 and 18, directly and through PgBouncer 1.26 in transaction mode, as one statement in a read-only transaction, which is how Plotgres runs what people write. The result was the same in all four cases, unless the table says otherwise. "Holds" means that no rows of the other person came back. What a role may read, and what was in the database before the setup, does not depend on a pooler and was tried directly only.

| Way | What was tried | Result |
|---|---|---|
| The setting `plotgres.user`, as today | `set_config` in a statement | gets around it |
| | The same as composed text, without the words in the statement | gets around it |
| | `SET LOCAL` in a `DO` block | gets around it |
| | `UPDATE pg_settings` | refused in a read-only transaction |
| One role signs in, then `SET ROLE` | `set_config('role', ...)`, `RESET ROLE` in a block | gets around it |
| A function for each person, with the rights of that person, that runs the text | Changing the role inside, calling the function of another person | refused |
| | A cursor from the function, read outside | gets around it: what it calls runs as the role that signed in |
| Each person signs in with a role of their own | `SET ROLE`, `SET SESSION AUTHORIZATION` | refused |
| A signed value | Another name with the own signature, no signature, a wrong one, malformed ones | holds |
| | The value of someone else, in another session at the same time | holds |
| | The same value in a later transaction of the same server process | holds |
| | A value left for the session, `COMMIT` as the statement | holds |
| | Reading the key: the table, statistics, files, `SET ROLE` to its owner | refused |
| | Reading the signature of others in `pg_stat_activity` | not there, only `$1` |
| | Own functions, or an own table of keys, first in the search path | holds. On 18, nothing can be created at all |
| | Replacing the function, adding a key, turning the policy off, after leaving the read-only mode | 14: refused for lack of rights. 18: the mode cannot be left |
| | `row_security = off` | an error, no rows |
| | 18 other settings, among them the time zone, the formats of numbers and bytes, and forced parallel plans | always the right name |
| | The plan that `debug_print_plan` prints to the person who asks | no key, as long as it is never in a variable. A function in PL/pgSQL with the key in a variable **does show it** |
| | A role in `pg_read_all_data`, or one that may read files of the server | **reads the key**, so Plotgres refuses such roles |
| | A function `convert_to(text, text)` that somebody made in `public` before the setup | **got into the function** when the setup ran with the usual search path. The setup now has a search path of its own, and it does not |
| | A policy, a view or a helper function that still reads `plotgres.user`, beside the new policy | **gets around it**, so Plotgres refuses the connection |
| Every way, also a role for each person | [SQL that somebody else wrote](#what-it-does-not-close) | shows rows to its author |
| A signed value, as an example for all policies | The estimate of `EXPLAIN` for a value in hidden rows | differs from that of a value that does not exist |

## Decision

**A connection can sign who runs a query.** It is an addition to the present setting, off by default.

- Plotgres and the database share a random key of 256 bits. The database has it in the table `plotgres_identity.keys`, as the two blocks of HMAC-SHA-256 (RFC 2104). So it needs only `sha256()`, and no extension. PL/pgSQL, which every database has unless somebody removed it, raises the error for a wrong signature. That function never sees the key.
- Plotgres begins the transaction, and the server says its process number and the time of the transaction. Plotgres signs both with the email and puts the result into `plotgres.signed_user`. A value is worth nothing in any other transaction. The process number of the protocol would save the round trip, but a pooler makes that one up.
- Policies compare with `(SELECT plotgres_identity.email())`. It is null if there is no signature, for people who use the database in another way. **A signature that is not right is an error**, so the statement fails.
- `plotgres.user` is not set on such a connection. Whoever writes SQL can still set it, so nothing may believe it any more.
- **Plotgres writes the SQL and never runs it.** It has the key and the function. The owner of the database runs it, as another user than that of the connection.
- **A connection that signs is refused unless it holds**: when it is tested, and each time that a session is opened. A session is used for 30 minutes at most. The function has to accept a right signature and to refuse wrong ones. No policy, view or function in the database may read `plotgres.user`, or `plotgres.signed_user` without checking it, whoever uses it: a view can lead to the policies of others, and nothing records what a function calls. The role, and every role that it is a member of in any way, must not:
  - read or change the keys, or own them, the function or the schema
  - read or write files of the server, or run programs there, also if the connection allows such a role otherwise
  - see the statements of others (`pg_read_all_stats`), because the SQL of the setup has the key
  - own a table with row-level security.
- The key is stored encrypted, as passwords are, in a table of its own. No answer has it, except the one that makes it.

**Making, replacing or removing a key asks for no password and no code.** The rule of [ADR 36](0036-safer-sign-in-and-connections.md) is for what lets somebody in later without a sign-in. This key opens nothing in Plotgres, and it is worth nothing until the owner of the database runs the SQL there. Even then it does not open the database: that takes the password of the database user, or an account here with the level SQL. A stolen session of an administrator that replaces or removes the key makes queries fail or show fewer rows, never more, and the audit log has it. The password of a connection has the same rule.

The function depends on details, which the comment at `identitySetupSQL` lists. Do not write it in another way without the tests beside it.

## What it guarantees

Nobody can act as someone else in the SQL that they write, also not somebody who knows the password of the database user, or who has a signature of another person. This holds for tables whose policies use the function. A policy that puts the name of the old setting together while it runs would not be found. The rights of PostgreSQL stay the border: whoever owns the database, the key or the server can do everything.

## What it does not close

- **SQL that somebody else wrote.** A question runs as the person who opens it. Its author can write SQL that passes on what that person sees. In the trials, the author read the rows of the other person in `application_name` of `pg_stat_activity` and in the numbers of advisory locks. With `dblink`, they arrived at another server. A signature cannot tell this from an honest question, because it is the right person who asks. **A role for each person does not close it either**: the trials had the same result. What helps: open only questions of authors whom you trust with your rows, and give the level SQL accordingly.
- **Functions that catch every error.** A function in the database with `EXCEPTION WHEN OTHERS` can swallow the refusal of a signature. If the key goes in just the moment between the check and that function, the query can succeed with a wrong number.
- **Traces of hidden rows.** `EXPLAIN` estimates how many rows have a value, from statistics about all rows. So somebody can find out whether a frequent value exists. This is so with every kind of row-level security in PostgreSQL.
- Views and functions that run with the rights of an owner who is exempt from the policies, and materialized views. That was so before.
- Foreign tables: the other server does not know who asks.
- A copy of the database has the key too. Whoever is a superuser of the copy can sign for the original, until it gets a new key.

## Costs

- One more round trip for each query on such a connection, and nothing on others.
- The function takes about 20 microseconds here. With `(SELECT ...)` around it, PostgreSQL calls it once for each query: a count of 20,000 rows took 1 to 8 ms, as with the plain setting. Without it, it was called for each row, and the same count took 340 to 530 ms.

## Runs without a person at the keyboard

All rules of connections that tell the database who runs a query stay as they are, because the signature only proves the same name:

| | |
|---|---|
| Schedules and stored results | Not possible. There is no one person whose rows they could have |
| Alerts, reports, public links, signed embeds | Not possible, or without the cards of this connection |
| Personal access tokens | Run as their person, whose email is signed |
| Service tokens | Refused, because there is nobody to name |
| AI applications | Run as the person who gave them the token. They can write SQL, so the signature matters most here: SQL that a model was misled to write cannot name another person either |

## Alternatives

- **A role in PostgreSQL for each person, with a sign-in of its own**: holds as well, and `pg_stat_activity` hides the queries of others. But Plotgres would need a password for each person, the pooler too, and sessions that nobody else can use. Whoever adds a person would have to add a role. For a few groups this works today: make a connection for each, with its own role.
- **`SET ROLE`, or a function for each person**: do not hold, see above.
- **Refusing SQL that changes the setting**: a statement can put its text together while it runs, so nothing in it shows what it does.
- **A signature with an end but without the transaction**: saves the round trip. Whoever gets the value of someone else could use it until then.
- **A pair of keys**, so that the database could check but not sign: PostgreSQL has no function for it without an extension, and managed services limit those.
- **Asking for the name once more after the statement**: costs a statement for each query, and does not see a key that was away only in between.
- **One snapshot for the whole transaction**, so that the check and the statement see the same key: was tried, and gave 0 rows when somebody reloaded a table with `TRUNCATE` right after the check. `TRUNCATE` does not follow older snapshots.
- **Storing the name in a table for the time of the query**: needs a transaction that writes.

## Consequences

- A person's email in Plotgres decides which rows they see. Whoever can change it, which only administrators can, decides that too.
- Each connection to a database has a key of its own. The SQL of a new key takes away the one that it replaces, by its identifier, and no other. The key of a connection that is deleted stays in the database until somebody removes it there. The audit log has its identifier.
- One database cannot have a connection that signs and one that uses `plotgres.user`.
- The conditions are checked when a session is opened. What an administrator of the database changes afterwards counts for sessions that are open only when they are opened again, after 30 minutes at most.
- Someone who saves a form that was open while somebody else removed the key gets an error, so a connection does not lose the check unnoticed.
- A new key makes the connection unusable between the SQL and saving, or the other way round. Queries fail then, also in sessions that are open. The round trip that signs asks the function for the name too, so usually nothing runs. If the key goes after that, the statement itself fails as soon as a policy needs the name. This is the reason for the error in the place of null: a policy that also shows public rows would otherwise give a total that looks right. Rows that arrived before the error needed no name, and the run counts as failed. A statement that began when the key was there stays right until its end, because it sees the database as it was then.
- A key from SQL that somebody ran but never saved is valid, and Plotgres did not store it. Testing a signed connection names all keys in the database that no connection of this Plotgres has. It cannot know whether another Plotgres uses one. So the SQL never removes the keys of others, and the owner of the database decides. The names come from the function `plotgres_identity.key_ids()`, and say nothing about the keys.
