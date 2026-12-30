import {
  headingOf,
  isNumeric,
  isTemporal,
  type Period,
  type ResultColumn,
  type ResultSet,
  type Value,
} from "../results/resultSet";
import { latestRow, momentOf } from "../results/timeline";
import {
  axisTitles,
  describeGoals,
  type Goal,
  goalLabel,
  type GoalSpec,
  isWholeGoal,
  placeSeries,
  type RightAxisSpec,
  textualGoal,
} from "./axes";
import { assignColors, type ColorSlot, colorSlots, colorsInOrder } from "./colors";
import { averageDigits, combineOf, type Combine, combineValues, compareNumbers, decimalsOf } from "./decimal";
import {
  areDays,
  browserLanguage,
  categoryLabels,
  createFormat,
  type Format,
  type FormatSpec,
  nullLabel,
  parseTime,
  shortDateNotes,
} from "./format";
import { type AxisDates, axisDates } from "./events";
import { type FigureRow, figureOf, notOver, writeStart } from "./figureRow";
import { type FunnelChart, prepareFunnel } from "./funnelModel";
import { type GaugeChart, prepareGauge, type RangeSpec } from "./gaugeModel";
import { type ChartType, kindOf, moreLevels, mostGoals } from "./kinds";
import { type MapChart, prepareMap } from "./mapModel";
import type { Countries } from "./countries";
import type { ChartPart } from "./part";
import { missingPeriods, periodOf, periodToSummarize } from "./periods";
import { type BoxPlot, prepareBoxes } from "./boxModel";
import { prepareHistogram } from "./histogramModel";
import { prepareSankey, type SankeyChart } from "./sankeyModel";
import { prepareTree, type TreeChart } from "./treeModel";
import { fitsCohorts, hasCohorts, prepareCohorts, whyNotCohorts } from "./cohorts";
import { describeWaterfall, prepareWaterfall, type WaterfallStep } from "./waterfallModel";
import { type Cells, crossTable, type Heading, inOrder, nameOf, sharedCells } from "./table";

export type { ChartType } from "./kinds";

/**
 * A result column by name, as in a saved question, or by position, counted from 0.
 * Only a position can tell columns with the same name apart.
 */
export type ColumnReference = string | number;

export interface SeriesSpec {
  /** The result column with the values. */
  column: ColumnReference;
  label?: string;
  color?: ColorSlot;
  /** Draws it as a line over the bars of the others. */
  asLine?: boolean;
  /** Gives it the axis on the right, for another unit. */
  rightAxis?: boolean;
}

export interface ChartSpec {
  type: ChartType;
  /**
   * The result column with the positions, the names of the slices, the rows of a pivot table or
   * the places of a map. A KPI card has no use for it, nor a map with a latitude.
   */
  x: ColumnReference;
  /** Splits the values into a series, or a column of a pivot table, for each value of this column. */
  group?: ColumnReference;
  /** The rings of a sunburst after `x` and `group`. */
  levels?: readonly ColumnReference[];
  /** What a KPI card compares its value with. */
  compare?: ColumnReference;
  /** Those of a map that has no column with whole places. */
  latitude?: ColumnReference;
  longitude?: ColumnReference;
  /** How large the points of a map are, and how wide its lines. */
  size?: ColumnReference;
  /** Of a map, what people read of a place. */
  series: readonly SeriesSpec[];
  /** Areas and bars only. */
  stacked?: boolean;
  /** What becomes of several rows for one place, if there are groups. See combineOf. */
  combine?: Combine;
  /** Those of a pivot table, or the bar at the end of a waterfall. Shown unless it is false. */
  totals?: boolean;
  /** Shown unless it is false. */
  legend?: boolean;
  /** Writes the values beside their marks. */
  labels?: boolean;
  xTitle?: string;
  yTitle?: string;
  yMin?: number;
  yMax?: number;
  format?: FormatSpec;
  goals?: readonly GoalSpec[];
  /** The parts of a gauge, which goes from yMin to yMax. */
  ranges?: readonly RangeSpec[];
  right?: RightAxisSpec;
  /** Colours the cells of a pivot table by their value. */
  shading?: boolean;
  /** Shown on a chart over time unless it is false. */
  events?: boolean;
}

/** Whether only the first of its series is shown. */
export const hasOneSeries = ({ type, group }: Pick<ChartSpec, "type" | "group">) =>
  kindOf(type).series === 1 || (kindOf(type).axes && group !== undefined);

export interface Series {
  /** Stays the same when the result is refreshed. */
  key: string;
  label: string;
  color: ColorSlot | "other";
  /** Numbers place the marks. Everything that is written uses `valueAt`. */
  numbers: readonly (number | null)[];
  /** Whether a line through every point would be a solid block. See averagedSeries. */
  isDense: boolean;
  /** PostgreSQL's text, or an exact sum of it. Undefined if there is no row for this position. */
  valueAt: (index: number) => Value | undefined;
  /** How it is drawn, which can differ from the type of its chart. */
  form: SeriesChart["type"];
  /** Whether it is a line over the bars of others. */
  overBars: boolean;
  /** Whether it adds to the series below it. */
  stacks: boolean;
  /** Whether it belongs to the axis on the right. */
  right: boolean;
  format: Format;
}

export interface Slice {
  /** Stays the same when the result is refreshed, unlike the rank of the slice. */
  key: string;
  label: string;
  value: number;
  /** PostgreSQL's text, or the exact sum in "Other". */
  text: string;
  color: ColorSlot | "other";
  part: ChartPart;
}

export interface SeriesChart {
  type: "line" | "area" | "bar" | "scatter";
  /** There if each bar begins where the one before ended. The numbers of the only series are then where the bars end. */
  waterfall?: readonly WaterfallStep[];
  /** There if the bars are groups of equal width, which touch each other: where the first one starts and the last one ends, and how the border before a group is written. */
  joined?: { from: number; to: number; edge: (index: number) => string };
  stacked: boolean;
  xAxis: "category" | "time" | "number";
  xLabel: string;
  x: readonly (number | string)[];
  /** Whether the names of the positions are wrong if a part of them is missing, as those of dates and numbers. */
  keepWhole: boolean;
  /** There if the positions are dates or times. */
  dates: AxisDates | undefined;
  /** Whether each position is later than the one before, so that a change between them says something. */
  overTime: boolean;
  /** Whether the positions are dates, or times that are all midnight. */
  areDays: boolean;
  /** The position as text, for tooltips. */
  xText: (index: number) => string;
  series: readonly Series[];
  /** The first row of the result behind each position. */
  rows: readonly number[];
  /** What a series has at a position, by its place in `series`. Undefined if there is no row. */
  partAt: (index: number, series: number) => ChartPart | undefined;
  /** The position of the period that was not over when the query ran, if there is one. */
  goingOn: number | undefined;
  /** Names the period that begins at a position, also one that only the dates of SQL tell: "Dec 2026" and not its first day. */
  periodText: (index: number) => string;
  /** The position of the latest date up to now, or undefined if nobody can say which one it is. */
  latest: number | undefined;
  /** For which period the values could be summarized to have fewer points. */
  summarizeFor: Period | undefined;
  labels: boolean;
  goals: readonly Goal[];
  /** Whether a legend names the series, as far as there are several. */
  legend: boolean;
  /** That of `right` is empty without an axis there. */
  titles: { x: string; y: string; right: string };
  limits: { min: number | undefined; max: number | undefined };
  format: Format;
}

export interface PieChart {
  type: "pie";
  slices: readonly Slice[];
  labels: boolean;
  format: Format;
}

/** A single number. */
export interface KpiCard {
  type: "kpi";
  label: string;
  value: Value;
  /** Undefined if there is only one row. */
  row?: FigureRow | undefined;
  compare: { label: string; before: Value } | undefined;
  format: Format;
  part: ChartPart;
}

