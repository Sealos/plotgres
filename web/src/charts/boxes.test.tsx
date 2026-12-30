import { render, screen, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import {
  boxesOf,
  hasColumnsOf,
  isWhole,
  suggestChart,
  tableVisualization,
  toChartSpec,
  toVisualization,
} from "../questions/visualization";
import { resultFromColumns, type Value } from "../results/resultSet";
import { Boxes } from "./Boxes";
import { type BoxPlot, mostBoxes, readNumbers, scaleOf } from "./boxModel";
import { boxColumns } from "./kinds";
import { type ChartSpec, prepareChart } from "./model";
import { PartContext } from "./part";

type Row = readonly Value[];
const resultOf = (...rows: Row[]) =>
  resultFromColumns(
    ["shop", ...boxColumns].map((name) => ({
      name,
      type: name === "shop" ? "text" : name === "outliers" ? "double precision[]" : "double precision",
      ...(name === "median" ? { title: "Median of total" } : {}),
    })),
    ["shop", ...boxColumns].map((_, column) => rows.map((row) => row[column] ?? null)),
  );
const rome: Row = ["Rome", "10", "20", "30.299999999999997", "40", "60", "{-5,100}", "3", "50"];

function boxes(rows: readonly Row[], spec: Partial<ChartSpec> = {}): BoxPlot & { notes: readonly string[] } {
  const prepared = prepareChart(resultOf(...rows), { type: "boxplot", x: "shop", series: [], ...spec });
  if (prepared.state !== "ready" || prepared.chart.type !== "boxplot") {
    throw new Error(`The boxes are ${prepared.state}: ${prepared.state === "incompatible" ? prepared.reason : ""}`);
  }
  return { ...prepared.chart, notes: prepared.notes };
}

it("places what PostgreSQL worked out on one scale, and says how many outliers are not drawn", () => {
  const {
    boxes: [box],
    ticks,
    notes,
    label,
    xLabel,
  } = boxes([rome]);
  expect(ticks.map(({ text }) => text)).toEqual(["-50", "0", "50", "100"]);
  expect([box?.low.at, box?.q1.at, box?.q3.at, box?.high.at].map((at) => at?.toFixed(3))).toEqual([
    "0.400",
    "0.467",
    "0.600",
    "0.733",
  ]);
  expect(box?.median.text).toBe("30.3");
  expect(box?.outliers).toHaveLength(2);
  expect([label, xLabel]).toEqual(["Median of total", "shop"]);
  expect(notes).toEqual(["Only the furthest outliers are drawn. 1 more is between them and the whiskers."]);
});

it("writes every digit before the point, as the table does, and what matters of a small number", () => {
  const {
    boxes: [large],
  } = boxes([
    [
      "Rome",
      "-1234567890123",
      "0.0012345",
      "1234567890123",
      "12345678901234567",
      "1.2345678901234568e+16",
      "{}",
      "0",
      "5",
    ],
  ]);
  expect([large?.low.text, large?.q1.text, large?.median.text, large?.q3.text]).toEqual([
    "-1,234,567,890,123",
    "0.00123",
    "1,234,567,890,123",
    "12,345,678,901,234,567",
  ]);
});

it("cuts what is beyond the ends that were chosen, and says so", () => {
  const {
    boxes: [box],
    notes,
  } = boxes([rome], { yMin: 0, yMax: 50 });
  expect(box?.high.at).toBe(1);
  expect(box?.outliers).toEqual([]);
  expect(box?.high.text).toBe("60");
  expect(notes).toEqual(
    expect.arrayContaining([
      "1 box goes beyond the ends that were chosen, and is cut there.",
      "2 outliers are beyond the ends that were chosen.",
    ]),
  );
});

it("leaves out rows without a box, and draws no more than anybody compares", () => {
  const broken = ["Bern", "10", "5", "30", "40", "60", "{}", "0", "5"];
  expect(boxes([rome, broken, ["Oslo", null]]).notes).toContain(
    "2 rows have no box, because its numbers are missing or not in order.",
  );
  expect(prepareChart(resultOf(broken), { type: "boxplot", x: "shop", series: [] })).toMatchObject({
    state: "incompatible",
  });
  const many = boxes(Array.from({ length: mostBoxes + 5 }, () => rome));
  expect(many.boxes).toHaveLength(mostBoxes);
  expect(many.notes[0]).toContain("The table has them all.");
});

it("reads arrays of PostgreSQL and of JSON", () => {
  expect(["{}", "{1,2.5,NULL}", "[1, null, 3]", "{Infinity}", null].map(readNumbers)).toEqual([
    [],
    [1, 2.5],
    [1, 3],
    [],
    [],
  ]);
  expect(["{a}", "5", "{{1},{2}}"].map(readNumbers)).toEqual([undefined, undefined, undefined]);
});

it("has a scale also for numbers that are all the same, tiny or below zero", () => {
  for (const [least, most] of [
    [5, 5],
    [0, 0],
    [-3, -3],
    [1e-9, 3e-9],
    [-1e12, 1e12],
    [0.1, 0.30000000000000004],
  ] as const) {
    const { low, high, ticks } = scaleOf(least, most, {});
    expect(low).toBeLessThanOrEqual(least);
    expect(high).toBeGreaterThanOrEqual(most - 1e-12);
    expect(high).toBeGreaterThan(low);
    expect(ticks.length).toBeGreaterThan(1);
  }
  // Nothing can be outside of ends that nobody chose, whatever a step times a number is.
  for (let first = -20; first <= 20; first++) {
    for (const unit of [0.1, 0.01, 0.7, 1e-7, 3]) {
      for (const length of [1, 4, 5, 9]) {
        const [least, most] = [first * unit, (first + length) * unit];
        const { low, high } = scaleOf(least, most, {});
        expect(low <= least && high >= most, `${String(least)} to ${String(most)}`).toBe(true);
      }
    }
  }
  for (const [least, most] of [
    [0.3, 0.7],
    [0.6, 1.1],
    [-0.7, -0.3],
    [-1.1, -0.6],
  ] as const) {
    const texts = [least, least, least, most, most].map(String);
    const {
      notes,
      boxes: [box],
      ticks,
    } = boxes([["Rome", ...texts, `{${String(least)},${String(most)}}`, "2", "9"]]);
    expect(notes).toEqual([]);
    expect(box?.outliers).toHaveLength(2);
    expect(ticks.map(({ text }) => text)).toContain(String(least === -1.1 ? -1 : least));
  }
  expect(scaleOf(10, 100, { yMax: 5 })).toMatchObject({ low: 0, high: 5 });
});

it("is saved without series, with or without groups, and is suggested for its columns", () => {
  const result = resultOf(rome);
  expect(suggestChart(result)).toEqual(boxesOf("shop"));
  for (const spec of [boxesOf("shop"), boxesOf()]) {
    expect(isWhole(spec)).toBe(true);
    expect(hasColumnsOf(result, spec)).toBe(true);
    const saved = toVisualization({ ...spec, yMax: 90, series: [{ column: "median" }] }, tableVisualization);
    expect(saved).toMatchObject({
      type: "boxplot",
      x_column: spec.x === "" ? null : "shop",
      series: [],
      y_max: 90,
      goals: [],
      ranges: [],
    });
    expect(toChartSpec(saved)).toMatchObject({ type: "boxplot", x: spec.x, yMax: 90 });
  }
  expect(hasColumnsOf(result, boxesOf("gone"))).toBe(false);
});

it("writes all of its numbers, and can be chosen with the keyboard", () => {
  const choose = vi.fn();
  render(
    <PartContext value={{ choose, action: "Drill down", isChosen: false }}>
      <Boxes chart={boxes([rome, ["Bern", "1", "1", "1", "1", "1", "{}", "0", "1"]])} />
    </PartContext>,
  );
  const items = within(screen.getByRole("group", { name: "Box plot, Median of total by shop" })).getAllByRole(
    "listitem",
  );
  expect(items.map((item) => item.textContent)).toEqual([
    "RomeMedian 30.3Half from 20 to 40, whiskers from 10 to 60, 3 outliers, 50 values",
    "BernMedian 1Half from 1 to 1, whiskers from 1 to 1, no outliers, 1 value",
  ]);
  screen.getByRole("button", { name: /^Bern: median 1\. Half from 1 to 1, .* Drill down$/ }).click();
  expect(choose).toHaveBeenCalledWith(
    expect.objectContaining({ rows: [1], places: [0], label: "Bern" }),
    expect.anything(),
  );
});
