/*
 * Which part of a chart on a canvas somebody pressed, and the parts one after the other for the keyboard. It needs no
 * browser: the canvas says where things are.
 */
import type { Drawing, SeriesChart } from "./model";
import type { ChartPart } from "./part";
import { describeStep } from "./waterfallModel";

/** A slice, or what a series has at a position. */
export interface PartPlace {
  /** The position on the axis, or the slice. */
  index: number;
  /** The place of the series in the chart. */
  series: number;
}

export const partOfPlace = (chart: Drawing, { index, series }: PartPlace): ChartPart | undefined =>
  chart.type === "pie" ? chart.slices[index]?.part : chart.partAt(index, series);

/** "Italy, Jan 2026: 1,234", for the keyboard. */
export function describePlace(chart: Drawing, { index, series: at }: PartPlace): string {
  if (chart.type === "pie") {
    const slice = chart.slices[index];
    return slice === undefined ? "" : `${slice.label}: ${chart.format.number(slice.text)}`;
  }
  const step = chart.waterfall?.[index];
  if (step !== undefined) {
    return describeStep(step, chart.xText(index));
  }
  const series = chart.series[at];
  const value = series?.valueAt(index);
  const name = chart.series.length > 1 ? `, ${series?.label ?? ""}` : "";
  return `${chart.xText(index)}${name}: ${value === null || value === undefined ? "no value" : (series?.format.number(value) ?? value)}`;
}

/** The series that ECharts names, which can draw one in several pieces. See options.ts. */
export function seriesOfId(chart: SeriesChart, id: unknown): number {
  return typeof id !== "string"
    ? -1
    : chart.series.findIndex(({ key }) =>
        [key, `${key}-going-on`, `${key}-alone`].includes(id.replace(/^series /, "")),
      );
}

/**
 * The series that is nearest to a height at a position, for a press beside the marks: a line is too thin to hit. `heightOf` says
 * where a number is on the screen, on the axis on the right or the other one. Bars that stand side by side have to be hit.
 */
export function nearestSeries(
  chart: SeriesChart,
  hidden: ReadonlySet<string>,
  index: number,
  height: number,
  heightOf: (value: number, right: boolean) => number,
): number {
  let [best, distance] = [-1, Infinity];
  const ends = { above: { left: 0, right: 0 }, below: { left: 0, right: 0 } };
  for (const [at, series] of chart.series.entries()) {
    const number = series.numbers[index] ?? null;
    if (hidden.has(series.key) || number === null || series.valueAt(index) === undefined) {
      continue;
    }
    let end = number;
    if (series.stacks) {
      const side = ends[number < 0 ? "below" : "above"];
      const axis = series.right ? "right" : "left";
      const start = side[axis];
      end = start + number;
      side[axis] = end;
      const [from, to] = [heightOf(start, series.right), heightOf(end, series.right)];
      if (height >= Math.min(from, to) && height <= Math.max(from, to)) {
        return at;
      }
    }
    const away = Math.abs(heightOf(end, series.right) - height);
    if (away < distance) {
      [best, distance] = [at, away];
    }
  }
  return best;
}

/** The position that is nearest to a place on an axis with times or numbers. */
export function nearestIndex(x: readonly (number | string)[], place: number): number {
  let best = -1;
  for (const [index, position] of x.entries()) {
    if (best < 0 || Math.abs(Number(position) - place) < Math.abs(Number(x[best]) - place)) {
      best = index;
    }
  }
  return best;
}

/** Whether the legend has not switched off what is there. */
export const isVisible = (chart: Drawing, hidden: ReadonlySet<string>, { index, series }: PartPlace) =>
  !hidden.has((chart.type === "pie" ? chart.slices[index] : chart.series[series])?.key ?? "");

const visibleSeries = (chart: SeriesChart, hidden: ReadonlySet<string>) =>
  [...chart.series.keys()].filter((at) => !hidden.has(chart.series[at]?.key ?? ""));

/** Where the keys lead from a part, or to the first one. It is the same place if there is nothing further on. */
export function nextPlace(
  chart: Drawing,
  hidden: ReadonlySet<string>,
  from: PartPlace | undefined,
  key: string,
): PartPlace | undefined {
  const isPie = chart.type === "pie";
  const series = isPie ? [0] : visibleSeries(chart, hidden);
  const count = isPie ? chart.slices.length : chart.x.length;
  const isShown = (place: PartPlace) =>
    (!isPie || !hidden.has(chart.slices[place.index]?.key ?? "")) &&
    (partOfPlace(chart, place) !== undefined ||
      (chart.type !== "pie" && chart.waterfall?.[place.index]?.isTotal === true));
  /** The next position in a direction where any series has something, the same one first. */
  const along = (start: number, step: -1 | 1, own: number | undefined) => {
    for (let index = start; index >= 0 && index < count; index += step) {
      const found = [...(own === undefined ? [] : [own]), ...series].find((at) => isShown({ index, series: at }));
      if (found !== undefined) {
        return { index, series: found };
      }
    }
    return from;
  };
  if (key === "Home" || (from === undefined && key !== "End")) {
    return along(0, 1, from?.series);
  }
  if (key === "End" || from === undefined) {
    return along(count - 1, -1, from?.series);
  }
  if (key === "ArrowLeft" || key === "ArrowRight") {
    return along(from.index + (key === "ArrowLeft" ? -1 : 1), key === "ArrowLeft" ? -1 : 1, from.series);
  }
  if (isPie) {
    return along(from.index + (key === "ArrowUp" ? -1 : 1), key === "ArrowUp" ? -1 : 1, 0);
  }
  const order = key === "ArrowUp" ? series.toReversed() : series;
  const next = order.slice(order.indexOf(from.series) + 1).find((at) => isShown({ index: from.index, series: at }));
  return next === undefined ? from : { index: from.index, series: next };
}
