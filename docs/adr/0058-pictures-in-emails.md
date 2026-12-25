# 58. Pictures of charts in emails

Status: accepted. It changes [21](0021-scheduled-reports.md), where reports had no pictures, and what [35](0035-dashboards-as-a-file.md) says about reports.

## Context

A report by email had tables, and small bars and lines made of table cells and characters. A chart with several series was only a table. People who get a report want to see the chart that they know from the dashboard.

Nobody looks at a dashboard when a report is made, so the browser of a person cannot draw it. [ADR 35](0035-dashboards-as-a-file.md) compares the ways without one. A headless browser is about 30 times the image, needs a security update every few weeks, and reads data that people wrote. We ruled it out, in the image and beside it.

## Decision

**Plotgres draws line, area, bar and pie charts itself, in Go**, as a PNG, and also funnels, gauges, box plots and maps of regions ([57](0057-funnels-gauges-boxes-and-regions.md)). Everything else stays as it was.

### What it costs

Measured on 25 December 2026, for amd64, without the web app:

| | Without pictures | With pictures |
|---|---|---|
| The program | 24.25 MB | 25.41 MB |
| The program, compressed | 9.07 MB | 9.57 MB |

**0.50 MB more to download**, of which these are the parts:

| | Compressed |
|---|---|
| The font, the drawing, and line, area, bar and pie charts | 0.36 MB |
| Maps of regions: the shapes 67 KB, the names 8 KB, and code | about 105 KB |
| Box plots | about 18 KB |
| Gauges | about 12 KB |
| Funnels | about 8 KB |

The last four have 143 KB together, which was measured. Their code was divided by the size of their functions.

- There is one more dependency, `golang.org/x/image`, by the authors of Go. It fills outlines and reads fonts, and brings the font. `golang.org/x/text`, which was there already, joins letters with their accents.
- **Next to nothing while no report runs.** The font is read when the first picture is drawn. Two new, idle servers without the web app had 20.3 and 11.5 MiB without pictures, and 20.8 and 10.2 MiB with them, so the difference is less than what chance makes.
- **About 10 MB for a usual picture, for less than 0.1 seconds**, on a computer with an Apple processor. The largest chart that is drawn, 8 lines with 10,000 points each, takes 0.12 seconds, and a map with every country 0.2. An instance draws one picture at a time.
- **Our own code is the real cost**: about 5,000 lines, without the tests. We looked for a library for charts in Go. It would not know our rules, such as which groups are drawn, in which order and in which colour, and these are half of the code.

### What a picture shows

- **The same as the app.** `internal/reports/chart.go` decides it as `prepareChart` does in the web app, with the same colours, order of groups, sums and goals. `web/src/charts/pictureCases.json` has examples that the tests of both check. It is no copy of what ECharts draws: marks of the axes can be at other round numbers.
- **Never what the table of the same card hides.** If a chart uses a column that is hidden in the table, it has no picture. A column that the table only has no room for, because it shows eight, is no secret: a chart with eight series needs nine. If rows are missing because of a limit of the connection, it has none either. A picture is made of the result that the table is made of, so whoever may not have the one does not get the other.
- What somebody has to know who looks at it stands below the picture, as in the app: for example that a period is not over yet, that 8 of 20 groups are shown, or that a line with thousands of points shows averages.
- Events are not in it, because they are not in reports.
- The colours are those of the light theme. [Themes](0047-colour-themes.md) do not change them, as they do not change the rest of an email.

### More kinds

`internal/reports/kinds.go` decides what these show, and `pictureCases.json` has examples of them too, with the texts below them.

