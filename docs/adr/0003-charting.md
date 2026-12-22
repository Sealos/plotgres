# 3. Charting library

Status: accepted

## Context

The MVP needs line, area, bar, pie and scatter charts, with tooltips, legends and large series. Measurements are in [stack-frontend.md](../research/stack-frontend.md).

## Decision

Apache ECharts 6 with the canvas renderer, importing only the chart types in use. It loads only on screens that draw charts.

Tables, pivot tables and KPI cards are ordinary HTML, not charts.

## Alternatives

- **Chart.js**: 123 KiB gzip smaller, but downsampling covers only line charts.
- **uPlot**: by far the smallest and suited to time series, but has no pie chart, and tooltips must be written by hand.
- **Observable Plot**: no pie chart, and one SVG node per mark limits large series.

## Consequences

- ECharts is the largest part of the web app, at 192 KiB gzip on its own in the measured build.
- Canvas charts are invisible to screen readers, so each chart needs a table alternative.
- Large-series performance comes from documentation and has not been measured. M3 must verify it.
