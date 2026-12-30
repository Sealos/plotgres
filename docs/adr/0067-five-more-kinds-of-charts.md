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

### Waterfall charts

The result has one row per step with its change, and the steps are drawn in the order of the rows. Plotgres adds up the total itself. That is simpler to write in SQL than a total row, and there is no need for a setting that says which rows are totals. The bar at the end uses the existing `show_totals` setting, which is on by default for this kind.

Running totals are added up as decimals, both in the browser and in Go, so what you read is exact. Only the position of a bar is a floating-point number. When rows may be missing because of a limit, we leave the total out, because a sum over part of the rows looks just like the real one.

ECharts has no waterfall series, but it can stack a bar on top of a transparent one. ECharts stacks positive and negative values separately, so a bar that crosses zero is drawn in two parts. We considered drawing our own SVG instead. With ECharts we get the axes, thinned-out names, tooltips, paper and exported pictures for free, and the parts of the stack stay an internal detail: the chart model has a single series, and tooltips, keyboard and screen reader texts only use that.

Up, down and total are blue, gold and violet, which people with a colour vision deficiency can tell apart. We avoided green and red because an increase in costs is not good news. Decreases are also striped, and the numbers above the bars have a sign.

### Treemaps

A treemap has the names of its areas in `x_column`, their sizes in one series, and an optional second level in `group_column`. All of that existed already, so there is no new setting.

The rows become a tree in `treeModel.ts`, and the same in `internal/reports/tree.go` for emails. Rows with the same path are added up. Other charts ask first what to do with several rows for one place, but a treemap is about parts of a sum, so any other answer would make the areas wrong. A value of zero has no area and a negative one cannot have any. Those rows are left out and counted in the note below the chart, along with `NULL`, `NaN` and infinity. They still belong to the rows behind their area, since someone who opens "Clothing" expects to find all of it.

Siblings are sorted by size. Once there are too many to tell apart, the small ones are added up as "Other", which knows its rows like every other part. These are the limits:

| | Parts | Why |
|---|---|---|
| One level | 30 | The names tell them apart |
| Two levels, first | 8 | Each block needs a colour, and there are eight |
| Two levels, second | 20 in each block | More would be too small to press in a card of usual size |
| Any | At least 0.2% of the total | About 15 by 15 pixels in such a card. The seven largest siblings stay anyway, or 600 customers of the same size would be one grey area. A single small part keeps its name too, because "Other (1)" says less |

The first level gets its colours from `assignColors`, so a category has the same colour as in other charts. Its parts are a paler step of that colour, mixed with the ground of the chart, and `tokens.test.ts` checks that text can be read on every step. With 30 areas on one level there are not enough colours. The seven largest have one, and the others are grey like "Other".

We lay out the rectangles ourselves with the squarified algorithm, which is about 50 lines, and draw them as elements of the page. ECharts has a treemap, but on a canvas each part would need a second version for screen readers. `squarifyCases.json` makes sure that the web app and the emails divide an area in the same way. A block spends some of its height on its heading, so areas can be compared within a block, but only roughly between two blocks.

In a small card, values disappear first and then names. A name is written in full or not at all. On paper, where nobody can point at an area, the missing ones are listed below.

### Sunbursts

A sunburst uses the same tree as a treemap, with two to four levels. A single level would be a pie, so we ask for a second column. The first two rings are `x_column` and `group_column`, which every other kind with levels has too. For the outer two we added `level_columns`, an array of text on `visualizations`. A table with a row for each level would work as well, but it would need another query and another join for at most two names that have no settings of their own.

The server has to know these columns wherever it asks what a chart uses. `Drawn` drops them for every other kind, so that a treemap that used to be a sunburst does not send an extra column to visitors of a public link. The kinds have a new fact for it, `Levels`.

The limits are tighter than in a treemap, because an arc gets thin quickly: 8 parts in the first ring, 12 inside each part of the other rings, and at least 0.5% of the total, which is less than two degrees. The seven largest siblings always stay.

Rings are drawn as SVG. A name stands on its arc only if all of it fits, level if possible and otherwise turned along the ring or towards the middle, but never upside down. The legend stands beside the rings, or below them in a narrow card. When there is little room, the names on the arcs disappear first, then lines of the legend, and in a very small card the whole legend.

The pictures in emails have patterns on the first ring and in the list beside it, as pies do, so nobody has to compare colours. Names on a pattern are hard to read, so there the first ring has its names only in the list.

### Sankey diagrams

A row is a flow: `x_column` has the name where it starts, `group_column` the one where it ends, and the only series its value. This is what a `GROUP BY` over two columns returns, and Metabase uses the same three columns. A kind has a new property, `flows`, for charts that cannot do without a group.

We draw it ourselves as SVG, with HTML for the names. ECharts has a Sankey series, but it refuses data with circles, and its layout is not available in Go, where the pictures for emails are made. The layout is therefore written twice, in `flowLayout.ts` and `flows.go`, and kept simple enough for that: layers by the longest path, eight sweeps that sort each layer by the average position of its neighbours, and six that move the nodes up or down. The number of rounds is fixed, so no input can keep it busy, and the same rows always give the same picture. `pictureCases.json` compares the positions of both.

Real data has circles, such as visitors who return to the start page. A depth-first search finds the flows that close one, without recursion because a chain can be long. Those flows do not count for the layers and run back below the diagram as dashed lines. The line itself has one width for all of them. Where it touches a name, a small block shows the real size. The search visits large flows first, so it is usually the smaller one of two opposite flows that goes back.

At most 60 names and 200 flows are drawn. A small name with flows in only one direction can join "Other" without changing any other number. A small name in the middle cannot, because "Other" would then seem to connect names that have nothing to do with each other. Its flows are left out, and the note gives their number and sum. If there are so many of those that the largest flows alone would show more of the total, the largest flows are drawn instead.

Negative values have no width. Subtracting them from the opposite flow would be a guess, so they are only counted in the note, as are zero, missing values and rows that lead from a name to itself.

A flow can be pressed to see its rows. A name can be pressed only if all its flows go in one direction and no other row of the result mentions it. Otherwise its rows would need "from A or to A", which the filters behind the menu cannot express.

Below about 110 pixels for each step, the names no longer fit, and the diagram becomes a list of flows with bars. That is also what an email shows for more than five names in a row.

## Alternatives

- Counting in the browser and showing a warning when rows are missing. People look at the chart, not the warning.
- `width_bucket` only returns the number of a group, so we would still have to work out the borders.
- Rules from statistics that add groups as the table grows. The same question would then change its width every few weeks.
- An open-ended last group such as "100 and more". Its bar would not show how wide it really is. A filter does the job.
- A treemap that shows negative values with their absolute size, as Metabase does if all of them are negative. A loss would look like a gain.
- Leaving the outer rings empty where a path has `NULL`, as Redash does. In other charts `NULL` is a value with a name, and a gap would not say how much is behind it.
- Asking people to remove circles from their data, as other tools do. The error only says that there is one, and finding it takes a recursive query.

## Consequences

- A waterfall cannot show subtotals between its steps.
- One far-off value makes all groups wide. The chart suggests a filter or a smaller width when that happens.
- Charts imported from Metabase that group numbers stay bar charts, because their SQL returns only the lower border of each group.
- Sankey diagrams from Redash are imported as tables. It takes the steps from whatever columns the query returns, and the export does not name them.
