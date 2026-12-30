import { headingOf, isNumeric, type ResultColumn, type ResultSet, type Value } from "../results/resultSet";
import type { Format, FormatSpec } from "./format";
import { kindOf, mostGoals } from "./kinds";
import type { ColumnReference, ChartSpec, SeriesChart } from "./model";

/** A line across the chart, such as a target or a limit. It has either a number or a column with one for each place. */
export interface GoalSpec {
  label?: string;
  value?: number;
  column?: ColumnReference;
  /** Whether it belongs to the right axis. */
  rightAxis?: boolean;
}

/** The axis on the right, which is there if a series uses it. */
export interface RightAxisSpec {
  title?: string;
  format?: FormatSpec;
}

export interface Goal {
  key: string;
  label: string;
  /** For each position of the chart. */
  numbers: readonly (number | null)[];
  valueAt: (index: number) => Value | undefined;
  /** The text of the number if it is the same everywhere. */
  constant: string | undefined;
  right: boolean;
  format: Format;
}

/** One that has no number and no column yet is not drawn, and not saved. */
export const isWholeGoal = ({ value, column }: GoalSpec) => value !== undefined || column !== undefined;

/**
 * What the series of a chart are in the end: a line among bars, or on the right axis. The rules are those of checkAxes on the server.
 * Only those that are drawn decide, because a visitor of a public link gets no others.
 */
export function placeSeries(
  { type, group }: Pick<ChartSpec, "type" | "group">,
  series: readonly { asLine?: boolean; rightAxis?: boolean }[],
) {
  const kind = kindOf(type);
  const placed = series.map((item) => {
    // One alone is drawn as its chart is, because it has no control for that.
    const asLine = kind.lines && group === undefined && series.length > 1 && item.asLine === true;
    return {
      asLine,
      right: kind.secondAxis && group === undefined && item.rightAxis === true && (asLine || !kind.lines),
    };
  });
  // Without anything on the left, the axis on the right is the only one.
  return placed.slice(0, kind.series).every(({ right }) => right)
    ? placed.map(({ asLine }) => ({ asLine, right: false }))
    : placed;
}

/** Whether numbers on both axes are written with the same unit, so that one axis could compare them. */
export function haveSameUnits(left: FormatSpec = {}, right: FormatSpec = {}): boolean {
  return (
    (left.prefix ?? "") === (right.prefix ?? "") &&
    (left.suffix ?? "") === (right.suffix ?? "") &&
    (left.numbers === "percent") === (right.numbers === "percent")
  );
}

/** The columns that withGoals made, by those of the result and the names of the goals. */
const extended = new WeakMap<readonly ResultColumn[], Map<string, readonly ResultColumn[]>>();

/**
 * The result with a column for each goal that is a number, because a table has no other place for them. The snapshots of
 * a result get the same columns, because a table starts anew with others.
 */
export function withGoals(result: ResultSet, { type, goals = [] }: Pick<ChartSpec, "type" | "goals">): ResultSet {
  const fixed = goals.slice(0, mostGoals(type)).filter(({ value }) => value !== undefined);
  if (fixed.length === 0) {
    return result;
  }
  const { length } = result.columns;
  const labels = fixed.map(({ label = "" }) => (label === "" ? "Goal" : label));
  const key = JSON.stringify(labels);
  const known = extended.get(result.columns) ?? new Map<string, readonly ResultColumn[]>();
  extended.set(result.columns, known);
  const columns =
    known.get(key) ??
    labels.reduce<readonly ResultColumn[]>((all, title) => {
      // The settings of the table go by the name, so those of a column must not be for a goal that is called the same.
      let name = title;
      while (all.some((column) => column.name === name)) {
        name += " (goal)";
      }
      return [...all, { name, title, type: "numeric" }];
    }, result.columns);
  known.set(key, columns);
  return {
    ...result,
    columns,
    value: (row, column) => (column < length ? result.value(row, column) : String(fixed[column - length]?.value)),
  };
}

