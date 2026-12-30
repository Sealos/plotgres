import type { BarSeriesOption, LineSeriesOption, PieSeriesOption, ScatterSeriesOption } from "echarts/charts";
import type { GridComponentOption, MarkLineComponentOption, TooltipComponentOption } from "echarts/components";
import type { ComposeOption } from "echarts/core";

import { alignedTicks, type Goal, isDotted, isNearZero, placesOf, type Ticks, ticksBeside } from "./axes";
import type { ColorSlot } from "./colors";
import { browserLanguage, createFormat, type Format } from "./format";
import { kindOf } from "./kinds";
import {
  endsOf,
  isBlank,
  manyPoints,
  percentage,
  type PieChart,
  type Series,
  type SeriesChart,
  shareDecimals,
} from "./model";
import { categoryLabelSize } from "./names";
import { buildTooltip } from "./tooltip";
import { drawWaterfall, waterfallLayout, waterfallTooltip } from "./waterfallOption";

type AnySeries = LineSeriesOption | BarSeriesOption | ScatterSeriesOption | PieSeriesOption;
export type ChartOption = ComposeOption<
  AnySeries | GridComponentOption | MarkLineComponentOption | TooltipComponentOption
>;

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

/** Shapes tell scatter series apart where colours alone may not. */
const symbols = ["circle", "rect", "triangle", "diamond", "pin", "arrow", "roundRect", "emptyCircle"];

/**
 * Labels for an axis over these numbers, short if that is easier to read:
 * "50K" is fine from 0 to 100,000, but not from 50,010 to 50,020.
 */
