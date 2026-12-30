import { describe, expect, it } from "vitest";

import { daily, products, regions } from "../gallery/data";
import { resultFromColumns, type Value } from "../results/resultSet";
import { parseTime } from "./format";
import { type ChartSpec, describeChart, type Drawing, isBlank, prepareChart, type SeriesChart } from "./model";

function ready(...[result, spec]: Parameters<typeof prepareChart>) {
  const prepared = prepareChart(result, spec);
  if (prepared.state !== "ready") {
    throw new Error(`The chart is ${prepared.state}`);
  }
  return { ...prepared, chart: prepared.chart as Drawing };
}

const pairs = (xType: string, x: Value[], y: Value[]) =>
  resultFromColumns(
    [
      { name: "x", type: xType },
      { name: "y", type: "numeric" },
    ],
    [x, y],
  );
const line: ChartSpec = { type: "line", x: "x", series: [{ column: "y" }] };

describe("positions", () => {
  it("reads the clock time of a timestamp, whatever its offset", () => {
    expect(parseTime("2026-03-01 09:30:00.25+05:30")).toEqual({
      clock: Date.UTC(2026, 2, 1, 9, 30, 0, 250),
      instant: Date.UTC(2026, 2, 1, 4, 0, 0, 250),
    });
    expect(parseTime("2026-03-01 09:00:00-03")?.instant).toBe(Date.UTC(2026, 2, 1, 12));
    expect(parseTime("2026-03-01")?.clock).toBe(Date.UTC(2026, 2, 1));
    expect(parseTime("infinity")).toBeNull();
    expect(parseTime("0044-03-15 BC")).toBeNull();
  });

  it("sorts by time and leaves out rows without one", () => {
    const { chart, notes } = ready(pairs("date", ["2026-01-03", null, "2026-01-01"], ["3", "9", "1"]), line);
    expect((chart as SeriesChart).rows).toEqual([2, 0]);
    expect((chart as SeriesChart).series[0]?.numbers).toEqual([1, 3]);
    expect(notes).toEqual(['1 row is not drawn, because "x" has no position on the axis.']);
  });

  it("keeps NULL and empty names apart, and the order of the rows", () => {
    const { chart } = ready(pairs("text", ["b", null, "", "a"], ["1", "2", "3", "4"]), { ...line, type: "bar" });
    expect((chart as SeriesChart).x).toEqual(["b", "NULL", "(empty)", "a"]);
  });

  it("shortens timestamps at midnight to dates", () => {
    const result = pairs("timestamp with time zone", ["2026-01-01 00:00:00+01", "2026-02-01 00:00:00+01"], ["1", "2"]);
    expect((ready(result, { ...line, type: "bar" }).chart as SeriesChart).x).toEqual(["Jan 1, 2026", "Feb 1, 2026"]);
  });
});

describe("values that cannot be drawn", () => {
  it("become gaps and are counted, never zeros", () => {
    const { chart, notes } = ready(pairs("integer", ["1", "2", "3"], ["5", null, "NaN"]), line);
    expect((chart as SeriesChart).series[0]?.numbers).toEqual([5, null, null]);
    expect(notes).toEqual(["2 values are NULL or not finite, and left out as gaps."]);
  });

  it.each<[string, ReturnType<typeof pairs>, ChartSpec, RegExp]>([
    ["a missing column", daily(3), line, /no column named "x"/],
    ["text as a value", regions, { type: "bar", x: "revenue", series: [{ column: "region" }] }, /"region" is text/],
    ["only NULLs", pairs("integer", ["1"], [null]), line, /Every value/],
    ["names on a scatter axis", pairs("text", ["a"], ["1"]), { ...line, type: "scatter" }, /numbers or dates/],
    ["a negative slice", regions, { type: "pie", x: "region", series: [{ column: "profit" }] }, /negative/],
    ["slices of nothing", pairs("text", ["a"], ["0"]), { ...line, type: "pie" }, /adds up to nothing/],
  ])("explains %s", (_, result, spec, reason) => {
    const prepared = prepareChart(result, spec);
    expect(prepared.state === "incompatible" && prepared.reason).toMatch(reason);
  });

  it("tells no rows from an unfit result", () => {
    expect(prepareChart(pairs("date", [], []), line).state).toBe("empty");
  });
});

it("tells slices apart that look the same", () => {
  const { chart } = ready(pairs("text", ["A", "A", null, "NULL", "", "(empty)"], ["6", "5", "4", "3", "2", "1"]), {
    ...line,
    type: "pie",
  });
  const slices = chart.type === "pie" ? chart.slices : [];
  expect(new Set(slices.map(({ key }) => key)).size).toBe(6);
  expect(slices.map(({ label }) => label)).toEqual(["A", "A", "NULL", '"NULL"', "(empty)", '"(empty)"']);
});

