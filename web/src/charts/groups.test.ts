import { describe, expect, it } from "vitest";

import { resultFromColumns, type Value } from "../results/resultSet";
import { growth, linear } from "../test/growth";
import { type ColorSlot } from "./colors";
import {
  type ChartSpec,
  type Drawing,
  type KpiCard,
  outsideNotes,
  type PivotTable,
  prepareChart,
  type SeriesChart,
} from "./model";

const table = (
  rows: readonly (readonly [Value, Value, Value])[],
  { truncated = false, xType = "date", type = "numeric" } = {},
) =>
  resultFromColumns(
    [
      { name: "day", type: xType },
      { name: "channel", type: "text" },
      { name: "orders", type },
    ],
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
const rows = [
  ["2026-01-02", "Store", "3"],
  ["2026-01-01", "Online", "1"],
  ["2026-01-02", "Online", null],
  ["2026-01-01", null, "9"],
] as const;

describe("a grouped chart", () => {
  it("has a series for each name, and tells NULL from a missing row", () => {
    const { chart, notes, hints } = readySeriesChart(table(rows), lines);
    expect(chart.x).toHaveLength(2);
    expect(chart.series.map(({ label, numbers }) => [label, numbers])).toEqual([
      ["Online", [1, null]],
      ["Store", [null, 3]],
      ["NULL", [9, null]],
    ]);
    expect(chart.series.map(({ valueAt }) => valueAt(1))).toEqual([null, "3", undefined]);
    // The gap itself is on the drawing, so only whoever makes the chart needs the reason.
    expect(notes).toEqual(["1 value is NULL or not finite, and left out as gaps."]);
    expect(hints).toEqual(["2 points have no row in the result, so the line is interrupted there."]);
    expect(readySeriesChart(table(rows), { ...lines, type: "area", stacked: true }).hints).toEqual([
      "2 points have no row in the result, and count as zero in the stack.",
    ]);
    expect(readySeriesChart(table(rows), { ...lines, type: "bar" }).hints).toBeUndefined();
  });

  it("asks what to do with several rows for one place, and never picks one", () => {
    const twice = table([...rows, ["2026-01-01", "Online", "4"]]);
    const prepared = prepareChart(twice, lines);
    expect(prepared.state === "incompatible" && prepared.reason).toMatch(
      /^2 rows have the same "day" and "channel": Jan 1, 2026 and Online\. Choose/,
    );
    const { chart, notes } = readySeriesChart(twice, { ...lines, combine: "sum" });
    expect(chart.series[0]?.numbers).toEqual([5, null]);
    expect(notes).toContain("1 value adds up several rows.");
  });

  it("says that combined values can be incomplete", () => {
    expect(ready(table(rows, { truncated: true }), { ...lines, combine: "sum" }).notes).toContain(
      "Rows are missing, so values can be incomplete.",
    );
  });

  const many = table(
    Array.from(
      { length: 24 },
      (_, index) =>
        [`2026-01-0${String((index % 2) + 1)}`, `group ${String(Math.floor(index / 2))}`, String(index)] as const,
    ),
  );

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
    const { chart } = readySeriesChart(
      table(
        [
          ["9007199254740992", "a", "1"],
          ["9007199254740993", "a", "2"],
          ["1.0", "a", "3"],
          ["1.00", "b", "4"],
        ],
        { xType: "numeric" },
      ),
      { ...lines, type: "bar" },
    );
    expect(chart.x).toEqual(["9007199254740992", "9007199254740993", "1.0"]);
  });
});

it("waits for all rows before it combines them", () => {
  const some = { ...table(rows), partial: true };
  expect(prepareChart(some, { ...lines, type: "pivot" }).state).toBe("waiting");
  expect(prepareChart(some, lines).state).toBe("waiting");
  // A part of a part would look like a part of the whole.
  expect(prepareChart(some, { type: "pie", x: "channel", series: [{ column: "orders" }] }).state).toBe("waiting");
  expect(prepareChart(some, { type: "line", x: "day", series: [{ column: "orders" }] }).state).toBe("ready");
});

