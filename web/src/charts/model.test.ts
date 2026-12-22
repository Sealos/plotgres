import { describe, expect, it } from "vitest";

import { daily, products, regions } from "../gallery/data";
import { resultFromColumns, type Value } from "../results/resultSet";
import { type ChartSpec, clockTime, prepareChart, type SeriesChart } from "./model";

function ready(...[result, spec]: Parameters<typeof prepareChart>) {
  const prepared = prepareChart(result, spec);
  if (prepared.state !== "ready") {
    throw new Error(`The chart is ${prepared.state}`);
  }
  return prepared;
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
    expect(clockTime("2026-03-01 09:30:00.25+05:30")).toBe(Date.UTC(2026, 2, 1, 9, 30, 0, 250));
    expect(clockTime("2026-03-01")).toBe(Date.UTC(2026, 2, 1));
    expect(clockTime("infinity")).toBeNull();
    expect(clockTime("0044-03-15 BC")).toBeNull();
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
    expect((ready(result, { ...line, type: "bar" }).chart as SeriesChart).x).toEqual(["2026-01-01", "2026-02-01"]);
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
