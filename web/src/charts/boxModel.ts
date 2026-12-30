import { headingOf, isNumeric, type ResultSet, type Value } from "../results/resultSet";
import { categoryLabels, createFormat, type Format } from "./format";
import { boxColumns } from "./kinds";
import type { ChartSpec, ColumnReference, PreparedChart } from "./model";
import type { ChartPart } from "./part";

/** What PostgreSQL worked out of the numbers of a group, as places on the scale from 0 to 1 and as texts. */
export interface OneBox {
  label: string;
  low: Mark;
  q1: Mark;
  median: Mark;
  q3: Mark;
  high: Mark;
  /** Those that the result has and that are between the ends, which can be fewer than there are. */
  outliers: readonly number[];
  outlierCount: number;
  valueCount: number;
  part: ChartPart;
}

export interface Mark {
  at: number;
  text: string;
}

export interface BoxPlot {
  type: "boxplot";
  /** What was measured, as the result says it: "Median of total". */
  label: string;
  /** What the boxes are of. Empty for a single one. */
  xLabel: string;
  boxes: readonly OneBox[];
  ticks: readonly Mark[];
}

/** More are not compared by anybody, and each has many elements of the page. */
export const mostBoxes = 60;

const named = ({ columns }: Pick<ResultSet, "columns">, name: string) =>
  columns.flatMap((column, index) => (column.name === name ? [{ ...column, index }] : []));

/** Whether a result has all of them, each one once. */
export const hasBoxes = (result: Pick<ResultSet, "columns">) =>
  boxColumns.every((name) => {
    const found = named(result, name);
    return found.length === 1 && (name === "outliers" || isNumeric(found[0]?.type ?? ""));
  });

/** The column that most likely names the boxes: the first one of the others. */
export const groupOfBoxes = ({ columns }: Pick<ResultSet, "columns">) =>
  columns.find(({ name }) => !(boxColumns as readonly string[]).includes(name))?.name;

/** The numbers of an array of PostgreSQL or of JSON. Undefined if it is something else. */
export function readNumbers(text: Value): readonly number[] | undefined {
  if (text === null) {
    return [];
  }
  const inside = /^\s*(?:\{([^{}]*)\}|\[([^[\]]*)\])\s*$/.exec(text);
  if (inside === null) {
    return undefined;
  }
  const parts = (inside[1] ?? inside[2] ?? "")
    .split(",")
    .map((part) => part.trim())
    .filter((part) => part !== "" && part.toLowerCase() !== "null");
  const numbers = parts.map((part) => Number(part.replace(/^"(.*)"$/, "$1")));
  return numbers.some((number) => Number.isNaN(number)) ? undefined : numbers.filter(Number.isFinite);
}

/** Ends and steps that people would write on a scale. */
export function scaleOf(
  least: number,
  most: number,
  { yMin, yMax }: Pick<ChartSpec, "yMin" | "yMax">,
): { low: number; high: number; ticks: readonly number[] } {
  const to = yMax ?? most;
  // An end that was chosen can be below everything there is.
  const from = yMin ?? (yMax !== undefined && least >= yMax ? yMax - Math.max(Math.abs(yMax), 1) : least);
  const span = to > from ? to - from : Math.max(Math.abs(from), 1);
  const power = 10 ** Math.floor(Math.log10(span / 4));
  const step = ([1, 2, 5, 10].find((digit) => span / 4 <= digit * power * (1 + 1e-9)) ?? 10) * power;
  const [first, last] = [Math.floor(from / step + 1e-9), Math.ceil((to > from ? to : from + span) / step - 1e-9)];
  // 3 times 0.1 is a little more than 0.3.
  const tickAt = (index: number) => Number((index * step).toPrecision(12));
  // An end that nobody chose is never inside of what is drawn, however it is rounded.
  const low = yMin ?? Math.min(tickAt(first), from);
  const high = Math.max(yMax ?? Math.max(tickAt(last), to), low + step * 1e-6);
  const ticks = Array.from({ length: Math.min(last - first + 1, 12) }, (_, index) => tickAt(first + index)).filter(
    (tick) => tick >= low && tick <= high,
  );
  return { low, high, ticks };
}

const nameOf = (reference: ColumnReference, { columns }: ResultSet) =>
  typeof reference === "number" ? reference : columns.findIndex(({ name }) => name === reference);

