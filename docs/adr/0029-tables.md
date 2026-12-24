# 29. Tables with settings, links and Excel

Status: accepted

## Context

A table showed what PostgreSQL returned: every column, in the order and with the names of the query. People expect to arrange a table without changing the query, to see at a glance what is wrong, to go on from a value, and to calculate with it in a spreadsheet. The same table is on dashboards, behind public links and in emails, where strangers can read it.

## Decision

**The settings belong to the question**, in its visualization, and name columns of the result. A card has none of its own, so a table looks the same everywhere. They are typed columns and child tables: every setting has a known shape, and links refer to dashboards and filters with foreign keys, so a new name breaks nothing and a deletion is noticed.

- A column without settings looks as before. Only columns that somebody changed are stored, unless some were moved. So a query can get new columns, and each of these follows the one before it in the result.
- Names are all that SQL gives a result. A new name in the query loses the settings. The builder knows its columns, so there the settings follow.
- If several columns have one name, nobody knows which one is meant. Hiding is the exception: it hides them all, because the other mistake would show what somebody wanted to hide.

**Hidden is not secret, but strangers do not get it.** Whoever may open a question can run it, so hiding is only a matter of space there. A visitor with a public link does not get hidden columns, neither their values nor their names, and the files of a report do not have them, because the author will expect that. If a visible link has a hidden column in its address, visitors would read it there anyway, so they get it, as long as the link can be drawn.

**Links**

- An address is written by the author of the question, with the protocol and the host. Values can stand only behind the host, and are encoded. An address whose path a value would lead elsewhere, with `..`, is no link. So a value in the database can choose a page of the site that the author chose, and nothing else.
- A value can also be the whole address, if it starts with `http://` or `https://` and has no name or password before its host. It is shown as it is, so people see where it leads. Nothing else is a link: no script, no file, no path.
- A link to a dashboard is not an address but an identifier with filters. It works only if everybody who may open the question may also open the dashboard, which is decided from where both are and not for each person. If a filter is gone, there is no link, because the dashboard would then show more than the link says.
- Visitors get no links into Plotgres. They could not open them, and an identifier or a name would tell them that something exists.
- The server and the web app each build the addresses, the server for emails. They are tested with the same table of cases, also for attacks.

**Colours are rules, not scales.** "Red below 10" says what it means and works for texts too. There are five colours with a name, which have enough contrast in light and dark. A value is always readable without its colour. A scale from the smallest to the largest value would need all rows, and could be added beside the rules.

**Excel**

- `internal/xlsx` writes the file with `archive/zip` and texts of XML, in about 500 lines. Libraries for it are many times larger, keep a sheet in memory or in temporary files, and bring features that nobody here needs.
- Rows are compressed and sent as they arrive. What is about the whole file comes at its end, which ZIP allows. So memory does not depend on the size. If a query fails, the connection is cut, and a file without its end cannot be opened.
- Texts are cells of the type text, which are never a formula, and the ones that look like one are marked so that they stay texts when somebody edits them. Links are not in the file, because Excel has them only as formulas or as a list that would have to stay in memory.
- A number becomes one of Excel only if Excel keeps it: it has 15 digits. A longer whole number is most often an identifier, so it stays a text. Fractions are rounded, because an average of PostgreSQL has more digits than anybody needs, and as a text it would be useless.
- Dates before March 1900 stay texts. Excel has a 29 February 1900 that never was, and programs disagree about the days before.
- Excel has room for about 200 formats in a file. Each is written once, and if too many have a text before or after the number, the rest lose that text, but not their digits.
- What was changed is counted and said on a sheet of its own. A note in the documentation alone would not reach the person who gets the file.
- The file has the columns of the table, and a CSV file those of the query. One is for reading and the other for programs.

## Consequences

- Whoever adds a setting has to do it in `looks.ts`, in `internal/questions`, in reports and in the export.
- A setting is about a name. If an alias changes in the SQL, a column that was hidden can be seen, also by visitors. The documentation says so.
- Another kind of visualization keeps the settings of its table, and has nothing to do with them.
