# 57. Funnels, gauges, box plots and maps of regions

Status: accepted

## Context

Four kinds of charts were missing that other products have. Each has to work wherever a chart does: in questions with SQL and without, on dashboards, public links and in other sites, with the keyboard, on a phone and on paper. Two of them bring something new: a box plot needs quartiles that somebody has to work out, and a map of regions needs shapes and a way to know which country a text means.

## Decision

**All four are kinds**, described as in [ADR 38](0038-kinds-of-charts.md). None of them needs ECharts, so nothing is added to the part of the web app that draws on a canvas.

**Their drawings are loaded when they are shown**, each about 2 KiB gzip with its styles, and the countries with their shapes, names and rules, 68 KiB. What decides whether a funnel, a gauge or a box plot can be drawn, and what is said below it, is in the part that every chart has. It is 4 of the 127 KiB that a page with charts loads. Taking it out would save less than another request costs, and every place that asks what a chart shows, such as the settings and paper, would have to wait for it.

**Funnels, gauges and box plots are elements of the page**, as bars that lie are. Every number that the drawing has is written beside it. So screen readers, the keyboard, paper and pictures get them without anything special, and no colour has to be told apart.

### Funnels

The steps are in the order of the rows, and nothing sorts them. Only the question knows which step comes first, and the largest one is not always it. If a step has more than the one before, a note says so. There is one share of the first step and one of the step before, because each hides what the other shows.

### Gauges

- The ends are `y_min` and `y_max`, which axes have too. Without a highest value, the gauge ends at a round number that is not below its own, and above the start of the last range, so that every range is there. That is worse than a chosen one, but better than an error while somebody is still choosing. The ends are always written.
- `visualization_ranges` has the parts. A range has only a start, and ends where the next one starts. So there are no gaps and no overlaps to check, to explain or to draw.
- The colours are the five of the rules for cells, which mean something, and not those of series. The range that has the number is named in words.
- A gauge can have one of the goals that charts have.

### Box plots

**PostgreSQL works out the boxes.** The other way is to send every row to the browser, which a limit of rows would cut, and then the quartiles would be wrong without anybody seeing it.

- **In the builder, `box` is a part of the definition**, and its only column forms the groups. It is no aggregate, because one makes one column of the result and a box needs eight, and because the whiskers depend on the quartiles of their group: that takes two steps. As the groups are ordinary columns, the rows behind a box, a finer period and a split work as for every summary.
- **The columns have fixed names**, as those of [cohorts](0051-cohorts.md). The web app knows how to draw them, also after somebody goes on in SQL.
- **Quartiles are those of `percentile_cont`**, and whiskers end at the last value within 1.5 lengths of the box. This is what most products do. If a quartile lies between two values that are far apart, no value may be left between the box and the fence. Then the whisker has no length, rather than end inside of the box.
- **Up to 100 outliers of a group are in the result**, the furthest ones, with the count of all. A large table has thousands, and they would be one thick line. The chart says how many are missing.
- **The query gives each group a number** and joins by that. An equality of the groups themselves could be another one than that of `GROUP BY`, as for a `citext` whose schema is not in the `search_path`.
- **Values are compared as `double precision`**, as `percentile_cont` does it for every number. `NaN` and infinity have no place on a scale, and do not count.
- **The numbers beside a box are the texts of PostgreSQL.** Every digit before the point is there. After it, there are as many as can be seen on the scale, and at least three that are not zero.
- Quartiles of two periods cannot be subtracted by parts, so there is no **What changed?**.

The box plot of an import has its rows from SQL. The import puts the SQL for the boxes around it.

### Maps of regions

- **A map of regions is a map**, with countries as its places. The canvas, the keyboard, the legend, paper and pictures are those of [ADR 30](0030-maps.md). It never asks a server for tiles, because streets say nothing about countries.
- **Only countries.** States and provinces need other shapes for each country, with codes that are less common.
- **The shapes are those of Natural Earth**, 1:50 million, in the public domain. The scale 1:110 million is smaller, but has no Malta and no Singapore. Two countries share the line between them. So it is in the file once, and stays shared when it gets fewer points. Lines beside small countries keep more of them. The shapes have 65 KiB gzip, about half of the coastlines below other maps, which this map does not load. Both are loaded only when they are shown.
- **Borders are those that Natural Earth draws**, which are the actual ones by its judgement. Some are disputed. The guide says where they come from, and Plotgres takes no position. A place that Natural Earth draws on its own and that has no ISO code is found by its name.
- **A country is found by its ISO codes or its name.** Names in 14 languages come from the browser, which has them anyway. The list of languages is fixed, so that everybody sees the same map. A name that means different countries in two languages is none, and nor is what two countries are called in short: Congo and Korea. A name that is the whole one of a country counts, also if others contain it, such as Guinea, Samoa or Sudan. What is only a part of a country, such as England, or more than one, such as America, is none.
- **What is found nowhere is named below the map**, with the number of rows: ten names in the note, and the others when somebody asks for them. Paper has up to 70, and says how many are missing. A silent gap would look like a zero.
- Five shades with about as many countries in each are those of the other map. On paper, where nobody can point at a country, the numbers are written below.

## Alternatives

- **The box plot of ECharts.** It draws boxes that stand, whose names have no room, and it would need a list for the keyboard besides.
- **Quartiles as aggregates of the builder**, such as a median. They are useful, but five of them do not make a box, and the outliers would be missing. They can come later.
- **An own projection with equal areas for countries.** It would compare large and small countries better than the one of web maps. But it needs a second way to draw, to zoom and to print.
- **The number of the country instead of matching names.** Few tables have it.

## Consequences

- The definition of a question without SQL can have a third form. Code that reads `columns` for the result asks `Headings` on the server and `resultNames` in the web app, as for cohorts.
- A kind can have no series. Code that takes the first one has to expect none.
- Reports by email have [pictures of all four](0058-pictures-in-emails.md), beside the number or the table. In the plain text, in Slack and in Microsoft Teams, a gauge is a number and the others are tables.
- Newer browsers can know another name for a country. Then a text can be found in one browser and not in an older one, or not on the server, which has [a list of its own](0058-pictures-in-emails.md#more-kinds). The codes do not change.