export function numberAxis(numbers: readonly number[], fromZero: boolean, format: Format) {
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
  return {
    // Half an order, or half a year, does not exist.
    // And closer ticks than this would be the same number in JavaScript.
    minInterval: Math.max(numbers.every(Number.isInteger) ? 1 : 0, largest * 2 ** -50),
    label: (value: number) => format.tick(value, step, largest),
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

const axisFont = 11;
const axisText = (colors: ChartColors) => ({ color: colors.muted, fontSize: axisFont, hideOverlap: true });

const axisTitle = (name: string, colors: ChartColors, gap: number) =>
  name === ""
    ? {}
    : {
        name,
        nameLocation: "middle" as const,
        nameGap: gap,
        nameTextStyle: { color: colors.muted, fontSize: axisFont },
      };

const day = 86_400_000;

/**
 * The ticks of an axis with times where ECharts would choose others than the labels need: the start of
 * each month or year if only these are written, and each day if there are only a few. The first one
 * is where the axis starts, so that there is always a label. Undefined if ECharts chooses well.
 */
function timeTicks({ x, format: { dates }, areDays }: SeriesChart, most: number): number[] | undefined {
  const [first, last] = [Number(x[0]), Number(x.at(-1))];
  if (dates !== "month" && dates !== "quarter" && dates !== "year") {
    const count = Math.floor((last - first) / day) + 1;
    return areDays && count <= most ? Array.from({ length: count }, (_, index) => first + index * day) : undefined;
  }
  // Counted in months since the year 0.
  const date = new Date(first);
  const start = date.getUTCFullYear() * 12 + date.getUTCMonth();
  const count = (last - first) / (30.4 * day);
  const steps = [
    ...(dates === "month" ? [1, 2, 3, 6] : dates === "quarter" ? [3, 6] : []),
    ...[1, 2, 5, 10, 20, 50, 100, 200, 500, 1000, 2000, 5000].map((years) => years * 12),
  ];
  const step = steps.find((months) => count / months <= most) ?? 120_000;
  const ticks: number[] = [];
  for (let month = (Math.floor(start / step) + 1) * step; Date.UTC(2000, month - 24_000) <= last; month += step) {
    ticks.push(Date.UTC(2000, month - 24_000));
  }
  // The first one has a name too, unless it would cover the next.
  const [next] = ticks;
  return next !== undefined && next - first < (0.8 * (last - first)) / most ? ticks : [first, ...ticks];
}

/**
 * Which borders of groups of equal width are written below them: every one, or every second, fifth, tenth and so on, at round
 * numbers. They are counted from the first border, because adding to a large number can leave it as it was. The same as in
 * internal/reports/histogram.go.
 */
export function edgeTicks(from: number, to: number, groups: number, most: number): number[] {
  const every = [1, 2, 5, 10, 20, 50, 100].find((count) => groups / count <= most) ?? 200;
  const before = Math.round(from / ((to - from) / groups));
  const first = Math.abs(before) < 2 ** 52 ? before : 0;
  return Array.from({ length: groups + 1 }, (_, index) => index).filter((index) => (first + index) % every === 0);
}

function horizontalAxis(chart: SeriesChart, colors: ChartColors, width: number): NonNullable<ChartOption["xAxis"]> {
  const { type, xAxis, x, titles, format, keepWhole } = chart;
  const common = {
    axisLine: { show: true, onZero: false, lineStyle: { color: colors.axis } },
    axisTick: { show: type !== "bar", length: 4, lineStyle: { color: colors.axis } },
    splitLine: { show: false },
    ...axisTitle(titles.x, colors, 30),
  };
  const axisLabel = axisText(colors);
  if (chart.joined !== undefined) {
    // The groups have their places, and the numbers between them an axis of their own.
    const { from, to } = chart.joined;
    const ticks = edgeTicks(from, to, x.length, Math.max(Math.floor(width / 70), 2));
    const label = (index: number) => chart.joined?.edge(index) ?? "";
    return [
      { type: "category", data: [...x], show: false },
      {
        ...common,
        type: "value",
        min: 0,
        max: x.length,
        position: "bottom",
        axisTick: { show: true, length: 4, lineStyle: { color: colors.axis }, customValues: ticks },
        axisPointer: { show: false },
        axisLabel: { ...axisLabel, customValues: ticks, formatter: label },
      },
    ];
  }
  switch (xAxis) {
    case "category":
      return {
        ...common,
        type: "category",
        data: [...x],
        boundaryGap: type === "bar",
        // The name of the total stays when others are left out.
        axisLabel: {
          ...axisLabel,
          ...categoryLabelSize(x, width, keepWhole),
          ...(chart.waterfall?.at(-1)?.isTotal === true ? { showMaxLabel: true } : {}),
        },
      };
    case "number": {
      const { label, ...interval } = numberAxis(x.map(Number), false, createFormat());
      return { ...common, ...interval, type: "value", scale: true, axisLabel: { ...axisLabel, formatter: label } };
    }
    case "time": {
      const most = mostTimes(width);
      const customValues = timeTicks(chart, most);
      const chosen = customValues && { customValues };
      return {
        ...common,
        type: "time",
        axisTick: { ...common.axisTick, ...chosen },
        splitNumber: most,
        minInterval: chart.areDays ? day : 0,
        axisLabel: {
          ...axisLabel,
          ...chosen,
          formatter: (value: number, index: number) =>
            chart.areDays && value % day !== 0 ? "" : format.timeTick(value, index === 0),
        },
      };
    }
  }
}

/**
 * The numbers that decide what the vertical axis needs: those between its ends, and the ends. If a
 * person fixed only one of them, beyond every mark, the axis would run from there back to the marks,
 * upside down. Then it gets another end on the right side.
 */
function verticalAxis(shown: readonly number[], fromZero: boolean, limits: SeriesChart["limits"]) {
  const ends = [...shown, ...(fromZero ? [0] : [])];
  let { min, max } = limits;
  if (min !== undefined && max === undefined && ends.every((end) => end <= (min ?? 0))) {
    max = min + (Math.abs(min) || 1);
  } else if (max !== undefined && min === undefined && ends.every((end) => end >= (max ?? 0))) {
    min = max - (Math.abs(max) || 1);
  }
  const fixed = [min, max].filter((end) => end !== undefined);
  return {
    numbers: [...ends.filter((end) => end >= (min ?? -Infinity) && end <= (max ?? Infinity)), ...fixed],
    ends: { ...(min === undefined ? {} : { min }), ...(max === undefined ? {} : { max }) },
  };
}

/** How many dates or times fit below a chart, and how many numbers beside it. A low card has fewer. */
const mostTimes = (width: number) => Math.max(Math.floor(width / 90), 2);
const mostNumbers = (height: number) => Math.min(Math.max(Math.floor(height / 48), 2), 5);

/**
 * What seriesOption makes of a size, as a text. If it is the same for two sizes, so are the options, and ECharts only has to
 * resize. Whatever there depends on `width` or `height` belongs here. A pie has the same options for every size.
 */
export function layoutOf(
  chart: SeriesChart | PieChart,
  width: number,
  height: number,
  hidden: ReadonlySet<string>,
): string {
  if (chart.type === "pie") {
    return "";
  }
  const { xAxis, x, keepWhole, goals, titles, legend, series } = chart;
  const labels = xAxis === "category" ? categoryLabelSize(x, width, keepWhole) : undefined;
  return JSON.stringify([
    mostTimes(width),
    mostNumbers(height),
    width < smallWidth && legend,
    // Names are cut to the width, each time at another letter.
    labels && [labels, labels.formatter && x.map((name, index) => labels.formatter?.(String(name), index))],
    // The names of goals keep away from each other, and from the edges. Titles are cut to the height.
    chart.waterfall && waterfallLayout(chart.waterfall, width),
    goals.length > 0 && [width, height],
    (titles.y !== "" || titles.right !== "") && height,
    // Labels in a stack are left out where they do not fit, which ECharts decides again by itself.
    series.filter(({ key }) => !hidden.has(key)).length,
  ]);
}

export function seriesOption(
  chart: SeriesChart,
  hidden: ReadonlySet<string>,
  colors: ChartColors,
  width: number,
  animate: boolean,
  height = 300,
  averaged: ReadonlySet<string> = new Set(),
  /** The marks of events are above the axes. */
  hasEvents = false,
): ChartOption {
  const { type, x, goals } = chart;
  const avoid = avoidOthers(height);
  const series = chart.series.filter((item) => !hidden.has(item.key));
  const many = x.length > manyPoints;
  // Fewer ticks in a low card.
  const splitNumber = mostNumbers(height);

  return {
    ...baseOption(colors, animate && !many),
    // Positions are clock times, see parseTime.
    useUTC: true,
    grid: {
      top: (chart.goals.length > 0 || chart.waterfall !== undefined ? 18 : 12) + (hasEvents ? 14 : 0),
      right: 12,
      bottom: 4,
      left: 4,
      outerBoundsMode: "same",
      outerBoundsContain: "all",
    },
    xAxis: horizontalAxis(chart, colors, width),
    yAxis: verticalAxes(chart, series, colors, splitNumber, width, height),
    tooltip: {
      ...tooltipBox,
      trigger: type === "scatter" ? "item" : "axis",
      axisPointer:
        type === "bar"
          ? { type: "shadow", animation: false, shadowStyle: { color: colors.axis, opacity: 0.12 } }
          : { type: "line", animation: false, lineStyle: { color: colors.muted, type: "solid", width: 1 } },
      formatter: (params: unknown) => {
        const index = indexOf(params);
        if (index === undefined) {
          return "";
        }
        const title = `${chart.overTime ? "" : `${chart.xLabel}: `}${chart.xText(index)}${index === chart.goingOn ? " (not over yet)" : ""}`;
        const step = chart.waterfall?.[index];
        if (step !== undefined) {
          return buildTooltip(step.isTotal ? chart.xLabel : title, waterfallTooltip(step, colors));
        }
        // A point of a scatter chart stands for one series, a position on an axis for all.
        const id = type === "scatter" ? seriesIdOf(params) : undefined;
        const rows = series
          .filter((item) => id === undefined || id === seriesId(item))
          .flatMap((item) => {
            const value = item.valueAt(index);
            return value === undefined
              ? []
              : [
                  {
                    color: colors.series[item.color],
                    label: item.label,
                    value: value && item.format.number(value),
                    change:
                      chart.overTime && type !== "scatter" && item.valueAt(index - 1) !== undefined
                        ? changeOf(item.numbers[index - 1], item.numbers[index])
                        : undefined,
                  },
                ];
          });
        for (const goal of id === undefined ? goals : []) {
          const value = goal.valueAt(index);
          if (value !== undefined && value !== null) {
            rows.push({ color: colors.text, label: goal.label, value: goal.format.number(value), change: undefined });
          }
        }
        return buildTooltip(
          title,
          rows,
          rows.some(({ change }) => change !== undefined) ? `Change since ${chart.xText(index - 1)}` : undefined,
        );
      },
    },
    series:
      chart.waterfall !== undefined
        ? drawWaterfall(chart, chart.waterfall, colors, width)
        : [
            ...series.flatMap((item) =>
              drawSeries(chart, item, colors, many, averaged.has(item.key)).map((drawn) =>
                item.right ? { ...drawn, yAxisIndex: 1 } : drawn,
              ),
            ),
            ...goals.flatMap((goal, index) => drawGoal(chart, goal, index, colors, width, avoid(index))),
          ],
  };
}

/** The axis on the left, and the one on the right if there is one. `series` are those that are visible. */
function verticalAxes(
  chart: SeriesChart,
  series: readonly Series[],
  colors: ChartColors,
  splitNumber: number,
  width: number,
  height: number,
): NonNullable<ChartOption["yAxis"]> {
  // Lengths and areas must start at zero to be compared. Positions need not.
  const { fromZero } = kindOf(chart.type);
  const shownOn = (right: boolean) => [
    ...endsOf(series.filter((item) => item.right === right)),
    ...chart.goals
      .filter((goal) => goal.right === right)
      .flatMap(({ numbers }) => numbers.filter((number) => number !== null)),
  ];
  const common = (title: string) => ({
    type: "value" as const,
    splitNumber,
    ...axisTitle(title, colors, 48),
    // The names of several series can be longer than the axis.
    ...(title === "" ? {} : { nameTruncate: { maxWidth: Math.max(height - 40, 40) } }),
    axisLine: { show: false },
    axisTick: { show: false },
    splitLine: { lineStyle: { color: colors.line } },
  });
  const { format, limits } = chart;
  // Two names beside a small chart take the room of its marks. The legend has them too.
  const titles = chart.titles.right !== "" && chart.legend && width < smallWidth ? { y: "", right: "" } : chart.titles;
  const single = () => {
    const shown = shownOn(false);
    const startsAtZero =
      fromZero || (chart.type === "line" && limits.min === undefined && limits.max === undefined && isNearZero(shown));
    const { numbers, ends } = verticalAxis(shown, startsAtZero, limits);
    const { label, ...interval } = numberAxis(numbers, startsAtZero, format);
    return {
      ...common(titles.y),
      ...interval,
      scale: !startsAtZero,
      ...ends,
      axisLabel: { ...axisText(colors), formatter: label },
    };
  };
  const right = chart.series.find((item) => item.right);
  if (right === undefined) {
    return single();
  }
  const aligned = (
    ticks: Ticks | undefined,
    title: string,
    written: Format,
    fixed: readonly (number | undefined)[] = [],
  ) => {
    const { min, max, interval } = ticks ?? { min: 0, max: 1, interval: 1 };
    const places = placesOf({ min, max, interval });
    // An end that somebody fixed on the left has a label too if there is room. On the right it is seldom a round number.
    const ends = fixed.flatMap((end) =>
      end !== undefined && places.every((place) => Math.abs(place - end) >= interval / 2) ? [end] : [],
    );
    return {
      ...common(title),
      min,
      max,
      interval,
      // The lines behind the chart are at the ticks, also if these are not shown.
      axisTick: { show: false, customValues: places },
      axisLabel: {
        ...axisText(colors),
        customValues: [...places, ...ends].sort((a, b) => a - b),
        formatter: (value: number) => written.tick(value, interval, Math.max(-min, max)),
      },
    };
  };
  const isFixed = limits.min !== undefined || limits.max !== undefined;
  // An axis whose series are all switched off says nothing.
  const isUsed = [false, true].map(
    (isRight) => series.some((item) => item.right === isRight) || chart.goals.some((goal) => goal.right === isRight),
  );
  const beside = isFixed ? ticksBeside(limits, shownOn(false), shownOn(true), splitNumber) : undefined;
  // Without zero between the fixed ends, each axis is on its own.
  const isApart = isFixed && beside === undefined;
  const ticks = beside ?? alignedTicks([...(isApart ? [] : [shownOn(false)]), shownOn(true)], splitNumber);
  return [
    {
      ...(isApart ? single() : aligned(ticks[0], titles.y, format, [limits.min, limits.max])),
      show: isUsed[0] === true,
    },
    // The lines behind the chart belong to both, unless they are apart.
    {
      ...aligned(ticks.at(-1), titles.right, right.format),
      position: "right",
      show: isUsed[1] === true,
      splitLine: { show: isUsed[0] !== true, lineStyle: { color: colors.line } },
    },
  ];
}

/** Below this many pixels, a chart with two axes or a goal says only what is needed. */
export const smallWidth = 280;

/** Beside each other as long as possible: at the start and the end, above and below the line. */
const goalPlaces = ["insideStartTop", "insideEndTop", "insideStartBottom", "insideEndBottom"] as const;

type Rect = Record<"x" | "y" | "width" | "height", number>;
const meet = (one: Rect, other: Rect) =>
  one.x < other.x + other.width &&
  other.x < one.x + one.width &&
  one.y < other.y + other.height &&
  other.y < one.y + one.height;

/** How far the name of a goal is above its line, and below it. */
const nameOffsets = { above: -16, below: 5 };

/**
 * Moves the names of goals that would cover one before them: to the other side of their line, or further away.
 * Only ECharts knows where they are, and it asks for one after the other, again after each change of size.
 */
function avoidOthers(height: number) {
  const placed: (Rect | undefined)[] = [];
  return (index: number) =>
    ({ labelRect }: { labelRect: Rect }) => {
      placed.length = Math.min(placed.length, index);
      const isAbove = goalPlaces[index % goalPlaces.length]?.endsWith("Top") === true;
      // Away from the line on its own side is one way, and across the line the other.
      const away = isAbove ? -1 : 1;
      const across = -away * (nameOffsets.below - nameOffsets.above);
      const moves = [0, 1, 2, 3].flatMap((step) => [
        away * step * labelRect.height,
        across - away * step * labelRect.height,
      ]);
      const others = placed.filter((rect) => rect !== undefined);
      const moved = moves.map((dy) => ({
        dy,
        rect: { x: labelRect.x, y: labelRect.y + dy, width: labelRect.width, height: labelRect.height },
      }));
      const free =
        moved.find(
          ({ rect }) => rect.y >= 0 && rect.y + rect.height <= height && !others.some((other) => meet(rect, other)),
        ) ?? moved[0];
      placed[index] = free?.rect ?? labelRect;
      return { dy: free?.dy ?? 0 };
    };
}

/** A dashed line in the colour of text, with its name. It is no series, so no colour of the palette stands for it. */
function drawGoal(
  chart: SeriesChart,
  goal: Goal,
  index: number,
  colors: ChartColors,
  width: number,
  labelLayout: ReturnType<ReturnType<typeof avoidOthers>>,
): AnySeries[] {
  const { constant, numbers, key, right } = goal;
  const place = goalPlaces[index % goalPlaces.length] ?? "insideStartTop";
  const lineStyle = { color: colors.text, width: 1.5, type: [6, 4] };
  const label = {
    show: true,
    color: colors.text,
    fontSize: axisFont,
    fontWeight: 600 as const,
    // Readable also over the marks.
    textBorderColor: colors.surface,
    textBorderWidth: 3,
    // Two of them share the width between the axes.
    width: Math.max((width - 110) * 0.45, 36),
    overflow: "truncate" as const,
  };
  const base = { silent: true, animation: false, z: 4, tooltip: { show: false }, ...(right ? { yAxisIndex: 1 } : {}) };
  const at = (position: number): number | string => (chart.xAxis === "category" ? position : (chart.x[position] ?? 0));
  // Those that start together often end apart, so every other name is at the end.
  const named = place.startsWith("insideStart")
    ? numbers.findIndex((number) => number !== null)
    : numbers.findLastIndex((number) => number !== null);
  // It goes to where there is more room.
  const isLate = named > (numbers.length - 1) / 2;
  const name: AnySeries = {
    ...base,
    id: `${key} name`,
    type: "scatter",
    symbolSize: 1,
    // Otherwise the name is as pale as the dots of a scatter chart.
    itemStyle: { color: colors.text, opacity: 1 },
    label: {
      ...label,
      position: [isLate ? -2 : 2, place.endsWith("Top") ? nameOffsets.above : nameOffsets.below],
      align: isLate ? "right" : "left",
      formatter: () =>
        constant === undefined || width < smallWidth ? goal.label : `${goal.label}: ${goal.format.number(constant)}`,
    },
    labelLayout,
    data: named < 0 ? [] : [[at(named), numbers[named] ?? null]],
  };
  if (constant !== undefined) {
    return [
      {
        ...base,
        id: key,
        type: "line",
        // A line across the chart does not count for the ends of an axis, and a point does.
        data: [[at(0), numbers[0] ?? null]],
        showSymbol: false,
        // Its own label could not keep away from the others.
        markLine: {
          silent: true,
          animation: false,
          symbol: "none",
          data: [{ yAxis: numbers[0] ?? 0 }],
          lineStyle,
          label: { show: false },
        },
      },
      name,
    ];
  }
  // No line reaches a number without neighbours, so it gets a short one of its own.
  const alone = numbers.flatMap((number, position) =>
    number !== null && (numbers[position - 1] ?? null) === null && (numbers[position + 1] ?? null) === null
      ? [[at(position), number]]
      : [],
  );
  return [
    {
      ...base,
      id: key,
      type: "line",
      step: "middle",
      showSymbol: false,
      lineStyle,
      data: numbers.map((number, position) => [at(position), number]),
    },
    name,
    ...(alone.length === 0
      ? []
      : [
          {
            ...base,
            id: `${key} alone`,
            type: "scatter" as const,
            symbol: "rect",
            symbolSize: [28, 2],
            itemStyle: { color: colors.text },
            data: alone,
          },
        ]),
  ];
}

/** "+5.2%", or undefined where a share says nothing: from zero, or from below it. */
export function changeOf(from: number | null | undefined, to: number | null | undefined): string | undefined {
  if (from === null || from === undefined || to === null || to === undefined || from <= 0) {
    return undefined;
  }
  return new Intl.NumberFormat(browserLanguage(), {
    style: "percent",
    maximumFractionDigits: 1,
    signDisplay: "exceptZero",
  }).format(to / from - 1);
}

/** Black or white, whichever is easier to read on a colour that the browser resolved. */
export function inkOn(color: string): string {
  const [red = 0, green = 0, blue = 0] = (color.match(/[\d.]+/g) ?? []).map((part) => {
    const value = Number(part) / 255;
    return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
  });
  const luminance = 0.2126 * red + 0.7152 * green + 0.0722 * blue;
  return luminance > 0.179 ? "#000000" : "#ffffff";
}

const seriesId = (item: Series) => `series ${item.key}`;

const labelled = ({ labels, x }: SeriesChart) => labels && x.length <= manyPoints;

/** Leaves out what would cover another label, or not fit into its part of a stack. */
const placeLabel =
  (inside: boolean) =>
  ({ rect, labelRect }: { rect: { width: number; height: number }; labelRect: { width: number; height: number } }) =>
    // ECharts has no way to hide a single label, so it goes to where nobody sees it.
    inside && (rect.width < labelRect.width + 4 || rect.height < labelRect.height + 2)
      ? { x: -1000, y: -1000 }
      : { hideOverlap: true };

function drawSeries(
  chart: SeriesChart,
  item: Series,
  colors: ChartColors,
  many: boolean,
  isAveraged: boolean,
): AnySeries[] {
  const { x, xAxis } = chart;
  const { form: type, stacks: stacked, overBars } = item;
  // Each axis adds up its own.
  const stack = item.right ? "right" : "all";
  const color = colors.series[item.color];
  // Text on the canvas is not HTML, so labels are safe here.
  const base = {
    id: seriesId(item),
    name: item.label,
    itemStyle: { color },
    ...(labelled(chart)
      ? {
          label: {
            show: true,
            fontSize: 11,
            // In a stack, the end of a bar touches the next one.
            ...(type === "bar" && stacked
              ? { position: "inside" as const, color: inkOn(color) }
              : { position: "top" as const, color: colors.text }),
            formatter: ({ dataIndex }: { dataIndex: number }) => {
              const value = item.valueAt(dataIndex);
              return value === undefined || value === null ? "" : item.format.number(value);
            },
          },
          labelLayout: placeLabel(type === "bar" && stacked),
        }
      : {}),
  };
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
          // Wide enough for a number inside.
          ...(chart.joined === undefined
            ? { barMaxWidth: stacked && labelled(chart) ? 48 : 32, barCategoryGap: "32%" }
            : { barCategoryGap: x.length > 100 ? 0 : 1 }),
          barGap: "6%",
          ...(stacked ? { stack } : {}),
          large: many,
          largeThreshold: manyPoints,
          itemStyle: { color, ...(stacked && !many ? { borderColor: colors.surface, borderWidth: 1 } : {}) },
          data: many
            ? points
            : item.numbers.map((value, index) => ({
                value,
                // The end of a bar below zero is its lower one.
                ...(labelled(chart) && !stacked && (value ?? 0) < 0 ? { label: { position: "bottom" as const } } : {}),
                itemStyle: {
                  borderRadius:
                    stacked || chart.joined !== undefined ? 0 : (value ?? 0) < 0 ? [0, 0, 3, 3] : [3, 3, 0, 0],
                  // Not a whole one yet.
                  ...(index === chart.goingOn
                    ? { opacity: 0.45, borderColor: color, borderWidth: 1, borderType: "dashed" as const }
                    : {}),
                },
              })),
        },
      ];
    case "line":
    case "area": {
      const line: LineSeriesOption = {
        ...base,
        type: "line",
        // Labels belong to the symbols, and disappear without them.
        // Over bars, the values are at places and not between them.
        showSymbol: labelled(chart) || (overBars && x.length <= fewPlaces),
        ...(overBars ? { z: 3, showAllSymbol: true } : {}),
        symbol: "circle",
        symbolSize: 8,
        lineStyle: {
          color,
          width: item.isDense ? 1 : 2,
          ...(isDotted(chart, item) ? { type: "dotted" as const } : {}),
        },
        emphasis: { lineStyle: { width: 2 }, itemStyle: { color, borderColor: colors.surface, borderWidth: 2 } },
        ...(type === "area" ? { areaStyle: { color, opacity: stacked ? 0.45 : 0.1 } } : {}),
        ...(stacked ? { stack } : {}),
        // Keeps the peaks when there are more points than pixels. Series of a
        // stack must keep the same points, and "lttb" breaks lines with NULLs.
        ...(stacked || labelled(chart)
          ? {}
          : { sampling: isAveraged ? "average" : item.numbers.includes(null) ? furthestFromMean : "lttb" }),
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
      const { goingOn } = chart;
      const has = (index: number) => (item.numbers[index] ?? null) !== null;
      if (goingOn !== undefined && has(goingOn) && (has(goingOn - 1) || has(goingOn + 1)) && !stacked && !many) {
        // The way to a period that is not over yet is dashed, and so is the one from there to what is after now. Both parts
        // have a place for every point, so that a tooltip finds the same one in each.
        const only = (keeps: (index: number) => boolean) =>
          points.map((point, index) =>
            keeps(index) ? point : Array.isArray(point) ? [point[0] ?? 0, null] : null,
          ) as typeof points;
        return [
          { ...line, sampling: furthestFromMean, data: only((index) => index !== goingOn) },
          {
            ...line,
            id: `${seriesId(item)}-going-on`,
            data: only((index) => Math.abs(index - goingOn) <= 1),
            lineStyle: { color, width: 2, type: "dashed" },
            ...(type === "area" ? { areaStyle: { color, opacity: 0.04 } } : {}),
            sampling: "none",
            ...(labelled(chart)
              ? {
                  label: {
                    ...line.label,
                    formatter: ({ dataIndex }: { dataIndex: number }) =>
                      dataIndex === goingOn ? item.format.number(item.valueAt(goingOn) ?? "") : "",
                  },
                }
              : {}),
          },
          ...(alone.length === 0 || labelled(chart) ? [] : [marksOf(item, alone, color)]),
        ];
      }
      if (alone.length === 0 || stacked || labelled(chart)) {
        return [stacked && alone.length > 0 ? { ...line, showSymbol: true } : line];
      }
      return [line, marksOf(item, alone, color)];
    }
  }
}