export interface PivotTable {
  type: "pivot";
  rowLabel: string;
  /** Undefined without groups. Then there is a single column, without a label. */
  columnLabel: string | undefined;
  rows: readonly Heading[];
  columns: readonly Heading[];
  /** The names of the values. Each column has all of them. */
  values: readonly string[];
  /** Undefined if no row of the result belongs there. */
  cell: (row: Heading, column: Heading, value: number) => Value | undefined;
  /** How a number is written, if not as `format` does. */
  write?: (text: string) => string;
  partAt: (row: Heading, column: Heading, value: number) => ChartPart | undefined;
  /** How far a value is from the least to the most of its column, from 0 to 1, or from zero if some are below it. Undefined without shading. */
  shade:
    | ((
        text: Value | undefined,
        value: number,
        row: Heading,
        column: Heading,
      ) => { share: number; isBelow: boolean } | undefined)
    | undefined;
  /** Why a cell counts less than the others, if it does. It is drawn pale. */
  pale?: (row: Heading, column: Heading) => string | undefined;
  /** A column right after the headings of the rows, already written, that is no part of the numbers. */
  beside?: { label: string; ofRow: (row: Heading) => string; total: string };
  /** Undefined if they would be missing something, or are not wanted. Without `ofRow`, only the columns have some. */
  totals:
    | {
        label: string;
        ofRow?: (row: Heading, value: number) => Value;
        ofColumn: (column: Heading, value: number) => Value | undefined;
        ofAll?: (value: number) => Value;
      }
    | undefined;
  format: Format;
}

/** What is drawn on a canvas. The others are HTML. */
export type Drawing = SeriesChart | PieChart;

const drawings: readonly string[] = ["line", "area", "bar", "scatter", "pie"] satisfies readonly Drawing["type"][];
export const isDrawing = (chart: { type: string } | undefined): chart is Drawing =>
  chart !== undefined && drawings.includes(chart.type);

export type PreparedChart =
  | { state: "empty" }
  /** Until every row is here, because sums of some of them would look like those of all. */
  | { state: "waiting" }
  /** Until the countries are here, which are loaded only for a map that shows them. */
  | { state: "loading" }
  | { state: "incompatible"; reason: string; unplaced?: readonly string[] }
  /**
   * `unplaced` are the names that fit no country, besides those in the notes. Notes change how a number is read. Hints only
   * describe the drawing, so they are for whoever makes the chart.
   */
  | {
      state: "ready";
      unplaced?: readonly string[];
      chart: Drawing | KpiCard | PivotTable | MapChart | FunnelChart | GaugeChart | BoxPlot | SankeyChart | TreeChart;
      notes: readonly string[];
      hints?: readonly string[];
      advice?: Advice;
    };

/** What is wrong with the choice of columns, and what probably makes it right. */
export interface Advice {
  text: string;
  /** Columns by which the values can be grouped, so that each point has one row. */
  groups: readonly { name: string; heading: string }[];
}

const plural = (n: number, one: string, many: string) => (n === 1 ? `1 ${one}` : `${n.toLocaleString("en")} ${many}`);

/** Larger numbers have no position. Below it, sums of them are far from what JavaScript takes for infinity. */
const largestPosition = 1e300;

/** Approximate, for positions only. PostgreSQL's NaN and Infinity have none. */
function toNumber(text: string | null): number | null {
  if (text === null || text === "") {
    return null;
  }
  const number = Number(text);
  return Math.abs(number) <= largestPosition ? number : null;
}

/**
 * The positions of points in order, made to never go back. A clock shows one hour twice when daylight
 * saving time ends. The second time, points stay where the first ended until the clock
 * has caught up, each a millisecond further because stacks are added up by position.
 */
function withoutGoingBack(sorted: readonly { position: number; order: number }[]): number[] {
  let last = -Infinity;
  let lastOrder = -Infinity;
  return sorted.map(({ position, order }) => {
    if (order !== lastOrder) {
      last = position > last ? position : last + 1;
      lastOrder = order;
    }
    return last;
  });
}

/** Whether a number of a chart lost digits, so that close values share a position. */
function isInexact(text: string | null): boolean {
  const [, whole, fraction = ""] = /^(-?\d{16,})(?:\.(\d+))?$/.exec(text ?? "") ?? [];
  const number = Number(text);
  // Below this limit only fractions are rounded, by less than anyone could see.
  if (whole === undefined || !Number.isFinite(number) || Math.abs(number) <= Number.MAX_SAFE_INTEGER) {
    return false;
  }
  return BigInt(number) !== BigInt(whole) || /[1-9]/.test(fraction);
}

/** Makes keys unique by counting repetitions: "a", "b", "a" become "a 1", "b 1", "a 2". */
function countedKeys() {
  const seen = new Map<string, number>();
  return (name: string) => {
    const count = (seen.get(name) ?? 0) + 1;
    seen.set(name, count);
    return `${name} ${String(count)}`;
  };
}

interface LocatedColumn {
  column: number;
  /** For people. */
  name: string;
  type: string;
  period?: Period | undefined;
}

/** A chart whose columns were found in the result. */
export interface Located {
  spec: ChartSpec;
  format: Format;
  /** The colours that names had before. */
  known: Map<string, ColorSlot>;
  x: LocatedColumn;
  group: LocatedColumn | undefined;
  /** Those after the group. */
  levels: readonly LocatedColumn[];
  compare: LocatedColumn | undefined;
  /** Those that are shown. */
  series: readonly [LocatedSeries, ...LocatedSeries[]];
  goals: readonly { spec: GoalSpec; column: number | undefined }[];
}

interface LocatedSeries {
  column: number;
  label: string;
  color: ColorSlot | undefined;
  asLine: boolean;
  right: boolean;
}

const incompatible = (reason: string): PreparedChart => ({ state: "incompatible", reason });

const namesakes = ({ columns }: ResultSet, name: string) => columns.filter((column) => column.name === name).length;

/** Says which of these columns the result does not have, or has more than once. */
function missingColumn(result: ResultSet, references: readonly (ColumnReference | undefined)[]): string | undefined {
  for (const reference of references) {
    if (reference === undefined) {
      continue;
    }
    const matches = typeof reference === "number" ? (result.columns[reference] ? 1 : 0) : namesakes(result, reference);
    if (matches === 0) {
      const what = typeof reference === "number" ? `column ${String(reference + 1)}` : `column named "${reference}"`;
      return `The result has no ${what}. Choose another one.`;
    }
    if (matches > 1) {
      return `The result has ${String(matches)} columns named "${String(reference)}". Give them different names with AS.`;
    }
  }
  return undefined;
}

function locateColumn(result: ResultSet, reference: ColumnReference): LocatedColumn {
  const column = typeof reference === "number" ? reference : result.columns.findIndex(({ name }) => name === reference);
  const { name = "", type = "", title, period } = result.columns[column] ?? {};
  return {
    column,
    name: namesakes(result, name) > 1 ? `${name} (column ${String(column + 1)})` : (title ?? name),
    type,
    period,
  };
}

/** The part of prepareChart for a map, whose series can be of any type. */
function prepareMapChart(result: ResultSet, spec: ChartSpec, known: Map<string, ColorSlot>): PreparedChart {
  const { latitude, longitude, group, size, series } = spec;
  const isPair = latitude !== undefined || longitude !== undefined;
  if (
    isPair ? latitude === undefined || longitude === undefined || latitude === "" || longitude === "" : spec.x === ""
  ) {
    return incompatible("Choose the column with the places, or one with the latitude and one with the longitude.");
  }
  const problem = missingColumn(result, [
    ...(isPair ? [latitude, longitude] : [spec.x]),
    group,
    size,
    ...series.map(({ column }) => column),
  ]);
  if (problem !== undefined) {
    return incompatible(problem);
  }
  const optional = (reference: ColumnReference | undefined) =>
    reference === undefined ? undefined : locateColumn(result, reference);
  const pair = [optional(latitude), optional(longitude)] as const;
  const textual = [...pair, optional(size)].find((column) => column !== undefined && !isNumeric(column.type));
  if (textual !== undefined) {
    return incompatible(
      `"${textual.name}" is ${textual.type}, and a map needs numbers there. Cast it to numeric or choose another column.`,
    );
  }
  // Drawing all of them again for each part of the rows would take longer than the query.
  if (result.partial === true) {
    return { state: "waiting" };
  }
  if (result.rowCount === 0) {
    return result.truncated ? incompatible("The first row is too large to be loaded.") : { state: "empty" };
  }
  const prepared = prepareMap(result, {
    place: pair[0] !== undefined && pair[1] !== undefined ? [pair[0], pair[1]] : locateColumn(result, spec.x),
    group: optional(group),
    size: optional(size),
    details: series.map(({ column, label }) => ({
      ...locateColumn(result, column),
      ...(label === undefined ? {} : { name: label }),
    })),
    format: createFormat(spec.format),
    known,
  });
  return "reason" in prepared ? incompatible(prepared.reason) : { state: "ready", ...prepared };
}

