import { parseTime } from "../charts/format";
import { periodOf } from "../charts/periods";
import { writePeriod } from "./readable";
import type { Period, ResultSet } from "./resultSet";
import { isOldestFirst, latestRow, momentOf, timeColumn } from "./timeline";

/**
 * What tells people which row a key figure shows. The type FirstRow in internal/timeline is the same: reports use it. firstRowCases.json has
 * examples that the tests of both check. Visitors get less, see ResultSet.firstRow.
 */
export interface FirstRow {
  /** How many rows the result has. */
  rows: number;
  /** Whether it was cut after them. */
  more?: boolean;
  /** Whether the question itself can have left out others. Then nobody knows if there are any. */
  limited?: boolean;
  /** The date of the row, as PostgreSQL wrote it. */
  date?: string;
  /** What the dates were cut to. */
  period?: Period;
  place?: "oldest" | "latest";
  /** Whether the rows are in order and every one has a date of its own, so that they can be counted as months. */
  each?: boolean;
  /** Whether the period of the row is not over yet. */
  going_on?: boolean;
}

/** All rows must be there. */
export function firstRowOf(result: ResultSet): FirstRow {
  const rows = result.rowCount;
  const first: FirstRow = {
    rows,
    ...(result.truncated ? { more: true } : {}),
    ...(result.limited === true ? { limited: true } : {}),
  };
  const at = timeColumn(result.columns);
  const column = at === undefined ? undefined : result.columns[at];
  if (at === undefined || column === undefined) {
    return first;
  }
  const texts = Array.from({ length: rows }, (_, row) => result.value(row, at));
  const times = texts.map((text) => parseTime(text)?.instant);
  const isStrict = (compare: (before: number, next: number) => boolean) =>
    times.every((time, row) => time !== undefined && (row === 0 || compare(times[row - 1] ?? time, time)));
  const moment = momentOf(result);
  const period = periodOf(column, texts);
  const [date = null] = texts;
  const place = isOldestFirst(result, at, moment)
    ? "oldest"
    : times[0] !== undefined && latestRow(result, at, moment) === 0
      ? "latest"
      : undefined;
  return {
    ...first,
    ...(date === null || times[0] === undefined ? {} : { date }),
    ...(period === undefined ? {} : { period }),
    ...(place === undefined ? {} : { place }),
    ...(isStrict((before, next) => before < next) || isStrict((before, next) => before > next) ? { each: true } : {}),
    ...(period !== undefined && date !== null && moment.isGoingOn(date, period) ? { going_on: true } : {}),
  };
}

/** From which row a figure is, such as "Jul 2024, the oldest of 24 months", or undefined if there is only one. rowInWords in internal/reports writes the same. */
export function textOfFirstRow({
  rows,
  more = false,
  limited = false,
  date,
  period,
  place,
  each = false,
}: FirstRow): string | undefined {
  if (rows === 1 && !more) {
    return undefined; // Also with a limit: a question that asks for one row has chosen it.
  }
  // The next row can have the date of the last one again, and a limit can have left out nothing.
  const of = (unit: string) =>
    `${more && unit === "row" ? "more than " : more || limited ? "at least " : ""}${rows.toLocaleString("en")} ${unit}${rows === 1 ? "" : "s"}`;
  const unit = period ?? "date";
  const text = each
    ? `the ${place ?? "first"} of ${of(unit)}`
    : place !== undefined
      ? `the ${place} ${unit}, from the first of ${of("row")}`
      : `the first of ${of("row")}`;
  return date === undefined ? text.replace(/^t/, "T") : `${writePeriod(date, period)}, ${text}`;
}

/** Longer dates, such as those with a time, leave no room for anything else. */
const longestDate = 14;

/** Shorter forms of textOfFirstRow for a small card, such as "Oldest: Jul 2024" and "Oldest". The whole text is a press away. */
export function shortTextsOfFirstRow({
  rows,
  more = false,
  limited = false,
  date,
  period,
  place,
}: FirstRow): readonly string[] {
  const row = place === "oldest" ? "Oldest" : place === "latest" ? "Latest" : "First row";
  const written = date === undefined ? "" : writePeriod(date, period);
  if (written !== "" && written.length <= longestDate) {
    return [`${row}: ${written}`, row];
  }
  return place === undefined && !more && !limited ? [`First of ${rows.toLocaleString("en")} rows`, row] : [row];
}
