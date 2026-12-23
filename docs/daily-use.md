# Daily use

What helps when you work with Plotgres every day. [Getting started](getting-started.md) explains the first steps.

## Shortcuts

On a Mac, use ⌘ in place of Ctrl, except for the list of suggestions.

| In the SQL editor | |
|---|---|
| Ctrl+Enter | Run the selected SQL, or everything if nothing is selected |
| Ctrl+Shift+Enter | Run everything |
| Ctrl+. | Cancel the query |
| Ctrl+S | Save the question |
| Shift+Alt+F | Format the SQL |
| Ctrl+Space | Suggest tables, columns, functions and parameters. This is Ctrl on a Mac too |
| Ctrl+F | Search in the SQL |
| Ctrl+/ | Turn lines into comments and back |
| Escape, then Tab | Leave the editor. Tab alone indents the line |

| In a table of results | |
|---|---|
| Arrow keys, Page Up and Page Down | Move. With Ctrl, an arrow key goes to the end |
| Shift with these keys | Select more cells |
| Enter | Show the whole value of a cell, for example JSON |
| Ctrl+A | Select everything |
| Ctrl+C | Copy the selected cells, ready to paste into a spreadsheet |

A query is one SQL statement. Plotgres runs it in a read-only transaction, in which PostgreSQL refuses `INSERT`, `UPDATE`, `DELETE` and `CREATE TABLE`. Some functions have effects outside of a transaction, so this is not a full protection. What the role of the connection may do is [the real limit](security.md#a-read-only-role-for-your-data).

Questions and changes to a dashboard that you did not save stay in the browser tab, also after a reload. Values in the fields of parameters do not. All of it is gone when you close the tab. Signing out removes it in every tab of the browser. A session that only expired does not: sign in again and go on.

## Questions without SQL

**Create**, then **Question**, asks for a table and shows its first 1,000 rows. The panel on the left changes the question, from top to bottom, and the answer follows:

- **Table** adds others. Those that a foreign key connects come first. If it says that rows are repeated, counts and sums of the first table can be too high: the place where this happens has a warning.
- **Filter** keeps the rows that fit. Without a value it does nothing yet.
- **Summarize** counts and calculates, and **For each** says for what: each country, or each month. A sum can also be shown as a running total, as the change since the period before, or as a percentage. The first calculation replaces the list of rows.
- **Ask for this value each time**, in a filter, makes a field of it. If the field is empty and has no default, the filter is left out.

If an answer takes more than four seconds, later changes wait until you press **Run**. Ctrl+Enter runs and Ctrl+S saves, as in the SQL editor.

The tab **SQL** shows what Plotgres asks the database. With the level SQL, **Continue in SQL** opens it as a new question, and the first one stays as it is.

If a table or a column was renamed or removed, the question says which one is missing. An editor can open it and choose another.

## Parameters

In SQL, write `{{name}}` where a value goes, without quotes. A field for it appears below the editor. **Parameters**, above the editor, sets its label, type and default. A new parameter is a text and optional.

- **A parameter is a value.** It cannot be a table, a column or a part of a name. `orders_{{year}}` does not work.
- **It does nothing inside quotes.** Write `now() - {{days}} * interval '1 day'`, not `interval '{{days}} days'`. To search in a text, write `name ILIKE '%' || {{word}} || '%'`.
- **A field that you leave empty** uses the default. Without a default, the value is `NULL`, and a comparison with `NULL` finds no rows. If empty should mean "everything", say so:

  ```sql
  SELECT * FROM orders WHERE {{country}}::text IS NULL OR country = {{country}}
  ```

- **If PostgreSQL cannot determine the type** of a parameter, write it behind the parameter, as in `{{country}}::text` or `{{limit}}::int`.
- **Required** means that the query does not run without a value.
- **A dashboard always uses the defaults.** Give a required parameter a default, or its card fails. A dashboard has no filters of its own yet.

## Results and their limits

A result ends at 10,000 rows or 50 MB, unless an administrator changed the connection. Then the number of rows starts with "First", and the table says that more rows exist. A chart is then drawn from an incomplete result too. A query is stopped after 60 seconds, which an administrator can change too. A single row of more than 4 MB also ends the result, and an export, before that row. No setting changes that.

If a badge says "Rows of an earlier query" or "Rows of earlier values", you changed something after the last run. Run again.

A chart can be a line, an area, bars, a pie or dots. You choose its axis and its values, and for areas and bars, whether they are stacked. To draw one line for each category, make a column for each:

```sql
SELECT date_trunc('month', ordered_at)::date AS month,
  count(*) FILTER (WHERE country = 'Italy') AS italy,
  count(*) FILTER (WHERE country = 'Spain') AS spain
FROM orders GROUP BY month ORDER BY month
```

Grouping by a column, the legend and the labels cannot be changed yet.

## Schedules

Open a saved question that you may edit, and choose **Schedule** in its menu: every few minutes, every hour, every day, on chosen days or every month, with a time and a time zone. The question then runs by itself, and its result is stored. Everyone who may open the question sees it at once, also on dashboards.

- **Above the result** you see from when it is, such as "From 07:00 today", and when the question runs next. **Run now** gets a new result, for everyone. On a dashboard, each card with a schedule has a button for that, and says when its result is from. **Live** means that the card just ran.
- **Old** means that there should be a newer result by now. The last run failed or is late, and the earlier result stays. You see the reason if you own the schedule or may edit the question. A run that fails because of the query is tried again at the next regular time.
- **Only the default values of the parameters are used.** With other values, the question runs as always.
- **It runs with your access**, as it is at that time. If you lose the access to the connection, it fails. If you are deactivated, it stands still until an administrator gives the schedule to someone else. Whoever saves the schedule becomes its owner.
- **If you change the SQL, a default or the connection**, the stored result is deleted. A new name or chart keeps it.
- A result that is too large is not stored. Return fewer rows, for example by summarizing them.
- Connections that tell the database who runs a query cannot have schedules, and administrators can turn them off for others.

Administrators see all schedules under **Activity**, with their runs and failures. They can pause one, start it again or give it to someone else.

## Export as CSV

The button with the arrow runs the question again and saves the whole result, not only the rows on the screen. If the result on the screen was stored by a schedule, the file has exactly that one, unless it was cut at a limit. Everyone who may open a question may also export it.

- **An export has its own limits**: 1,000,000 rows or 1,000 MB, unless [the server is set differently](configuration.md#all-settings). The time limit of the connection applies too.
- **Look at the last row.** If it starts with `INCOMPLETE:`, the export reached a limit and rows are missing. If an export fails, you get an error, and normally no file.
- `NULL` is an empty field. An empty text is `""`. In a file with a single column, both are `""`.
- **Formulas.** A text that a spreadsheet would run as a formula gets a `'` in front. This is safe only if the spreadsheet separates the fields at commas. In some countries it separates them at semicolons. Then the second half of a text such as `a;=1+1` can become a cell of its own, and a formula. If other people can write into the data, do not open the file with a double click. Import it, and choose the comma as the only separator.

## Query plans

**Explain**, above the editor, shows how PostgreSQL answers a query. It explains the selected SQL, or everything.

- **Explain** only estimates. The query does not run.
- **Explain with ANALYZE** runs the query and measures each step. It takes as long as the query.

The plan is a table. Each step stands above the steps whose rows it uses. **Own time** is the time of a step without the steps below it, so look for the longest bar. Only **Explain with ANALYZE** measures it. Plotgres also warns about two things:

- A step reads a whole table of 100,000 rows or more. If the query needs only a few of them, an index can help.
- The number of rows was very different from the estimate, at least ten times. `ANALYZE` of the table updates its statistics. An administrator of the database has to run it, because Plotgres only reads.

## Your recent queries

The button with the clock lists what you ran, newest first, with the result and the time of each query. Choose one to put its SQL back into the editor. It replaces what is there. From a question that is built, it opens as a new one.

- You see only your own queries. Those whose SQL you may not see any more are not in the list.
- The history has the SQL, but neither the results nor the values of parameters.
- Administrators see the queries of everybody. Old ones are deleted, by default after 90 days. Do not write secrets into a query.
