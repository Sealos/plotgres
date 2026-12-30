import { isNumeric, isTemporal, type ResultSet } from "../results/resultSet";
import { momentOf } from "../results/timeline";
import type { ColorSlot } from "./colors";
import { combineValues, compareNumbers, decimalsOf } from "./decimal";
import { writeStart } from "./figureRow";
import { categoryLabels, type Format, shortDateNotes } from "./format";
import type { Located, PreparedChart, SeriesChart } from "./model";
import { periodOf } from "./periods";

type Way = "up" | "down" | "total";

/** A bar of a waterfall. Its texts are exact, and its numbers only say where it is drawn. */
export interface WaterfallStep {
  /** Undefined without a bar: the step has no value or is zero. */
  way: Way | undefined;
  /** Where the bar begins and ends. */
  from: number;
  to: number;
  /** The change with its sign: "+1,200". Undefined for the total, and for a step without a number: NULL, NaN or Infinity. */
  change: string | undefined;
  /** The sum of all steps up to this one. */
  after: string;
  isTotal: boolean;
}

/** All types of colour vision can tell these apart, and none of them is a status colour: up is not always good. */
export const waterfallColors: Record<Way, ColorSlot> = { up: 1, down: 3, total: 4 };
const ways = [
  ["up", "Up"],
  ["down", "Down"],
  ["total", "Total"],
] as const;

/** The legend. If all steps go the same way, it would add nothing, so it is empty. */
export function waterfallLegend(
  steps: readonly WaterfallStep[],
): readonly { way: Way; name: string; color: ColorSlot }[] {
  const found = new Set(steps.map(({ way }) => way));
  return found.has("up") && found.has("down")
    ? ways.filter(([way]) => found.has(way)).map(([way, name]) => ({ way, name, color: waterfallColors[way] }))
    : [];
}

/** About how many pixels each step has. The vertical axis takes the rest. */
export const bandOf = (steps: readonly WaterfallStep[], width: number) => (width - 70) / steps.length;
/** Whether there is room for the stripes of the bars that go down. In narrow ones they would turn into noise. */
export const areStriped = (steps: readonly WaterfallStep[], width: number) => bandOf(steps, width) >= 9;

const plural = (n: number, one: string, many: string) => `${n.toLocaleString("en")} ${n === 1 ? one : many}`;

/** The same limits as in model.ts. */
const [largestPosition, manySteps] = [1e300, 2000];
/** Each step keeps its running total as a text, so a single number with many digits would fill the memory. internal/reports reads no longer ones either. */
const mostDigits = 1000;
const fits = (text: string) => text.length <= mostDigits && Math.abs(Number(text)) <= largestPosition;

function signed(text: string, format: Format): string {
  const written = format.number(text);
  return compareNumbers(text, "0") > 0 && written !== format.number("0") ? `+${written}` : written;
}

