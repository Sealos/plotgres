import { isNumeric, isTemporal, type ResultSet, type Value } from "../results/resultSet";
import { assignColors, type ColorSlot, colorSlots } from "./colors";
import { combineOf, type Combine, combineValues } from "./decimal";
import { areDays, browserLanguage, categoryLabels, createFormat, type Format, type FormatSpec, parseTime } from "./format";
import { type Cells, crossTable, type Heading, inOrder, sharedCells } from "./table";

export type ChartType = "line" | "area" | "bar" | "pie" | "scatter" | "kpi" | "pivot";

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
}

export interface ChartSpec {
  type: ChartType;
  /**
   * The result column with the positions, the names of the slices or the rows of a pivot table.
   * A KPI card has no use for it.
   */
  x: ColumnReference;
  /** Splits the values into a series, or a column of a pivot table, for each value of this column. */
  group?: ColumnReference;
  /** What a KPI card compares its value with. */
  compare?: ColumnReference;
  series: readonly SeriesSpec[];
  /** Areas and bars only. */
  stacked?: boolean;
  /** What becomes of several rows for one place, if there are groups. See combineOf. */
  combine?: Combine;
  /** Those of a pivot table, shown unless it is false. */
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
}


export interface Series {
  /** Stays the same when the result is refreshed. */
  key: string;
  label: string;
  color: ColorSlot | "other";
  /** Numbers place the marks. Everything that is written uses `valueAt`. */
  numbers: readonly (number | null)[];
  /** PostgreSQL's text, or an exact sum of it. Undefined if there is no row for this position. */
  valueAt: (index: number) => Value | undefined;
}

export interface Slice {
  /** Stays the same when the result is refreshed, unlike the rank of the slice. */
  key: string;
  label: string;
  value: number;
  /** PostgreSQL's text, or the exact sum in "Other". */
  text: string;
  color: ColorSlot | "other";
}

export interface SeriesChart {
  type: "line" | "area" | "bar" | "scatter";
  stacked: boolean;
  xAxis: "category" | "time" | "number";
  xLabel: string;
  x: readonly (number | string)[];
  /** Whether the positions are dates and times, also as categories. */
  areDates: boolean;
  /** The position as text, for tooltips. */
  xText: (index: number) => string;
  series: readonly Series[];
  /** The first row of the result behind each position. */
  rows: readonly number[];
  labels: boolean;
  titles: { x: string; y: string };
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
  compare: { label: string; before: Value } | undefined;
  format: Format;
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
  /** Undefined if they would be missing something, or are not wanted. */
  totals:
    | {
        label: string;
        ofRow: (row: Heading, value: number) => Value;
        ofColumn: (column: Heading, value: number) => Value;
        ofAll: (value: number) => Value;
      }
    | undefined;
  format: Format;
}

/** What is drawn on a canvas. The others are HTML. */
export type Drawing = SeriesChart | PieChart;

export type PreparedChart =
  | { state: "empty" }
  /** Until every row is here, because sums of some of them would look like those of all. */
  | { state: "waiting" }
  | { state: "incompatible"; reason: string }
  | { state: "ready"; chart: Drawing | KpiCard | PivotTable; notes: readonly string[] };

const plural = (n: number, one: string, many: string) => (n === 1 ? `1 ${one}` : `${n.toLocaleString("en")} ${many}`);

/** Approximate, for positions only. PostgreSQL's NaN and Infinity have none. */
function toNumber(text: string | null): number | null {
  if (text === null || text === "") {
    return null;
  }
  const number = Number(text);
  return Number.isFinite(number) ? number : null;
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
  name: string;
  type: string;
}

/** A chart whose columns were found in the result. */
interface Located {
  spec: ChartSpec;
  format: Format;
  /** The colours that names had before. */
  known: Map<string, ColorSlot>;
  x: LocatedColumn;
  group: LocatedColumn | undefined;
  compare: LocatedColumn | undefined;
  series: readonly [LocatedSeries, ...LocatedSeries[]];
}

interface LocatedSeries {
  column: number;
  label: string;
  color: ColorSlot | undefined;
}

const incompatible = (reason: string): PreparedChart => ({ state: "incompatible", reason });

/**
 * Decides what can be drawn, and says in words what cannot. `known` has the colours that
 * names had before, see assignColors.
 */
