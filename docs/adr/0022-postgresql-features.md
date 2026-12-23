# 22. Features of PostgreSQL

Status: accepted

## Context

Plotgres works only with PostgreSQL, so it can offer what a tool for many databases cannot. Each such feature has to be understood by people who do not write SQL, work the same on versions 14 to 18, and leave saved questions as they are.

## Adopted

**Row-level security with the person who asks.** A connection can tell the database who runs a query, with a setting that ends with the transaction. [ADR 5](0005-query-execution.md) has the reasons, and [security](../security.md#tell-the-database-who-runs-a-query) says what it does not protect against.

**Jobs with the locks of PostgreSQL**, without another scheduler. See [ADR 11](0011-scheduled-jobs.md).

**Materialized views** show their size, whether they are filled, and when the database last made statistics about them. PostgreSQL does not store when a view was refreshed, so nothing claims to know that. This is asked when somebody looks at a view, and not kept with the schema, because it changes all the time. The definition is SQL that a person wrote, so it needs the level SQL. A view that was never filled gives a warning in the builder. A query that reads one fails with a message of its own. PostgreSQL has no separate code for this, and translates its message, so Plotgres looks at the name of the function that reported it.

**Values inside JSON** can be used like columns.

- The keys come from the first 1,000 rows that PostgreSQL finds, when somebody asks, for at most five seconds. Nothing is stored. The person sees in how many of these rows a key is, and how it will be read. That is a number, a date or another type only if at least 95 of 100 values fit it, by the same regular expressions that read them later, and the app says how many do not. These expressions are slow, so only the first 100 values of each key are compared with them. Digits in a text are never taken for a number, because a postcode would lose its zeros.
- A key becomes a quoted literal in the SQL, never a part of its text.
- A value that does not fit the type is empty. PostgreSQL has functions for this only since version 16, so a regular expression decides what is cast. It accepts only what the cast accepts, which a test checks with a list of difficult values. It knows how many days a month has. Words such as `today` and `NaN`, numbers in other forms such as `0x10`, and numbers with more than 255 digits on one side of the point are empty too, although some versions could read them.
- A document in a `json` column that contains `\u0000` or half of a surrogate pair still fails the query, whichever of its values is asked for: PostgreSQL can take nothing out of it. `jsonb` does not accept such documents.
- Questions from before this decision fail for such a value, and still do. Each path has a flag for it, which people can change.

**Calculations over the result**: a running total, the change since the period before, also in percent, the percentage of the total or of the period, and a rank. They are window functions, which work before the limit of rows and whatever the order of the answer is.

**Periods without rows**, with `generate_series`. A change turns this on in new questions, because without February there is nothing with which March can be compared. People can turn it off.

- Counts and sums are 0 in such a period, because nothing was added up. Averages, the smallest and the largest value are empty.
- Periods are added between two that have rows, if the second one is at most 1,000 periods after the first. If all periods and groups together would be more than a million rows, none is added. A filter for a longer time does not make them more, because filters can be anything.
- So one wrong date, such as the year 1 or 9999, stays alone behind a gap, and the others are filled as if it was not there. A window with a fixed length, which we had first, began at the wrong date and left out the right ones.
- If periods are missing, the result says so. The SQL that runs has one more column for this, which Plotgres takes off before anyone sees it. The SQL that people see does not have it, and an exported file does not say it. A report does.
- A change compares only with the period right before. The SQL checks the date of the row before, and not only the order. If that period is not in the result, the change is empty, with and without this option. So March is never compared with January, not even in questions from version 0.2.0, where it was.
- They follow the clock in the time zone of the connection.
- The SQL has named steps, so that it can still be read and continued as a SQL question. Without this option, only the SQL of a change is another one than before.

**A group for each value of a list**, with `unnest`. Tags and categories are often arrays, and "how many for each tag" is what people ask about them. A row counts once for each of its values. Only one list can be taken apart in a question, because PostgreSQL would put the values of two side by side.

These last two were chosen because they answer common questions that otherwise need SQL, for little code in one place.

## There already

- **The order of an enum**: sorting and the choices of a filter follow the type, not the alphabet.
- **Arrays and ranges in filters**: "includes" finds a value in them.
- **Comments of tables and columns** are shown and found where a table or a column is chosen.
- **Estimates of the number of rows** are in the schema and in the list of tables.

## Deferred

- **Comments as headings**: they are often sentences, longer than a name can be, or notes for developers. A heading can be typed.
- **`TABLESAMPLE`** for very large tables: fast, but counts and sums need to be scaled, and distinct values cannot be. It also does not work on views. The time limit and the first 1,000 rows protect the database meanwhile.
- **Counting ranges over time**, such as bookings for each day: useful, but it needs a period that does not come from the rows.
- **Refreshing a materialized view** from Plotgres: it would have to write to the database, and connections only read.
- **Full-text search** as a condition: it depends on a language and on an index that Plotgres cannot create.

## Rejected

- **`pg_input_is_valid` where it exists**: the same question would have other SQL, and in rare cases another answer, on another version.
- **A function in the database that catches errors of casts**: needs the right to create it.
- **Filling gaps in the browser**: exports, alerts, reports and SQL questions would have other rows than the chart.
- **`LISTEN` and `NOTIFY`** for live dashboards: one open connection for each viewer, and triggers in the data of others.

## Consequences

- Version 0.2.0 does not know the new parts. It would read a question without them, show other numbers, and lose them when somebody saves. This decision comes in the same version as the [folders](0017-library.md), for which only one version may run at a time: stop all instances of 0.2.0 before the first new one starts, as the [installation](../installation.md#update) and [Kubernetes](../kubernetes.md#upgrades) say. Nothing enforces that, and beside a new instance an old one does with these questions what is said above. The only way back to 0.2.0 is to restore a backup, as for every version.
- The expressions for JSON are long in the SQL, about a line for a number and two for a date.
