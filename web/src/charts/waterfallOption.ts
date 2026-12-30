import type { BarSeriesOption, LineSeriesOption, ScatterSeriesOption } from "echarts/charts";

import type { SeriesChart } from "./model";
import { textWidth } from "./names";
import type { ChartColors } from "./options";
import type { TooltipRow } from "./tooltip";
import { areStriped, bandOf, waterfallColors, type WaterfallStep } from "./waterfallModel";

/** Nothing is written for a step without a value. */
const labelOf = ({ change = "", after, isTotal }: WaterfallStep) => (isTotal ? after : change);

/** The numbers above the bars, or an empty text where one is wider than its step. */
const labelsFor = (steps: readonly WaterfallStep[], width: number) => {
  const band = bandOf(steps, width);
  return steps.map((step) => (band > 14 && textWidth(labelOf(step)) * 0.9 <= band ? labelOf(step) : ""));
};

/** What of the drawing depends on its width, see layoutOf. */
export const waterfallLayout = (steps: readonly WaterfallStep[], width: number) => [
  labelsFor(steps, width).map((label) => label !== ""),
  areStriped(steps, width),
];

/**
 * ECharts has no waterfall, but it can stack bars on a transparent one. It stacks numbers above zero and numbers below it
 * separately, so a bar that crosses zero comes in two parts. None of these pieces takes part in the tooltip or a click:
 * the chart has a single series, and the place on the axis below says which step is meant.
 */
export function drawWaterfall(
  { series: [series], goingOn }: SeriesChart,
  steps: readonly WaterfallStep[],
  colors: ChartColors,
  width: number,
): (BarSeriesOption | LineSeriesOption | ScatterSeriesOption)[] {
  const isStriped = areStriped(steps, width);
  const stripes = {
    symbol: "rect",
    dashArrayX: [1, 0],
    dashArrayY: [2, 4],
    rotation: -Math.PI / 4,
    color: colors.surface,
  };
  const styles = {
    up: { color: colors.series[waterfallColors.up] },
    down: { color: colors.series[waterfallColors.down], ...(isStriped ? { decal: stripes } : {}) },
    total: { color: colors.series[waterfallColors.total] },
  };
  const quiet = { silent: true, animation: false };
  const bars = { ...quiet, type: "bar" as const, stack: "steps", barMaxWidth: 48, barCategoryGap: "28%" };
  const partOf = (use: (low: number, high: number) => number) =>
    steps.map(({ way, from, to }, index) => {
      const size = way === undefined ? 0 : use(Math.min(from, to), Math.max(from, to));
      return size === 0 || way === undefined
        ? { value: null }
        : {
            value: size,
            // Not a whole one yet, as in a bar chart.
            itemStyle:
              index === goingOn
                ? {
                    ...styles[way],
                    opacity: 0.45,
                    borderColor: styles[way].color,
                    borderWidth: 1,
                    borderType: "dashed" as const,
                  }
                : styles[way],
          };
    });
  const labels = labelsFor(steps, width);
  return [
    {
      ...quiet,
      // The tooltip finds its place by the first series. This one has a point for each step, also for one without a bar.
      id: `series ${series?.key ?? ""}`,
      type: "line",
      // Goes on to the next bar and turns there, behind it.
      step: "end",
      z: 1,
      showSymbol: false,
      lineStyle: { color: colors.muted, width: 1 },
      data: steps.map(({ to }) => to),
    },
    {
      ...bars,
      id: "base",
      itemStyle: { color: "transparent" },
      data: partOf((low, high) => (low > 0 ? low : Math.min(high, 0))).map(({ value }) => value),
    },
    { ...bars, id: "above", data: partOf((low, high) => Math.max(high, 0) - Math.max(low, 0)) },
    { ...bars, id: "below", data: partOf((low, high) => Math.min(low, 0) - Math.min(high, 0)) },
    {
      ...quiet,
      id: "numbers",
      type: "scatter",
      symbolSize: 1,
      itemStyle: { opacity: 0 },
      label: {
        show: true,
        position: "top",
        distance: 3,
        fontSize: 11,
        color: colors.text,
        opacity: 1,
        formatter: ({ dataIndex }: { dataIndex: number }) => labels[dataIndex] ?? "",
      },
      labelLayout: { hideOverlap: true },
      data: steps.map(({ from, to }, index) => (labels[index] === "" ? null : Math.max(from, to))),
    },
  ];
}

export function waterfallTooltip({ way, change, after, isTotal }: WaterfallStep, colors: ChartColors): TooltipRow[] {
  const color = way === undefined ? "transparent" : colors.series[waterfallColors[way]];
  return isTotal
    ? [{ color, label: "Total", value: after }]
    : [
        { color, label: "Change", value: change ?? "No value" },
        { color: "transparent", label: "Running total", value: after },
      ];
}
