# Daily use

<!--
title: How to use Plotgres: queries, charts, dashboards, alerts
description: Build questions with or without SQL, draw charts and maps, filter dashboards, and set up schedules, alerts and reports for your PostgreSQL data.
-->

Look up how to build questions and charts, put them on dashboards, and send alerts and reports. If you're new to Plotgres, begin with [Getting started](getting-started.md).

## Finding your way

The sidebar leads to dashboards, questions and the other pages. It shows labels beside its icons if the window is at least 1340 pixels wide. **Collapse sidebar** and **Expand sidebar** change that at any width, and this browser remembers your choice. The list next to the sidebar shows other items of the same kind, or ways to narrow down the page.

Dashboards and questions open in tabs along the top, which survive a reload. If the tabs don't fit, a menu after them lists all of them. Up to 12 stay open, and opening another one closes the oldest. The buttons for the current page are at the end of the tab bar.

**Go to** (Ctrl+K) finds dashboards, questions, folders, pages and things you can create. It starts with what you opened last, as the lists do. That history is stored only in your browser.

In a wide window, the list of questions shows a preview at the right: description, connection, author, and the SQL or the steps. Point at a question or move to it with the arrow keys. People who aren't allowed to see the SQL don't see it here either.

On a tablet, or in a window narrower than 1120 pixels, a dashboard opens without the list beside it. The button before the tabs, or B, brings it back, and this browser remembers that too. Buttons that don't fit move into the menu at the end of the tab bar, and text cards grow to the height of their text.

On a phone, the navigation is at the bottom, with the remaining pages under **More**. A question shows either its SQL or its result, and you switch with **SQL** and **Result**. While you edit a dashboard, the grid is as wide as the screen. The list of keyboard shortcuts is under **More** too.

## Colour themes

The menu with your name has **Light**, **Dark** and **Same as system**, which apply to this browser. **Colour themes** in the same menu opens **Appearance** in your account, where you choose the colours. Only you see them, and they follow you to every device you sign in on.

There are six ready-made themes: **Butter** (the default), **Fjord**, **Meadow**, **Lilac**, **Rose** and **Ink**, which is black and white with stronger contrast. Each has a light and a dark version. Browsers from before May 2024 can only show Butter.

**New theme** makes your own from four settings:

- **Accent** is the colour of buttons and of the current place in the navigation. A note warns you if it looks too much like the colour of warnings.
- **Background tint** sets the hue of the background and how strong it is. The background itself stays light or dark.
- **Left bar** is the colour of the sidebar. The bar is always dark, so a light colour gets darker.
- **Stronger contrast** uses black or white text and clearer lines.

Plotgres derives all other shades and makes sure that text stays readable. You can have 20 themes of your own. If you delete the one you're using, you go back to Butter.

Charts, success messages, warnings and errors have the same colours in every theme. Public links, embedded dashboards and emails aren't affected by themes either.

### Share a theme

The **⋯** button of a theme has **Copy as JSON** and **Save as file**. A colleague opens it with **Import**, sees a preview and can save it. A theme looks like this:

```json
{
  "format": "plotgres-theme",
  "version": 1,
  "name": "Sea",
  "accent": "#a8d1f7",
  "ground": "#dfe7ee",
  "rail": "#14263c",
  "contrast": "normal"
}
```

All fields are required, and no others are allowed. The name has 1 to 60 characters, at least one of them visible. The three colours are written like `#a8d1f7`, and `contrast` is `normal` or `high`. A file can have at most 4 KB. If something is wrong, the error names the field.

## The library

**Library** holds questions and dashboards together, in folders. Folders are only for organizing. Who can see the data of a question depends on its connection, whichever folder it is in.

