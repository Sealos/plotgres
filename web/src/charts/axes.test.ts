import { describe, expect, it } from "vitest";

import { draw, largestError } from "../test/draw";
import { resultFromColumns, type Value } from "../results/resultSet";
import { alignedTicks, haveSameUnits, placesOf, ticksBeside, withGoals } from "./axes";
import { type ChartSpec, describeChart, outsideNotes, prepareChart, type SeriesChart } from "./model";
import { type ChartColors, seriesOption } from "./options";

const result = (names: Record<string, string>, ...rows: Value[][]) =>
  resultFromColumns(
    Object.entries(names).map(([name, type]) => ({ name, type })),
    Object.keys(names).map((_, column) => rows.map((row) => row[column] ?? null)),
  );
const sales = result(
  { month: "text", revenue: "integer", rate: "numeric", target: "integer" },
  ["Jan", "40000", "0.1", "45000"],
  ["Feb", "52000", "0.35", "45000"],
  ["Mar", "48000", "0.2", "50000"],
);
const both: ChartSpec = {
  type: "bar",
  x: "month",
  series: [{ column: "revenue" }, { column: "rate", asLine: true, rightAxis: true }],
  right: { format: { numbers: "percent" } },
  format: { prefix: "€" },
};

function ready(rows: typeof sales, spec: ChartSpec) {
  const prepared = prepareChart(rows, spec);
  if (prepared.state !== "ready") {
    throw new Error(prepared.state === "incompatible" ? prepared.reason : prepared.state);
  }
  return { ...prepared, chart: prepared.chart as SeriesChart };
}
const colors: ChartColors = {
  series: { 1: "a", 2: "b", 3: "c", 4: "d", 5: "e", 6: "f", 7: "g", 8: "h", other: "i" },
  surface: "white",
  text: "black",
  muted: "gray",
  line: "gray",
  axis: "gray",
  font: "sans-serif",
};
interface Axis {
  min?: number;
  max?: number;
  interval?: number;
  name?: string;
  show?: boolean;
  position?: string;
  axisLabel: { formatter: (value: number) => string };
}
interface Drawn {
  id: string;
  type: string;
  yAxisIndex?: number;
  stack?: string;
  lineStyle?: { type?: unknown };
  data: unknown;
  markLine?: { data: unknown };
  label?: { formatter: () => string };
}
function drawn(rows: typeof sales, spec: ChartSpec, hidden = new Set<string>()) {
  const { yAxis, series } = seriesOption(ready(rows, spec).chart, hidden, colors, 600, false, 300);
  return { axes: [yAxis].flat() as unknown as Axis[], series: series as unknown as Drawn[] };
}

