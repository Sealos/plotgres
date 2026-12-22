import { isNumeric, isTemporal, type ResultSet } from "../results/resultSet";

export type ChartType = "line" | "area" | "bar" | "pie" | "scatter";

/** A place in the palette, `--chart-1` to `--chart-8`. */
export type ColorSlot = 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8;
const colorSlots: readonly ColorSlot[] = [1, 2, 3, 4, 5, 6, 7, 8];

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
  /** The result column with the positions, or the names of the slices. */
  x: ColumnReference;
  series: readonly SeriesSpec[];
  /** Areas and bars only. */
  stacked?: boolean;
}

export interface Series {
  /** Stays the same when the result is refreshed. */
  key: string;
  column: number;
  label: string;
  color: ColorSlot;
  /** Numbers place the marks. Tooltips and tables use PostgreSQL's text. */
  numbers: readonly (number | null)[];
}

export interface Slice {
  /** Stays the same when the result is refreshed, unlike the rank of the slice. */
  key: string;
  label: string;
  value: number;
  /** PostgreSQL's text, except for the sum in "Other". */
  text: string;
  color: ColorSlot | "other";
}

export interface SeriesChart {
  type: Exclude<ChartType, "pie">;
  stacked: boolean;
  xAxis: "category" | "time" | "number";
  xLabel: string;
  xColumn: number;
  x: readonly (number | string)[];
  series: readonly Series[];
  /** The row of the result behind each point. */
  rows: readonly number[];
}

export interface PieChart {
  type: "pie";
  slices: readonly Slice[];
}

export type PreparedChart =
  | { state: "empty" }
  | { state: "incompatible"; reason: string }
  | { state: "ready"; chart: SeriesChart | PieChart; notes: readonly string[] };

/** The label of a category without a value, which differs from an empty text. */
const nullLabel = "NULL";
const emptyLabel = "(empty)";

const plural = (n: number, one: string, many: string) => (n === 1 ? `1 ${one}` : `${n.toLocaleString("en")} ${many}`);

/** Approximate, for positions only. PostgreSQL's NaN and Infinity have none. */
function toNumber(text: string | null): number | null {
  if (text === null || text === "") {
    return null;
  }
  const number = Number(text);
  return Number.isFinite(number) ? number : null;
}

interface PointInTime {
  /** Milliseconds, as if the clock time of the text were in UTC. */
  clock: number;
  /** Milliseconds. Differs from `clock` by the offset in the text. */
  instant: number;
}

/**
 * Milliseconds for "2026-01-31" or "2026-01-31 09:30:00.5+02". The axis
 * shows the clock time, the same as the text, whatever the time zone of the browser.
 * The instant is only for the order, see withoutGoingBack. Years before 1 or after 9999 are not placed.
 */