export function prepareChart(result: ResultSet, spec: ChartSpec, known = new Map<string, ColorSlot>()): PreparedChart {
  const { columns } = result;
  const { type } = spec;
  const namesakes = (name: string) => columns.filter((column) => column.name === name).length;
  const x = type === "kpi" ? undefined : spec.x;
  const group = type === "kpi" || type === "pie" ? undefined : spec.group;
  const compare = type === "kpi" ? spec.compare : undefined;

  if (x === "") {
    return incompatible(`Choose a column for the ${type === "pie" ? "slices" : type === "pivot" ? "rows" : "horizontal axis"}.`);
  }
  for (const reference of [x, group, compare, ...spec.series.map(({ column }) => column)]) {
    if (reference === undefined) {
      continue;
    }
    const matches = typeof reference === "number" ? (columns[reference] ? 1 : 0) : namesakes(reference);
    if (matches === 0) {
      const what = typeof reference === "number" ? `column ${String(reference + 1)}` : `column named "${reference}"`;
      return incompatible(`The result has no ${what}. Choose another one.`);
    }
    if (matches > 1) {
      return incompatible(
        `The result has ${String(matches)} columns named "${String(reference)}". Give them different names with AS.`,
      );
    }
  }
  const locate = (reference: ColumnReference): LocatedColumn => {
    const column = typeof reference === "number" ? reference : columns.findIndex(({ name }) => name === reference);
    const { name = "", type = "" } = columns[column] ?? {};
    return { column, name: namesakes(name) > 1 ? `${name} (column ${String(column + 1)})` : name, type };
  };

  const series = spec.series.map((item) => ({ ...item, ...locate(item.column) }));
  const comparison = compare === undefined ? undefined : locate(compare);
  const textual = [...series, ...(comparison ? [comparison] : [])].find((column) => !isNumeric(column.type));
  if (textual !== undefined) {
    return incompatible(
      `"${textual.name}" is ${textual.type}, and a chart needs numbers. Cast it to numeric or choose another column.`,
    );
  }
  const [first, ...others] = series.map(({ column, name, label, color }): LocatedSeries => ({ column, label: label ?? name, color }));
  if (first === undefined) {
    return incompatible("Choose at least one column with numbers to draw.");
  }
  if (result.partial === true && (type === "pivot" || group !== undefined)) {
    return { state: "waiting" };
  }
  if (result.rowCount === 0) {
    return { state: "empty" };
  }

  const located: Located = {
    spec,
    format: createFormat(spec.format),
    known,
    x: x === undefined ? { column: 0, name: "", type: "" } : locate(x),
    group: group === undefined ? undefined : locate(group),
    compare: comparison,
    series: [first, ...others],
  };
  switch (type) {
    case "kpi":
      return prepareKpi(result, located);
    case "pivot":
      return preparePivot(result, located);
    case "pie":
      return preparePie(result, located);
    default:
      return prepareSeries(result, located, type);
  }
}

function prepareKpi(result: ResultSet, { series: [{ column, label }], compare, format }: Located): PreparedChart {
  return {
    state: "ready",
    notes: result.rowCount > 1 ? [`From the first of ${plural(result.rowCount, "row", "rows")}.`] : [],
    chart: {
      type: "kpi",
      label,
      value: result.value(0, column),
      compare: compare && { label: compare.name, before: result.value(0, compare.column) },
      format,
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
      rows.length === 1 ? result.value(rows[0] ?? 0, column) : combineValues(rows.map((row) => result.value(row, column)), how),
  };
}

const totalLabels: Record<Combine, string> = { none: "", sum: "Total", average: "Average", min: "Smallest", max: "Largest" };

function preparePivot(result: ResultSet, located: Located): PreparedChart {
  const { spec, x, group, series, format } = located;
  const table = crossTable(result, x.column, group?.column, format);
  const combining = combineCells(result, table.cells, located);
  if ("reason" in combining) {
    return incompatible(combining.reason);
  }
  const { valueFrom, notes } = combining;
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
        ofAll: (value) => valueFrom(Array.from({ length: result.rowCount }, (_, row) => row), columnOf(value)),
      };
    }
  }
  return {
    state: "ready",
    notes,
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
      totals,
      format,
    },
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
    /** Decides the colour. Different for each series. */
    name: string;
    label: string;
    color: ColorSlot | "other" | undefined;
    /** By the place in `rows`. */
    valueAt: (point: number) => Value | undefined;
  }[];
  notes: readonly string[];
}

