import { describe, expect, it } from "vitest";

import type { ClickValue } from "../api/types";
import { type ResultColumn, resultFromColumns, type ResultSet, type Value } from "../results/resultSet";
import { type ChartSpec, prepareChart } from "./model";
import type { ChartPart } from "./part";
import { addressWith, clickedValues, daysFrom, groupsOf, labelOfPart, valueText } from "./partValues";

const column = (name: string, type = "text", changes: Partial<ResultColumn> = {}): ResultColumn => ({
  name,
  type,
  ...changes,
});
const rowsOf = (columns: readonly ResultColumn[], rows: readonly (readonly Value[])[]) =>
  resultFromColumns(
    columns,
    columns.map((_, index) => rows.map((row) => row[index] ?? null)),
  );
const partOf = (
  result: ResultSet,
  rows: readonly number[],
  places: readonly number[] = [],
  changes: Partial<ChartPart> = {},
): ChartPart => ({ result, rows, places, ...changes });

function chartOf(result: ResultSet, spec: ChartSpec) {
  const prepared = prepareChart(result, spec);
  if (prepared.state !== "ready") {
    throw new Error(JSON.stringify(prepared));
  }
  return prepared.chart;
}

describe("the rows behind the parts of a chart", () => {
  const sales = rowsOf(
    [column("month", "date", { period: "month" }), column("land"), column("n", "integer")],
    [
      ["2026-02-01", "IT", "5"],
      ["2026-01-01", "DE", "7"],
      ["2026-01-01", "IT", "3"],
      ["2026-01-01", null, "2"],
      ["2026-02-01", "", "1"],
    ],
  );

  it("knows them for each series and position, in the order of the axis", () => {
    const chart = chartOf(sales, { type: "line", x: "month", group: "land", series: [{ column: "n" }] });
    if (chart.type !== "line") {
      throw new Error(chart.type);
    }
    const found = chart.series.map((series, at) => [
      series.label,
      ...[0, 1].map((index) => chart.partAt(index, at)?.rows),
    ]);
    expect(Object.fromEntries(found.map(([label, ...rows]) => [label, rows]))).toEqual({
      IT: [[2], [0]],
      DE: [[1], undefined],
      NULL: [[3], undefined],
      "(empty)": [undefined, [4]],
    });
    const italy = chart.partAt(
      1,
      chart.series.findIndex(({ label }) => label === "IT"),
    );
    expect(italy?.label).toMatch(/2026, IT$/);
    expect(italy && groupsOf(italy, [0, 1])).toEqual([
      { column: 0, values: ["2026-02-01"] },
      { column: 1, values: ["IT"] },
    ]);
  });

  it("tells NULL from an empty text", () => {
    expect(groupsOf(partOf(sales, [3]), [1])).toEqual([{ column: 1, empty: true }]);
    expect(groupsOf(partOf(sales, [4]), [1])).toEqual([{ column: 1, values: [""] }]);
  });

  it("puts all small groups into the other one, and only those", () => {
    const lands = Array.from({ length: 12 }, (_, index) => `L${String(index)}`);
    const many = rowsOf(
      [column("land"), column("n", "integer")],
      [...lands.map((land, index) => [land, String(100 - index)]), [null, "1"], ["odd", "NaN"]],
    );
    const pie = chartOf(many, { type: "pie", x: "land", series: [{ column: "n" }] });
    if (pie.type !== "pie") {
      throw new Error(pie.type);
    }
    const other = pie.slices.at(-1);
    expect(other?.key).toBe("other");
    // The row without a number has no slice, so it belongs to none.
    expect(other && groupsOf(other.part, [0])).toEqual([
      { column: 0, values: ["L7", "L8", "L9", "L10", "L11"], empty: true },
    ]);
  });

  it("splits the other group of a stack at zero, as the drawing does", () => {
    const rows = Array.from({ length: 10 }, (_, index): Value[] => [
      "2026-01-01",
      `L${String(index)}`,
      String(index === 9 ? -1 : 100 - index * 10),
    ]);
    const chart = chartOf(rowsOf(sales.columns, rows), {
      type: "bar",
      x: "month",
      group: "land",
      stacked: true,
      series: [{ column: "n" }],
    });
    if (chart.type !== "bar") {
      throw new Error(chart.type);
    }
    const partsOf = (key: string) =>
      chart.partAt(
        0,
        chart.series.findIndex((series) => series.key === key),
      );
    expect([partsOf("other")?.rows, partsOf("other below")?.rows]).toEqual([[7, 8], [9]]);
  });

  it("has all rows of a cell that adds up several", () => {
    const wide = rowsOf(
      [column("land"), column("state"), column("city"), column("shop"), column("n", "integer")],
      [
        ["IT", "new", "Rome", "a", "1"],
        ["IT", "new", "Bari", "b", "2"],
        ["IT", "paid", "Rome", "a", "4"],
        ["DE", "new", "Bonn", "a", "8"],
      ],
    );
    const pivot = chartOf(wide, {
      type: "pivot",
      x: "land",
      group: "state",
      combine: "sum",
      series: [{ column: "n" }],
    });
    if (pivot.type !== "pivot") {
      throw new Error(pivot.type);
    }
    const [row, state] = [pivot.rows[0], pivot.columns[0]];
    const part = row && state && pivot.partAt(row, state, 0);
    expect(part?.rows).toEqual([0, 1]);
    // Every city and shop in this cell belongs to it. Rome with b is not there, so the two could not be named apart.
    const inCell = [
      { column: 0, values: ["IT"] },
      { column: 1, values: ["new"] },
    ];
    expect(part && groupsOf(part, [0, 1, 2, 3])).toEqual(inCell);
    // At a limit, others could be missing.
    expect(part && groupsOf({ ...part, result: { ...wide, limited: true } }, [0, 1, 2, 3])).toHaveProperty("problem");
    expect(part && groupsOf({ ...part, result: { ...wide, truncated: true } }, [0, 1, 2, 3])).toHaveProperty("problem");
    // With every combination, the rows are told exactly, also at a limit.
    expect(part && groupsOf({ ...part, result: { ...wide, limited: true } }, [0, 1, 2])).toEqual([
      ...inCell,
      { column: 2, values: ["Rome", "Bari"] },
    ]);
    // One row says everything itself.
    expect(groupsOf(partOf({ ...wide, truncated: true }, [2]), [0, 1, 2])).toEqual([
      { column: 0, values: ["IT"] },
      { column: 1, values: ["paid"] },
      { column: 2, values: ["Rome"] },
    ]);
  });

  it("gives up where values do not say which rows are meant", () => {
    const twice = rowsOf(
      [column("land"), column("month"), column("n", "integer")],
      [
        ["IT", "1", "9"],
        ["IT", "2", "1"],
        ["DE", "1", "2"],
      ],
    );
    expect(groupsOf(partOf(twice, [1, 2], [0]), [0, 1])).toHaveProperty("problem");
    const many = rowsOf(
      [column("id")],
      Array.from({ length: 1001 }, (_, index) => [String(index)]),
    );
    expect(groupsOf(partOf(many, [...Array(1001).keys()], [0]), [0])).toHaveProperty("problem");
  });
});

