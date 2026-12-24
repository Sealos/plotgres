# 28. Which tables are public

Status: accepted

## Context

[A public link](0018-public-links.md) shows the results of questions, and nobody sees from outside which tables these read: a join, a subquery or a view can add one. Whoever looks at a database in Plotgres should see at all times which of its tables a public link uses, and whoever makes a link should see it before.

The worst mistake is a table that looks private and is not. A mark too many is only a nuisance. So "nobody can tell" is an answer of its own, and is shown.

## How the tables of a question are found

**PostgreSQL parses the question, and then says which relations it locked.** In a transaction that only reads, Plotgres sends the SQL as a prepared statement that never runs. PostgreSQL then looks up every relation that it names, puts the definitions of views in their place, and locks each of these relations until the transaction ends. `pg_locks` has them. A savepoint gives the locks back before the next question.

This was tried on PostgreSQL 14 and 18, beside the others:

| | Locks after parsing | `EXPLAIN (VERBOSE, FORMAT JSON)` | The definition of a built question | `pg_depend` of a temporary view | A parser of our own |
|---|---|---|---|---|---|
| Joins that add nothing, `WHERE false`, CTEs that nothing uses | Found | The planner removes them | Found | Found | Found |
| Views | The view and all behind it | Only what is behind it | Only the view | Only the view, then more queries | Only the name |
| Names, quotes, `search_path` | PostgreSQL decides | PostgreSQL decides | Always with the schema | PostgreSQL decides | Has to imitate it |
| Tables that the role may not read | Found | Fails | Found | Found | Found |
| Runs functions of the customer | Only the check of a domain, for some constants | Yes: the planner calls stable and immutable ones | No | As the first | No |
| Asks foreign servers | No | Can, for its estimates | No | No | No |
| Needs values for parameters | No | Yes | No | Yes | No |
| Works in a transaction that only reads | Yes | Yes | Yes | No, also with the right to make temporary tables | Yes |
| New dependency | No | No | No | No | Large, and one version of PostgreSQL behind |

The setting `debug_print_rewritten` would tell even the functions, but it writes the whole tree into the log of the customer's server.

Only the parsing took part in this comparison. What Plotgres then asks the catalogs about each query makes it about 15 ms in all.

**Optional parts of the SQL**, `[[ ... ]]`, are there or not, depending on the values. A part can name a table, and it can also hide one: with `WITH [[ secret AS (SELECT {{x}}), ]] ...`, the name `secret` means the table only without the part. So each combination is parsed, and all that any of them reads counts. Parts that only add a condition, which begin with `AND` or `OR` and end with it, cannot change what the rest means. They are parsed all at once, and one by one only if PostgreSQL refuses that. So a query with ten conditions still costs one round trip. With more than five others that need different parameters, not all combinations are looked at, and that is a doubt. So is a part that PostgreSQL refuses each time.

**A stored result** of a question with a schedule has the rows of what a view was when the query ran, and a public link shows it until the next run. If that fails, it can be long. So the tables, with all partitions, are also found right before and after each run whose result is stored, whether there is a link or not, because one can be made later, and are kept with it, in `question_result_tables`. They count together with what the question reads now. They are kept with their identifiers in the database, which find a table that got another name, and with their names, which find one that was made again. A result from before Plotgres did this is a doubt until the next run. So is one if the database did not answer before the run, although it did after it: the view can have been another one while the query ran, and nothing in the database says when it changed. A partition is kept by itself, because somebody can detach it and it still has rows in the result. With more than 2,000 tables and partitions, the doubt is there after each run, and says that they are too many.

**The lists of filters** count if the link shows them, with the column or the question that gives them: only those whose filter acts on a card that the link shows, as visitors get them.

A question of the builder says itself which tables it starts from and joins, and calls nothing but functions of PostgreSQL. A query with only these tables is parsed in its place, which adds what is behind views. If a table is gone, the names of the definition still count.

Then a query on the system catalogs adds what no lock tells:

- **Materialized views**: what they were made of, through other views too, from their dependencies.
- **Partitions and inheritance**: rows of a part are also rows of the table above, and the other way round. So both have the mark. The other parts do not. The partitions of a table that the role can read are not in the tree, and can be thousands, so they are not looked up. The question only notes that it reads all of them. If another connection to the database has a partition in its tree, because its role cannot read the table above, Plotgres finds the way up from there.
- **Foreign tables** count like others. The details of the table name their server, as before.
- **Row-level security**: tables that a policy asks have the mark too, if the policy applies to the role. They decide which rows are seen. If a policy calls a function that somebody made, that is a doubt like one in the question.
- **Continuous aggregates of TimescaleDB**: the tables of the view that TimescaleDB keeps beside its copy. The chunks of a hypertable are like partitions. If a role can see the tables in which TimescaleDB keeps compressed rows, all of them have the mark as soon as some hypertable has it. This follows from how TimescaleDB names them, and was tested with an imitation.

**What it cannot tell.** The body of a function is a text for PostgreSQL. So these questions have a doubt, and are named with the reason:

- It calls a function, an operator or a cast that somebody made, itself, in a view behind it or in a policy. Exceptions are functions of well-known extensions such as PostGIS and pg_trgm, unless they are in PL/pgSQL, and functions in C that say that they are immutable. Only someone with the rights of a superuser, or an extension that they allow, brings these.
- It calls a function of PostgreSQL that takes SQL or the name of a table as a text, such as `query_to_xml` and `ts_stat`. `dblink` and `crosstab` are among the extensions that are not trusted.
- It reads the statistics of PostgreSQL, which have values of all tables.
- PostgreSQL does not accept it now, or did not answer.

A function can also be called without its name and parentheses. These ways were tried on PostgreSQL 14 and 18:

| How | What Plotgres does |
|---|---|
| Like a column of a row, `orders.peek`: the argument is the row, a domain over it, any type, a list of rows (`VARIADIC`), or something that a row becomes by a cast that happens by itself. Other arguments can have defaults | The name anywhere in the text is a doubt |
| Like a field of any other value: `('a'::text).peek`, `tags[1].peek`, `$1.peek`, or `t.peek` where `t` is a function in `FROM` | The name behind a point is a doubt. A column with the same name is one too |
| An operator, also behind words such as `LIKE`, `BETWEEN` and `IN` | A doubt if the operator is in the text. The usual ones always count |
| The negation or the mirror image of an operator, which the planner puts in its place | As the operator |
| A cast, with or without a word | A doubt for every question on the connection |
| Sorting, grouping and comparing with an operator class that somebody made, reading and writing a type, the functions of a range | The same |
| The check of a domain, when a value becomes one: also in an array, a range, or as a field of a row that is made from JSON or a text | A doubt if such a type is in the text. The name of a table counts only if the query can make rows of it |
| All of these in a view, a materialized view or a policy | Found from what these depend on |
| Columns that are computed when they are read, since PostgreSQL 18 | The same, although PostgreSQL still refuses functions that somebody made there |
| Defaults, triggers, stored generated columns | Nothing: they run when a row is written |

PostgreSQL does not tell the functions of a statement that was only parsed. So Plotgres looks for the names of those that are not trusted in the text of the question, also in strings and comments. That finds some too many. To read the text more exactly could miss one.

**What nobody can tell**, and the documentation says: a table that was filled from another one, for example with `CREATE TABLE AS` or a trigger, and that a foreign table on one connection shows a table which is on another connection too. The mark is on the foreign table then.

## When, and where it is kept

It is found out when somebody looks, and kept in memory: by the connection with its settings and by the SQL, for 5 minutes, or 30 seconds if the database did not answer. Reading the schema again forgets it for all connections to the database, at the instance that is asked. The dialog for a new link takes no answer that is older than 10 seconds.