/** Up to this many places, a line over bars has a mark at each. */
const fewPlaces = 31;

/** A mark for each point that no line reaches. */
const marksOf = (item: Series, points: readonly (number | string)[][], color: string): ScatterSeriesOption => ({
  id: `${seriesId(item)}-alone`,
  type: "scatter",
  symbolSize: 8,
  silent: true,
  tooltip: { show: false },
  itemStyle: { color },
  data: [...points],
});

/** A ring without names: those stand beside it, see Chart. */
export function pieOption(
  chart: PieChart,
  hidden: ReadonlySet<string>,
  colors: ChartColors,
  animate: boolean,
): ChartOption {
  const slices = chart.slices.filter(({ key }) => !hidden.has(key));
  const total = slices.reduce((sum, slice) => sum + slice.value, 0);
  const decimals = shareDecimals(
    slices.map(({ value }) => value),
    total,
  );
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
              {
                color: colors.series[slice.color],
                label: percentage(slice.value, total, decimals),
                value: chart.format.number(slice.text),
              },
            ]);
      },
    },
    series: [
      {
        type: "pie",
        radius: ["62%", "94%"],
        startAngle: 90,
        itemStyle: { borderColor: colors.surface, borderWidth: 2 },
        label: { show: false },
        labelLine: { show: false },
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
