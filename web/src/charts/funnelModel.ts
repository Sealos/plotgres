import type { ResultSet, Value } from "../results/resultSet";
import type { ColorSlot } from "./colors";
import { shareOf } from "./decimal";
import { browserLanguage, categoryLabels, type Format } from "./format";
import type { Located, PreparedChart } from "./model";
import type { ChartPart } from "./part";

/** How many are left after each step. */
export interface FunnelChart {
  type: "funnel";
  /** What is counted. */
  label: string;
  steps: readonly FunnelStep[];
  color: ColorSlot;
  format: Format;
}

export interface FunnelStep {
  label: string;
  value: Value;
  /** From 0 to 1, of the largest step. */
  size: number;
  /** In percent, as people read it. Undefined for the first step, and where there is nothing to compare with. */
  ofFirst: string | undefined;
  ofBefore: string | undefined;
  part: ChartPart;
}

/** Nobody reads more steps one by one, and each of them is an element of the page. */
export const mostSteps = 100;

/** A part of a whole. A few are not nobody, and nearly all are not all. */
export function writeShare(part: Value | undefined, whole: Value | undefined): string | undefined {
  const share =
    part === null || part === undefined || whole === null || whole === undefined
      ? undefined
      : Number(shareOf(part, whole));
  if (share === undefined || !Number.isFinite(share)) {
    return undefined;
  }
  const percent = new Intl.NumberFormat(browserLanguage(), { style: "percent", maximumFractionDigits: 1 });
  return share > 0 && share < 0.001
    ? `< ${percent.format(0.001)}`
    : share > 0.999 && share < 1
      ? `> ${percent.format(0.999)}`
      : percent.format(share);
}

/** The steps are in the order of the rows: only the question knows which one comes first. */
export function prepareFunnel(
  result: ResultSet,
  { spec, x, series: [{ column, label, color }], format }: Located,
): PreparedChart {
  const rows = Array.from({ length: Math.min(result.rowCount, mostSteps) }, (_, row) => row);
  const values = rows.map((row) => result.value(row, column));
  const numbers = values.map((value) => (value === null ? Number.NaN : Number(value)));
  if (numbers.some((number) => number < 0)) {
    return {
      state: "incompatible",
      reason: `A funnel counts what is left, and "${label}" has values below zero. A bar chart can show them.`,
    };
  }
  const isKnown = (number: number) => Number.isFinite(number);
  const largest = numbers.filter(isKnown).reduce((most, number) => Math.max(most, number), 0);
  if (!numbers.some(isKnown)) {
    return { state: "incompatible", reason: "Every value to draw is NULL or not a finite number." };
  }
  const names = categoryLabels(
    rows.map((row) => result.value(row, x.column)),
    x.type,
    format.forPeriod(x.period),
  );
  const unknown = numbers.filter((number) => !isKnown(number)).length;
  const grows = numbers.some((number, step) => step > 0 && number > (numbers[step - 1] ?? Infinity));
  return {
    state: "ready",
    notes: [
      ...(spec.series.length > 1 ? [`A funnel shows one number. This one is "${label}".`] : []),
      ...(result.rowCount > mostSteps
        ? [
            `Showing the first ${String(mostSteps)} of ${result.rowCount.toLocaleString("en")} steps. The table has them all.`,
          ]
        : []),
      ...(unknown > 0
        ? [
            `${unknown === 1 ? "1 step has" : `${String(unknown)} steps have`} no number, so it is unknown how many are left there.`,
          ]
        : []),
      ...(grows
        ? [
            "A step has more than the one before it. The steps are in the order of the rows, so sort the question if that is wrong.",
          ]
        : []),
    ],
    chart: {
      type: "funnel",
      label,
      color: color ?? 1,
      format,
      steps: rows.map((row) => ({
        label: names[row] ?? "",
        value: values[row] ?? null,
        size: largest > 0 && isKnown(numbers[row] ?? Number.NaN) ? (numbers[row] ?? 0) / largest : 0,
        ofFirst: row === 0 ? undefined : writeShare(values[row], values[0]),
        ofBefore: row === 0 ? undefined : writeShare(values[row], values[row - 1]),
        part: { result, rows: [row], places: [x.column], column, label: names[row] ?? "" },
      })),
    },
  };
}