/**
 * Decides what can be drawn, and says in words what cannot. `known` has the colours that
 * names had before, see assignColors.
 */
export function prepareChart(
  result: ResultSet,
  spec: ChartSpec,
  known = new Map<string, ColorSlot>(),
  countries?: Countries,
): PreparedChart {
  if (hasCohorts(result) && !fitsCohorts(spec)) {
    return incompatible(whyNotCohorts);
  }
  if (spec.type === "boxplot") {
    return prepareBoxes(result, spec);
  }
  if (spec.type === "histogram") {
    return prepareHistogram(result, spec);
  }
  if (spec.type === "map") {
    return prepareMapChart(result, spec, known);
  }
  const { type } = spec;
  const kind = kindOf(type);
  const x = kind.places === undefined ? undefined : spec.x;
  const group = kind.groups === undefined ? undefined : spec.group;
  const levels = group === undefined ? [] : (spec.levels ?? []).slice(0, moreLevels(type));
  const compare = kind.compares ? spec.compare : undefined;

  if (x === "" || (kind.flows && (group ?? "") === "")) {
    return incompatible(
      kind.flows
        ? "Choose the columns that say where each row starts and where it ends."
        : `Choose a column for the ${(kind.places ?? "").toLowerCase()}.`,
    );
  }
  if (moreLevels(type) > 0 && (group === undefined || group === "")) {
    return incompatible(
      `Choose a column for the ${(kind.groups ?? "").toLowerCase()} too. With a single ring, a pie shows the same.`,
    );
  }
  // A column that is not shown may be missing.
  const shown = spec.series.slice(0, hasOneSeries(spec) ? 1 : kind.series);
  const goals = (spec.goals ?? []).filter(isWholeGoal).slice(0, mostGoals(type));
  if (type === "cohort") {
    return result.partial === true
      ? { state: "waiting" }
      : result.rowCount === 0 && !result.truncated && hasCohorts(result)
        ? { state: "empty" }
        : prepareCohorts(result, String(shown[0]?.column ?? ""), spec.format);
  }
  const problem = missingColumn(result, [
    x,
    group,
    ...levels,
    compare,
    ...shown.map(({ column }) => column),
    ...goals.map(({ column }) => column),
  ]);
  if (problem !== undefined) {
    return incompatible(problem);
  }
  const locate = (reference: ColumnReference) => locateColumn(result, reference);

  const series = shown.map((item) => ({ ...item, ...locate(item.column) }));
  const comparison = compare === undefined ? undefined : locate(compare);
  const textual = [...series, ...(comparison ? [comparison] : [])].find((column) => !isNumeric(column.type));
  if (textual !== undefined) {
    return incompatible(
      `"${textual.name}" is ${textual.type}, and a chart needs numbers. Cast it to numeric or choose another column.`,
    );
  }
  const locatedGoals = goals.map((goal) => ({
    spec: goal,
    column: goal.column === undefined ? undefined : locate(goal.column).column,
  }));
  const noGoal = textualGoal(locatedGoals, result);
  if (noGoal !== undefined) {
    return incompatible(`"${headingOf(noGoal)}" is ${noGoal.type}, and a goal needs numbers. Choose another column.`);
  }
  const places = placeSeries(spec, spec.series);
  const [first, ...others] = series.map(({ column, name, label, color }, index): LocatedSeries => ({
    column,
    label: label ?? name,
    color,
    asLine: false,
    right: false,
    ...places[index],
  }));
  if (first === undefined) {
    return incompatible("Choose at least one column with numbers to draw.");
  }
  if (
    result.partial === true &&
    (type === "pivot" ||
      type === "regions" ||
      type === "pie" ||
      type === "funnel" ||
      type === "treemap" ||
      group !== undefined ||
      result.rowCount === 0)
  ) {
    return { state: "waiting" };
  }
  if (
    result.partial === true &&
    (type === "pivot" ||
      type === "regions" ||
      type === "pie" ||
      type === "funnel" ||
      type === "waterfall" ||
      group !== undefined ||
      result.rowCount === 0)
  ) {
    return { state: "waiting" };
  }
  if (result.rowCount === 0 && result.truncated) {
    return incompatible("The first row is too large to be loaded.");
  }
  if (result.rowCount === 0) {
    return { state: "empty" };
  }

  if (type === "regions") {
    if (countries === undefined) {
      return { state: "loading" };
    }
    const prepared = countries.prepare(result, {
      place: locate(x ?? ""),
      value: { ...first, name: first.label, type: "" },
      combine: combineOf(spec),
      format: spec.format,
    });
    return "reason" in prepared ? { state: "incompatible", ...prepared } : { state: "ready", ...prepared };
  }
  const isAverage = canCombine(spec) && combineOf(spec) === "average";
  const located: Located = {
    spec,
    format: createFormat(spec.format, undefined, isAverage ? mostDecimals(result, series) + averageDigits : undefined),
    known,
    x: x === undefined ? { column: 0, name: "", type: "" } : locate(x),
    group: group === undefined ? undefined : locate(group),
    levels: levels.map(locate),
    compare: comparison,
    series: [first, ...others],
    goals: locatedGoals,
  };
  return prepare[type](result, located);
}

/** How each kind gets from a result to what is drawn. Maps, regions, cohorts, boxes and histograms have functions of their own, because their columns are others. */
const prepare: Record<
  Exclude<ChartType, "map" | "cohort" | "boxplot" | "histogram" | "regions">,
  (result: ResultSet, located: Located) => PreparedChart
> = {
  line: (result, located) => prepareSeries(result, located, "line"),
  area: (result, located) => prepareSeries(result, located, "area"),
  bar: (result, located) => prepareSeries(result, located, "bar"),
  scatter: (result, located) => prepareSeries(result, located, "scatter"),
  pie: preparePie,
  kpi: prepareKpi,
  pivot: preparePivot,
  funnel: prepareFunnel,
  treemap: prepareTree,
  sunburst: prepareTree,
  gauge: prepareGauge,
  sankey: prepareSankey,
  waterfall: prepareWaterfall,
};

/** Whether several rows can end up in one place. */
export const canCombine = ({ type, group }: ChartSpec) => {
  const { combines } = kindOf(type);
  return combines === "always" || (combines === "grouped" && group !== undefined);
};

/** The digits after the point of the value that has the most. */
function mostDecimals(result: ResultSet, series: readonly LocatedColumn[]): number {
  let most = 0;
  for (const { column } of series) {
    for (let row = 0; row < result.rowCount; row++) {
      most = Math.max(most, decimalsOf(result.value(row, column) ?? "") ?? 0);
    }
  }
  return most;
}

const datesOf = (headings: readonly Heading[], column: LocatedColumn, format: Format) =>
  shortDateNotes(
    headings.map(({ value }) => value),
    column.type,
    format.forPeriod(column.period),
  );

function prepareKpi(result: ResultSet, { series: [{ column, label }], compare, format }: Located): PreparedChart {
  const { row, notes } = figureOf(result);
  return {
    state: "ready",
    notes,
    chart: {
      type: "kpi",
      label,
      value: result.value(0, column),
      row,
      compare: compare && { label: compare.name, before: result.value(0, compare.column) },
      format,
      part: { result, rows: [0], places: [], column, label },
    },
  };
}

/** What was done to several rows for one place, in a sentence that starts with how many places there are. */
const combined: Record<Exclude<Combine, "none">, readonly [one: string, many: string]> = {
  sum: ["adds up several rows", "add up several rows"],
  average: ["is the average of several rows", "are averages of several rows"],
  min: ["is the smallest of several rows", "are the smallest of several rows"],
  max: ["is the largest of several rows", "are the largest of several rows"],
};