export const goalLabel = ({ label = "", column }: GoalSpec, { columns }: Pick<ResultSet, "columns">) => {
  const found = typeof column === "number" ? columns[column] : columns.find(({ name }) => name === column);
  return label !== "" ? label : found === undefined ? "Goal" : headingOf(found);
};

/** The column of a goal that has no numbers, if there is one. */
export const textualGoal = (
  goals: readonly { column: number | undefined }[],
  { columns }: Pick<ResultSet, "columns">,
) =>
  goals
    .flatMap(({ column }) => (column === undefined ? [] : [columns[column]]))
    .find((column) => column !== undefined && !isNumeric(column.type));

const roundSteps = [1, 2, 2.5, 5, 10];

/** The smallest round number that is not less. Between whole numbers, there is none in halves. */
function roundStep(least: number, whole: boolean): number {
  if (least <= 0) {
    return 1;
  }
  const power = 10 ** Math.floor(Math.log10(least));
  const step = roundSteps
    .map((factor) => factor * power)
    .find((candidate) => candidate >= least * (1 - 1e-9) && (!whole || Number.isInteger(candidate)));
  return step ?? Math.max(10 * power, 1);
}

export interface Ticks {
  min: number;
  max: number;
  interval: number;
}

/** Without the rest that 3 * 0.1 has, or 0.3 / 0.1. A tick that is outside of its axis by so little would not be drawn. */
const withoutRest = (number: number) => Number(number.toPrecision(12));

/**
 * The multiples of the step between the ends. ECharts would begin at an end that a person fixed, wherever that is, and
 * then no tick would be at zero, and none at the same height as a round number on the other axis.
 */
export function placesOf({ min, max, interval }: Ticks): number[] {
  const [first, last] = [Math.ceil(min / interval - 1e-9), Math.floor(max / interval + 1e-9)];
  // Zero has no sign.
  return Array.from({ length: last - first + 1 }, (_, index) => withoutRest((first + index) * interval) + 0);
}

/**
 * Whether a line keeps at least half of the height if its axis starts at zero. Then it does, because an axis that is cut makes
 * a change look larger. isNearZero in internal/pictures/axes.go is the same.
 */
export function isNearZero(numbers: readonly number[]): boolean {
  let [least, largest] = [Infinity, -Infinity];
  for (const number of numbers) {
    least = Math.min(least, number);
    largest = Math.max(largest, number);
  }
  return (least >= 0 && least <= largest / 2) || (largest <= 0 && largest >= least / 2);
}

/** What an axis has to show. Zero is always a part of it. */
const rangeOf = (numbers: readonly number[]) => ({
  min: numbers.reduce((least, number) => Math.min(least, number), 0),
  max: numbers.reduce((largest, number) => Math.max(largest, number), 0),
  whole: numbers.every(Number.isInteger),
});

/**
 * Ends and ticks for axes that stand beside each other. All of them have zero, at the same height, and as many ticks, so
 * that the lines behind the chart belong to each. Otherwise a chart could show any two series as
 * close or as far apart as somebody wants. `numbers` are what each has to show, and `most` is about how many ticks fit.
 */
export function alignedTicks(axes: readonly (readonly number[])[], most: number): Ticks[] {
  const ranges = axes.map(rangeOf);
  let best: { ticks: Ticks[]; waste: number } | undefined;
  for (let count = Math.max(most, 2); count >= Math.max(most - 2, 2); count--) {
    for (let below = 0; below <= count; below++) {
      const above = count - below;
      if (
        ranges.some(({ min, max }) => (min < 0 && below === 0) || (max > 0 && above === 0)) ||
        (below > 0 && ranges.every(({ min }) => min === 0))
      ) {
        continue;
      }
      const ticks = ranges.map(({ min, max, whole }) => {
        const interval = roundStep(Math.max(above === 0 ? 0 : max / above, below === 0 ? 0 : -min / below), whole);
        return { min: below === 0 ? 0 : -below * interval, max: above * interval, interval };
      });
      // How much of the height stays empty. All zeros need nothing.
      const waste = ticks.reduce(
        (sum, { interval }, index) =>
          sum + (interval * count) / ((ranges[index]?.max ?? 0) - (ranges[index]?.min ?? 0) || interval * count),
        0,
      );
      if (best === undefined || waste < best.waste - 1e-9) {
        best = { ticks, waste };
      }
    }
  }
  return best?.ticks ?? ranges.map(() => ({ min: 0, max: 1, interval: 1 }));
}

