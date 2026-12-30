import type { RuleColor } from "../api/types";
import type { ResultSet, Value } from "../results/resultSet";
import { goalLabel } from "./axes";
import type { ColorSlot } from "./colors";
import { type FigureRow, figureOf } from "./figureRow";
import type { Format } from "./format";
import type { Located, PreparedChart } from "./model";
import type { ChartPart } from "./part";

/** A part of a gauge, from a number to the start of the next one. */
export interface RangeSpec {
  from: number;
  label?: string;
  color: RuleColor;
}

export interface GaugeRange {
  start: number;
  end: number;
  label: string;
  color: RuleColor;
}

/** One number between a lowest and a highest one. */
export interface GaugeChart {
  type: "gauge";
  label: string;
  value: Value;
  row: FigureRow | undefined;
  /** Where the number is, or undefined without one. */
  number: number | undefined;
  low: number;
  high: number;
  ranges: readonly GaugeRange[];
  /** The one that has the number, by its place in `ranges`. */
  current: number | undefined;
  goal: { label: string; number: number; text: string } | undefined;
  color: ColorSlot;
  format: Format;
  part: ChartPart;
}

/** The next number that people would write at the end of a scale: 1, 2 or 5 and zeros. */
export function roundUp(number: number): number {
  if (number <= 0) {
    return number === 0 ? 0 : -roundDown(-number);
  }
  const power = 10 ** Math.floor(Math.log10(number));
  // Rounded, because 5 times a power of ten can be a little less or more than what people write. No end is below the number.
  const ends = [1, 2, 5, 10, 20].map((digit) => Number((digit * power).toPrecision(1)));
  return ends.find((end) => number <= end) ?? number;
}
function roundDown(number: number): number {
  const power = 10 ** Math.floor(Math.log10(number));
  return Number(((number >= 5 * power ? 5 : number >= 2 * power ? 2 : 1) * power).toPrecision(1));
}

/** The ends that nobody chose. They include zero, the number and the goal, and something of every range: the last one starts below the end. */
function endsOf(
  numbers: readonly number[],
  lastStart: number | undefined,
  { yMin, yMax, format }: Located["spec"],
): [low: number, high: number] {
  const [least, most] = [Math.min(0, ...numbers), Math.max(0, ...numbers)];
  const low = yMin ?? 0 - roundUp(-least);
  if (yMax !== undefined) {
    return [low < yMax ? low : yMax - 1, yMax];
  }
  // A percent is one of a hundred, whichever way it is written.
  const whole = format?.numbers === "percent" ? 1 : format?.suffix?.trim() === "%" ? 100 : undefined;
  const isAbove = (end: number) => end >= most && (lastStart === undefined || end > lastStart);
  const high =
    [...(whole === undefined ? [] : [whole]), roundUp(most)].find(isAbove) ??
    (most > 0 ? roundUp(most * 1.001) : Math.max(-low, 1));
  return [low, high > low ? high : low + 1];
}

export function prepareGauge(
  result: ResultSet,
  { spec, series: [{ column, label, color }], goals, format }: Located,
): PreparedChart {
  const value = result.value(0, column);
  const figure = figureOf(result);
  const toNumber = (text: Value) =>
    text === null || text === "" || !Number.isFinite(Number(text)) ? undefined : Number(text);
  const number = toNumber(value);
  const [first] = goals;
  const goalText =
    first === undefined ? null : first.column === undefined ? String(first.spec.value) : result.value(0, first.column);
  const goalNumber = toNumber(goalText);
  const starts = [...(spec.ranges ?? [])].sort((a, b) => a.from - b.from);
  const [low, high] = endsOf(
    [number, goalNumber, ...starts.map(({ from }) => from)].filter((each) => each !== undefined),
    starts.at(-1)?.from,
    spec,
  );
  const ranges = starts.flatMap((range, index): GaugeRange[] => {
    const [start, end] = [Math.max(range.from, low), Math.min(starts[index + 1]?.from ?? high, high)];
    return start < end ? [{ start, end, label: range.label ?? "", color: range.color }] : [];
  });
  // A number outside belongs to the range at that end, as long as there is one.
  const inside = number === undefined ? undefined : Math.min(Math.max(number, low), high);
  const current =
    inside === undefined
      ? -1
      : ranges.findLastIndex(({ start, end }) => start <= inside && (inside < end || end === high));
  return {
    state: "ready",
    notes: [
      ...figure.notes,
      ...(number !== undefined && number > high
        ? [`The number is above the highest value of the gauge, ${format.number(String(high))}.`]
        : []),
      ...(number !== undefined && number < low
        ? [`The number is below the lowest value of the gauge, ${format.number(String(low))}.`]
        : []),
      ...(goalNumber !== undefined && (goalNumber < low || goalNumber > high)
        ? ["The goal is not between the ends of the gauge."]
        : []),
    ],
    chart: {
      type: "gauge",
      label,
      value,
      row: figure.row,
      number,
      low,
      high,
      ranges,
      current: current < 0 ? undefined : current,
      goal:
        first === undefined || goalNumber === undefined || goalText === null
          ? undefined
          : { label: goalLabel(first.spec, result), number: goalNumber, text: goalText },
      color: color ?? 1,
      format,
      part: { result, rows: [0], places: [], column, label },
    },
  };
}