it("keeps the order of the query for dates that it has only once", () => {
  const datesOf = (...days: string[]) =>
    readySeriesChart(table(days.map((date, index) => [date, String(index), "1"] as const)), { ...lines, type: "bar" })
      .chart.x;
  expect(datesOf("2026-01-01", "2026-01-03", "2026-01-02")).toEqual(["Jan 1, 2026", "Jan 3, 2026", "Jan 2, 2026"]);
  expect(datesOf("2026-01-03", "2026-01-02", "2026-01-01")).toEqual(["Jan 3, 2026", "Jan 2, 2026", "Jan 1, 2026"]);
});

it("counts values outside of fixed ends, also in a stack", () => {
  const spec: ChartSpec = { ...lines, type: "bar", yMin: 2, yMax: 10 };
  const values = table([
    ["2026-01-01", "a", "6"],
    ["2026-01-01", "b", "7"],
  ]);
  // Bars start at zero, whatever was chosen.
  expect(readySeriesChart(values, spec)).toMatchObject({ notes: [], chart: { limits: { min: 0, max: 10 } } });
  const outside = (changes: Partial<ChartSpec>, hidden: string[] = [], result = values) =>
    outsideNotes(ready(result, { ...spec, ...changes }).chart as Drawing, new Set(hidden));
  expect(outside({})).toEqual([]);
  expect(outside({ stacked: true })).toEqual(["1 value is outside the vertical axis, which has fixed ends."]);
  // Only what is visible, and what the result has.
  expect(outside({ stacked: true }, ["value a"])).toEqual([]);
  expect(
    outside(
      { stacked: true, yMax: 5 },
      [],
      table([
        ["2026-01-01", "a", "6"],
        ["2026-01-02", "b", "1"],
      ]),
    ),
  ).toEqual(["1 value is outside the vertical axis, which has fixed ends."]);
});

