# Daily use

<!--
title: How to use Plotgres: queries, charts, dashboards, alerts
description: How to build questions with or without SQL, draw charts and maps, filter dashboards, and set up schedules, alerts and reports for PostgreSQL.
-->

What helps when you work with Plotgres every day. [Getting started](getting-started.md) explains the first steps.

## Finding your way

The rail at the left leads to dashboards, questions and the other pages. In a window of at least 1340 pixels it has words beside its icons. **Collapse sidebar** or **Expand sidebar** below them changes that at any width. Plotgres remembers it for you in this browser. In a low window, its entries stand closer together, and scroll if they still do not fit. Beside it is a list: what else there is of the same kind, or what narrows the list on the page.

- **What you opened stays in the line of tabs**, also after a reload. The current tab is the title of the page, and the buttons of the page are at the end of the line. If there is no room for all of them, a menu after them has every open tab. After twelve, the one that you opened first gives way.
- **Go to**, with Ctrl+K, finds dashboards, questions, folders, pages and what you can create. It starts with what you opened last, and so do the lists. Only this browser knows what that was.
- **The list of questions** says more about one of them at the right, if the window is wide enough: what it is about, its connection and author, and its SQL or its steps. Point at a question, or go to it with the arrow keys. People who may not see the SQL do not see it here either.
- **On a tablet**, or in a window of less than 1120 pixels, a dashboard opens without the list beside it. The button before the tabs, or B, shows it, and this browser remembers your choice. Buttons that have no room are in the menu at the end of the line. Cards with text get as high as their text.
- **On a phone**, the pages are at the bottom, with the rest behind **More**. A question shows its result or its SQL, and **SQL** and **Result** change between them. While a dashboard is edited, the grid is as wide as the screen. **More** also has the list of keys, for a phone or a narrow window with a keyboard.

## Colour themes

In the menu with your name, choose **Light**, **Dark** or **Same as system** for this browser. **Colour themes** leads to the part **Appearance** of your account, where you choose the colours. They are only for you, and are the same wherever you sign in.

Six themes are ready: **Butter**, which everybody has at first, **Fjord**, **Meadow**, **Lilac**, **Rose** and **Ink**, in black and white with stronger contrast. Each has a light and a dark side. A browser from before May 2024 can show only Butter.

**New theme** makes your own, from:

- **Accent**: buttons, and where you are. If it looks like the colour of warnings, a note says so.
- **Background tint**: only its hue counts, and how strong it is. The background stays light, or dark.
- **Left bar**: a light colour gets darker, because the bar is always dark.
- **Stronger contrast**: black or white text, and clearer lines.

Plotgres works out all other shades, so that every text can be read whatever you choose. You can have 20 themes of your own. If you delete the one that you use, you go back to Butter.

The colours of charts, success, warnings and errors are the same in every theme, because they mean something. Public links, dashboards in other sites and emails do not change either.

### Share a theme

The button **⋯** of a theme has **Copy as JSON** and **Save as file**. Somebody else reads it with **Import**, sees it, and saves it if they like it. A theme looks like this:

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

All fields are required, and there can be no others. The name has 1 to 60 characters, one of which can be seen, the three colours are written like `#a8d1f7`, and `contrast` is `normal` or `high`. A file has at most 4 KB. Plotgres refuses everything else, and names the field.

## The library

**Library** has questions and dashboards together, in folders. Folders only keep things in order: who may see the data of a question is decided by its connection, in whatever folder it is.

