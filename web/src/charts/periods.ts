import { startOf } from "../results/readable";
import { isTemporal, type Period, type ResultColumn, type ResultSet, type Value } from "../results/resultSet";
import { parseTime } from "./format";

const largestFirst: readonly Period[] = ["year", "quarter", "month", "week", "day", "hour"];
const hours: Record<Period, number> = { hour: 1, day: 24, week: 168, month: 730, quarter: 2190, year: 8766 };

/**
 * What the dates of a column were cut to. The builder says so. In SQL, dates that are all the start
 * of a period, and of which two follow each other, were cut most likely: GROUP BY date_trunc is how a
 * series is made. Undefined if nothing speaks for it.
 */
export function periodOf({ type, period }: ResultColumn, texts: readonly Value[]): Period | undefined {
  if (period !== undefined || !isTemporal(type)) {
    return period;
  }
  const clocks = [...new Set(texts.flatMap((text) => parseTime(text)?.clock ?? []))].sort((a, b) => a - b);
  if (clocks.length < 3) {
    return undefined;
  }
  return largestFirst.find((each) => clocks.every((clock) => startOf(clock, each) === clock) &&
    clocks.some((clock, index) => index > 0 && startOf(clock - 1, each) === clocks[index - 1]));
}

/** The clock time of a moment in a time zone, as parseTime has it. Undefined if the browser does not know the time zone. */
function clockIn(timeZone: string, instant: number): number | undefined {
  try {
    const parts = new Intl.DateTimeFormat("en", {
      timeZone, hourCycle: "h23", year: "numeric", month: "numeric", day: "numeric", hour: "numeric", minute: "numeric", second: "numeric",
    }).formatToParts(instant);
    const of = (name: Intl.DateTimeFormatPartTypes) => Number(parts.find(({ type }) => type === name)?.value);
    return Date.UTC(of("year"), of("month") - 1, of("day"), of("hour"), of("minute"), of("second"));
  } catch {
    return undefined;
  }
}

/**
 * Whether a period was not over when its rows were read. The time zone is that of the connection. Visitors
 * with a public link do not learn it. Then the offset of the text has to do, and without one, only
 * what is going on everywhere on earth counts.
 */
export function isGoingOn(text: Value, period: Period, { timeZone, askedAt }: Pick<ResultSet, "timeZone" | "askedAt">): boolean {
  const time = parseTime(text);
  if (time === null || askedAt === undefined) {
    return false;
  }
  const isAt = (now: number) => startOf(now, period) === startOf(time.clock, period);
  const now = timeZone === undefined ? undefined : clockIn(timeZone, askedAt);
  if (now !== undefined) {
    return isAt(now);
  }
  const hasOffset = / .*[+-]\d\d(:\d\d)*$/.test(text ?? "");
  return hasOffset ? isAt(askedAt + time.clock - time.instant) : isAt(askedAt - 12 * 3_600_000) && isAt(askedAt + 14 * 3_600_000);
}

/** The shortest period that makes a readable number of points of these dates, or undefined if they are no dates. */
export function periodToSummarize(first: Value, last: Value): Period | undefined {
  const [from, to] = [parseTime(first), parseTime(last)];
  if (from === null || to === null) {
    return undefined;
  }
  const span = Math.abs(to.instant - from.instant) / 3_600_000;
  return largestFirst.findLast((period) => span / hours[period] <= 400);
}
