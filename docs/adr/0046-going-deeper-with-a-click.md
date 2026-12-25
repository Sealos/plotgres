# 46. Going deeper with a click

Status: accepted. It builds on [29](0029-tables.md), [32](0032-calculations-and-questions-as-a-source.md) and [43](0043-lists-that-a-link-does-not-show.md).

## Context

A number on a dashboard raises the next question: which orders are these, how was it day by day, what about the other countries. Until now, only a link in a column of a table led further. A click on a chart should do so too: filter the dashboard, open another dashboard or question with the value, or show the rows behind it.

Three things can go wrong. The rows can be others than those that the number is made of, without anybody noticing. A click can do something that nobody expected. And a click on a page for strangers can become a way around its limits.

## What a click stands for

**A part of a chart stands for rows of the result**, and never for its label. A bar that adds up several rows stands for all of them, and "Other" for the rows of all groups in it. From these rows come the values of each column, as PostgreSQL wrote them.

- **NULL and an empty text are two values.** A group of NULL asks for `IS NULL`.
- **If the rows of the part do not tell exactly which groups it has, there is no answer**, and the menu says why. If the result was cut at a limit, a bar that adds up several rows stands for those that arrived, as the number does: if January has only the orders that are new and paid, these are the rows. If the rows cannot be named without others that may be missing, there is no answer.
- At most 1,000 values, as in every list.

## What a card does

An editor chooses one of these for each card with a question:

| | What happens |
|---|---|
| **Offer next steps**, the default | For a question made without SQL: a menu. Nothing changes until somebody chooses. For a question in SQL: nothing |
| **Filter this dashboard** | The value goes into one or more filters. The same click again takes it out |
| **Open a dashboard** | With filters set from the part |
| **Open a question** | With parameters set from the part |
| **Show the rows behind it** | Only for questions made without SQL |
| **Nothing** | |

- **The default never changes a page by itself**, and a dashboard in SQL works as before. So nobody who updates is surprised.
- **The setting belongs to the card and not to the question.** The filters are those of this dashboard, and the same question can stand on two.
- **Values name columns of the result**, as links in tables do. If a column, a filter, a parameter or the target is gone, a click does nothing: without one of its values, the target would show more than the click says. Editors read what is missing where they set it.
- **One target**, and no list of actions. Two things after one click are hard to foresee.
- **The filters of the dashboard are not handed on to the target.** Only what the editor chose is. To guess by names would be wrong where two filters share a name and mean something else.

### Values and types

A value goes into the address of the page, like one that somebody typed, and is bound as a typed parameter. It never becomes SQL. A value that the filter cannot take, such as `n/a` for a number, does nothing and says so.

- **A filter cannot ask for NULL or for an empty text**: for both, an empty field means "no filter". So such a part does nothing with a filter, and a message says that. The rows behind it can be shown.
- **"Other" needs a filter with several values.**
- **A period needs a filter for a period.** July as a bar is `2026-07-01..2026-07-31`, and not its first day. For a question made without SQL, Plotgres knows what the dates were cut to. For one in SQL, the editor says it: day, week, month, quarter or year. A filter for a date gets the first day, as a link in a table does.

## The rows behind a value

`POST /api/connections/{id}/builder/run` and `/export` take `behind`: which columns of the definition have which values. The server compiles the definition again, with the columns of its tables in place of the calculations.

- **The condition uses the same expression as the group**: `date_trunc('month', "ordered_at") = $1`, or `… IS NULL`. So it is right for every type that can form a group, also for times with time zones, days on which the clocks change, ranges, arrays and values in JSON. A condition of another shape, such as from the first to the last day, would be nearly always right.
- **Places of PostGIS never have rows behind them.** The page shows them as GeoJSON in longitude and latitude, rounded and sometimes simplified, which is not what the column has. The builder makes no groups of places, so there is no number that stands for one. In a list, a place has no step “only this value” either, except where there is none. `TestClicksOnPlacesOfPostGIS` keeps it so.
- For a group of each element of a list, a row counts if its list has the element.
- The filters of the question stay, with the values that the card had. They are in parentheses if one of them is enough.
- **It is the group that counts**, also for a running total or a share: these are the rows of July, and not of all months before it.
- **The history has the query with `{{clicked_1}}` in the place of the value**, because a value that somebody pressed can be a name or an address. The history has no values of parameters either. **A next step is different**: “Only alice@example.com” makes a question with an ordinary filter, and its SQL in the history has the value. That is the same as setting this filter by hand, and a question that hid its own filter could not be understood.
- At most 1,000 rows are shown. The table says if there are more, and the file has them all, up to the limits of an export.

**It needs the level `explore`**, as the preview of a table does, whatever the card says. The rows have columns that no question shows, such as the address of a customer. A viewer would see them because of a click that an editor did not think through. Whoever wants to show rows to everybody makes a question that lists them, with the columns that are meant for it, and opens that with the value.

**There is no such thing for SQL.** To find the rows, Plotgres would have to understand the query: its joins, its parts and its functions. A wrong guess looks exactly like a right answer. The settings of the card say that, and what to do instead.

