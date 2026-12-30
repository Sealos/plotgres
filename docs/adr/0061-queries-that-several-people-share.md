# 61. Queries that several people share

Status: accepted. It replaces one consequence of [ADR 31](0031-many-questions-and-small-servers.md).

## Context

Identical queries of one person run once: see [ADR 5](0005-query-execution.md). ADR 31 decided that those of several people do not, because each one can see other rows. So ten people who open the same dashboard in the morning run each of its queries ten times.

That reason holds only if the connection tells the database who asks, for row-level security. Without that, nothing that PostgreSQL gets depends on the person, and the same version of a question with the same values has the same rows for everybody who may see it. Since ADR 31, two things have made the difference easier to see. [ADR 44](0044-firm-row-level-security.md) separates connections that name the person from all others, and `flightKey` has everything else that can change the rows. The [benchmarks](../benchmarks.md) also showed that something else than its processor holds Plotgres back when many people work at once. How much sharing helps there was not measured yet.

## Decision

**On a connection that does not tell the database who asks, someone gets the answer of a query that another person runs already**, if both ask for the same. The same means: the connection with all of its settings and limits, the dashboard, the question and its version, the SQL and its values, and whether the person may see the SQL, because errors quote it.

- **Access is checked for each person**, before they join and once a second until they have the last row, as if they had run it. Whoever loses it, signs out or is deactivated gets a refusal and no rows. As with a query of their own, that can take about a second.
- **The history names everybody.** Whoever joins gets an entry of their own before they get a row, with the same SQL, how long they waited and how it ended for them.
- **Nobody joins a query that waits**, and nobody stays with one that waits again, for example because the schema had to be read once more. It waits for the limits of whoever asked first, and someone else may have places free.
- **What ends a query only for one person ends it for nobody else.** If the first one stops it, or their limits do, the others ask again, as if they had come just now. Each of them has a query of their own then, because nobody joins one that waits. So nine people make up to nine queries, but no more at once than the connection has places, and each one waits for a turn as always. To let one of them run it for all, the others would have to wait for the limits of that person. An administrator stops it for everybody, also if they asked first, because whoever looks at the running queries wants the database to be free. So does a request that comes through another instance, which does not say who asked. An error of PostgreSQL, a refusal and the time limit are the same for everybody, and the server writes them for each person by what that one may know. An error that is written already, such as one while the schema is read again, is never passed on: it can name the address and the role of the database to somebody who may not know them. The others ask again then.
- **Each has an execution of their own to cancel.** Whoever joins gets another identifier than the one of the query. Cancelling it ends only their request. While they wait, only the instance that has the request knows this identifier, because the history gets it at the end. A request to cancel that comes through another instance is answered with 404 then, and closing the connection always works.
- **These share nothing with other people:** a connection that tells the database who asks, access tokens, visitors of public links and embeds, schedules, exports, SQL that is not saved, and an administrator who sees Plotgres [as someone else](0052-see-as-somebody-else.md).

## Alternatives

- **Keep it as it was**: simple, and a [schedule](0014-stored-results.md) helps. But someone has to set one up, and its rows are older.
- **Share also what waits**: saves more when many people come at the same moment. Then someone could wait minutes for the other queries of a colleague.
- **Keep answers for some seconds**: helps also those who come a moment later, but shows old numbers to people who just changed something, and needs rules for when it ends.

## Consequences

- An answer can be from a moment ago: the query began before the second person asked. That was so before, for two tabs of one person.
- If someone joins, the rows come at the end, or once there are more than 512 KB, so that no reader waits for another. For the first person that can be later than without the others.
- **A result of more than 512 KB is not shared.** Whoever joined learns that only when the query has returned that much, and then runs it again. For a slow query with a large result, they can wait twice as long as without sharing. One person with two tabs had this before.
- The first person's request runs the query for the others and counts against that person's limits until it ends, even if they have left or lost the access.
- There can be more entries in the history than queries that the database ran. Nothing marks them yet.
- Someone can notice from a quick answer that a colleague asks for the same right now.
- Whatever makes rows depend on the person has to go into `keysOf` in `internal/runs/shared.go`.
