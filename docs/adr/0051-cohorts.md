# 51. Cohorts: who comes back

Status: accepted. It builds on [32](0032-calculations-and-questions-as-a-source.md), [38](0038-kinds-of-charts.md) and [46](0046-going-deeper-with-a-click.md).

## Context

Do new customers come back? A cohort is everybody who came for the first time in the same month or week. The answer is a triangle: a row for each cohort, and a column for each period after it. In SQL it takes two steps and a join, and is easy to get wrong without noticing. The first version should have few choices, and no wrong answer.

## A definition with a cohort

A question of the builder can have a `cohort` in place of columns, sorts and a limit: who, when, weeks or months, and how many. Source, joins, formulas, filters and parameters are those of every built question. So saving, versions, copies, schedules, exports, dashboards, public links and the API did not have to learn anything about it, except to store six columns.

**One number says how much is shown.** With 12 months, these are the newest 12 cohorts, and the first 12 months of each. So the usual case is a triangle, and the result is never longer than 60 times 60 rows. A cohort in which nobody came for the first time does not exist, and has no row.

**Who and when are columns of a table**, and no values inside JSON. This can come later. Another question can prepare them.

## What counts as the first time

It is the first time in the whole table, among the rows that match the filters. There is one exception:

| A filter on | What it does |
|---|---|
| The column that says when | Only chooses which cohorts are shown. Nothing else changes |
| Everything else, such as the country | Counts for the first time and for coming back |

- **Time chooses cohorts.** If "the last 3 months" left out the rows before, everybody would seem to be new. This is the mistake that people make in SQL.
- **A cohort is shown if somebody in it came for the first time at a time that matches, and it is always whole.** A filter from 10 March shows all of March. A cohort of a part of a month would have another size and other shares, with nothing that says so. If the beginning of the month had to match, "the last 7 days" would nearly always be empty.
- **Another filter counts for both.** With "Italy", the first time is the first one in Italy. If it counted only for coming back, somebody who came to Norway first would be in the cohort of a month in which Italy never saw them.
- The interface says this in two sentences below the choices.
- **"Or" between the time and something else is refused.** One is about cohorts and the other one about rows, so nobody could say what it means.
- Joins count like filters: an inner join leaves out rows without a match. Rows that a join repeats change nothing, because different people are counted.

## What is not counted

- A row without somebody, or without a time. An infinite time is none.
- A row with a time after today. An order for next month is not somebody who came.

## Periods

They are those of the calendar, in the time zone of the connection. Weeks begin on Monday, as everywhere in the builder. After the first cut, the SQL calculates with dates and not with times, so changes of the clock have no effect.

| | In the result | On the screen |
|---|---|---|
| Is over | A row, with 0 if nobody came | The number, with a shade |
| Has begun, and is not over | A row, with `is_over` false | Pale and without a shade, with "this month is not over yet" for screen readers. Not in averages |
| Has not begun | No row | An empty cell |

A period that is not over is not compared with others, but it is not hidden either: people look for this month first.

## The query

PostgreSQL does all of the work in one query: who came in which period, the first period of each, the size of each cohort, and how many of its people came in each period. It reads the whole table each time, because the first time can be anywhere. The limits of the connection hold. An index with who and when lets PostgreSQL read that in place of the table, and a [schedule](../daily-use.md#schedules) stores the answer. The guide says both.

The names of the columns are always the same. The query needs no name of a column of the result that somebody could change, and SQL that returns these columns is drawn too. So **Continue in SQL** keeps the triangle.

## The drawing

`cohort` is a kind of visualization, with no drawing of its own: it makes the same `PivotTable` as a pivot table, which got three additions, a column beside the names of the rows, pale cells, and columns that have an average without the rows having one.

It is a kind and not a setting of pivot tables. A pivot table has five columns to choose and four ways to combine them, and nearly every combination would be wrong here. The only choice is percent or number. Like a KPI card, it names no axis. `Reads` in the description of the kind has the columns that it always needs, so visitors of a public link get these and no others.

- **Shades follow the percent**, also if numbers are shown, and go from 0 to 100. So two dashboards with the same shade mean the same. In numbers, a large cohort would be dark because it is large.
- The strongest shade is the 45 percent of pivot tables, on which the text can be read in light and dark.
- **The average counts each person once**: all who came back, of all who could have. The average of the shares would give a cohort with one person the weight of one with a thousand.
- Less than 0.1 percent is written as that, and not as 0.
- **Lines, areas, bars, dots and pivot tables can draw the result too**, with periods and cohorts in fixed places. With more than eight cohorts, a chart shows the newest eight. Elsewhere it keeps the largest groups, but the newest cohorts have the fewest periods and would always be missing. They do not tell which periods are not over.
- **Nothing else can, and nothing is added up.** The sum of percents of different cohorts has no meaning, and a KPI card would show the 100 percent of the first row. So pies, KPI cards, maps, stacks and totals are not offered, and one sentence says why. The server does not save them for a question with a cohort. For SQL with the same columns, which nobody can check before it runs, the page shows the sentence in place of the chart, and visitors read that the card cannot be shown.

## A click does nothing

The rows behind a cell are those of people whose first time was in one period and who came in another one. An ordinary filter cannot say that, so there are no next steps, and `behind` is refused.

## Alternatives

- **The cohort as a column of an ordinary question**: "month of the first time" as a group. It is more general, and could count revenue too. But it needs a filter that knows whether it is meant for the first time or for the row, in every question, and people would have to put the triangle together.
- **All cohorts, with a limit only from a filter.** After some years the newest ones would be below the screen, and most rows would have no empty cell.
- **A period of 30 days since the first time**, in place of the calendar. It is fairer, because somebody who came on the 31st has only one day of their first month. But it is hard to explain, and other tools show months too.
- **The first time from another column**, such as when an account was made. It answers a slightly different question. A later version can have it.

## Consequences

- A definition can now be without columns. Code that reads `columns` for the result asks `Headings` on the server and `resultNames` in the web app.
- Somebody whose first month was a short one had less time to come back. The guide does not hide that the first column is always 100 percent and says nothing.
