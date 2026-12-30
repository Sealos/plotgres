import { compareNumbers } from "../charts/decimal";
import { browserLanguage } from "../charts/format";
import { timeRank } from "../charts/table";
import { isNumeric, isTemporal, type ResultSet } from "./resultSet";

/** How the rows of a table are sorted on the screen, which nothing else knows of. */
export interface TableSort {
  column: number;
  descending: boolean;
}

/** The next one after a press on a heading: upwards, downwards, and then the order of the query again. */
export function nextSort(sort: TableSort | undefined, column: number): TableSort | undefined {
  if (sort?.column !== column) {
    return { column, descending: false };
  }
  return sort.descending ? undefined : { column, descending: true };
}

type Compare = (a: number, b: number) => number;

/** Compares what was made of each value once, because a sort looks at each many times. */
const byKey =
  <Key>(keys: readonly Key[], compare: (a: Key, b: Key) => number): Compare =>
  (a, b) =>
    compare(keys[a] as Key, keys[b] as Key);
const bySize = (a: number, b: number) => (a < b ? -1 : a > b ? 1 : 0);

/** Exact only where it has to be: close numbers can be the same in JavaScript, but never in the wrong order. */
const numberKeys = (texts: readonly string[]) => texts.map((text) => ({ text, near: Number(text) }));
const byNumber = (a: { text: string; near: number }, b: { text: string; near: number }) =>
  a.near < b.near ? -1 : a.near > b.near ? 1 : compareNumbers(a.text, b.text);

/** Seconds of an interval such as "1 year 2 mons 3 days -04:05:06", with months of 30 days as PostgreSQL compares them. */
function secondsOf(interval: string): number {
  const days: Readonly<Record<string, number>> = { year: 360, mon: 30, day: 1 };
  let seconds = 0;
  for (const [, count = "0", unit = ""] of interval.matchAll(/([+-]?\d+) (year|mon|day)s?/g)) {
    seconds += Number(count) * (days[unit] ?? 0) * 86_400;
  }
  const [, sign, hours = "0", minutes = "0", rest = "0"] = /([+-]?)(\d+):(\d\d):([\d.]+)$/.exec(interval) ?? [];
  return seconds + (sign === "-" ? -1 : 1) * ((Number(hours) * 60 + Number(minutes)) * 60 + Number(rest));
}

/** An amount in any currency has the same digits after the point as the others in its column. */
const digitsOf = (money: string) => `${/^\(|-/.test(money) ? "-" : ""}${money.replace(/\D/g, "")}`;

function comparisonOf(type: string, texts: readonly string[]): Compare {
  if (isNumeric(type) || type === "oid") {
    return byKey(numberKeys(texts), byNumber);
  }
  if (isTemporal(type)) {
    return byKey(texts.map(timeRank), bySize);
  }
  if (type === "interval") {
    return byKey(texts.map(secondsOf), bySize);
  }
  if (type === "money") {
    return byKey(numberKeys(texts.map(digitsOf)), byNumber);
  }
  if (type === "text" || type.startsWith("character") || type === "name" || type === "citext") {
    return byKey(texts, new Intl.Collator(browserLanguage()).compare);
  }
  // What PostgreSQL writes for other types, such as a time of day or a uuid, has its order. Types without one have at least the same each time.
  return byKey(texts, (a, b) => (a < b ? -1 : a > b ? 1 : 0));
}

/** The same rows in another order. NULL comes last both ways, as in the builder, and equal rows keep their order. */
export function sorted(result: ResultSet, { column, descending }: TableSort): ResultSet {
  const values = Array.from({ length: result.rowCount }, (_, row) => result.value(row, column));
  const compare = comparisonOf(
    result.columns[column]?.type ?? "",
    values.map((value) => value ?? ""),
  );
  const order = [...values.keys()].sort((a, b) => {
    if (values[a] === null || values[b] === null) {
      return Number(values[a] === null) - Number(values[b] === null);
    }
    return descending ? compare(b, a) : compare(a, b);
  });
  return { ...result, value: (row, of) => result.value(order[row] ?? -1, of) };
}
