# 49. Pasted lists

Status: accepted

## Context

People have customer numbers or the targets of each month in a spreadsheet, and want to use them with their tables. Plotgres only reads the databases that it queries, and that must stay true. So the list cannot become a table there, not even a temporary one.

A list can have personal data, and numbers and days that mean something else in another country.

## How a list gets into a query

**The rows are bound values.** `{{list:vip}}` in SQL stands where a table can stand, and becomes

```sql
((SELECT) AS "plotgres_vip" CROSS JOIN ROWS FROM (
   pg_catalog.unnest($1::pg_catalog.int8[]), pg_catalog.unnest($2::pg_catalog.text[])
 ) AS "vip" ("customer", "note"))
```

- Each column is one array, however many rows there are. No value is ever a part of the SQL. The names of the columns are, because PostgreSQL has no other way, and they are quoted.
- **Everything has its schema.** The search path belongs to the role. Whoever may create a function `unnest` or a type `text` in a schema of it could otherwise get all values, or give other rows.
- **The names of columns are the only part of a list in the SQL that people choose.** In quotes, a name cannot do anything, as long as Plotgres and PostgreSQL agree where strings and comments are. They always do, because [each transaction](0005-query-execution.md) has `standard_conforming_strings` on. With it off, a name with `*/` or `$$` could end a comment or a string that only PostgreSQL saw, and the rest of it ran. As a second barrier, names cannot have an apostrophe, a backslash or a control character. In the first row of what is pasted, `'` becomes `’` and `\` becomes `/`. Names are checked again when a stored list is read.
- **It is a join in parentheses**, because it needs no alias, can have one, and gives the columns their names. A subquery in `FROM` without an alias is an error before version 16. The side that is joined has one row and no column, so it adds nothing.
- **One list is sent once**, however many places read it. The cast says its type, so all places can share it, unlike [parameters](0005-query-execution.md).
- **Errors still point to the right place.** The positions are converted as for parameters. An error inside of what replaces the list is shown at the list.
- **`{{list:name}}` is part of the grammar of parameters**, which the server and the web app test with the same cases. It does nothing in quotes and comments. A colon, because `{{list.start}}` would be a side of a period called list. It has no value, so it does not decide whether an [optional part](0026-filters-and-parameters.md) is there.
- `IN ({{list:vip}})` is refused with what to write instead. Nothing else is parsed: Plotgres does not decide which SQL is allowed.
- **Built questions use the same.** A join has the name of a list in place of a table, and "is in a list" and "is not in a list" are filters. The SQL that people see has `{{list:vip}}`, so it means the same when it is continued as a SQL question. An empty value in the list matches nothing, also for "is not in a list", where plain `NOT IN` would drop every row.

[Cohorts](0051-cohorts.md) take lists as they take tables. A list on the time of cohorts chooses which cohorts are shown, by the first time of their people, and a list on any other column chooses the rows that count, also for the first time.

[What changed between two periods](0050-what-changed-between-two-periods.md) adds up for these questions too, and a change can be split by the columns of a joined list. From a question of the team, it reads the lists of the team.

[Events from a question](0048-events-on-charts.md#events-from-a-question) can come from a list, with the same rules. Before a list is deleted, the dialog says which of its questions give events.

## Which list a name means

SQL and definitions have the name, and not an identifier. So SQL can be written by hand, by programs and by the MCP server, and an earlier version of a question works if there is a list with its name. The name never changes, and has only small letters, digits and underscores.

- **A question of the team** reads only lists of the team.
- **A private question**, and SQL that is not saved, also read the private lists of the person who runs it.
- **What starts from a question** means the lists that this question means: changes of it that are not saved, the [rows behind a value and the next steps](0046-going-deeper-with-a-click.md). If it is one of the team, private lists do not count, also if they have the same name.
- **If both have the name**, the query is refused, and the owner of the private list has to decide. Taking one of them would give other rows than somebody expects. When a list is saved, only names are refused that this person can know of. A message about the private list of somebody else would say that there is one.
- It is looked up for each run, with the present rights. A list that is private to somebody else and one that does not exist give the same answer.

`question_lists` has the names that a question reads. With it, Plotgres finds what uses a list, and what is stored for it.

## Who may do what

Whoever may explore a connection may make lists there, and use those of the team.

**A list of the team can be replaced and deleted by its owner, by administrators, and by people with the level SQL on its connection.** A question in SQL, a public link or a dashboard in another site can rely on a list. So whoever replaces it changes what others see, and exploring is not enough for that. **Whoever uses a list trusts these people.** For a list that nobody else should change, make one of your own, and give the level SQL to few.

- If dashboards that people outside see use a list, the page names them before it is replaced or deleted. The audit log has an event for each of them, with the name of the list, for public links and for [other sites](0040-signed-embedding.md).
- **The name of every list of the team is remembered**, in `team_list_names`, also after the list was deleted. Questions can still have it, and would change with a new list. So only administrators and people with the level SQL can use it again for the team. Not even the person whose list it was can do so without that level. Everybody who may explore the connection could see the name while the list was there, so this is no secret, also for somebody who comes later.
- **The team gets no question with the name of a list that it never had**, by moving, copying, restoring or importing it. Otherwise somebody who may only explore could make that list, and decide what the question shows, also to people outside. It is refused where the question is shared, and not where the list is made: people without the level SQL do not see what a question in SQL reads, so a refusal there would tell them.
- **Whether a question has a name is never said.** An earlier design refused the names that questions of others have. Then somebody could try names, such as `layoffs`, and learn that a private question uses one. That holds for questions of the team too, because of their SQL. Now a name that was only ever private gives the same answers as one that nobody uses, everywhere: `TestNamesOfListsTellNothing` compares them. The price is small: a private question whose own list was deleted reads a list of the team that gets the same name later.
- **A private list is only for its owner.** Not even administrators see it, unlike private questions: it can be data that somebody has only for themselves. The audit log has that there was one, without its name.

A private list can be shared by its owner, but not the other way, because questions of others could use it by then. Saving, moving, sharing or giving away a question, also with another [import](0041-import-from-other-products.md), is refused if others would then read a private list of the person who does it. An administrator who shares a question of somebody else reads that the team does not have its list, whether that person has a private one or nobody has any. If they give the question to another person, it loses the list, and its stored result is not shown any more. They are not told, because that would say that there is a private list.

## Replacing and deleting

A list is replaced as a whole, by pasting again. If a column is gone, the page says so before, and the questions that use it say which columns there are.

- What is stored for the questions that read it, also through others, is deleted in the same transaction, and public dashboards that show them get an event in the audit log. A private list does this only for the private questions of its owner, so that nobody notices it.
- Deleting names the questions that the person may see. They stop with a reason, and work again if there is a list with the same name. Alerts, reports and schedules fail with it like with any question that does not work.
- With its connection, a list is deleted too.

## Reading what was pasted

The server reads the text, for the preview and again when it is saved, so there is one place with the rules. **A value is never read in a way that is only likely.**

- A column is read in one way, which has to follow from its values or from what a person chose. `1.234,50` shows that a comma has the decimals, for the other columns too. If nothing does, `1.234` can be two numbers, and `03/04/2026` two days. Then the page asks, and nothing can be saved before. It also asks if two columns contradict each other, such as `12.2026` beside `1,5`: a spreadsheet writes all numbers in one way, so one of them is something else.
- `24.12.2026` and `2026-12-24` have only one meaning.
- **Numbers that begin with a zero are text**, such as postal codes, and so are addresses such as 192.168.100.200. Making a number of them is refused. So are values like `1.23E+05`, of which a spreadsheet has hidden the digits, years with two digits, and times with a time zone.
- What does not fit the type of its column is named with its row, its column and the reason.
- Pasted cells are separated by tabs, and nothing else is guessed: `1,5` is one cell. In a file, it is the sign that every row has equally often. The separator can be chosen, and the page asks if each row, such as `1,50`, can be one number or two cells.
- An empty cell is empty, also in a column with text. Text keeps its spaces.

There is no library for this. Reading CSV is a page of code, and the clipboard of spreadsheets does not follow its rules for quotes.

## Limits

2,000 rows, 20 columns and 490 kB of values. All parameters and lists of a query together can have 1 MB, as before, so two lists always fit. One person can have 200 lists.

## Encryption

The cells are compressed and encrypted like [stored results](0014-stored-results.md), with a key that is made from that of the server, the list, its connection and its version. So nobody who can write to the database can give a question the values of another list, or earlier ones. The names of lists and columns are not encrypted, because they are searched and are in the SQL.

After the encryption key was replaced, the server encrypts all lists with the new one when it starts. Nobody has to paste them again. A server that still runs with only one of the keys says that somebody should try again in a few minutes.

## Considered

- **A temporary table**: PostgreSQL refuses it in a read-only transaction, and it would write to the database.
- **`WITH` in front of the query**: the SQL of a person can begin with `WITH` itself, or with something else, such as `EXPLAIN`, so it would have to be parsed.
- **`VALUES` with a bound value for each cell**: 40,000 values, and PostgreSQL allows 65,535.
- **One JSON value and `jsonb_to_recordset`**: the list of columns has to stand behind the alias, where only the person can write it.
- **An identifier in the SQL**: survives another name, but nobody can write or read it.
- **Reading the text in the browser**: quicker, but the server has to check it anyway, and two readers would differ one day.

## Later

- Files of Excel, and lists as the first table of a question without SQL.
- Changing single cells, another name, and UUIDs as a type.
- Lists in the public API and for the MCP server beyond their names in SQL and definitions.
