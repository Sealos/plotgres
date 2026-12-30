/*
 * Periods, as internal/parameters/period.go reads them. Both are tested with period-cases.json.
 * What a word means in days is up to the server, which knows the time zone of the connection.
 *
 *   today, yesterday
 *   this-week, last-week, and the same with month, quarter and year
 *   last-7-days: the 7 days before today. Also with weeks, months, quarters and years
 *   last-7-days-including-current: the 7 days of which today is the last
 *   2026-01-01..2026-01-31: with both days. One of them can be missing
 */
export const periodUnits = ["day", "week", "month", "quarter", "year"] as const;
export type PeriodUnit = (typeof periodUnits)[number];

export type Period =
  | { kind: "word"; word: string }
  | { kind: "recent"; count: number; unit: PeriodUnit; current: boolean }
  /** An empty side is open. */
  | { kind: "range"; from: string; to: string };

const words: Record<string, string> = {
  today: "Today",
  yesterday: "Yesterday",
  "this-week": "This week",
  "last-week": "Last week",
  "this-month": "This month",
  "last-month": "Last month",
  "this-quarter": "This quarter",
  "last-quarter": "Last quarter",
  "this-year": "This year",
  "last-year": "Last year",
};

export function isDate(text: string): boolean {
  const match = /^(\d{4})-(\d\d)-(\d\d)$/.exec(text);
  if (match === null || match[1] === "0000") {
    return false;
  }
  // Rejects the 31st of February, which Date moves to March.
  const date = new Date(`${text}T00:00:00Z`);
  return !Number.isNaN(date.getTime()) && date.toISOString().startsWith(text);
}

/** Reads a stored value, or returns undefined if it is no period. */
export function readPeriod(value: string): Period | undefined {
  if (Object.hasOwn(words, value)) {
    return { kind: "word", word: value };
  }
  const recent = /^last-([1-9]\d{0,3})-(day|week|month|quarter|year)s(-including-current)?$/.exec(value);
  if (recent !== null) {
    return {
      kind: "recent",
      count: Number(recent[1]),
      unit: recent[2] as PeriodUnit,
      current: recent[3] !== undefined,
    };
  }
  const [from = "", to = "", ...rest] = value.split("..");
  const isRange =
    value.includes("..") &&
    rest.length === 0 &&
    (from !== "" || to !== "") &&
    (from === "" || isDate(from)) &&
    (to === "" || isDate(to)) &&
    (from === "" || to === "" || from <= to);
  return isRange ? { kind: "range", from, to } : undefined;
}

export function writePeriod(period: Period): string {
  switch (period.kind) {
    case "word":
      return period.word;
    case "recent":
      return `last-${String(period.count)}-${period.unit}s${period.current ? "-including-current" : ""}`;
    case "range":
      return `${period.from}..${period.to}`;
  }
}

const day = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" });
/** The month of September has four letters there, and three everywhere else. */
const describeDay = (text: string) => day.format(new Date(`${text}T00:00:00Z`)).replace("Sept", "Sep");

const describeRange = (from: string, to: string) =>
  from === ""
    ? `Until ${describeDay(to)}`
    : to === ""
      ? `Since ${describeDay(from)}`
      : from === to
        ? describeDay(from)
        : `${describeDay(from)} to ${describeDay(to)}`;

/** A period in words, or the text itself if it is none. */
export function describePeriod(value: string): string {
  const period = readPeriod(value);
  switch (period?.kind) {
    case undefined:
      return value;
    case "word":
      return words[period.word] ?? value;
    case "range":
      return describeRange(period.from, period.to);
    case "recent": {
      const { count, unit, current } = period;
      return `Last ${String(count)} ${unit}${count === 1 ? "" : "s"}${current ? `, including ${unit === "day" ? "today" : `this ${unit}`}` : ""}`;
    }
  }
}

/** The days that the server used, whose end is the one after the last. */
export interface PeriodDays {
  start: string;
  end: string;
}

/** The days that a word means now, or undefined if the value says it itself. */
export function describeDays(value: string, days: PeriodDays | undefined): string | undefined {
  if (days === undefined || !isDate(days.start) || !isDate(days.end) || readPeriod(value)?.kind === "range") {
    return undefined;
  }
  const last = new Date(`${days.end}T00:00:00Z`);
  last.setUTCDate(last.getUTCDate() - 1);
  return describeRange(days.start, last.toISOString().slice(0, 10));
}

/** What most people look for, in the order in which it is offered. */
export const usualPeriods: readonly string[] = [
  "today",
  "yesterday",
  "last-7-days",
  "last-30-days",
  "this-week",
  "last-week",
  "this-month",
  "last-month",
  "this-quarter",
  "last-quarter",
  "this-year",
  "last-year",
];
