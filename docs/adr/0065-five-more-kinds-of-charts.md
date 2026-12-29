# 65. Histograms and four more kinds of charts

Status: accepted

## Context

Histograms, waterfall charts, treemaps, sunbursts and Sankey diagrams were reasons to stay with Metabase or Redash. They follow [ADR 38](0038-kinds-of-charts.md) and [ADR 57](0057-funnels-gauges-boxes-and-regions.md): each is a kind, works wherever a chart does, and can be read with the keyboard, on a phone and on paper.

## Decision

### Histograms

**PostgreSQL counts, and never the browser.** A result has a row limit, and groups counted over a part of the rows look exactly as right as those of all of them. So a histogram draws only groups that the query returns, in the columns `bin_from`, `bin_to` and `value_count`. It refuses a plain list of numbers and says how to get the groups.

- **In the query builder, `histogram` is a part of the definition**, in place of columns, as the box plot is. A setting of a column, as the period of a date, would have been more general. But the width can depend on the smallest and the largest number, which takes a step before the groups, and a column of the result that is a number does not say where its group ends.
- **It has a table of its own**, `builder_histograms`, because a box plot already has its field in the columns of the source.
- **Widths are round.** Without a choice there are about 20 groups. The width is 1, 2 or 5 with zeros, and at least 1 for whole numbers, so that people can read the ends. "About 30 groups" therefore means that there are at most 31.
- **A group has its start and not its end**, so that no number is in two of them. The last group is no exception, which would have needed a sentence to explain it.
- **All of it is exact.** The groups are worked out as `numeric` with a remainder, because a quotient is rounded. A `double precision` becomes a `numeric` through its text: a cast keeps only 15 digits, and a number just below an end could then change its group. So the rows behind a group are always as many as the group says.
- **Groups without a number are not in the result.** A width that is too small would otherwise make millions of rows. The web app draws their places, up to 500.
- **Rows without a number are in the result**, as a last row without ends, and the chart names their count. So are `NaN` and infinity.
- **Dates have no histogram.** Months do not have equal widths, and a bar chart by period does what people want.

**It is a bar chart for ECharts**, whose bars touch each other. So the tooltip, the keyboard, paper and pictures are those of bars. The numbers below stand at the ends of the groups, on an axis of their own.

## Alternatives

- **Groups counted in the browser, with a warning if rows are missing.** People see the picture and not the warning. For a table with more rows than the limit, it would always be wrong.
- **`width_bucket`** returns the number of a group. The ends would still have to be worked out, and it needs the smallest and the largest number also for a fixed width.
- **More groups for more rows**, as some rules of statistics have it. The same question would then have another width every few weeks.
- **An open first or last group**, such as "100 and more". It is useful for numbers with a few that are far away, but its bar would not say how wide it is. A filter does it.

## Consequences

- One number that is far away makes all groups wide. The chart then proposes a filter or a smaller width.
- An imported chart that groups numbers stays a bar chart, because its SQL returns only the start of each group.