/** Combines the rows of each cell, or says that this needs a decision. */
function combineCells(
  result: ResultSet,
  cells: Cells,
  { spec, x, group }: Located,
): { reason: string } | { notes: string[]; valueFrom: (rows: readonly number[], column: number) => Value } {
  const how = combineOf(spec);
  const { count, example } = sharedCells(cells);
  if (how === "none" && example !== undefined) {
    const place = group === undefined ? `"${x.name}"` : `"${x.name}" and "${group.name}"`;
    const where = group === undefined ? example.row.label : `${example.row.label} and ${example.column.label}`;
    return {
      reason: `${plural(example.rows, "row has", "rows have")} the same ${place}: ${where}. Choose how to combine rows, or group by ${group === undefined ? "it" : "both"} in the query.`,
    };
  }
  const notes: string[] = [];
  if (how !== "none" && count > 0) {
    notes.push(`${plural(count, "value", "values")} ${combined[how][count === 1 ? 0 : 1]}.`);
  }
  // Also with one row for each: the next one is perhaps only missing.
  if (how !== "none" && result.truncated) {
    notes.push("Rows are missing, so values can be incomplete.");
  }
  return {
    notes,
    valueFrom: (rows: readonly number[], column: number): Value =>
      rows.length === 1
        ? result.value(rows[0] ?? 0, column)
        : combineValues(
            rows.map((row) => result.value(row, column)),
            how,
          ),
  };
}

const totalLabels: Record<Combine, string> = {
  none: "",
  sum: "Total",
  average: "Average",
  min: "Smallest",
  max: "Largest",
};

function preparePivot(result: ResultSet, located: Located): PreparedChart {
  const { spec, x, group, series, format } = located;
  const table = crossTable(result, x.column, group?.column, format);
  const combining = combineCells(result, table.cells, located);
  if ("reason" in combining) {
    return incompatible(combining.reason);
  }
  const { valueFrom, notes } = combining;
  const hints = [
    ...new Set([...datesOf(table.rows, x, format), ...(group ? datesOf(table.columns, group, format) : [])]),
  ];
  const how = combineOf(spec);
  let totals: PivotTable["totals"];
  if (spec.totals !== false && how !== "none") {
    if (result.truncated) {
      notes.push("There are no totals, because rows are missing.");
    } else {
      // From the rows of the result, not from the cells: an average of averages is another number.
      const byColumn = new Map<Heading, number[]>();
      for (const line of table.cells.values()) {
        for (const [column, rows] of line) {
          const all = byColumn.get(column) ?? [];
          byColumn.set(column, all);
          for (const row of rows) {
            all.push(row);
          }
        }
      }
      const columnOf = (value: number) => series[value]?.column ?? 0;
      totals = {
        label: totalLabels[how],
        ofRow: (row, value) => valueFrom([...(table.cells.get(row)?.values() ?? [])].flat(), columnOf(value)),
        ofColumn: (column, value) => valueFrom(byColumn.get(column) ?? [], columnOf(value)),
        ofAll: (value) =>
          valueFrom(
            Array.from({ length: result.rowCount }, (_, row) => row),
            columnOf(value),
          ),
      };
    }
  }
  return {
    state: "ready",
    notes,
    ...(hints.length === 0 ? {} : { hints }),
    chart: {
      type: "pivot",
      rowLabel: x.name,
      columnLabel: group?.name,
      rows: table.rows,
      columns: group === undefined ? table.columns : inOrder(table.columns, group.type),
      values: series.map(({ label }) => label),
      cell: (row, column, value) => {
        const rows = table.cells.get(row)?.get(column);
        return rows && valueFrom(rows, series[value]?.column ?? 0);
      },
      partAt: (row, column, value) => {
        const rows = table.cells.get(row)?.get(column);
        return (
          rows && {
            result,
            rows,
            places: [x.column, ...(group === undefined ? [] : [group.column])],
            column: series[value]?.column ?? 0,
            label: group === undefined ? row.label : `${row.label}, ${column.label}`,
          }
        );
      },
      shade: spec.shading === true ? shadesOf(table.cells, series, valueFrom) : undefined,
      totals,
      format,
    },
  };
}

/** Each value has its own scale, and those of the totals are not in it: they would leave the rest pale. */
function shadesOf(
  cells: Cells,
  series: Located["series"],
  valueFrom: (rows: readonly number[], column: number) => Value,
): PivotTable["shade"] {
  const ranges = series.map(({ column }) => {
    let [min, max] = [Infinity, -Infinity];
    for (const line of cells.values()) {
      for (const rows of line.values()) {
        const number = toNumber(valueFrom(rows, column));
        if (number !== null) {
          [min, max] = [Math.min(min, number), Math.max(max, number)];
        }
      }
    }
    return { min, max };
  });
  return (text, value) => {
    const [number, { min, max } = { min: 0, max: 0 }] = [toNumber(text ?? null), ranges[value]];
    if (number === null) {
      return undefined;
    }
    if (min < 0) {
      return { share: Math.abs(number) / Math.max(-min, max), isBelow: number < 0 };
    }
    return { share: max > min ? (number - min) / (max - min) : 0, isBelow: false };
  };
}

/** The points of a chart before they have a position: their rows, and the series at them. */
interface Points {
  /** The first row of each point. */
  rows: readonly number[];
  /** How many rows of the result each point stands for. */
  sizes: readonly number[];
  series: readonly {
    key: string;
    /** Decides the colour of a group. Different for each series. */
    name: string;
    label: string;
    color: ColorSlot | "other" | undefined;
    /** By the place in `rows`. */
    valueAt: (point: number) => Value | undefined;
    /** The rows of the result behind that value. */
    rowsAt: (point: number) => readonly number[];
  }[];
  /** Values of small groups that are missing in the sum of the others. */
  leftOut?: readonly Value[];
  notes: readonly string[];
  /** See PreparedChart. */
  hints?: readonly string[];
}

/** One series for each column. */
function pointsOfColumns(result: ResultSet, { spec, series }: Located): Points {
  const keyOf = countedKeys();
  return {
    rows: Array.from({ length: result.rowCount }, (_, row) => row),
    sizes: Array.from({ length: result.rowCount }, () => 1),
    series: series.map(({ column, label, color }) => {
      const { name = "" } = result.columns[column] ?? {};
      const key = keyOf(name);
      return {
        key,
        name: key === `${name} 1` ? name : key,
        label,
        color,
        valueAt: (row) => result.value(row, column),
        rowsAt: (row) => [row],
      };
    }),
    notes:
      series.length < spec.series.length
        ? [
            `Showing the first ${String(series.length)} of ${String(spec.series.length)} series. The table has them all.`,
          ]
        : [],
  };
}

/** The groups that get a series: all of them, or the largest ones. */
function largestGroups(groups: readonly Heading[], sizes: ReadonlyMap<Heading, string>, type: string, most: number) {
  const sizeOf = (group: Heading) => sizes.get(group) ?? "0";
  const ranked = [...groups].sort((a, b) => compareNumbers(sizeOf(b), sizeOf(a)));
  // Not in the order of their size, which changes with every refresh.
  return { shown: inOrder(ranked.slice(0, most), type), rest: ranked.slice(most) };
}

const others = (count: number) => `Other (${count.toLocaleString("en")})`;

