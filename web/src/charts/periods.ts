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
  return largestFirst.find(
    (each) =>
      clocks.every((clock) => startOf(clock, each) === clock) &&
      clocks.some((clock, index) => index > 0 && startOf(clock - 1, each) === clocks[index - 1]),
  );
}

/** The place of a date among all periods of a kind, so that the next period has the next number. Undefined for what is no date. */
function numberOf(text: Value, period: Period): number | undefined {
  const time = parseTime(text);
  if (time === null) {
    return undefined;
  }
  const date = new Date(startOf(time.clock, period));
  const months = date.getUTCFullYear() * 12 + date.getUTCMonth();
  switch (period) {
    case "year":
      return date.getUTCFullYear();
    case "quarter":
      return months / 3;
    case "month":
      return months;
    // Clocks skip an hour once a year, and nothing is missing then.
    case "hour":
      return Math.floor(time.instant / 3_600_000);
    default:
      return Math.floor(date.getTime() / 3_600_000 / hours[period]);
  }
}

/**
 * Says that periods between the first and the last of these dates have no rows, or is an empty text. Nothing on a chart shows
 * it: bars move together, and a line goes across them if it has a value on both sides. missingPeriods in internal/reports is the same, and
 * missingCases.json has examples that the tests of both check. `lines` are those that the chart draws, in the order of the dates.
 */
export function missingPeriods(
  texts: readonly Value[],
  period: Period,
  shape: "bar" | "line" | "area",
  lines: readonly (readonly (number | null)[])[],
): string {
  const places = texts
    .flatMap((text, index) => {
      const number = numberOf(text, period);
      return number === undefined ? [] : [{ number, index }];
    })
    .sort((a, b) => a.number - b.number);
  let [missing, crossed] = [0, 0];
  const crossing = new Set<number>();
  for (const [at, { number, index }] of places.entries()) {
    const before = places[at - 1];
    const between = before === undefined ? 0 : Math.max(number - before.number - 1, 0);
    missing += between;
    if (before === undefined || between === 0) {
      continue;
    }
    const across = [...lines.keys()].filter(
      (line) => (lines[line]?.[before.index] ?? null) !== null && (lines[line]?.[index] ?? null) !== null,
    );
    across.forEach((line) => crossing.add(line));
    crossed += across.length > 0 ? between : 0;
  }
  if (missing === 0) {
    return "";
  }
  const count = (amount: number) => amount.toLocaleString("en");
  const text = `${count(missing)} ${period}${missing === 1 ? " has" : "s have"} no rows`;
  if (shape === "bar") {
    return `${text} and ${missing === 1 ? "is" : "are"} left out.`;
  }
  const them = crossed < missing ? `${count(crossed)} of them` : missing === 1 ? "it" : "them";
  const which =
    crossing.size < lines.length
      ? `${count(crossing.size)} of the ${shape}s`
      : lines.length === 1
        ? `the ${shape}`
        : `the ${shape}s`;
  return crossed === 0
    ? `${text}.`
    : `${text}, and ${which} ${crossing.size === 1 ? "goes" : "go"} straight across ${them}.`;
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