export function parseTime(text: string | null): PointInTime | null {
  const match = /^(\d{4})-(\d\d)-(\d\d)(?: (\d\d):(\d\d):(\d\d)(\.\d+)?(?:([+-])(\d\d)(?::(\d\d))?(?::(\d\d))?)?)?$/.exec(text ?? "");
  if (match === null) {
    return null;
  }
  const [, year, month, day, hour = "00", minute = "00", second = "00", fraction = "", sign = "+", ...offset] = match;
  const time = Date.parse(`${year ?? ""}-${month ?? ""}-${day ?? ""}T${hour}:${minute}:${second}Z`);
  if (Number.isNaN(time)) {
    return null;
  }
  const clock = time + Number(`0${fraction}`) * 1000;
  const [hours = 0, minutes = 0, seconds = 0] = offset.map((part: string | undefined) => Number(part ?? 0));
  const ahead = (hours * 3600 + minutes * 60 + seconds) * 1000;
  return { clock, instant: sign === "-" ? clock + ahead : clock - ahead };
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

/** Drops the time from timestamps that are all at midnight, as date_trunc makes them. */
function categoryLabels(texts: readonly (string | null)[], type: string): string[] {
  const midnight = / 00:00:00([+-][\d:]+)?$/;
  const short = type.startsWith("timestamp") && texts.every((text) => text === null || midnight.test(text));
  return texts.map((text) => {
    if (text === null) {
      return nullLabel;
    }
    if (text === "") {
      return emptyLabel;
    }
    // Quoted if it could be taken for one of the labels above.
    return text === nullLabel || text === emptyLabel ? `"${text}"` : short ? text.replace(midnight, "") : text;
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

/** A chart whose columns were found in the result. */
interface Located {
  x: { column: number; name: string; type: string };
  series: readonly { column: number; label: string; color: ColorSlot | undefined }[];
  stacked: boolean;
}

const incompatible = (reason: string): PreparedChart => ({ state: "incompatible", reason });

/** Decides what can be drawn, and says in words what cannot. */
export function prepareChart(result: ResultSet, spec: ChartSpec): PreparedChart {
  const { columns } = result;
  const namesakes = (name: string) => columns.filter((column) => column.name === name).length;

  if (spec.x === "") {
    return incompatible("Choose a column for the axis.");
  }
  for (const reference of [spec.x, ...spec.series.map(({ column }) => column)]) {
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
  const locate = (reference: ColumnReference) => {
    const column = typeof reference === "number" ? reference : columns.findIndex(({ name }) => name === reference);
    const { name = "", type = "" } = columns[column] ?? {};
    return { column, name: namesakes(name) > 1 ? `${name} (column ${String(column + 1)})` : name, type };
  };

  if (spec.series.length === 0) {
    return incompatible("Choose at least one column with numbers to draw.");
  }
  const series = spec.series.map((item) => ({ ...item, ...locate(item.column) }));
  const textual = series.find(({ type }) => !isNumeric(type));
  if (textual !== undefined) {
    return incompatible(
      `"${textual.name}" is ${textual.type}, and a chart needs numbers. Cast it to numeric or choose another column.`,
    );
  }
  if (result.rowCount === 0) {
    return { state: "empty" };
  }

  const located: Located = {
    x: locate(spec.x),
    series: series.map(({ column, name, label, color }) => ({ column, label: label ?? name, color })),
    stacked: spec.stacked === true,
  };
  return spec.type === "pie" ? preparePie(result, located) : prepareSeries(result, located, spec.type);
}

function prepareSeries(result: ResultSet, spec: Located, type: SeriesChart["type"]): PreparedChart {
  const { column: xColumn, name: xName, type: xType } = spec.x;
  const xAxis = type === "bar" ? "category" : isNumeric(xType) ? "number" : isTemporal(xType) ? "time" : "category";
  if (type === "scatter" && xAxis === "category") {
    return incompatible(
      `A scatter chart needs numbers or dates on its horizontal axis, and "${xName}" is ${xType}.`,
    );
  }

  const notes: string[] = [];
  const texts = Array.from({ length: result.rowCount }, (_, row) => result.value(row, xColumn));
  let x: (number | string)[];
  let rows = texts.map((_, row) => row);
  if (xAxis === "category") {
    x = categoryLabels(texts, xType);
  } else {
    const placed = texts.flatMap((text, row) => {
      if (xAxis === "time") {
        const time = parseTime(text);
        return time === null ? [] : [{ row, position: time.clock, order: time.instant }];
      }
      const position = toNumber(text);
      return position === null ? [] : [{ row, position, order: position }];
    });
    if (placed.length < rows.length) {
      notes.push(`${plural(rows.length - placed.length, "row is", "rows are")} not drawn, because "${xName}" has no position on the axis.`);
    }
    // A line through unsorted points would run back and forth.
    placed.sort((a, b) => a.order - b.order);
    rows = placed.map(({ row }) => row);
    x = withoutGoingBack(placed);
  }

  const shown = spec.series.slice(0, colorSlots.length);
  if (shown.length < spec.series.length) {
    notes.push(`Showing the first ${String(shown.length)} of ${String(spec.series.length)} series. The table has them all.`);
  }
  let gaps = 0;
  let inexact = xAxis === "number" ? rows.filter((row) => isInexact(result.value(row, xColumn))).length : 0;
  const keyOf = countedKeys();
  const series = shown.map(({ column, label, color }, index): Series => {
    const numbers = rows.map((row) => toNumber(result.value(row, column)));
    gaps += numbers.filter((number) => number === null).length;
    inexact += rows.filter((row) => isInexact(result.value(row, column))).length;
    const key = keyOf(result.columns[column]?.name ?? "");
    return { key, column, label, color: color ?? colorSlots[index] ?? 1, numbers };
  });
  if (series.every(({ numbers }) => numbers.every((number) => number === null))) {
    return incompatible("Every value to draw is NULL or not a finite number.");
  }
  if (gaps > 0) {
    notes.push(`${plural(gaps, "value is", "values are")} NULL or not finite, and left out as gaps.`);
  }
  if (inexact > 0) {
    notes.push(`${plural(inexact, "value is", "values are")} too large to be drawn exactly. The tooltip and the table are exact.`);
  }
  return {
    state: "ready",
    notes,
    chart: {
      type,
      stacked: spec.stacked && (type === "bar" || type === "area"),
      xAxis,
      xLabel: xName,
      xColumn,
      x,
      series,
      rows,
    },
  };
}

function preparePie(result: ResultSet, spec: Located): PreparedChart {
  const notes: string[] = [];
  const { column: valueColumn, label: valueName } = spec.series[0] ?? { column: 0, label: "" };
  if (spec.series.length > 1) {
    notes.push(`A pie shows one series. This one is "${valueName}".`);
  }
  const texts = Array.from({ length: result.rowCount }, (_, row) => result.value(row, spec.x.column));
  const names = categoryLabels(texts, spec.x.type);
  const keyOf = countedKeys();
  const parts = names.flatMap((label, row) => {
    const text = result.value(row, valueColumn);
    const value = toNumber(text);
    const name = texts[row] ?? null;
    const key = keyOf(name === null ? "null" : `text ${name}`);
    return text === null || value === null ? [] : [{ key, label, value, text }];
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
  const slices: Slice[] = parts
    .slice(0, most)
    .map((part, index) => ({ ...part, color: colorSlots[index] ?? "other" }));
  const rest = parts.slice(most);
  if (rest.length > 0) {
    const value = rest.reduce((sum, part) => sum + part.value, 0);
    slices.push({
      key: "other",
      label: `Other (${String(rest.length)})`,
      value,
      text: `about ${value.toLocaleString("en", { maximumSignificantDigits: 6 })}`,
      color: "other",
    });
  }
  return { state: "ready", notes, chart: { type: "pie", slices } };
}

/** The part of a total, in percent. Of nothing, every part is 0%. */
export function percentage(value: number, total: number, decimals: 0 | 1): string {
  const scale = 10 ** decimals;
  return `${String(total === 0 ? 0 : Math.round((value / total) * 100 * scale) / scale)}%`;
}

/** Whether only slices of zero are visible, so that a pie has nothing to draw. */
export function isBlank(chart: SeriesChart | PieChart, hidden: ReadonlySet<string>): boolean {
  return chart.type === "pie" && chart.slices.every(({ key, value }) => value === 0 || hidden.has(key));
}

/** What is visible of a chart, in one sentence, for people who cannot see it. */
export function describeChart(chart: SeriesChart | PieChart, hidden: ReadonlySet<string>): string {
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