describe("two axes", () => {
  it("have the same ticks at the same heights, and zero", () => {
    for (const [left = [], right = [], ...more] of [
      [
        [40_000, 52_000],
        [0.1, 0.35],
      ],
      [[3], [1]],
      [
        [-20, 80],
        [5, 12],
      ],
      [
        [-5, -9],
        [3, 7],
      ],
      [[0, 0], [0.002]],
      [[1e9], [-1e-6, 1e-6]],
      [[], [4]],
    ]) {
      const ticks = alignedTicks([left, right, ...more], 5);
      const [one, other] = ticks.map(({ min, max, interval }) => [
        Math.round(min / interval),
        Math.round(max / interval),
      ]);
      expect(one).toEqual(other);
      for (const [index, numbers] of [left, right].entries()) {
        const { min = 1, max = 0 } = ticks[index] ?? {};
        expect(Math.min(0, ...numbers)).toBeGreaterThanOrEqual(min);
        expect(Math.max(0, ...numbers)).toBeLessThanOrEqual(max * (1 + 1e-9));
      }
    }
  });

  it("have no halves between whole numbers", () => {
    expect(alignedTicks([[7], [3]], 5).every(({ interval }) => Number.isInteger(interval))).toBe(true);
  });

  it("have names and units of their own", () => {
    const { axes, series } = drawn(sales, both);
    expect(axes).toMatchObject([
      { name: "revenue", min: 0 },
      { name: "rate", min: 0, position: "right" },
    ]);
    expect(axes[0]?.axisLabel.formatter(20_000)).toMatch(/^€20/);
    expect(axes[1]?.axisLabel.formatter(0.2)).toBe("20%");
    expect(series.map(({ type, yAxisIndex }) => [type, yAxisIndex])).toEqual([
      ["bar", undefined],
      ["line", 1],
    ]);
    expect(drawn(sales, { ...both, yTitle: "Euros", right: { title: "Share" } }).axes).toMatchObject([
      { name: "Euros" },
      { name: "Share" },
    ]);
  });

  it("leave their names to the legend where there is little room", () => {
    const names = (spec: ChartSpec) =>
      [seriesOption(ready(sales, spec).chart, new Set(), colors, 200, false, 80).yAxis]
        .flat()
        .map((axis) => axis?.name);
    expect(names(both)).toEqual([undefined, undefined]);
    expect(names({ ...both, legend: false })).toEqual(["revenue", "rate"]);
  });

  it("tell lines apart without colours", () => {
    const { series } = drawn(sales, { ...both, type: "line" });
    expect(series.map(({ lineStyle }) => lineStyle?.type)).toEqual([undefined, "dotted"]);
    expect(describeChart(ready(sales, both).chart, new Set())).toContain(
      "revenue, rate (a line on the right axis) by month",
    );
  });

  it("show only the axis that has something", () => {
    expect(drawn(sales, both, new Set(["revenue 1"])).axes.map(({ show }) => show)).toEqual([false, true]);
  });

  it("are one if nothing is on the left, or if there are groups", () => {
    expect(drawn(sales, { ...both, series: [{ column: "rate", asLine: true, rightAxis: true }] }).axes).toHaveLength(1);
    expect(
      drawn(sales, { ...both, group: "month" }).series.every(
        ({ type, yAxisIndex }) => type === "bar" && yAxisIndex === undefined,
      ),
    ).toBe(true);
  });

  it("stack what they have, and no lines", () => {
    const spec: ChartSpec = {
      type: "bar",
      x: "month",
      stacked: true,
      series: [{ column: "revenue" }, { column: "target" }, { column: "rate", asLine: true }],
    };
    expect(drawn(sales, spec).series.map(({ stack }) => stack)).toEqual(["all", "all", undefined]);
    const areas = drawn(sales, {
      type: "area",
      x: "month",
      stacked: true,
      series: [{ column: "revenue" }, { column: "target" }, { column: "rate", rightAxis: true }],
    });
    expect(areas.series.map(({ stack, yAxisIndex }) => [stack, yAxisIndex])).toEqual([
      ["all", undefined],
      ["all", undefined],
      ["right", 1],
    ]);
    expect(areas.axes[0]?.max).toBeGreaterThanOrEqual(98_000);
  });

  it("stack areas although values on the other axis are below zero", () => {
    const rows = result(
      { month: "text", a: "integer", b: "integer", growth: "numeric" },
      ["Jan", "1", "2", "-0.02"],
      ["Feb", "2", "3", "0.1"],
    );
    const spec: ChartSpec = {
      type: "area",
      x: "month",
      stacked: true,
      series: [{ column: "a" }, { column: "b" }, { column: "growth", rightAxis: true }],
    };
    expect(ready(rows, spec).chart.type).toBe("area");
    expect(ready(rows, { ...spec, series: [{ column: "a" }, { column: "growth" }] }).chart.type).toBe("line");
  });

  it("are the same for a visitor, who gets only the series that are drawn", () => {
    const names = Array.from({ length: 9 }, (_, index) => `n${String(index)}`);
    const rows = result(
      { month: "text", ...Object.fromEntries(names.map((name) => [name, "integer"])) },
      ["Jan", ...names.map(() => "1")],
      ["Feb", ...names.map(() => "2")],
    );
    const axesOf = (series: ChartSpec["series"]) => {
      const { axes, series: all } = drawn(rows, { type: "line", x: "month", series });
      return [axes.map(({ show }) => show), all.map(({ yAxisIndex }) => yAxisIndex)];
    };
    for (const left of [0, 8]) {
      const series = names.map((column, index) => ({ column, ...(index === left ? {} : { rightAxis: true }) }));
      expect(axesOf(series)).toEqual(axesOf(series.slice(0, 8)));
    }
  });

  it("keep zero and the ticks together if a person fixed the ends on the left", () => {
    for (const changes of [{ yMin: 0, yMax: 47_000 }, { yMax: 100_000 }, { yMin: -10_000 }]) {
      const {
        axes: [left, right],
      } = drawn(sales, { ...both, type: "line", ...changes });
      const [one, other] = [left, right].map(
        ({ min = NaN, max = NaN, interval = NaN } = { axisLabel: { formatter: String } }) => [
          min / interval,
          max / interval,
        ],
      );
      expect(one?.map((end) => end.toFixed(6))).toEqual(other?.map((end) => end.toFixed(6)));
      expect(left).toMatchObject({
        ...("yMin" in changes ? { min: changes.yMin } : {}),
        ...("yMax" in changes ? { max: changes.yMax } : {}),
      });
      expect(right?.max).toBeGreaterThanOrEqual(0.35);
    }
  });

  it("keep the tick at an end that is no exact number for a computer", () => {
    for (const largest of [0.3, 0.6]) {
      const [left, right] = ticksBeside({ min: undefined, max: largest }, [largest / 2], [55], 3) ?? [];
      expect(left && placesOf(left).at(-1)).toBe(largest);
      expect(right && placesOf(right).at(-1)).toBe(right?.max);
    }
  });

  it("have ticks that can be read on both sides, whatever ends a person fixed", () => {
    const read = (text: string) => Number(text.replace(/[€%,]/g, ""));
    const plain: ChartSpec = { ...both, type: "line", format: { prefix: "€", numbers: "plain" } };
    for (const [ends, labels] of [
      [
        { yMin: -10_000 },
        [
          ["€-10000", "€0", "€20000", "€40000", "€60000"],
          ["0%", "20%", "40%", "60%"],
        ],
      ],
      // There is no room for the lowest value beside zero, and there is for the highest one.
      [
        { yMin: -1_000, yMax: 50_000 },
        [
          ["€0", "€20000", "€40000", "€50000"],
          ["0%", "20%", "40%"],
        ],
      ],
      [{ yMin: -7_000, yMax: 47_000 }, undefined],
      [{ yMin: -33_333, yMax: 61_234 }, undefined],
      [{ yMax: 47_000 }, undefined],
      [{ yMin: 0, yMax: 100_000 }, undefined],
      [{ yMin: -1_000, yMax: 1_200 }, undefined],
      [{ yMin: 30_000, yMax: 60_000 }, undefined],
    ] as const) {
      const { vertical, right } = draw(sales, { ...plain, ...ends });
      const texts = [vertical, right].map((ticks) => ticks.map(({ text }) => text));
      if (labels !== undefined) {
        expect(texts.map((side) => side.map((text) => text.replace("-€", "€-").replace("−", "-")))).toEqual(labels);
      }
      expect(right.length, JSON.stringify(ends)).toBeGreaterThanOrEqual(2);
      const [zero, rightZero] = [vertical, right].map((ticks) => ticks.find(({ text }) => read(text) === 0));
      expect(rightZero).toBeDefined();
      expect(largestError(right, read)).toBeLessThan(0.5);
      if (ends.yMax !== 1_200 && !("yMin" in ends && ends.yMin > 0)) {
        expect(rightZero?.y).toBe(zero?.y);
        // Each tick of the right axis is beside one of the left, whose line it shares.
        expect(right.every(({ y }) => vertical.some((tick) => Math.abs(tick.y - y) < 0.01))).toBe(true);
      }
    }
  });

  it("have ticks at multiples of the step", () => {
    expect(placesOf({ min: -0.25, max: 0.35, interval: 0.1 })).toEqual([-0.2, -0.1, 0, 0.1, 0.2, 0.3]);
    expect(placesOf({ min: 0, max: 60, interval: 20 })).toEqual([0, 20, 40, 60]);
  });

  it("are apart only if fixed ends have no room for zero, or for one side of it", () => {
    expect(ticksBeside({ min: 10, max: 20 }, [12], [1], 5)).toBeUndefined();
    expect(ticksBeside({ min: -20, max: -10 }, [-12], [1], 5)).toBeUndefined();
    expect(ticksBeside({ min: 0, max: 20 }, [12], [-1, 1], 5)).toBeUndefined();
    expect(ticksBeside({ min: undefined, max: 20 }, [12], [-1, 1], 5)).toEqual([
      { min: -5, max: 20, interval: 5 },
      { min: -1, max: 4, interval: 1 },
    ]);
    expect(drawn(sales, { ...both, type: "line", yMin: 30_000, yMax: 60_000 }).axes).toMatchObject([
      { min: 30_000, max: 60_000 },
      { min: 0 },
    ]);
  });

  it("need different units", () => {
    expect([
      haveSameUnits(),
      haveSameUnits({ prefix: "€" }, { prefix: "€" }),
      haveSameUnits({}, { suffix: " kg" }),
      haveSameUnits({ numbers: "percent" }, {}),
    ]).toEqual([true, true, false, false]);
  });
});