describe("the order of positions", () => {
  const order = (type: string, rows: [Value, string][], spec: Partial<ChartSpec> = {}) => {
    const { chart } = ready(
      table(
        rows.map(([x, group]) => [x, group, "1"] as const),
        { xType: type },
      ),
      { ...lines, type: "pivot", combine: "sum", ...spec },
    );
    return (chart as PivotTable).rows.map(({ value }) => value).join(" ");
  };

  it("is that of the query if the query decided it", () => {
    expect(
      order("text", [
        ["c", "1"],
        ["c", "2"],
        ["a", "2"],
        ["b", "1"],
        ["b", "2"],
      ]),
    ).toBe("c a b");
    const { chart } = ready(
      table([
        ["2026-01-02", "", "9"],
        ["2026-01-03", "", "5"],
        ["2026-01-01", "", "1"],
      ]),
      { type: "pivot", x: "day", series: lines.series },
    );
    expect((chart as PivotTable).rows.map(({ row }) => row)).toEqual([0, 1, 2]);
  });

  it("agrees with every group if names come from several of them", () => {
    expect(
      order("text", [
        ["01", "IT"],
        ["03", "IT"],
        ["01", "ES"],
        ["02", "ES"],
      ]),
    ).toBe("01 02 03");
    expect(
      order("text", [
        ["03", "IT"],
        ["01", "IT"],
        ["02", "ES"],
        ["01", "ES"],
      ]),
    ).toBe("03 02 01");
    expect(
      order("text", [
        ["Jan", "IT"],
        ["Mar", "IT"],
        ["Jan", "ES"],
        ["Feb", "ES"],
        ["Mar", "ES"],
      ]),
    ).toBe("Jan Feb Mar");
    // No order agrees with both. Nothing is lost.
    expect(
      order("text", [
        ["a", "1"],
        ["c", "1"],
        ["b", "1"],
        ["b", "2"],
        ["c", "2"],
        ["a", "2"],
      ])
        .split(" ")
        .sort(),
    ).toEqual(["a", "b", "c"]);
  });

  it("is the natural one for numbers and dates, in the direction of the query", () => {
    expect(
      order("integer", [
        ["1", "a"],
        ["10", "a"],
        ["2", "b"],
        ["10", "b"],
      ]),
    ).toBe("1 2 10");
    expect(
      order(
        "integer",
        [
          ["10", "a"],
          ["1", "a"],
          ["10", "b"],
          ["2", "b"],
        ],
        { type: "pivot" },
      ),
    ).toBe("10 2 1");
    expect(
      order("date", [
        ["2026-03-01", "a"],
        ["2026-01-01", "a"],
        ["2026-02-01", "b"],
        ["2026-01-01", "b"],
      ]),
    ).toBe("2026-03-01 2026-02-01 2026-01-01");
  });

  it("is never that of the alphabet for words", () => {
    expect(
      order("text", [
        ["Monday", "A"],
        ["Tuesday", "A"],
        ["Friday", "B"],
      ]),
    ).toBe("Monday Tuesday Friday");
    expect(
      order("text", [
        ["Monday", "A"],
        ["Tuesday", "A"],
        ["Monday", "B"],
        ["Friday", "B"],
      ]),
    ).toBe("Monday Tuesday Friday");
    expect(
      order("text", [
        ["b", "1"],
        ["a", "1"],
        ["a", "2"],
        ["b", "2"],
      ]),
    ).toBe("b a");
  });

  it("is that of the query for numbers if every group has the same", () => {
    expect(
      order("integer", [
        ["2025", "a"],
        ["2023", "a"],
        ["2024", "a"],
        ["2025", "b"],
        ["2024", "b"],
      ]),
    ).toBe("2025 2023 2024");
    expect(
      order("integer", [
        ["2025", "a"],
        ["2023", "a"],
        ["2023", "b"],
        ["2025", "b"],
      ]),
    ).toBe("2023 2025");
  });

  it("has NULL first if its group has nothing else", () => {
    expect(
      order("date", [
        [null, "A"],
        ["2026-01-03", "B"],
        ["2026-01-02", "B"],
      ]),
    ).toBe(" 2026-01-03 2026-01-02");
    expect(
      order("date", [
        [null, "A"],
        ["2026-01-03", "B"],
        ["2026-01-01", "B"],
        ["2026-01-02", "C"],
        ["2026-01-01", "C"],
      ]),
    ).toBe(" 2026-01-03 2026-01-02 2026-01-01");
  });

  it("has NULL and the ends of time where the query has them", () => {
    const days = ["2026-03-01", "2026-02-01"];
    const down = (values: Value[]) =>
      order(
        "date",
        values.flatMap((value): [Value, string][] => [[value, "a"]]),
      );
    // DESC NULLS LAST, and DESC.
    expect(down([...days, null])).toBe("2026-03-01 2026-02-01 ");
    expect(down([null, ...days])).toBe(" 2026-03-01 2026-02-01");
    const all = ["-infinity", "0044-03-15 BC", "0001-01-01", "2026-01-01", "12026-01-01", "300000-01-01", "infinity"];
    const mixed = [3, 0, 6, 2, 5, 1, 4].map((index): [Value, string] => [all[index] ?? "", "a"]);
    // The first one comes back later, so the query has no order.
    expect(order("date", [...mixed, ...mixed.slice(0, 1)])).toBe(all.join(" "));
    expect(order("date", mixed)).toBe(mixed.map(([value]) => value).join(" "));
  });
});

