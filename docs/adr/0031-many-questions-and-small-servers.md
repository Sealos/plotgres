# 31. Many questions and small servers

Status: accepted

## Context

With 10,000 questions, every page loaded all of them, 6.5 MB, and drew all of them. A card asked the database of Plotgres 25 times and waited each time, so that a dashboard was slow when that database was on another machine. A server with one processor had four connections to it. `make measure` has the numbers, for any two versions.

## Decisions

**The browser has the first 200 questions and the first 200 dashboards.** A library that is not larger is complete with them. It is searched and filtered in the browser, at once, as before. Of a larger one, the server searches, filters and sorts, and the browser asks for pages of 100: for lists, for "Go to", for the names of open tabs and for whatever else chooses a question. `GET /api/library/items` is the only address with pages, for both kinds together, because the library shows them in one order. A page begins after the name of the last item, and not after a number of items, so nothing is left out when an item is added, changed or deleted meanwhile. Only in the order of the folders, a folder that is renamed or moved at that moment can take others off the list until it is loaded again.

- One way for all sizes would be less code. But nearly every installation is small, and would then wait for the server after each letter.
- "Go to" shows 60 items at most, so for it the server puts first what is called as somebody typed, or begins like it.
- The numbers beside the filters come from the server too, in one request for all of them.

**Lists are asked for with every page, and sent when they changed.** The answer has an `ETag` of its content, and the browser says which one it has. The server still reads the list, which takes a few milliseconds. A version number that every change has to raise would save that, but one forgotten change would leave people with an old list. What is not on the first page counts through a number that the server makes of all that a list shows of it: also a folder, a tag or an access that changed.

**A card needs one round trip for each thing that depends on another one.** Statements that do not depend on each other go to PostgreSQL together. A transaction begins with its first group of statements, and ends with its last.

No check was left out. These were joined:

| Together | Why that is the same |
|---|---|
| The lock of the person, and whether their session, link or token works | PostgreSQL runs them one after the other. The second one begins when the first has its lock, and then sees what was committed until then |
| The level on the connection, whether the question is private or archived, and the address and password of the connection | The connection is read first, as before, and not looked at until the check has passed |
| Whether the dashboard may be seen, its version, the card and its filters | They are judged in the old order, so somebody who may not see the dashboard gets 404 and hears nothing of a version |
| The question, its definition, the ones that it reads, and the level of the person on their connections | All of it is one snapshot. A question that may not be seen is dropped in the server, and one that is read by it counts as missing then |

The first two groups go together in one round trip. Who asks is known before, and only their role can have changed since. So the statements about the access need no answer from the lock, and the level is worked out from the role that the lock has read, once all answers are there.

Within such a group, what somebody asks for is read before what decides whether they may have it. Each statement sees what was committed until it begins, so a connection that gets another database and loses its people in one change is never met with the new database and the old access. Only the lock of the person comes before both.

What was read before a check says no stays in the memory of the server, and no answer, error or log has it.

**20 connections to the own database**, whatever the machine has. They mostly wait for the network, so the number of processors says nothing about them. Nothing needs two at a time: the demo has only one.