- **Folders** can be up to four levels deep. Editors create them, and rename, move or delete the open one with the menu at the top. When you delete a folder, you choose what happens to its contents: they move to the folder above, or go to the archive. Its [events](#event-markers) always move to the folder above. If that is the first folder, they then stand on every chart.
- **To move something**, drag it onto a folder, or use **Move to a folder** in the menu of its line. For several at once, choose them with the boxes before their names.
- **When you save something new**, Plotgres asks for the folder and suggests the one that you chose last.
- **Personal** is a folder that only you and administrators can see. Nobody else finds what is in it, also not in the history or on a dashboard. Move something to a folder of the team to share it. Public links and reports from before it was private then work again. A dashboard that others see cannot have a private question, so Plotgres asks whether to share the question first.
- **The owner** of something is at first the person who made it. They can move it back to their personal folder, or give it to someone else with the menu of its line. The private questions of a private dashboard go along, or as a copy if something else of the old owner needs them. The dialog says which. Reports, alerts and public links stay with the person who made them, and end when that person cannot see it any more. The dialog names them too. Administrators can do this for everyone: **Private to others** has what somebody left behind.
- **Tags** go across folders. A question or a dashboard can have several, and those in use are suggested while you type. An administrator can rename a tag everywhere, or merge it with another one.
- **Favourites**, **Mine** and **Recent** are other ways to look at the library. Mark a favourite with the menu of its line. Only you see yours, and only this browser knows what you opened last.
- **Details**, in the same menu, says who owns something, who changed it last, on which dashboards a question is, and which alerts and reports depend on it. **Duplicate** makes a copy of a question, which you can change without affecting anyone. If you change a question that dashboards show, a line above the answer says how many.
- **Before you delete something**, the dialog names what depends on it, as far as you may see it: dashboards, also those where a click opens it, filters, other questions, alerts, reports and public links. The message afterwards has **Undo**.
- **Archive** has what was deleted. **Restore** in its line brings it back to where it was, with its cards, its schedule, its alerts, its reports and its public links, which are paused until then. Changes that you had not saved stay in the tab of your browser in the meantime. A private question whose dashboard was shared in the meantime needs a decision: share it too, or take it off the dashboard. The owner and administrators can also delete it there for good.
- **The search** of the library looks into all folders inside the open one. At the top, it also finds what is in your personal folder, which is marked as private.
- **The search** of a list, and **Go to**, look for the words that you type in names, descriptions, tags, connections and the names of authors. If you may write SQL on a connection, they also find questions by their SQL: a table, a column or a comment. If nothing fits, they show what does without a typing error.
- **The lists** of dashboards, questions and the library can be narrowed to a folder and to tags at the same time. The address of the page has the folder, the tags and the search, so you can send it to a colleague. They see only what they may see.

## Shortcuts

On a Mac, use ⌘ in place of Ctrl, except for the list of suggestions. Hold Ctrl or ⌘ for a moment to see the keys on every button, or press ? for all of them.

| Everywhere, unless you are typing | |
|---|---|
| Ctrl+K | Go to a dashboard, a question or a page |
| / | Search the list |
| C | Create something |
| G, then the first letter of a page | Go there: G and Q for questions. Alerts have L, and the library has B |
| 1 to 9, [ and ] | Go to an open tab, the one before or the next one |
| W | Close the tab |
| B | Show or hide the list or the schema at the side |
| R, E and F | Refresh or edit the dashboard, or show it in full screen |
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
| Ctrl+/ | Turn lines into comments and back |
| Escape, then Tab | Leave the editor. Tab alone indents the line |

| In a table of results | |
|---|---|
| Arrow keys, Page Up and Page Down | Move. With Ctrl, an arrow key goes to the end |
| Shift with these keys | Select more cells |
| Enter | Show the whole value of a cell, for example JSON |
| Ctrl+A | Select everything |
| Ctrl+C | Copy the selected cells, ready to paste into a spreadsheet. Text that a spreadsheet would run as a formula gets an apostrophe in front. To copy one value unchanged, press Enter and then **Copy value** |

Tables group the digits of numbers with five or more digits before the point, such as 1,234,567, and all numbers have the decimal point or comma of the browser's language. Digits stay together if the name of the column ends in `id`, `zip`, `code` or `year`, such as `customer_id`, `orderid` or `zipcode`. What you copy or export has the number as PostgreSQL wrote it.

A query is one SQL statement. Plotgres runs it in a read-only transaction, in which PostgreSQL refuses `INSERT`, `UPDATE`, `DELETE` and `CREATE TABLE`. A backslash in `'…'` is an ordinary character. For a line break or a tab, write `E'a\nb'`, also if [your database does it in another way](security.md#backslashes-in-strings). Some functions have effects outside of a transaction, so this is not a full protection. What the role of the connection may do is [the real limit](security.md#a-read-only-role-for-your-data).

Questions and changes to a dashboard that you did not save stay in the browser tab, also after a reload. Values in the fields of parameters do not. All of it is gone when you close the tab. Signing out removes it in every tab of the browser. A session that only expired does not: sign in again and go on.

### Values while you write

After `status = '` or in `status IN ('`, the editor suggests the values that the column can have. Enter or Tab writes the value with its closing quote. Before the quote, press Ctrl+Space. The line beside the list says where the values come from:

- **Allowed by the type** or **by a check of the table**: the schema fixes them. These are enums, true and false, and columns or domains with a `CHECK` such as `status IN ('new', 'paid')`. All of them are there, in the order of the enum or of the check. A check counts only if PostgreSQL has made sure that every row follows it, so not with `NOT VALID`. A check of a table counts only for its first 80 columns, including those that were dropped since.
- **One of the most common values**: the column has at most 50 different ones, all of them short, such as countries. They come from the statistics of PostgreSQL. Without statistics, for example for a view, Plotgres reads the column once if that takes less than a second. The list can miss values that are new or rare. Plotgres keeps it for five minutes, only for you, or until somebody refreshes the schema. It never reads a foreign table that was not analyzed.

There are no suggestions for names, emails and other columns with many different values. A column with few values gets none either in these cases:

- Each value is there fewer than three times on average, as in a small table of names.
- One of them has more than 60 characters or a line break.
- It is a number that belongs to a primary, unique or foreign key, or has another type than text, a whole number or `numeric`, such as a date.
- PostgreSQL has no statistics that cover nearly all rows, and reading the column would take longer than about a second, or means more than 100,000 rows or about 80 MB.

The column must come from a table, also through a subquery or `WITH`, and not from a function or a calculation. An administrator can turn off the common values for a connection.

<a id="help-with-sql"></a>

### AI SQL assistant

If an administrator [set up a language model](configuration.md#ai-sql-assistant) and allowed it for the connection, **AI SQL assistant** stands beside the editor. You need the access **SQL**.

- **Describe what you want** gets a proposal. If there is SQL in the editor, the model starts from it. You see the difference to your SQL, and choose **Use this SQL** or **Discard**. Undo in the editor brings yours back.
- **Explain this SQL** says in words what the query returns.
- **Help with this error**, below an error of PostgreSQL, proposes SQL without it.

**The answers can be wrong**, even if they look right. A model can take the wrong table, count something twice or forget a condition. Read the SQL, and compare its result with something that you know. Nothing runs by itself, and SQL that you take has the same rights and limits as if you had written it.

**You can read exactly what is sent.** The first time on a connection you have to, and later **Show what is sent** has it. After an answer, **Show what was sent** does. It goes to the model that the dialog names:

- what you write, and all the SQL in the editor. **If your SQL has a name, an email or another value in it, that is sent too.** A [lookup table](#lookup-tables-csv) that you use as `{{list:name}}` gets another name there, such as `list_1`, and so does its name in the rest of your SQL and text. **A name of a list that you only mention, without `{{list:name}}` anywhere, is sent as you typed it**: Plotgres cannot know that the word is one. A word that is also the name of a table or a column, or a word of SQL such as `count`, stays as it is, and so does a name directly beside other letters, as in Japanese or Chinese text without spaces
- the names, types, keys and comments of tables that the connection can read
- of an error, only its code and its place, because its text can quote your data

Rows, results, the values of parameters and suggested values stay in Plotgres. So the model does not know which values a column has: say that an order is `paid` and not `Paid`, if it matters.

**If a database is too large**, the dialog says how many tables are sent and which are not. These come first, as far as there is room:

1. tables that your text or your SQL names
2. tables with a key to one of those, or from one
3. tables with a name or a column that is similar to a word of your text
4. all others, by their names

So write the names of the tables that you mean.

The page says so if you asked too often within an hour, or all people together within a day.

## Look at a table

Choose a table in the schema, beside the SQL editor or on the page of its connection, and press **Preview**. You see its first 100 rows without writing a query. This also works for views. It needs the access **Explore**.

- The rows are in no particular order, and only the columns are there that the connection may read.
- It is a query like any other: it has the limits of the connection, and appears in [your recent queries](#your-recent-queries). Closing it stops the query.

<a id="questions-without-sql"></a>

## Visual query builder

*Build questions without SQL.*

**Create**, then **Question**, asks for a table and shows its first 1,000 rows. The panel on the left changes the question, from top to bottom, and the result follows:

- **Table** adds others. Those that a foreign key connects come first. Tables of [another database](combine-databases.md) have no such keys, so Plotgres suggests them by the names of their columns, and you confirm. If it says that rows are repeated, counts and sums of the first table can be too high: the place where this happens has a warning.
- **Filter** keeps the rows that fit. A date starts with **is within**, which takes a [period](#periods) such as the last 7 days. For **is**, **is not**, **is any of** and **is none of**, the values that the column has can be chosen, or [those that the schema allows](#values-while-you-write), also if no row has them. Without a value, a filter is left out, and the panel and the result say **Not applied**. If you clear a value to type another one, the rows from before stay until then. Give it a value or remove it before you save, export or continue in SQL. **Between** needs both values.
- **Or another filter**, in the settings of a filter, adds one that is enough instead: Rome *or* more than 100. Both then count as one. With two filters or more, you also choose whether rows have to match all of them or any of them.
- **New formula**, at the end of the lists for columns and calculations, [calculates between columns](#calculate-between-columns).
- **Summarize** counts and calculates, and **For each** says for what: each country, or each month. The first calculation replaces the list of rows.
- **Show it as**, in a calculation, compares its results: a running total, the change since the period before, a percentage, or a rank. A sentence below says how it treats groups and gaps.
- **Show every month, even without rows**, in a group by time, adds the months that have none, with 0 for counts and sums. A change turns this on, because it compares only with the month right before, and is empty if that one is missing. It works for hours, days, weeks, quarters and years too. A gap of more than 1,000 of them stays open, so that one wrong date does no harm, and nothing is added if there would be more than a million rows. The result then says **Some periods without rows are missing**.
- **A list** in **For each**, such as tags, makes a group for each of its values. An order with three tags is in three groups, so the groups together can be more than the total.
- **A value inside JSON** can be used like a column. Plotgres suggests names from some of the rows. Choose how to read it: as a text, number, date, or true or false. The list says how it will read each one, and how many of the values that it saw do not fit. A value that is something else is left empty, unless you want an error.
- **Ask for this value each time**, in a filter, makes a field of it. With **is any of** and **is none of**, the field takes [several values](#several-values), and with **is within** a period. It can have a [list to choose from](#lists-to-choose-from). If the field is empty and has no default, the filter is left out.

**Run**, **Export as CSV** and **Save** first take over what you are typing, also in an open list, and wait until lists that [follow another value](#lists-to-choose-from) were checked.

If a result takes more than four seconds, later changes wait until you press **Run**. Ctrl+Enter runs and Ctrl+S saves, as in the SQL editor.

The tab **SQL** shows what Plotgres asks the database. With the level SQL, **Continue in SQL** opens it as a new question, and the first one stays as it is.

A **materialized view** is a table that the database computes from others and refreshes only when it is told to. The schema shows its size and when the database last made statistics about it, which is often, but not always, soon after a refresh. If the view was never filled, it has no data to ask for. Plotgres then says that there is no data yet, and to people who may write SQL also how to fill it.

If a table or a column was renamed or removed, the question says which one is missing. An editor can open it and choose another.

### Calculate between columns

A formula makes a number of others in the same row, such as price × quantity. Choose **New formula** where you add a column, or under **Summarize**, where it is summed up at once. Then choose its values and what is between them. It has a name, and you use it like a column, also in filters.

- **It is worked out from the top to the bottom**, and the panel shows it with parentheses: (price + shipping) × quantity. For another order, make a formula of what comes first, and use it in another one.
- **Dividing** keeps what is behind the point, also between whole numbers. Dividing by zero gives an empty value.
- **If a value is missing**, the result is empty. **Count a missing value as 0** changes that for one of them.
- **To calculate with sums**, such as revenue by the number of orders, save the question that has them, and start another one from it.
- A question has at most 20 formulas, with at most 10 values in each.

<a id="see-who-comes-back"></a>

### Retention (cohorts)

*See who comes back.*

Do new customers come back? **Show cohorts**, at the end of the panel, answers that for a table with a date. A cohort is everybody who came for the first time in the same month or week. You choose:

- **Who** tells people apart, such as the customer of an order.
- **When they came** is the date or the time, such as that of the order.
- **Each** month or week, and **How many**. With 12 months, you see the newest 12 cohorts, and the first 12 months of each.

Beside the chart, **Show** changes between percent and the number of people. An example:

| First month | People | 0 | 1 | 2 | 3 |
|---|---|---|---|---|---|
| Sep 2026 | 200 | 100% | 40% | 30% | *12%* |
| Oct 2026 | 100 | 100% | 52% | *20%* | |
| Nov 2026 | 300 | 100% | *25%* | | |
| Dec 2026 | *80* | *100%* | | | |
| **Average** | **200** | **100%** | **44%** | **30%** | |

- **A row is a cohort.** 200 customers bought something for the first time in September.
- **Read it to the right** to see what became of them. 40% of these 200 came again one month later, in October, and 30% in November. Somebody who leaves out a month counts again when they come back, so a number can rise.
- **Read a column from top to bottom** to see whether it gets better. After one month, 40% of the cohort of September came back, and 52% of that of October.
- **The first column is always 100%**, because everybody came in their first month.
- **Pale numbers** are of a month that is not over yet. Today is in December, so more of them can still come. Do not compare them with the others.
- **An empty cell** is a month that has not begun. 0% means that the month has begun, and nobody came.
- **The average** counts every person once: of the 300 people of September and October, 132 came back after one month, which is 44%. Pale numbers are not in it.

What counts as the first time:

- **It is the first one in the whole table**, also if you look only at the last months. A filter on the date only chooses which cohorts are shown: those in which somebody came for the first time within it. Each of them stays whole.
- **Every other filter counts for the first time too.** With a filter for Italy, it is the first time in Italy. This is also so for the filters of a dashboard.
- Rows without a person or without a date do not count, and nor do those with a date after today.

Months and weeks are those of the calendar in the time zone of the connection, and weeks begin on Monday. The result can be saved, exported and shown on a dashboard like every other one, and **Continue in SQL** keeps the drawing. Lines, areas, bars and dots can show the newest eight cohorts, each in its own colour, and a note says if there are more. They do not tell which months are not over yet. A pivot table shows them all. Pies, KPI cards, maps, stacks and totals are not offered: percents of different cohorts cannot be added up, and one number does not stand for all. A question in SQL that returns the same columns follows the same rules. A click on a cell does nothing yet. [Retention in SQL](guides/retention-cohorts.md) explains such a query step by step.

**If it is slow:** the query reads the whole table each time. An administrator of the database can add an index that has both columns, and those of your filters after them:

```sql
CREATE INDEX CONCURRENTLY ON orders (customer_id, ordered_at);
```

Or give the question a [schedule](#schedules), so that people see the stored result at once. On a very large table, a materialized view with one row for each person and month is quicker still. Use it as the table here.

### Distribution (histogram)

To see how often values occur, choose **Add histogram** at the end of the panel. Pick a numeric column or a [formula](#calculate-between-columns), and Plotgres divides its values into groups of equal width and draws a [histogram](#histograms) with one bar for each. By default there are about 20 groups. You can ask for more or fewer, or set the width yourself.

The counting happens in PostgreSQL, over every row that matches your filters, so the row limit has no effect on the chart. Click a bar to see the [rows behind it](#the-drill-down-menu) or to split it by another column. For dates, use a bar chart grouped by day, week or month instead.

<a id="see-how-values-spread"></a>

### Distribution (box plot)

*See how values spread.*

An average hides a lot. **Add box plot**, at the end of the panel, shows how the numbers of a column spread, as a [box plot](#box-plots). You choose:

- **Values of** is the column with the numbers, or a [formula](#calculate-between-columns).
- **A box for each** is a column, such as the country. Of a date or a time you also choose the period. Without one, there is a single box for all rows.

Filters work as always. A click on a box leads to the [rows behind it](#the-drill-down-menu), or splits it by another column. The boxes are in the order of their names or periods.

PostgreSQL reads and sorts all rows that the filters leave. On a very large table that takes a while, so give the question a [schedule](#schedules).

### Start from another question

Where you choose a table, **Questions** at the end of the list has those that were built on the same connection. The new question uses the result of the other one like a table.

- **It follows the other one.** If that one changes, so does what is made from it. If a column that is used gets another name, the question says which one is missing.
- **Fields of the other question** have their defaults. If one must have a value and has no default, it cannot be used.
- **A limit counts.** A list of rows starts with 1,000 at most, and a warning says so, also if that list is further below. Remove the row limit in the other question to use all rows.
- **Everyone who runs it has to see both.** So a shared question cannot start from a private one.
- **Details**, in the menu of a question, has the questions that read it.

### Views as a semantic layer

Plotgres has no modelling language of its own. PostgreSQL has one that all your tools can use: a view. Say once in a view what revenue or an active customer is, and every question starts from the same definition, in the visual query builder and in SQL.

```sql
CREATE SCHEMA metrics;

CREATE VIEW metrics.paid_orders AS
SELECT o.id, o.paid_at, c.country, o.total - o.refunded AS revenue
FROM orders o JOIN customers c ON c.id = o.customer_id
WHERE o.status = 'paid';

GRANT USAGE ON SCHEMA metrics TO plotgres_reader;
GRANT SELECT ON metrics.paid_orders TO plotgres_reader;
```

- **Give good names** to views and columns, because people choose from them. Press **Refresh schema** in Plotgres after you add one.
- **Show only the views**, unless you use row-level security. If the role of the connection may read only the schema `metrics`, nobody can ask the raw tables by mistake. [Hide a table or a column](security.md#hide-a-table-or-a-column) has the details.
- **A view has no foreign keys**, so Plotgres does not know what belongs together. Put the columns that people need into the view, or choose yourself what to join.
- **With row-level security**, a view needs care. It reads with the rights of its owner, whom the policies usually do not hold for, so everybody would see all rows through it. From PostgreSQL 15 on, create it `WITH (security_invoker = true)`. Then the policies hold for whoever asks. The role needs `SELECT` on the tables below the view too, and if it may use their schema, it can also ask them directly. PostgreSQL 14 has no such setting: there, let only those read the view who may see all of its rows.
- **If a view is slow**, make it a materialized view, and refresh it on your own schedule. It [has no policies](security.md#tell-the-database-who-runs-a-query), so do not use one for rows that only some people may see.
- **Changing a view changes every question that reads it.** Keep the SQL of your views in git, beside your [dashboards as code](files.md).

<a id="pasted-lists"></a>

## Lookup tables (CSV)

*Paste a list from a spreadsheet, or open a CSV file, and use it like a table.*

Under **Lookup tables**, you can paste cells from a spreadsheet, such as 200 customer numbers or the targets of each month, and use them like a table. Plotgres sends them along with each query. **The database that you query is not changed.** You need the access **Explore** to the connection.

Choose **New lookup table**, paste the cells or open a CSV file, and look at the preview:

- **Names and types.** Say whether the first row has the names of the columns. Each column has a type: text, whole number, number, day, day and time, or yes or no. Change it if the list has another one than the column that you compare it with.
- **Numbers and days** are understood as spreadsheets in several countries write them, such as 1.234,50 and 24.12.2026. If something can mean two things, such as 1.234 or 03/04/2026, the page asks you.
- **Zeros in front stay**, as in the postal code 01067: such a column is text.
- **What does not fit** is named with its row and its column. Nothing is saved until it does.
- **Only for me** makes the list private. Then nobody else sees it, not even administrators, and only your private questions can use it. **Share with the team**, in its menu, changes that permanently.

**In SQL**, write `{{list:name}}` where a table goes. The editor suggests the lists and their columns:

```sql
SELECT c.name, g.goal
FROM customers c JOIN {{list:goals}} g ON g.customer = c.id
```

```sql
SELECT * FROM orders WHERE customer_id IN (SELECT customer FROM {{list:goals}})
```

Names cannot have an apostrophe or a backslash: in the first row that you paste, others take their place. A name with capital letters or spaces needs double quotes, as every name in PostgreSQL: `g."Customer"`.

**Without SQL**, **Add a table** has the lists, and a filter has the conditions **is in a list** and **is not in a list**.

- **To change a list, replace it**: paste all of it again. Its columns keep their types. The page says if a column is gone that was there before.
- **Deleting** says which questions use the list. They stop until there is a list with the same name. Only administrators and people with the access **SQL** can give a new list of the team the name of one that was deleted, because it changes what these questions show. A list only for you can have any name that you do not use yet, and that no list of the team has now.
- **To share a question**, share its lists first. Plotgres refuses to move it to a folder of the team if it uses a list that the team does not have.
- A list belongs to one connection. Everybody who may explore it can use the lists of the team there. Only the owner of a list, administrators and people with the access **SQL** can replace, share or delete it. **If you use a list of somebody else, you trust them**: what your question shows changes with it. The page says who that is, and names the dashboards that people outside see before a list is replaced.
- Whoever can open a question sees what it makes of a list. **Public links** never offer the list itself, and [name it](sharing.md#see-which-tables-are-public) to whoever makes the link.
- A list has at most 2,000 rows, 20 columns and about 490 kB. For more, ask for a table in your database.

## Parameters

In SQL, write `{{name}}` where a value goes, without quotes. A field for it appears below the editor. **Parameters**, below the editor, sets its label, type and default. A new parameter is a text and optional.

- **A parameter is a value.** It cannot be a table, a column or a part of a name. `orders_{{year}}` does not work.
- **It does nothing inside quotes.** Write `now() - {{days}} * interval '1 day'`, not `interval '{{days}} days'`. To search in a text, write `name ILIKE '%' || {{word}} || '%'`.
- **A field that you leave empty** uses the default. Without a default, the value is `NULL`, and a comparison with `NULL` finds no rows. If nothing is found for this reason, a note above the result says so. If empty should mean "everything", make the condition an [optional part](#optional-parts).
- **If PostgreSQL cannot determine the type** of a parameter, write it behind the parameter, as in `{{country}}::text` or `{{limit}}::int`.
- **Required** means that the query does not run without a value. A parameter that is only in [optional parts](#optional-parts) cannot be required.
- **On a dashboard**, a parameter has its default, unless a [filter](#filters-of-a-dashboard) gives it a value.

### Optional parts

What is between `[[` and `]]` is left out while a parameter in it has no value:

```sql
SELECT * FROM orders
WHERE paid
  [[ AND country = {{country}} ]]
  [[ AND total BETWEEN {{lowest}} AND {{highest}} ]]
```

- **Each part has at least one parameter.** With several, it is there only if all of them have a value.
- **The rest must be valid SQL without it.** So start with a condition that is always there. If there is none, write `WHERE true`. If you forget it, the editor offers the corrected SQL.
- **A part cannot be inside another one.**
- **Arrays mean what they always do.** `ARRAY[[1, 2], [3, 4]]` and `a[b[1]]` are no optional parts, and neither is what is in quotes or in a comment.

### Periods

A period is one parameter that gives two days, such as "last 7 days". Use both sides:

```sql
SELECT * FROM orders WHERE ordered_at >= {{period.start}} AND ordered_at < {{period.end}}
```

This is right for a date, for a time and for a time with a time zone. `{{period.end}}` is the day **after** the last one, so write `<` and not `<=`.

The field offers today, yesterday, this and last week, month, quarter and year, any number of the last days, weeks, months, quarters or years, and from one day to another. A side can stay open.

- **"Last 7 days" are the 7 days before today.** With "Include today", they are 7 days of which today is the last. The same holds for weeks and months.
- **The word counts, not the date.** It is stored, and it is in the address. Which days it means is decided each time the question runs. A report on Monday with "last week" has the week that just ended.
- **Days begin at midnight in the time zone of the connection.** An administrator chooses it there, together with the first day of the week.
- **An open side** is `-infinity` or `infinity` in PostgreSQL. That is fine in a comparison, but not in `generate_series`.

### Several values

Tick **Several values** where you set the type of a parameter. SQL then gets one list, so write `ANY`:

```sql
SELECT * FROM orders WHERE country = ANY({{countries}})
```

- **All others** are `country <> ALL({{countries}})`.
- `IN ({{countries}})` does not work, because the list is one value. Plotgres says so.
- **Without a value**, the list is `NULL`, as for every parameter. Use an [optional part](#optional-parts) if that should mean "all".
- A list has at most 1,000 values. Texts, numbers, dates, times and UUIDs can have several.
- `{{countries}} = other_list` is refused, because it compares the whole list, and that is rarely meant. If it is, write the type: `{{countries}}::text[]`. Next to `ARRAY[…]` or a value with a type such as `::text[]`, it is accepted as it is.
- The values count together, once you close the list. You can paste them, one on each line.

### Lists to choose from

Under **Choose from**, where you set the type of a parameter, people get a list in place of an empty field:

- **A list written here:** one value on each line. To show something else than the value, write `IT = Italy`.
- **The values of a column:** the different values that it has now. Another column can have what people read, for example the name for an ID.
- **The result of a question:** its first column has the values and the second one what people read. You can also name the columns, as they are called in the SQL or as the table shows them.

How they work:

- **People see only what they may see.** A list from a question is there only for people who can open that question, and a list from a column needs access to its connection. This is checked each time. Only someone who may explore a connection can offer its columns.
- **A list is kept for two minutes** for the person who opened it. **Load again** reads it at once.
- **Long lists are searched by typing.** 100 values are shown at a time. What is exactly what you typed comes first. If names are shown in place of the values, Enter takes a name that is exactly this or begins with it. A column is searched completely. A search in the result of a question ends after 5,000 values. With **Only values of this list**, a whole value is found behind them too. Without it, type the whole value and use it: its name appears then.
- **Other values can be typed too**, unless **Only values of this list** is on. Then every other value is refused, also in the address, in exports, in public links and for [programs](public-api.md). Only [dashboards in other sites](embedding.md) take every value, because their visitors would learn from a refusal what is in the list. The default always works. If a list is longer than its connection allows, or takes too long, a value that was not found is accepted, and a note says that it could not be checked.
- **Somebody without access to where a list comes from** does not get its values. They can type one. With **Only values of this list**, they have only the default, so choose a question that everybody can open who needs the filter.
- **Narrowed by:** a list can follow another value, such as the cities of the chosen country. Choose which column, or which parameter of the question, has that value. If you choose another country, or type one and leave the field, cities that are not in the list any more are taken away, and a note says so. Then both count together, and Back brings both of them back. What cannot be checked stays, with a note. A question then does not run, and is not exported, until you ask again.
- **A public link** shows lists only if you allow it when you make the link, because a list shows all of its values.

## Texts on a dashboard

**Add text**, while you edit a dashboard, makes a card with a text. You see below the field what it will look like.

| Write | To get |
|---|---|
| `# Sales`, `## Sales`, `### Sales` | Headings, the largest first |
| `- one` or `* one`, each in its own line | A list |
| `1. one`, each in its own line | A list with numbers |
| `**bold**`, `*italic*` | **bold**, *italic* |
| `` `orders.total` `` | Code, in which nothing else has a meaning |
| `[our handbook](https://example.com)` | A link. It can begin with `https://`, `http://` or `mailto:` |
| `[costs](/dashboards/…)` | A link to a page of Plotgres: its address without the part before the first slash |
| `\*` | The sign itself |

- An empty line begins a new paragraph. Other line breaks stay as you made them. A line below an item belongs to it if it begins with two spaces.
- Everything else stays as you typed it, also HTML. A link that could do something else than open a page is not a link.
- Without **Format it**, every sign means only itself. That is how texts are that were written before there was any formatting.
- The text looks the same through a public link, in another site and in a report by email.

## Tabs of a dashboard

Edit a dashboard and choose **Add tab**. The cards that are there go onto the first tab, and you name both. **More for the tab**, beside the names, renames, orders and removes a tab. To move a card, choose the tab in the menu of the card.

- **Only the tab that you look at asks the database.** Another one runs when you open it.
- **On a long tab, the cards on the screen run first**, also after you scroll. The others follow by themselves.
- A dashboard has at most 20 tabs.
- **Filters are for all tabs.**
- The address of the page has the tab, so you can send it to a colleague. The arrow keys go from tab to tab.
- If you remove a tab, you decide whether its cards go with it. If you remove the last one, its cards stay, on one page.
- Everybody who may open the dashboard sees the names of its tabs, also if they have no access to the cards there.
- A report has all tabs, one after the other. A public link has those that show something, and one to a single card has none.

## Copy a dashboard

**Make a copy**, in the menu of a dashboard, saves it once more. The copy belongs to you, and goes into your personal folder unless you choose another one.

- It has the texts, the tabs, the filters and the cards that you can see. A card without access is missing in the copy, and a message says how many are.
- If a filter does not fit a card any more, because its question changed, the card of the copy says so too.
- **Copy its questions too** makes questions of your own, in the same folder. Then you can change them without changing the original. Without it, both dashboards show the same questions. A question that you may not change is not copied, and stays the same one. Copies that start from one another read each other, and links in their cells to the original dashboard lead to the copy.
- What a [click on a card](#choose-what-a-click-does) does goes along. A click that led to the original dashboard leads to the copy, and one to a question that was copied leads to that copy. If the copy cannot lead there, the click does what every click does to begin with, and a message says how many.
- A private question cannot be on a copy that others see. Copy the questions too, or share it first. If you may not change the question, only sharing it helps.
- Public links, reports, schedules and alerts stay with the original. Other sites do not show the copy.

## Show a dashboard on a screen on the wall

Choose **Full screen** in the menu of a dashboard, or press F. It has no menus. Escape ends it.

- It refreshes itself as often as **Name and refresh** says, while you edit the dashboard. If that is never, it stays as it is.
- At the top is from when the numbers are. **If the connection is lost, a refresh fails or the numbers are old, it says so**, and they stay.
- The filters keep the values that you chose before, and are written there.
- The screen stays awake if the browser can do that and Plotgres is opened with HTTPS. Otherwise change the settings of the computer.
- To open it by itself when a computer starts, use its address, `/dashboards/…/screen`, and the full screen or kiosk mode of the browser. Someone has to be signed in, and has to sign in again after 30 days. Where nobody can, use a [public link](sharing.md), which refreshes at most once a minute.

## Print or save as PDF

Choose **Print or save as PDF** in the menu of a dashboard or of a question, or press Ctrl+P. The dialog of the browser opens, and has the printer or **Save as PDF**. Nothing is sent to the server: the paper has what your browser has already.

- **At the top** are the name, the open tab, the values of the filters, and from when the newest numbers are. A card whose rows are older says so itself. The other tabs are not printed: open each one.
- **The cards** are drawn again for paper, in light colours. They keep their places where they can be read. Otherwise they move below each other. A card goes to the next page rather than be cut, if it fits on one.
- **Charts** show what they show on the screen: series that you switched off are missing, and a map has the part that you moved it to. Events have numbers, and their names are below the chart.
- **Tables** have as many columns as fit, and up to 32 rows on a dashboard. Beside another card they have fewer. On the page of a question they have up to 500 rows, on several pages. A long value takes several lines, so there can be fewer rows. It ends only after 300 characters, with dots, as on the screen. Only the names below the axis of a chart are shortened if there is no room for them: the table has them whole. A line says what is missing. For all of it, [export the rows](#export-as-csv).
- **It waits until every card has its result.** If that takes too long, print without them. A card without a result has a note in its place.

The sheet is made for A4 or Letter, upright. On other paper everything gets larger or smaller. If it is very narrow, words and numbers in tables go on in the next line, but nothing is lost. The menu of the browser itself prints the same, but cannot wait: cards that are still loading have a note. While you edit a dashboard, or look at the SQL or the plan of a question, or [see Plotgres as somebody else](security.md#see-plotgres-as-somebody-else), the browser prints the page as it is.

To put a single chart into a presentation, [save it as a picture](#save-a-chart-as-a-picture).

## Filters of a dashboard

A filter is a field above the cards. Its value goes to parameters of the questions below, so one date can change all of them.

An editor adds one with **Edit**, then **Filters**. Plotgres suggests the parameters that have no filter yet. Choose which ones get the value. If no question asks for a value yet, **Filters** has links to the questions and says what to change: tick **Ask for this value each time** in a filter of the question, or write a [parameter](#parameters) in its SQL.

- **A filter has one type**, and so do its parameters. If one question asks for a date and another for a date and time, change one of them or make two filters.
- **The title of a card leads to its question**, which opens with the values of the filters.
- **What you choose counts at once.** What you type counts when you press Enter or leave the field. If a card of the dashboard took more than 5 seconds, there is a button **Apply**, so that you can change several filters first. A [public link](sharing.md) always has it.
- **If a filter leaves out some cards**, a note below its field says so: **All cards except Revenue by country**, or **Filters 9 of 12 cards**. Press the number to see which ones. While the filter has a value, or a default, each card that it leaves out says **Not filtered by Country**, also in full screen, on paper and for visitors of a public link. Without a note, every question that you see on this tab has a parameter for the filter. **What it does with the value is up to its SQL.** An optional part with two parameters, such as `[[ AND total BETWEEN {{lowest}} AND {{highest}} ]]`, is left out while one of them has no value. With only **Lowest** set, the card then shows all rows, and no note says so.
- **An empty field** uses the default of the filter. Without a default it says **No filter**, and each question does what it does without the filter: it uses its own default, or `NULL`. It never looks for rows without a value.
- **On a phone**, the filters are one line that says what is set. Press it to change them.
- **Reset** appears once there is something to reset.
- **A filter with several values** fits only parameters that can have several. The address has them one after the other: `?country=IT&country=DE`.
- **If a question changes** and loses the parameter, or its type changes, its card says so as soon as the filter has a value. The other cards go on. Open **Filters** and choose again.

A filter has its own list to choose from. If you make it from a parameter that has one, it starts with that list.

The values are in the address of the page, for example `?since=2026-01-01&country=Italy`. They stay after a reload, and the Back button returns to the values before. Copy the address to send someone the dashboard as you see it.

**Take care with personal data.** An address stays in the history of the browser, and reverse proxies often write it to their logs. Do not filter by an email address or a name if that must not happen. Plotgres itself does not log or store the values.

<a id="earlier-versions"></a>

## Version history

Whoever can change a question or a dashboard finds **Version history** in its menu: who saved it and when, whether a program did it, and what changed. **Compare** shows the difference to what is there now, or to any other version. For SQL, it shows the lines.

**Restore** saves an earlier version once more, as the newest one. What was there before stays in the list, so you can go back again. The dashboards that show the question, its alerts and its public links then use the restored version. Save or discard your own changes first.

Before you confirm, Plotgres says what this changes besides: what goes or stops, what does not come back, and who else sees or uses it. Read it: a public link to a single card ends with the card, and going forward again does not bring it back. The same is true for a filter whose value another site signs.

- A card does not come back if its question was deleted or is in the archive, or if you cannot see it. Plotgres says which ones are missing.
- What you saved while something was in your personal folder stays between you and the administrators, also after you share it or give it to somebody. Others begin with what was there when you shared it.
- What a version refers to can be gone, in the archive, or hidden from you, such as a list of values or the dashboard that a link leads to. The rest comes back without it, and Plotgres says what is missing.
- A built question that starts from another question comes back only while you can see that one.
- You do not see versions of a question on a connection where you cannot write such a question.
- What a click on a card does comes back only if you can see where it leads. Otherwise the card keeps what it does now.
- Moving to another folder, schedules, alerts and reports are not part of a version.

Plotgres keeps 100 earlier versions of each question and each dashboard, for a year after they were replaced. Whoever runs it can [change that](configuration.md#all-settings).

## Results and their limits

A result ends at 10,000 rows or 50 MB, unless an administrator changed the connection. Then the number of rows starts with "First", with a note that more rows exist. A chart is then drawn from an incomplete result too, and says so. A query is stopped after 60 seconds, which an administrator can change too. A single row of more than 4 MB also ends the result, and an export, before that row. No setting changes that.

**A question can have a limit of its own**: the row limit of a question without SQL, which starts at 1,000 for a list of rows, or a `LIMIT` in SQL. If the result has as many rows as that, more can exist, and a note beside the number of rows says so. In a question without SQL that you can change, press the note to go to **Row limit**. Remove the limit there to get every row, up to the limit of the connection.

- **With an order**, such as the ten countries with the highest sales, the limit is most often what you want. The table and the chart have a short note, also on dashboards, public links and paper.
- **Without an order**, the database decides which rows you get, and they can be others the next time. The note is then a warning. Add a sort rule, or summarize the rows. Plotgres does not see an order inside a view or a function of the database.

**Press the heading of a column** to sort the rows by it, once more for the other direction, and a third time for the order of the query. Numbers, dates and durations are sorted by their value and not as text, and `NULL` comes last. This is only on your screen: nothing is saved, and files keep the order of the query. If the result ended at a limit, also at one of the question itself, only its rows are sorted, and the table says so. A question [without SQL](#visual-query-builder) can then sort all rows in the database, or keep the order. With a limit, other rows can come then, so it asks first. In SQL, write `ORDER BY`. Shift and a press select the column, to copy it.

If a badge says "Rows of an earlier query" or "Rows of earlier values", you changed something after the last run. Run again.

## Tables

**Columns**, above the table of a question that you may change, opens the settings of its columns. They are saved with the question, and hold wherever its table is shown: on dashboards, behind public links and in reports. If the question is shown as a chart, its table keeps them.

- **Move** a column with its arrows, or drag it. **Hide** it with the eye. If the query gets a new column later, that one follows the column which is before it in the query.
- **Press the name of a column** for the rest: its heading, its width, how its numbers and dates are written, where it leads, and its colours. While the settings are open, a width that you change in the table is saved too. Otherwise it is only on your screen.
- **Colours** depend on the value. The first rule that is true counts. "Is less than" and its like compare numbers and dates. If you write only a day, the time of a value does not matter. "Contains" does not distinguish capitals, and "Is" does.
- **The settings belong to the name of a column.** If you change the name in the SQL, the column loses them, and shows if it was hidden. A question without SQL takes care of that. Columns that share a name are one entry in the list, and can only be hidden, all together.
- **Hiding is not a protection.** Whoever may open the question can still read the column, for example in a CSV file. Visitors with a public link or of another site do not get it, unless a link needs its value. The CSV files of reports do not have it.

A single row with up to 6 numbers is shown as large numbers on a dashboard and in reports. They have the same settings.

### Links in cells

| Leads to | What it does |
|---|---|
| The value is an address | A value that starts with `https://` or `http://` becomes a link. Others stay texts |
| An address with values | You write the address, with columns in it: `https://example.org/orders/{{id}}`. It can also be a page of Plotgres, such as `/questions/…` |
| A dashboard | Opens another dashboard. Choose which of its filters get a value, and from which column |

- A link to the dashboard that is open stays on the open tab.
- A link can use any column of the row, also a hidden one. So a column can show a name and lead to its number.
- **You write the protocol and the host yourself.** Values are only possible after them, and are encoded, so that no value can lead to another site.
- A cell without a value has no link, and neither has one whose link needs a column that is `NULL`.
- A filter for a date takes the day of a time. A filter for a period cannot be set.
- If the dashboard is deleted, archived or becomes private, or if one of the filters is deleted, there is no link until you change it. Otherwise it would show more than you meant. A new name of the filter changes nothing.
- Visitors with a public link or of another site see links to other sites only, because they cannot open anything in Plotgres.
- With the keyboard, go to the cell. **Open link** is below the table then.

## Charts

Open **Chart** above the result. Plotgres suggests one from the result: lines over time, bars over names, and a card for a number alone. It draws no identifiers such as `customer_id`, and suggests nothing for rows that have to be summarized first. You can still choose any type for them. You choose the type, the axis and the values beside it. In a narrower window the chart has the width, and **Chart settings** shows the settings beside it. Plotgres remembers whether you have them open. Where only one of them fits, the button changes between the two.

| Type | What it shows |
|---|---|
| Line, area, bar | Values along an axis. Areas and bars can be stacked. Areas with values above and below zero are drawn as lines instead. [Bars and lines](#bars-and-lines-together-and-a-second-axis) can be in one chart |
| Pie | Parts of a whole. The seven largest and the sum of the others, if there are more than eight |
| Scatter | A dot for each row, over numbers or dates |
| KPI card | One number, from the [first row](#one-number-from-several-rows). **Compare with** shows the change since another column |
| Map | [Places](#maps) as points, lines or areas |
| Map of regions | [Countries](#maps-of-regions) coloured by a number |
| Funnel | [How many are left](#funnels) after each step |
| Gauge | [One number](#gauges) between a lowest and a highest one |
| Box plot | [How numbers spread](#box-plots): the middle half, the median and what is far away |
| Histogram | [How often numbers occur](#histograms), in groups of the same width |
| Sankey diagram | [How much goes from where to where](#sankey-diagrams), such as visitors from page to page |
| Pivot table | The values of one column as rows, and those of another one as columns. **Shade by value** colours the cells, as in a heat map |
| Cohorts | [Retention](#retention-cohorts): who comes back. Only for a result that has its columns |

The table button above a chart shows the rows behind it, with the [settings of the table](#tables). A column that is hidden there stays hidden, also if the chart draws it.

- **Bars lie** if they compare one number for things with names, such as categories. Then every name and every exact value has room. They stand for dates, for several series, and if you set the ends or the titles of the axes, or a goal.
- **A period that is not over yet** has a dashed line or a pale bar, and is named: “593 so far in Dec 2026, which is not over yet. Nov 2026: 812”. It begins and ends in the time zone of the connection. Plotgres knows the periods of the builder. In SQL it takes dates for periods if all are the start of a month, for example, and follow each other.
- **Several rows for one point** make a line run up and down between them. The chart then says so, and offers to group by the column that tells them apart.
- **More than 2,000 points** can be a solid block. If there are also more than fit on the screen, the line shows averages of neighbours, and a note says so and suggests to summarize them, for example for each week. Other lines in the same chart keep their peaks.
- **Long names** are cut. Point at one, touch it or go to it with the Tab key to read all of it. Below an axis, the table has the whole names.
- **A single line over time** has its latest value above it, which is that of the latest date up to now, as [for alerts](#the-row-that-counts). Pointing at a line or at bars over time also shows the change since the point before.
- **If a new result lacks the columns of the chart**, it opens as a table. The settings of the chart stay and say what is missing. **Suggest a new chart** begins again with the columns that are there.

- **Months without rows** leave no gap: a line goes straight across them, and bars move together. The chart then says how many there are, unless a limit can have left them out. **Show every month, also without rows** in the query builder adds them.

### One number from several rows

A KPI card and a gauge show the first row of the result. If there are more rows, they say with the number which one it is: “Jul 2024, the oldest of 24 months”. It is the same on a dashboard, on paper and in a report. Visitors of a page that you [share](sharing.md) read only “The oldest of several values”.

On a small card the note is shorter, such as “Oldest: Jul 2024” or “Oldest”. Point at it, or press it, to read all of it.

The oldest month is rarely the one that people expect, so it is marked. While you edit the question, you can choose above the result:

- **Show the latest** sorts the question with the newest first. In SQL, sort it with `ORDER BY month DESC`.
- **Show as a line** draws every row. Without dates, it is **Show as bars**.

Plotgres does neither by itself, because that would change a number that others already use. An [alert](#the-row-that-counts) can compare the latest row, whichever comes first.

### Save a chart as a picture

Point at a chart, and press **Save as a picture** beside the table button. The file is a PNG, 1,920 pixels wide, with the title and the notes of the chart, in light or dark colours as on your screen. Tables, pivot tables and cohorts have no picture: [print them](#print-or-save-as-pdf), or export the rows.

On a phone, the button is on the page of the question, and not on the cards of a dashboard. If the server for the [streets below a map](configuration.md#maps) does not allow copies, the picture has coastlines and borders in their place.

### Maps

A result with places becomes a map. Plotgres suggests one if it finds:

- a column of the type `geometry` or `geography` of PostGIS, with points, lines or areas
- two columns with numbers called `latitude` and `longitude`, or `lat` and `lng`, also `store_lat` and `store_lng`. This needs no PostGIS
- GeoJSON in a `jsonb`, `json` or `text` column

A text column with encoded polylines, as many route planners return them, works too. Plotgres suggests it if the column is called `polyline` or `route`, for example. Otherwise choose it under **Places**. The lines need five decimals, which is the usual form.

```sql
SELECT name, kind, revenue, place FROM stores
```

- **Colour by** gives each name a colour. More than eight names share a grey. Numbers get a scale of five blues, with about as many places in each. The name of their column stands before the colours. A number that names something, such as a year, counts as a name.
- **Size by** makes the area of a point follow a number, and the width of a line.
- **Shown of a place** is what people read when they click on one. With a [public link](sharing.md), visitors get these columns and no others.
- **With the keyboard**, go to the map with Tab. The arrow keys move it, plus and minus zoom. The arrow button goes through the places one by one. The table button shows all rows, with places in words.
- **The wheel zooms** after a click on the map. Before, it scrolls the page. On a phone, two fingers move the map.
- **What is missing is said below the map**: rows without a place, places outside of the Earth, and what is above the limits of 20,000 places and 300,000 points. If a row has several points, each counts as a place.
- **Shapes with more than 200 points are simplified**, so that they look the same as long as the whole shape is on the screen. Closer than that, small bends are missing.

PostGIS converts every place to longitude and latitude, whichever reference system it has. If a place has none, only you can know where it is, so it is not drawn. Say it in the query, for example `ST_SetSRID(place, 28992)`.

**If places are not converted**, the map says so, and a table shows “Place that was not converted”. The rows are all there. Usually the user of the connection lacks a right, which the owner of the database can give. Here PostGIS is in the schema `public`:

```sql
GRANT USAGE ON SCHEMA public TO plotgres_reader;
GRANT SELECT ON public.spatial_ref_sys TO plotgres_reader;
```

Otherwise the search path of this user names another schema before `pg_catalog`, the table `spatial_ref_sys` does not have the reference system, or one of the places is far outside the area of its own. PostGIS then fails for all of them. If it does so after the first 2 MiB of a result, the query fails. Leave such places out, or return them with `ST_AsEWKT(place)`.

In a table and in a report by email, places are in words, such as “52.37° N, 4.9° E”. The files that a report attaches have GeoJSON, with large shapes simplified. An exported file has what PostgreSQL writes. For something readable there, use `ST_AsText(place)` or `ST_AsGeoJSON(place)` in the query.

Below the places are coastlines and borders, which show a country but no city. An administrator can add [a map with streets](configuration.md#maps).

### Maps of regions

**Regions** colours countries by a number. The column **Countries** says which country a row is about:

```sql
SELECT country, count(*) AS orders FROM customers JOIN orders ON customer_id = customers.id GROUP BY country
```

- **Codes and names** both work: `DE`, `DEU`, `276`, `Germany`, `Deutschland` or `Allemagne`. The codes are those of ISO 3166. Names are found in English, Czech, Danish, Dutch, Finnish, French, German, Italian, Norwegian, Polish, Portuguese, Spanish, Swedish and Turkish. Capitals and accents do not matter.
- **What is not a country is named** below the map, with how many rows have it. It is never left out in silence. If there are more than ten such names, **Show the other names** lists the rest.
- **Some short names mean two countries**, so they are named there too: *Congo* and *Korea*. Write `Congo-Kinshasa` or `South Korea`, or the code. *England* is a part of a country, and *America* has many.
- **Five shades** go from the lowest to the highest numbers, with about as many countries in each. The legend has the numbers of each shade, and grey has none. Point at a country, or go through them with the arrow button, to read its number. On paper, the numbers are below the map, the largest 60 of them.
- **Several rows for one country** are added up. Under **Combine rows** you can take the average, the smallest or the largest. `DE` and `Germany` are the same country.
- **Small countries**, such as Malta, have a point too.

Only countries have shapes here, and no states, provinces or cities. For those, use a [map](#maps) with places from your database.

The shapes come with Plotgres, so nothing is loaded from anybody else. They are those of [Natural Earth](https://www.naturalearthdata.com), version 5.1.1, scale 1:50 million, with fewer points. Natural Earth draws borders as they are in fact, by its own judgement, and some of them are disputed. Plotgres takes them as they are, and takes no position. Some places that others count as countries are a part of another one there, such as Réunion of France.

### Funnels

A funnel says how many are left after each step, for example from a visit to a purchase. It needs a column with the names of the **steps** and one with a number:

```sql
SELECT step, people FROM (
  SELECT 1 AS place, 'Visited' AS step, count(DISTINCT visitor) AS people FROM events
  UNION ALL SELECT 2, 'Filled a basket', count(DISTINCT visitor) FROM events WHERE name = 'basket'
  UNION ALL SELECT 3, 'Paid', count(DISTINCT visitor) FROM events WHERE name = 'paid'
) AS steps ORDER BY place
```

- **The order of the steps is that of the rows.** So sort the question. If a step has more than the one before it, a note says so.
- **Each step has two shares**: of the first step, and of the step before.
- **Plotgres only draws the numbers.** Whether somebody who paid had also filled a basket is for the question to decide.
- A funnel shows up to 100 steps, and no numbers below zero.

### Gauges

A gauge shows one number, from the [first row](#one-number-from-several-rows), between a **lowest** and a **highest** value.

- **Ranges** divide it, for example into *Too low*, *Fair* and *Good*. Each has a start, a name and a colour, and ends where the next one starts. A number at a start belongs to the range that begins there. The name of the range that has the number is written below it, so nobody has to see the colours.
- **A goal** is a line across the gauge. It is fixed, or comes from a column of the result.
- **Without a lowest value** it begins at zero, or below if the number is. **Without a highest one** it ends at a round number, which changes with the number, and which is above the start of the last range. To compare a gauge over time, choose both.
- **A number outside** stops at the end of the gauge, and a note says so.

### Histograms

A histogram shows how often values occur, for example how many orders were worth 10 to 20 euros. In the query builder, choose [Distribution (histogram)](#distribution-histogram).

A value on the border between two groups belongs to the upper one, so 20 is counted in "20 to 30" and not in "10 to 20". Group widths are always round numbers, which is why asking for 30 groups can give you 25. If some rows have no value (or `NaN` or infinity), a note below the chart says how many.

A single value far away from the rest makes every group very wide. Filter it out, or set a smaller width. A chart can have up to 500 groups, counting the empty ones in between.

In a SQL query you do the counting yourself and return the columns `bin_from`, `bin_to` and `value_count`, with one row per group. Empty groups can be left out. This query uses a width of 10:

```sql
SELECT floor(total / 10.0) * 10 AS bin_from, floor(total / 10.0) * 10 + 10 AS bin_to, count(*) AS value_count
FROM orders GROUP BY 1, 2 ORDER BY 1
```

Plotgres will not build a histogram from a plain list of values, because the row limit could cut the list off and the chart would look right while being wrong.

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

### Box plots

A box plot shows how numbers spread, for each group. Without SQL, choose [Distribution (box plot)](#distribution-box-plot) in the question.

- **The box** has the middle half of the values: a quarter is below it, and a quarter above. Its ends are the first and the third quartile.
- **The line in the box** is the median: half of the values are below it.
- **The whiskers** end at the last value that is no further from the box than one and a half times its length.
- **What is further away is an outlier**, and has a dot. Of each group, up to 100 are drawn, those that are furthest away. A note says how many more there are.

The numbers are also written below each box, with how many values it has. Up to 60 boxes are drawn. If a few outliers make the boxes too small, choose the ends of the scale. The chart says what is beyond them.

**PostgreSQL works all of this out**, so no large number of rows goes to your browser. A quartile that falls between two values is worked out from both, as the function `percentile_cont` does. Rows without a number do not count, and nor do `NaN` and infinity. They are not in the rows behind a box either.

In SQL, return these columns, and one with the names of the boxes if there are several: `low`, `q1`, `median`, `q3`, `high`, `outliers` (an array of numbers), `outlier_count` and `value_count`. The easiest way is to make the question without SQL and choose **Continue in SQL**. Or put your query into the first lines of this one:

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

- **Several rows for the same place.** If two rows have the same month and the same country, a chart asks how to combine them: add them up, or take the average, the smallest or the largest. A pivot table adds them up unless you change that. A note below says how many values were combined.
- **More than eight groups.** A stack shows the seven largest and adds up the others, so its height is right. If some of the others are below zero, those have a sum of their own. A scatter chart shows the others in grey. Other charts show the eight largest and say so.
- **Colours belong to names.** The same name has the same colour after a refresh, and in most charts: if two names in a chart want the same colour, one of them gets another. Columns have the colours in their order, blue first, and you can choose others.
- **The order** of names is that of the query. If the groups have them in different orders, dates and numbers go upwards, or downwards if the query has them so.
- **A group without a row** leaves a gap in a line. It is not zero, because only the query knows that.

### Bars and lines together, and a second axis

If a bar chart has several values, **Lines and second axis** draws some of them as lines over the bars. In charts of lines or areas, **Second axis** is there too.

The axis on the right is for another unit, such as a percentage beside euros. It has its own title, and its own way to write numbers. The legend says which series belongs to it. If there are lines on both axes, those on the right are dotted.

**Two axes can mislead.** Where two lines meet or cross says nothing, because it depends on the scales. That one line is steeper than the other says nothing either. So both axes have zero, at the same height, and the settings tell you if both have the same unit: then one axis is better. If you want to compare how two things change, two charts below each other are more honest.

In a bar chart, the right axis is only for lines. With **Group by**, there is one axis, and all groups are drawn in the same way.

### Goals and limits

**Goals and limits** adds up to four dashed lines with a name. Each has a number that is the same everywhere, or takes its numbers from a column of the result, for a goal that differs from month to month:

```sql
SELECT month, revenue, target FROM revenue_with_targets ORDER BY month
```

- **The axis is always long enough** for a goal, also if you fixed its ends.
- **The table of the chart** has a column for each goal, and an email with the chart says the number.
- **With groups**, all rows of a place need the same goal. Where they differ, it is left out, and a note says so.
- **A new alert** offers the goals of the chart as its limits. It copies the number: if you change the goal later, the alert stays as it is.

<a id="events"></a>

### Event markers

**Event markers** (annotations) say what happened on a day: a release, a new price, a campaign. Every chart with dates or times on its horizontal axis shows them as thin dotted lines. Point at the mark at the top of a line, press it, or reach it with the Tab key and the arrows, to read what it was. A press below the mark is one on the chart, which [leads further](#drill-down). With the keyboard, the parts of a chart are one stop of the Tab key, and its events the next. Events close to each other share a line, whose mark says how many they are.

Editors and administrators write them under **Event markers**, with a name, a day and, if it matters, a time and a description. Without a time, an event is for the whole day, in every time zone. Everybody can read the list.

**The folder decides two things:**

- **Who sees the event.** Everybody sees what is in a folder of the team. An event in your personal folder is only in your list and on your charts.
- **Which charts show it:** those of questions and dashboards in the same folder, or in one inside. An event in the first folder is on every chart, and a personal one on every chart that you look at.

**Events can come from a question**, for example one about a table of releases. Press **From a question**, and choose the column with the time and the one with the name:

```sql
SELECT released_at, 'Version ' || version AS name FROM releases ORDER BY released_at DESC
```

- The question runs with the access of whoever looks at a chart. Whoever may not see it does not learn that there are such events.
- It runs once for a dashboard, however many charts it has. Its parameters have their defaults.
- The first 500 rows are used, or fewer if the rows are very long, so begin with the newest. A note says if there are more, or if rows have no name or no date.
- If the question is in the archive, its events are missing until someone restores it. A note on the charts and under **Event markers** says so.

**Programs can send events**, for example a deployment script. Press **From a program** and then **New address**. It has a name, such as Deployments, which everybody sees beside its events, and one folder of the team. Its secret is shown once:

```sh
curl --fail-with-body --header "Authorization: Bearer $PLOTGRES_EVENTS" \
  --json '{"name": "Release 2.4", "id": "release-2.4", "description": "With a new checkout"}' \
  https://plotgres.example.com/api/incoming-events
```

In GitHub Actions, save the secret as `PLOTGRES_EVENTS` under the secrets of the repository, and add a step after the deployment:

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

The runner has to reach your server. Each run of the workflow is one event, also if you run it again. Its name has the branch or the tag. To let a problem here not fail the deployment, add `continue-on-error: true` to the step.

| Field | |
|---|---|
| `name` | What happened, at most 200 characters |
| `description` | Optional, at most 2,000 characters |
| `day` or `at` | Optional. A whole day, such as `2026-03-12`, or a time with its offset, such as `2026-03-12T09:30:00+01:00`. Without them, it is now |
| `id` | Optional. What your program calls the event, at most 200 characters. The same `id` again changes the event and makes no second one. What you leave out then stays as it was |

- **With the secret, a program adds events to this folder and changes its own**, and nothing else. It reads nothing, and the answer is empty.
- **If your program cannot send a header**, put the secret at the end of the address: `https://plotgres.example.com/api/incoming-events/plotgres_evt_…`. It still has to send this JSON. Addresses end up in logs, so read [what your proxy may log](security.md#addresses-for-events).
- The address stops when the person who made it is deactivated or may not write events any more, and when its folder is deleted. The list says so. The program then gets the status 401, as with a wrong secret.
- **New secret**, in the menu of the address, replaces the one before at once. **Revoke** ends the address, and can delete what it sent. Administrators see the addresses of everybody and can revoke them.
- One person can have 20 addresses. An address sends at most 100 new events in 24 hours, and keeps the 500 that it sent last. Charts show the latest 2,000 of all programs, besides those of people.
- You can correct such an event, but the program replaces that if it sends the same `id` again. If you move it to another folder, the program does not change it any more.
- Visitors see such an event only if [somebody chose it](sharing.md#make-a-public-link). If the program changes it afterwards, they stop to see it until somebody chooses it again.

**Where the line stands:** in a chart by month, an event is at the month that it was in, because the point or the bar stands for all of it. In a chart with single times, it is at its time, as the clocks in the time zone of the connection show it.

To leave events out, turn off **Event markers** in the settings of a chart, or for all charts of a dashboard while you edit it, under **Name and refresh**. The latest 1,000 events that people wrote are shown, and the latest 2,000 of programs. Events are only on charts, also [on paper](#print-or-save-as-pdf): tables, pivot tables, maps, exported files, reports and alerts have none. Visitors of a public link see none, [unless you choose it](sharing.md#make-a-public-link).

### Totals and incomplete results

Sums, averages and totals are exact, also for numbers with more digits than a browser can calculate with. The total of averages is the average of all rows. An average has up to four digits more than the values, unless you choose **Decimals**.

If the result ended at a limit, [a note says so](#results-and-their-limits). Values that were combined can then be incomplete, and a pivot table has no totals. Group in the query to have fewer rows.

### Settings

You can try the kinds one after the other: what one of them cannot show, such as goals on a map or more than one value in a pie, is there again with the next one that can, until you leave the question.

What is needed rarely is folded away: the legend, values in the chart, names and colours, titles and ends of the axes, and how numbers and dates are written. Without a choice, numbers and dates follow the language of the browser, so two people can see the same chart written differently. In a table of results the numbers follow the language too, and everything else is the text of PostgreSQL, except for what the builder made: `ordered_at_month` has the heading “Month of ordered at”, and a month is “Jan 2025”. Charts, alerts and reports say the same. What is copied, exported and used in the conditions of alerts keeps the real name and the whole date. Point at a heading, or open a cell, to see them.

- **Short** writes 1,200,000 as 1.2M. **Percent** writes 0.5 as 50%. If your values are already percentages, write `%` into **After** instead.
- **Lowest** and **Highest** fix the ends of the vertical axis. Bars and areas always include zero. A note says how many values are outside. They are those of the axis on the left. An axis on the right follows them: zero and the lines behind the chart stay the same for both. Then an end that you fixed has its number only if there is room beside the next line. If the ends leave out zero, or leave no room for values of the right axis below or above it, each axis has its own scale.
- **Dates** can be written as months or years only. If different dates would then look the same, they are written in full, and a note says so.

<a id="go-deeper-with-a-click"></a>

## Drill-down

*Press a part of a chart to look closer.*

Press a bar, a point, a slice or a cell to go on from it. What happens depends on the card, and an editor of the dashboard decides it.

<a id="next-steps"></a>

### The drill-down menu

For a question made without SQL, a click opens a menu. Nothing changes until you choose. You need the access level Explore on the connection, so viewers do not have it.

- **Show the rows behind it** lists the rows of the tables of which the number is made, with all of their columns. You see up to 1,000, the newest first if the question has a date. The files have more, up to the [limit of an export](#export-as-csv).
- **What changed?** compares a period with the one before. See [below](#what-changed).
- **Show by day** cuts a month into days. A year becomes months, and a day hours.
- **Split by status** shows the same rows by another column. Plotgres offers up to three that probably have few values, and none that a filter keeps at a single value.
- **Only Italy** keeps the question and fixes one of its groups, if it has several.

**Show by**, **Split by** and **Only** open a new question that is not saved, with ordinary filters that you can change. What the filters were set to is its default. The value of such a filter is in the SQL of [your recent queries](#your-recent-queries) and of the activity log, as with a filter that you set by hand. The list of rows leaves the value out there. Back leads to the dashboard. The chart keeps the events of the dashboard until you save the question: then those of its own folder count. The menu is also on the page of a question.

- **The rows are exactly those of the part**: a value that is missing is not an empty text, a month begins in the time zone of the connection, and "Other" has the rows of all groups in it. Each row counts once, also if a column with several values has the value twice.
- **They are the rows of the group.** For a running total or a share, these are the rows of that month, and not of all months before it.
- **The rows are those of now.** If the number comes from a [schedule](#schedules), or the data changed since, there can be more or fewer. For a stored result, the list says so.
- **If the result was cut at a limit**, a bar that adds up several rows has only those that arrived, and so has the list behind it. If nobody can say what belongs to it, the menu says that. Choose a single row in the table then.
- **In a table**, press a cell, and then **Drill down** below the table. If the question lists rows, only the rows with the same value are offered.
- **On a map**, press a place, and then **Drill down** in its details.

### What changed?

A number went down. Which part of it did? Press the period in a chart over time, and choose **What changed?**. It compares June with May, and lists which countries, channels or other groups the difference comes from.

- **Plotgres tries up to four columns** that probably have few values, one after another. The one that says the most is first. Choose any other column below **Compare by**, and another period below **Compare with**. If no column probably has few values, both numbers are there, and you choose the column.
- **The parts add up to the whole change.** The eight largest have a line of their own, and the others share one. The last line has all of them together.
- **Press a number** to see its rows. **Show all periods by country** opens the question over time, split by that column.
- **It shows where the change is, and not why it happened.** That Italy has fewer orders does not say what happened in Italy.
- **A period that is not over** is marked. Then only its days up to today are compared, with as many of the other period. If that one is shorter, such as February, both have its number of days. Of two months that are over, the page says if one is longer.
- **All filters count for both periods.** With a filter on the same date, such as the last 30 days, one of the periods can be there only in part. The page says so.

It is there for counts and sums in questions made without SQL, and needs the access level Explore. Averages, shares, running totals and numbers of different values do not add up: the average of all countries is not the sum of their averages. So they do not have it. Neither do questions about who comes back, and those that make a group for each value of a list.

### Choose what a click does

While you edit a dashboard, choose **What a click does** in the menu of a card.

| | What happens |
|---|---|
| **Offer drill-down** | The menu above. Every card begins with it. For a question in SQL, it is called **Nothing** |
| **Filter this dashboard** | The value goes into the filters that you choose. The same click again takes it out, and so does Back |
| **Open a dashboard** | With its filters set from the values that you choose |
| **Open a question** | With its parameters set in the same way |
| **Show the rows behind it** | At once, without the menu. Only for questions made without SQL |
| **Nothing** | |

- **Choose a column for each filter**, as for a [link in a cell](#links-in-cells). The filters of the dashboard on which you are do not go along to the other page.
- **For a period**, such as a month in a chart, use a filter for a period: it gets all days of the month. In SQL, nobody knows whether 1 July stands for a day or a month, so you say it. A filter for a date gets the first day.
- **"Other" needs a filter with several values**, and works for up to 100 of them.
- **A value that is missing, or an empty text, does nothing**, because a filter cannot look for it. The page says so.
- **If something is gone**, such as the filter, the column or the other dashboard, a click does nothing until you choose again. If the other dashboard or question is in the archive, it works again once somebody restores it.
- **Only people who can open the target** can go there. If it is in your personal folder, move it to a folder of the team first.

**Questions in SQL.** Plotgres does not guess from SQL which rows are behind a value: a wrong guess looks like a right answer. Make a question that lists the rows, with a parameter for the value, and let a click open it. This is also the way to show rows to viewers, with only the columns that are meant for them.

### Where a click does something

| | What you press |
|---|---|
| Lines and areas | Anywhere. The nearest point of the nearest line counts |
| Bars, slices, dots | The bar, the slice or the dot. Above a single bar or a stack is fine too |
| Lines over bars, a second axis | The bar or the line. Each belongs to its own column |
| Pivot table | A cell. Totals and headings do nothing |
| Cohorts | Nothing yet |
| KPI card, gauge and large numbers | The number |
| Funnel, box plot, histogram | A step, a box or a bar |
| Sankey diagram | A flow. A name too, if all its flows go in the same direction |
| Table | A cell. With one of the actions above, one press is enough. A link in a cell comes first |
| Map, map of regions | The button in the details of a place |

Goals, the legend and the full screen do nothing. While somebody edits the dashboard, nor does anything else.

**With the keyboard**, go to a chart with Tab. The arrow keys go through its parts and say each one, and Enter does what a click does. In a table, Enter follows an action, and the space bar opens the cell. **On a phone**, the menu is at the lower edge.

Visitors of a [public link](sharing.md) and of another site can only filter the page that they see.

## Schedules

Open a saved question that you may edit, and choose **Schedule** in its menu: every few minutes, every hour, every day, on chosen days or every month, with a time and a time zone. The question then runs by itself, and its result is stored. Everyone who may open the question sees it at once, also on dashboards.

- **Above the result** you see from when it is, such as "From 07:00 today", and when the question runs next. **Run now** gets a new result, for everyone. On a dashboard, each card with a schedule has a button for that, and says when its result is from. **Live** means that the card just ran.
- **Old** means that there should be a newer result by now. The last run failed or is late, and the earlier result stays. You see the reason if you own the schedule or may edit the question. A run that fails because of the query is tried again at the next regular time.
- **A period such as "last 7 days"** means other days tomorrow. Then the stored result is not shown any more: the question runs for the first person who opens it, and that answer is the stored one for everybody else. For a heavy question, choose a time soon after midnight.
- **Only the default values of the parameters are used.** With other values, also from a [filter of a dashboard](#filters-of-a-dashboard), the question runs as always.
- **It runs with your access**, as it is at that time. If you lose the access to the connection, it fails. If you are deactivated, it is paused until an administrator gives the schedule to someone else. Whoever saves the schedule becomes its owner.
- **If you change the SQL, a default or the connection**, the stored result is deleted. A new name or chart keeps it.
- A result that is too large is not stored. Return fewer rows, for example by summarizing them.
- Connections that tell the database who runs a query cannot have schedules, and administrators can turn them off for others.

Administrators see all schedules under **Activity**, with their runs and failures. On some hosts, Plotgres [runs them only when something calls it](configuration.md#due-work). The form for the schedule says so. They can pause one, start it again or give it to someone else. Pausing does not stop an editor from removing the schedule and making a new one. To forbid schedules for a connection, choose **Do not store results** in its settings.

## Alerts

An alert runs a question at certain times, and tells people when its result needs attention. Everyone who may open a saved question can make one: press the bell on its page. On a phone, **Alerts** can be in the menu. All your alerts are under **Alerts** in the navigation, where **New alert** asks for the question first.

**Choose what to look for.** [Alerts from a query](guides/postgresql-alerts.md) has some to begin with:

| Condition | It is met when |
|---|---|
| A number is above, below or outside of a range | the value of a column is, in [the row that you choose](#the-row-that-counts). A value that equals the limit is still normal |
| The question returns rows | there is at least one, for example of a question for orders that failed |
| The question returns no rows | there is none, for example of a question for the backups of today |
| The question fails | PostgreSQL returns an error for the query, the query takes longer than the connection allows, or the database cannot be reached |

**Try it** runs the question now and shows what the alert would find. It also says which row it read: `593 on Dec 2026`. Nothing is sent. The columns of the last result are offered. If there is none, the question runs once to find them.

Plotgres suggests a name from the question and the condition. It is used only if you press it, because every message has the name.

### The row that counts

If the result is a time series, a new alert reads the row with the **latest** date, wherever it is in the result. For anything else, such as a list of servers with the time when each was last seen, it reads the **first row** in the order of the question. You can always choose the other one, or another column of dates.

A time series is the same as [in a report](#reports): periods of the builder, a chart over dates, or dates in order with nothing but numbers, money and durations beside them. A text or a boolean beside the dates can also belong to a list, so a new alert then reads the first row. If that is the oldest one by a column of dates and a later one is there, the form says so, and **Try it** shows its date. That is a hint to choose the latest row, or to sort the question. For a list, **Keep the first row** ends it.

**The latest is the latest date up to now.** Later dates, such as those of a forecast or of a calendar that goes on to the end of the month, do not count. A period that has begun counts, also while it is not over. Charts and reports use the same rule.

**Now** is what the clock of the data server shows when the query begins, for alerts and reports. Programs that write rows can have a clock that is a little ahead, so a time that is less than a minute later still counts, unless it is a whole minute, as the beginning of the next hour or day is. Two things to know:

- A column of the type `timestamp without time zone` does not say where its times are. Plotgres takes them for times in the time zone of the connection. If they are in UTC and the connection is west of it, the newest hours count as later, and the alert reads an older row. Set the time zone of the connection to UTC, or convert the column, as in `at AT TIME ZONE 'UTC'`.
- Charts use the clock of the browser. If that is wrong, a chart can show another latest value than an alert.

- An alert on a number **below** a limit can so be met at the beginning of each month, when little has happened yet. Filter the present month out in the question if you do not want that. The value then says “not over yet”, also for periods of SQL, which Plotgres knows as [charts](#charts) do.
- Rows whose date is `NULL` do not count. If the result has only one row and that has no date, it is read all the same, as for a count that found nothing.
- In some cases nobody can say which row is the latest. Then the check fails, and says why:
  - Several rows have the latest date, with different numbers. Let the question return one row for each date, or filter it.
  - A date is `infinity`, which often means “still valid”.
  - Every date is after now.
  - Rows are missing, because the result reached the limit of the connection or of the question. The check works if the question sorts by that date before anything else, with the newest first. In SQL, name the column of the result, as in `ORDER BY day DESC`, without its table: Plotgres does not recognize `ORDER BY o.day DESC`.

Plotgres sees a limit only at the end of the SQL. One inside, as in `FROM (SELECT … ORDER BY day LIMIT 100)`, is a part of what you ask.

Alerts from before this choice, up to version 0.2.0, go on reading the first row. If that was the oldest one at the last check, the list and the form say so, and **Check the latest row** changes it. If you do mean the first row, **Keep the first row** ends the notice for this alert.

### What else to know

- **If Plotgres cannot tell**, the check has failed, and is never counted as normal. This happens if the value is `NULL` or a text, if there is no row or no such column, or if the question fails and the alert looks for something else. It also happens if the query did not run because of Plotgres, for example because of its limits, a parameter without a default, or a question [without SQL](#visual-query-builder) whose columns are gone. That is not "the question fails". Use `coalesce(…, 0)` in the query if `NULL` means zero to you, and `::numeric` for numbers that are stored as text.
- **Messages.** Recipients are told once when the condition is met, at every check, or again after a pause. They are also told when an alert cannot be checked, and once when all is normal again. A recipient whom you add while the condition is met is told at the next check. They go to email addresses, which needs [a mail server](configuration.md#email), and to the [channels of Slack](configuration.md#slack), the [channels of Microsoft Teams](configuration.md#microsoft-teams) and the [webhooks](configuration.md#webhooks) that an administrator allows. Without recipients, the alert only shows its state in the list.
- **If a message cannot be sent**, the recipient is told again at a later check that still needs attention, at most once a day.
- **At most 200 messages a day** come from all alerts of a person together. Those above that are not sent. The alert and its history say so, and the recipients are told once there is room.
- **Recipients may have no access to Plotgres.** A message has the name of the alert, your name and a link, so do not write a secret into the name. The name of the question, the condition and the value with the date of its row are in it only if you choose them, under **What messages say besides the name**. **Use this name** takes a name that has the question and the condition in it.
- **Mute** stops the messages until a time, and the checks go on. If the condition is still met afterwards, recipients are told then. **Pause** stops the checks too.
- **The history** shows each check, its value with the date of the row, and whether the messages were sent. If somebody cancels the query of a check, it says nothing: nobody is told, and the state stays.
- **Only the default values of the parameters are used**, as for [schedules](#schedules).
- **It runs with your access**, as it is at that time. If you lose it, the checks fail and nothing is sent any more. If you are deactivated, the alert is paused until an administrator gives it to someone else.
- A new condition begins anew: what was found before does not count.
- Connections that tell the database who runs a query cannot have alerts. If an administrator does not allow stored results for a connection, messages and the history have no values. If a question moves to another connection, earlier values keep the rules of the one that they came from.

Only you and administrators see your alerts. Administrators see all of them under **Alerts**, and can pause one, delete it or give it to someone else. The recipients stay then.

## Reports

A report sends a dashboard to people regularly, by email, to Slack or Microsoft Teams, or to a webhook. Everyone who may open a dashboard can make one: press the envelope on its page. On a phone, **Reports** is in the menu. All your reports are under **Reports** in the navigation, where **New report** asks for the dashboard first. [SQL reports by email](guides/sql-reports-by-email.md) says what makes a report useful.

- **Filters.** A new report begins with the values that are on the screen. A field that you leave empty has the default of the dashboard, as it is on the day of the report. If a filter with a value is removed from the dashboard later, nothing is sent until you save the report again.
- **When.** Every hour, every day, on chosen days or every month, at a time in a time zone.
- **To whom.** Up to 10 recipients: email addresses, which need [a mail server](configuration.md#email), and the [channels of Slack](configuration.md#slack), [channels of Microsoft Teams](configuration.md#microsoft-teams) and [webhooks](configuration.md#webhooks) that an administrator allows. **Add me** and **Add a person** fill in the addresses of people with an account here. Viewers can add only themselves this way, and type any other address. Each one gets a message of their own.
- **Recipients may have no access to Plotgres**, and see everything that is in the report. **Preview** shows the email before you save, and **Send a test to me** sends it to your own address.

**What is in an email:**

| Card | In the email |
|---|---|
| A key figure, or a single row with up to 6 numbers | The numbers, large, with the change if the figure compares two, and [which row](#one-number-from-several-rows) a key figure is from |
| A gauge | The number, large, and a picture of the gauge |
| A line, area, bar or pie chart, a funnel, a box plot or a map of regions | A picture of the chart, and a table. A pie begins with its largest slice |
| Everything else | A table |
| A text | The text |

- A table has the first 20 rows and 8 columns, and says how many more there are. Of a time series with the oldest first it has the **last** 20 rows instead, in the same order: “The last 20 of 24 rows”. A time series is a chart over dates, a question of the builder for each month or another period, or a date with nothing but numbers, money and durations beside it. Rows with a date after now are not the latest: “The last 20 of 24 rows up to now. 6 rows after these are not shown.” A result with more rows than the connection or the question allows is shown from its beginning. A period that is not over yet is marked: “Dec 2026, not over yet”. If the dashboard has more than 6 cards, each table has fewer rows, but at least 5. Sort the question so that the important rows come first.
- **A column that is hidden in the table is in no report**, except in the address of a [link](#links-in-cells) that uses it. An alert that includes its value still sends it, and so does a report that was already waiting to be sent when you hid the column. If the number of a key figure or of a gauge is from one, a sentence stands in its place. If only the number that it is compared with is, the comparison is left out. The dashboard still shows both.
- **Pictures** show the whole chart, also if the table has only some of its rows. A box plot has the first 40 boxes, and its table has the number of outliers, but not their list. A map of regions has the numbers of the 10 largest countries below it, and what it could not find is named there. They are in the message, so nothing is loaded when somebody opens it. Whoever cannot see them, or whose mail program blocks them, has a description and the table. There is no picture if
  - the chart uses a column that is hidden in its table. So if you do not want a column in emails, hide it: that a table has room for only 8 columns does not keep the others out of a picture
  - a funnel has more than 25 steps, or no country of a map of regions is known
  - a name has letters other than Latin, Greek or Cyrillic ones, or an emoji
  - rows are missing because of a limit of the connection, or there are more than 10,000 rows, 500 places with bars, or 80,000 points of all series together
  - what the chart draws has more than 4 MB
  - a value has more than 2,000 characters, or a number is too long to be written beside its bar
  - it would have more than 400 KB, or all pictures of the message together more than 1.5 MB

  Then a chart with one series has a bar beside each row, or a small line made of characters. Events and [colour themes](#colour-themes) are not in pictures.
- **CSV files** have all rows, up to 2 MB for each file and 4 MB for all. A file that is cut says so in its last line. They follow the rules of the [export](#export-as-csv).
- **Tables have [their settings](#tables)**: the order and the headings of the columns, their formats, links and colours. A width does not matter there. Hidden columns are neither in the table nor in the file.
- Slack gets the numbers, 10 rows and 5 columns of tables, and a link, but no files and no pictures. Microsoft Teams gets the same with 4 columns.
- A [webhook](webhooks.md) gets what the email shows, as data, without files and pictures.
- **Cards that could not be included** keep their place and say why. The history has more details for you. If a database was not available, the report is tried again for about 15 minutes before it goes out without the card.
- A report runs at most 30 questions, for 5 minutes together.
- Each instance of Plotgres makes one report at a time, and people take turns. If the next time comes before a report could be made, or you change its schedule before, the history has it as **Missed**, with the reason.

**What ends or changes a report:**

- **It runs with your access**, as it is at that time. Cards that you may not see any more are missing. If none is left, nothing is sent. If you are deactivated, the report is paused until an administrator gives it to someone else.
- **If its dashboard is deleted**, the report is paused, and goes on when someone restores the dashboard from the archive. If the dashboard is moved to a personal folder, only the reports of the owner of the dashboard are still sent, and not those of anybody else, not even of administrators.
- **Pause** stops it, and drops what waits to be sent. So do other values of the filters. Other changes drop only the messages that they concern, such as those to a recipient whom you remove.
- Connections that tell the database who runs a query, and those where an administrator does not allow stored results, cannot be in a report.
- All reports of a person together send at most 200 messages a day.

Only you and administrators see your reports. Administrators see all of them under **Reports**, and can pause one, delete it or give it to someone else. The recipients stay then.

## Share a dashboard

**Share**, above a dashboard, has the address for people with an account. If an administrator allows it, you can also make a public link for everybody else, and show the dashboard in another site. See [Share a dashboard](sharing.md). Another site can also show each of its visitors [only their own rows](embedding.md).

## Export as CSV

**Export as CSV**, above the result, runs the question again and saves the whole result, not only the rows on the screen. If the result on the screen was stored by a schedule, the file has exactly that one, unless it was cut at a limit. Everyone who may open a question may also export it. The file has the name of the question, or `result` if it was not saved as it is.

- **An export has its own limits**: 1,000,000 rows or 1,000 MB, unless [the server is set differently](configuration.md#all-settings). The time limit of the connection applies too.
- **Look at the last row.** If it starts with `INCOMPLETE:`, the export reached a limit and rows are missing. If an export fails, you get an error, and normally no file.
- `NULL` is an empty field. An empty text is `""`. In a file with a single column, both are `""`.
- **Formulas.** A text that a spreadsheet would run as a formula gets a `'` in front. This is safe only if the spreadsheet separates the fields at commas. In some countries it separates them at semicolons. Then the second half of a text such as `a;=1+1` can become a cell of its own, and a formula. If other people can write into the data, do not open the file with a double click. Import it, and choose the comma as the only separator.

<a id="export-to-excel"></a>

## Export as Excel

**Export as Excel**, beside it, makes a workbook with the same limits. It looks as the table on your screen: hidden columns are missing, and the others have their order, headings, widths and formats. For every column under its own name, export as CSV.

- **Numbers, dates, times and booleans are real ones**, so you can calculate and sort. Money, durations and everything else are texts. `NULL` is an empty cell.
- **A text never becomes a formula**, also not when somebody edits its cell.
- Links and colours are not in the file. A short format such as 1.2M becomes the whole number.

Excel cannot keep everything that PostgreSQL has. If a file has something of this, a sheet **Notes** says so:

- **Long numbers.** Excel keeps 15 digits. A longer whole number, such as an identifier, stays a text with all its digits, and sums leave it out. A number with more digits after the point is rounded.
- **Dates** before March 1900 and after the year 9999 are texts, and so is `infinity`.
- **Time zones.** Excel has none. Times are those of a clock in the time zone of the connection. Fractions below a millisecond can get lost.
- **More than 1,048,575 rows** go on in another sheet.
- **A text** with more than 32,767 characters is cut.
- **Many formats.** If more than 150 different ones have a text before or after the number, such as `€`, the columns after these show only the number.

## Query plans

**Explain**, below the editor, shows how PostgreSQL answers a query. It explains the selected SQL, or everything.

- **Explain** only estimates. The query does not run.
- **Explain with ANALYZE** runs the query and measures each step. It takes as long as the query.

The plan is a table. Each step stands above the steps whose rows it uses. **Own time** is the time of a step without the steps below it, so look for the longest bar. Only **Explain with ANALYZE** measures it. Plotgres also warns about three things:

- A step reads a whole table of 100,000 rows or more. If the query needs only a few of them, an index can help.
- A step fetches all of a table of 10,000 rows or more from [another database](combine-databases.md#keep-it-fast).
- The number of rows was very different from the estimate, at least ten times. `ANALYZE` of the table updates its statistics. An administrator of the database has to run it, because Plotgres only reads.

## Your recent queries

**Recent queries** lists what you ran, without the queries behind lists of values, newest first, with the result and the time of each query. Choose one to put its SQL back into the editor. It replaces what is there. From a question that is built, it opens as a new one.

- **Search** finds queries by words in their SQL, and by the name of the saved question that ran. All words have to be there, in any order. You can also see only the queries of one connection.
- You see only your own queries. Those whose SQL you may not see any more are neither in the list nor found: you lost the access to the connection, or the question became private to someone else.
- The history has the SQL, but neither the results nor the values of parameters.
- Administrators see the queries of everybody. Old ones are deleted, by default after 90 days. Do not write secrets into a query.
