import { expect, it, vi } from "vitest";

import { daily } from "../gallery/data";
import { resultFromColumns } from "../results/resultSet";
import { type ChartSpec, type Drawing, prepareChart } from "./model";
import { type ChartColors, layoutOf, pieOption, seriesOption } from "./options";
import { sizeOf, watchSize } from "./watchSize";

const none = new Set<string>();
const colors: ChartColors = {
  series: { 1: "a", 2: "b", 3: "c", 4: "d", 5: "e", 6: "f", 7: "g", 8: "h", other: "o" },
  surface: "",
  text: "",
  muted: "",
  line: "",
  axis: "",
  font: "",
};
const chartOf = (spec: ChartSpec, result = daily(60)) => {
  const prepared = prepareChart(result, spec);
  if (prepared.state !== "ready") {
    throw new Error(prepared.state);
  }
  return prepared.chart as Drawing;
};
const online = [{ column: "Online" }];
const names = resultFromColumns(
  [
    { name: "name", type: "text" },
    { name: "n", type: "integer" },
  ],
  [
    ["A shop with a long name", "A shop with another long name", "Third"],
    ["1", "2", "3"],
  ],
);

/** All that is in an option, with what its functions write for some values. */
const written = (option: unknown) =>
  JSON.stringify(option, (key, value: unknown) =>
    typeof value !== "function"
      ? value
      : key === "formatter"
        ? [0, 1, 2].map((index) => {
            try {
              return String((value as (...given: unknown[]) => unknown)("name", index));
            } catch {
              return "";
            }
          })
        : "function",
  );

it.each<[string, Drawing]>([
  ["dates", chartOf({ type: "line", x: "day", series: online })],
  ["days of bars", chartOf({ type: "bar", x: "day", series: online })],
  ["names that are cut", chartOf({ type: "bar", x: "name", series: [{ column: "n" }] }, names)],
  ["titles", chartOf({ type: "line", x: "day", series: online, yTitle: "Orders of the shop" })],
  ["a goal", chartOf({ type: "line", x: "day", series: online, goals: [{ value: 5, label: "Goal" }] })],
  [
    "two axes",
    chartOf({ type: "bar", x: "day", series: [...online, { column: "Partners", asLine: true, rightAxis: true }] }),
  ],
  ["a pie", chartOf({ type: "pie", x: "name", series: [{ column: "n" }] }, names)],
])("makes the options of %s again if the size changes them, and not otherwise", (_, chart) => {
  const optionAt = (width: number, height: number) =>
    written(
      chart.type === "pie"
        ? pieOption(chart, none, colors, false)
        : seriesOption(chart, none, colors, width, false, height),
    );
  const byLayout = new Map<string, string>();
  const sizes = [120, 200, 279, 280, 281, 340, 400, 403, 640, 900, 1200].flatMap((width) =>
    [90, 150, 200, 300, 301].map((height) => [width, height] as const),
  );
  for (const [width, height] of sizes) {
    const layout = layoutOf(chart, width, height, none);
    const option = optionAt(width, height);
    expect((byLayout.get(layout) ?? option) === option, `at ${String(width)} by ${String(height)}`).toBe(true);
    byLayout.set(layout, option);
  }
});

it("has the same options while a usual chart gets a little wider", () => {
  const chart = chartOf({ type: "line", x: "day", series: online });
  expect(layoutOf(chart, 405, 300, none)).toBe(layoutOf(chart, 445, 310, none));
  expect(layoutOf(chart, 405, 300, none)).not.toBe(layoutOf(chart, 460, 300, none));
});

it("tells of a size at once, and then at most once for each picture of the screen", () => {
  let changed: () => void = () => undefined;
  const frames: (() => void)[] = [];
  vi.stubGlobal(
    "ResizeObserver",
    class {
      constructor(callback: () => void) {
        changed = callback;
      }
      observe() {
        changed();
      }
      disconnect() {
        changed = () => undefined;
      }
    },
  );
  vi.stubGlobal("requestAnimationFrame", (draw: () => void) => frames.push(draw));
  const cancel = vi.fn();
  vi.stubGlobal("cancelAnimationFrame", cancel);
  const onSize = vi.fn();
  const stop = watchSize(document.body, onSize);
  expect(onSize).toHaveBeenCalledTimes(1);
  changed();
  changed();
  expect([onSize.mock.calls.length, frames.length]).toEqual([1, 1]);
  frames[0]?.();
  expect(onSize).toHaveBeenCalledTimes(2);
  changed();
  stop();
  expect(cancel).toHaveBeenCalledOnce();
  vi.unstubAllGlobals();
});

it("keeps the object of a size that did not change", () => {
  const size = sizeOf(document.body, undefined);
  expect(sizeOf(document.body, size)).toBe(size);
});
