import { describe, expect, it } from "vitest";

import { resultFromColumns, type Value } from "../results/resultSet";
import { growth, linear } from "../test/growth";
import { type ChartSpec, type KpiCard, type PivotTable, prepareChart, type SeriesChart } from "./model";

const table = (rows: readonly (readonly [Value, Value, Value])[], { truncated = false, xType = "date", type = "numeric" } = {}) =>
  resultFromColumns(
    [{ name: "day", type: xType }, { name: "channel", type: "text" }, { name: "orders", type }],
    [rows.map(([x]) => x), rows.map(([, group]) => group), rows.map(([, , value]) => value)],
    truncated,
  );

function ready(...[result, spec]: Parameters<typeof prepareChart>) {
  const prepared = prepareChart(result, spec);
  if (prepared.state !== "ready") {
    throw new Error(prepared.state === "incompatible" ? prepared.reason : prepared.state);
  }
  return prepared;
}

type Arguments = Parameters<typeof ready>;
const readySeriesChart = (...of: Arguments) => ({ ...ready(...of), chart: ready(...of).chart as SeriesChart });
const readyPivotTable = (...of: Arguments) => ({ ...ready(...of), chart: ready(...of).chart as PivotTable });
const readyKpiCard = (...of: Arguments) => ({ ...ready(...of), chart: ready(...of).chart as KpiCard });

const lines: ChartSpec = { type: "line", x: "day", group: "channel", series: [{ column: "orders" }] };
const rows = [["2026-01-02", "Store", "3"], ["2026-01-01", "Online", "1"], ["2026-01-02", "Online", null], ["2026-01-01", null, "9"]] as const;

describe("a grouped chart", () => {
  it("has a series for each name, and tells NULL from a missing row", () => {
    const { chart, notes } = readySeriesChart(table(rows), lines);
    expect(chart.x).toHaveLength(2);
    expect(chart.series.map(({ label, numbers }) => [label, numbers])).toEqual([["Online", [1, null]], ["Store", [null, 3]], ["NULL", [9, null]]]);
    expect(chart.series.map(({ valueAt }) => valueAt(1))).toEqual([null, "3", undefined]);
    expect(notes).toEqual(["1 value is NULL or not finite, and left out as gaps.", "2 gaps have no row in the result."]);
  });

  it("asks what to do with several rows for one place, and never picks one", () => {
    const twice = table([...rows, ["2026-01-01", "Online", "4"]]);
    const prepared = prepareChart(twice, lines);
    expect(prepared.state === "incompatible" && prepared.reason).toMatch(/^2 rows have the same "day" and "channel": Jan 1, 2026 and Online\. Choose/);
    const { chart, notes } = readySeriesChart(twice, { ...lines, combine: "sum" });
    expect(chart.series[0]?.numbers).toEqual([5, null]);
    expect(notes).toContain("1 value adds up several rows.");
  });

  it("says that combined values can be incomplete", () => {
    expect(ready(table(rows, { truncated: true }), { ...lines, combine: "sum" }).notes).toContain("Rows are missing, so values can be incomplete.");
  });

  const many = table(Array.from({ length: 24 }, (_, index) => [`2026-01-0${String((index % 2) + 1)}`, `group ${String(Math.floor(index / 2))}`, String(index)] as const));

  it("adds up small groups in a stack, whose height is the total", () => {
    const { chart } = readySeriesChart(many, { ...lines, type: "bar", stacked: true });
    expect(chart.series.map(({ label }) => label).slice(-2)).toEqual(["group 11", "Other (5)"]);
    const total = (index: number) => chart.series.reduce((sum, { numbers }) => sum + (numbers[index] ?? 0), 0);
    expect([total(0), total(1)]).toEqual([132, 144]);
    expect(chart.series.at(-1)?.valueAt(1)).toBe("25");
  });

  it("says that small groups are missing beside each other", () => {
    const { chart, notes } = readySeriesChart(many, lines);
    expect(chart.series).toHaveLength(8);
    expect(notes).toEqual(["Showing the largest 8 of 12 groups. The table has them all."]);
  });

  it("keeps every row of a scatter chart as a dot", () => {
    const { chart } = readySeriesChart(table([...rows, ["2026-01-01", "Online", "4"]]), { ...lines, type: "scatter" });
    expect(chart.x).toHaveLength(5);
    expect(chart.series[0]?.numbers.filter((number) => number !== null)).toEqual([1, 4]);
  });

  it("does not take close numbers for one position", () => {
    const { chart } = readySeriesChart(table([["9007199254740992", "a", "1"], ["9007199254740993", "a", "2"], ["1.0", "a", "3"], ["1.00", "b", "4"]], { xType: "numeric" }), { ...lines, type: "bar" });
    expect(chart.x).toEqual(["9007199254740992", "9007199254740993", "1.0"]);
  });
});

