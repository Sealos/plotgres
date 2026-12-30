/*
 * What the answer to a comparison says, see internal/builder/compare.go. docs/adr/0050 has the reasons. The numbers stay the
 * texts of PostgreSQL, so that the parts add up to the last digit.
 */
import { combineValues, compareNumbers, difference, shareOf } from "../charts/decimal";
import { createFormat, type Format, type FormatSpec } from "../charts/format";
import { daysFrom } from "../charts/partValues";
import { displayText, isTemporal, type Period, type ResultSet, type Value } from "../results/resultSet";
import type { AskedQuestion, Comparable } from "./steps";

/** A value of the column, or all those that have no line of their own. */
export interface ChangedLine {
  value: Value;
  isRest: boolean;
  /** Null if the period has nothing. */
  now: Value;
  before: Value;
  change: string;
  /** How many values it stands for. */
  groups: number;
}

export interface Changed {
  lines: readonly ChangedLine[];
  /** Of all lines together. */
  now: string;
  before: string;
  change: string;
  type: string;
  /** How much of the change is in a few values, compared with other columns of the same change. */
  score: number;
}

const zero = "0";
const isZero = (text: string) => compareNumbers(text, zero) === 0;

/** Undefined if the numbers cannot be added up, because one is not a finite number, or if lines are missing. */
export function readChanged(result: ResultSet): Changed | undefined {
  const lines: ChangedLine[] = [];
  for (let row = 0; row < result.rowCount; row++) {
    const [value, isRest, now, before, groups] = [0, 1, 2, 3, 4].map((column) => result.value(row, column));
    const change = difference(now ?? zero, before ?? zero);
    if (change === undefined) {
      return undefined;
    }
    lines.push({
      value: value ?? null,
      isRest: isRest === "t",
      now: now ?? null,
      before: before ?? null,
      change,
      groups: Number(groups),
    });
  }
  if (result.truncated) {
    return undefined;
  }
  const [now, before] = [lines.map((line) => line.now), lines.map((line) => line.before)].map(
    (values) => combineValues(values, "sum") ?? zero,
  );
  const change = difference(now ?? zero, before ?? zero) ?? zero;
  return {
    lines,
    now: now ?? zero,
    before: before ?? zero,
    change,
    type: result.columns[0]?.type ?? "",
    score: scoreOf(lines),
  };
}

/** How many values count for the score of a column. */
const few = 3;

/**
 * If the change had nothing to do with a column, each value would have a part of it that fits its size. The score is how far the
 * few that are furthest from that are away. A column with a single value explains nothing, and gets zero.
 */
function scoreOf(lines: readonly ChangedLine[]): number {
  const size = ({ before }: ChangedLine) => Math.abs(Number(before ?? zero));
  const total = lines.reduce((sum, line) => sum + Number(line.change), 0);
  const all = lines.reduce((sum, line) => sum + size(line), 0);
  const values = lines.reduce((sum, { groups }) => sum + groups, 0);
  // With nothing before, all of them are the same size.
  const expected = (line: ChangedLine) => total * (all === 0 ? line.groups / values : size(line) / all);
  return lines
    .filter(({ isRest }) => !isRest)
    .map((line) => Math.abs(Number(line.change) - expected(line)))
    .sort((a, b) => b - a)
    .slice(0, few)
    .reduce((sum, distance) => sum + distance, 0);
}

/** The units of the chart. A shorter form, or fewer digits, would hide that the parts add up. */
export const amountFormat = ({ prefix, suffix, fromFiveDigits }: FormatSpec = {}): Format =>
  createFormat({
    ...(prefix === undefined ? {} : { prefix }),
    ...(suffix === undefined ? {} : { suffix }),
    ...(fromFiveDigits === undefined ? {} : { fromFiveDigits }),
  });

/** "+19", "−380" or "0". */
export function signed(text: string, format: Pick<Format, "number">): string {
  const sign = compareNumbers(text, zero);
  return `${sign < 0 ? "−" : sign > 0 ? "+" : ""}${format.number(text.replace(/^-/, ""))}`;
}

export const direction = (change: string) =>
  isZero(change) ? "same" : compareNumbers(change, zero) < 0 ? "down" : "up";

/** The change in percent of what was before, or undefined without that. */
export function percentOf({ change, before }: Pick<Changed, "change" | "before">): string | undefined {
  const share = shareOf(change, before);
  return share === undefined
    ? undefined
    : signed(share, createFormat({ numbers: "percent", decimals: Math.abs(Number(share)) < 0.1 ? 1 : 0 }));
}

