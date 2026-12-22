import type { BarSeriesOption, LineSeriesOption, PieSeriesOption, ScatterSeriesOption } from "echarts/charts";
import type { GridComponentOption, TooltipComponentOption } from "echarts/components";
import type { ComposeOption } from "echarts/core";

import { groupDigits, type ResultSet } from "../results/resultSet";
import { type ColorSlot, isBlank, percentage, type PieChart, type Series, type SeriesChart } from "./model";
import { edgeDistance, labelFont, line, pieShare } from "./pieLabels";
import { buildTooltip } from "./tooltip";

type AnySeries = LineSeriesOption | BarSeriesOption | ScatterSeriesOption | PieSeriesOption;
export type ChartOption = ComposeOption<AnySeries | GridComponentOption | TooltipComponentOption>;

/** Resolved values, because a canvas cannot use CSS variables. */
export interface ChartColors {
  series: Record<ColorSlot | "other", string>;
  surface: string;
  text: string;
  muted: string;
  line: string;
  axis: string;
  font: string;
}

/** Above this many points, drawing is simplified and not animated. */
const manyPoints = 2000;

/** Shapes tell scatter series apart where colours alone may not. */
const symbols = ["circle", "rect", "triangle", "diamond", "pin", "arrow", "roundRect", "emptyCircle"];

/**
 * Labels for an axis over these numbers, short but never the same for two ticks:
 * "50K" is fine from 0 to 100,000, but not from 50,010 to 50,020.
 */
export function numberAxis(numbers: readonly number[], fromZero: boolean) {
  const startAtZero = fromZero || numbers.length === 0;
  let min = startAtZero ? 0 : Infinity;
  let max = startAtZero ? 0 : -Infinity;
  for (const number of numbers) {
    min = Math.min(min, number);
    max = Math.max(max, number);
  }
  const largest = Math.max(Math.abs(min), Math.abs(max));
  // ECharts aims for five ticks at round numbers. A tenth is a safe lower bound.
  const step = (max - min || largest || 1) / 10;
  const decimals = (unit: number) => Math.min(Math.max(Math.ceil(-Math.log10(step / unit)), 0), 20);
  const unit = 1000 ** Math.floor(Math.log10(Math.max(largest, 1)) / 3);
  const short = largest >= 10_000 && decimals(unit) <= 2;
  const format = new Intl.NumberFormat("en", {
    notation: short ? "compact" : "standard",
    maximumFractionDigits: short ? 2 : decimals(1),
    // Four digits are often years.
    useGrouping: largest >= 10_000,
  });
  return {
    // Half an order, or half a year, does not exist.
    ...(numbers.every(Number.isInteger) ? { minInterval: 1 } : {}),
    label: (value: number) => format.format(value),
  };
}

/**
 * Stands for the points that share a pixel. It ignores gaps, which "lttb" keeps:
 * with a gap in every pixel, the whole line would disappear.
 */
export function furthestFromMean(values: ArrayLike<number>): number {
  const present = Array.from(values).filter((value) => !Number.isNaN(value));
  const mean = present.reduce((sum, value) => sum + value, 0) / present.length;
  return present.reduce(
    (furthest, value) => (Math.abs(value - mean) > Math.abs(furthest - mean) ? value : furthest),
    present[0] ?? Number.NaN,
  );
}

/** ECharts reports one item, or all items at a position; either has the index. */
function indexOf(params: unknown): number | undefined {
  const first: unknown = Array.isArray(params) ? params[0] : params;
  if (typeof first === "object" && first !== null && "dataIndex" in first && typeof first.dataIndex === "number") {
    return first.dataIndex;
  }
  return undefined;
}

function seriesIdOf(params: unknown): unknown {
  return typeof params === "object" && params !== null && "seriesId" in params ? params.seriesId : undefined;
}

function baseOption(colors: ChartColors, animate: boolean) {
  return {
    animation: animate,
    animationDuration: 200,
    textStyle: { fontFamily: colors.font, color: colors.text },
  };
}

const tooltipBox = {
  // The style of the box comes from the class of the element inside.
  padding: 0,
  borderWidth: 0,
  backgroundColor: "transparent",
  extraCssText: "box-shadow: none",
  confine: true,
  transitionDuration: 0,
};

const axisText = (colors: ChartColors) => ({ color: colors.muted, fontSize: 11, hideOverlap: true });

/** What the crosshair says at the edge of the chart, in ink on the axis. */
const pointerLabel = (colors: ChartColors) => ({
  show: true,
  backgroundColor: colors.text,
  color: colors.surface,
  fontSize: 11,
  padding: [3, 5],
  borderRadius: 2,
  shadowBlur: 0,
  margin: 4,
});

/** Dates that need no neighbour to be understood. */
const timeLabels = {
  year: "{yyyy}",
  month: "{MMM}",
  day: "{d} {MMM}",
  hour: "{HH}:{mm}",
  minute: "{HH}:{mm}",
  second: "{HH}:{mm}:{ss}",
  millisecond: "{HH}:{mm}:{ss}.{SSS}",
};