describe("the others in a stack", () => {
  const groups = (...values: string[]) =>
    table(values.map((value, index) => ["2026-01-01", `group ${String(index)}`, value] as const));
  const stack: ChartSpec = { ...lines, type: "bar", stacked: true };
  const tens = Array.from({ length: 7 }, () => "10");

  it("do not cancel each other out", () => {
    const { chart } = readySeriesChart(groups(...tens, "5", "-5"), { ...stack, yMax: 72 });
    expect(chart.series.slice(7).map(({ label, numbers }) => [label, numbers])).toEqual([
      ["Other (2), above zero", [5]],
      ["Other (2), below zero", [-5]],
    ]);
    expect(outsideNotes(chart, new Set())).toEqual(["1 value is outside the vertical axis, which has fixed ends."]);
    expect(readySeriesChart(groups(...tens, "-3", "-5"), stack).chart.series.at(-1)).toMatchObject({
      label: "Other (2)",
      numbers: [-8],
    });
  });

  it("are not lost because of one that cannot be drawn, which is counted", () => {
    const { chart, notes } = readySeriesChart(groups(...tens, "5", "NaN", "Infinity", "2"), stack);
    expect(chart.series.at(-1)?.numbers).toEqual([7]);
    expect(notes).toEqual(["2 values are NULL or not finite, and left out as gaps."]);
  });
});

it("ranks groups exactly", () => {
  const amounts = [
    ...Array.from({ length: 7 }, () => "2000000000000000"),
    "1000000000000000.01",
    "-1000000000000000.02",
  ];
  const { chart } = readySeriesChart(
    table(amounts.map((amount, index) => ["2026-01-01", `group ${String(index)}`, amount] as const)),
    lines,
  );
  expect(chart.series.at(-1)?.label).toBe("group 8");
});

it("does not count what ends at the limit, where fractions are not exact", () => {
  const { chart } = ready(
    table([
      ["2026-01-01", "a", "0.1"],
      ["2026-01-01", "b", "0.2"],
    ]),
    { ...lines, type: "bar", stacked: true, yMax: 0.3 },
  );
  expect(outsideNotes(chart as Drawing, new Set())).toEqual([]);
});

it("does not say that a query returned nothing if its first row was too large", () => {
  const prepared = prepareChart(table([], { truncated: true }), { type: "kpi", x: "", series: lines.series });
  expect(prepared.state === "incompatible" && prepared.reason).toBe("The first row is too large to be loaded.");
});

it("says that finite numbers are too large to be drawn", () => {
  const { notes } = ready(
    table([
      ["2026-01-01", "a", "2e308"],
      ["2026-01-02", "a", "1"],
    ]),
    lines,
  );
  expect(notes).toEqual(["1 value is too large to be drawn, and left out. The table has them all."]);
});

it("needs only the columns that it shows", () => {
  const series = [{ column: "orders" }, { column: "gone" }];
  expect(prepareChart(table([["2026-01-01", "a", "1"]]), { type: "kpi", x: "", series }).state).toBe("ready");
  expect(prepareChart(table([["2026-01-01", "a", "1"]]), { ...lines, series }).state).toBe("ready");
  expect(prepareChart(table([["2026-01-01", "a", "1"]]), { type: "bar", x: "day", series }).state).toBe("incompatible");
});

it("has one colour for NULL in every chart, and another one for the text", () => {
  const values = table(
    [
      ["x", null, "1"],
      ["x", "null", "2"],
    ],
    { xType: "text" },
  );
  const colorsOf = (spec: ChartSpec) => {
    const known = new Map<string, ColorSlot>();
    prepareChart(values, spec, known);
    return known;
  };
  const grouped = colorsOf({ ...lines, type: "bar" });
  expect(grouped.size).toBe(2);
  const pie = colorsOf({ type: "pie", x: "channel", series: [{ column: "orders" }] });
  expect(new Set(pie.keys())).toEqual(new Set(grouped.keys()));
});

it("says that dates are written in full, because months would look the same", () => {
  const short = { dates: "month" } as const;
  const days = table([
    ["2026-01-01", "a", "1"],
    ["2026-01-02", "a", "2"],
  ]);
  const note = "Several dates are in the same month, so they are written in full.";
  for (const type of ["pivot", "bar"] as const) {
    expect(ready(days, { ...lines, type, format: short }).hints).toEqual([note]);
  }
  const { chart, notes } = readySeriesChart(days, { ...lines, format: short });
  expect([notes, chart.xText(1)]).toEqual([[], "Jan 2, 2026"]);
});

