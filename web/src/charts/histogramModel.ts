import { headingOf, isNumeric, type ResultSet, type Value } from "../results/resultSet";
import { compareNumbers, difference, rounded, stepsFrom } from "./decimal";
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

const toFinite = (text: Value | undefined) =>
  text === null || text === undefined || text === "" || !Number.isFinite(Number(text)) ? undefined : Number(text);
const plural = (n: number, one: string, many: string) => `${n.toLocaleString("en")} ${n === 1 ? one : many}`;
const incompatible = (reason: string): PreparedChart => ({ state: "incompatible", reason });

/**
 * Draws groups of equal width that PostgreSQL counted over every row, so a limit of rows never changes them. Nothing is counted
 * here: only the groups without a value, which the result leaves out, get their place.
 */
export function prepareHistogram(
  result: ResultSet,
  { format: formats, labels }: { format?: FormatSpec; labels?: boolean },
): PreparedChart {
  const [from, to, counts] = binColumns.map((name) => placeOf(result, name));
  if (!hasBins(result) || from === undefined || to === undefined || counts === undefined) {
    return incompatible(
      `A histogram draws groups that PostgreSQL counted: the columns ${binColumns.join(", ")}. In the query builder, choose "Distribution (histogram)" in the question. The guide has the SQL that returns them.`,
    );
  }
  if (result.partial === true) {
    return { state: "waiting" };
  }
  if (result.rowCount === 0) {
    return result.truncated ? incompatible("The first row is too large to be loaded.") : { state: "empty" };
  }
  const rows = Array.from({ length: result.rowCount }, (_, row) => ({
    row,
    start: toFinite(result.value(row, from)),
    end: toFinite(result.value(row, to)),
    count: toFinite(result.value(row, counts)),
  }));
  const bins = rows.flatMap(({ row, start, end, count }) =>
    start === undefined || end === undefined || count === undefined ? [] : [{ row, start, end, count }],
  );
  const others = rows.filter(({ start, end }) => start === undefined || end === undefined);
  const uncounted = rows.length - bins.length - others.length;
  // By their texts, because large numbers of JavaScript next to each other can be the same.
  bins.sort((a, b) => compareNumbers(result.value(a.row, from) ?? "", result.value(b.row, from) ?? ""));
  const [first] = bins;
  const last = bins.at(-1);
  if (first === undefined || last === undefined) {
    return incompatible("No row has a number, so there are no groups to draw.");
  }
  /** How far it is between two ends of the result. The texts are exact, and large numbers of JavaScript next to each other can be the same. */
  const between = (a: Value, b: Value) => Number(difference(b ?? "", a ?? "") ?? Number.NaN);
  const [firstStart, firstEnd] = [result.value(first.row, from), result.value(first.row, to)];
  const firstWidth = between(firstStart, firstEnd);
  // Ends that somebody worked out as double precision differ a little.
  const isNear = (a: number, b: number) => Math.abs(a - b) <= firstWidth * 1e-3;
  if (
    !(firstWidth > 0) ||
    bins.some(({ row }) => !isNear(between(result.value(row, from), result.value(row, to)), firstWidth))
  ) {
    return incompatible(
      "The groups of a histogram need the same width. With different ones, the bars would say something else than the numbers.",
    );
  }
  if (bins.some(({ count }) => count < 0)) {
    return incompatible("A histogram counts, and value_count has numbers below zero.");
  }
  const places = Math.round(between(firstStart, result.value(last.row, from)) / firstWidth) + 1;
  if (places > mostBins) {
    return incompatible(
      `From the first to the last value there are ${places.toLocaleString("en")} groups, and at most ${String(mostBins)} can be drawn. Choose a larger width, or filter out the values that are far away.`,
    );
  }
  const width = between(firstStart, result.value(last.row, to)) / places;
  const placed = bins.map((bin) => {
    const distance = between(firstStart, result.value(bin.row, from));
    const place = Math.round(distance / width);
    return { bin, place, isRight: isNear(place * width, distance) };
  });
  const at = new Map(placed.map(({ bin, place }) => [place, bin]));
  if (at.size < bins.length || placed.some(({ place, isRight }) => !isRight || place < 0 || place >= places)) {
    return incompatible(
      "Several rows are for the same numbers. A histogram needs one row for each group, without other columns that split them.",
    );
  }

  const format = createFormat(formats);
  const amounts = createFormat();
  const isRounded = ["double precision", "real"].includes(result.columns[from]?.type ?? "");
  // 0.1 + 0.2 is 0.30000000000000004 as a double precision. A thousandth of a group is enough.
  const decimals = Math.max(3 - Math.floor(Math.log10(width)), 0);
  const endAt = (index: number) => {
    const text = stepsFrom(firstStart ?? "", firstEnd ?? "", index) ?? "";
    return isRounded ? (stepsFrom(rounded(text, decimals), rounded(text, decimals), 0) ?? "") : text;
  };
  const largestEnd = Math.max(Math.abs(first.start), Math.abs(last.end));
  /** Whether JavaScript can tell the borders apart. */
  const isExact = largestEnd * 2 ** -50 < width * 0.01;
  const rangeOf = (index: number) => {
    const bin = at.get(index);
    const ends =
      bin === undefined ? [endAt(index), endAt(index + 1)] : [result.value(bin.row, from), result.value(bin.row, to)];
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
    joined: {
      from: first.start,
      to: first.start + places * width,
      edge: (index) => {
        const text = endAt(index);
        return isExact ? format.tick(Number(text), width, largestEnd) : format.number(text);
      },
    },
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
    series: [
      {
        key: "count",
        label,
        color: 1,
        isDense: false,
        form: "bar",
        overBars: false,
        stacks: false,
        right: false,
        format: amounts,
        numbers: indexes.map((index) => at.get(index)?.count ?? 0),
        valueAt: (index) => {
          const bin = at.get(index);
          return bin === undefined ? "0" : result.value(bin.row, counts);
        },
      },
    ],
    rows: indexes.map((index) => at.get(index)?.row ?? 0),
    partAt,
    labels: labels === true,
    goals: [],
    legend: false,
    titles: { x: what, y: "", right: "" },
    limits: { min: undefined, max: undefined },
    format: amounts,
  };
  return {
    state: "ready",
    notes: [
      ...(missing > 0 ? [`${plural(missing, "row without a value is", "rows without a value are")} not shown.`] : []),
      ...(uncounted > 0
        ? [
            `${plural(uncounted, "group has", "groups have")} no count and ${uncounted === 1 ? "is" : "are"} drawn as empty.`,
          ]
        : []),
    ],
    // A single value that is far away makes the groups too wide to say anything.
    ...(places >= 5 && compareNumbers(String(largest), String(all * 0.95)) >= 0
      ? {
          hints: [
            "Nearly all values fall into one group because a few are far away. Filter those out or set a smaller width.",
          ],
        }
      : {}),
    chart,
  };
}