## Next steps

For a question made without SQL, `POST /api/connections/{id}/builder/steps` answers with a few new definitions:

- **By a finer period**: January by day, if the part has a period. Year goes to month, quarter to month, month and week to day, day to hour.
- **Split by another column**: at most three, chosen by what is known without reading the table: the types with few values first, such as an enum, true or false, or a column with a check. Never a key, a name of a person or a column where every row is different. Nor one that a filter keeps at a single value, because that would be one bar: the request has the values that the filters had.
- **Only this value**: if the part has several groups, the same question with one of them fixed.

These are ordinary questions that are not saved, with ordinary filters, so people can go on changing them. Where an ordinary filter cannot say exactly the same as the group, there is no such step. An example is the text of an interval, or a question where one of several groups of filters is enough. What the filters were set to becomes the default of the new question.

An ordinary filter for a day differs from the group of that day in one case, which the package `builder` describes: where clocks go back at midnight, as in Havana. The rows behind a value do not have this limit.

A list of rows has no groups. There, a cell offers only the rows with the same value.

## Who may know what

- **Setting a target needs access to it now.** One that is hidden and one that does not exist give the same answer. What a card has already can stay, also if whoever saves the dashboard cannot see it.
- **A click works for somebody only if they can open the target.** Otherwise the page says nothing of it. Editors of the dashboard learn that there is a target which they cannot see, without its name. If it is in the archive and they can see it there, they read that and its name. For a question, that needs the level that changes it, as in the list of the archive. Undo and a restore from the archive bring the click back, because the card kept its target.
- **Deleting names what a click opens.** The dialog lists the dashboards where a click opens the question or the dashboard, except those where this person may not know the target.
- **The click of a card that somebody cannot see stays when they save**, whatever they send, as its title does.
- **A target has to be open to all who see the dashboard**: it is in a folder of the team, or both are private to the same person. This is the rule for links in tables.
- **The target checks everything again.** An address with values is no permission.

## Public links and other sites

Visitors get **only the filtering of the page that they see**, and nothing else.

- `dashboards.clickForVisitor` decides it on the server. The click is there only if each of its filters is one that this visitor sees and can change. One that is fixed ([43](0043-lists-that-a-link-does-not-show.md)), signed or hidden ([40](0040-signed-embedding.md)) takes the whole click away, without a word: half of it would show something else than its author meant.
- For people with an account, a filter of the target that acts only on cards which they cannot see is not named either. The click does not work for them then.
- A target, its name, an identifier, the rows and the next steps are never in what visitors get. Neither is a click that names a column which they do not get.
- **The click gives nothing that the filter did not give.** It writes a value into the field that the visitor could fill in by hand. Each request is checked as before, and does not say that it came from a click.

| Attempt | What happens |
|---|---|
| Write a value for a fixed or signed filter into the address, as a click would | The page does not send it, and the server refuses it |
| Learn from the settings of a click that a filter, a list or a dashboard exists | They are not sent |
| Ask for the rows behind a value with a link | The address needs a session and the level `explore` |
| Name a private dashboard as a target, to learn whether it exists | The answer is that of one that does not exist |
| Have a target named that became private later | The name is looked up each time, for whoever asks |

## Keyboard and phones

A canvas has nothing that can have the focus. So a chart that does something on a click is one field: the arrow keys go through its parts and name each one, and Enter does what a click does. Bars in a list, cells of a pivot table and large numbers are buttons. A table already has keys: Enter opens a cell, and the next steps are there. On a phone, the menu opens at the lower edge.

A table and a map keep what a click does there now, which is to choose a cell or a place. A table of a card with a chosen action follows a click, or Enter, and a cell with a link of its own keeps the link. The details of a cell or of a place have a button for the rest.

Cells of [cohorts](0051-cohorts.md) do nothing yet. The full screen and the editor do nothing on a click. Neither do reports, totals, goals and the names of a legend, which switch their series on and off.

## How it is stored

`cards.click` has the kind, with a foreign key for the dashboard or the question. `card_click_values` has a row for each value. Both are typed, and a target that is deleted becomes null. Versions, restoring and copies have them, and the import leaves them alone.

## Alternatives

- **An address with places for values**, as for links in tables. It can lead anywhere, but nobody checks it, and it breaks when something gets another name.
- **Ordinary filters for the rows behind a value.** People could go on changing them. But there is no filter for every group, and where there is none, the feature would be missing without a pattern that people can understand.
- **A question that is made for the rows, with chosen columns, for viewers.** It is what a list question does already, with a name and an owner.
- **Reading the SQL**, for the simple cases. Nobody could tell which ones are simple.
- **The rows of the stored result.** It has the groups and not what they were made of.

## Consequences

- A new kind of chart has to say which rows its parts stand for, in `web/src/charts/model.ts`. Without it, a click does nothing.
- A new column of a definition that forms groups has to be known in `internal/builder/behind.go`.
- Programs cannot set or read a click yet. A change by one keeps it.