/** Draws what PostgreSQL worked out. The rows themselves never come to the browser, so nothing is calculated here. */
export function prepareBoxes(
  result: ResultSet,
  { x, yMin, yMax, format: formats }: Pick<ChartSpec, "x" | "yMin" | "yMax" | "format">,
): PreparedChart {
  if (!hasBoxes(result)) {
    return {
      state: "incompatible",
      reason: `A box plot draws what PostgreSQL worked out: the columns ${boxColumns.join(", ")}. In the query builder, choose "Distribution (box plot)" in the question. The guide has the SQL that returns them.`,
    };
  }
  const place = x === "" ? undefined : nameOf(x, result);
  if (
    place !== undefined &&
    (result.columns[place] === undefined || (typeof x === "string" && named(result, x).length > 1))
  ) {
    return {
      state: "incompatible",
      reason: `The result has no column named "${String(x)}", or several. Choose another one.`,
    };
  }
  if (result.partial === true) {
    return { state: "waiting" };
  }
  if (result.rowCount === 0) {
    return result.truncated
      ? { state: "incompatible", reason: "The first row is too large to be loaded." }
      : { state: "empty" };
  }
  const at = Object.fromEntries(boxColumns.map((name) => [name, named(result, name)[0]?.index ?? 0])) as Record<
    (typeof boxColumns)[number],
    number
  >;
  // Without names, nobody could tell several boxes apart.
  const most = place === undefined ? 1 : mostBoxes;
  const rows = Array.from({ length: Math.min(result.rowCount, most) }, (_, row) => row);
  const read = rows.flatMap((row) => {
    const [low, q1, median, q3, high] = (["low", "q1", "median", "q3", "high"] as const).map((name) => {
      const text = result.value(row, at[name]);
      return text === null || text === "" ? Number.NaN : Number(text);
    }) as [number, number, number, number, number];
    const outliers = readNumbers(result.value(row, at.outliers));
    const isInOrder = low <= q1 && q1 <= median && median <= q3 && q3 <= high; // False with NaN.
    return isInOrder && Number.isFinite(low) && Number.isFinite(high) && outliers !== undefined
      ? [{ row, low, q1, median, q3, high, outliers }]
      : [];
  });
  if (read.length === 0) {
    return {
      state: "incompatible",
      reason:
        "No row has a box: low, q1, median, q3 and high have to be numbers that do not get smaller, and outliers an array of numbers.",
    };
  }
  const numbers = read.flatMap(({ low, high, outliers }) => [low, high, ...outliers]);
  const ends = scaleOf(
    numbers.reduce((a, b) => Math.min(a, b)),
    numbers.reduce((a, b) => Math.max(a, b)),
    { ...(yMin === undefined ? {} : { yMin }), ...(yMax === undefined ? {} : { yMax }) },
  );
  // Quartiles can have many digits that say nothing. A thousandth of the scale cannot be seen.
  // Only digits after the point are left out, and a small number keeps three that say something.
  const digits = Math.min(Math.max(3 - Math.floor(Math.log10(ends.high - ends.low)), 2), 12);
  const known = new Map<number, Format>();
  const write = (text: string) => {
    const size = Math.abs(Number(text));
    const own = size > 0 && size < 1 ? Math.min(Math.max(2 - Math.floor(Math.log10(size)), digits), 100) : digits;
    const format = known.get(own) ?? createFormat(formats, undefined, own);
    known.set(own, format);
    return format.number(text);
  };
  const shareOf = (number: number) => (number - ends.low) / (ends.high - ends.low);
  const isInside = (number: number) => number >= ends.low && number <= ends.high;
  const placeOf = (number: number) => Math.min(Math.max(shareOf(number), 0), 1);
  /** With the text of PostgreSQL, because numbers of JavaScript have fewer digits than some of it. */
  const mark = (row: number, name: "low" | "q1" | "median" | "q3" | "high"): Mark => {
    const text = result.value(row, at[name]) ?? "";
    return { at: placeOf(Number(text)), text: write(text) };
  };
  const group = place === undefined ? undefined : result.columns[place];
  const names =
    group === undefined || place === undefined
      ? undefined
      : categoryLabels(
          Array.from({ length: result.rowCount }, (_, row) => result.value(row, place)),
          group.type,
          createFormat(formats).forPeriod(group.period),
        );
  const boxes = read.map(({ row, outliers }): OneBox => ({
    label: names?.[row] ?? "",
    low: mark(row, "low"),
    q1: mark(row, "q1"),
    median: mark(row, "median"),
    q3: mark(row, "q3"),
    high: mark(row, "high"),
    outliers: outliers.filter(isInside).map(shareOf),
    outlierCount: Math.max(Number(result.value(row, at.outlier_count) ?? 0), outliers.length),
    valueCount: Number(result.value(row, at.value_count) ?? 0),
    part: {
      result,
      rows: [row],
      places: place === undefined ? [] : [place],
      column: at.median,
      ...(names === undefined ? {} : { label: names[row] ?? "" }),
    },
  }));
  const missing = rows.length - read.length;
  const hidden = read.filter(({ low, high }) => !isInside(low) || !isInside(high)).length;
  const hiddenOutliers = read.reduce(
    (sum, { outliers }) => sum + outliers.filter((number) => !isInside(number)).length,
    0,
  );
  const notDrawn =
    boxes.reduce((sum, { outlierCount }) => sum + outlierCount, 0) -
    read.reduce((sum, { outliers }) => sum + outliers.length, 0);
  const count = (n: number, one: string, many: string) => `${n.toLocaleString("en")} ${n === 1 ? one : many}`;
  return {
    state: "ready",
    notes: [
      ...(place === undefined && result.rowCount > 1
        ? [
            `From the first of ${result.rowCount.toLocaleString("en")} rows. Choose the column that names the boxes to see all.`,
          ]
        : []),
      ...(place !== undefined && result.rowCount > mostBoxes
        ? [
            `Showing the first ${String(mostBoxes)} of ${result.rowCount.toLocaleString("en")} boxes. The table has them all.`,
          ]
        : []),
      ...(missing > 0
        ? [`${count(missing, "row has", "rows have")} no box, because its numbers are missing or not in order.`]
        : []),
      ...(notDrawn > 0
        ? [
            `Only the furthest outliers are drawn. ${count(notDrawn, "more is", "more are")} between them and the whiskers.`,
          ]
        : []),
      ...(hidden > 0
        ? [
            `${count(hidden, "box goes", "boxes go")} beyond the ends that were chosen, and is cut there.`.replace(
              "boxes go beyond the ends that were chosen, and is",
              "boxes go beyond the ends that were chosen, and are",
            ),
          ]
        : []),
      ...(hiddenOutliers > 0
        ? [`${count(hiddenOutliers, "outlier is", "outliers are")} beyond the ends that were chosen.`]
        : []),
    ],
    chart: {
      type: "boxplot",
      label: headingOf(result.columns[at.median] ?? { name: "median" }),
      xLabel: group === undefined ? "" : headingOf(group),
      boxes,
      ticks: ends.ticks.map((tick) => ({ at: placeOf(tick), text: write(String(tick)) })),
    },
  };
}