describe("a pivot table", () => {
  const spec: ChartSpec = { type: "pivot", x: "day", group: "channel", series: [{ column: "orders" }] };
  const read = ({ rows, columns, cell, totals }: PivotTable) => ({
    columns: columns.map(({ label }) => label),
    rows: rows.map((row) => [row.label, ...columns.map((column) => cell(row, column, 0)), totals?.ofRow?.(row, 0)]),
    totals: totals && [...columns.map((column) => totals.ofColumn(column, 0)), totals.ofAll?.(0)],
  });

  it("adds up rows and says so, with exact totals", () => {
    const { chart, notes } = readyPivotTable(table([...rows, ["2026-01-02", "Store", "9007199254740993"]]), spec);
    expect(read(chart)).toEqual({
      columns: ["Online", "Store", "NULL"],
      rows: [
        ["Jan 1, 2026", "1", undefined, "9", "10"],
        ["Jan 2, 2026", null, "9007199254740996", undefined, "9007199254740996"],
      ],
      totals: ["1", "9007199254740996", "9", "9007199254741006"],
    });
    expect(notes).toEqual(["1 value adds up several rows."]);
  });

  it("takes the average of all rows, not of averages", () => {
    const values = table([
      ["2026-01-01", "a", "1"],
      ["2026-01-01", "a", "1"],
      ["2026-01-01", "b", "4"],
    ]);
    expect(read(readyPivotTable(values, { ...spec, combine: "average" }).chart).rows).toEqual([
      ["Jan 1, 2026", "1", "4", "2"],
    ]);
    // Values keep all their digits, and averages have four more than the longest one.
    const { format } = readyPivotTable(table([["2026-01-01", "a", "1.2345678"]]), {
      ...spec,
      combine: "average",
    }).chart;
    expect([format.number("1.2345678"), format.number("0.33333333333333333")]).toEqual(["1.2345678", "0.33333333333"]);
  });

  it("has no totals if rows are missing or are not combined", () => {
    const cut = readyPivotTable(table(rows, { truncated: true }), spec);
    expect(cut.chart.totals).toBeUndefined();
    expect(cut.notes).toEqual([
      "Rows are missing, so values can be incomplete.",
      "There are no totals, because rows are missing.",
    ]);
    expect(readyPivotTable(table(rows), { ...spec, combine: "none" }).chart.totals).toBeUndefined();
  });
});

it("a KPI card shows the first row, and says so", () => {
  const spec: ChartSpec = { type: "kpi", x: "", series: [{ column: "orders" }] };
  const { chart, notes } = readyKpiCard(table(rows), spec);
  expect(chart).toMatchObject({
    value: "3",
    label: "orders",
    compare: undefined,
    row: { text: "The first of 4 rows", isOldest: false },
  });
  expect(notes).toEqual([]);
  expect(readyKpiCard(table([["2026-01-01", "a", "1"]], { truncated: true }), spec).chart.row?.text).toBe(
    "The first of more than 1 row",
  );
  expect(readyKpiCard(table([["2026-01-01", "a", null]]), spec)).toMatchObject({
    notes: [],
    chart: { value: null, row: undefined },
  });
});

it("asks for a column that was never chosen", () => {
  const prepared = prepareChart(table(rows), { ...lines, x: "" });
  expect(prepared.state === "incompatible" && prepared.reason).toBe("Choose a column for the horizontal axis.");
});

it.each(["line", "bar", "scatter", "pivot"] as const)(
  "a %s takes a time that only grows with the rows, also with a group for each",
  (type) => {
    const prepare = (size: number) => {
      const values = table(
        Array.from({ length: size }, (_, index) => [String(index), `group ${String(index)}`, "1"] as const),
        { xType: "integer" },
      );
      return () => {
        prepareChart(values, { ...lines, type });
      };
    };
    expect(growth(prepare, 500, 4000)).toBeLessThan(linear);
  },
);
