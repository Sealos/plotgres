# 35. Dashboards as a picture or PDF

Status: accepted. Way D and the picture of a single chart are built.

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

**It is D: a menu item "Print or save as PDF" that opens the print dialog of the browser, with a layout for paper.** It costs nothing on the server, opens no new way to data, and every browser has it.

**A and B are not worth it.** Reports already have figures, tables and small charts made of characters, which can be read with blocked pictures and by people who cannot see. [Reports by email got pictures later](0058-pictures-in-emails.md), in way C: Plotgres draws four kinds of charts itself. That added 0.36 MB, and not a few.

**It is not as small as it looks.** Before we built it, we printed a dashboard with a chart and a table on A4 in Chromium, without any change:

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

## How it is built

**A sheet of its own, beside the page.** The page makes it from the answers that it has, and the browser prints only this sheet. The first idea was to change the page itself for a moment, and to change it back afterwards. But then charts would be drawn three times, and what somebody had scrolled, opened or selected would have to come back. With a sheet, the screen never changes. It costs the memory for a second drawing, until somebody uses the page again.

- **Charts are SVG on paper.** ECharts can draw both. An SVG stays sharp, its texts can be found and copied, and it gets larger or smaller with the paper: nobody knows before the dialog whether somebody chooses A4, Letter or landscape. This adds 8 KB, compressed, to the part with the charts, which loads when it is needed.
- **Maps are an SVG of our own**, without Leaflet, whose parts have fixed sizes.
- **Tables are plain tables.** They are drawn with all columns, measured, and drawn again with those that fit. They are measured for a sheet of 650 pixels, before anybody knows the paper, and each column keeps its share of the width. A4 has 703 between its margins in Chromium and Firefox, and 659 in WebKit. On narrower paper, words and numbers break into lines, so a table never hides what is too wide. The same holds for a long value: it is never cut because of its width, and the rows that fit are counted when all lines are there. Letters that get smaller with the paper would look better there, but WebKit takes `vw` from the window when it prints: from a narrow one, tables on A4 had letters of 5 pixels.
- **Cards keep their places if they can be read there.** A sheet is about half as wide as a screen. Otherwise they go below each other, because a table with all of its columns is worth more than its place.
- **The dialog opens when everything is drawn.** Ctrl+P does the same as the menu item. The menu of the browser does not let a page wait, so everything on paper is drawn at once, without waiting for a frame. What is still loading has a note.
- **A picture is drawn on a canvas** from the same elements, by about 150 lines of our own. A library that copies the page into an SVG (way E) would need changes to the content security policy, and does not work in every browser.

## What we learned

- **The browser prints the address of the page, if somebody wants that.** The address of a public link has its secret. So the page takes it out of its address before it prints. Chromium reads the address before it tells the page that it prints, so this works for our own menu item and Ctrl+P, but not surely for the menu of the browser.
- **Firefox does not resolve units of containers on paper**, such as `cqi`. Large numbers were far too large there. On paper they get a size from the measured width.
- **Some browsers return from `print()` at once** and read the page later, also again for another size of paper. So the sheet stays until somebody uses the page.
- **When a site around a frame prints**, the frame has no more room than on the screen. So a frame prints its sheet only if somebody asks for that inside of it.

We compared the texts of the PDF with the dashboard in Chromium, on A4, A5, Letter and landscape, and looked at the pages of Firefox 162 and of the WebKit of macOS. The dialogs of Firefox and Safari, and phones, were not tried.

## Alternatives

- **Only the CSS of step 1** would take an hour. But the chart would still lose its last points.
- **Only the canvas of ECharts as the picture of a chart** would be easy. But the title, the legend, the notes, lying bars, KPI cards and the events are not on that canvas.
- **To change the page itself and back**, see above.

## Consequences

- Each kind of chart has a second form, for paper. [Development](../development.md#paper-and-pictures) says what it needs.
- Reports by email have [pictures of their own](0058-pictures-in-emails.md), and nobody can have a PDF sent by email.
- A PDF has one tab, and tables have an end. It is no export: the files with all rows are.