- **Funnels** have the steps in the order of the rows, each with its share of the first step and of the one before, and a note if a step has more than the one before. With more than 25 steps there is no picture.
- **Gauges** have the lowest and the highest value, the ranges with an arrow at the one that has the number, and the goal. The number stands above the picture, as before.
- **Box plots** draw the columns that PostgreSQL worked out. The picture has the first 40 boxes, where the app has 60 and can scroll, and says so. It also says how many outliers are missing. The table below leaves out the list with up to 100 outliers of each box, which nobody reads. It has their number, and a CSV file has the list.
- **Maps of regions** use the file with the shapes that the web app has. It is in the repository once: Go embeds it from `web/src/charts`. The five shades get darker with the number, so they can be told apart in grey. A country without a number has stripes, because the grey of the app is as bright as the shade in the middle. The 10 largest countries have a number on the map and are listed below it, because nobody can point at a country in an email.
- **Go does not know what countries are called in 14 languages**, which the browser does. `scripts/country-names.ts` writes all names that the web app finds into `countryNames.json`, with 8 KB compressed. A test of the web app looks each of them up, and fails if somebody changed what decides about names and did not run the script. A library with the names of all countries would be several times larger, and would have others. What is found nowhere is named below the picture, up to 70 names. If no country is found, there is only the table.

### How it can be read

- **Without colours.** Each colour has a shape on lines and a pattern in bars and slices, and the legend shows both. A period that is not over is dashed.
- **In light and dark.** A picture has a white ground of its own. Two pictures, one for each, would be twice the size, and many mail programs do not know how to choose.
- **On a phone.** The picture gets as narrow as the screen. Its letters are large enough for that.
- **Without the picture.** The alternative text says what the chart is, with the first, last, lowest and highest value of each series, the share of each slice, the steps of a funnel, the boxes with their quartiles, or the countries with the largest first. No series and no goal is left out: long names are shortened there, and a long list says how many are missing at its end. The table stays, and the sentence below a line. The plain text has the line made of characters, as before. In the HTML, the bars and the line made of table cells are only where there is no picture.

### Letters

The font is Go Regular by Bigelow & Holmes, with the Latin, Greek and Cyrillic alphabets. Its licence is the BSD licence of Go, and is in `THIRD-PARTY-LICENSES.txt`.

**If a text in a chart has a letter that the font lacks, the chart has no picture** and stays as it was. So nobody sees empty boxes. That is the case for Chinese, Arabic, Hebrew and emoji, among others. A font for all of them has more than 15 MB, and Arabic also needs a program that joins its letters.

### How it gets to people

- **The pictures are parts of the message**, and the HTML names them by their `Content-ID`. An address on this server would tell who opened a message and when, would need a public route, and would not work behind a firewall. Pictures inside of the HTML, as `data:` addresses, are not shown by Gmail and Outlook. The preview uses them, because it is a page and no message.
- **They wait with the rest of the report**, compressed and encrypted in `report_contents`, and are deleted with it. All rules of [ADR 21](0021-scheduled-reports.md) hold for them without anything new. There is no new table and no migration.
- They are drawn only if somebody gets the report by email. Slack, Microsoft Teams and webhooks get what they got before.

### Limits

- A chart has at most 10,000 rows, 500 places with bars, and 4 MB of values, each with at most 2,000 bytes, and numbers with at most 1,000 digits.
- A picture takes at most 10 seconds and has at most 400 KB. All of a message have at most 1.5 MB with their texts, in the order of the cards. That is a limit of its own, so a picture never takes the room of a card. With files and texts, a message still stays below 10 MB.
- A chart whose numbers are too long for an axis or beside a bar has no picture.
- **What goes over a limit has no picture, and the report is sent.** This is also so if drawing fails. The log then says which card it was, without any value.

## Alternatives

- **A headless browser**, in the image or beside it: see [ADR 35](0035-dashboards-as-a-file.md).
- **ECharts in a JavaScript engine in Go**: the same chart as in the app, and the engine and ECharts are several MB. It gives an SVG, which mail programs do not show, so something would still have to turn it into a PNG, with fonts.
- **SVG in the message** needs no drawing of letters, but Gmail and Outlook do not show it.
- **Pictures drawn by the browser of the owner** are as old as the last visit.
- **The points in `report_contents`, and drawing when a message is sent**: smaller, but it would draw once for each recipient and attempt.

## Consequences

- **Eight kinds of charts are drawn twice now.** Whoever changes what such a chart shows has to change both, and `pictureCases.json` finds what was forgotten. A new kind of chart has no picture until somebody draws it.
- An email with pictures is larger, usually by 30 to 110 KB for each chart, and by about 200 KB for a map.
- Mail programs that block pictures show the alternative text. Many of them do not block those that are in the message.
- PDF files in emails are still not possible.
