import { render, screen, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { resultFromColumns, type Value } from "../results/resultSet";
import { Gauge } from "./Gauge";
import { type GaugeChart, roundUp } from "./gaugeModel";
import { type ChartSpec, prepareChart } from "./model";
import { PartContext } from "./part";

function gauge(
  value: Value,
  spec: Partial<ChartSpec> = {},
  more: readonly Value[] = [],
): GaugeChart & { notes: readonly string[] } {
  const result = resultFromColumns(
    [
      { name: "score", type: "numeric" },
      { name: "target", type: "numeric" },
    ],
    [
      [value, ...more],
      ["80", ...more.map(() => "0")],
    ],
  );
  const prepared = prepareChart(result, { type: "gauge", x: "", series: [{ column: "score" }], ...spec });
  if (prepared.state !== "ready" || prepared.chart.type !== "gauge") {
    throw new Error(`The gauge is ${prepared.state}`);
  }
  return { ...prepared.chart, notes: prepared.notes };
}
const ranges = [
  { from: 0, label: "Low", color: "red" },
  { from: 50, color: "orange" },
  { from: 80, label: "Good", color: "green" },
] as const;

it("ends at numbers that people would write", () => {
  expect([0, 0.3, 1, 1.01, 72, 100, 101, 4_999_999, -3, -72].map(roundUp)).toEqual([
    0, 0.5, 1, 2, 100, 100, 200, 5_000_000, -2, -50,
  ]);
  // An end is never below its number, also if they differ in the last digit.
  for (const number of [
    0.3,
    0.5000000000000001,
    1.0000000000000002,
    5e-7,
    2.0000000001,
    0.1 + 0.2,
    99.99999999999999,
    1000,
  ]) {
    expect(roundUp(number)).toBeGreaterThanOrEqual(number);
  }
  const ends = (...given: Parameters<typeof gauge>) => {
    const { low, high } = gauge(...given);
    return [low, high];
  };
  expect(ends("1200")).toEqual([0, 2000]);
  expect(ends("-30")).toEqual([-50, 0]);
  expect(ends("0")).toEqual([0, 1]);
  expect(ends(null)).toEqual([0, 1]);
  expect(ends("0.42", { format: { numbers: "percent" } })).toEqual([0, 1]);
  expect(ends("35", { format: { suffix: " %" } })).toEqual([0, 100]);
  expect(ends("35", { goals: [{ value: 400 }] })).toEqual([0, 500]);
  // Something of the last range is always there, also if the number is at its start.
  const from = (...starts: number[]) => ({ ranges: starts.map((start) => ({ from: start, color: "blue" as const })) });
  for (const [start, end] of [
    [50, 100],
    [100, 200],
    [200, 500],
    [500, 1000],
    [0.1, 0.2],
    [0, 1],
  ] as const) {
    expect(ends(String(start), from(...(start === 0 ? [0] : [0, start]))), String(start)).toEqual([0, end]);
  }
  expect(ends("70", from(0, 100))).toEqual([0, 200]);
  expect(ends("70", { ...from(0, 100), goals: [{ value: 100 }] })).toEqual([0, 200]);
  expect(ends("70", { ...from(0, 100), goals: [{ value: 300 }] })).toEqual([0, 500]);
  expect(ends("-20", from(-100, -50))).toEqual([-100, 0]);
  expect(ends("-20", from(-100, 0))).toEqual([-100, 100]);
  expect(ends("0.9", { ...from(0, 0.8), format: { numbers: "percent" } })).toEqual([0, 1]);
  expect(ends("1", { ...from(0, 1), format: { numbers: "percent" } })).toEqual([0, 2]);
  expect(ends("90", { ...from(0, 100), format: { suffix: " %" } })).toEqual([0, 200]);
  expect(ends("35", { yMin: 10, yMax: 40 })).toEqual([10, 40]);
  expect(ends("35", { yMin: 60 })).toEqual([60, 61]);
});

it("finds the range of a number, whose start belongs to it", () => {
  const at = (value: Value) => {
    const { ranges: all, current } = gauge(value, { yMin: 0, yMax: 100, ranges });
    return current === undefined ? undefined : all[current]?.start;
  };
  expect(["0", "49.9", "50", "80", "100", "130", "-5", null].map(at)).toEqual([0, 0, 50, 80, 80, 80, 0, undefined]);
  const reached = gauge("100", {
    ranges: [
      { from: 0, label: "Too low", color: "red" },
      { from: 100, label: "Good", color: "green" },
    ],
  });
  expect(reached.ranges.map(({ label, start, end }) => [label, start, end])).toEqual([
    ["Too low", 0, 100],
    ["Good", 100, 200],
  ]);
  expect(reached.current).toBe(1);
  // Nothing is said about what lies before the first range.
  expect(gauge("5", { yMin: 0, yMax: 100, ranges: [{ from: 20, color: "blue" }] }).current).toBeUndefined();
});

it("says if the number or the goal is outside, and from which row it is", () => {
  expect(gauge("130", { yMax: 100 }).notes).toEqual(["The number is above the highest value of the gauge, 100."]);
  expect(gauge("-5", { yMin: 0, yMax: 100 }).notes).toEqual(["The number is below the lowest value of the gauge, 0."]);
  expect(gauge("5", { yMax: 100, goals: [{ value: 120 }] }).notes).toEqual([
    "The goal is not between the ends of the gauge.",
  ]);
  expect(gauge("5", {}, ["6", "7"]).row).toEqual({
    text: "The first of 3 rows",
    short: ["First of 3 rows", "First row"],
    isOldest: false,
  });
});

it("writes everything that its drawing says, and can be chosen with the keyboard", () => {
  const choose = vi.fn();
  const chart = gauge("72", { yMin: 0, yMax: 100, ranges, goals: [{ column: "target" }] });
  render(
    <PartContext value={{ choose, action: "Drill down", isChosen: false }}>
      <Gauge chart={chart} />
    </PartContext>,
  );
  expect(screen.getByText("50 to 80", { selector: "p" })).toBeDefined();
  expect(screen.getByText("target: 80")).toBeDefined();
  expect(
    within(screen.getByRole("list", { name: "Ranges" }))
      .getAllByRole("listitem")
      .map((item) => item.textContent),
  ).toEqual(["Low: 0 to 50", "50 to 80", "Good: 80 to 100"]);
  screen.getByRole("button", { name: "72. Drill down" }).click();
  expect(choose).toHaveBeenCalledWith(expect.objectContaining({ rows: [0] }), expect.anything());
});
