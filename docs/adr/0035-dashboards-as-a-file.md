# 35. Dashboards as a picture or PDF

Status: proposed. Nothing of it is built.

## Context

People want to put a dashboard into a presentation, to print it, or to keep how it looked on a day. Some also want that file in the email of a [report](0021-scheduled-reports.md). These are two different wishes: in the first, somebody looks at the dashboard and has a browser. In the second, nobody does.

Charts are drawn by ECharts, on a canvas in the browser. The server cannot draw them. The image of Plotgres has 8 MB, compressed, for amd64.

## What each way costs

Sizes are those of the compressed images for amd64, read from their registries on 23 December 2026.

| Way | Size | Safety | What it gives |
|---|---|---|---|
| **A. A headless browser in the image** | At least 236 MB more (`chromedp/headless-shell`), so about 30 times the image. Several hundred MB of memory while it draws | The largest program in the container, with a security update every few weeks. It reads data that people wrote. Its sandbox needs rights that the container does not have, so it would run without one. It needs a session for the person whose dashboard it is | PDF and pictures, also in reports |
| **B. A headless browser beside Plotgres**, optional | Nothing for those who do not want it. 507 MB for `gotenberg/gotenberg:8-chromium` | As A, but apart from the encryption key and the database. The other container gets data, and an address with access to the dashboard | As A. One more thing to install, update and explain |
| **C. A library for charts in Go** | A few MB, with fonts | Small: only our own data goes in | Every chart is drawn a second time, never quite as in the app. Each new kind of chart costs twice |
| **D. The browser of the person prints**, and saves as PDF | No package, some CSS and code | None that is new. The person has all of the data on the screen already, and it never leaves the browser | PDF with text that can be searched and copied. No picture, and nothing for reports |
| **E. The browser of the person makes a picture** from the page | A library of about 10 to 50 KB, or our own code | Small, but it copies the page into an SVG with styles and fonts, which the content security policy must allow | A picture, whose text is no text. Browsers differ in what they draw |

## Decision

**Recommended is D: a menu item "Print or save as PDF" that opens the print dialog of the browser, with a layout for paper.** It costs nothing on the server, opens no new way to data, and every browser has it.

**A and B are not worth it.** Reports already have figures, tables and small charts made of characters, which can be read with blocked pictures and by people who cannot see. If many people ask for charts as pictures in reports, B is the way to look at again, because those who do not need it pay nothing.

**It is not built with this decision, because it is not as small as it looks.** We printed a dashboard with a chart and a table on A4 in Chromium, without any change:

- **The chart was cut at its right side, and the last points were missing without a word.** The canvas keeps the width of the screen. A picture that leaves out the newest month is worse than none.
- Columns and rows of the table were cut in the same way. A table draws only the rows that are in view.
- The navigation and the list of dashboards were on the paper.
- In dark mode, the text and the axis were pale on white.

So it needs:

1. A layout for paper: only the name of the dashboard, the values of its filters, the time and the cards, and no card on two pages.
2. Charts that are drawn again, for the width of the paper and with the light colours, before the dialog opens.
3. Tables with as many rows and columns as fit, and a line that says what is missing, as in a report.
4. A wait until every card has its answer, and a note for those that have none.
5. Tests with the PDF of a real browser, and a look at Firefox and Safari, whose print dialogs behave differently.

We estimate a few hundred lines, most of them in the charts, the results table and the cards. Tables ([#108](https://github.com/Sealos/plotgres/issues/108)) and maps ([#134](https://github.com/Sealos/plotgres/issues/134)) change the same files now, and both need a form for paper too. So it should follow them.

## Alternatives

- **Only the CSS of step 1** would take an hour. But the chart would still lose its last points.
- **A picture of a single chart** is easy, because ECharts can give its canvas as a PNG. It helps with presentations, which D does not. It can be a menu item of a card, independent of this.

## Consequences

- The second part of [#132](https://github.com/Sealos/plotgres/issues/132) stays open until D is built.
- Until then, whoever prints a dashboard gets an incomplete one, as today.
- Reports keep having no pictures.
