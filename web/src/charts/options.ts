import type { BarSeriesOption, LineSeriesOption, PieSeriesOption, ScatterSeriesOption } from "echarts/charts";
import type { GridComponentOption, TooltipComponentOption } from "echarts/components";
import type { ComposeOption } from "echarts/core";

import type { ResultSet } from "../results/resultSet";
import type { ColorSlot, PieChart, Series, SeriesChart } from "./model";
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

const compact = new Intl.NumberFormat("en", { notation: "compact", maximumFractionDigits: 2 });
const plain = new Intl.NumberFormat("en", { maximumSignificantDigits: 6 });

function axisNumber(value: number): string {
  return Math.abs(value) >= 10_000 ? compact.format(value) : plain.format(value);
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
    animationDuration: 250,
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

const axisText = (colors: ChartColors) => ({ color: colors.muted, fontSize: 12, hideOverlap: true });

/** Dates that need no neighbour to be understood. */
const timeLabels = {
  year: "{yyyy}",
  month: "{MMM}",
  day: "{d} {MMM}",
  hour: "{HH}:{mm}",
  minute: "{HH}:{mm}",
  second: "{HH}:{mm}:{ss}",
  millisecond: "{HH}:{mm}:{ss}",
};

/** Room for every name, if that leaves enough to read. Otherwise some are left out. */
function categoryLabelSize(count: number, width: number) {
  // The labels of the vertical axis and the margins take the rest.
  const band = (width - 70) / count;
  return band >= 44 ? { interval: 0, width: band - 6 } : { width: 110 };
}

function horizontalAxis(
  { type, xAxis, x }: SeriesChart,
  colors: ChartColors,
  width: number,
): NonNullable<ChartOption["xAxis"]> {
  const common = {
    axisLine: { show: true, onZero: false, lineStyle: { color: colors.axis } },
    axisTick: { show: true, lineStyle: { color: colors.axis } },
    splitLine: { show: false },
  };
  const axisLabel = axisText(colors);
  switch (xAxis) {
    case "category":
      return {
        ...common,
        type: "category",
        data: [...x],
        boundaryGap: type === "bar",
        axisLabel: { ...axisLabel, ...categoryLabelSize(x.length, width), overflow: "truncate" },
      };
    case "number":
      return { ...common, type: "value", scale: true, axisLabel: { ...axisLabel, formatter: axisNumber } };
    case "time":
      return { ...common, type: "time", splitNumber: Math.max(Math.floor(width / 90), 2), axisLabel: { ...axisLabel, formatter: timeLabels } };
  }
}

export function seriesOption(
  chart: SeriesChart,
  result: ResultSet,
  hidden: ReadonlySet<number>,
  colors: ChartColors,
  width: number,
  animate: boolean,
): ChartOption {
  const { type, x, rows } = chart;
  const series = chart.series.filter((item) => !hidden.has(item.column));
  const many = x.length > manyPoints;

  return {
    ...baseOption(colors, animate && !many),
    // Positions are clock times, see clockTime.
    useUTC: true,
    grid: { top: 16, right: 20, bottom: 8, left: 8, outerBoundsMode: "same", outerBoundsContain: "axisLabel" },
    xAxis: horizontalAxis(chart, colors, width),
    yAxis: {
      type: "value",
      // Lengths and areas must start at zero to be compared. Positions need not.
      scale: type === "line" || type === "scatter",
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { lineStyle: { color: colors.line } },
      axisLabel: { ...axisText(colors), formatter: axisNumber },
    },
    tooltip: {
      ...tooltipBox,
      trigger: type === "scatter" ? "item" : "axis",
      axisPointer:
        type === "bar"
          ? { type: "shadow", shadowStyle: { color: colors.axis, opacity: 0.14 } }
          : { type: "line", lineStyle: { color: colors.axis, type: "solid" } },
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
              value: result.value(row, item.column),
            })),
        );
      },
    },
    series: series.flatMap((item) => drawSeries(chart, item, colors, many)),
  };
}

const seriesId = (item: Series) => `column-${String(item.column)}`;

function drawSeries(chart: SeriesChart, item: Series, colors: ChartColors, many: boolean): AnySeries[] {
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
          barMaxWidth: 32,
          barGap: "8%",
          ...(stacked ? { stack: "all" } : {}),
          large: many,
          largeThreshold: manyPoints,
          itemStyle: { color, ...(stacked && !many ? { borderColor: colors.surface, borderWidth: 1 } : {}) },
          data: many
            ? points
            : item.numbers.map((value) => ({
                value,
                itemStyle: { borderRadius: stacked ? 0 : (value ?? 0) < 0 ? [0, 0, 3, 3] : [3, 3, 0, 0] },
              })),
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
        lineStyle: { color, width: 2 },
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

export function pieOption(
  chart: PieChart,
  hidden: ReadonlySet<number>,
  colors: ChartColors,
  animate: boolean,
): ChartOption {
  const slices = chart.slices.filter((_, index) => !hidden.has(index));
  const total = slices.reduce((sum, slice) => sum + slice.value, 0);
  const share = (value: number) => `${plain.format(Math.round((value / total) * 1000) / 10)}%`;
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
              { color: colors.series[slice.color], label: share(slice.value), value: slice.text },
            ]);
      },
    },
    series: [
      {
        type: "pie",
        radius: ["0%", "78%"],
        startAngle: 90,
        itemStyle: { borderColor: colors.surface, borderWidth: 2 },
        label: {
          color: colors.text,
          fontSize: 12,
          // Not a template string: a name may contain its placeholders.
          formatter: ({ dataIndex }: { dataIndex: number }) => {
            const slice = slices[dataIndex];
            return slice === undefined ? "" : `${slice.label}\n${share(slice.value)}`;
          },
          overflow: "truncate",
          width: 110,
        },
        labelLine: { lineStyle: { color: colors.axis } },
        data: slices.map((slice) => ({
          name: slice.label,
          value: slice.value,
          itemStyle: { color: colors.series[slice.color] },
        })),
      },
    ],
  };
}