Each one has its own plans and caches, which take about 8 MB of the server of PostgreSQL once it was used for dashboards. So those that nobody needed for 5 minutes are closed, and not after the 30 minutes of pgx. After a rush with ten people, one who went on alone kept 9 of 20, and the database 125 of 219 MB. It is not fewer, because the pool changes their order each minute. While many people work all the time, all of them can stay. Whoever comes after a pause waits for new connections and their plans, which a distant database makes longer: `pool_max_conn_idle_time` in `PLOTGRES_DATABASE_URL` changes the time. A small server can have a [lower limit](../configuration.md#connections-to-the-database-of-plotgres). These are medians of three or four turns on a busy computer, for ten people without pauses:

| Connections | Memory of the database | A card, database on the same machine | A card, with round trips of 6 ms |
|---|---:|---:|---:|
| 20 | 214 MB | 62 ms | 138 ms |
| 8 | 110 MB | 58 ms | 281 ms |
| 4 | 74 MB | 106 ms | 560 ms |

**PostgreSQL plans these statements once for a connection.** It keeps a plan for all values only if that looks hardly worse than plans for the present ones, and it takes an array that it does not know to have 10 elements. With an array of one question, the longest statements were planned again for each card, which took more time than everything else that the database did. That was so in a small library. In one with 10,000 questions, it was only the check of the access. `store.Array` hides the length. `plan_cache_mode = force_generic_plan` for all connections would be one line, but it would also hold for searches and lists, whose best plan depends on the values.

**Everybody who waits has a turn.** Of the people who wait for a connection, each one gets a place before anyone gets a second one. Somebody new waits behind at most one query of each of the others. Before, it was the order of arrival, and a dashboard with 20 cards was in front of everybody who came later. The number that one person has at the same time does not change, and jobs and visitors still come last. A share by time would be fairer to those with quick queries, but nobody could foresee when it is their turn.

**Answers are compressed, except those to changes.** The size of a compressed answer tells how much of it repeats. Somebody who can see the size on its way, and can put a text of their own into the same answer many times, can guess a secret in it. Plotgres shows a secret only once, in the answer to the request that made it: an access token, a public link, a link for a password. So the answers to `GET` are compressed, and those of the routes that run a query. No other answer is. A new route is not compressed until it says that it only reads.

- The rows of a query can be secrets too, and somebody may be able to write into the database that is asked, for example their own name in a shop. They would also have to see the network, and to make somebody ask again and again, as a dashboard that refreshes does. An answer therefore has up to 255 random bytes more, so that a single comparison tells nothing. This makes it slower, not impossible. Whoever has to exclude it should not let strangers write into a table that is shown beside secrets.
- The same is true for the rows that visitors of a public link or of another site get. Nobody can ask for them without the link or the token.
- It is gzip at its fastest level: it is in the standard library, and makes lists 13 times smaller. Brotli would save a little more and needs a dependency.
- A compressor needs 0.8 MB. An answer gets one when it has 1,400 bytes. What comes before goes into the stream as it is, so queries that wait and cards with a few rows need none.
- Files are compressed too. For 15 MB of CSV that takes 45 ms of a processor, and 3.6 MB are sent. That is quicker for everybody whose connection has less than about 2 Gbit/s, and slower on the same machine: a download of 500,000 rows took 0.63 s in place of 0.41 s in the benchmark. Plotgres cannot know who that is, because a proxy on the same machine looks the same. Compressing only the length of words (`HuffmanOnly`) takes 18 ms and sends 7.9 MB. A client that does not want it leaves out `Accept-Encoding`.

**Dashboards that refresh by themselves have a fifth of the history**, as visitors have, and their SQL is not stored either. The browser says that nobody asked. Whoever lies about it hides nothing: the entry is there, with their name and the question, and only leaves earlier.

## Consequences

- In a large library, the search answers a moment later than in a small one, and the browser cannot find words in what is not loaded. The search of the browser itself (Ctrl+F) finds only what is drawn.
- Lists with more than 200 lines, or of which not all is loaded, draw only what can be seen. A screen reader hears the number of all lines that are loaded.
- The names in a list are sorted by the rules of the database of Plotgres.
- A dashboard still runs each card with a request of its own.
- Ten people who open the same dashboard run its queries ten times, because each one can see other rows. A [schedule](0014-stored-results.md) is for that. [ADR 61](0061-queries-that-several-people-share.md) replaces this for connections that do not tell the database who asks.

## The history does not wait for the disk

The start and the end of each query are recorded with `synchronous_commit = off`. Each waited for the disk before, the first one while it held a place on the connection. Every instance sees the entries at once, so cancelling works as before. If the PostgreSQL server of the metadata crashes, the entries of about the last second can be missing, and one whose end is missing is ended as interrupted. Exports wait as before, because the audit log has them.