describe("columns with the same name", () => {
  const joined = resultFromColumns(
    [
      { name: "day", type: "date" },
      { name: "count", type: "bigint" },
      { name: "count", type: "bigint" },
    ],
    [["2026-01-01"], ["1"], ["2"]],
  );

  it("cannot be drawn by name, and says how to fix it", () => {
    const prepared = prepareChart(joined, { type: "bar", x: "day", series: [{ column: "count" }] });
    expect(prepared.state === "incompatible" && prepared.reason).toMatch(/2 columns named "count".*AS/);
  });

  it("can be drawn by position, and by name if only another name is repeated", () => {
    const { chart } = ready(joined, { type: "bar", x: "day", series: [{ column: 1 }, { column: 2 }] });
    expect((chart as SeriesChart).series).toMatchObject([
      { label: "count (column 2)", numbers: [1] },
      { label: "count (column 3)", numbers: [2] },
    ]);
  });
});

it("orders the repeated hour at the end of daylight saving time by instant", () => {
  const times = [
    "2026-10-25 02:00:00+02",
    "2026-10-25 02:30:00+02",
    "2026-10-25 02:00:00+01",
    "2026-10-25 02:30:00+01",
  ];
  const shuffled = [3, 1, 2, 0].map((index) => times[index] ?? null);
  const { chart } = ready(pairs("timestamp with time zone", shuffled, ["4", "2", "3", "1"]), line);
  expect((chart as SeriesChart).series[0]?.numbers).toEqual([1, 2, 3, 4]);
  // The clock went back, the line must not. Different instants never share a position,
  // because a stack is added up by position.
  const half = Date.UTC(2026, 9, 25, 2, 30);
  expect((chart as SeriesChart).x).toEqual([half - 1_800_000, half, half + 1, half + 2]);
});

it("places points by clock time after the repeated hour, and equal instants together", () => {
  const times = [
    "2026-10-25 02:30:00+02",
    "2026-10-25 02:00:00+01",
    "2026-10-25 02:00:00+01",
    "2026-10-25 03:00:00+01",
  ];
  const { chart } = ready(pairs("timestamp with time zone", times, ["1", "2", "3", "4"]), line);
  const half = Date.UTC(2026, 9, 25, 2, 30);
  expect((chart as SeriesChart).x).toEqual([half, half + 1, half + 1, half + 1_800_000]);
});

it("identifies slices by name, because their rank changes", () => {
  const keys = (values: string[]) => {
    const { chart } = ready(pairs("text", ["A", "B"], values), { ...line, type: "pie" });
    return chart.type === "pie" ? chart.slices.map(({ key }) => key) : [];
  };
  expect(keys(["5", "3"])).toEqual(keys(["5", "8"]).reverse());
});

it("adds up the smallest slices beyond the palette", () => {
  const { chart } = ready(products, { type: "pie", x: "product", series: [{ column: "orders" }] });
  expect(chart.type === "pie" && chart.slices.at(-1)).toMatchObject({ label: "Other (4)", value: 122, color: "other" });
  expect(chart.type === "pie" && chart.slices).toHaveLength(8);
});

it("describes only the slices that are visible", () => {
  const { chart } = ready(pairs("text", ["A", "B", "C"], ["50", "30", "20"]), { ...line, type: "pie" });
  const first = chart.type === "pie" ? chart.slices[0]?.key : undefined;
  expect(describeChart(chart, new Set())).toBe("Pie chart. A 50%, B 30%, C 20%.");
  expect(describeChart(chart, new Set([first ?? ""]))).toBe("Pie chart. B 60%, C 40%.");
});

it("says when only slices of zero are visible", () => {
  const { chart } = ready(pairs("text", ["A", "B", "C"], ["5", "0", "0"]), { ...line, type: "pie" });
  const first = chart.type === "pie" ? chart.slices[0]?.key : undefined;
  expect(isBlank(chart, new Set())).toBe(false);
  expect(isBlank(chart, new Set([first ?? ""]))).toBe(true);
});

it("says when numbers are too large to be drawn exactly", () => {
  const notes = (value: string) => ready(pairs("integer", ["1"], [value]), line).notes;
  expect(notes("9007199254740993")).toEqual([
    "1 value is too large to be drawn exactly. The tooltip and the table are exact.",
  ]);
  expect(notes("9007199254740992")).toEqual([]);
  expect(notes("12345678901234567.00")).toHaveLength(1);
  expect(notes("-9007199254740992.5")).toHaveLength(1);
  expect(notes("9007199254740992.00")).toEqual([]);
  // The difference is far smaller than a pixel.
  expect(notes("0.1")).toEqual([]);
});
