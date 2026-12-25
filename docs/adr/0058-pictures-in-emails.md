# 58. Pictures of charts in emails

Status: accepted. It changes [21](0021-scheduled-reports.md), where reports had no pictures, and what [35](0035-dashboards-as-a-file.md) says about reports.

## Context

A report by email had tables, and small bars and lines made of table cells and characters. A chart with several series was only a table. People who get a report want to see the chart that they know from the dashboard.

Nobody looks at a dashboard when a report is made, so the browser of a person cannot draw it. [ADR 35](0035-dashboards-as-a-file.md) compares the ways without one. A headless browser is about 30 times the image, needs a security update every few weeks, and reads data that people wrote. We ruled it out, in the image and beside it.

## Decision

**Plotgres draws line, area, bar and pie charts itself, in Go**, as a PNG. Everything else stays as it was.

### What it costs

Measured on 25 December 2026, for amd64, without the web app:

| | Before | After |
|---|---|---|
| The program | 23.06 MB | 23.94 MB |
| The program, compressed | 8.61 MB | 8.96 MB |

- **0.36 MB more to download.** There is one more dependency, `golang.org/x/image`, by the authors of Go. It fills outlines and reads fonts, and brings the font. `golang.org/x/text`, which was there already, joins letters with their accents.
- **Next to nothing while no report runs.** The font is read when the first picture is drawn. A new, idle server had 27.1 MiB with 0.5.0 and 27.6 MiB with this, measured once.
- **About 10 MB for a usual picture, for less than 0.1 seconds**, on a computer with an Apple processor. The largest chart that is drawn, 8 lines with 10,000 points each, takes 0.12 seconds. An instance draws one picture at a time.
- **Our own code is the real cost**: about 3,400 lines, without the tests. We looked for a library for charts in Go. It would not know our rules, such as which groups are drawn, in which order and in which colour, and these are half of the code.

### What a picture shows

- **The same as the app.** `internal/reports/chart.go` decides it as `prepareChart` does in the web app, with the same colours, order of groups, sums and goals. `web/src/charts/pictureCases.json` has examples that the tests of both check. It is no copy of what ECharts draws: marks of the axes can be at other round numbers.
- **Never what the table of the same card hides.** If a chart uses a column that is hidden in the table, it has no picture. A column that the table only has no room for, because it shows eight, is no secret: a chart with eight series needs nine. If rows are missing because of a limit of the connection, it has none either. A picture is made of the result that the table is made of, so whoever may not have the one does not get the other.
- What somebody has to know who looks at it stands below the picture, as in the app: for example that a period is not over yet, that 8 of 20 groups are shown, or that a line with thousands of points shows averages.
- Events are not in it, because they are not in reports.
- The colours are those of the light theme. [Themes](0047-colour-themes.md) do not change them, as they do not change the rest of an email.

### How it can be read

- **Without colours.** Each colour has a shape on lines and a pattern in bars and slices, and the legend shows both. A period that is not over is dashed.
- **In light and dark.** A picture has a white ground of its own. Two pictures, one for each, would be twice the size, and many mail programs do not know how to choose.
- **On a phone.** The picture gets as narrow as the screen. Its letters are large enough for that.
- **Without the picture.** The alternative text says what the chart is, with the first, last, lowest and highest value of each series, or the share of each slice. The table stays, and the sentence below a line. The plain text has the line made of characters, as before. In the HTML, the bars and the line made of table cells are only where there is no picture.

### Letters

The font is Go Regular by Bigelow & Holmes, with the Latin, Greek and Cyrillic alphabets. Its licence is the BSD licence of Go, and is in `THIRD-PARTY-LICENSES.txt`.

**If a text in a chart has a letter that the font lacks, the chart has no picture** and stays as it was. So nobody sees empty boxes. That is the case for Chinese, Arabic, Hebrew and emoji, among others. A font for all of them has more than 15 MB, and Arabic also needs a program that joins its letters.

### How it gets to people

- **The pictures are parts of the message**, and the HTML names them by their `Content-ID`. An address on this server would tell who opened a message and when, would need a public route, and would not work behind a firewall. Pictures inside of the HTML, as `data:` addresses, are not shown by Gmail and Outlook. The preview uses them, because it is a page and no message.
- **They wait with the rest of the report**, compressed and encrypted in `report_contents`, and are deleted with it. All rules of [ADR 21](0021-scheduled-reports.md) hold for them without anything new. There is no new table and no migration.
- They are drawn only if somebody gets the report by email. Slack, Microsoft Teams and webhooks get what they got before.

### Limits

- A chart has at most 10,000 rows, 500 places with bars, and 4 MB of values, each with at most 2,000 bytes, and numbers with at most 1,000 digits.
- A picture takes at most 10 seconds and has at most 400 KB. All of a message have at most 1.5 MB, in the order of the cards. With files and texts, a message still stays below 10 MB.
- A chart whose numbers are too long for an axis or beside a bar has no picture.
- **What goes over a limit has no picture, and the report is sent.** This is also so if drawing fails. The log then says which card it was, without any value.

## Alternatives

- **A headless browser**, in the image or beside it: see [ADR 35](0035-dashboards-as-a-file.md).
- **ECharts in a JavaScript engine in Go**: the same chart as in the app, and the engine and ECharts are several MB. It gives an SVG, which mail programs do not show, so something would still have to turn it into a PNG, with fonts.
- **SVG in the message** needs no drawing of letters, but Gmail and Outlook do not show it.
- **Pictures drawn by the browser of the owner** are as old as the last visit.
- **The points in `report_contents`, and drawing when a message is sent**: smaller, but it would draw once for each recipient and attempt.

## Consequences

- **Line, area, bar and pie charts are drawn twice now.** Whoever changes what such a chart shows has to change both, and `pictureCases.json` finds what was forgotten. A new kind of chart has no picture until somebody draws it.
- An email with pictures is larger, usually by 30 to 70 KB for each chart.
- Mail programs that block pictures show the alternative text. Many of them do not block those that are in the message.
- PDF files in emails are still not possible.