it("waits for all rows before it combines them", () => {
  const some = { ...table(rows), partial: true };
  expect(prepareChart(some, { ...lines, type: "pivot" }).state).toBe("waiting");
  expect(prepareChart(some, lines).state).toBe("waiting");
  expect(prepareChart(some, { type: "line", x: "day", series: [{ column: "orders" }] }).state).toBe("ready");
});

it("puts dates in order, unless the query has them backwards", () => {
  const datesOf = (...days: string[]) => readySeriesChart(table(days.map((date, index) => [date, String(index), "1"] as const)), { ...lines, type: "bar" }).chart.x;
  expect(datesOf("2026-01-01", "2026-01-03", "2026-01-02")).toEqual(["Jan 1, 2026", "Jan 2, 2026", "Jan 3, 2026"]);
  expect(datesOf("2026-01-03", "2026-01-02", "2026-01-01")).toEqual(["Jan 3, 2026", "Jan 2, 2026", "Jan 1, 2026"]);
});

it("counts values outside of fixed ends, also in a stack", () => {
  const spec: ChartSpec = { ...lines, type: "bar", yMin: 2, yMax: 10 };
  const values = table([["2026-01-01", "a", "6"], ["2026-01-01", "b", "7"]]);
  // Bars start at zero, whatever was chosen.
  expect(readySeriesChart(values, spec)).toMatchObject({ notes: [], chart: { limits: { min: 0, max: 10 } } });
  expect(ready(values, { ...spec, stacked: true }).notes).toEqual(["1 value is outside the vertical axis, which has fixed ends."]);
});

describe("a pivot table", () => {
  const spec: ChartSpec = { type: "pivot", x: "day", group: "channel", series: [{ column: "orders" }] };
  const read = ({ rows, columns, cell, totals }: PivotTable) => ({
    columns: columns.map(({ label }) => label),
    rows: rows.map((row) => [row.label, ...columns.map((column) => cell(row, column, 0)), totals?.ofRow(row, 0)]),
    totals: totals && [...columns.map((column) => totals.ofColumn(column, 0)), totals.ofAll(0)],
  });

  it("adds up rows and says so, with exact totals", () => {
    const { chart, notes } = readyPivotTable(table([...rows, ["2026-01-02", "Store", "9007199254740993"]]), spec);
    expect(read(chart)).toEqual({
      columns: ["Online", "Store", "NULL"],
      rows: [["Jan 2, 2026", null, "9007199254740996", undefined, "9007199254740996"], ["Jan 1, 2026", "1", undefined, "9", "10"]],
      totals: ["1", "9007199254740996", "9", "9007199254741006"],
    });
    expect(notes).toEqual(["1 value adds up several rows."]);
  });

  it("takes the average of all rows, not of averages", () => {
    const values = table([["2026-01-01", "a", "1"], ["2026-01-01", "a", "1"], ["2026-01-01", "b", "4"]]);
    expect(read(readyPivotTable(values, { ...spec, combine: "average" }).chart).rows).toEqual([["Jan 1, 2026", "1", "4", "2"]]);
  });

  it("has no totals if rows are missing or are not combined", () => {
    const cut = readyPivotTable(table(rows, { truncated: true }), spec);
    expect(cut.chart.totals).toBeUndefined();
    expect(cut.notes).toEqual(["Rows are missing, so values can be incomplete.", "There are no totals, because rows are missing."]);
    expect(readyPivotTable(table(rows), { ...spec, combine: "none" }).chart.totals).toBeUndefined();
  });
});

it("a KPI card shows the first row, and says so", () => {
  const spec: ChartSpec = { type: "kpi", x: "", series: [{ column: "orders" }] };
  const { chart, notes } = readyKpiCard(table(rows), spec);
  expect(chart).toMatchObject({ value: "3", label: "orders", compare: undefined });
  expect(notes).toEqual(["From the first of 4 rows."]);
  expect(readyKpiCard(table([["2026-01-01", "a", null]]), spec)).toMatchObject({ notes: [], chart: { value: null } });
});

it("asks for a column that was never chosen", () => {
  const prepared = prepareChart(table(rows), { ...lines, x: "" });
  expect(prepared.state === "incompatible" && prepared.reason).toBe("Choose a column for the horizontal axis.");
});

it.each(["line", "bar", "scatter", "pivot"] as const)("a %s takes a time that only grows with the rows, also with a group for each", (type) => {
  const prepare = (size: number) => {
    const values = table(Array.from({ length: size }, (_, index) => [String(index), `group ${String(index)}`, "1"] as const), { xType: "integer" });
    return () => { prepareChart(values, { ...lines, type }); };
  };
  expect(growth(prepare, 500, 4000)).toBeLessThan(linear);
});