describe("the values for filters", () => {
  const result = rowsOf(
    [
      column("land"),
      column("at", "timestamp with time zone", { period: "month" }),
      column("day", "date"),
      column("ok", "boolean"),
      column("n", "numeric"),
      column("land"),
    ],
    [
      ["IT", "2026-01-01 00:00:00+01", "2026-01-31", "t", "1.50", "x"],
      [null, "2026-02-01 00:00:00+01", null, "f", "2", "x"],
    ],
  );
  const named = rowsOf(result.columns.slice(0, 5), [
    ["IT", "2026-01-01 00:00:00+01", "2026-01-31", "t", "1.50"],
    ["DE", "2026-02-01 00:00:00+01", "2026-02-01", "f", "2"],
    [null, null, null, null, null],
    ["", "infinity", null, null, null],
  ]);
  const give = (rows: readonly number[], value: Partial<ClickValue> & Pick<ClickValue, "column">) => {
    const found = clickedValues(partOf(named, rows), [{ name: "f", type: "text", ...value }]);
    return "problem" in found ? "problem" : found.values.f;
  };

  it("writes each type as its filter reads it", () => {
    expect(give([0], { column: "land" })).toEqual(["IT"]);
    expect(give([0], { column: "ok", type: "boolean" })).toEqual(["true"]);
    expect(give([0], { column: "n", type: "number" })).toEqual(["1.50"]);
    expect(give([0], { column: "at", type: "timestamp" })).toEqual(["2026-01-01 00:00:00+01"]);
    expect(give([0], { column: "at", type: "date" })).toEqual(["2026-01-01"]);
    // A month is all of its days.
    expect(give([0], { column: "at", type: "period" })).toEqual(["2026-01-01..2026-01-31"]);
    // The question knows better than the editor, who decides only where it says nothing.
    expect(give([0], { column: "at", type: "period", period: "year" })).toEqual(["2026-01-01..2026-01-31"]);
    expect(give([1], { column: "day", type: "period", period: "quarter" })).toEqual(["2026-02-01..2026-04-30"]);
  });

  it("does nothing with what a filter cannot look for", () => {
    for (const rows of [[2], [3], [0, 2]]) {
      expect(give(rows, { column: "land", multiple: true })).toBe("problem");
    }
    expect(give([0], { column: "n", type: "integer" })).toBe("problem");
    expect(give([0], { column: "land", type: "number" })).toBe("problem");
    expect(give([0], { column: "land", type: "period", period: "day" })).toBe("problem");
    expect(give([0], { column: "day", type: "period" })).toBe("problem");
    expect(give([3], { column: "at", type: "period" })).toBe("problem");
    expect(give([0], { column: "gone" })).toBe("problem");
    expect(clickedValues(partOf(result, [0]), [{ column: "land", name: "f", type: "text" }])).toHaveProperty("problem");
  });

  it("gives several values only to a filter that takes them", () => {
    expect(give([0, 1], { column: "land" })).toBe("problem");
    expect(give([0, 1], { column: "land", multiple: true })).toEqual(["IT", "DE"]);
  });

  it("sets nothing if one of several values is missing", () => {
    expect(
      clickedValues(partOf(named, [3]), [
        { column: "land", name: "a", type: "text" },
        { column: "at", name: "b", type: "text" },
      ]),
    ).toHaveProperty("problem");
  });

  it.each([
    ["2024-02-01", "month", "2024-02-01..2024-02-29"],
    ["2025-12-29", "week", "2025-12-29..2026-01-04"],
    ["2026-10-01 00:00:00", "quarter", "2026-10-01..2026-12-31"],
    ["2026-01-01 00:00:00-05:30", "year", "2026-01-01..2026-12-31"],
    ["0099-01-01", "day", "0099-01-01..0099-01-01"],
    ["0044-03-01 BC", "month", undefined],
    ["infinity", "day", undefined],
  ] as const)("ends the period of %s by %s", (text, period, days) => {
    expect(daysFrom(text, period)).toBe(days);
  });
});

it("writes addresses in which no value ends another", () => {
  expect(addressWith("/dashboards/1", { a: ["x&b=1#", "é/.."], c: ["%20"] })).toBe(
    "/dashboards/1?a=x%26b%3D1%23&a=%C3%A9%2F..&c=%2520",
  );
  expect(addressWith("/questions/1", {})).toBe("/questions/1");
});

it("names parts by their values", () => {
  const result = rowsOf(
    [
      column("month", "date", { period: "month" }),
      column("land", "text", { title: "Country" }),
      column("n", "integer"),
    ],
    [
      ["2026-01-01", null, "5"],
      ["2026-01-01", "", "5"],
    ],
  );
  expect(labelOfPart(partOf(result, [0], [], { column: 2 }), [0, 1])).toMatch(/^Jan 2026, no Country$/);
  expect(valueText(partOf(result, [1]), 1, "")).toBe("empty Country");
  expect(labelOfPart(partOf(result, [0], [], { column: 2 }), [])).toBe("5");
  expect(labelOfPart(partOf(result, [0], [], { label: "Total" }), [0])).toBe("Total");
});