/** One series for each column. */
function pointsOfColumns(result: ResultSet, { series }: Located): Points {
  const shown = series.slice(0, colorSlots.length);
  const keyOf = countedKeys();
  return {
    rows: Array.from({ length: result.rowCount }, (_, row) => row),
    sizes: Array.from({ length: result.rowCount }, () => 1),
    series: shown.map(({ column, label, color }) => {
      const { name = "" } = result.columns[column] ?? {};
      const key = keyOf(name);
      return { key, name: key === `${name} 1` ? name : key, label, color, valueAt: (row) => result.value(row, column) };
    }),
    notes:
      shown.length < series.length
        ? [`Showing the first ${String(shown.length)} of ${String(series.length)} series. The table has them all.`]
        : [],
  };
}

/** The groups that get a series: all of them, or the largest ones. */
function largestGroups(groups: readonly Heading[], sizes: ReadonlyMap<Heading, number>, type: string, most: number) {
  const sizeOf = (group: Heading) => sizes.get(group) ?? 0;
  const ranked = [...groups].sort((a, b) => sizeOf(b) - sizeOf(a));
  // Not in the order of their size, which changes with every refresh.
  return { shown: inOrder(ranked.slice(0, most), type), rest: ranked.slice(most) };
}

const groupName = ({ key, value }: Heading) => value ?? key;
const others = (count: number) => `Other (${count.toLocaleString("en")})`;