/** One series for each value of a column. Points at the same position become one. */
function pointsOfGroups(
  result: ResultSet,
  located: Located,
  group: LocatedColumn,
  type: SeriesChart["type"],
): Points | { reason: string } {
  const { spec, x, series, format } = located;
  const [{ column, label: valueLabel }] = series;
  const notes = spec.series.length > 1 ? [`A chart with groups shows one column. This one is "${valueLabel}".`] : [];
  const table = crossTable(result, x.column, group.column, format);
  const hints = datesOf(table.columns, group, format);

  if (type === "scatter") {
    // Each row stays a dot of its own.
    const groupOf: (Heading | undefined)[] = [];
    const counts = new Map<Heading, number>();
    for (const line of table.cells.values()) {
      for (const [heading, rows] of line) {
        counts.set(heading, (counts.get(heading) ?? 0) + rows.length);
        for (const row of rows) {
          groupOf[row] = heading;
        }
      }
    }
    const { shown, rest, note } = splitGroups(
      table.columns,
      new Map([...counts].map(([heading, count]) => [heading, String(count)])),
      group.type,
      true,
      areCohorts(result, x, group),
    );
    notes.push(...note);
    const small = new Set(rest);
    return {
      ...pointsOfColumns(result, located),
      notes,
      hints,
      series: [
        ...shown.map((heading) => ({
          key: heading.key,
          name: nameOf(heading.value),
          label: heading.label,
          color: undefined,
          valueAt: (row: number) => (groupOf[row] === heading ? result.value(row, column) : undefined),
          rowsAt: (row: number) => (groupOf[row] === heading ? [row] : []),
        })),
        ...(rest.length === 0
          ? []
          : [
              {
                key: "other",
                name: "",
                label: others(rest.length),
                color: "other" as const,
                valueAt: (row: number) => {
                  const heading = groupOf[row];
                  return heading !== undefined && small.has(heading) ? result.value(row, column) : undefined;
                },
                rowsAt: (row: number) => {
                  const heading = groupOf[row];
                  return heading !== undefined && small.has(heading) ? [row] : [];
                },
              },
            ]),
      ],
    };
  }

  const combining = combineCells(result, table.cells, located);
  if ("reason" in combining) {
    return combining;
  }
  const { valueFrom } = combining;
  notes.push(...combining.notes);
  const values = new Map<Heading, ReadonlyMap<Heading, Value>>();
  const amounts = new Map<Heading, Value[]>();
  for (const [row, line] of table.cells) {
    values.set(
      row,
      new Map(
        [...line].map(([heading, rows]) => {
          const value = valueFrom(rows, column);
          if (value !== null && toNumber(value) !== null) {
            const known = amounts.get(heading) ?? [];
            amounts.set(heading, known);
            known.push(value.replace(/^-/, ""));
          }
          return [heading, value];
        }),
      ),
    );
  }
  // The others belong to the height of a stack. Side by side, their sum would only dwarf the rest.
  const stacked = isStacked(spec, type);
  // Exact, because close amounts can be the same number in JavaScript.
  const sizes = new Map([...amounts].map(([heading, all]) => [heading, combineValues(all, "sum") ?? "0"]));
  const { shown, rest, note } = splitGroups(table.columns, sizes, group.type, stacked, areCohorts(result, x, group));
  notes.push(...note);
  if (rest.length > 0 && !stacked) {
    notes.push(
      `Showing the largest ${String(shown.length)} of ${plural(table.columns.length, "group", "groups")}. The table has them all.`,
    );
  }
  const { parts, leftOut } = stacked
    ? otherParts(table.rows, values, rest, (row, heading) => table.cells.get(row)?.get(heading) ?? [])
    : { parts: [], leftOut: [] };
  return {
    rows: table.rows.map(({ row }) => row),
    sizes: table.rows.map((row) =>
      [...(table.cells.get(row)?.values() ?? [])].reduce((sum, { length }) => sum + length, 0),
    ),
    notes,
    hints,
    leftOut,
    series: [
      ...shown.map((heading) => ({
        key: heading.key,
        name: nameOf(heading.value),
        label: heading.label,
        color: undefined,
        valueAt: (point: number) => {
          const row = table.rows[point];
          return row && values.get(row)?.get(heading);
        },
        rowsAt: (point: number) => {
          const row = table.rows[point];
          return (row && table.cells.get(row)?.get(heading)) ?? [];
        },
      })),
      ...parts,
    ],
  };
}

/**
 * The sum of the groups that have no series of their own, for each row. A stack grows from zero in both
 * directions, so if some values are above zero and some below, each of them have their own sum. Together, they
 * would cancel each other out, and the stack would end at the wrong height.
 */
function otherParts(
  rows: readonly Heading[],
  values: ReadonlyMap<Heading, ReadonlyMap<Heading, Value>>,
  rest: readonly Heading[],
  rowsOf: (row: Heading, group: Heading) => readonly number[],
) {
  const small = new Set(rest);
  const leftOut: Value[] = [];
  const signed = rows.map((row) => {
    const present = [...(values.get(row) ?? [])].filter(([heading]) => small.has(heading)).map(([, value]) => value);
    const placed = present.filter((value) => toNumber(value) !== null);
    if (placed.length > 0 && placed.length < present.length) {
      leftOut.push(...present.filter((value) => toNumber(value) === null));
    }
    const below = placed.filter((value) => (toNumber(value) ?? 0) < 0);
    const above = placed.filter((value) => (toNumber(value) ?? 0) >= 0);
    return { present, placed, above, below };
  });
  const hasBoth = signed.some(({ above, below }) => below.length > 0 && above.some((value) => toNumber(value) !== 0));
  const add = (some: readonly Value[]) => (some.length === 0 ? undefined : combineValues(some, "sum"));
  const label = others(rest.length);
  /** The rows of the groups that are in a sum. */
  const rowsAt = (isIn: (number: number | null, hasPlaced: boolean) => boolean) => (point: number) => {
    const row = rows[point];
    const present = row === undefined ? [] : [...(values.get(row) ?? [])].filter(([heading]) => small.has(heading));
    const hasPlaced = present.some(([, value]) => toNumber(value) !== null);
    return row === undefined
      ? []
      : present.filter(([, value]) => isIn(toNumber(value), hasPlaced)).flatMap(([heading]) => rowsOf(row, heading));
  };
  const part = (
    key: string,
    name: string,
    sums: readonly (Value | undefined)[],
    isIn: Parameters<typeof rowsAt>[0],
  ) => ({
    key,
    name: "",
    label: name,
    color: "other" as const,
    valueAt: (point: number) => sums[point],
    rowsAt: rowsAt(isIn),
  });
  // Where no value has a position, what is left says why.
  const ofAll = signed.map(({ present, placed }) => add(placed.length > 0 ? placed : present));
  const parts =
    rest.length === 0
      ? []
      : hasBoth
        ? [
            part(
              "other",
              `${label}, above zero`,
              signed.map(({ present, placed, above }) => add(placed.length > 0 ? above : present)),
              (number, hasPlaced) => (hasPlaced ? number !== null && number >= 0 : true),
            ),
            part(
              "other below",
              `${label}, below zero`,
              signed.map(({ below }) => add(below)),
              (number) => number !== null && number < 0,
            ),
          ]
        : [part("other", label, ofAll, (number, hasPlaced) => !hasPlaced || number !== null)];
  return { parts, leftOut };
}

/** Whether the groups are cohorts over time. Visitors get only the columns that are drawn, so these have to be enough. */
const areCohorts = (result: ResultSet, x: LocatedColumn, group: LocatedColumn) =>
  result.columns[x.column]?.name === "periods_later" &&
  result.columns[group.column]?.name === "cohort" &&
  isTemporal(group.type);

/** Leaves a colour for the others if they are drawn too. The newest cohorts have the fewest periods, so for them the size says nothing. */
function splitGroups(
  groups: readonly Heading[],
  sizes: ReadonlyMap<Heading, string>,
  type: string,
  withOthers: boolean,
  byCohort: boolean,
): { shown: Heading[]; rest: Heading[]; note: string[] } {
  if (byCohort && groups.length > colorSlots.length) {
    const shown = inOrder(groups, type).slice(-colorSlots.length);
    return {
      shown,
      rest: [],
      note: [`Showing the newest ${String(shown.length)} of ${String(groups.length)} cohorts. The table has them all.`],
    };
  }
  const most = groups.length > colorSlots.length && withOthers ? colorSlots.length - 1 : colorSlots.length;
  return { ...largestGroups(groups, sizes, type, most), note: [] };
}

const isStacked = ({ stacked }: ChartSpec, type: ChartType) => stacked === true && kindOf(type).stacks;

/** Whether some values are above zero and some below. */
function hasBothSigns(points: Pick<Points, "rows" | "series">): boolean {
  let [above, below] = [false, false];
  for (const { valueAt } of points.series) {
    for (const point of points.rows.keys()) {
      const number = toNumber(valueAt(point) ?? null) ?? 0;
      above ||= number > 0;
      below ||= number < 0;
    }
  }
  return above && below;
}

/**
 * Says that several rows have the same place, although no groups were chosen: a line would run up and
 * down between them. Proposes the columns that tell such rows apart.
 */