/** What people read of a value. What is not there and an empty text are two things. */
export function nameOf(
  { value, isRest, groups }: Pick<ChangedLine, "value" | "isRest" | "groups">,
  title: string,
  type: string,
): string {
  if (isRest) {
    return groups === 1 ? "1 other" : `${groups.toLocaleString("en")} others`;
  }
  if (value === null || value === "") {
    return `${value === null ? "no" : "empty"} ${title}`;
  }
  return isTemporal(type) ? value.replace(/ 00:00:00([+-][\d:]+)?$/, "") : displayText(value, type);
}

/** Where the change is, in a sentence. Never why. */
export function whereIsIt({ lines, change, type }: Changed, title: string, format: Format): string {
  const told = (line: ChangedLine) => `${nameOf(line, title, type)}: ${signed(line.change, format)}`;
  const named = lines.filter((line) => !line.isRest);
  const [first] = named;
  if (first === undefined) {
    return "Neither period has any rows.";
  }
  if (named.length === 1 && lines.length === 1) {
    return `All rows have the same ${title}: ${nameOf(first, title, type)}. So this column says nothing more.`;
  }
  if (isZero(first.change)) {
    // The largest one.
    return `No ${title} changed.`;
  }
  const rest = lines.find((line) => line.isRest);
  if (rest !== undefined && Math.abs(Number(rest.change)) > Math.abs(Number(first.change))) {
    return `The change is spread over many values. The largest single part is ${told(first)}.`;
  }
  const against = named.find((line) => compareNumbers(line.change, zero) === -compareNumbers(first.change, zero));
  if (against !== undefined && Math.abs(Number(against.change)) * 2 >= Math.abs(Number(first.change))) {
    return `Two parts go against each other: ${told(first)} and ${told(against)}.`;
  }
  return isZero(change)
    ? `The largest part is ${told(first)}. The others make up for it.`
    : `The largest part is ${told(first)}.`;
}

export interface Extent {
  /** The start of a period that is not over, or that has not begun. */
  open?: string;
  hasNotBegun?: boolean;
  /** How many days of each to compare. Zero is all of them. */
  firstDays: number;
  /** Whether today is one of these days. */
  withToday?: boolean;
  /** Of two that are over and compared whole, the one that has more days. */
  longer?: { start: string; than: string; days: number };
}

const day = 86_400_000;

/** How much of two periods can be compared fairly. One that is not over has fewer days, and a month can be shorter than another one. */
export function extentOf(starts: readonly string[], period: Period, today: string): Extent {
  const days = (from: string, to: string) => (Date.parse(to) - Date.parse(from)) / day + 1;
  // An hour is told by its day, which is enough for a warning.
  const all = starts.flatMap((start) => {
    const [first, last] = daysFrom(start, period === "hour" ? "day" : period)?.split("..") ?? [];
    return first === undefined || last === undefined ? [] : [{ start, first, last, length: days(first, last) }];
  });
  const future = all.find(({ first }) => first > today);
  if (future !== undefined) {
    return { open: future.start, hasNotBegun: true, firstDays: 0 };
  }
  const [longest, shortest] = [...all].sort((a, b) => b.length - a.length);
  const current = all.find(({ last }) => last >= today);
  if (current === undefined) {
    return longest === undefined || shortest === undefined || longest.length === shortest.length
      ? { firstDays: 0 }
      : {
          firstDays: 0,
          longer: { start: longest.start, than: shortest.start, days: longest.length - shortest.length },
        };
  }
  const passed = days(current.first, today);
  if (all.every(({ length }) => length === passed)) {
    return { open: current.start, firstDays: 0 }; // Its last day, and the other one is as long.
  }
  const firstDays = Math.min(passed, ...all.map(({ length }) => length));
  return { open: current.start, firstDays, withToday: firstDays === passed };
}

/** Whether a filter that has a value now is about the dates that form the periods. Then one of them can be there only in part. */
export function isCutByFilter(
  { definition, values, parameters }: AskedQuestion,
  { period }: Pick<Comparable, "period">,
): boolean {
  const dates = definition.columns[period];
  const hasValue = (name: string) => {
    const value = Object.hasOwn(values, name)
      ? values[name]
      : parameters.find((each) => each.name === name)?.default_value;
    return value !== null && value !== undefined && value !== "" && !(Array.isArray(value) && value.length === 0);
  };
  return (
    dates !== undefined &&
    definition.filters.some(
      (filter) =>
        filter.alias === dates.alias &&
        filter.column === dates.column &&
        filter.formula === dates.formula &&
        filter.json_path.join("\0") === dates.json_path.join("\0") &&
        (filter.parameter === "" || hasValue(filter.parameter)),
    )
  );
}
