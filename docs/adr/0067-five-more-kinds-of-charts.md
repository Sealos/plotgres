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

## Alternatives

- Counting in the browser and showing a warning when rows are missing. People look at the chart, not the warning.
- `width_bucket` only returns the number of a group, so we would still have to work out the borders.
- Rules from statistics that add groups as the table grows. The same question would then change its width every few weeks.
- An open-ended last group such as "100 and more". Its bar would not show how wide it really is. A filter does the job.
- A treemap that shows negative values with their absolute size, as Metabase does if all of them are negative. A loss would look like a gain.
- Leaving the outer rings empty where a path has `NULL`, as Redash does. In other charts `NULL` is a value with a name, and a gap would not say how much is behind it.

## Consequences

- One far-off value makes all groups wide. The chart suggests a filter or a smaller width when that happens.
- Charts imported from Metabase that group numbers stay bar charts, because their SQL returns only the lower border of each group.
