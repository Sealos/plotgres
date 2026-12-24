# 38. Kinds of charts, two axes and goals

Status: accepted. It extends [3](0003-charting.md).

## Context

Charts needed bars and lines together, a second axis and lines for goals. A heat map and a funnel were asked for as well. And a new kind of chart had to be added in 18 places, of which only some failed if one was forgotten.

## One description for each kind

`internal/questions/kinds.go` has a row for each kind on the server, and `web/src/charts/kinds.ts` one in the web app. A row has facts, such as whether a kind has groups, whether it can be stacked and what a report by email makes of it. Other code asks for the fact, never for the name of the kind. So what visitors get, sizes of cards, time series, reports, checks, the public API and the tools of MCP follow the row.

The two need different facts, so there are two lists. What both need is in `kinds.json` too, and the tests of both compare it with their list. The constraint in the database is the third place, because a released migration never changes. A test asks a real PostgreSQL for each kind.

What only one kind has stays code: how a result becomes a drawing, and the drawing. A table of functions for that would only move it.

## Bars and lines together

There is no kind "combined". A series of a bar chart can be drawn as a line. A new kind would have had two ways to say the same, and every rule for bars twice. A line chart cannot have bars, because then a bar chart with a line would be the same thing under another name.

With groups, all are drawn in the same way: they are the values of one column, and nobody chooses for each of them.

## The second axis

**It can mislead, and we build it anyway.** Two scales have no relation to each other. Whoever chooses them decides where two lines cross, whether they seem to move together, and which one seems to grow faster. Two charts below each other do not have this problem, and are the better choice if there is room. People still want revenue and a rate in one small card, and a missing second axis makes them calculate one of them to fit, which is worse. So the defaults take away as much freedom as possible:

- Both axes have zero, at the same height, and the same number of ticks. This is also so for lines, which otherwise begin where their values do. Nobody can move the end of the right axis. Fixed ends of the left one are possible, and are a decision of a person. The right axis follows them, so zero and the ticks stay together: these are counted from zero and not from a fixed end, which has a number of its own on the left if there is room. That is impossible if the ends leave out zero, which only lines can do, or leave less than a tick for what the right axis has on one side of zero. Then each axis has its own scale, only the ticks of the left one have lines, and the settings and the documentation say so.
- Both axes have a name. Without a title, it is that of their series. In a small card there is no room for it, and the legend says which series is on the right.
- The legend says "right axis" beside a series, and shows whether it is a bar or a line. If both axes have lines, those on the right are dotted. So nobody needs colours to tell them apart.
- In a bar chart, the right axis is only for lines. The heights of bars side by side are compared, whatever the axis says.
- At least one of the series that are drawn is on the left. A chart draws eight, and a visitor of a public link gets no others, so only these decide.
- It is only for another unit. Only people know their units, so Plotgres refuses nothing. The settings say so if numbers on both axes are written with the same unit, and `try_question` tells a model.

A scatter chart has no second axis: its dots have no line that says to what they belong.

## Goals

- A chart has up to four, because a limit often has a lower and an upper end. They are rows of a table, `visualization_goals`.
- A goal is a number, or a column of the result for one that changes. That one is drawn in steps, because a goal for a month is for the whole month.
- It is dashed and has the colour of text, not one of the palette: it is no series. Its name stands at the line.
- It is always in the range of its axis, also if somebody fixed the ends. A goal that nobody sees is worse than an axis that is longer than wanted.
- The table of a chart has a column for a goal that is a number, and the description for screen readers says it. An email has it below the rows.
- If the rows of several groups do not agree on the goal of a place, it is left out there, and a note says so.

**Alerts.** The form of a new alert offers the goals of the chart as its limits, and copies them. A chart does not show the limits of alerts: these belong to one person, and a chart is seen by others, also through public links. An alert does not follow a goal either, because it would then mean something else after a colleague moved a line.

## Heat map: as a pivot table

A heat map is a pivot table with colours in place of numbers. Only few shades can be told apart, so people need the numbers anyway, and the pivot table has them, with totals, the keyboard and screen readers. So **Shade by value** colours its cells, and there is no new kind. Each value has its own scale. If some are below zero, they have another colour, and both start at zero. The drawing of ECharts would have needed two more of its parts and a legend with a scale, for less.

It has a limit: a pivot table shows up to 60 columns, and names each. A calendar of a year, or thousands of cells as a picture, are not possible.

## Funnel: declined

A funnel shows how many are left after each step. Bars that lie below each other show the same, from a question with one row for each step, and Plotgres draws them already: with the names, the exact values, and lengths that can be compared. The shape of a funnel adds nothing to that, and its slanted sides and areas make the steps look different from what they are. What people miss is the share of the step before, and that is a calculation. The builder and SQL have it.

## Alternatives

- **One generated list for the server and the web app**: they would need a build step, and half of the facts mean something to one side only.
- **A lookup table in the database instead of a constraint**: every start would have to fill it, and it would say nothing that the server does not check before.
- **An axis for each series**: with three, nobody finds the right one.
- **A goal as a series with a special form**: it would take a colour, count among the eight series, and need a column also for a fixed number.

## Consequences

- The part of ECharts for lines across a chart is loaded with the charts.
- A question that has a goal from a column shows nothing without that column, as with every other column that a chart names.
- A new kind still needs a migration, and its own drawing.
