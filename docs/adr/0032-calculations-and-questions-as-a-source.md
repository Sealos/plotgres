# 32. Calculations, groups of filters and questions as a source

Status: accepted

## Context

People who do not write SQL could filter, join and summarize. They could not multiply a price by a quantity, ask for "Rome or more than 100", or calculate with the sums of another question. All three have to stay readable as SQL, give the same on PostgreSQL 14 to 18, and leave the questions that exist as they are.

## Formulas

A formula is a number that is made of others in the same row: columns, values inside JSON, fixed numbers and earlier formulas, with plus, minus, times and divided by. It has a name, and is then used like a column: shown, summed up, grouped, filtered and sorted by.

- **It is made of parts and never a text.** Each part is checked and stored in columns of its own. So nothing that a person types can become SQL, and a column that is gone is named at its place.
- **It is worked out from the first part to the last**: 2 plus 3 times 4 is 20, as on a simple calculator and as the panel shows it, with parentheses. The SQL gets parentheses where PostgreSQL would do it otherwise. For another order, a part becomes a formula of its own. The other way, the rules of mathematics, would need parentheses in the panel too.
- **Whole numbers are calculated as `numeric`.** PostgreSQL would answer 1 / 2 with 0, and stop a query when the product of two integers does not fit. With one floating point number, the result is a `double precision`.
- **Dividing by zero gives an empty value**, with `NULLIF`. One bad row should not stop the answer for all others. A fixed zero is refused.
- **If one value is empty, the result is**, as in SQL. For each part, people can count a missing value as 0. Doing so always would make a missing price free.
- **Fixed numbers are written into the SQL**, unlike the values of filters. PostgreSQL takes two bound values for different ones, even if they are the same, and could not group by an expression with one. A number has at most 30 digits on each side of the point and no exponent, and a strict check lets nothing else through. A negative one has parentheses, because two minus signs begin a comment.
- **A sum over a formula of two tables** has a warning about repeated rows if one of the parts that are added up repeats. Price times quantity has a value for each pair of rows, so only a third table can repeat it. In shipping plus price, the shipping of an order is added once for each of its lines, and the warning says so. Parentheses are multiplied out for this: (shipping + price) × quantity has only products. A fixed number belongs to the parts beside it.
- A formula has at most 10 parts and 2,000 characters of SQL, with those inside of it, and a question at most 20.

Calculating between two sums, such as revenue by the number of orders, is no formula: the parts would be from different steps. The question with the sums becomes the source of another one, where they are columns.

## Filters joined with or

All filters have to match, or any of them. Filters that belong together are a group, which counts as one and is joined the other way: `a AND (b OR c)`, or `a OR (b AND c)`.

- Every condition can be written with these two levels. More of them would need a tree in the panel, in the API and in the tables, and are hard to read for everybody.
- The word inside of a group follows from the one outside. If both could be chosen, half of the choices would mean the same as no group.
- **A filter without a value is left out**, as before. The rest of its group stays, and a group of which nothing is left is left out too.
- The panel begins without any of it. **Or another filter** is in the settings of a filter, and the choice between all and any appears with the second one.

## Questions as a source

A built question can start from another built question of the same connection, in the place of a table.

**Its SQL is nested, and not its stored result read.** The result would be in the database of Plotgres, where no query of the connection can reach it. It would also be older, cut at the row limit of the connection, and the same for everybody, also where row-level security gives each person other rows. Nested, PostgreSQL reads the tables once, with the rights of the role and for the person who asks. [Which tables are public](0028-public-tables.md), the limits, stored results, cancelling and the history go on as they are, because there is still one query. If it is slow, it can have a schedule itself.

It is a subquery in `FROM`, indented, with the name that the question had when it was chosen. The names of a `WITH` could be the same as those of the steps that add periods.

| What | What happens |
|---|---|
| **Its parameters** | They have their defaults, as in a schedule. One that is required and has none is a problem that names it. Passing values through would give two questions one form |
| **Its row limit** | It counts, because the source is what it shows on its own. A warning says so, also for the limits of those further below: a list of rows starts with a limit of 1,000. Its order without a limit is left out |
| **It changes** | The next run uses the new one. What is stored for the questions that read it, also through others, is deleted in the same transaction |
| **A column gets another name or goes** | The questions that use it stop, and say which column is missing, as for a table. Nothing is guessed. Whoever edits the source sees beforehand which questions read it |
| **It goes to the archive** | Those that read it stop, and work again when it comes back. If it is deleted for good, an editor has to choose another source |
| **It moves to another connection** | They stop, with that reason |
| **A circle** | It is refused when a question is saved. Changes of what reads what wait for each other, because two at once could make one. At most 5 questions can stand on each other |
| **It adds periods without rows** | They are there. If some are missing, only the source says so, and not what reads it |

**The types of its columns** are derived from the definition, without asking the database. A test compares them with what PostgreSQL says, for thousands of random questions. Foreign keys and unique columns go along, so joins are suggested and repeated rows are noticed.

**Only built questions can be a source.** The SQL that a person wrote is only for people with the level SQL, and whoever has less would see it inside of the new question, in the tab and in errors of PostgreSQL. The types of its columns are known only to the database. Both can be solved, but not without a second way to show and explain a query. A view in the database does the same today.

### Who may see what

To run a question, a person needs to see all that it reads. It is looked up as that person each time: in the browser, for a schedule, an alert or a report as its owner, for a token, and for a visitor of a public link.

- **A source that is hidden and one that does not exist give the same answer**, wherever one can be named. `TestHiddenSources` tries every way.
- **A shared question never reads a private one.** Saving, sharing, moving and giving away are refused if they would lead there, as for the cards of a dashboard. So nothing of a private question gets out through another one, neither its rows nor the names of its columns.
- One that somebody keeps private and that reads a shared question does not stop its owner from making that one private. The owner is not told, and that question stops. It can then still be renamed and shared, as if the source was deleted, because a refusal would say that it is not. Nobody gets rows from it who cannot see the source.
- While a query runs, it ends within about a second when one of the sources goes to the archive or becomes private.
- **What leaves Plotgres by itself**, such as a public link or an alert, also leaves through a source. So a token cannot change it, and the audit log has its changes for each public dashboard.

## Considered

- **A text for formulas**, such as `price * quantity`: faster for some, but it needs a parser, errors with positions, and a decision for each function of PostgreSQL. Whoever can write it can use SQL.
- **Dates in formulas**, such as days between an order and its delivery: wanted, but each pair of types has another result, and infinite dates fail on some versions and not on others. A later step.
- **Joining questions**, not only starting from one: useful, and possible with the same parts. It needs a choice of columns for each side first.
- **Views in the database** for each question: connections only read.