function adviceFor(result: ResultSet, { x, series, spec }: Located): Advice | undefined {
  const places = new Map<string, number>();
  for (let row = 0; row < result.rowCount; row++) {
    const text = result.value(row, x.column);
    if (text !== null) {
      places.set(text, (places.get(text) ?? 0) + 1);
    }
  }
  const shared = [...places].find(([, count]) => count > 1);
  if (shared === undefined) {
    return undefined;
  }
  const isShown = (column: ResultColumn, index: number) =>
    index === x.column || series.some((each) => each.column === index) || column.name === "";
  // With groups a chart shows one series, so the others would disappear.
  const groups =
    series.length > 1
      ? []
      : result.columns.flatMap((column, index) => {
          if (
            isShown(column, index) ||
            isNumeric(column.type) ||
            result.columns.some((other) => other !== column && other.name === column.name)
          ) {
            return [];
          }
          const names = new Set<Value>();
          const pairs = new Set<string>();
          for (let row = 0; row < result.rowCount && names.size <= mostGroups; row++) {
            const name = result.value(row, index);
            names.add(name);
            pairs.add(JSON.stringify([result.value(row, x.column), name]));
          }
          // One name for all tells nothing apart, and neither does one that leaves most rows together.
          return names.size > 1 &&
            names.size <= mostGroups &&
            pairs.size - places.size > (result.rowCount - places.size) / 2
            ? [{ name: column.name, heading: headingOf(column) }]
            : [];
        });
  const [text, count] = shared;
  const written = isTemporal(x.type) ? writtenPlace(text, x, spec) : text;
  return {
    text: `Several rows have the same ${x.name}: ${plural(count, "row", "rows")} for ${written}. ${groups.length > 0 ? "Group them by another column, so that each group is drawn by itself." : "Summarize them in the question, so that there is one row for each."}`,
    groups,
  };
}

const writtenPlace = (text: string, { period }: LocatedColumn, spec: ChartSpec) =>
  createFormat(spec.format)
    .forPeriod(period)
    .date(text, !/^\d{4}-\d\d-\d\d( 00:00:00([+-][\d:]+)?)?$/.test(text));

/** More names than this are a list and not groups. */
export const mostGroups = 30;

/** Above this many points, a chart can be a solid block, see isDense. */
export const manyPoints = 2000;

/** Whether a line goes up and down so often that nothing is left between. A long smooth one does not. */
function isDense(numbers: readonly (number | null)[]): boolean {
  if (numbers.length <= manyPoints) {
    return false;
  }
  let [min, max, way] = [Infinity, -Infinity, 0];
  let before: number | null = null;
  for (const number of numbers) {
    if (number !== null) {
      min = Math.min(min, number);
      max = Math.max(max, number);
      way += before === null ? 0 : Math.abs(number - before);
      before = number;
    }
  }
  // How many times the line crosses the whole height.
  return max > min && way / (max - min) > 500;
}

/** The goals at the points of a chart. Groups share a place, so their rows have to agree on the goal. */
function prepareGoals(
  result: ResultSet,
  { goals, x, group }: Located,
  rows: readonly number[],
  format: Format,
  rightFormat: Format | undefined,
): { goals: Goal[]; notes: string[] } {
  const notes: string[] = [];
  const prepared = goals.map(({ spec, column }, index): Goal => {
    const label = goalLabel(spec, result);
    let differing = 0;
    let texts: readonly Value[];
    if (column === undefined) {
      texts = rows.map(() => String(spec.value));
    } else if (group === undefined) {
      texts = rows.map((row) => result.value(row, column));
    } else {
      const found = new Map<Value, Set<Value>>();
      for (let row = 0; row < result.rowCount; row++) {
        const place = result.value(row, x.column);
        found.set(place, (found.get(place) ?? new Set()).add(result.value(row, column)));
      }
      texts = rows.map((row) => {
        const [only = null, ...more] = [...(found.get(result.value(row, x.column)) ?? [])].filter(
          (text) => text !== null,
        );
        differing += more.length > 0 ? 1 : 0;
        return more.length > 0 ? null : only;
      });
    }
    const numbers = texts.map(toNumber);
    const missing = numbers.filter((number) => number === null).length - differing;
    if (differing > 0) {
      notes.push(
        `"${label}" has different numbers for the same ${x.name}, and is left out at ${plural(differing, "place", "places")}.`,
      );
    }
    if (missing > 0) {
      notes.push(`"${label}" has no number at ${plural(missing, "place", "places")}.`);
    }
    const right = spec.rightAxis === true && rightFormat !== undefined;
    const [first] = numbers;
    const isConstant = first !== undefined && first !== null && numbers.every((number) => number === first);
    return {
      key: `goal ${String(index)}`,
      label,
      numbers,
      valueAt: (place) => texts[place],
      constant: isConstant ? (texts[0] ?? undefined) : undefined,
      right,
      format: right ? rightFormat : format,
    };
  });
  return { goals: prepared, notes };
}

