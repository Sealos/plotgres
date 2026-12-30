import { parseTime } from "../charts/format";
import { kindOf, type VisualizationType } from "../charts/kinds";
import { startOf } from "./readable";
import {
  isNumeric,
  isReference,
  isTemporal,
  type Period,
  type ResultColumn,
  type ResultSet,
  type Value,
} from "./resultSet";

/*
 * Whether a result is a time series, and which of its rows is the latest. internal/timeline does the same
 * for alerts and reports, and timelineCases.json has examples that the tests of both check.
 *
 * The rule: the latest row is the one with the latest date up to now. A period that has begun
 * counts, also while it is not over. A date after now does not count. But a time that is less than a minute
 * ahead does, because clocks differ, unless it is a whole minute: that is how periods and plans begin.
 */

/** How far other clocks can be ahead. */
const skew = 60_000;
const hasBegunAt = (time: number, now: number) => time <= now || (time < now + skew && time % 60_000 !== 0);

/** When a query ran, as far as it is known. */
export interface Moment {
  /** Whether a date is not after now. Undefined if that depends on a time zone that nobody told. */
  hasBegun: (text: Value) => boolean | undefined;
  /** Whether the period that begins with a date is not over yet. */
  isGoingOn: (text: Value, period: Period) => boolean;
}

/** The clock time of a moment in a time zone, as parseTime has it. Undefined if the browser does not know the time zone. */
export function clockIn(timeZone: string, instant: number): number | undefined {
  try {
    const parts = new Intl.DateTimeFormat("en", {
      timeZone,
      hourCycle: "h23",
      year: "numeric",
      month: "numeric",
      day: "numeric",
      hour: "numeric",
      minute: "numeric",
      second: "numeric",
    }).formatToParts(instant);
    const of = (name: Intl.DateTimeFormatPartTypes) => Number(parts.find(({ type }) => type === name)?.value);
    return Date.UTC(of("year"), of("month") - 1, of("day"), of("hour"), of("minute"), of("second"));
  } catch {
    return undefined;
  }
}

const hour = 3_600_000;
const hasOffset = (text: Value) => / .*[+-]\d\d(:\d\d)*$/.test(text ?? "");

/**
 * The time zone is that of the connection. Visitors with a public link do not learn it. Then the offset
 * of a text has to do, and without one, only what is so everywhere on earth. Ask it once for a
 * result: finding out what a clock shows in a time zone is slow.
 */
export function momentOf({ timeZone, askedAt }: Pick<ResultSet, "timeZone" | "askedAt">): Moment {
  const now = timeZone === undefined || askedAt === undefined ? undefined : clockIn(timeZone, askedAt);
  return {
    hasBegun: (text) => {
      const time = parseTime(text);
      if (time === null || askedAt === undefined) {
        return true;
      }
      if (hasOffset(text)) {
        return hasBegunAt(time.instant, askedAt);
      }
      if (now !== undefined) {
        return hasBegunAt(time.clock, now);
      }
      return time.clock <= askedAt - 12 * hour ? true : time.clock > askedAt + 14 * hour ? false : undefined;
    },
    isGoingOn: (text, period) => {
      const time = parseTime(text);
      if (time === null || askedAt === undefined) {
        return false;
      }
      const isAt = (clock: number) => startOf(clock, period) === startOf(time.clock, period);
      if (now !== undefined) {
        return isAt(now);
      }
      return hasOffset(text)
        ? isAt(askedAt + time.clock - time.instant)
        : isAt(askedAt - 12 * hour) && isAt(askedAt + 14 * hour);
    },
  };
}

/** What a question draws, if it is no table. */
export interface Axis {
  type: VisualizationType;
  x?: string | number | null | undefined;
  /** The goals of a chart that are a number, which an alert can have as its limits. */
  limits?: readonly { label: string; value: string }[];
}

/** Also money and durations, which charts do not draw. */
const isAmount = (type: string) => isNumeric(type) || type === "money" || type === "interval";

const isOnly = (columns: readonly ResultColumn[], name: string) =>
  columns.filter((column) => column.name === name).length === 1;

/**
 * The position of the column by which a result is a time series, as far as its columns tell. A list of things that
 * have a date is none: of invoices by their due date, the first ones matter. So it has to be the axis of a
 * chart, a date that the builder cut to a period, or the only column besides amounts. A text or a boolean beside
 * the date can belong to a series as well as to a list, so it is none.
 */
export function timeColumn(columns: readonly ResultColumn[], axis?: Axis): number | undefined {
  if (axis !== undefined && kindOf(axis.type).inOrder) {
    const { x } = axis;
    const at =
      typeof x === "number"
        ? x
        : typeof x === "string" && isOnly(columns, x)
          ? columns.findIndex(({ name }) => name === x)
          : -1;
    if (isTemporal(columns[at]?.type ?? "")) {
      return at;
    }
  }
  const cut = columns.findIndex(({ type, period }) => isTemporal(type) && period !== undefined);
  if (cut >= 0) {
    return cut;
  }
  const others = columns.flatMap(({ name, type }, index) => (isAmount(type) && !isReference(name) ? [] : [index]));
  const [only] = others;
  return others.length === 1 && only !== undefined && isTemporal(columns[only]?.type ?? "") ? only : undefined;
}

