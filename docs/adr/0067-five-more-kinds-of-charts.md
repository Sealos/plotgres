# 67. Histograms and four more kinds of charts

Status: accepted

## Context

People coming from Metabase or Redash miss histograms, waterfall charts, treemaps, sunbursts and Sankey diagrams. We add them one at a time, following [ADR 38](0038-kinds-of-charts.md) and [ADR 57](0057-funnels-gauges-boxes-and-regions.md): each one is a kind that works everywhere a chart does, including phones, paper and screen readers.

## Decision

### Histograms

PostgreSQL does the counting. If the browser counted the rows of a result, a table larger than the row limit would give a chart that looks fine and is wrong. So a histogram only draws groups that the query returns, in the columns `bin_from`, `bin_to` and `value_count`. Given a plain list of numbers, it explains how to get the groups instead.

In the query builder, `histogram` takes the place of the columns, like `box` does for a box plot. We also looked at making the group width a setting of a column, next to the period of a date. That would be more general, but the automatic width depends on the smallest and largest value, which needs a query step before the grouping, and one column cannot hold both ends of a group. The field is stored in its own table, `builder_histograms`.

Without a chosen width, Plotgres aims for about 20 groups and rounds the width up to 1, 2 or 5 times a power of ten, so the borders are easy to read. Whole numbers never get a width below 1. A group includes its lower border and not its upper one, and the last group follows the same rule.

Grouping is done in `numeric`, using the remainder, because a quotient would be rounded. A `double precision` value is converted through its text, since a direct cast keeps only 15 digits and could move a value into the next group. This way the rows behind a bar always match its count. Splitting a bar by another column uses ordinary filters, and we leave that option out when a `real` or `double precision` column cannot represent the borders exactly.

Empty groups are not part of the result, because a width that is far too small would otherwise produce millions of rows. The web app fills them in, up to 500 groups. Rows without a value come back as one extra row without borders, so the chart can say how many there are.

There is no histogram for dates. Months differ in length, and a bar chart by period already covers it.

ECharts draws it as a bar chart without gaps, with the group borders on a separate axis. Tooltips, keyboard, paper and exported pictures work as they do for bars.

## Alternatives

- Counting in the browser and showing a warning when rows are missing. People look at the chart, not the warning.
- `width_bucket` only returns the number of a group, so we would still have to work out the borders.
- Rules from statistics that add groups as the table grows. The same question would then change its width every few weeks.
- An open-ended last group such as "100 and more". Its bar would not show how wide it really is. A filter does the job.

## Consequences

- One far-off value makes all groups wide. The chart suggests a filter or a smaller width when that happens.
- Charts imported from Metabase that group numbers stay bar charts, because their SQL returns only the lower border of each group.
