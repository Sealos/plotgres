import { expect, it } from "vitest";

import { changeType } from "../questions/changeType";
import { tableVisualization, toChartSpec, toVisualization } from "../questions/visualization";
import { resultFromColumns, type ResultSet, type Value } from "../results/resultSet";
import { areLying } from "./Bars";
import { alike, type ColorSlot } from "./colors";
import { type ChartSpec, describeChart, endsOf, isDrawing, prepareChart, type SeriesChart } from "./model";
import { type ChartColors, layoutOf, seriesOption } from "./options";
import { describePlace, nextPlace, partOfPlace } from "./pressed";
import { waterfallColors, waterfallLegend } from "./waterfallModel";

const none = new Set<string>();
const spec: ChartSpec & { x: string } = { type: "waterfall", x: "step", series: [{ column: "amount" }] };
const resultOf = (rows: readonly (readonly [Value, Value])[], truncated = false, type = "text"): ResultSet =>
  resultFromColumns(
    [
      { name: "step", type },
      { name: "amount", type: "numeric" },
    ],
    [rows.map(([step]) => step), rows.map(([, amount]) => amount)],
    truncated,
  );

function drawn(
  result: ResultSet,
  changes: Partial<ChartSpec> = {},
): SeriesChart & { waterfall: NonNullable<SeriesChart["waterfall"]>; notes: readonly string[] } {
  const prepared = prepareChart(result, { ...spec, ...changes });
  if (
    prepared.state !== "ready" ||
    !isDrawing(prepared.chart) ||
    prepared.chart.type === "pie" ||
    prepared.chart.waterfall === undefined
  ) {
    throw new Error(prepared.state === "incompatible" ? prepared.reason : prepared.state);
  }
  return { ...prepared.chart, waterfall: prepared.chart.waterfall, notes: prepared.notes };
}
const profit = resultOf([
  ["Sales", "100"],
  ["Refunds", "-150"],
  ["Unknown", null],
  ["Grant", "70"],
]);

const colors: ChartColors = {
  series: Object.fromEntries([1, 2, 3, 4, 5, 6, 7, 8, "other"].map((slot) => [slot, `slot ${String(slot)}`])) as Record<
    ColorSlot | "other",
    string
  >,
  surface: "surface",
  text: "text",
  muted: "muted",
  line: "line",
  axis: "axis",
  font: "font",
};
interface Drawn {
  id: string;
  data: unknown[];
}
const optionOf = (chart: SeriesChart, width = 800) => seriesOption(chart, none, colors, width, false);
const piecesOf = (chart: SeriesChart, width?: number) =>
  new Map(
    (optionOf(chart, width).series as unknown as Drawn[]).map(({ id, data }) => [
      id,
      data.map((item) => (typeof item === "object" && item !== null && "value" in item ? item.value : item)),
    ]),
  );

it("stacks each bar on a transparent one, in two parts if it crosses zero", () => {
  const pieces = piecesOf(drawn(profit));
  expect(pieces.get("series steps")).toEqual([100, -50, -50, 20, 20]);
  expect(pieces.get("base")).toEqual([null, null, null, null, null]);
  expect(pieces.get("above")).toEqual([100, 100, null, 20, 20]);
  expect(pieces.get("below")).toEqual([null, -50, null, -50, null]);
  const high = piecesOf(
    drawn(
      resultOf([
        ["a", "10"],
        ["b", "-4"],
        ["c", "-20"],
        ["d", "-1"],
      ]),
    ),
  );
  expect(high.get("base")).toEqual([null, 6, null, -14, null]);
  expect(high.get("above")).toEqual([10, 4, 6, null, null]);
  expect(high.get("below")).toEqual([null, null, -14, -1, -15]);
});

it("has an axis that reaches every running total", () => {
  expect(endsOf(drawn(profit).series)).toEqual([100, -50, -50, 20, 20]);
});

it("says the change and the running total, and nothing of how it is stacked", () => {
  const chart = drawn(profit);
  const { tooltip } = optionOf(chart);
  const { formatter } = tooltip as { formatter: (params: unknown) => HTMLElement };
  const said = (dataIndex: number) => formatter([{ dataIndex }]).textContent;
  expect(said(1)).toBe("step: RefundsChange-150Running total-50");
  expect(said(2)).toBe("step: UnknownChangeNo valueRunning total-50");
  expect(said(4)).toBe("stepTotal20");
  expect(describePlace(chart, { index: 1, series: 0 })).toBe("Refunds: -150, running total -50");
  expect(describePlace(chart, { index: 4, series: 0 })).toBe("Total: 20");
  expect(describeChart(chart, none)).toBe(
    "Waterfall chart of amount by step, with 4 steps. Sales: +100, running total 100. Refunds: -150, running total -50. Unknown: no value, running total -50. Grant: +70, running total 20. Total: 20.",
  );
});

it("lets the keyboard reach the total, which has no rows", () => {
  const chart = drawn(profit);
  const last = nextPlace(chart, none, undefined, "End");
  expect(last).toEqual({ index: 4, series: 0 });
  expect(partOfPlace(chart, { index: 4, series: 0 })).toBeUndefined();
  expect(partOfPlace(chart, { index: 1, series: 0 })).toMatchObject({
    rows: [1],
    places: [0],
    column: 1,
    label: "Refunds",
  });
});

it("leaves out the total if rows can be missing", () => {
  const note = "The total is left out because some rows may be missing.";
  const cut = drawn(
    resultOf(
      [
        ["a", "1"],
        ["b", "2"],
      ],
      true,
    ),
  );
  expect(cut.x).toEqual(["a", "b"]);
  expect(cut.notes).toEqual([note]);
  expect(drawn({ ...profit, value: (row, column) => profit.value(row, column), limited: true }).notes).toContain(note);
  const without = drawn(resultOf([["a", "1"]], true), { totals: false });
  expect(without.notes).toEqual([]);
  expect(
    prepareChart({ ...profit, value: (row, column) => profit.value(row, column), partial: true }, spec).state,
  ).toBe("waiting");
});