Folders can be nested four levels deep. Editors create them, and rename, move or delete the open one with the menu at the top. When you delete a folder, you choose whether its contents move to the folder above or to the archive. Its [events](#event-markers) always move to the folder above. If that is the top folder, they then appear on every chart.

To move something, drag it onto a folder or use **Move to a folder** in its menu. Tick the boxes before the names to move several things at once. When you save something new, Plotgres asks for the folder and suggests the one you chose last.

**Personal** is a folder that only you and administrators can see. Nobody else finds its contents, including in the history or on a dashboard. To share something, move it to a folder of the team. Public links and reports that it had before it became private then work again. A dashboard that others can see can't contain a private question, so Plotgres first asks whether to share the question.

The owner of an item is initially the person who made it. Owners can move it back to their personal folder, or give it to someone else with its menu. When you give away a private dashboard, its private questions go to the new owner too. If you still need one of them for something else, the new owner gets a copy. The dialog tells you which. Reports, alerts and public links stay with the person who made them and stop if that person loses access. The dialog lists those too. Administrators can change the owner of anything. **Private to others** shows them what a colleague who left has in their personal folder.

Tags work across folders. A question or dashboard can have several, and existing tags are suggested while you type. An administrator can rename a tag everywhere, or merge it with another one.

**Favourites**, **Mine** and **Recent** are other views of the library. You mark a favourite in the menu of an item. Only you see your favourites, and what you opened recently is stored only in your browser.

**Details**, in the same menu, shows the owner, who made the last change, the dashboards that use a question, and the alerts and reports that depend on it. **Duplicate** copies a question, so you can change it without affecting anyone. If you edit a question that dashboards use, a line above the result says how many.

### Delete and restore

Before you delete something, the dialog lists what depends on it, as far as you're allowed to see it: dashboards (including those where a click opens it), filters, other questions, alerts, reports and public links. The confirmation afterwards has **Undo**.

Deleted items go to the **Archive**. **Restore** puts an item back where it was, with its cards, schedule, alerts, reports and public links. While it is archived, none of these run or work. Your unsaved changes stay in the browser tab. If a private question belongs to a dashboard that has been shared since, you decide whether to share the question too or take it off the dashboard. The owner and administrators can also choose **Delete permanently** in the archive.

### Search

The search of the library covers all folders inside the open one. At the top level, it also finds what is in your personal folder, marked as private.

The search of a list and **Go to** look in names, descriptions, tags, connections and authors. If you're allowed to write SQL on a connection, they also search the SQL of its questions, so you can look for a table, a column or a comment. If nothing matches, they try again and allow for a typing error.

You can narrow the lists of dashboards, questions and the library to a folder and to tags at the same time. The folder, the tags and the search are in the address of the page, so you can send it to a colleague. They see only what they have access to.

## Shortcuts

On a Mac, use ⌘ instead of Ctrl, except for the list of suggestions. Hold Ctrl or ⌘ for a moment to see the shortcut of every button, or press ? for the full list. There you can also turn off single-key shortcuts, which get in the way of voice control.

| Everywhere, unless you are typing | |
|---|---|
| Ctrl+K | Go to a dashboard, a question or a page |
| / | Search the list |
| C | Create something |
| G, then the first letter of a page | Go to that page, for example G and Q for questions. Alerts use L, and the library uses B |
| 1 to 9, [ and ] | Go to an open tab, the previous one or the next one |
| W | Close the tab |
| B | Show or hide the list or the schema at the side |
| R, E and F | Refresh the dashboard, edit it, or show it in full screen |
| Ctrl+P | [Print the dashboard or the question](#print-or-save-as-pdf), or save it as a PDF |
| T and V | Show the result of a question as a table or as a chart |

| In the SQL editor | |
|---|---|
| Ctrl+Enter | Run the selected SQL, or everything if nothing is selected |
| Ctrl+Shift+Enter | Run everything |
| Ctrl+. | Cancel the query |
| Ctrl+S | Save the question |
| Shift+Alt+F | Format the SQL |
| Ctrl+Space | Suggest tables, columns, [values](#values-while-you-write), functions and parameters. This is Ctrl on a Mac too |
| Ctrl+F | Search in the SQL |
| Ctrl+/ | Comment or uncomment lines |
| Escape, then Tab | Leave the editor. Tab alone indents the line |

| In a table of results | |
|---|---|
| Arrow keys, Page Up and Page Down | Move. With Ctrl, an arrow key goes to the end |
| Shift with these keys | Select more cells |
| Enter | Show the whole value of a cell, for example JSON |
| Ctrl+A | Select everything |
| Ctrl+C | Copy the selected cells, ready to paste into a spreadsheet. Text that a spreadsheet would run as a formula gets an apostrophe in front. To copy one value unchanged, press Enter and then **Copy value** |

Tables group the digits of numbers with five or more digits before the decimal point, such as 1,234,567. The decimal separator follows the language of your browser. Digits aren't grouped if the name of the column ends in `id`, `zip`, `code` or `year`, such as `customer_id`, `orderid` or `zipcode`. What you copy or export has the number as PostgreSQL wrote it.

A query is a single SQL statement. Plotgres runs it in a read-only transaction, so PostgreSQL refuses `INSERT`, `UPDATE`, `DELETE` and `CREATE TABLE`. Some functions have effects outside a transaction, so this isn't complete protection. The real limit is [what the role of the connection is allowed to do](security.md#a-read-only-role-for-your-data).

A backslash in `'…'` is an ordinary character. For escape sequences such as a line break or a tab, use an `E` string, as in `E'a\nb'`, even if [your database is configured differently](security.md#backslashes-in-strings).

Unsaved questions and dashboard changes stay in the browser tab, even after a reload. Values that you typed into parameter fields don't. Everything unsaved is gone when you close the tab, and signing out removes it in every tab of the browser. If your session only expired, sign in again and carry on.

### Values while you write

After `status = '` or in `status IN ('`, the editor suggests values that the column can have. Enter or Tab inserts the value with its closing quote. Before you've typed the quote, press Ctrl+Space. A line beside the list says where the values come from:

- **Allowed by the type** or **by a check of the table**: the schema defines them. These are enums, booleans, and columns or domains with a `CHECK` such as `status IN ('new', 'paid')`. The list is complete, in the order of the enum or the check. Checks that are `NOT VALID` don't count, because PostgreSQL hasn't verified that every row follows them. For table checks, only the first 80 columns count, including dropped ones.
- **One of the most common values**: the column has at most 50 different values, all of them short, such as countries. They come from PostgreSQL's statistics. If there are none, as for a view, Plotgres reads the column once, provided that takes less than a second. New or rare values can be missing. Plotgres keeps the list for five minutes, only for you, or until someone refreshes the schema. It never reads a foreign table that hasn't been analyzed.

Columns with many different values, such as names and emails, get no suggestions. Neither does a column with few values if:

- each value occurs fewer than three times on average, as in a small table of names
- one of the values has more than 60 characters or a line break
- it is a number in a primary, unique or foreign key, or its type isn't text, a whole number or `numeric`, for example a date
- PostgreSQL has no statistics that cover nearly all rows, and reading the column would take longer than about a second, or means more than 100,000 rows or about 80 MB

The column has to come from a table, directly or through a subquery or `WITH`. Results of functions and calculations have no suggestions. An administrator can turn off the common values for a connection.

<a id="help-with-sql"></a>

### AI SQL assistant

**AI SQL assistant** appears beside the editor if an administrator [set up a language model](configuration.md#ai-sql-assistant) and allowed it for the connection. You need the access level **SQL**. It can do three things:

- **Describe what you want** gets you a proposal. If there is SQL in the editor, the model starts from it. You see the difference to your SQL and choose **Use this SQL** or **Discard**. Undo in the editor restores yours.
- **Explain this SQL** describes what the query returns.
- **Help with this error**, below an error from PostgreSQL, proposes corrected SQL.

The answers can be wrong even if they look right. A model can pick the wrong table, count something twice or forget a condition. Read the SQL, and compare its result with something you know. Nothing runs by itself, and SQL that you accept has the same rights and limits as if you had written it.

You have to read what is sent the first time you use the assistant on a connection. Later, **Show what is sent** displays it, and after an answer, **Show what was sent**. The model named in the dialog receives:

- What you write, and all the SQL in the editor. **Names, emails and other values in your SQL are sent too.**
- The names, types, keys and comments of the tables that the connection can read.
- For an error, only its code and position, because the text can quote your data.

Rows, results, parameter values and suggested values stay in Plotgres. The model therefore doesn't know which values a column has. If it matters, say that an order is `paid` and not `Paid`.

The names of [lookup tables](#lookup-tables-csv) that you use as `{{list:name}}` are replaced, for example by `list_1`, everywhere in your SQL and text. There are exceptions. If you mention a list without writing `{{list:name}}` anywhere, its name is sent as you typed it, because Plotgres can't recognize it. A name also stays as it is if it is the name of a table or column too, if it is an SQL keyword or function such as `count`, or if it directly touches other letters, as in Japanese or Chinese text without spaces.

If the descriptions of all tables don't fit into a request, the dialog says how many are sent and which are left out. Tables are chosen in this order:

1. tables that your text or your SQL names
2. tables with a foreign key to or from one of those
3. tables with a name or a column similar to a word in your text
4. all others, by name

With a large database, it therefore helps to name the tables you mean.

There is a limit on requests per person and hour, and one for everyone together per day. A message tells you when you've reached it.

## Look at a table

Choose a table in the schema, beside the SQL editor or on the page of its connection, and press **Preview** to see its first 100 rows. This also works for views. You need the access level **Explore**.

The rows are in no particular order, and you see only the columns that the connection can read. The preview is a normal query: the limits of the connection apply, and it appears in [your recent queries](#your-recent-queries). Closing the preview cancels the query.

<a id="questions-without-sql"></a>

## Visual query builder

*Build questions without SQL.*

Choose **Create**, then **Question**, and pick a table. You see its first 1,000 rows. The panel on the left changes the question from top to bottom, and the result follows:

- **Table** joins other tables. Those connected by a foreign key come first. Tables of [another database](combine-databases.md) have no such keys, so Plotgres suggests joins from the names of their columns, and you confirm them. If a join repeats rows of the first table, it gets a warning, because counts and sums of that table can then be too high.
- **Filter** keeps the rows that match.
- **New formula**, at the end of the lists of columns and calculations, [calculates between columns](#calculate-between-columns).
- **Summarize** counts and calculates, and **For each** sets the groups, such as each country or each month. The first calculation replaces the list of rows.

**Run**, **Export as CSV** and **Save** include what you're still typing, even in an open list. They also wait until lists that [follow another value](#lists-to-choose-from) have been checked. If a result takes more than four seconds, later changes wait until you press **Run**. Ctrl+Enter runs and Ctrl+S saves, as in the SQL editor.

The **SQL** tab shows the query that Plotgres sends. With the access level SQL, **Continue in SQL** opens it as a new question and leaves the first one unchanged.

### Filter rows

A filter on a date starts with **is within**, which takes a [period](#periods) such as the last 7 days. For **is**, **is not**, **is any of** and **is none of**, you can choose from the values in the column, or from [those that the schema allows](#values-while-you-write), even if no row has them. **Between** needs both values.

A filter without a value is left out, and the panel and the result say **Not applied**. If you clear a value to type another one, the old rows stay until you do. Before you can save, export or continue in SQL, give the filter a value or remove it.

**Or another filter**, in the settings of a filter, adds an alternative: Rome *or* more than 100. The two then count as one filter. With two or more filters, you also choose whether rows have to match all or any of them.

**Ask for this value each time** turns the value of a filter into a field. With **is any of** and **is none of**, the field takes [several values](#several-values), and with **is within** it takes a period. It can have a [list to choose from](#lists-to-choose-from). If the field is empty and has no default, the filter is left out.

### Compare periods and fill gaps

**Show it as**, in a calculation, turns its results into a running total, the change since the previous period, a percentage or a rank. A sentence below explains how it treats groups and gaps.

**Show every month, even without rows**, in a group by time, adds the missing months, with 0 for counts and sums. It works for hours, days, weeks, quarters and years too. Showing the change since the previous period turns it on, because the change is empty if that period is missing. A gap of more than 1,000 periods stays open, so that one wrong date does no harm, and nothing is added if the result would have more than a million rows. The result then says **Some periods without rows are missing**.

### Arrays, JSON and materialized views

If you group by a column with several values, such as tags, each value gets a group. An order with three tags is in three groups, so the groups can add up to more than the total.

You can use a value inside JSON like a column. Plotgres suggests names that it finds in some of the rows. You choose whether to read the value as a text, number, date or boolean. The list shows how each one will be read, and how many of the values it saw don't fit. Values that don't fit are left empty, unless you prefer an error.

A materialized view has the data of its last refresh. The schema shows its size and when the database last collected statistics about it. That is often soon after a refresh, but not always, so don't rely on it to tell how old the data is. If the view was never filled, Plotgres says that there is no data yet, and shows people who can write SQL how to fill it.

If a table or column was renamed or removed, the question names the missing one, and an editor can open the question and choose another.

### Calculate between columns

A formula calculates a number from others in the same row, such as price × quantity. Choose **New formula** where you add a column, or under **Summarize**, where the formula is summed right away. Pick the values and the operators between them, and give it a name. You can then use it like any column, including in filters.

A formula is calculated from top to bottom, and the panel shows this with parentheses: (price + shipping) × quantity. For a different order, put what comes first into a formula of its own and use that in another one.

Division keeps the decimals, even between whole numbers. Dividing by zero gives an empty value. If any value is missing, the result is empty too, unless you tick **Count a missing value as 0** for that value.

To calculate with sums, such as revenue divided by the number of orders, save the question that has the sums and [start another one from it](#start-from-another-question).

A question can have at most 20 formulas, with at most 10 values each.

<a id="see-who-comes-back"></a>

### Retention (cohorts)

*See who comes back.*

**Show cohorts**, at the end of the panel, shows how many customers or users come back over time. It works for a table with a date. A cohort is everyone who came for the first time in the same month or week. You choose:

- **Who**: the column that identifies a person, such as the customer of an order.
- **When they came**: the date or time, such as that of the order.
- **Each** month or week, and **How many**. With 12 months, you see the newest 12 cohorts and the first 12 months of each.

**Show**, beside the chart, switches between percent and the number of people. An example:

| First month | People | 0 | 1 | 2 | 3 |
|---|---|---|---|---|---|
| Sep 2026 | 200 | 100% | 40% | 30% | *12%* |
| Oct 2026 | 100 | 100% | 52% | *20%* | |
| Nov 2026 | 300 | 100% | *25%* | | |
| Dec 2026 | *80* | *100%* | | | |
| **Average** | **200** | **100%** | **44%** | **30%** | |

Each row is a cohort. In September, 200 customers bought something for the first time. 40% of them came back one month later, in October, and 30% in November. Someone who skips a month counts again when they return, so a number can rise from left to right. Column 0 is always 100%.

Read a column from top to bottom to see whether retention improves. After one month, 40% of the September cohort came back, and 52% of the October cohort.

Pale numbers (in italics here) belong to a month that is not over yet, which is December in this example. They can still rise, so don't compare them with the others. An empty cell is a month that hasn't started. 0% means that it has started and nobody came back.

The average counts every person once and leaves out pale numbers. Of the 300 people in the September and October cohorts, 132 came back after one month, which is 44%.

To find out when someone first came, Plotgres looks at the whole table, even if you show only the last few months. A filter on the date only chooses which cohorts are shown, and each one stays complete. All other filters, including those of a dashboard, do affect the first time: with a filter for Italy, it is the person's first order in Italy. Rows without a person or a date, or with a date after today, don't count.

Months and weeks follow the time zone of the connection, and weeks begin on Monday. You can save the result, export it and put it on a dashboard, and **Continue in SQL** keeps the chart. SQL questions that return the same columns work the same way. [Retention in SQL](guides/retention-cohorts.md) explains such a query step by step.

Lines, areas, bars and dots show the newest eight cohorts, each in its own colour, and a note says if there are more. They don't mark months that are not over yet. A pivot table shows all cohorts. Pies, KPI cards, maps, stacks and totals aren't available, because percentages of different cohorts can't be added up. Clicking a cell does nothing yet.

The query reads the whole table each time. If it is slow, an administrator of the database can add an index with both columns, followed by those that you filter on:

```sql
CREATE INDEX CONCURRENTLY ON orders (customer_id, ordered_at);
```

You can also give the question a [schedule](#schedules), so that people see the stored result at once. On a very large table, a materialized view with one row per person and month is faster still. Use the view as the table here.

<a id="see-how-values-spread"></a>

### Distribution (histogram)

To see how often values occur, choose **Add histogram** at the end of the panel. Pick a numeric column or a [formula](#calculate-between-columns), and Plotgres divides its values into groups of equal width and draws a [histogram](#histograms) with one bar for each. By default there are about 20 groups. You can ask for more or fewer, or set the width yourself.

PostgreSQL counts every row that matches your filters, so the row limit has no effect on the chart. Click a bar to see the [rows behind it](#the-drill-down-menu) or to split it by another column. For dates, use a bar chart grouped by day, week or month instead.

### Distribution (box plot)

*See how values spread.*

**Add box plot**, at the end of the panel, shows how the numbers in a column are distributed, as a [box plot](#box-plots). You choose:

- **Values of**: the column with the numbers, or a [formula](#calculate-between-columns).
- **A box for each**: a column to group by, such as the country. For a date or time you also choose the period. Without a group, there is one box for all rows.

Filters work as usual. Clicking a box leads to the [rows behind it](#the-drill-down-menu), or splits it by another column. The boxes are sorted by name or period.

PostgreSQL has to read and sort all rows that match the filters. On a very large table that takes a while, so give the question a [schedule](#schedules).

### Start from another question

Where you choose a table, **Questions** at the end of the list shows the questions that were built on the same connection. Your new question uses the result of the other one like a table, and follows its changes. If a column that you use gets another name, your question says which one is missing.

- Fields of the other question use their defaults. If a required field has no default, you can't start from that question.
- The row limit of the other question applies, and a list of rows starts with a limit of 1,000. A warning says so, even if the limit comes from a question further back in the chain. To use all rows, remove the limit in that question.
- Everyone who runs the new question needs access to both, so a shared question can't start from a private one.
- **Details**, in the menu of a question, lists the questions that read it.

### Views as a semantic layer

Plotgres has no modelling language of its own. Use PostgreSQL views instead, which work with all your tools. Define revenue or an active customer once in a view, and every question can start from the same definition, in the visual query builder and in SQL.

```sql
CREATE SCHEMA metrics;

CREATE VIEW metrics.paid_orders AS
SELECT o.id, o.paid_at, c.country, o.total - o.refunded AS revenue
FROM orders o JOIN customers c ON c.id = o.customer_id
WHERE o.status = 'paid';

GRANT USAGE ON SCHEMA metrics TO plotgres_reader;
GRANT SELECT ON metrics.paid_orders TO plotgres_reader;
```

Give views and columns clear names, because people choose from them. Press **Refresh schema** in Plotgres after you add one. A view has no foreign keys, so Plotgres can't suggest joins from them: include the columns that people need, or choose the join yourself.

If you don't use row-level security, you can show people only the views. When the role of the connection can read only the schema `metrics`, nobody queries the raw tables by mistake. [Hide a table or a column](security.md#hide-a-table-or-a-column) has the details.

**With row-level security, a view can show everyone all rows**, because it reads with the rights of its owner, and policies usually don't apply to the owner. From PostgreSQL 15 on, create the view `WITH (security_invoker = true)`, so that the policies apply to whoever runs the query. The role then needs `SELECT` on the underlying tables too, and if it can use their schema, it can also query them directly. PostgreSQL 14 has no such setting, so give access to the view only to people who may see all of its rows.

If a view is slow, make it a materialized view and refresh it on your own schedule. Materialized views [have no policies](security.md#tell-the-database-who-runs-a-query), so don't use one for rows that only some people may see.

Changing a view changes every question that reads it. Keep the SQL of your views in git, beside your [dashboards as code](files.md).

<a id="pasted-lists"></a>

## Lookup tables (CSV)

*Paste a list from a spreadsheet, or open a CSV file, and use it like a table.*

A lookup table holds data that isn't in your database, such as 200 customer numbers or the targets for each month. Plotgres sends the rows along with each query and doesn't change your database. You need the access level **Explore** on the connection.

Under **Lookup tables**, choose **New lookup table**, paste cells from a spreadsheet or open a CSV file, and check the preview:

- Say whether the first row contains the column names. Each column has a type: text, whole number, number, day, day and time, or yes or no. Change it if it differs from the column that you'll compare it with.
- Numbers and dates can be in the formats of several countries, such as 1.234,50 and 24.12.2026. If something is ambiguous, such as 1.234 or 03/04/2026, the page asks you.
- A column with leading zeros, such as the postal code 01067, becomes text and keeps them.
- Values that don't fit are listed with their row and column. You can't save until they do.
- **Only for me** makes the list private. Nobody else sees it, not even administrators, and only your private questions can use it. **Share with the team**, in its menu, is permanent.

In SQL, write `{{list:name}}` where a table goes. The editor suggests the lists and their columns:

```sql
SELECT c.name, g.goal
FROM customers c JOIN {{list:goals}} g ON g.customer = c.id
```

```sql
SELECT * FROM orders WHERE customer_id IN (SELECT customer FROM {{list:goals}})
```

Column names can't contain an apostrophe or a backslash. Plotgres replaces these characters if the first row that you paste has them. Names with capital letters or spaces need double quotes, as always in PostgreSQL: `g."Customer"`.

In the visual query builder, you find the lists under **Add a table**, and filters have the conditions **is in a list** and **is not in a list**.

To change a list, replace it by pasting all of it again. The columns keep their types, and the page tells you if a column is missing.

When you delete a list, the dialog shows which questions use it. They stop working until there is a list with the same name. Only administrators and people with the access level **SQL** can give a new team list the name of a deleted one, because that changes what those questions show. A private list can have any name that you don't already use and that no team list has.

A list belongs to one connection, and everyone who can explore that connection can use its team lists. Only the owner, administrators and people with the access level **SQL** can replace, share or delete a list. **If you use someone else's list, your question changes when they change it.** The page shows who the owner is. Before a list is replaced, it also names the dashboards that people outside can see.

Share the lists of a question before the question itself. Plotgres won't move a question to a team folder while it uses a private list.

Anyone who can open a question sees its result, including values that come from a lookup table. **Public links** never offer the list itself, and [name it](sharing.md#see-which-tables-are-public) to the person who creates the link.

A list can have at most 2,000 rows, 20 columns and about 490 kB. For more, ask for a table in your database.

## Parameters

In SQL, write `{{name}}` where a value goes, without quotes. A field for it appears below the editor. **Parameters**, below the editor, sets its label, type and default. A new parameter is an optional text.

- A parameter is always a value. It can't be a table, a column or part of a name, so `orders_{{year}}` doesn't work.
- It isn't replaced inside quotes. Write `now() - {{days}} * interval '1 day'` instead of `interval '{{days}} days'`. To search in a text, write `name ILIKE '%' || {{word}} || '%'`.
- An empty field uses the default. Without a default, the value is `NULL`, and comparing with `NULL` finds no rows. A note above the result tells you if this is why nothing was found. If empty should mean "everything", use an [optional part](#optional-parts).
- If PostgreSQL can't determine the type of a parameter, add it: `{{country}}::text` or `{{limit}}::int`.
- **Required** means that the query doesn't run without a value. A parameter that occurs only in [optional parts](#optional-parts) can't be required.
- On a dashboard, a parameter has its default unless a [filter](#filters-of-a-dashboard) sets it.

### Optional parts

Anything between `[[` and `]]` is left out while a parameter in it has no value:

```sql
SELECT * FROM orders
WHERE paid
  [[ AND country = {{country}} ]]
  [[ AND total BETWEEN {{lowest}} AND {{highest}} ]]
```

- Each part needs at least one parameter. If it has several, it is included only when all of them have a value.
- The rest has to be valid SQL without the part. Start with a condition that is always there, or with `WHERE true`. If you forget it, the editor offers the corrected SQL.
- Parts can't be nested.
- Array syntax still works: `ARRAY[[1, 2], [3, 4]]` and `a[b[1]]` aren't treated as optional parts. Neither is anything in quotes or comments.

### Periods

A period is one parameter with a start and an end, such as "last 7 days". Use both:

```sql
SELECT * FROM orders WHERE ordered_at >= {{period.start}} AND ordered_at < {{period.end}}
```

This works for dates and for timestamps with or without a time zone. `{{period.end}}` is the day **after** the last one, so write `<` and not `<=`.

The field offers today, yesterday, this and last week, month, quarter and year, any number of past days, weeks, months, quarters or years, and a range between two days. You can leave either side open.

- "Last 7 days" means the 7 days before today. With "Include today", it is 7 days of which today is the last. Weeks and months work the same way.
- Plotgres stores the words, also in the address, and works out the dates each time the question runs. A report sent on Monday with "last week" covers the week that just ended.
- Days begin at midnight in the time zone of the connection. An administrator sets it there, together with the first day of the week.
- An open side is `-infinity` or `infinity` in PostgreSQL. That works in comparisons, but not in `generate_series`.

### Several values

Tick **Several values** where you set the type of a parameter. SQL then receives a single array, so use `ANY`:

```sql
SELECT * FROM orders WHERE country = ANY({{countries}})
```

To exclude the values, write `country <> ALL({{countries}})`. `IN ({{countries}})` doesn't work with an array, and Plotgres tells you so.

- Without a value, the array is `NULL`, as for every parameter. Use an [optional part](#optional-parts) if that should mean "all".
- You can choose up to 1,000 values. Texts, numbers, dates, times and UUIDs can have several.
- Your choice is applied when you close the list. You can also paste values, one per line.
- `{{countries}} = other_list` compares the whole array, which is rarely intended, so Plotgres refuses it. If you do mean it, add the type: `{{countries}}::text[]`. Next to `ARRAY[…]` or a value with a type such as `::text[]`, it is accepted as it is.

### Lists to choose from

**Choose from**, where you set the type of a parameter, gives people a list instead of an empty field. The values come from one of three places:

- **A list written here** has one value per line. To show something other than the value, write `IT = Italy`.
- **The values of a column** are the distinct values it has now. A second column can supply the text that people read, for example the name for an ID.
- **The result of a question** has the values in its first column and the text in its second one. You can also name the columns, as they are called in the SQL or as the table shows them.

A list from a question is available only to people who can open that question, and a list from a column only to those with access to its connection. This is checked every time. To offer the values of a column, you have to be allowed to explore its connection. Someone without access to the source of a list doesn't see its values, but can type one. If **Only values of this list** is on, they're left with the default, so choose a question that everyone who needs the filter can open. A public link shows lists only if you allow it when you create the link, because a list reveals all of its values.

Plotgres keeps a list for two minutes for the person who opened it. **Load again** fetches it immediately.

A list shows 100 values at a time. Type to search it: exact matches come first, and if the list shows names instead of values, Enter takes a name that equals or begins with what you typed. A column is searched completely, and the result of a question up to 5,000 values. A value beyond those is still accepted if you type all of it, and its name appears once you use it. With **Only values of this list**, the search itself finds such a value when you type it in full.

People can also type other values, unless **Only values of this list** is on. Then every other value is refused, also in the address, in exports, in public links and through the [API](public-api.md). The default always works. [Embedded dashboards](embedding.md) are an exception: they accept every value, because a refusal would tell visitors what is in the list. If a list is longer than its connection allows or takes too long, a value that wasn't found is accepted, with a note that it couldn't be checked.

**Narrowed by** makes a list follow another value, such as the cities of the chosen country. Choose the column, or the parameter of the question, that has that value. When you choose another country, or type one and leave the field, cities that are no longer in the list are removed, with a note. Both changes are applied together, and Back undoes both. Values that can't be checked stay, also with a note, and the question doesn't run or export until you ask again.

## Texts on a dashboard

While you edit a dashboard, **Add text** creates a card with text. A preview is shown below the field.

| Write | To get |
|---|---|
| `# Sales`, `## Sales`, `### Sales` | Headings, the largest first |
| `- one` or `* one`, each in its own line | A list |
| `1. one`, each in its own line | A numbered list |
| `**bold**`, `*italic*` | **bold**, *italic* |
| `` `orders.total` `` | Code, in which nothing else is formatted |
| `[our handbook](https://example.com)` | A link. It can begin with `https://`, `http://` or `mailto:` |
| `[costs](/dashboards/…)` | A link to a page of Plotgres: its address without the part before the first slash |
| `\*` | The character itself |

An empty line starts a new paragraph, and other line breaks are kept. Lines that begin with two spaces belong to the list item above. Everything else is shown as you typed it, including HTML and links with any other protocol.

If **Format it** is off, the text is shown without any formatting. That is the case for texts written before formatting existed. Texts look the same in public links, embedded dashboards and report emails.

## Tabs of a dashboard

Edit a dashboard and choose **Add tab**. The existing cards go onto the first tab, and you name both. The **⋯** button beside the names (**More for the tab**) renames, moves and removes a tab. To move a card, choose the tab in the menu of the card. A dashboard can have at most 20 tabs.

Only the open tab queries the database. On a long tab, the cards on the screen run first, also after you scroll, and the others follow. Filters apply to all tabs.

The address of the page includes the tab, so you can send a colleague straight to it. With the keyboard, the arrow keys move between tabs.

When you remove a tab, you decide whether its cards go with it. If you remove the last one, its cards stay on a single page.

Everyone who can open the dashboard sees the names of its tabs, even without access to the cards there. A report includes all tabs, one after the other. A public link has the tabs that show something, and a link to a single card has none.

## Copy a dashboard

**Make a copy**, in the menu of a dashboard, copies its texts, tabs, filters and the cards that you can see. The copy belongs to you and goes into your personal folder unless you choose another one. Cards that you can't access are missing, and a message says how many. If a filter no longer fits a card because its question changed, the card in the copy says so too.

By default, both dashboards show the same questions. **Copy its questions too** makes your own copies in the same folder, so you can change them without affecting the original. Questions that you aren't allowed to change aren't copied and stay shared. If copied questions start from one another, the copies do too, and links in their cells to the original dashboard lead to the copy.

[Click actions](#choose-what-a-click-does) are copied as well. A click that opened the original dashboard, or a question that was copied, opens the copy instead. If that isn't possible, the click goes back to the default, and a message says for how many cards.

A dashboard that others can see can't contain a private question. Copy the questions too, or share the question first. If you aren't allowed to change the question, only sharing it helps.

Public links, reports, schedules, alerts and embedding stay with the original.

<a id="show-a-dashboard-on-a-screen-on-the-wall"></a>

## Show a dashboard on a wall screen

Choose **Full screen** in the menu of a dashboard, or press F. The menus disappear, and Escape brings them back. The filters keep the values you chose, and are shown as text.

The dashboard refreshes as often as you set under **Name and refresh** while editing it. If that is never, it doesn't change. The time of the numbers is at the top. If the connection is lost, a refresh fails or the numbers are old, the screen says so and keeps the last ones.

The screen stays awake if the browser supports it and you open Plotgres over HTTPS. Otherwise, change the power settings of the computer.

To open the dashboard when a computer starts, use the address `/dashboards/…/screen` and the kiosk or full-screen mode of the browser. Someone has to be signed in, and has to sign in again after 30 days. Where that isn't possible, use a [public link](sharing.md), which refreshes at most once a minute.

## Print or save as PDF

Choose **Print or save as PDF** in the menu of a dashboard or question, or press Ctrl+P. This opens the print dialog of your browser, where you pick a printer or save a PDF. Everything happens in your browser with the data that it already has.

- The page starts with the name, the open tab, the filter values and the time of the newest numbers. A card with older rows says so itself. Only the open tab is printed, so open and print each one.
- Cards are redrawn for paper in light colours. They keep their positions where they stay readable, and otherwise move below each other. A card that fits on one page isn't split.
- Charts print as you see them: series that you switched off are missing, and a map shows the part that you moved to. Events are numbered, with their names below the chart. Long names below an axis are shortened, but complete in the table.
- Tables have as many columns as fit. On a dashboard they have up to 32 rows, or fewer beside another card. On the page of a question they have up to 500 rows across several pages, or fewer if long values take several lines. Values are cut after 300 characters, as on the screen. A line says what is missing. For everything, [export the rows](#export-as-csv).
- Printing waits until every card has its result. If that takes too long, you can print without them, and those cards show a note.

The layout is for A4 or Letter in portrait. Other paper sizes scale it. On very narrow paper, words and numbers in tables wrap, and nothing is lost.

Printing from the menu of the browser gives the same result but can't wait, so cards that are still loading show a note. The browser prints the page as it is while you edit a dashboard, look at the SQL or the plan of a question, or [see Plotgres as somebody else](security.md#see-plotgres-as-somebody-else).

To put a single chart into a presentation, [save it as a picture](#save-a-chart-as-a-picture).

## Filters of a dashboard

A filter is a field above the cards that sets parameters of the questions below. One date can change all of them.

To add one, choose **Edit**, then **Filters**. Plotgres suggests the parameters that have no filter yet, and you choose which ones the filter sets. If no question asks for a value yet, **Filters** links to the questions and tells you what to change: tick **Ask for this value each time** in a filter of the question, or write a [parameter](#parameters) in its SQL.

A filter has one type, and all of its parameters need the same one. If one question asks for a date and another for a date and time, change one of them or make two filters. A filter with several values fits only parameters that accept several. A filter has its own list to choose from, which it takes over from the parameter that you create it from.

A value that you choose is applied immediately. One that you type is applied when you press Enter or leave the field. If a card took more than 5 seconds, there is an **Apply** button, so that you can change several filters first. A [public link](sharing.md) always has it. **Reset** appears once there is something to reset. On a phone, the filters are a single line with the current values. Press it to change them.

An empty field uses the default of the filter. Without a default it shows **No filter**, and each question behaves as it does without the filter: it uses its own default, or `NULL`. An empty field never searches for rows without a value.

If a filter doesn't affect every card, a note below its field says so, such as **All cards except Revenue by country** or **Filters 9 of 12 cards**. Press the number to see which ones. While the filter has a value or a default, each card that it doesn't affect says **Not filtered by Country**, also in full screen, on paper and in public links. If there is no note, every question that you see on this tab has a parameter for the filter.

The note can't tell what the SQL does with the value. An optional part with two parameters, such as `[[ AND total BETWEEN {{lowest}} AND {{highest}} ]]`, is left out while one of them has no value. If only **Lowest** is set, the card shows all rows, and no note says so.

If a question loses the parameter or its type changes, its card says so as soon as the filter has a value. The other cards keep working. Open **Filters** and choose again.

The title of a card opens its question with the values of the filters.

The filter values are in the address of the page, for example `?since=2026-01-01&country=Italy`, or `?country=IT&country=DE` for several values. They survive a reload, and Back returns to the previous values. Copy the address to send someone the dashboard as you see it.

**Be careful with personal data.** Addresses stay in the browser history, and reverse proxies often log them. Avoid filtering by an email address or a name if that is a problem for you. Plotgres itself doesn't log or store the values.

<a id="earlier-versions"></a>

## Version history

If you can change a question or dashboard, **Version history** in its menu shows who saved it and when, whether it was done by a program, and what changed. **Compare** shows the differences to the current version or any other one, line by line for SQL.

**Restore** saves an earlier version again as the newest one. The version it replaces stays in the list, so you can go back. Dashboards, alerts and public links that use the question then use the restored version. Save or discard your own changes first.

Before you confirm, Plotgres lists the side effects: what is removed or stops, what doesn't come back, and who else sees or uses it. **Read this list.** For example, a public link to a single card ends if the card goes away, and returning to the newer version doesn't bring the link back. The same is true for a filter whose value is signed by another site.

Some things can't be restored, and Plotgres names them:

- A card, if its question was deleted or archived, or you can't see it.
- A reference to something that is gone, archived or hidden from you, such as a list of values or the dashboard that a link opens. The rest is restored without it.
- A built question that starts from another question that you can't see.
- A click action, if you can't see its target. The card keeps its current one.

Folders, schedules, alerts and reports aren't part of a version. You don't see versions of a question on a connection where you couldn't write such a question. Versions that you saved while something was in your personal folder stay visible only to you and administrators, even after you share it or give it away. Others see the history from the moment you shared it.

Plotgres keeps 100 earlier versions of each question and dashboard, for a year after they were replaced. Both limits are [configurable](configuration.md#all-settings).

## Results and their limits

A result stops at 10,000 rows or 50 MB, and a query is cancelled after 60 seconds. An administrator can change these limits for each connection. If a result was cut, the number of rows starts with "First" and a note says that there are more. A chart drawn from it says so too. A single row of more than 4 MB also ends a result or an export, before that row, and no setting changes that.

A question can have a limit of its own: the **Row limit** in the visual query builder, which starts at 1,000 for a list of rows, or a `LIMIT` in SQL. If the result reaches it, a note beside the number of rows says that there may be more. In a built question that you can change, press the note to go to **Row limit**, and remove the limit to get every row that the connection allows.

With a sort order, such as the ten countries with the highest sales, a limit is usually intended, so the note is short. It also appears on dashboards, in public links and on paper. Without a sort order, the database decides which rows you get, and they can differ next time, so the note is a warning: add a sort rule, or summarize the rows. Plotgres can't see a sort order inside a view or a database function.

Click the heading of a column to sort by it, again to reverse the order, and a third time to return to the order of the query. Numbers, dates and durations are sorted by value, and `NULL` comes last. The sorting is only on your screen, and exported files keep the order of the query. If the result was cut at any limit, only the rows in it are sorted, and the table says so. In a [built question](#visual-query-builder), you can then sort all rows in the database, or keep the order. With a row limit that can bring other rows, so Plotgres asks first. In SQL, write `ORDER BY`. Shift-click a heading to select the column for copying.

"Rows of an earlier query" or "Rows of earlier values" means that you changed something after the last run. Run it again.

## Tables

**Columns**, above the table of a question that you can change, opens the settings of its columns. They are saved with the question and apply wherever its table is shown: on dashboards, in public links and in reports. A question that is shown as a chart keeps them for its table.

Move a column with its arrows or by dragging, and hide it with the eye icon. A column that the query gains later appears after the one that precedes it in the query.

Press the name of a column for its other settings: heading, width, number and date format, link and colours. While the settings are open, a width that you change in the table is saved too. At other times it is only on your screen.

Colours depend on the value, and the first matching rule applies. "Is less than" and similar rules compare numbers and dates. If you enter only a day, the time is ignored. "Contains" ignores case, and "Is" doesn't.

The settings belong to the name of the column. If you rename a column in the SQL, it loses them, and a hidden column becomes visible. The visual query builder handles renames for you. Columns that share a name are a single entry, and can only be hidden together.

**Hiding a column doesn't protect its data.** Anyone who can open the question can still read it, for example in a CSV file. Visitors of public links and embedded dashboards don't receive hidden columns, unless a link needs the value. The CSV files of reports leave them out.

On dashboards and in reports, a single row with up to 6 numbers is shown as large numbers, with the same settings.

### Links in cells

| Leads to | What it does |
|---|---|
| The value is an address | A value that starts with `https://` or `http://` becomes a link. Others stay text |
| An address with values | You write the address, with columns in it: `https://example.org/orders/{{id}}`. It can also be a page of Plotgres, such as `/questions/…` |
| A dashboard | Opens another dashboard. Choose which of its filters get a value, and from which column |

A link can use any column of the row, including hidden ones, so a column can show a name and link to its ID. A link to the current dashboard stays on the open tab. With the keyboard, go to the cell and use **Open link** below the table.

You write the protocol and the host yourself. Values can only come after them and are encoded, so a value can't lead to another site.

A cell has no link if it is empty, or if a column that the link needs is `NULL`. A filter for a date gets the day of a timestamp. You can't set a filter for a period.

If the target dashboard is deleted, archived or made private, or one of the filters is deleted, the link disappears until you change it. Otherwise it would show more than you intended. Renaming the filter is fine.

Visitors of public links and embedded dashboards see only links to other sites, because they can't open anything in Plotgres.

## Charts

Open **Chart** above the result. Plotgres suggests a chart: lines over time, bars for categories, and a card for a single number. It never draws identifiers such as `customer_id`, and suggests nothing for rows that need to be summarized first, although you can still pick any type yourself.

You choose the type, the axis and the values beside the chart. In a narrower window the chart takes the full width, and **Chart settings** shows or hides the settings. Plotgres remembers whether you have them open. If only one of the two fits, the button switches between them.

| Type | What it shows |
|---|---|
| Line, area, bar | Values along an axis. Areas and bars can be stacked. Areas with values above and below zero are drawn as lines. [Bars and lines](#bars-and-lines-together-and-a-second-axis) can share a chart |
| Pie | Parts of a whole. With more than eight slices, it shows the seven largest and the sum of the others |
| Treemap | [Parts of a whole](#treemaps) as areas, on one or two levels. It has room for more parts than a pie |
| Sunburst | [Parts of parts](#sunbursts) as rings, on two to four levels |
| Scatter | A dot for each row, over numbers or dates |
| KPI card | One number, from the [first row](#one-number-from-several-rows). **Compare with** shows the change since another column |
| Map | [Places](#maps) as points, lines or areas |
| Map of regions | [Countries](#maps-of-regions) coloured by a number |
| Funnel | [How many are left](#funnels) after each step |
| Gauge | [One number](#gauges) between a lowest and a highest value |
| Histogram | [How often values occur](#histograms), in groups of equal width |
| Waterfall | [How changes add up](#waterfall-charts), step by step, to a total |
| Box plot | [How numbers spread](#box-plots): the middle half, the median and outliers |
| Sankey diagram | [How much goes from where to where](#sankey-diagrams), such as visitors from page to page |
| Pivot table | The values of one column as rows, and those of another as columns. **Shade by value** colours the cells like a heat map |
| Cohorts | [Retention](#retention-cohorts): who comes back. Only for a result that has its columns |

The table button above a chart shows the rows behind it, with the [settings of the table](#tables). A column that is hidden there stays hidden, even if the chart uses it.

- Bars are horizontal if they compare one number between categories, which leaves room for every name and exact value. They are vertical for dates, for several series, and if you set a goal or the ends or titles of the axes.
- A period that is not over yet has a dashed line or a pale bar, and a note: “593 so far in Dec 2026, which is not over yet. Nov 2026: 812”. Periods follow the time zone of the connection. In SQL questions, Plotgres recognizes them from the dates, for example if all are the start of a month and follow each other.
- If there are several rows for one point, a line jumps up and down between them. The chart tells you, and offers to group by the column that distinguishes them.
- With more than 2,000 points that don't fit on the screen, the line shows averages of neighbouring points. A note says so and suggests summarizing them, for example by week. Other lines in the same chart keep their peaks.
- Long names are cut. Point at one, touch it or reach it with Tab to read it in full. For names below an axis, look at the table.
- A single line over time shows its latest value above it, which is the one with the latest date up to now, as [for alerts](#the-row-that-counts). Pointing at a line or bars over time also shows the change since the previous point.
- Months without rows leave no gap: a line goes straight across them, and bars move together. The chart says how many are missing, unless a limit could be the reason. **Show every month, even without rows** in the query builder adds them.
- If a new result lacks the columns of the chart, it opens as a table. The chart settings stay and say what is missing. **Suggest a new chart** starts over with the columns that are there.

### One number from several rows

A KPI card and a gauge show the first row of the result. If there are more rows, a note says which one it is: “Jul 2024, the oldest of 24 months”. The note also appears on dashboards, on paper and in reports. Visitors of a [shared page](sharing.md) only read “The oldest of several values”. Small cards have a shorter note, such as “Oldest: Jul 2024” or “Oldest”. Point at it or press it to read all of it.

To show something else, choose one of these above the result while you edit the question:

- **Show the latest** sorts the question with the newest first. In SQL, sort it with `ORDER BY month DESC`.
- **Show as a line** draws every row. Without dates, it is **Show as bars**.

Plotgres never changes this by itself, because others may already rely on the number. An [alert](#the-row-that-counts) can compare the latest row, whichever comes first.

### Save a chart as a picture

Point at a chart and press **Save as a picture** beside the table button. You get a PNG, 1,920 pixels wide, with the title and notes of the chart, in light or dark colours as on your screen. Tables, pivot tables and cohorts can't be saved as pictures: [print them](#print-or-save-as-pdf) or export the rows.

On a phone, the button is only on the page of the question. If the server for the [streets below a map](configuration.md#maps) doesn't allow copies, the picture shows coastlines and borders instead.

### Maps

Plotgres suggests a map if the result has:

- a PostGIS column of the type `geometry` or `geography`, with points, lines or areas
- two numeric columns called `latitude` and `longitude`, or `lat` and `lng`, also with a prefix such as `store_lat` and `store_lng`. This doesn't need PostGIS
- GeoJSON in a `jsonb`, `json` or `text` column

A text column with encoded polylines, as many route planners return them, works too. Plotgres suggests it if the column has a name such as `polyline` or `route`. Otherwise choose it under **Places**. The lines need five decimals, which is the usual format.

```sql
SELECT name, kind, revenue, place FROM stores
```

- **Colour by** gives each name a colour. If there are more than eight names, the others share a grey. Numbers get a scale of five blues with about as many places in each, labelled with the name of the column. Numbers that identify something, such as a year, are treated as names.
- **Size by** scales the area of a point, or the width of a line, by a number.
- **Shown for a place** sets the columns that people read when they click a place. Visitors of a [public link](sharing.md) get these columns and no others.

The mouse wheel zooms after you click the map. Before that, it scrolls the page. On a phone, move the map with two fingers. With the keyboard, go to the map with Tab, move it with the arrow keys, and zoom with plus and minus. The arrow button goes through the places one by one, and the table button shows all rows, with places in words.

A note below the map says what is missing: rows without a place, places outside the Earth, and anything above the limits of 20,000 places and 300,000 points. If a row has several points, each counts as a place. Shapes with more than 200 points are simplified. You can't see the difference while the whole shape is on the screen, but small bends are missing if you zoom in further.

PostGIS converts every place to longitude and latitude from any reference system. A place without a reference system isn't drawn. Set it in the query, for example `ST_SetSRID(place, 28992)`.

If the map says that places weren't converted, a table shows “Place that was not converted” for them. All rows are still there. Usually the database user of the connection lacks a permission, which the owner of the database can grant. If PostGIS is in the schema `public`:

```sql
GRANT USAGE ON SCHEMA public TO plotgres_reader;
GRANT SELECT ON public.spatial_ref_sys TO plotgres_reader;
```

Other possible causes are:

- The search path of this user has another schema before `pg_catalog`.
- The table `spatial_ref_sys` doesn't have the reference system.
- One of the places is far outside the area of its reference system. PostGIS then fails for all of them, and if that happens after the first 2 MiB of a result, the query fails. Leave such places out, or return them with `ST_AsEWKT(place)`.

Tables and report emails show places in words, such as “52.37° N, 4.9° E”. The files attached to a report contain GeoJSON, with large shapes simplified. An exported file has what PostgreSQL writes. For something readable there, use `ST_AsText(place)` or `ST_AsGeoJSON(place)` in the query.

The background has coastlines and borders, but no cities. An administrator can add [a map with streets](configuration.md#maps).

### Maps of regions

**Regions** colours countries by a number. The column under **Countries** says which country a row belongs to:

```sql
SELECT country, count(*) AS orders FROM customers JOIN orders ON customer_id = customers.id GROUP BY country
```

- You can use ISO 3166 codes or names: `DE`, `DEU`, `276`, `Germany`, `Deutschland` or `Allemagne`. Names work in English, Czech, Danish, Dutch, Finnish, French, German, Italian, Norwegian, Polish, Portuguese, Spanish, Swedish and Turkish. Case and accents don't matter.
- Values that aren't recognized as a country are listed below the map, with their number of rows. If there are more than ten, open **Show the other … names that are not countries** for the rest.
- Ambiguous names are listed there too. For *Congo* or *Korea*, write `Congo-Kinshasa` or `South Korea`, or use the code. *England* is only part of a country, and *America* has many.
- There are five shades from the lowest to the highest numbers, with about as many countries in each. The legend shows the range of each shade, and grey means no number. Point at a country, or go through them with the arrow button, to read its number. On paper, the 60 largest numbers are below the map.
- Several rows for one country are added up. **Combine rows** can take the average, the smallest or the largest instead. `DE` and `Germany` are the same country.
- Small countries such as Malta also have a point.

Only countries have shapes. For states, provinces or cities, use a [map](#maps) with places from your database.

The shapes come with Plotgres and aren't loaded from another server. They are from [Natural Earth](https://www.naturalearthdata.com), version 5.1.1, scale 1:50 million, with fewer points. Natural Earth draws borders by who controls an area in practice, and some of them are disputed. Plotgres uses them unchanged and takes no position. Some places that have a country code of their own belong to another country there, such as Réunion to France.

### Funnels

A funnel shows how many are left after each step, for example from a visit to a purchase. It needs a column with the names of the **steps** and one with a number:

```sql
SELECT step, people FROM (
  SELECT 1 AS place, 'Visited' AS step, count(DISTINCT visitor) AS people FROM events
  UNION ALL SELECT 2, 'Filled a basket', count(DISTINCT visitor) FROM events WHERE name = 'basket'
  UNION ALL SELECT 3, 'Paid', count(DISTINCT visitor) FROM events WHERE name = 'paid'
) AS steps ORDER BY place
```

The steps appear in the order of the rows, so sort the question. Each step shows its share of the first step and of the previous one. If a step has more than the one before it, a note says so.

Plotgres only draws the numbers. Whether someone who paid also had to fill a basket is up to your query. A funnel shows up to 100 steps, and no numbers below zero.

### Gauges

A gauge shows one number, from the [first row](#one-number-from-several-rows), between a **lowest** and a **highest** value.

- **Ranges** divide the gauge, for example into *Too low*, *Fair* and *Good*. Each has a start, a name and a colour, and ends where the next one starts. A number exactly at a start belongs to the range that begins there. The name of the current range is written below the number.
- **Goal** is a line across the gauge, either fixed or from a column of the result.

Without a lowest value, the gauge begins at zero, or lower if the number is negative. Without a highest value, it ends at a round number that depends on the current number and lies above the start of the last range. Set both if you want to compare a gauge over time. A number outside the gauge stops at its end, and a note says so.

### Treemaps

A treemap shows what a total is made of, for example revenue by category and product. Each value is a rectangle, and larger values get larger areas. Choose the column with the names under **Areas**. **Split by** is optional and divides each area again, so that every category becomes a block with its products in it.

Rows with the same names are added up. Only values above zero have an area, so rows with zero, a negative value or no value are left out. A note below the chart tells you about both.

Point at an area to see its value and its share of the total and of its block. Areas that are too small for their name are left blank. On a phone, use the table button to see every name and value.

A treemap shows up to 30 areas, or 8 blocks with 20 parts each. Beyond that, and for anything below 0.2% of the total, it adds up the smallest ones as "Other", which you can click like any other area. The seven largest are always shown. With a single level, only those seven have a colour of their own, and the rest are grey.

### Sunbursts

A sunburst shows how a total divides over several levels, for example visits by continent, country and device. The **First ring** is in the middle, and each part of it is divided further by the **Second ring** around it. You can add a third and a fourth ring. For a single ring, use a pie.

The total is in the middle, and the legend lists the parts of the first ring with their values and shares. Point at an arc to see its value and its share of the total and of the part it belongs to. An arc has its name written on it if there is room.

Values are added up and left out as in a [treemap](#treemaps). The first ring has up to 8 parts, and each part has up to 12 in the next ring. Beyond that, and for anything below 0.5% of the total, the smallest ones become "Other". The seven largest are always shown.

### Sankey diagrams

A Sankey diagram shows how much flows from one name to another, for example how visitors move through a site or which budget pays for what. The question returns one row for each flow. Under **From** you choose the column with the name where it starts, under **To** the one where it ends, and under **Value** how large it is. If a name appears in both columns, the diagram has several steps:

```sql
SELECT channel AS source, category AS target, sum(total) AS revenue FROM sales GROUP BY 1, 2
UNION ALL
SELECT category, product, sum(total) FROM sales GROUP BY 1, 2
```

The height of a name is what comes in or what goes out, whichever is more. Point at a flow to see its value and its share of the name where it starts. With the keyboard, up and down go through the names, and left and right follow their flows. On a phone, in a small card, or when there are too many steps for the width, you get a list of the flows with the largest first.

Several rows for the same flow are added up. Rows that cannot be drawn, because their value is missing, zero or negative or because they start and end at the same name, are counted in a note below the diagram. Flows that lead back to an earlier name are drawn as dashed lines around the bottom.

A diagram has room for 60 names and 200 flows. Beyond that, small names at the start or the end are grouped as "Other". Small names in the middle and the smallest flows are left out, and a note says how many there are and what they add up to.

<a id="sankey-diagrams-from-redash"></a>Redash builds the diagram from a query with one column for each step, `stage1`, `stage2` and so on, and a `value`. For a Sankey diagram here, turn each pair of neighbouring steps into rows. The numbers in front keep a page that people visit in two different steps apart:

```sql
WITH paths AS (
  SELECT stage1, stage2, stage3, value FROM visits
)
SELECT '1. ' || stage1 AS source, '2. ' || coalesce(stage2, 'Exit') AS target, sum(value) AS value FROM paths GROUP BY 1, 2
UNION ALL
SELECT '2. ' || stage2, '3. ' || coalesce(stage3, 'Exit'), sum(value) FROM paths WHERE stage2 IS NOT NULL GROUP BY 1, 2
```

### Histograms

A histogram shows how often values occur, for example how many orders were worth 10 to 20 euros. In the query builder, choose [Distribution (histogram)](#distribution-histogram).

A value on the border between two groups belongs to the upper one, so 20 is counted in "20 to 30". Group widths are always round numbers, which is why asking for 30 groups can give you 25. If some rows have no value (or `NaN` or infinity), a note below the chart says how many.

A single value far away from the rest makes every group very wide. Filter it out, or set a smaller width. A chart can have up to 500 groups, counting the empty ones in between.

In a SQL query you do the counting yourself and return the columns `bin_from`, `bin_to` and `value_count`, with one row per group. Empty groups can be left out. This query uses a width of 10:

```sql
SELECT floor(total / 10.0) * 10 AS bin_from, floor(total / 10.0) * 10 + 10 AS bin_to, count(*) AS value_count
FROM orders GROUP BY 1, 2 ORDER BY 1
```

Plotgres won't build a histogram from a plain list of values, because the row limit could cut the list off and the chart would be wrong without looking wrong.

### Waterfall charts

A waterfall chart shows how a series of increases and decreases leads to a total, such as from sales through refunds and costs to profit. Each bar starts where the previous one ended. You need one column with the names of the steps and one with the changes, where decreases are negative:

```sql
SELECT step, amount FROM (
  SELECT 1 AS place, 'Sales' AS step, sum(total) AS amount FROM orders
  UNION ALL SELECT 2, 'Refunds', -sum(amount) FROM refunds
  UNION ALL SELECT 3, 'Costs', -sum(amount) FROM costs
) AS steps ORDER BY place
```

The steps appear in the order of the rows, so sort the query the way you want to read it. Don't add a row for the total, because Plotgres calculates it and draws it as the last bar. You can turn that off with **Total at the end** in the chart settings.

Point at a bar, or use the arrow keys, to see the change together with the running total after it. Decreases are striped, so you can also tell them apart in black and white. The change is written above a bar if there is enough room.

A step without a value (or with `NaN` or infinity) gets no bar and doesn't affect the total. If the row limit may have cut off some steps, the chart leaves the total out, since it would only be the sum of the rows you see.

### Box plots

A box plot shows how numbers spread in each group. Without SQL, choose [Distribution (box plot)](#distribution-box-plot) in the question.

- The box covers the middle half of the values, from the first to the third quartile.
- The line in the box is the median.
- The whiskers end at the last value within one and a half box lengths of the box.
- Values further away are outliers and drawn as dots. Each group shows up to 100, the most distant ones first, and a note says how many more there are.

The numbers are also written below each box, with the number of values. A chart draws up to 60 boxes. If a few outliers squash the boxes, set the ends of the scale, and the chart says what is beyond them.

PostgreSQL does the calculation, so your browser doesn't have to load all the rows. Quartiles between two values are interpolated, as `percentile_cont` does. Empty values, `NaN` and infinity don't count, and aren't in the rows behind a box either.

In SQL, return these columns, plus one with the names of the boxes if there are several: `low`, `q1`, `median`, `q3`, `high`, `outliers` (an array of numbers), `outlier_count` and `value_count`. The easiest way is to build the question without SQL and choose **Continue in SQL**. Or put your query into the first lines of this one:

```sql
WITH numbers AS (
  SELECT country AS part, total::double precision AS value FROM orders JOIN customers ON customers.id = customer_id WHERE total IS NOT NULL
), quartiles AS (
  SELECT part, count(*) AS value_count, percentile_cont(ARRAY[0.25, 0.5, 0.75]) WITHIN GROUP (ORDER BY value) AS q
  FROM numbers GROUP BY part
), boxes AS (
  SELECT *, q[1] - 1.5 * (q[3] - q[1]) AS least, q[3] + 1.5 * (q[3] - q[1]) AS most FROM quartiles
)
SELECT numbers.part AS country,
  least(min(value) FILTER (WHERE value >= least), q[1]) AS low, q[1] AS q1, q[2] AS median, q[3] AS q3,
  greatest(max(value) FILTER (WHERE value <= most), q[3]) AS high,
  coalesce(array_agg(value ORDER BY value) FILTER (WHERE value < least OR value > most), '{}') AS outliers,
  count(*) FILTER (WHERE value < least OR value > most) AS outlier_count, value_count
FROM numbers JOIN boxes ON numbers.part IS NOT DISTINCT FROM boxes.part -- Also those without a country.
GROUP BY numbers.part, q, least, most, value_count ORDER BY numbers.part
```

### Group by a column

**Group by** draws a line, or bars, for each value of a column. This query needs nothing else:

```sql
SELECT date_trunc('month', ordered_at)::date AS month, country, count(*) AS orders
FROM orders GROUP BY month, country ORDER BY month
```

- If several rows have the same month and country, a chart asks how to combine them: the sum, the average, the smallest or the largest. A pivot table adds them up unless you change that. A note below says how many values were combined.
- With more than eight groups, a stack shows the seven largest and the sum of the others, so its height is correct. If some of the others are below zero, those get a separate sum. A scatter chart shows the others in grey. Other charts show only the eight largest and say so.
- A name keeps its colour after a refresh, and usually across charts. If two names in a chart would get the same colour, one of them gets another. If you draw several columns instead, they take the colours in order, blue first, and you can choose others.
- Names are in the order of the query. If the groups have them in different orders, dates and numbers are sorted upwards, or downwards if the query does that.
- If a group has no row for a place, its line has a gap. It isn't drawn as zero, because the query doesn't say that it is zero.

### Bars and lines together, and a second axis

If a bar chart has several values, **Lines and second axis** draws some of them as lines over the bars. Line and area charts have **Second axis** in the same place.

Use the right axis for a different unit, such as a percentage beside euros. It has its own title and number format, and the legend shows which series belong to it. If there are lines on both axes, those on the right are dotted.

Two axes can mislead. Where two lines cross, or which one is steeper, depends only on the scales. Both axes therefore have zero at the same height, and the settings tell you if both have the same unit, in which case one axis is better. To compare how two things change, put two charts below each other.

In a bar chart, only lines can use the right axis. With **Group by**, there is a single axis, and all groups are drawn the same way.

### Goals and limits

**Goals and limits** adds up to four named dashed lines. Each has either a fixed number or a column of the result, for goals that change from month to month:

```sql
SELECT month, revenue, target FROM revenue_with_targets ORDER BY month
```

- The axis always extends far enough to show a goal, even if you fixed its ends.
- The table of the chart has a column for each goal, and report emails include the number.
- With groups, all rows of a place need the same goal. Where they differ, the goal is left out, and a note says so.
- A new alert offers the goals of the chart as its limits. It copies the number, so changing the goal later doesn't change the alert.

<a id="events"></a>

### Event markers

**Event markers** (annotations) show what happened on a day, such as a release, a new price or a campaign. They appear as thin dotted lines on every chart with dates or times on its horizontal axis. To read one, point at the mark at the top of the line, press it, or reach it with Tab and the arrow keys. Events close to each other share a line, and its mark shows how many there are. Pressing below the mark is a normal click on the chart, which [drills down](#drill-down).

Editors and administrators create events under **Event markers**, with a name, a day and optionally a time and a description. An event without a time covers the whole day, in every time zone. Everyone can read the list.

The folder decides where an event appears. An event is shown on the charts of questions and dashboards in the same folder and in the folders inside it. An event in the top folder is on every chart. Everyone sees events in team folders. An event in your personal folder is visible only to you, and appears on every chart that you look at.

#### Events from a question

If your database already has a table of releases, for example, press **From a question** and choose the columns with the time and the name:

```sql
SELECT released_at, 'Version ' || version AS name FROM releases ORDER BY released_at DESC
```

- The question runs with the access of the person who looks at a chart. People without access don't learn that there are such events.
- It runs once per dashboard, however many charts there are, with the defaults of its parameters.
- The first 500 rows are used, or fewer if the rows are very long, so sort the newest first. A note says if there are more, or if rows have no name or date.
- If the question is archived, its events disappear until someone restores it. A note on the charts and under **Event markers** says so.

#### Events from a program

A deployment script can send events, for example. Press **From a program** and then **New address**. The address has a name, such as Deployments, which everyone sees beside its events, and belongs to one team folder. Its secret is shown once:

```sh
curl --fail-with-body --header "Authorization: Bearer $PLOTGRES_EVENTS" \
  --json '{"name": "Release 2.4", "id": "release-2.4", "description": "With a new checkout"}' \
  https://plotgres.example.com/api/incoming-events
```

In GitHub Actions, store the secret as `PLOTGRES_EVENTS` in the secrets of the repository, and add a step after the deployment:

```yaml
- name: Tell Plotgres
  env:
    PLOTGRES_EVENTS: ${{ secrets.PLOTGRES_EVENTS }}
  run: |
    jq --null-input --arg name "$GITHUB_REPOSITORY $GITHUB_REF_NAME" --arg id "$GITHUB_REPOSITORY $GITHUB_RUN_ID" '{name: $name, id: $id}' |
      curl --fail-with-body --silent --show-error --max-time 10 --retry 3 --retry-max-time 60 \
        --header "Authorization: Bearer $PLOTGRES_EVENTS" --json @- \
        https://plotgres.example.com/api/incoming-events
```

The runner has to be able to reach your server. Each run of the workflow is one event, even if you run it again, and its name contains the branch or tag. Add `continue-on-error: true` to the step if a problem here shouldn't fail the deployment.

| Field | |
|---|---|
| `name` | What happened, at most 200 characters |
| `description` | Optional, at most 2,000 characters |
| `day` or `at` | Optional. A whole day, such as `2026-03-12`, or a time with its offset, such as `2026-03-12T09:30:00+01:00`. The default is now |
| `id` | Optional. Your own identifier for the event, at most 200 characters. Sending the same `id` again updates the event instead of creating another one. Fields that you leave out keep their value |

- The secret only allows a program to add events to this folder and change its own. It can't read anything, and the response is empty.
- If your program can't send a header, put the secret at the end of the address: `https://plotgres.example.com/api/incoming-events/plotgres_evt_…`. It still has to send this JSON. Addresses end up in logs, so read [what your proxy may log](security.md#addresses-for-events).
- The address stops working if its folder is deleted, or if the person who made it is deactivated or can no longer create events. The list says so, and the program gets the status 401, as with a wrong secret.
- **New secret**, in the menu of the address, replaces the old one immediately. **Revoke** ends the address and can delete the events it sent. Administrators can see and revoke everyone's addresses.
- One person can have 20 addresses. An address can send at most 100 new events in 24 hours, and keeps the latest 500.
- You can edit such an event, but the program overwrites your change if it sends the same `id` again. If you move the event to another folder, the program no longer changes it.
- Visitors see such an event only if [someone selected it](sharing.md#make-a-public-link). If the program changes it afterwards, it is hidden from them until someone selects it again.

#### Where events appear

In a chart by month, an event is drawn at its month, because the point or bar stands for all of it. In a chart with exact times, it is at its own time, in the time zone of the connection.

To hide events, turn off **Event markers** in the settings of a chart, or for a whole dashboard under **Name and refresh** while you edit it. Charts show the latest 1,000 events written by people and the latest 2,000 from programs.

Events are only on charts, including [printed ones](#print-or-save-as-pdf). Tables, pivot tables, maps, exported files, reports and alerts have none. Visitors of a public link see none [unless you select them](sharing.md#make-a-public-link).

### Totals and incomplete results

Sums, averages and totals are exact, even for numbers with more digits than a browser can normally calculate with. The total of averages is the average of all rows. An average has up to four more digits than the values, unless you set **Decimals**.

If the result was cut at a limit, [a note says so](#results-and-their-limits). Combined values can then be incomplete, and a pivot table shows no totals. Group in the query to get fewer rows.

### Settings

You can switch between chart types without losing settings. What one type can't show, such as goals on a map or several values in a pie, comes back with the next type that can, until you leave the question.

Less common settings are folded away: the legend, values in the chart, names and colours, axis titles and ends, and number and date formats.

- **Short** writes 1,200,000 as 1.2M. **Percent** writes 0.5 as 50%. If your values are already percentages, enter `%` under **After** instead.
- **Lowest** and **Highest** fix the ends of the left vertical axis. Bars and areas always include zero. A note says how many values are outside.
- Dates can be shown as months or years only. If different dates would then look the same, they are written in full, and a note says so.

If there is a right axis too, it follows the ends that you fix on the left, so that zero and the grid lines match. An end that you fixed shows its number only if there is room beside the next grid line. If the ends leave out zero, or leave no room for the values of the right axis, each axis gets its own scale.

By default, numbers and dates follow the language of the browser, so two people can see the same chart formatted differently. In tables, numbers follow it too, and everything else is the text from PostgreSQL. The exception is what the visual query builder creates: `ordered_at_month` gets the heading “Month of ordered at”, and a month is written “Jan 2025”. Charts, alerts and reports use the same names. Copies, exports and alert conditions keep the real column name and the full date. Point at a heading or open a cell to see them.

<a id="go-deeper-with-a-click"></a>

## Drill-down

*Press a part of a chart to look closer.*

Click a bar, a point, a slice or a cell to explore it further. What happens depends on the card, and editors of the dashboard can change it.

<a id="next-steps"></a>

### The drill-down menu

In questions made without SQL, a click opens a menu. You need the access level **Explore** on the connection, so viewers don't have it. The menu is on dashboards and on the page of a question.

- **Show the rows behind it** lists the table rows that the number is made of, with all of their columns. You see up to 1,000, the newest first if the question has a date. The exported files have more, up to the [export limit](#export-as-csv).
- **What changed?** compares a period with [the one before](#what-changed).
- **Show by** splits a period: a year into months, a month into days, a day into hours.
- **Split by** shows the same rows by another column. Plotgres offers up to three that probably have few different values, and none that a filter already keeps at a single value.
- **Only**, for example "Only Italy", keeps the question and limits it to one of its groups, if it has several.

**Show by**, **Split by** and **Only** open a new, unsaved question with ordinary filters that you can change. Your current filter values become its defaults. The value that you clicked is in the SQL shown in [your recent queries](#your-recent-queries) and in the activity log, as with a filter that you set by hand. **Show the rows behind it** leaves the value out of both. Back returns to the dashboard. The chart keeps the events of the dashboard until you save the question. After that, those of its own folder apply.

The rows are exactly those of the part that you clicked. A missing value is different from an empty text, months begin in the time zone of the connection, and "Other" contains the rows of all its groups. Each row counts once, even if a column with several values contains the value twice. For a running total or a share, you get the rows of that month only.

You see the rows as they are now. If the number comes from a [schedule](#schedules), or the data has changed since, there can be more or fewer. For a stored result, the list says so.

If the result was cut at a limit, a bar that combines several rows contains only those that arrived, and so does the list behind it. If Plotgres can't tell what belongs to a bar, the menu says so. Choose a single row in the table instead.

In a table, press a cell and then **Drill down** below the table. If the question lists rows, you can only get the rows with the same value. On a map, press a place and then **Drill down** in its details.

### What changed?

This shows which groups account for the difference between two periods. Press a period in a chart over time and choose **What changed?**. If you press June, for example, Plotgres compares it with May and lists the countries, channels or other groups that the difference comes from.

Plotgres tries up to four columns that probably have few different values, one after another, and puts the one that explains the most first. You can choose any other column under **Compare by**, and another period under **Compare with**. If it finds no such column, you see both numbers and choose the column yourself.

The parts add up to the whole change. The eight largest have their own line, the others share one, and the last line is the total. Press a number to see its rows. **Show all periods by** opens the question over time, split by that column.

The result shows where the change is. It doesn't explain the cause.

If a period is not over yet, it is marked, and only its days up to today are compared with the same number of days of the other period. If the other period is shorter, such as February, both use its number of days. For two complete months, the page says if one is longer. All filters apply to both periods. A filter on the same date, such as the last 30 days, can cut one of them off, and the page tells you.

**What changed?** is available for counts and sums in questions made without SQL, and needs the access level **Explore**. Averages, shares, running totals and distinct counts don't have it, because their parts don't add up to the total. Retention questions and questions that make a group for each value of an array don't have it either.

### Choose what a click does

While you edit a dashboard, choose **What a click does** in the menu of a card.

| | What happens |
|---|---|
| **Offer drill-down** | Opens the menu described above. This is the default. For a question in SQL, it is called **Nothing** |
| **Filter this dashboard** | Sets the filters that you choose. The same click again clears them, and so does Back |
| **Open a dashboard** | Opens it with its filters set from the values that you choose |
| **Open a question** | Opens it with its parameters set in the same way |
| **Show the rows behind it** | Shows them at once, without the menu. Only for questions made without SQL |
| **Nothing** | |

- Choose a column for each filter, as for a [link in a cell](#links-in-cells). The filters of the current dashboard aren't passed to the other page.
- For a period, such as a month in a chart, use a filter that takes a period. It gets all days of the month. In SQL, you have to say whether 1 July stands for a day or a month. A filter for a date gets the first day.
- Clicking "Other" needs a filter with several values, and works for up to 100 of them.
- Clicking a missing value or an empty text does nothing, because a filter can't search for it. The page says so.
- If the filter, the column or the target is gone, a click does nothing until you choose again. If the target is in the archive, it works again once someone restores it.
- Only people who can open the target can go there. If it is in your personal folder, move it to a team folder first.

For questions in SQL, Plotgres doesn't guess which rows are behind a value, because a wrong guess would look right. Create a question that lists the rows, with a parameter for the value, and let a click open it. You can also use this to show rows to viewers, with only the columns meant for them.

### Where a click does something

| | What you press |
|---|---|
| Lines and areas | Anywhere. The nearest point of the nearest line counts |
| Bars, slices, dots | The bar, the slice or the dot. The space above a single bar or a stack works too |
| Lines over bars, a second axis | The bar or the line. Each belongs to its own column |
| Pivot table | A cell. Totals and headings do nothing |
| Cohorts | Nothing yet |
| KPI card, gauge and large numbers | The number |
| Funnel, box plot, histogram, waterfall | A step, a box or a bar. The total of a waterfall does nothing |
| Treemap | An area, or the heading of a block for everything in it |
| Sunburst | An arc, or a line of the legend |
| Sankey diagram | A flow. A name too, if all its flows go in the same direction |
| Table | A cell. If you chose one of the actions above, one press is enough. A link in a cell comes first |
| Map, map of regions | The button in the details of a place |

Clicking a goal or the legend doesn't start any of these actions. They are also off in full screen and while you edit the dashboard.

With the keyboard, go to a chart with Tab. The arrow keys move through its parts and announce each one, and Enter does what a click does. In a treemap or a sunburst, down goes into a part and up goes back out. The events of a chart are the next stop of Tab. In a table, Enter runs the action, and the space bar opens the cell. On a phone, the menu opens at the bottom of the screen.

Visitors of a [public link](sharing.md) or an embedded dashboard can only filter the page that they see.

## Schedules

A schedule runs a question regularly and stores its result, so everyone who can open the question sees it at once, including on dashboards. Open a saved question that you can edit and choose **Schedule** in its menu. It can run every few minutes, every hour, every day, on chosen days or every month, at a time in a time zone.

Above the result you see how old it is, such as "From 07:00 today", and when the question runs next. **Run now** updates the result for everyone. On a dashboard, each card with a schedule shows the time of its result and has a button to update it. **Live** means that the card has just run.

**Old** means that a newer result is overdue. The last run failed or is late, and the earlier result stays. If you own the schedule or can edit the question, you see the reason. A run that fails because of the query is tried again at the next regular time.

- Only the default values of the parameters are used. With other values, including those from a [dashboard filter](#filters-of-a-dashboard), the question runs live.
- A period such as "last 7 days" means different days tomorrow, so the stored result is no longer used then. The question runs for the first person who opens it, and that result is stored for everyone else. For a heavy question, choose a time soon after midnight.
- Changing the SQL, a default or the connection deletes the stored result. Changing the name or the chart doesn't.
- A result that is too large isn't stored. Return fewer rows, for example by summarizing them.
- The schedule runs with the current access of its owner, who is the last person to save it. If you lose access to the connection, it fails. If you are deactivated, it is paused until an administrator gives it to someone else.
- Connections that tell the database who runs a query can't have schedules.

Administrators see all schedules under **Activity**, with their runs and failures. On some hosts, Plotgres [runs schedules only when something calls it](configuration.md#due-work), and the form for a schedule tells you so. They can pause one, restart it or give it to someone else. An editor can still remove a paused schedule and make a new one. To forbid schedules for a connection, choose **Do not store results** in its settings.

## Alerts

An alert runs a question at set times and sends a message when its result needs attention. Anyone who can open a saved question can create one with the bell on its page. On a phone, **Alerts** can be in the menu. **Alerts** in the navigation lists all of yours, and **New alert** there asks for the question first.

Choose a condition. [Alerts from a query](guides/postgresql-alerts.md) has examples to start from:

| Condition | It is met when |
|---|---|
| A number is above, below or outside of a range | the value of a column in [the row that you choose](#the-row-that-counts) is beyond the limit. A value equal to the limit is still normal |
| The question returns rows | there is at least one, for example in a question for failed orders |
| The question returns no rows | there is none, for example in a question for today's backups |
| The question fails | PostgreSQL returns an error for the query, the query takes longer than the connection allows, or the database can't be reached |

**Try it** runs the question now and shows what the alert would find, including the row it read: `593 on Dec 2026`. Nothing is sent. The form offers the columns of the last result. If there is none, the question runs once to find them.

Plotgres suggests a name from the question and the condition. It is only used if you press **Use this name**, because every message contains the name.

### The row that counts

If the result is a time series, a new alert reads the row with the **latest** date, wherever it is. For anything else, such as a list of servers with the time each was last seen, it reads the **first row** in the order of the question. You can always choose the other option, or a different date column.

A time series is a result with periods from the visual query builder, a chart over dates, or dates in order with only numbers, money and durations beside them. If there is a text or a boolean beside the dates, it could be a list, so a new alert reads the first row. If that is the oldest row by a date column and there is a later one, the form tells you, and **Try it** shows its date. Choose the latest row or sort the question. If it really is a list, **Keep the first row** dismisses the note.

The latest date means the latest one up to now. Future dates, for example from a forecast, or a calendar that runs to the end of the month, don't count. A period that has started counts even if it is not over yet. Charts and reports use the same rule.

An alert on a number **below** a limit can therefore be met at the start of each month, when little has happened yet. If you don't want that, filter out the current month in the question. The value says “not over yet” in this case, also for SQL questions whose periods Plotgres [recognizes](#charts).

For alerts and reports, "now" is the clock of the data server when the query starts. A time less than a minute ahead still counts, in case the program that writes the rows has a slightly fast clock. Times without seconds, such as the start of the next hour or day, are the exception. Watch out for two things:

- A `timestamp without time zone` column is read in the time zone of the connection. If the times are in UTC and the connection is west of it, the newest hours seem to be in the future, and the alert reads an older row. Set the time zone of the connection to UTC, or convert the column: `at AT TIME ZONE 'UTC'`.
- Charts use the clock of the browser. If it is wrong, a chart can show a different latest value than the alert.

Rows whose date is `NULL` don't count. The exception is a result with a single row, such as a count that found nothing, which is read anyway.

If Plotgres can't determine the latest row, the check fails and says why:

- Several rows have the latest date, with different numbers. Return one row per date, or add a filter.
- A date is `infinity`, which often means “still valid”.
- Every date is in the future.
- Rows are missing, because the result reached the limit of the connection or the question. The check still works if the question sorts by that date first, newest first. In SQL, use the name of the result column, as in `ORDER BY day DESC`. Plotgres doesn't recognize it with the table in front, as in `ORDER BY o.day DESC`.

Plotgres detects a limit only at the end of the SQL. A limit inside a subquery, as in `FROM (SELECT … ORDER BY day LIMIT 100)`, is treated as part of what you ask for.

Alerts created in version 0.2.0 or earlier still read the first row. If that was the oldest row at the last check, the list and the form say so. **Check the latest row** changes the alert, and **Keep the first row** dismisses the note.

<a id="what-else-to-know"></a>

### Failed checks, messages and access

If Plotgres can't tell whether the condition is met, the check counts as failed, never as normal. This happens if:

- the value is `NULL` or a text. Use `coalesce(…, 0)` in the query if `NULL` means zero, and `::numeric` for numbers stored as text
- the row or the column doesn't exist
- the question fails, unless the condition of the alert is **The question fails**
- the query didn't run because of Plotgres, for example because of its limits, a parameter without a default, or a [built question](#visual-query-builder) whose columns are gone. This doesn't meet the condition **The question fails**

Messages can go to email addresses, which needs [a mail server](configuration.md#email), and to the [Slack channels](configuration.md#slack), [Microsoft Teams channels](configuration.md#microsoft-teams) and [webhooks](configuration.md#webhooks) that an administrator allows. Without recipients, the alert only shows its state in the list.

You choose whether recipients get a message once when the condition is met, at every check, or again after a pause. They also get one when the check fails, and one when everything is back to normal. A recipient that you add while the condition is met gets a message at the next check. If a message can't be sent, Plotgres tries again at a later check that still needs attention, at most once a day.

All your alerts together can send 200 messages in 24 hours. Messages above that aren't sent. The alert and its history say so, and recipients are told as soon as the limit allows it again.

**Recipients may not have access to Plotgres.** A message always contains the name of the alert, your name and a link, so keep confidential details out of the name. The name of the question, the condition, and the value with the date of its row are only included if you tick them under **What messages say besides the name**. A name from **Use this name** contains the question and the condition.

**Mute** stops the messages until a time that you choose, while the checks continue. If the condition is still met afterwards, recipients are told then. **Pause** stops the checks too.

The history shows each check, its value with the date of the row, and whether the messages were sent. If someone cancels the query of a check, that check is ignored: no one is told, and the state stays the same. Changing the condition starts over, and earlier findings no longer count.

As with [schedules](#schedules), the question runs with your current access and the default values of its parameters. If you lose access, the checks fail and nothing is sent any more. If you are deactivated, the alert is paused until an administrator gives it to someone else.

Connections that tell the database who runs a query can't have alerts. If an administrator doesn't allow stored results for a connection, messages and the history contain no values. If a question moves to another connection, earlier values keep the rules of the old one.

Only you and administrators see your alerts. Administrators see everyone's under **Alerts**, and can pause or delete one or give it to someone else, in which case the recipients stay.

## Reports

A report sends a dashboard to people regularly by email, Slack, Microsoft Teams or webhook. Anyone who can open a dashboard can create one with the envelope on its page. On a phone, **Reports** is in the menu. **Reports** in the navigation lists all of yours, and **New report** there asks for the dashboard first. [SQL reports by email](guides/sql-reports-by-email.md) has advice on making a useful one.

- **Filters**: a new report starts with the values on your screen. An empty field uses the default of the dashboard on the day of the report. If a filter with a value is later removed from the dashboard, nothing is sent until you save the report again.
- **Schedule**: every hour, every day, on chosen days or every month, at a time in a time zone.
- **Recipients**: up to 10. Email addresses need [a mail server](configuration.md#email), and an administrator allows the [Slack channels](configuration.md#slack), [Microsoft Teams channels](configuration.md#microsoft-teams) and [webhooks](configuration.md#webhooks). **Add me** and **Add a person** fill in the addresses of people with an account. Viewers can only add themselves this way, and type any other address. Each recipient gets a separate message.

Recipients see everything in the report, even if they have no access to Plotgres. **Preview** shows the email before you save, and **Send a test to me** sends it to your own address.

### What is in an email

| Card | In the email |
|---|---|
| A KPI card, or a single row with up to 6 numbers | The numbers, large, with the change if the card compares two, and [which row](#one-number-from-several-rows) a KPI is from |
| A gauge | The number, large, and a picture of the gauge |
| A line, area, bar or pie chart, a treemap, a sunburst, a funnel, a box plot, a histogram, a waterfall, a Sankey diagram or a map of regions | A picture of the chart, and a table. A pie begins with its largest slice |
| Everything else | A table |
| A text | The text |

A table has the first 20 rows and 8 columns, and says how many more there are. If the dashboard has more than 6 cards, each table has fewer rows, but at least 5. Sort the question so that the important rows come first. Tables use [their settings](#tables): column order, headings, formats, links and colours, but not widths.

A time series that starts with the oldest row shows the **last** 20 rows instead, in the same order: “The last 20 of 24 rows”. A time series is a chart over dates, a built question for each month or another period, or a date with only numbers, money and durations beside it. Rows with a future date don't count as the latest: “The last 20 of 24 rows up to now. 6 rows after these are not shown.” If the result has more rows than the connection or the question allows, the table starts at its beginning. A period that is not over yet is marked: “Dec 2026, not over yet”.

Cards that couldn't be included keep their place and say why. The history has more details for you. If a database wasn't available, Plotgres keeps trying for about 15 minutes before it sends the report without the card.

**CSV files** have all rows, up to 2 MB per file and 4 MB in total. A file that was cut says so in its last line. They follow the rules of the [export](#export-as-csv).

Reports leave out columns that are hidden in the table, also in the CSV files. Their values can still be in the address of a [link](#links-in-cells) that uses them. If a KPI card or a gauge gets its number from a hidden column, the email has a sentence instead. If only the number for the comparison is hidden, the comparison is left out. The dashboard still shows both. Hiding a column doesn't affect alerts that include its value, or reports that were already waiting to be sent.

Slack gets the numbers, tables with 10 rows and 5 columns, and a link, without files or pictures. Microsoft Teams gets the same with 4 columns. A [webhook](webhooks.md) gets the content of the email as data, without files or pictures.

### Pictures in emails

Pictures show the whole chart, even if the table has only some of its rows. They are part of the message, so nothing is loaded when someone opens it. People who can't see them, or whose mail program blocks them, get a description and the table. Events and [colour themes](#colour-themes) aren't in pictures.

A box plot shows the first 40 boxes, and its table has the number of outliers without listing them. A map of regions has the numbers of the 10 largest countries below it, and names what it couldn't find.

There is no picture if:

- the chart uses a column that is hidden in its table. To keep a column out of emails, hide it. The limit of 8 columns applies only to the table, and the picture can still show the others
- a funnel has more than 25 steps, or a map of regions has no known country
- a name has letters other than Latin, Greek or Cyrillic ones, or an emoji
- rows are missing because of a limit of the connection, or there are more than 10,000 rows, 500 places with bars, or 80,000 points of all series together
- the data of the chart is larger than 4 MB
- a value has more than 2,000 characters, or a number is too long to be written beside its bar
- it would be larger than 400 KB, or all pictures of the message together larger than 1.5 MB

A chart with one series then has a bar beside each row, or a small line made of characters.

### When a report stops or changes

The report runs with your current access. Cards that you can no longer see are missing, and if none is left, nothing is sent. If you are deactivated, the report is paused until an administrator gives it to someone else.

If the dashboard is deleted, the report is paused, and continues when someone restores the dashboard from the archive. If the dashboard moves to a personal folder, only the reports of its owner are still sent. Everyone else's stop, including those of administrators.

**Pause** stops the report and drops messages that are waiting to be sent. Changing the filter values drops them too. Other changes drop only the messages that they affect, such as those to a recipient you remove.

A report runs at most 30 questions, for 5 minutes in total. All your reports together can send 200 messages in 24 hours. Each instance of Plotgres makes one report at a time, and people take turns. If the next run is due before a report could be made, or you change its schedule first, the history shows it as **Missed**, with the reason.

Cards from connections that tell the database who runs a query, or that don't allow stored results, can't be in a report.

Only you and administrators see your reports. Administrators see everyone's under **Reports**, and can pause or delete one or give it to someone else, in which case the recipients stay.

## Share a dashboard

**Share**, above a dashboard, has the address for people with an account. If an administrator allows it, you can also create a public link for everyone else, and embed the dashboard in another site. See [Share a dashboard](sharing.md). An embedded dashboard can also show each visitor [only their own rows](embedding.md).

## Export as CSV

**Export as CSV**, above the result, runs the question again and saves all rows, including those that aren't on the screen. If you see a stored result from a schedule, the file has exactly those rows, and the question runs again only if that result was cut at a limit. Anyone who can open a question can export it. The file has the name of the question, or `result` if the question isn't saved or has unsaved changes.

An export can have 1,000,000 rows or 1,000 MB, unless [the server is configured differently](configuration.md#all-settings). The time limit of the connection applies too.

**Check the last row.** If it starts with `INCOMPLETE:`, the export reached a limit and rows are missing. If an export fails, you get an error and normally no file.

`NULL` is an empty field, and an empty text is `""`. In a file with a single column, both are `""`.

Text that a spreadsheet would run as a formula gets a `'` in front. This only protects you if the spreadsheet separates fields at commas. In some countries it uses semicolons, and the second half of a text such as `a;=1+1` can become a cell of its own, and a formula. If other people can write to the data, don't open the file with a double click. Import it, and choose the comma as the only separator.

<a id="export-to-excel"></a>

## Export as Excel

**Export as Excel**, beside it, creates a workbook with the same limits. It looks like the table on your screen: hidden columns are left out, and the others keep their order, headings, widths and formats. Links and colours aren't included, and a short format such as 1.2M becomes the full number. If you need every column under its original name, export as CSV.

Numbers, dates, times and booleans are real Excel values, so you can calculate and sort. Money, durations and everything else are text. `NULL` is an empty cell. Text never becomes a formula, even if someone edits the cell.

Excel can't represent everything that PostgreSQL can. If a file is affected, a sheet called **Notes** says so:

- Excel keeps 15 digits. A longer whole number, such as an identifier, becomes text with all its digits, and sums ignore it. A number with more digits after the decimal point is rounded.
- Dates before March 1900 or after the year 9999 become text, and so does `infinity`.
- Excel has no time zones. Times are written in the time zone of the connection, and fractions below a millisecond can be lost.
- After 1,048,575 rows, the data continues in another sheet.
- Text is cut after 32,767 characters.
- A file can have 150 different formats with text before or after the number, such as `€`. Columns beyond that show only the number.

## Query plans

**Explain**, below the editor, shows how PostgreSQL runs a query. It uses the selected SQL, or everything.

- **Explain** only estimates, and doesn't run the query.
- **Explain with ANALYZE** runs the query and measures each step. It takes as long as the query itself.

The plan is a table, with each step above the steps whose rows it uses. **Own time**, which only **Explain with ANALYZE** measures, is the time of a step without the steps below it. Look for the longest bar. Plotgres also warns you if:

- a step reads a whole table of 100,000 rows or more. If the query needs only a few of them, an index can help
- a step fetches all of a table of 10,000 rows or more from [another database](combine-databases.md#keep-it-fast)
- the number of rows differs from the estimate by a factor of ten or more. Running `ANALYZE` on the table updates its statistics. An administrator of the database has to do that, because Plotgres only reads

## Your recent queries

**Recent queries** lists the queries that you ran, newest first, with their outcome and duration. The queries behind lists of values aren't included. Choose one to put its SQL back into the editor, where it replaces what is there. From a built question, it opens as a new question.

**Search** finds queries by words in their SQL and by the name of the saved question that ran. All words have to match, in any order. You can also narrow the list to one connection.

You see only your own queries, and administrators see everyone's. A query disappears from your list if you can no longer see its SQL, because you lost access to the connection or the question became private to someone else.

The history contains the SQL, but no results or parameter values. Don't write secrets into a query. Old entries are deleted, by default after 90 days.
