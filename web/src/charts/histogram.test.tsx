import { expect, it } from "vitest";

import {
  hasColumnsOf,
  histogramChart,
  isWhole,
  suggestAny,
  suggestChart,
  tableVisualization,
  toChartSpec,
  toVisualization,
} from "../questions/visualization";
import { resultFromColumns, type ResultSet, type Value } from "../results/resultSet";
import { areLying } from "./Bars";
import { binColumns } from "./kinds";
import { edgeTicks } from "./options";
import { describeChart, isDrawing, prepareChart, type SeriesChart } from "./model";

type Row = readonly [Value, Value, Value];
const titles = { bin_from: "From total", bin_to: "To total", value_count: "Number of rows" };
const resultOf = (rows: readonly Row[], truncated = false): ResultSet =>
  resultFromColumns(
    binColumns.map((name) => ({ name, type: "numeric", title: titles[name] })),
    binColumns.map((_, column) => rows.map((row) => row[column] ?? null)),
    truncated,
  );
const prepare = (rows: readonly Row[]) => prepareChart(resultOf(rows), { type: "histogram", x: "", series: [] });

function drawn(rows: readonly Row[]): SeriesChart & { notes: readonly string[]; hints: readonly string[] } {
  const prepared = prepare(rows);
  if (prepared.state !== "ready" || !isDrawing(prepared.chart) || prepared.chart.type === "pie") {
    throw new Error(prepared.state === "incompatible" ? prepared.reason : prepared.state);
  }
  return { ...prepared.chart, notes: prepared.notes, hints: prepared.hints ?? [] };
}
const reasonOf = (rows: readonly Row[]) => {
  const prepared = prepare(rows);
  return prepared.state === "incompatible" ? prepared.reason : prepared.state;
};

it("draws the groups in order with a place for those without a number, which have no rows", () => {
  const chart = drawn([
    ["30", "40", "2"],
    ["10", "20", "5"],
    [null, null, "1"],
  ]);
  expect(chart.x).toEqual(["10 to 20", "20 to 30", "30 to 40"]);
  expect(chart.series[0]?.numbers).toEqual([5, 0, 2]);
  expect(chart.joined).toMatchObject({ from: 10, to: 40 });
  expect(chart.partAt(0, 0)).toMatchObject({ rows: [1], places: [0, 1], label: "10 to 20" });
  expect(chart.partAt(1, 0)).toBeUndefined();
  expect(chart.notes).toEqual(["1 row without a value is not shown."]);
  expect(describeChart(chart, new Set())).toBe("Histogram of total, with 3 groups from 10 to 20, up to 30 to 40.");
  // Its bars always stand, because they are along a scale.
  expect(areLying(chart, 600, 300)).toBe(false);
});

it("draws one group of equal numbers, and many small ones without rounding", () => {
  expect(drawn([["7", "8", "3"]]).x).toEqual(["7 to 8"]);
  const small = drawn(
    Array.from({ length: 100 }, (_, n): Row => [(n / 10).toFixed(1), ((n + 1) / 10).toFixed(1), "1"]),
  );
  expect(small.x[2]).toBe("0.2 to 0.3");
  expect(small.x).toHaveLength(100);
});

it("says what does not fit, and never counts by itself", () => {
  expect(
    reasonOf([
      ["0", "10", "1"],
      ["10", "30", "1"],
    ]),
  ).toContain("need the same width");
  expect(
    reasonOf([
      ["0", "10", "1"],
      ["0", "10", "1"],
    ]),
  ).toContain("one row for each group");
  expect(
    reasonOf([
      ["0", "10", "1"],
      ["15", "25", "1"],
    ]),
  ).toContain("one row for each group");
  expect(
    reasonOf([
      ["0", "1", "1"],
      ["900", "901", "1"],
    ]),
  ).toContain("901 groups");
  expect(reasonOf([["0", "10", "-1"]])).toContain("below zero");
  expect(reasonOf([[null, null, "4"]])).toContain("No row has a number");
  expect(reasonOf([["10", "10", "4"]])).toContain("need the same width");
  expect(reasonOf([])).toBe("empty");
  const list = prepareChart(resultFromColumns([{ name: "total", type: "numeric" }], [["1", "2"]]), {
    type: "histogram",
    x: "",
    series: [],
  });
  expect(list).toMatchObject({
    state: "incompatible",
    reason: expect.stringContaining("groups that PostgreSQL counted") as unknown,
  });
});

it("tells whoever makes it that a few numbers are far away", () => {
  expect(
    drawn([
      ["0", "10", "1000"],
      ["90", "100", "1"],
    ]).hints[0],
  ).toContain("Filter those out");
  expect(
    drawn([
      ["0", "10", "10"],
      ["10", "20", "9"],
    ]).hints,
  ).toEqual([]);
});

it("is suggested for its columns, and saved without naming them", () => {
  const result = resultOf([["0", "10", "1"]]);
  expect(suggestChart(result)).toEqual(histogramChart);
  expect(suggestAny(result)).toEqual(histogramChart);
  expect(hasColumnsOf(result, histogramChart)).toBe(true);
  expect(isWhole(histogramChart)).toBe(true);
  const saved = toVisualization(histogramChart, tableVisualization);
  expect(saved).toMatchObject({ type: "histogram", x_column: null, series: [] });
  expect(toChartSpec(saved)).toMatchObject({ type: "histogram", x: "", series: [] });
});

it("writes borders of groups at round numbers, also where adding to a number leaves it as it was", () => {
  expect(edgeTicks(0, 200, 8, 5)).toEqual([0, 2, 4, 6, 8]);
  expect(edgeTicks(-25, 50, 3, 5)).toEqual([0, 1, 2, 3]);
  expect(edgeTicks(0.1, 0.9, 8, 4)).toEqual([1, 3, 5, 7]);
  expect(edgeTicks(0, 500, 500, 3).length).toBeLessThanOrEqual(4);
  const large = drawn([
    ["900000000000000000", "900000000000000005", "2"],
    ["900000000000000095", "900000000000000100", "1"],
  ]);
  expect(large.x).toHaveLength(20);
  expect(large.joined && edgeTicks(large.joined.from, large.joined.to, 20, 5)).toEqual([0, 5, 10, 15, 20]);
  expect(large.joined?.edge(1)).toBe("900,000,000,000,000,005");
});

it("refuses groups of which one is far wider than the others", () => {
  expect(
    reasonOf([
      ["0", "10", "1"],
      ["10", "20", "1"],
      ["20", "0.03", "1"],
    ]),
  ).toContain("same width");
});

it("writes different borders for groups that are far smaller than their numbers", () => {
  const edges = (rows: readonly Row[]) => [0, 1].map((index) => drawn(rows).joined?.edge(index));
  expect(edges([["1000000000000000", "1000000000000000.01", "1"]])).toEqual([
    "1,000,000,000,000,000",
    "1,000,000,000,000,000.01",
  ]);
  expect(new Set(edges([["1000000000000", "1000000000001", "1"]])).size).toBe(2);
  expect(edgeTicks(2 ** 53 - 10, 2 ** 53 + 10, 20, 5).length).toBeLessThanOrEqual(5);
});
