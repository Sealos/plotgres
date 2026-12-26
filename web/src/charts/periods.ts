import { startOf } from "../results/readable";
import { isTemporal, type Period, type ResultColumn, type Value } from "../results/resultSet";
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

/** How many periods between the first and the last of these dates have none of them. Dates that are no beginning of a period count for the one they are in. */
export function missingPeriods(texts: readonly Value[], period: Period): number {
  const numbers = texts.flatMap((text) => {
    const time = parseTime(text);
    if (time === null) {
      return [];
    }
    const date = new Date(startOf(time.clock, period));
    const months = date.getUTCFullYear() * 12 + date.getUTCMonth();
    switch (period) {
      case "year": return [date.getUTCFullYear()];
      case "quarter": return [months / 3];
      case "month": return [months];
      // Clocks skip an hour once a year, and nothing is missing then.
      case "hour": return [Math.floor(time.instant / 3_600_000)];
      default: return [Math.floor(date.getTime() / 3_600_000 / hours[period])];
    }
  });
  const known = new Set(numbers);
  return known.size === 0 ? 0 : numbers.reduce((most, number) => Math.max(most, number)) - numbers.reduce((least, number) => Math.min(least, number)) + 1 - known.size;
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