/** What the dates of a column say, row by row. */
function datesOf(result: ResultSet, column: number) {
  const texts = Array.from({ length: result.rowCount }, (_, row) => result.value(row, column));
  const times = texts.map((text) => parseTime(text)?.instant);
  const dated = times.filter((time) => time !== undefined);
  const isInOrder = (compare: (before: number, next: number) => boolean) =>
    dated.every((time, index) => index === 0 || compare(dated[index - 1] ?? time, time));
  return {
    texts,
    times,
    rises: isInOrder((before, next) => before <= next),
    falls: isInOrder((before, next) => before >= next),
    hasSeveral: dated.length > 1 && dated[0] !== dated.at(-1),
    isEndless: texts.includes("infinity"),
  };
}

/**
 * The name of the column by which a result is a time series: periods of the builder always are, and other dates
 * if they are in order. A single row, such as a count with the last date, is none.
 */
export function seriesBy(result: ResultSet, axis?: Axis): string | undefined {
  const at = timeColumn(result.columns, axis);
  const column = at === undefined ? undefined : result.columns[at];
  if (at === undefined || column === undefined || column.name === "" || !isOnly(result.columns, column.name)) {
    return undefined;
  }
  if (column.period !== undefined) {
    return column.name;
  }
  const { rises, falls, hasSeveral, isEndless } = datesOf(result, at);
  return (rises || falls) && hasSeveral && !isEndless ? column.name : undefined;
}

/** Whether no row is older than the first one, although there is a later one up to now. */
export function isOldestFirst(result: ResultSet, column: number, moment: Moment): boolean {
  const { texts, times } = datesOf(result, column);
  const [first] = times;
  return (
    first !== undefined &&
    times.every((time) => time === undefined || time >= first) &&
    times.some((time, row) => time !== undefined && time > first && moment.hasBegun(texts[row] ?? null) !== false)
  );
}

/**
 * The name of the column by which the first row is the oldest one, so that an alert should not read it without a
 * word. If the result can be a time series, only its own dates count.
 */
export function oldestBy(result: ResultSet, axis?: Axis): string | undefined {
  const { columns } = result;
  const moment = momentOf(result);
  const isNamed = (at: number) => columns[at]?.name !== "" && isOnly(columns, columns[at]?.name ?? "");
  const isDated = (at: number) => datesOf(result, at).times.some((time) => time !== undefined);
  const series = timeColumn(columns, axis);
  const candidates =
    series !== undefined && isNamed(series) && isDated(series)
      ? [series]
      : columns.flatMap(({ type }, at) => (isTemporal(type) && isNamed(at) ? [at] : []));
  const found = candidates.find((at) => isOldestFirst(result, at, moment));
  return found === undefined ? undefined : columns[found]?.name;
}

/**
 * The latest row, or undefined if nobody can say which one that is. In a result with a limit, it is known only if
 * the question sorts by this column before anything else, with the newest first, and the rows went on to an older date.
 */
export function latestRow(result: ResultSet, column: number, moment: Moment): number | undefined {
  const isCut = result.truncated || result.limited === true;
  const { texts, times, falls, isEndless } = datesOf(result, column);
  // There is nothing to choose, for example for a count and the last date of nothing.
  if (result.rowCount === 1 && times[0] === undefined && !isEndless && !isCut) {
    return 0;
  }
  if (isEndless) {
    return undefined;
  }
  let [certain, possible, hasLater] = [-1, -1, false];
  const isAfter = (row: number, other: number) => other < 0 || (times[row] ?? 0) > (times[other] ?? 0);
  for (const [row, time] of times.entries()) {
    if (time === undefined) {
      continue;
    }
    const begun = moment.hasBegun(texts[row] ?? null);
    if (begun === false) {
      hasLater = true;
    } else {
      possible = isAfter(row, possible) ? row : possible;
      certain = begun === true && isAfter(row, certain) ? row : certain;
    }
  }
  // Without a time zone, today can be tomorrow. A series that ends with such a date ends now.
  if (possible < 0 || (possible !== certain && hasLater)) {
    return undefined;
  }
  // If the question asks for the newest row alone, it has chosen between several with the same date.
  const isLatestThere =
    result.columns[column]?.newest_first === true &&
    falls &&
    ((result.rowCount === 1 && !result.truncated) ||
      times.some((time, row) => row > possible && time !== times[possible]));
  return isCut && !isLatestThere ? undefined : possible;
}
