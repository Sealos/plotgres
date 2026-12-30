import { describe, expect, it } from "vitest";

import { resultFromColumns } from "../results/resultSet";
import { type ChartSpec, type Drawing, isDrawing, prepareChart, type SeriesChart } from "./model";
import { describePlace, nearestIndex, nearestSeries, nextPlace, type PartPlace, seriesOfId } from "./pressed";

const result = resultFromColumns(
  [
    { name: "day", type: "date" },
    { name: "land", type: "text" },
    { name: "n", type: "integer" },
  ],
  [
    ["2026-01-01", "2026-01-01", "2026-01-02", "2026-01-04"],
    ["DE", "IT", "IT", "DE"],
    ["10", "20", "30", "-5"],
  ],
);
function drawn(spec: Partial<ChartSpec>): Drawing {
  const prepared = prepareChart(result, { type: "line", x: "day", group: "land", series: [{ column: "n" }], ...spec });
  if (prepared.state !== "ready" || !isDrawing(prepared.chart)) {
    throw new Error(prepared.state);
  }
  return prepared.chart;
}
const nothing = new Set<string>();
// A number is as far from the top as it is below 100.
const heightOf = (value: number) => 100 - value;

describe("a press beside the marks", () => {
  it("means the line that is nearest", () => {
    const chart = drawn({}) as SeriesChart;
    const [de, it_] = [
      chart.series.findIndex(({ label }) => label === "DE"),
      chart.series.findIndex(({ label }) => label === "IT"),
    ];
    expect(nearestSeries(chart, nothing, 0, 88, heightOf)).toBe(de);
    expect(nearestSeries(chart, nothing, 0, 10, heightOf)).toBe(it_);
    expect(nearestSeries(chart, new Set([chart.series[it_]?.key ?? ""]), 0, 10, heightOf)).toBe(de);
    // Germany has nothing on the second day.
    expect(nearestSeries(chart, nothing, 1, 100, heightOf)).toBe(it_);
  });

  it("means the part of a stack that is there", () => {
    const chart = drawn({ type: "bar", stacked: true }) as SeriesChart;
    const [first, second] = chart.series.map(({ label }) => label);
    const pressed = [95, 85, 20].map(
      (height) => chart.series[nearestSeries(chart, nothing, 0, height, heightOf)]?.label,
    );
    // The first has 10 or 20, and both together 30. Above the stack, it is the upper one.
    expect(pressed).toEqual([first, first === "DE" ? second : first, second]);
  });

  it("means the nearest day", () => {
    const day = 86_400_000;
    expect([0, 0.4, 0.6, 2.9, 9].map((place) => nearestIndex([0, day, 3 * day], place * day))).toEqual([0, 0, 1, 2, 2]);
  });
});

it("knows a series by each of the pieces in which it is drawn", () => {
  const chart = drawn({}) as SeriesChart;
  const key = chart.series[1]?.key ?? "";
  expect(
    [`series ${key}`, `series ${key}-going-on`, `series ${key}-alone`, "goal 0", undefined].map((id) =>
      seriesOfId(chart, id),
    ),
  ).toEqual([1, 1, 1, -1, -1]);
});

describe("the keys", () => {
  const walk = (chart: Drawing, keys: readonly string[], hidden = nothing) => {
    let place: PartPlace | undefined;
    return keys.map((key) => {
      place = nextPlace(chart, hidden, place, key);
      return place === undefined ? "" : describePlace(chart, place);
    });
  };

  it("go through the positions and the series, and stop at the ends", () => {
    const chart = drawn({ format: { dates: "iso" } });
    const texts = walk(chart, [
      "ArrowRight",
      "ArrowDown",
      "ArrowDown",
      "ArrowRight",
      "ArrowRight",
      "ArrowRight",
      "Home",
      "End",
    ]);
    expect(texts.map((text) => text.replace(/^2026-01-/, ""))).toEqual([
      "01, DE: 10",
      "01, IT: 20",
      "01, IT: 20",
      "02, IT: 30",
      "04, DE: -5",
      "04, DE: -5",
      "01, DE: 10",
      "04, DE: -5",
    ]);
  });

  it("leave out what is switched off", () => {
    const pie = prepareChart(
      resultFromColumns(
        [
          { name: "land", type: "text" },
          { name: "n", type: "integer" },
        ],
        [
          ["DE", "IT", "FR"],
          ["3", "2", "1"],
        ],
      ),
      { type: "pie", x: "land", series: [{ column: "n" }] },
    );
    if (pie.state !== "ready" || pie.chart.type !== "pie") {
      throw new Error(pie.state);
    }
    expect(walk(pie.chart, ["End", "ArrowLeft", "Home"], new Set([pie.chart.slices[1]?.key ?? ""]))).toEqual([
      "FR: 1",
      "DE: 3",
      "DE: 3",
    ]);
    const lines = drawn({ format: { dates: "iso" } }) as SeriesChart;
    expect(
      walk(
        lines,
        ["ArrowRight", "ArrowDown"],
        new Set([lines.series.find(({ label }) => label === "DE")?.key ?? ""]),
      ).map((text) => text.slice(12)),
    ).toEqual(["IT: 20", "IT: 20"]);
  });
});