/** Room for every name, if that leaves enough to read. Otherwise some are left out. */
function categoryLabelSize(labels: SeriesChart["x"], width: number) {
  // The labels of the vertical axis and the margins take the rest.
  const band = (width - 70) / labels.length;
  // The start of a name says something, but dates often differ only at their end.
  const dates = labels.every((label) => /^\d{4}-\d\d-\d\d/.test(String(label)));
  if (dates || band < 18) {
    return band >= (dates ? 76 : 44) ? { interval: 0, width: band - 6 } : { width: 110 };
  }
  // Turned, a name keeps its end, which cutting would take.
  const longest = labels.reduce<number>((most, label) => Math.max(most, String(label).length), 0) * 6;
  return longest <= band - 4 ? { interval: 0, width: band - 4 } : { interval: 0, rotate: 35, width: 96 };
}

function horizontalAxis(
  { type, xAxis, x }: SeriesChart,
  colors: ChartColors,
  width: number,
): NonNullable<ChartOption["xAxis"]> {
  const common = {
    axisLine: { show: true, onZero: false, lineStyle: { color: colors.axis } },
    axisTick: { show: type !== "bar", length: 4, lineStyle: { color: colors.axis } },
    splitLine: { show: false },
    axisPointer: {
      ...(type === "bar" ? { type: "shadow" as const, shadowStyle: { color: colors.axis, opacity: 0.12 } } : {}),
      // The box says it in full.
      label: { show: false },
    },
  };
  const axisLabel = axisText(colors);
  switch (xAxis) {
    case "category":
      return {
        ...common,
        type: "category",
        data: [...x],
        boundaryGap: type === "bar",
        axisLabel: { ...axisLabel, ...categoryLabelSize(x, width), overflow: "truncate" },
      };
    case "number": {
      const { label, ...interval } = numberAxis(x.map(Number), false);
      return { ...common, ...interval, type: "value", scale: true, axisLabel: { ...axisLabel, formatter: label } };
    }
    case "time":
      return { ...common, type: "time", splitNumber: Math.max(Math.floor(width / 90), 2), axisLabel: { ...axisLabel, formatter: timeLabels } };
  }
}

export function seriesOption(
  chart: SeriesChart,
  result: ResultSet,
  hidden: ReadonlySet<string>,
  colors: ChartColors,
  width: number,
  animate: boolean,
): ChartOption {
  const { type, x, rows } = chart;
  const series = chart.series.filter((item) => !hidden.has(item.key));
  const many = x.length > manyPoints;
  // Lengths and areas must start at zero to be compared. Positions need not.
  const fromZero = type === "bar" || type === "area";
  // One line says where it ends. More would write over each other.
  const last = !many && series.length === 1 && (type === "line" || type === "area") && series[0]?.numbers.at(-1) != null;
  const { label, ...interval } = numberAxis(
    series.flatMap(({ numbers }) => numbers.filter((number) => number !== null)),
    fromZero,
  );

  return {
    ...baseOption(colors, animate && !many),
    // Positions are clock times, see parseTime.
    useUTC: true,
    grid: { top: 12, right: last ? 52 : 12, bottom: 4, left: 4, outerBoundsMode: "same", outerBoundsContain: "axisLabel" },
    xAxis: horizontalAxis(chart, colors, width),
    yAxis: {
      type: "value",
      ...interval,
      scale: !fromZero,
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { lineStyle: { color: colors.line } },
      axisLabel: { ...axisText(colors), formatter: label },
      axisPointer: { label: { ...pointerLabel(colors), formatter: ({ value }: { value: unknown }) => label(Number(value)) } },
    },
    tooltip: {
      ...tooltipBox,
      trigger: type === "scatter" ? "item" : "axis",
      axisPointer:
        {
          type: "cross",
          animation: false,
          lineStyle: { color: colors.muted, type: "solid", width: 1 },
          crossStyle: { color: colors.muted, type: [3, 3], width: 1 },
        },
      formatter: (params: unknown) => {
        const index = indexOf(params);
        const row = index === undefined ? undefined : rows[index];
        if (row === undefined) {
          return "";
        }
        // A point of a scatter chart stands for one series, a position on an axis for all.
        const id = type === "scatter" ? seriesIdOf(params) : undefined;
        return buildTooltip(
          `${chart.xLabel}: ${result.value(row, chart.xColumn) ?? "NULL"}`,
          series
            .filter((item) => id === undefined || id === seriesId(item))
            .map((item) => ({
              color: colors.series[item.color],
              label: item.label,
              value: groupDigits(result.value(row, item.column) ?? "NULL"),
            })),
        );
      },
    },
    series: series.flatMap((item) => drawSeries(chart, item, colors, many, last ? label : undefined)),
  };
}

const seriesId = (item: Series) => `series ${item.key}`;

