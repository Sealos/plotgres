import { render, screen } from "@testing-library/react";
import { expect, it } from "vitest";

import { resultFromColumns, type Value } from "../results/resultSet";
import { numberWriter } from "../results/writeNumber";
import { areLying } from "./Bars";
import { createFormat, type FormatSpec } from "./format";
import { Kpi } from "./Kpi";
import { type ChartSpec, prepareChart } from "./model";
import saved from "./reportCases.json";

// What a report says of a chart is written by internal/reports. Its tests have the same cases, so that
// a report never shows another number than the app.
interface Cases {
  numbers: readonly { style: FormatSpec; text: string; written: string }[];
  cells: readonly { column: string; text: string; written: string }[];
  changes: readonly { style: FormatSpec; now: Value; before: Value; written: string }[];
  lines: readonly { name: string; type: string; rows: readonly Value[][]; points: readonly string[][] }[];
  bars: readonly { name: string; rows: readonly Value[][]; lengths: readonly number[] | null }[];
  figures: readonly { name: string; rows: readonly Value[][]; value: string }[];
  /** What a report with room for 3 rows shows of a table: the values of the last column. */
  tables: readonly { name: string; rows: readonly Value[][]; shown: readonly string[]; note: string }[];
  pies: readonly { name: string; rows: readonly Value[][]; slices: readonly string[][] }[];
}
const cases = saved as unknown as Cases;

/** The chart of rows with a name or a position and a number. */
function drawn(type: ChartSpec["type"], xType: string, rows: readonly Value[][]) {
  const result = resultFromColumns(
    [
      { name: "x", type: xType },
      { name: "y", type: "numeric" },
    ],
    [0, 1].map((column) => rows.map((row) => row[column] ?? null)),
  );
  const prepared = prepareChart(result, { type, x: "x", series: [{ column: "y" }], format: { dates: "iso" } });
  if (prepared.state !== "ready") {
    throw new Error(`The chart is ${prepared.state}`);
  }
  return prepared.chart;
}

it.each(cases.numbers)("writes $text as $written", ({ style, text, written }) => {
  expect(createFormat(style, "en").number(text)).toBe(written);
});

it.each(cases.cells)("writes $text in the column $column as $written", ({ column, text, written }) => {
  expect(numberWriter(column, true)(text)).toBe(written);
});

it.each(cases.changes)("says of $now after $before: $written", ({ style, now, before, written }) => {
  render(
    <Kpi
      chart={{
        type: "kpi",
        label: "now",
        value: now,
        compare: { label: "before", before },
        format: createFormat(style, "en"),
        part: { result: resultFromColumns([], []), rows: [0], places: [] },
      }}
    />,
  );
  const text = screen.getByText(/before/).textContent;
  expect(text.replace(/^[▲▼=] /, "")).toBe(written);
});

it.each(cases.lines)("places $name", ({ type, rows, points }) => {
  const chart = drawn("line", type, rows);
  if (chart.type !== "line") {
    throw new Error(chart.type);
  }
  const [series] = chart.series;
  const placed = (series?.numbers ?? []).flatMap((number, index) =>
    number === null ? [] : [[chart.xText(index), series?.valueAt(index)]],
  );
  expect(placed).toEqual(points);
});

it.each(cases.bars)("compares bars: $name", ({ rows, lengths }) => {
  const chart = drawn("bar", "text", rows);
  if (chart.type !== "bar") {
    throw new Error(chart.type);
  }
  const numbers = (chart.series[0]?.numbers ?? []).map((number) => number ?? 0);
  expect(areLying(chart, 600, 600) ? numbers.map((number) => number / Math.max(...numbers)) : null).toEqual(lengths);
});

it.each(cases.figures)("shows as a figure $name", ({ rows, value }) => {
  const chart = drawn("kpi", "date", rows);
  expect(chart.type === "kpi" && chart.value).toBe(value);
});

it.each(cases.tables.filter(({ note }) => note.startsWith("The last")))(
  "ends a chart with a row that the table of a report has: $name",
  ({ rows, shown }) => {
    const chart = drawn("line", "date", rows);
    if (chart.type !== "line") {
      throw new Error(chart.type);
    }
    expect(shown).toContain(chart.series[0]?.valueAt(chart.x.length - 1));
  },
);

it.each(cases.pies)("sorts slices: $name", ({ rows, slices }) => {
  const chart = drawn("pie", "text", rows);
  expect(chart.type === "pie" && chart.slices.map(({ label, text }) => [label, text])).toEqual(slices);
});