/** The steps stay in the order of the rows, because only the question knows which one comes first. */
export function prepareWaterfall(
  result: ResultSet,
  { spec, x, series: [{ column, label }], format: chosen }: Located,
): PreparedChart {
  const count = result.rowCount;
  const rows = Array.from({ length: count }, (_, row) => row);
  const texts = rows.map((row) => result.value(row, x.column));
  const xColumn = result.columns[x.column];
  const period = xColumn && periodOf(xColumn, texts);
  const format = chosen.forPeriod(period);
  const names = categoryLabels(texts, x.type, format);

  let sum = "0";
  let missing = 0;
  const steps: WaterfallStep[] = [];
  for (const row of rows) {
    const text = result.value(row, column);
    const from = Number(sum);
    if (text === null || decimalsOf(text) === undefined) {
      missing += 1;
      steps.push({ way: undefined, from, to: from, change: undefined, after: format.number(sum), isTotal: false });
      continue;
    }
    sum = combineValues([sum, text], "sum") ?? sum;
    if (!fits(text) || !fits(sum)) {
      return { state: "incompatible", reason: "The values are too large to draw." };
    }
    const direction = compareNumbers(text, "0");
    steps.push({
      way: direction === 0 ? undefined : direction > 0 ? "up" : "down",
      from,
      to: Number(sum),
      change: signed(text, format),
      after: format.number(sum),
      isTotal: false,
    });
  }
  if (missing === count) {
    return { state: "incompatible", reason: "None of the steps has a value." };
  }
  const wantsTotal = spec.totals !== false;
  // Otherwise the sum of some rows would pass for the sum of all.
  const hasTotal = wantsTotal && !result.truncated && (result.limited !== true || result.singleRow === true);
  if (hasTotal) {
    const to = Number(sum);
    steps.push({
      way: to === 0 ? undefined : "total",
      from: 0,
      to,
      change: undefined,
      after: format.number(sum),
      isTotal: true,
    });
  }

  const xText = (index: number) => names[index] ?? "Total";
  const moment = momentOf(result);
  const goingOn =
    period === undefined || result.truncated
      ? -1
      : texts.findIndex((text) => text !== null && moment.isGoingOn(text, period));
  const chart: SeriesChart = {
    type: "bar",
    waterfall: steps,
    stacked: false,
    goingOn: goingOn < 0 ? undefined : goingOn,
    periodText: (index) => writeStart(texts[index] ?? "", period),
    latest: undefined,
    summarizeFor: undefined,
    xAxis: "category",
    xLabel: x.name,
    x: steps.map((_, index) => xText(index)),
    keepWhole: isTemporal(x.type) || isNumeric(x.type),
    areDays: false,
    // The total has no date, so this is no time axis.
    dates: undefined,
    overTime: false,
    xText,
    series: [
      {
        key: "steps",
        label,
        color: waterfallColors.up,
        isDense: false,
        form: "bar",
        overBars: false,
        stacks: false,
        right: false,
        format,
        numbers: steps.map(({ to }) => to),
        valueAt: (index) => (index < count ? result.value(index, column) : sum),
      },
    ],
    rows,
    partAt: (index) =>
      index < count ? { result, rows: [index], places: [x.column], column, label: xText(index) } : undefined,
    labels: true,
    goals: [],
    legend: spec.legend !== false,
    titles: { x: "", y: "", right: "" },
    limits: { min: undefined, max: undefined },
    format,
  };
  const hints = shortDateNotes(texts, x.type, format);
  return {
    state: "ready",
    notes: [
      ...(spec.series.length > 1 ? [`A waterfall chart shows one column, here "${label}".`] : []),
      ...(missing > 0 ? [`${plural(missing, "step without a value is", "steps without a value are")} not shown.`] : []),
      ...(wantsTotal && !hasTotal ? ["The total is left out because some rows may be missing."] : []),
      ...(count > manySteps
        ? [`${plural(count, "step is", "steps are")} too many to tell apart. Try summarizing them in the question.`]
        : []),
    ],
    ...(hints.length === 0 ? {} : { hints }),
    chart,
  };
}

/** "Refunds: -200, running total 800" */
export const describeStep = ({ change, after, isTotal }: WaterfallStep, name: string) =>
  isTotal ? `${name}: ${after}` : `${name}: ${change ?? "no value"}, running total ${after}`;

/** With more steps than this, the description only counts them. The arrow keys still go through each one. */
const mostDescribed = 20;

export function describeWaterfall(
  { xLabel, xText, series: [series] }: SeriesChart,
  steps: readonly WaterfallStep[],
): string {
  const count = steps.filter(({ isTotal }) => !isTotal).length;
  const start = `Waterfall chart of ${series?.label ?? ""} by ${xLabel}, with ${plural(count, "step", "steps")}`;
  if (count > mostDescribed) {
    const of = (wanted: Way) => steps.filter(({ way }) => way === wanted).length.toLocaleString("en");
    return `${start}: ${of("up")} up and ${of("down")} down, ending at ${steps.at(-1)?.after ?? ""}.`;
  }
  return `${start}. ${steps.map((step, index) => describeStep(step, xText(index))).join(". ")}.`;
}