function drawSeries(chart: SeriesChart, item: Series, colors: ChartColors, many: boolean, sayLast?: (value: number) => string): AnySeries[] {
  const { type, x, xAxis, stacked } = chart;
  const color = colors.series[item.color];
  // Text on the canvas is not HTML, so labels are safe here.
  const base = { id: seriesId(item), name: item.label, itemStyle: { color } };
  const points: (number | null)[] | (number | string | null)[][] =
    xAxis === "category" ? [...item.numbers] : item.numbers.map((number, index) => [x[index] ?? 0, number]);

  switch (type) {
    case "scatter":
      return [
        {
          ...base,
          type: "scatter",
          symbol: symbols[chart.series.indexOf(item)] ?? "circle",
          symbolSize: many ? 4 : 9,
          itemStyle: { color, opacity: many ? 0.55 : 0.85, borderColor: colors.surface, borderWidth: many ? 0 : 1 },
          large: many,
          largeThreshold: manyPoints,
          // Smaller steps show seams where their transparent dots overlap.
          progressive: 100_000,
          data: points,
        },
      ];
    case "bar":
      return [
        {
          ...base,
          type: "bar",
          barMaxWidth: 56,
          barCategoryGap: "28%",
          barGap: "6%",
          ...(stacked ? { stack: "all" } : {}),
          large: many,
          largeThreshold: manyPoints,
          itemStyle: { color, ...(stacked && !many ? { borderColor: colors.surface, borderWidth: 1 } : {}) },
          data: many
            ? points
            : [...item.numbers],
        },
      ];
    case "line":
    case "area": {
      const line: LineSeriesOption = {
        ...base,
        type: "line",
        showSymbol: false,
        symbol: "circle",
        symbolSize: 8,
        lineStyle: { color, width: 1.75 },
        emphasis: { disabled: false, lineStyle: { width: 1.75 }, itemStyle: { color, borderColor: colors.surface, borderWidth: 2 } },
        ...(sayLast === undefined
          ? {}
          : {
              endLabel: {
                show: true,
                distance: 6,
                color: colors.text,
                fontSize: 12,
                fontWeight: 650,
                formatter: () => sayLast(item.numbers.at(-1) ?? 0),
              },
            }),
        ...(type === "area" ? { areaStyle: { color, opacity: stacked ? 0.45 : 0.14 } } : {}),
        ...(stacked ? { stack: "all" } : {}),
        // Keeps the peaks when there are more points than pixels. Series of a
        // stack must keep the same points, and "lttb" breaks lines with NULLs.
        ...(stacked ? {} : { sampling: item.numbers.includes(null) ? furthestFromMean : "lttb" }),
        data: points,
      };
      // No line reaches a point without neighbours, so it needs a mark to be seen.
      // This includes the only point of a single row.
      const alone = item.numbers.flatMap((number, index) =>
        number !== null && (item.numbers[index - 1] ?? null) === null && (item.numbers[index + 1] ?? null) === null
          ? [[xAxis === "category" ? index : (x[index] ?? 0), number]]
          : [],
      );
      // Stacked positions depend on the series below, which only the line knows.
      if (alone.length === 0 || stacked) {
        return [stacked && alone.length > 0 ? { ...line, showSymbol: true } : line];
      }
      return [
        line,
        {
          id: `${seriesId(item)}-alone`,
          type: "scatter",
          symbolSize: 8,
          silent: true,
          tooltip: { show: false },
          itemStyle: { color },
          data: alone,
        },
      ];
    }
  }
}

/** `radius` is that of a pie with labels, see labelledRadius. Without it there are none. */
export function pieOption(
  chart: PieChart,
  hidden: ReadonlySet<string>,
  colors: ChartColors,
  animate: boolean,
  radius?: number,
): ChartOption {
  const slices = chart.slices.filter(({ key }) => !hidden.has(key));
  const total = slices.reduce((sum, slice) => sum + slice.value, 0);
  const share = (value: number) => percentage(value, total, 1);
  return {
    ...baseOption(colors, animate),
    tooltip: {
      ...tooltipBox,
      trigger: "item",
      formatter: (params: unknown) => {
        const slice = slices[indexOf(params) ?? -1];
        return slice === undefined
          ? ""
          : buildTooltip(slice.label, [
              { color: colors.series[slice.color], label: share(slice.value), value: groupDigits(slice.text) },
            ]);
      },
    },
    series: [
      {
        type: "pie",
        radius: [0, radius ?? `${String(pieShare * 100)}%`],
        startAngle: 90,
        itemStyle: { borderColor: colors.surface, borderWidth: 2 },
        label: {
          show: radius !== undefined,
          color: colors.text,
          fontSize: labelFont,
          // Not a template string: a name may contain its placeholders.
          formatter: ({ dataIndex }: { dataIndex: number }) => {
            const slice = slices[dataIndex];
            return slice === undefined ? "" : `${slice.label}\n${share(slice.value)}`;
          },
          alignTo: "edge",
          edgeDistance,
          overflow: "truncate",
        },
        labelLine: { ...line, show: radius !== undefined, lineStyle: { color: colors.axis } },
        // Slices that are all zero would each get the same part of a full circle.
        // Without any, ECharts draws the empty circle.
        emptyCircleStyle: { color: "transparent", borderColor: colors.axis, borderWidth: 1 },
        data: isBlank(chart, hidden)
          ? []
          : slices.map((slice) => ({
              name: slice.label,
              value: slice.value,
              itemStyle: { color: colors.series[slice.color] },
            })),
      },
    ],
  };
}