/** One series for each value of a column. Points at the same position become one. */
function pointsOfGroups(result: ResultSet, located: Located, group: LocatedColumn, type: SeriesChart["type"]): Points | { reason: string } {
  const { spec, x, series, format } = located;
  const [{ column, label: valueLabel }] = series;
  const notes = series.length > 1 ? [`A chart with groups shows one column. This one is "${valueLabel}".`] : [];
  const table = crossTable(result, x.column, group.column, format);
  const sizes = new Map<Heading, number>();
  const grow = (heading: Heading, by: number) => sizes.set(heading, (sizes.get(heading) ?? 0) + by);

  if (type === "scatter") {
    // Each row stays a dot of its own.
    const groupOf: (Heading | undefined)[] = [];
    for (const line of table.cells.values()) {
      for (const [heading, rows] of line) {
        grow(heading, rows.length);
        for (const row of rows) {
          groupOf[row] = heading;
        }
      }
    }
    const { shown, rest } = splitGroups(table.columns, sizes, group.type, true);
    const small = new Set(rest);
    return {
      ...pointsOfColumns(result, located),
      notes,
      series: [
        ...shown.map((heading) => ({
          key: heading.key,
          name: groupName(heading),
          label: heading.label,
          color: undefined,
          valueAt: (row: number) => (groupOf[row] === heading ? result.value(row, column) : undefined),
        })),
        ...(rest.length === 0
          ? []
          : [{
              key: "other",
              name: "",
              label: others(rest.length),
              color: "other" as const,
              valueAt: (row: number) => {
                const heading = groupOf[row];
                return heading !== undefined && small.has(heading) ? result.value(row, column) : undefined;
              },
            }]),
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
  for (const [row, line] of table.cells) {
    values.set(row, new Map([...line].map(([heading, rows]) => {
      const value = valueFrom(rows, column);
      grow(heading, Math.abs(toNumber(value) ?? 0));
      return [heading, value];
    })));
  }
  // The others belong to the height of a stack. Side by side, their sum would only dwarf the rest.
  const stacked = isStacked(spec, type);
  const { shown, rest } = splitGroups(table.columns, sizes, group.type, stacked);
  if (rest.length > 0 && !stacked) {
    notes.push(`Showing the largest ${String(shown.length)} of ${plural(table.columns.length, "group", "groups")}. The table has them all.`);
  }
  const small = new Set(rest);
  const otherAt = table.rows.map((row) => {
    if (small.size === 0 || !stacked) {
      return undefined;
    }
    const present = [...(values.get(row) ?? [])].filter(([heading]) => small.has(heading)).map(([, value]) => value);
    return present.length === 0 ? undefined : combineValues(present, "sum");
  });
  return {
    rows: table.rows.map(({ row }) => row),
    sizes: table.rows.map((row) => [...(table.cells.get(row)?.values() ?? [])].reduce((sum, { length }) => sum + length, 0)),
    notes,
    series: [
      ...shown.map((heading) => ({
        key: heading.key,
        name: groupName(heading),
        label: heading.label,
        color: undefined,
        valueAt: (point: number) => {
          const row = table.rows[point];
          return row && values.get(row)?.get(heading);
        },
      })),
      ...(rest.length === 0 || !stacked
        ? []
        : [{ key: "other", name: "", label: others(rest.length), color: "other" as const, valueAt: (point: number) => otherAt[point] }]),
    ],
  };
}

/** Leaves a colour for the others if they are drawn too. */
function splitGroups(groups: readonly Heading[], sizes: ReadonlyMap<Heading, number>, type: string, withOthers: boolean) {
  const most = groups.length > colorSlots.length && withOthers ? colorSlots.length - 1 : colorSlots.length;
  return largestGroups(groups, sizes, type, most);
}

const isStacked = ({ stacked }: ChartSpec, type: ChartType) => stacked === true && (type === "bar" || type === "area");

function prepareSeries(result: ResultSet, located: Located, type: SeriesChart["type"]): PreparedChart {
  const { spec, group, format, known } = located;
  const { column: xColumn, name: xName, type: xType } = located.x;
  const xAxis = type === "bar" ? "category" : isNumeric(xType) ? "number" : isTemporal(xType) ? "time" : "category";
  if (type === "scatter" && xAxis === "category") {
    return incompatible(
      `A scatter chart needs numbers or dates on its horizontal axis, and "${xName}" is ${xType}.`,
    );
  }
  const points = group === undefined ? pointsOfColumns(result, located) : pointsOfGroups(result, located, group, type);
  if ("reason" in points) {
    return incompatible(points.reason);
  }

  const notes: string[] = [];
  const texts = points.rows.map((row) => result.value(row, xColumn));
  let x: (number | string)[];
  let xTexts: readonly string[] | undefined;
  /** The points that have a position, in the order in which they are drawn. */
  let order = texts.map((_, point) => point);
  if (xAxis === "category") {
    xTexts = categoryLabels(texts, xType, format);
    x = [...xTexts];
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

  const automatic = points.series.filter(({ color }) => color !== "other");
  const colors = assignColors(
    automatic.map(({ name }) => name),
    new Map(automatic.flatMap(({ name, color }) => (color === undefined || color === "other" ? [] : [[name, color]]))),
    known,
  );
  const stacked = isStacked(spec, type);
  let gaps = 0;
  let absent = 0;
  let inexact = xAxis === "number" ? rows.filter((row) => isInexact(result.value(row, xColumn))).length : 0;
  const series = points.series.map(({ key, label, color, valueAt }, index): Series => {
    const numbers = order.map((point) => {
      const text = valueAt(point);
      if (text === undefined) {
        absent += 1;
        // Nothing adds nothing to a stack. Elsewhere, nobody knows whether it is a zero.
        return stacked ? 0 : null;
      }
      const number = toNumber(text);
      gaps += number === null ? 1 : 0;
      inexact += isInexact(text) ? 1 : 0;
      return number;
    });
    return { key, label, color: color === "other" ? color : (colors[index] ?? 1), numbers, valueAt: (place) => valueAt(order[place] ?? -1) };
  });
  if (series.every(({ numbers }) => numbers.every((number) => number === null))) {
    return incompatible("Every value to draw is NULL or not a finite number.");
  }
  if (gaps > 0) {
    notes.push(`${plural(gaps, "value is", "values are")} NULL or not finite, and left out as gaps.`);
  }
  if (absent > 0 && !stacked && (type === "line" || type === "area")) {
    notes.push(`${plural(absent, "gap has", "gaps have")} no row in the result.`);
  }
  if (inexact > 0) {
    notes.push(`${plural(inexact, "value is", "values are")} too large to be drawn exactly. The tooltip and the table are exact.`);
  }
  const limits = limitsOf(spec, type);
  const outside = countOutside(series, limits, stacked);
  if (outside > 0) {
    notes.push(`${plural(outside, "value is", "values are")} outside the vertical axis, which has fixed ends.`);
  }
  const withTime = !areDays(texts, xType);
  return {
    state: "ready",
    notes,
    chart: {
      type,
      stacked,
      xAxis,
      xLabel: xName,
      x,
      // Text can be dates too, as to_char makes it.
      areDates: isTemporal(xType) || x.every((label) => /^\d{4}-\d\d-\d\d/.test(String(label))),
      xText: (index) => {
        const point = order[index] ?? -1;
        const text = texts[point] ?? null;
        return xTexts?.[point] ?? (text === null ? "NULL" : xAxis === "time" ? format.date(text, withTime) : text);
      },
      series,
      rows,
      labels: spec.labels === true,
      titles: { x: spec.xTitle ?? "", y: spec.yTitle ?? "" },
      limits,
      format,
    },
  };
}

/** The ends of the vertical axis that a person chose. Those of lengths and areas include zero. */
function limitsOf({ yMin, yMax }: ChartSpec, type: SeriesChart["type"]): SeriesChart["limits"] {
  const fromZero = type === "bar" || type === "area";
  const min = fromZero && yMin !== undefined ? Math.min(yMin, 0) : yMin;
  const max = fromZero && yMax !== undefined ? Math.max(yMax, 0) : yMax;
  return min !== undefined && max !== undefined && min >= max ? { min: undefined, max: undefined } : { min, max };
}

function countOutside(series: readonly Series[], { min = -Infinity, max = Infinity }: SeriesChart["limits"], stacked: boolean): number {
  if (min === -Infinity && max === Infinity) {
    return 0;
  }
  let count = 0;
  for (const index of series[0]?.numbers.keys() ?? []) {
    // A stack grows from zero in both directions.
    let [above, below] = [0, 0];
    for (const { numbers } of series) {
      const number = numbers[index] ?? null;
      if (number === null) {
        continue;
      }
      above += Math.max(number, 0);
      below += Math.min(number, 0);
      const end = stacked ? (number < 0 ? below : above) : number;
      count += end < min || end > max ? 1 : 0;
    }
  }
  return count;
}

function preparePie(result: ResultSet, { spec, series, x, format, known }: Located): PreparedChart {
  const notes: string[] = [];
  const [{ column: valueColumn, label: valueName }] = series;
  if (series.length > 1) {
    notes.push(`A pie shows one series. This one is "${valueName}".`);
  }
  const texts = Array.from({ length: result.rowCount }, (_, row) => result.value(row, x.column));
  const names = categoryLabels(texts, x.type, format);
  const keyOf = countedKeys();
  const parts = names.flatMap((label, row) => {
    const text = result.value(row, valueColumn);
    const value = toNumber(text);
    const name = texts[row] ?? null;
    const key = keyOf(name === null ? "null" : `text ${name}`);
    return text === null || value === null ? [] : [{ key, name: key === `text ${name ?? ""} 1` ? (name ?? "") : key, label, value, text }];
  });
  if (parts.some(({ value }) => value < 0)) {
    return incompatible(`A pie cannot show negative values, and "${valueName}" has some. A bar chart can.`);
  }
  if (parts.every(({ value }) => value === 0)) {
    return incompatible(`"${valueName}" adds up to nothing, so there are no parts to show.`);
  }
  if (parts.length < names.length) {
    notes.push(`${plural(names.length - parts.length, "row is", "rows are")} left out, because the value is NULL or not finite.`);
  }
  // Largest first. Few slices can be compared, so the small ones are added up.
  parts.sort((a, b) => b.value - a.value);
  const most = parts.length > colorSlots.length ? colorSlots.length - 1 : parts.length;
  const shown = parts.slice(0, most);
  const colors = assignColors(shown.map(({ name }) => name), undefined, known);
  const slices: Slice[] = shown.map(({ key, label, value, text }, index) => ({ key, label, value, text, color: colors[index] ?? "other" }));
  const rest = parts.slice(most);
  if (rest.length > 0) {
    slices.push({
      key: "other",
      label: others(rest.length),
      value: rest.reduce((sum, part) => sum + part.value, 0),
      text: combineValues(rest.map(({ text }) => text), "sum") ?? "",
      color: "other",
    });
  }
  return { state: "ready", notes, chart: { type: "pie", slices, labels: spec.labels === true, format } };
}

/** The part of a total, in percent. Of nothing, every part is 0%. */
export function percentage(value: number, total: number, decimals: 0 | 1): string {
  const format = new Intl.NumberFormat(browserLanguage(), { style: "percent", maximumFractionDigits: decimals });
  return format.format(total === 0 ? 0 : value / total);
}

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
  const names = chart.series.filter(({ key }) => !hidden.has(key)).map(({ label }) => label);
  const kind = { line: "Line", area: "Area", bar: "Bar", scatter: "Scatter" }[chart.type];
  return `${kind} chart of ${names.join(", ")} by ${chart.xLabel}, with ${plural(chart.x.length, "point", "points")}.`;
}