function prepareSeries(result: ResultSet, located: Located, chosen: SeriesChart["type"]): PreparedChart {
  const { spec, group, known } = located;
  const { column: xColumn, name: xName, type: xType } = located.x;
  const xAxis = chosen === "bar" ? "category" : isNumeric(xType) ? "number" : isTemporal(xType) ? "time" : "category";
  if (chosen === "scatter" && xAxis === "category") {
    return incompatible(`A scatter chart needs numbers or dates on its horizontal axis, and "${xName}" is ${xType}.`);
  }
  const points =
    group === undefined ? pointsOfColumns(result, located) : pointsOfGroups(result, located, group, chosen);
  if ("reason" in points) {
    return incompatible(points.reason);
  }

  const notes: string[] = [];
  const hints: string[] = [];
  // Where a series changes to the other side of zero, its area would cover all of the others.
  const hasBoth =
    chosen === "area" &&
    isStacked(spec, chosen) &&
    // Each axis has a stack of its own, and one series alone on the right covers no other.
    [false, true].some((right) => {
      const stack = points.series.filter(
        (_, index) => (group === undefined && located.series[index]?.right === true) === right,
      );
      return (!right || stack.length > 1) && hasBothSigns({ rows: points.rows, series: stack });
    });
  const type = hasBoth ? "line" : chosen;
  if (hasBoth) {
    hints.push("Areas above and below zero cannot be stacked, so they are drawn as lines.");
  }
  const texts = points.rows.map((row) => result.value(row, xColumn));
  const column = result.columns[xColumn];
  const period = column && periodOf(column, texts);
  // Also for the months that SQL made: "Jan 2025", and not its first day.
  const format = located.format.forPeriod(period);
  let x: (number | string)[];
  /** Only a tooltip needs those of dates on an axis with times. */
  let names: readonly string[] | undefined;
  const namesOf = () => (names ??= categoryLabels(texts, xType, format));
  /** The points that have a position, in the order in which they are drawn. */
  let order = texts.map((_, point) => point);
  if (xAxis === "category") {
    x = [...namesOf()];
    hints.push(...shortDateNotes(texts, xType, format));
  } else {
    const placed = texts.flatMap((text, point) => {
      if (xAxis === "time") {
        const time = parseTime(text);
        return time === null ? [] : [{ point, position: time.clock, order: time.instant }];
      }
      const position = toNumber(text);
      return position === null ? [] : [{ point, position, order: position }];
    });
    const missing = placed.reduce((rows, { point }) => rows - (points.sizes[point] ?? 0), result.rowCount);
    if (missing > 0) {
      notes.push(`${plural(missing, "row is", "rows are")} not drawn, because "${xName}" has no position on the axis.`);
    }
    // A line through unsorted points would run back and forth.
    placed.sort((a, b) => a.order - b.order);
    order = placed.map(({ point }) => point);
    x = withoutGoingBack(placed);
  }
  const rows = order.map((point) => points.rows[point] ?? 0);
  notes.push(...points.notes);
  hints.push(...(points.hints ?? []));

  const automatic = points.series.filter(({ color }) => color !== "other");
  // Columns are few and have their own order. Groups come from the data, so their names decide.
  const colors =
    group === undefined
      ? colorsInOrder(automatic.map(({ color }) => (color === "other" ? undefined : color)))
      : assignColors(
          automatic.map(({ name }) => name),
          known,
        );
  const stacked = isStacked(spec, type);
  const isTooLarge = (text: Value) => text !== null && decimalsOf(text) !== undefined;
  const leftOut = points.leftOut ?? [];
  let tooLarge = leftOut.filter(isTooLarge).length;
  let gaps = leftOut.length - tooLarge;
  let absent = 0;
  let inexact = xAxis === "number" ? rows.filter((row) => isInexact(result.value(row, xColumn))).length : 0;
  const rightFormat = located.series.some(({ right }) => right)
    ? createFormat({ ...spec.right?.format, ...(spec.format?.dates === undefined ? {} : { dates: spec.format.dates }) })
    : undefined;
  const series = points.series.map(({ key, label, color, valueAt }, index): Series => {
    // Groups are all drawn as the only series is.
    const { asLine = false, right = false } = group === undefined ? (located.series[index] ?? {}) : {};
    const form = asLine ? "line" : type;
    const stacks = stacked && !asLine;
    const numbers = order.map((point) => {
      const text = valueAt(point);
      if (text === undefined) {
        absent += 1;
        // Nothing adds nothing to a stack. Elsewhere, nobody knows whether it is a zero.
        return stacks ? 0 : null;
      }
      const number = toNumber(text);
      if (number === null) {
        if (isTooLarge(text)) {
          tooLarge += 1;
        } else {
          gaps += 1;
        }
      }
      inexact += isInexact(text) ? 1 : 0;
      return number;
    });
    return {
      key,
      label,
      color: color === "other" ? color : (colors[index] ?? 1),
      numbers,
      isDense: (form === "line" || form === "area") && !stacks && isDense(numbers),
      form,
      overBars: asLine,
      stacks,
      right,
      format: right && rightFormat !== undefined ? rightFormat : format,
      valueAt: (place) => valueAt(order[place] ?? -1),
    };
  });
  if (series.every(({ numbers }) => numbers.every((number) => number === null))) {
    return incompatible(`Every value to draw is ${tooLarge > 0 ? "NULL, too large" : "NULL"} or not a finite number.`);
  }
  if (gaps > 0) {
    notes.push(`${plural(gaps, "value is", "values are")} NULL or not finite, and left out as gaps.`);
  }
  if (tooLarge > 0) {
    notes.push(
      `${plural(tooLarge, "value is", "values are")} too large to be drawn, and left out. The table has them all.`,
    );
  }
  if (absent > 0 && (type === "line" || type === "area")) {
    hints.push(
      `${plural(absent, "point has", "points have")} no row in the result${stacked ? (absent === 1 ? ", and counts as zero in the stack." : ", and count as zero in the stack.") : `, so the ${type} is interrupted there.`}`,
    );
  }
  if (inexact > 0) {
    notes.push(
      `${plural(inexact, "value is", "values are")} too large to be drawn exactly. The tooltip and the table are exact.`,
    );
  }
  const goals = prepareGoals(result, located, rows, format, rightFormat);
  notes.push(...goals.notes);
  // Rows in a wrong place say more than any number of them.
  const advice =
    group === undefined && type !== "scatter" && result.partial !== true ? adviceFor(result, located) : undefined;
  const summarizeFor =
    isTemporal(xType) && x.length > manyPoints
      ? periodToSummarize(texts[order[0] ?? 0] ?? null, texts[order.at(-1) ?? 0] ?? null)
      : undefined;
  if (type === "bar" && x.length > manyPoints) {
    notes.push(tooMany(x.length, "", summarizeFor));
  }
  // Rows that a limit left out are not missing in the data.
  const isAll = !result.truncated && result.limited !== true && result.partial !== true;
  const missing =
    period === undefined || type === "scatter" || !isAll || result.hasGaps === true
      ? ""
      : missingPeriods(
          order.map((point) => texts[point] ?? null),
          period,
          type,
          series.map(({ numbers }) => numbers),
        );
  if (missing !== "") {
    notes.push(missing);
  }
  const isWhole = !result.truncated && result.partial !== true && isTemporal(xType);
  const moment = momentOf(result);
  const goingOn =
    period === undefined || !isWhole ? -1 : order.findIndex((point) => moment.isGoingOn(texts[point] ?? null, period));
  const latest = isWhole ? latestRow(result, xColumn, moment) : undefined;
  const latestText = latest === undefined ? null : result.value(latest, xColumn);
  const latestAt = latestText === null ? -1 : order.findIndex((point) => texts[point] === latestText);
  const chart: SeriesChart = {
    type,
    stacked,
    goingOn: goingOn < 0 ? undefined : goingOn,
    periodText: (index) => {
      const text = texts[order[index] ?? -1] ?? null;
      return text === null ? nullLabel : writeStart(text, period);
    },
    latest: latestAt < 0 ? undefined : latestAt,
    summarizeFor,
    xAxis,
    xLabel: xName,
    x,
    keepWhole: isTemporal(xType) || isNumeric(xType),
    areDays:
      xAxis === "time" &&
      areDays(
        rows.map((row) => result.value(row, xColumn)),
        xType,
      ),
    dates: axisDates(
      result,
      xType,
      order.map((point) => texts[point] ?? null),
      period,
    ),
    overTime: isTemporal(xType) && isAscending(order.map((point) => texts[point] ?? null)),
    xText: (index) => {
      const point = order[index] ?? -1;
      return (xAxis === "number" ? texts : namesOf())[point] ?? nullLabel;
    },
    series,
    rows,
    partAt: (index, at) => {
      const [point, from] = [order[index], points.series[at]];
      const own = point === undefined || from === undefined ? [] : from.rowsAt(point);
      return own.length === 0 || from === undefined
        ? undefined
        : {
            result,
            rows: own,
            places: [xColumn, ...(group === undefined ? [] : [group.column])],
            column: located.series[group === undefined ? at : 0]?.column ?? 0,
            label: `${chart.xText(index)}${group === undefined ? "" : `, ${from.label}`}`,
          };
    },
    labels: spec.labels === true,
    goals: goals.goals,
    legend: spec.legend !== false,
    titles: { x: spec.xTitle ?? "", ...axisTitles(series, spec.yTitle ?? "", spec.right?.title ?? "") },
    limits: limitsOf(spec, type, goals.goals),
    format,
  };
  return {
    state: "ready",
    notes,
    ...(hints.length === 0 ? {} : { hints }),
    ...(advice === undefined ? {} : { advice }),
    chart,
  };
}

const tooMany = (points: number, what: string, period: Period | undefined) =>
  `${plural(points, "point is", "points are")} too many to be told apart${what}. Summarize them in the question${period === undefined ? "" : `, for example for each ${period}`}.`;

/**
 * The keys of the lines that show averages of neighbours on a drawing with so many pixels, because they would be solid
 * blocks. Others keep their peaks. ECharts takes averages from one and a half points for a pixel, and the
 * axis is never wider than the drawing.
 */
export function averagedSeries(chart: Drawing, hidden: ReadonlySet<string>, pixels: number): ReadonlySet<string> {
  return new Set(
    chart.type === "pie" || pixels <= 0 || chart.x.length < 1.5 * pixels
      ? []
      : chart.series.filter(({ key, isDense: dense }) => dense && !hidden.has(key)).map(({ key }) => key),
  );
}

/** Says which lines show averages, or is an empty text. */
export function averagedNote(chart: Drawing, hidden: ReadonlySet<string>, averaged: ReadonlySet<string>): string {
  if (chart.type === "pie" || averaged.size === 0) {
    return "";
  }
  const visible = chart.series.filter(({ key }) => !hidden.has(key));
  const names = visible.filter(({ key }) => averaged.has(key)).map(({ label }) => label);
  const which =
    visible.length === 1
      ? "the line shows"
      : names.length === visible.length
        ? "the lines show"
        : `${names.join(" and ")} ${names.length === 1 ? "shows" : "show"}`;
  return tooMany(chart.x.length, `, so ${which} averages of neighbours, without single peaks`, chart.summarizeFor);
}

/** Whether these dates and times follow each other. */
function isAscending(texts: readonly Value[]): boolean {
  const instants = texts.map((text) => parseTime(text)?.instant);
  return instants.every(
    (instant, index) => instant !== undefined && (index === 0 || instant > (instants[index - 1] ?? Infinity)),
  );
}

/** The ends of the vertical axis on the left that a person chose. Those of lengths and areas include zero, and no goal is outside. */
function limitsOf({ yMin, yMax }: ChartSpec, type: SeriesChart["type"], goals: readonly Goal[]): SeriesChart["limits"] {
  const included = [
    ...(kindOf(type).fromZero ? [0] : []),
    ...goals.filter(({ right }) => !right).flatMap(({ numbers }) => numbers.filter((number) => number !== null)),
  ];
  const min = yMin === undefined ? undefined : included.reduce((least, number) => Math.min(least, number), yMin);
  const max = yMax === undefined ? undefined : included.reduce((most, number) => Math.max(most, number), yMax);
  return min !== undefined && max !== undefined && min >= max ? { min: undefined, max: undefined } : { min, max };
}