it("stops at a value or a running total that is too large, before many of them fill the memory", () => {
  const tooLarge = { state: "incompatible", reason: "The values are too large to draw." };
  const huge = `1${"0".repeat(305)}`;
  expect(
    prepareChart(
      resultOf([
        ["a", "5"],
        ["b", huge],
        ["c", `-${huge}`],
      ]),
      spec,
    ),
  ).toMatchObject(tooLarge);
  expect(
    prepareChart(
      resultOf([
        ["a", "9e299"],
        ["b", "9e299"],
      ]),
      spec,
    ),
  ).toMatchObject(tooLarge);
  expect(prepareChart(resultOf([["a", `1.${"1".repeat(1000)}`]]), spec)).toMatchObject(tooLarge);
  const rows = Array.from({ length: 50_000 }, (_, row): [string, string] => [
    String(row),
    row === 0 ? `1${"0".repeat(100_000)}` : "1",
  ]);
  expect(prepareChart(resultOf(rows), spec)).toMatchObject(tooLarge);
});

it("explains its colours only if steps go both ways", () => {
  expect(waterfallLegend(drawn(profit).waterfall).map(({ name }) => name)).toEqual(["Up", "Down", "Total"]);
  expect(waterfallLegend(drawn(profit, { totals: false }).waterfall).map(({ name }) => name)).toEqual(["Up", "Down"]);
  expect(
    waterfallLegend(
      drawn(
        resultOf([
          ["a", "1"],
          ["b", "2"],
        ]),
      ).waterfall,
    ),
  ).toEqual([]);
  const used = Object.values(waterfallColors);
  expect(alike.some((pair) => pair.every((slot) => used.includes(slot)))).toBe(false);
});

it("writes numbers where they fit, and is made again when others do", () => {
  const chart = drawn(
    resultOf(Array.from({ length: 12 }, (_, step) => [`step ${String(step)}`, step === 0 ? "1000000" : "5"])),
  );
  const count = (width: number) =>
    piecesOf(chart, width)
      .get("numbers")
      ?.filter((value) => value !== null).length;
  expect([count(1200), count(600), count(150)]).toEqual([13, 11, 0]);
  expect(layoutOf(chart, 1200, 300, none)).not.toBe(layoutOf(chart, 600, 300, none));
});

it("never lies on its side, and draws thousands of steps quickly", () => {
  expect(
    areLying(
      drawn(
        resultOf([
          ["a", "1"],
          ["b", "2"],
        ]),
      ),
      600,
      300,
    ),
  ).toBe(false);
  const many = resultOf(
    Array.from({ length: 10_000 }, (_, step) => [
      `step ${String(step)}`,
      `${step % 3 === 0 ? "-" : ""}${String(step)}.25`,
    ]),
  );
  const start = performance.now();
  const chart = drawn(many);
  optionOf(chart);
  expect(performance.now() - start).toBeLessThan(5000);
  expect(chart.notes[0]).toBe("10,000 steps are too many to tell apart. Try summarizing them in the question.");
  expect(describeChart(chart, none)).toMatch(
    /^Waterfall chart of amount by step, with 10,000 steps: 6,666 up and 3,334 down, ending at /,
  );
});

it("says that a month is not over yet", () => {
  const months = resultOf(
    [
      ["2026-01-01", "1"],
      ["2026-02-01", "2"],
      ["2026-03-01", "3"],
    ],
    false,
    "date",
  );
  const chart = drawn({
    ...months,
    value: (row, column) => months.value(row, column),
    timeZone: "UTC",
    askedAt: Date.UTC(2026, 2, 10),
  });
  expect(chart.goingOn).toBe(2);
  expect(chart.x.at(-1)).toBe("Total");
});

it("is saved with its total unless somebody turns it off", () => {
  const bar = { type: "bar", x: "step", series: [{ column: "amount" }] } as const;
  const changed = changeType(profit, bar, "waterfall");
  expect(changed).toMatchObject({ type: "waterfall", x: "step", series: [{ column: "amount" }] });
  const saved = toVisualization(changed, tableVisualization);
  expect(saved).toMatchObject({
    type: "waterfall",
    x_column: "step",
    group_column: null,
    combine: "none",
    show_totals: true,
  });
  expect(toChartSpec({ ...saved, show_totals: false })).toMatchObject({ totals: false });
});

it("draws the bar of a period that is not over yet pale and dashed", () => {
  const result = {
    ...resultFromColumns(
      [
        { name: "month", type: "date", period: "month" },
        { name: "amount", type: "numeric" },
      ],
      [
        ["2026-01-01", "2026-02-01", "2026-03-01"],
        ["5", "-2", "4"],
      ],
    ),
    timeZone: "UTC",
    askedAt: Date.UTC(2026, 2, 14),
  };
  const prepared = prepareChart(result, { ...spec, x: "month" });
  if (prepared.state !== "ready" || !isDrawing(prepared.chart) || prepared.chart.type === "pie") {
    throw new Error(prepared.state);
  }
  const parts = optionOf(prepared.chart).series as {
    id: string;
    data: readonly { itemStyle?: { opacity?: number; borderType?: string } }[];
  }[];
  const styles = parts.find(({ id }) => id === "above")?.data.map(({ itemStyle }) => itemStyle?.borderType);
  expect(styles).toEqual([undefined, undefined, "dashed", undefined]);
});