describe("a goal", () => {
  const one = (goals: ChartSpec["goals"], changes: Partial<ChartSpec> = {}): ChartSpec => ({
    type: "bar",
    x: "month",
    series: [{ column: "revenue" }],
    ...(goals === undefined ? {} : { goals }),
    ...changes,
  });

  it("is a line across the chart, with its name and number, and in its range", () => {
    const { series } = drawn(sales, one([{ value: 90_000 }], { format: { prefix: "€" } }));
    const [goal, name] = series.slice(-2);
    expect(goal).toMatchObject({ data: [[0, 90_000]], markLine: { data: [{ yAxis: 90_000 }] } });
    expect(name?.label?.formatter()).toBe("Goal: €90,000");
  });

  it("moves an end that a person fixed, and nothing else", () => {
    const { chart } = ready(sales, one([{ value: 90_000 }], { yMin: 0, yMax: 50_000 }));
    expect(chart.limits).toEqual({ min: 0, max: 90_000 });
    expect(outsideNotes(chart, new Set())).toEqual([]);
  });

  it("follows a column, and is straight if that is the same everywhere", () => {
    const steps = drawn(sales, one([{ column: "target" }]));
    expect(steps.series.slice(1)).toMatchObject([
      {
        type: "line",
        step: "middle",
        data: [
          [0, 45_000],
          [1, 45_000],
          [2, 50_000],
        ],
      },
      { type: "scatter", data: [[0, 45_000]] },
    ]);
    const same = result({ month: "text", revenue: "integer", target: "integer" }, ["Jan", "1", "5"], ["Feb", "2", "5"]);
    expect(
      drawn(same, one([{ column: "target", label: "Plan" }]))
        .series.at(-1)
        ?.label?.formatter(),
    ).toBe("Plan: 5");
  });

  describe("from a column", () => {
    interface Name {
      data: [number, number][];
      label: { align: string; position: [number, number] };
      labelLayout: (params: { labelRect: { x: number; y: number; width: number; height: number } }) => { dy: number };
    }
    /** The names, on a drawing of 600 by 300 pixels with these goals from 0 to 100. */
    const namesOf = (goals: Record<string, (string | null)[]>, width = 90) => {
      const columns = Object.keys(goals);
      const rows = result(
        { month: "text", n: "integer", ...Object.fromEntries(columns.map((name) => [name, "integer"])) },
        ...["Jan", "Feb", "Mar", "Apr"].map((month, row) => [
          month,
          "1",
          ...columns.map((name) => goals[name]?.[row] ?? null),
        ]),
      );
      const names = drawn(
        rows,
        one(
          columns.map((column) => ({ column })),
          { series: [{ column: "n" }] },
        ),
      ).series.filter(({ id }) => id.endsWith(" name")) as unknown as Name[];
      return names.map(
        ({
          data: [[place, value] = [0, 0]],
          label: {
            align,
            position: [dx, dy],
          },
          labelLayout,
        }) => {
          const x = 75 + place * 150 + dx - (align === "right" ? width : 0);
          const labelRect = { x, y: 300 - value * 3 + dy, width, height: 13 };
          return { ...labelRect, y: labelRect.y + labelLayout({ labelRect }).dy };
        },
      );
    };
    const areApart = (names: ReturnType<typeof namesOf>) =>
      names.every(
        (name, index) =>
          name.y >= 0 &&
          name.y + name.height <= 300 &&
          names
            .slice(index + 1)
            .every(
              (other) =>
                name.x + name.width <= other.x ||
                other.x + other.width <= name.x ||
                name.y + name.height <= other.y ||
                other.y + other.height <= name.y,
            ),
      );

    it("has its name where no other one is, also with equal values", () => {
      const rising = ["50", "60", "70", "80"];
      expect(areApart(namesOf({ plan: rising, limit: ["50", "50", "50", "40"] }))).toBe(true);
      expect(areApart(namesOf({ a: rising, b: rising, c: rising, d: rising }))).toBe(true);
      // Names as long as they can be, at both ends of the range, and at the only place that all have.
      expect(areApart(namesOf({ a: rising, b: rising, c: rising, d: rising }, 270))).toBe(true);
      expect(areApart(namesOf({ a: ["100", "0"], b: ["100", "0"], c: ["100", "0"], d: ["100", "0"] }, 270))).toBe(true);
      expect(areApart(namesOf({ a: [null, "50"], b: [null, "50"], c: [null, "50"], d: [null, "50"] }))).toBe(true);
    });

    it("has its name where that of a fixed one is not", () => {
      const rows = result(
        { month: "text", n: "integer", plan: "integer" },
        ["Jan", "10", "50"],
        ["Feb", "20", "50"],
        ["Mar", "30", "60"],
      );
      for (const value of [50, 51, 53, 55, 58, 60, 62]) {
        for (const goals of [
          [{ value }, { column: "plan" }, { column: "plan" }],
          [{ column: "plan" }, { value }, { value }, { value }],
        ]) {
          const { labels } = draw(rows, one(goals, { series: [{ column: "n" }] }));
          const names = labels.filter(({ text }) => /^(Goal|plan)/.test(text));
          expect(names).toHaveLength(goals.length);
          for (const [index, name] of names.entries()) {
            expect(
              names.slice(index + 1).every((other) => other.anchor !== name.anchor || Math.abs(other.y - name.y) >= 12),
              `${String(value)}: ${JSON.stringify(names)}`,
            ).toBe(true);
          }
        }
      }
    });

    it("has its name at an end of its line if nothing is in the way", () => {
      expect(namesOf({ a: ["50", "60", "70", "80"], b: ["50", "60", "70", "80"] })).toMatchObject([
        { x: 77, y: 134 },
        { x: 433, y: 44 },
      ]);
    });
  });

  it("has a mark where it is for one place only", () => {
    const rows = result(
      { month: "text", n: "integer", plan: "integer" },
      ["Jan", "1", null],
      ["Feb", "2", "5"],
      ["Mar", "3", null],
    );
    expect(
      drawn(rows, { type: "bar", x: "month", series: [{ column: "n" }], goals: [{ column: "plan" }] }).series.at(-1),
    ).toMatchObject({ type: "scatter", symbol: "rect", data: [[1, 5]] });
  });

  it("is said to people who cannot see it", () => {
    expect(describeChart(ready(sales, one([{ value: 50_000 }, { column: "target" }])).chart, new Set())).toMatch(
      / Goal: 50,000\. target: from 45,000 to 50,000\.$/,
    );
    const table = withGoals(sales, one([{ value: 50_000, label: "Plan" }, { column: "target" }]));
    expect(table.columns.map(({ name }) => name)).toEqual(["month", "revenue", "rate", "target", "Plan"]);
    expect([table.value(2, 4), table.value(2, 3)]).toEqual(["50000", "50000"]);
  });

  it("can belong to the right axis, with its unit", () => {
    const { axes, series } = drawn(sales, { ...both, goals: [{ value: 0.8, rightAxis: true }] });
    expect(series.at(-1)).toMatchObject({ yAxisIndex: 1 });
    expect(series.at(-1)?.label?.formatter()).toBe("Goal: 80%");
    expect(axes[1]?.max).toBeGreaterThanOrEqual(0.8);
  });

  it("of groups is where their rows agree, and a note says where they do not", () => {
    const rows = result(
      { month: "text", channel: "text", n: "integer", target: "integer" },
      ["Jan", "a", "1", "5"],
      ["Jan", "b", "2", "5"],
      ["Feb", "a", "3", "5"],
      ["Feb", "b", "4", "6"],
      ["Mar", "a", "4", null],
    );
    const { chart, notes } = ready(rows, {
      type: "bar",
      x: "month",
      group: "channel",
      series: [{ column: "n" }],
      goals: [{ column: "target" }],
    });
    expect(chart.goals[0]?.numbers).toEqual([5, null, null]);
    expect(notes).toEqual(
      expect.arrayContaining([
        '"target" has different numbers for the same month, and is left out at 1 place.',
        '"target" has no number at 1 place.',
      ]),
    );
  });
});

it("shades cells between the least and the most, or from zero if some are below", () => {
  const shares = (...numbers: string[]) => {
    const prepared = prepareChart(
      result({ name: "text", n: "integer" }, ...numbers.map((number, index) => [String(index), number])),
      { type: "pivot", x: "name", series: [{ column: "n" }], shading: true },
    );
    const chart = prepared.state === "ready" && prepared.chart.type === "pivot" ? prepared.chart : undefined;
    const [column] = chart?.columns ?? [];
    return numbers.map((number, index) =>
      chart?.rows[index] === undefined || column === undefined
        ? undefined
        : chart.shade?.(number, 0, chart.rows[index], column),
    );
  };
  expect(shares("10", "15", "20").map((shade) => shade?.share)).toEqual([0, 0.5, 1]);
  expect(shares("-10", "5")).toEqual([
    { share: 1, isBelow: true },
    { share: 0.5, isBelow: false },
  ]);
  expect(shares("7", "7").map((shade) => shade?.share)).toEqual([0, 0]);
});