/** Where the marks of these series end on their vertical axis, one after the other. They all have the same one. */
export function endsOf(series: readonly Series[]): number[] {
  const ends: number[] = [];
  for (const index of series[0]?.numbers.keys() ?? []) {
    // A stack grows from zero in both directions.
    let [above, below] = [0, 0];
    for (const { numbers, valueAt, stacks } of series) {
      const number = numbers[index] ?? null;
      // In a stack, what is not there is drawn as zero.
      if (number === null || valueAt(index) === undefined) {
        continue;
      }
      if (stacks) {
        above += Math.max(number, 0);
        below += Math.min(number, 0);
      }
      ends.push(stacks ? (number < 0 ? below : above) : number);
    }
  }
  return ends;
}

/** What fixed ends of the vertical axis hide. Not a part of the other notes, because series can be switched off. */
export function outsideNotes(chart: Drawing, hidden: ReadonlySet<string>): string[] {
  if (chart.type === "pie" || (chart.limits.min === undefined && chart.limits.max === undefined)) {
    return [];
  }
  const { min = -Infinity, max = Infinity } = chart.limits;
  // 0.1 and 0.2 end a little above 0.3.
  const slack = (end: number) => (Number.isFinite(end) ? Math.abs(end) * 1e-12 : 0);
  const outside = endsOf(chart.series.filter(({ key, right }) => !right && !hidden.has(key))).filter(
    (end) => min - end > slack(min) || end - max > slack(max),
  ).length;
  return outside === 0
    ? []
    : [`${plural(outside, "value is", "values are")} outside the vertical axis, which has fixed ends.`];
}

function preparePie(result: ResultSet, { spec, series, x, format, known }: Located): PreparedChart {
  const notes: string[] = [];
  const [{ column: valueColumn, label: valueName }] = series;
  if (spec.series.length > 1) {
    notes.push(`A pie shows one series. This one is "${valueName}".`);
  }
  const texts = Array.from({ length: result.rowCount }, (_, row) => result.value(row, x.column));
  const dated = format.forPeriod(x.period);
  const names = categoryLabels(texts, x.type, dated);
  const hints = shortDateNotes(texts, x.type, dated);
  const keyOf = countedKeys();
  const parts = names.flatMap((label, row) => {
    const text = result.value(row, valueColumn);
    const value = toNumber(text);
    const name = texts[row] ?? null;
    const kind = name === null ? "null" : `text ${name}`;
    const key = keyOf(kind);
    return text === null || value === null
      ? []
      : [{ key, name: key === `${kind} 1` ? nameOf(name) : key, label, value, text, row }];
  });
  if (parts.some(({ value }) => value < 0)) {
    return incompatible(`A pie cannot show negative values, and "${valueName}" has some. A bar chart can.`);
  }
  if (parts.every(({ value }) => value === 0)) {
    return incompatible(`"${valueName}" adds up to nothing, so there are no parts to show.`);
  }
  if (parts.length < names.length) {
    notes.push(
      `${plural(names.length - parts.length, "row is", "rows are")} left out, because the value is NULL, too large or not finite.`,
    );
  }
  // Largest first. Few slices can be compared, so the small ones are added up.
  parts.sort((a, b) => b.value - a.value);
  const most = parts.length > colorSlots.length ? colorSlots.length - 1 : parts.length;
  const shown = parts.slice(0, most);
  const colors = assignColors(
    shown.map(({ name }) => name),
    known,
  );
  const partOf = (rows: readonly number[], label: string): ChartPart => ({
    result,
    rows,
    places: [x.column],
    column: valueColumn,
    label,
  });
  const slices: Slice[] = shown.map(({ key, label, value, text, row }, index) => ({
    key,
    label,
    value,
    text,
    color: colors[index] ?? "other",
    part: partOf([row], label),
  }));
  const rest = parts.slice(most);
  if (rest.length > 0) {
    slices.push({
      key: "other",
      label: others(rest.length),
      value: rest.reduce((sum, part) => sum + part.value, 0),
      text:
        combineValues(
          rest.map(({ text }) => text),
          "sum",
        ) ?? "",
      color: "other",
      part: partOf(
        rest.map(({ row }) => row),
        others(rest.length),
      ),
    });
  }
  return {
    state: "ready",
    notes,
    ...(hints.length === 0 ? {} : { hints }),
    chart: { type: "pie", slices, labels: spec.labels === true, format },
  };
}

/** How many digits the parts of a total have, so that all of them have the same: 23.0% beside 23.1%, but 75% beside 25%. */
export const shareDecimals = (values: readonly number[], total: number): 0 | 1 =>
  total === 0 || values.every((value) => Math.round((1000 * value) / total) % 10 === 0) ? 0 : 1;

/** The part of a total, in percent. Of nothing, every part is 0%. */
export function percentage(value: number, total: number, decimals: 0 | 1): string {
  const format = new Intl.NumberFormat(browserLanguage(), {
    style: "percent",
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  });
  return format.format(total === 0 ? 0 : value / total);
}

/** The latest value of a single line over time, which is what most people look for first. Dates after now do not count. */
export function latestOf(
  chart: Drawing,
): { value: string; at: string; before?: { value: string; at: string }; hasLater?: true } | undefined {
  if (
    chart.type === "pie" ||
    (chart.type !== "line" && chart.type !== "area") ||
    !chart.overTime ||
    chart.series.length !== 1
  ) {
    return undefined;
  }
  const { latest: place, goingOn } = chart;
  const at = (index: number) => {
    const value = chart.series[0]?.valueAt(index);
    return value === undefined || value === null
      ? undefined
      : { value: chart.format.number(value), at: goingOn === place ? chart.periodText(index) : chart.xText(index) };
  };
  // One point is no history.
  const latest = place === undefined || chart.x.length < 2 ? undefined : at(place);
  // What is not over yet looks like a fall, so the one before stands beside it.
  const before = place !== undefined && goingOn === place && place > 0 ? at(place - 1) : undefined;
  return (
    latest && {
      ...latest,
      ...(before === undefined ? {} : { before }),
      ...(place === chart.x.length - 1 ? {} : { hasLater: true }),
    }
  );
}

/** Says that a period is not over yet, or is an empty text. */
export const goingOnNote = (chart: Drawing) =>
  chart.type === "pie" || chart.goingOn === undefined ? "" : notOver(chart.periodText(chart.goingOn));

/** Whether only slices of zero are visible, so that a pie has nothing to draw. */
export function isBlank(chart: Drawing, hidden: ReadonlySet<string>): boolean {
  return chart.type === "pie" && chart.slices.every(({ key, value }) => value === 0 || hidden.has(key));
}

/** What is visible of a chart, in one sentence, for people who cannot see it. */
export function describeChart(chart: Drawing, hidden: ReadonlySet<string>): string {
  if (chart.type === "pie") {
    const slices = chart.slices.filter(({ key }) => !hidden.has(key));
    const total = slices.reduce((sum, slice) => sum + slice.value, 0);
    const parts = slices.map(({ label, value }) => `${label} ${percentage(value, total, 0)}`);
    return `Pie chart. ${parts.join(", ")}.`;
  }
  const names = chart.series
    .filter(({ key }) => !hidden.has(key))
    .map(({ label, overBars, right }) => {
      const details = [...(overBars ? ["a line"] : []), ...(right ? ["on the right axis"] : [])];
      return details.length === 0 ? label : `${label} (${details.join(" ")})`;
    });
  if (chart.waterfall !== undefined) {
    return `${describeWaterfall(chart, chart.waterfall)}${chart.goingOn === undefined ? "" : ` ${goingOnNote(chart)}`}`;
  }
  if (chart.joined !== undefined) {
    return `Histogram of ${chart.xLabel}, with ${plural(chart.x.length, "group", "groups")} from ${chart.xText(0)}, up to ${chart.xText(chart.x.length - 1)}.`;
  }
  return `${kindOf(chart.type).name} of ${names.join(", ")} by ${chart.xLabel}, with ${plural(chart.x.length, "point", "points")}.${chart.goingOn === undefined ? "" : ` ${goingOnNote(chart)}`}${describeGoals(chart.goals)}`;
}
