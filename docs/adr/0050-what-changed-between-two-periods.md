# 50. What changed between two periods

Status: accepted. It builds on [46](0046-going-deeper-with-a-click.md).

## Context

June has 412 orders fewer than May. The next question is which part of them is missing: a country, a channel, a kind of customer. Until now, people made a chart for each column and looked for the difference themselves.

Such an answer can mislead in three ways. The parts can fail to add up to the change, without a word. The comparison can be unfair, because June is not over. And a list of parts looks like a reason, which it is not.

## What can be compared

**What changed?** is in the menu of a part of a chart, below the rows behind it. It is there if all of this is true:

- The question is made without SQL, and has exactly one date that forms groups. The part has one period of it.
- The number is a count or a sum of numbers, without a comparison such as a share or a running total.
- It does not ask who comes back. A [cohort](0051-cohorts.md) has the same person in several periods, so its parts do not add up either.
- There is no column that makes a group for each value of a list, because a row can be in several of these groups.

Averages, different values, the smallest and the largest value and shares do not add up. The average of all countries is not the sum of their averages. So the menu does not have it there, and [the guide](../daily-use.md#what-changed) says why. For SQL, Plotgres would have to understand the query, as for the rows behind a value.

## Which periods

The pressed period is compared with **the one right before**, also if the chart has nothing there. People can choose any other one of the chart, before or after.

**All filters count for both periods**, those of the question and those of the dashboard, with the values that they had. A filter on the same date can cut one of the periods: with "the last 30 days", May has only its last days. The page says that such a filter is there. To leave it out would show other numbers than the chart.

**A period that is not over** is marked. Of both, only the days up to today are compared: the first 17 of June with the first 17 of May. If the other month is shorter, both have as many days as that one: 28 on 30 and 31 March, compared with February. On its last day, a period is compared whole only if the other one is as long. Today is in it, and is not over either, which the page says too. Without today, the numbers would not be those of the chart, and there would be nothing to compare on the first day. For a single day or hour, there is only the mark, and also for one that has not begun. Two periods that are over are compared whole, as in the chart. If one has more days, the page says how many. The server says which day it is in the time zone of the connection. The rows behind a number of the comparison are those of the same days.

## The parts

One query gives both periods for each value of a column. `internal/builder/compare.go` writes it:

1. The amount for each value and each period, with the expressions, joins and filters of the question. The condition for the period is the one of the rows behind a value, so it is right for every type and time zone.
2. The change of each value, and its place by the size of the change.
3. A row for each of the first eight, and **one for all others together**.

- **PostgreSQL adds up the others**, and nothing is left out at a limit. So the rows are always the whole change, however many values there are. The page adds them up again and shows the result below them, with all digits.
- **Amounts are added as `numeric`.** A sum of `real` or `double precision` is taken as PostgreSQL writes it, with 15 digits. So the parts add up here too, and the total can differ from the chart in the last digits.
- **A value that is only in one of the periods** changes from or to nothing. NULL and an empty text are two values.
- **A join that repeats rows** repeats them in the chart too. The parts add up to the number that people see there.
- Numbers that are not finite have no parts. The page says that they cannot be added up.

Values are listed by the size of their change, whatever its direction. If one has +500 and another one −480, both are at the top, and a sentence says that they go against each other. There are no percentages of the whole change: here they would be 2,500 % and −2,400 %.

## Which columns

**At most four are tried**, chosen as for the [next steps](0046-going-deeper-with-a-click.md#next-steps), without reading the table: first those by which the question already makes groups, then those that surely or probably have few values. Never a key, a name of a person or a free text. Every other column that can form groups can be chosen, also one with many values, because the others share a row. Only the primary key cannot, nor a column that a filter keeps at a single value.

**Both numbers are always there.** If no column probably has few values, one query compares by the group that the part fixes, which is a single line, and people choose a column themselves. Without such a group, the first column is compared.

**They are ordered by how much a few of their values explain.** If the change had nothing to do with a column, each value would have a part of it that fits its size before. The score of a column is how far its three values furthest from that are away, together. All columns split the same change, so the scores can be compared.

- A column with a single value has all of the change, and says nothing. Its score is zero.
- A column whose values all fell by the same tenth gets zero too.
- Values that go against each other have a high score, also if the total did not change.

The share of the largest parts, which is the obvious measure, would put the first two on top.

## Queries

- **One after another**, and each result is shown when it is there. A comparison takes at most one place of the connection for each person who asks, with its limits for time and rows. It can be stopped, and stops when the dialog closes.
- **After a query that failed or was stopped, no other one starts by itself.** One that took too long would probably be followed by three more.
- The order of the columns changes once, when all are there, and not any more after somebody chose or used one.
- They are runs like others, through `POST /api/connections/{id}/builder/run` with `compare`. So the level, its end while a query runs, the limits and the history need no rules of their own. Nothing is stored.

## What the page says

- **Where, and never why.** The headline has the numbers, the sentence below it the largest part, and a line that this is not the reason.
- **Less is not always worse.** So there is no red and no green. Bars go to the left or to the right in one colour, and each number has a sign and a word, "down" or "up".
- The parts are a table with headings, for screen readers and for the keyboard. Each number in it is a button for the rows behind it. The row of the others has none: which values they are is not known on the page.
- **Show all periods by country** opens the question over time, split by the column, as a question that is not saved. It is there if ordinary filters can say the same as the part.

## Who may use it

It needs the level `explore`, as the rows behind a value. The columns can be ones that no question shows. Visitors of public links and of other sites never get it: they have no menu, and the address needs a session. The history has `{{clicked_1}}` in the place of each period and value.

## Alternatives

- **All columns at once.** It would find more, and be slow for large tables. Four queries are what a dashboard with four cards needs.
- **Combinations of columns**, such as Italy on the phone. There are very many, and many of them look important by chance.
- **Only the largest groups, without the others.** The usual way, and the parts then do not add up.
- **Looking for the reason**, with statistics or a language model. Neither can know that a shop was closed.
- **One query for all columns with `GROUPING SETS`.** It reads the table once, but nothing is there before all of it is, and it takes much more memory.

## Consequences

- A new kind of calculation that adds up has to be allowed in `Definition.addsUp`.
- The parts of an answer belong to the moment of its query. While rows are added, two columns can have slightly different totals. Each of them adds up on its own.
- A question can have a limit for its rows. The comparison has none, so its numbers can be larger than those of a chart that was cut. The page says so.
- For a chart from a stored result, the comparison has the rows of now, and says so.
