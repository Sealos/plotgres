import { isNumeric, isTemporal, type ResultSet } from "../results/resultSet";

export type ChartType = "line" | "area" | "bar" | "pie" | "scatter";

/** A place in the palette, `--chart-1` to `--chart-8`. */
export type ColorSlot = 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8;
const colorSlots: readonly ColorSlot[] = [1, 2, 3, 4, 5, 6, 7, 8];

export interface SeriesSpec {
  /** The name of the result column with the values. */
  column: string;
  label?: string;
  color?: ColorSlot;
}

export interface ChartSpec {
  type: ChartType;
  /** The result column with the positions, or the names of the slices. */
  x: string;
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

/**
 * Milliseconds for "2026-01-31" or "2026-01-31 09:30:00.5+02". The offset is
 * ignored on purpose: the axis shows the same clock time as the text, whatever the
 * time zone of the browser. Years before 1 or after 9999 are not placed.
 */
export function clockTime(text: string | null): number | null {
  const match = /^(\d{4})-(\d\d)-(\d\d)(?: (\d\d):(\d\d):(\d\d)(\.\d+)?(?:[+-][\d:]+)?)?$/.exec(text ?? "");
  if (match === null) {
    return null;
  }
  const [, year, month, day, hour = "00", minute = "00", second = "00", fraction = ""] = match;
  const time = Date.parse(`${year ?? ""}-${month ?? ""}-${day ?? ""}T${hour}:${minute}:${second}Z`);
  return Number.isNaN(time) ? null : time + Number(`0${fraction}`) * 1000;
}

/** Drops the time from timestamps that are all at midnight, as date_trunc makes them. */
function categoryLabels(texts: readonly (string | null)[], type: string): string[] {
  const midnight = / 00:00:00([+-][\d:]+)?$/;
  const short = type.startsWith("timestamp") && texts.every((text) => text === null || midnight.test(text));
  return texts.map((text) =>
    text === null ? nullLabel : text === "" ? emptyLabel : short ? text.replace(midnight, "") : text,
  );
}

/** Decides what can be drawn, and says in words what cannot. */
export function prepareChart(result: ResultSet, spec: ChartSpec): PreparedChart {
  const incompatible = (reason: string): PreparedChart => ({ state: "incompatible", reason });
  const find = (name: string) => result.columns.findIndex((column) => column.name === name);

  const xColumn = find(spec.x);
  const missing = [spec.x, ...spec.series.map((series) => series.column)].find((name) => find(name) < 0);
  if (missing !== undefined) {
    return incompatible(`The result has no column named "${missing}". Choose another one.`);
  }
  if (spec.series.length === 0) {
    return incompatible("Choose at least one column with numbers to draw.");
  }
  const textual = spec.series.find(({ column }) => !isNumeric(result.columns[find(column)]?.type ?? ""));
  if (textual !== undefined) {
    const type = result.columns[find(textual.column)]?.type ?? "";
    return incompatible(`"${textual.column}" is ${type}, and a chart needs numbers. Cast it to numeric or choose another column.`);
  }
  if (result.rowCount === 0) {
    return { state: "empty" };
  }

  return spec.type === "pie" ? preparePie(result, spec, xColumn) : prepareSeries(result, spec, spec.type, xColumn);
}

function prepareSeries(
  result: ResultSet,
  spec: ChartSpec,
  type: SeriesChart["type"],
  xColumn: number,
): PreparedChart {
  const xType = result.columns[xColumn]?.type ?? "";
  const xAxis = type === "bar" ? "category" : isNumeric(xType) ? "number" : isTemporal(xType) ? "time" : "category";
  if (type === "scatter" && xAxis === "category") {
    return {
      state: "incompatible",
      reason: `A scatter chart needs numbers or dates on its horizontal axis, and "${spec.x}" is ${xType}.`,
    };
  }

  const notes: string[] = [];
  const texts = Array.from({ length: result.rowCount }, (_, row) => result.value(row, xColumn));
  let x: (number | string)[];
  let rows = texts.map((_, row) => row);
  if (xAxis === "category") {
    x = categoryLabels(texts, xType);
  } else {
    const positions = texts.map(xAxis === "time" ? clockTime : toNumber);
    const placed = rows.flatMap((row) => {
      const position = positions[row];
      return position == null ? [] : [{ row, position }];
    });
    if (placed.length < rows.length) {
      notes.push(`${plural(rows.length - placed.length, "row is", "rows are")} not drawn, because "${spec.x}" has no position on the axis.`);
    }
    // A line through unsorted points would run back and forth.
    placed.sort((a, b) => a.position - b.position);
    rows = placed.map(({ row }) => row);
    x = placed.map(({ position }) => position);
  }

  const shown = spec.series.slice(0, colorSlots.length);
  if (shown.length < spec.series.length) {
    notes.push(`Showing the first ${String(shown.length)} of ${String(spec.series.length)} series. The table has them all.`);
  }
  let gaps = 0;
  const series = shown.map((item, index): Series => {
    const column = result.columns.findIndex(({ name }) => name === item.column);
    const numbers = rows.map((row) => toNumber(result.value(row, column)));
    gaps += numbers.filter((number) => number === null).length;
    return { key: item.column, column, label: item.label ?? item.column, color: item.color ?? colorSlots[index] ?? 1, numbers };
  });
  if (series.every(({ numbers }) => numbers.every((number) => number === null))) {
    return { state: "incompatible", reason: "Every value to draw is NULL or not a finite number." };
  }
  if (gaps > 0) {
    notes.push(`${plural(gaps, "value is", "values are")} NULL or not finite, and left out as gaps.`);
  }
  return {
    state: "ready",
    notes,
    chart: {
      type,
      stacked: spec.stacked === true && (type === "bar" || type === "area"),
      xAxis,
      xLabel: spec.x,
      xColumn,
      x,
      series,
      rows,
    },
  };
}

function preparePie(result: ResultSet, spec: ChartSpec, xColumn: number): PreparedChart {
  const notes: string[] = [];
  const valueName = spec.series[0]?.column ?? "";
  const valueColumn = result.columns.findIndex(({ name }) => name === valueName);
  if (spec.series.length > 1) {
    notes.push(`A pie shows one series. This one is "${valueName}".`);
  }
  const names = categoryLabels(
    Array.from({ length: result.rowCount }, (_, row) => result.value(row, xColumn)),
    result.columns[xColumn]?.type ?? "",
  );
  const parts = names.flatMap((label, row) => {
    const text = result.value(row, valueColumn);
    const value = toNumber(text);
    return text === null || value === null ? [] : [{ label, value, text }];
  });
  if (parts.some(({ value }) => value < 0)) {
    return { state: "incompatible", reason: `A pie cannot show negative values, and "${valueName}" has some. A bar chart can.` };
  }
  if (parts.every(({ value }) => value === 0)) {
    return { state: "incompatible", reason: `"${valueName}" adds up to nothing, so there are no parts to show.` };
  }
  if (parts.length < names.length) {
    notes.push(`${plural(names.length - parts.length, "row is", "rows are")} left out, because the value is NULL or not finite.`);
  }
  // Largest first. Few slices can be compared, so the small ones are added up.
  parts.sort((a, b) => b.value - a.value);
  const most = parts.length > colorSlots.length ? colorSlots.length - 1 : parts.length;
  const slices: Slice[] = parts
    .slice(0, most)
    .map((part, index) => ({ ...part, key: `slice ${part.label}`, color: colorSlots[index] ?? "other" }));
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

/** What a chart shows, in one sentence, for people who cannot see it. */
export function describeChart(chart: SeriesChart | PieChart): string {
  if (chart.type === "pie") {
    const total = chart.slices.reduce((sum, slice) => sum + slice.value, 0);
    const parts = chart.slices.map(({ label, value }) => `${label} ${String(Math.round((value / total) * 100))}%`);
    return `Pie chart. ${parts.join(", ")}.`;
  }
  const kind = { line: "Line", area: "Area", bar: "Bar", scatter: "Scatter" }[chart.type];
  return `${kind} chart of ${chart.series.map(({ label }) => label).join(", ")} by ${chart.xLabel}, with ${plural(chart.x.length, "point", "points")}.`;
}