- Which links, dashboards, cards and questions there are, and whose access counts, is read from the metadata each time. So a link that ends and a question that changes show at once. Only what a text of SQL means in the database is kept, and only the database can change that.
- **A query that PostgreSQL refuses is asked again only after 30 minutes**, or when somebody reads the schema again. PostgreSQL writes each of them into its log, with its text. Until then there is a question mark, so nothing looks private because of it.
- A question costs one round trip and about 15 ms, on both versions. Nothing of it is planned or runs, except that PostgreSQL reads constants: `'{1}'::positive[]` calls the check of a domain, as it does each time that the question runs. Nothing waits longer than a second for a lock. Without a public link, only runs whose result is stored ask the database. It is asked with one session of the usual limits, by one request at a time for each connection, for at most 10 seconds. What is left then is unknown, and the next request goes on. An open page asks again every 5 minutes, and when somebody comes back to it.
- Storing it with the question would be wrong as soon as a view changes, would need work in the background to stay right, and a time when it is right again after an update or a restored backup.
- A schedule that looks at every public question each night would cost more, and be a day late.

## What counts as public

The mark is there while somebody without an account can see something of the table: a link that works, to a whole dashboard or to one card, whose question is neither private nor in the archive, on a connection that is open to links, with the access that the maker has now. This is what `access.ValidLink`, the levels of a visitor and `library.MaySee` say, and nothing else decides it. It never waits for a click or a filter.

**A dashboard inside of another site** ([ADR 40](0040-signed-embedding.md)) is found in the same way, by `sharing.embedsOn`, and has words and a mark of its own: people without an account see something of the table, but only the rows for a value that the other site signed. If a public link shows the table too, the mark is that of the link. If a public link only may show it, the question mark stays beside that of the other site, and a question that only another site shows is never called a public link.

**All connections to one database count together.** Often there is one with more rights and one with less. A question on either reads the same tables, so both have the mark. They are the same if host, port and name of the database are. The tree of one never names a table that only the other can read, nor a question that the person cannot see. Two names of one host are not recognised.

**A link that stands still is no mark, and is named in the details**: when an administrator turned public links off, when a connection is closed to them, or when the maker lost the access. Nobody can see anything then, and a mark that is also there when nothing is public soon means nothing. But the table is public again as soon as that ends, without anybody making a link, so the details say which links that would be. A link that ended for good is not named.

**The levels go down from the link to the table**, and each step has one place in the code. `sharing.linkedOn` and `cardsShown` know what a link shows, `questions.Source` what a question reads, and `catalog.LoadReads` what is behind that. When a question can start from another question, that belongs into `questions.Source`. The lists of filters are in the first two.

## Who sees what

- The mark is for whoever may explore the connection, because they see its tables. It is not in the public API and not for its tokens, which have no public links either.
- The names of the question and of the dashboard come with it, if the person may see these. Others are counted without a name. If a link stands still because something is private or in the archive, those who cannot see that hear nothing, as everywhere.
- Who made a link stays with the list of links.
- The dialog for sharing is also for people with only `view` on a connection. They may not know the names of its tables, so they get the number.
- Tables that the role of the connection cannot read itself, such as those behind a view, are not in the tree. The dialog names them for people who may write SQL, who could find them anyway, and counts them for others. Names of functions are also only for people who may write SQL.
- Visitors get nothing of this.

## Tables, not columns

The words are "used by a public link", and not "public": a question shows some columns, rows or only sums.

Columns are not named. PostgreSQL does not tell them after parsing, so they would be known for some questions and not for others, and a view or `SELECT *` hides them. A column that is only filtered or sorted by also says something about its values, and what a chart leaves out is another rule still. A list of public columns would tell people that the others are safe, and that is the mistake to avoid. The questions behind the mark are one click away, and show what they show.

## Consequences

- One function of the customer in one public question gives every other table of the connection a question mark. That is true, and the summary above the tree names the question.
- A view that changes in the database is noticed after 5 minutes, on an open page after up to 10, or when the schema is read again.
- Answers that visitors share in memory live for one minute, and those of lists for two. After a view changed, they can have rows of a table without a mark for that time. So can a page that somebody left open.
- A list that accepts no other values tells a visitor whether a value is in it, also if the link shows no lists ([ADR 26](0026-filters-and-parameters.md)). Its table has no mark for that: nobody can read it, only try values one at a time.
- Somebody who can create functions in the database can call one like a function of a trusted extension, but not make it a part of that extension.
- A new version of PostgreSQL can bring another function that reads a table by its name. `readingFunctions` in `internal/catalog/reads.go` has them.
- If `pg_locks` is not readable for a role, everything is unknown.
