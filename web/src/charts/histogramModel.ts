import { headingOf, isNumeric, type ResultSet, type Value } from "../results/resultSet";
import { compareNumbers } from "./decimal";
import { createFormat, type FormatSpec } from "./format";
import { binColumns } from "./kinds";
import type { PreparedChart, SeriesChart } from "./model";
import type { ChartPart } from "./part";

/** More groups than this cannot be told apart, and most of them would be empty. */
const mostBins = 500;

const placeOf = ({ columns }: Pick<ResultSet, "columns">, name: string) => {
  const found = columns.flatMap((column, index) => (column.name === name ? [index] : []));
  return found.length === 1 ? found[0] : undefined;
};

/** Whether a result has the groups that PostgreSQL counted. */
export const hasBins = (result: Pick<ResultSet, "columns">) =>
  binColumns.every((name) => {
    const at = placeOf(result, name);
    return at !== undefined && isNumeric(result.columns[at]?.type ?? "");
  });

const toFinite = (text: Value | undefined) => (text === null || text === undefined || text === "" || !Number.isFinite(Number(text)) ? undefined : Number(text));
const plural = (n: number, one: string, many: string) => `${n.toLocaleString("en")} ${n === 1 ? one : many}`;
const incompatible = (reason: string): PreparedChart => ({ state: "incompatible", reason });

/** 3 times 0.1 is a little more than 0.3. */
const written = (number: number) => {
  const short = Number(number.toPrecision(12));
  return short.toLocaleString("en", { useGrouping: false, maximumFractionDigits: 20 });
};

/**
 * Draws groups of equal width that PostgreSQL counted over every row, so a limit of rows never changes them. Nothing is counted
 * here: only the groups without a value, which the result leaves out, get their place.
 */
export function prepareHistogram(result: ResultSet, { format: formats, labels }: { format?: FormatSpec; labels?: boolean }): PreparedChart {
  const [from, to, counts] = binColumns.map((name) => placeOf(result, name));
  if (!hasBins(result) || from === undefined || to === undefined || counts === undefined) {
    return incompatible(`A histogram draws groups that PostgreSQL counted: the columns ${binColumns.join(", ")}. In the query builder, choose "Distribution (histogram)" in the question. The guide has the SQL that returns them.`);
  }
  if (result.partial === true) {
    return { state: "waiting" };
  }
  if (result.rowCount === 0) {
    return result.truncated ? incompatible("The first row is too large to be loaded.") : { state: "empty" };
  }
  const rows = Array.from({ length: result.rowCount }, (_, row) => ({
    row, start: toFinite(result.value(row, from)), end: toFinite(result.value(row, to)), count: toFinite(result.value(row, counts)),
  }));
  const bins = rows.flatMap(({ row, start, end, count }) => (start === undefined || end === undefined || count === undefined ? [] : [{ row, start, end, count }]));
  const others = rows.filter(({ start, end }) => start === undefined || end === undefined);
  const uncounted = rows.length - bins.length - others.length;
  bins.sort((a, b) => a.start - b.start);
  const [first] = bins;
  const last = bins.at(-1);
  if (first === undefined || last === undefined) {
    return incompatible("No row has a number, so there are no groups to draw.");
  }
  const width = first.end - first.start;
  // Rounding makes ends that are next to each other differ a little.
  const isNear = (a: number, b: number) => Math.abs(a - b) <= Math.max(width * 1e-6, Math.max(Math.abs(a), Math.abs(b)) * 1e-12);
  if (width <= 0 || bins.some(({ start, end }) => !isNear(end - start, width))) {
    return incompatible("The groups of a histogram need the same width. With different ones, the bars would say something else than the numbers.");
  }
  if (bins.some(({ count }) => count < 0)) {
    return incompatible("A histogram counts, and value_count has numbers below zero.");
  }
  const places = Math.round((last.start - first.start) / width) + 1;
  if (places > mostBins) {
    return incompatible(`From the first to the last value there are ${places.toLocaleString("en")} groups, and at most ${String(mostBins)} can be drawn. Choose a larger width, or filter out the values that are far away.`);
  }
  const at = new Map(bins.map((bin) => [Math.round((bin.start - first.start) / width), bin]));
  if (at.size < bins.length || bins.some(({ start }) => !isNear(first.start + Math.round((start - first.start) / width) * width, start))) {
    return incompatible("Several rows are for the same numbers. A histogram needs one row for each group, without other columns that split them.");
  }

  const format = createFormat(formats);
  const amounts = createFormat();
  const rangeOf = (index: number) => {
    const bin = at.get(index);
    const start = first.start + index * width;
    const ends = bin === undefined ? [written(start), written(start + width)] : [result.value(bin.row, from), result.value(bin.row, to)];
    return ends.map((end) => format.number(end ?? "")).join(" to ");
  };
  const indexes = Array.from({ length: places }, (_, index) => index);
  const countColumn = result.columns[counts];
  const label = countColumn?.title ?? "Number of rows";
  const heading = result.columns[from] === undefined ? "" : headingOf(result.columns[from]);
  /** "From total" in a question of the builder. */
  const what = heading === binColumns[0] ? "" : heading.replace(/^From /, "");
  const partAt = (index: number): ChartPart | undefined => {
    const bin = at.get(index);
    return bin && { result, rows: [bin.row], places: [from, to], column: counts, label: rangeOf(index) };
  };
  const missing = others.reduce((sum, { count = 0 }) => sum + count, 0);
  const all = bins.reduce((sum, { count }) => sum + count, 0);
  const largest = bins.reduce((most, { count }) => Math.max(most, count), 0);
  const chart: SeriesChart = {
    type: "bar",
    joined: { from: first.start, to: first.start + places * width },
    stacked: false,
    goingOn: undefined,
    periodText: rangeOf,
    latest: undefined,
    summarizeFor: undefined,
    xAxis: "category",
    xLabel: what === "" ? "Values" : what,
    x: indexes.map(rangeOf),
    keepWhole: true,
    areDays: false,
    dates: undefined,
    overTime: false,
    xText: rangeOf,
    series: [{
      key: "count", label, color: 1, isDense: false, form: "bar", overBars: false, stacks: false, right: false, format: amounts,
      numbers: indexes.map((index) => at.get(index)?.count ?? 0),
      valueAt: (index) => {
        const bin = at.get(index);
        return bin === undefined ? "0" : result.value(bin.row, counts);
      },
    }],
    rows: indexes.map((index) => at.get(index)?.row ?? 0),
    partAt,
    labels: labels === true,
    goals: [],
    legend: false,
    titles: { x: what, y: "", right: "" },
    limits: { min: undefined, max: undefined },
    format: amounts,
    edges: format,
  };
  return {
    state: "ready",
    notes: [
      ...(missing > 0 ? [`${plural(missing, "row has", "rows have")} no number, and ${missing === 1 ? "is" : "are"} in no group.`] : []),
      ...(uncounted > 0 ? [`${plural(uncounted, "group has", "groups have")} no count, and ${uncounted === 1 ? "is" : "are"} drawn as empty.`] : []),
    ],
    // A single value that is far away makes the groups too wide to say anything.
    ...(places >= 5 && compareNumbers(String(largest), String(all * 0.95)) >= 0
      ? { hints: ["Nearly all values are in one group, because a few are far away from them. Filter those out, or choose a smaller width."] }
      : {}),
    chart,
  };
}