/**
 * The same if a person fixed an end of the left axis. The right one follows it, with zero and the ticks at the same
 * heights. Undefined if that is not possible: zero is not between the ends, or they leave less than a tick for what the
 * right axis has on one side of zero.
 */
export function ticksBeside(
  limits: SeriesChart["limits"],
  left: readonly number[],
  right: readonly number[],
  most: number,
): [left: Ticks, right: Ticks] | undefined {
  const [own, other] = [rangeOf(left), rangeOf(right)];
  const [least, largest] = [limits.min ?? own.min, limits.max ?? own.max];
  if (least > 0 || largest < 0 || least >= largest) {
    return undefined;
  }
  const interval = roundStep(
    (largest - least) / Math.max(most, 2),
    own.whole && Number.isInteger(least) && Number.isInteger(largest),
  );
  // An end that nobody fixed is at a tick, and leaves room for the right axis.
  const steps = (size: number, isNeeded: boolean) => Math.max(Math.ceil(size / interval - 1e-9), isNeeded ? 1 : 0);
  const below = limits.min === undefined ? steps(-least, other.min < 0) : withoutRest(-least / interval);
  const above = limits.max === undefined ? steps(largest, other.max > 0) : withoutRest(largest / interval);
  if ((other.min < 0 && below < 1) || (other.max > 0 && above < 1)) {
    return undefined;
  }
  const beside = roundStep(
    Math.max(below === 0 ? 0 : -other.min / below, above === 0 ? 0 : other.max / above),
    other.whole,
  );
  return [
    { min: limits.min ?? 0 - below * interval, max: limits.max ?? above * interval, interval },
    { min: 0 - below * beside, max: above * beside, interval: beside },
  ];
}

/** The names of the axes. With two of them, each has one: without a title, those of its series. */
export function axisTitles(
  series: readonly { label: string; right: boolean }[],
  left: string,
  right: string,
): { y: string; right: string } {
  const namesOf = (isRight: boolean) =>
    series
      .filter((item) => item.right === isRight)
      .map(({ label }) => label)
      .join(", ");
  return series.some((item) => item.right)
    ? { y: left === "" ? namesOf(false) : left, right: right === "" ? namesOf(true) : right }
    : { y: left, right: "" };
}

/** What a goal is, for people who cannot see it. */
export function describeGoals(goals: readonly Goal[]): string {
  return goals
    .map(({ label, constant, format, numbers, valueAt }) => {
      if (constant !== undefined) {
        return ` ${label}: ${format.number(constant)}.`;
      }
      const present = numbers.flatMap((number, index) =>
        number === null ? [] : [{ number, text: valueAt(index) ?? "" }],
      );
      const [first] = present;
      if (first === undefined) {
        return "";
      }
      const ends = present.reduce(
        ({ least, most }, item) => ({
          least: item.number < least.number ? item : least,
          most: item.number > most.number ? item : most,
        }),
        { least: first, most: first },
      );
      return ` ${label}: from ${format.number(ends.least.text)} to ${format.number(ends.most.text)}.`;
    })
    .join("");
}

/** Whether something in this chart is not what its kind says, so that the legend has to show how each series is drawn. */
export const isMixed = ({ series }: Pick<SeriesChart, "series">) =>
  series.some(({ right, overBars }) => right || overBars);

/** Lines on the right are dotted if there are lines on the left too, so that nobody needs colours to tell them apart. */
export const isDotted = ({ series }: Pick<SeriesChart, "series">, item: SeriesChart["series"][number]) =>
  item.right && series.some((other) => !other.right && other.form !== "bar");
