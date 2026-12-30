import { isNumeric, isTemporal, type ResultSet, type Value } from "../results/resultSet";
import { canonical, compareNumbers } from "./decimal";
import { categoryLabels, type Format, parseTime } from "./format";

/** A row or a column of a table that was made from a result: one value, however often the result has it. */
export interface Heading {
  /** Tells it apart, also from other values with the same label. */
  key: string;
  value: Value;
  label: string;
  /** The first row of the result that has it. */
  row: number;
}

/** The rows of the result in each cell, by row and column. Cells without any are absent. */
export type Cells = ReadonlyMap<Heading, ReadonlyMap<Heading, readonly number[]>>;

export interface CrossTable {
  rows: readonly Heading[];
  columns: readonly Heading[];
  cells: Cells;
}

const names = new Intl.Collator("en", { numeric: true });

/** The name that decides the colour of a value. A text of PostgreSQL never has the character that marks NULL. */
export const nameOf = (value: Value) => value ?? "\0NULL";

/** Where a date or time stands among others. Approximate where parseTime has no position, in the far past or future. */
export function timeRank(text: string): number {
  const time = parseTime(text);
  if (time !== null) {
    return time.instant;
  }
  const [, year, month, day, clock = "0:0:0", before] =
    /^(\d+)-(\d\d)-(\d\d)(?: (\d\d:\d\d:[\d.]+))?.*?( BC)?$/.exec(text) ?? [];
  if (year === undefined) {
    return text === "-infinity" ? -Infinity : Infinity;
  }
  const date = new Date(0);
  date.setUTCFullYear(before === undefined ? Number(year) : 1 - Number(year), Number(month) - 1, Number(day));
  const [hours = 0, minutes = 0, seconds = 0] = clock.split(":").map(Number);
  // PostgreSQL has years that JavaScript has not.
  const start = Number.isNaN(date.getTime()) ? (Number(year) - 1970) * 365.2425 * 86_400_000 : date.getTime();
  return start + ((hours * 60 + minutes) * 60 + seconds) * 1000;
}

/** The natural order of values that are not NULL: numbers and times by size, names by the alphabet. */
function comparison(headings: readonly Heading[], type: string): (a: Heading, b: Heading) => number {
  const temporal = isTemporal(type);
  if (!temporal && !isNumeric(type)) {
    return (a, b) => names.compare(a.value ?? "", b.value ?? "");
  }
  const sizes = new Map(
    headings.map((heading) => [heading, temporal ? timeRank(heading.value ?? "") : Number(heading.value)]),
  );
  return (a, b) => {
    const [left = 0, right = 0] = [sizes.get(a), sizes.get(b)];
    // Close numbers are only told apart by all their digits.
    return left < right ? -1 : left > right ? 1 : temporal ? 0 : compareNumbers(a.value ?? "", b.value ?? "");
  };
}

/** Sorts them, with NULL at the end. */
export function inOrder(headings: readonly Heading[], type: string, compare = comparison(headings, type)): Heading[] {
  return [...headings].sort((a, b) =>
    a.value === null ? 1 : b.value === null ? -1 : compare(a, b) || (a.value < b.value ? -1 : 1),
  );
}

/** The different values of a column, and which one each row has. */
export function headingsOf(result: ResultSet, column: number, written: Format) {
  const format = written.forPeriod(result.columns[column]?.period);
  const type = result.columns[column]?.type ?? "";
  const known = new Map<string, Heading>();
  const byRow = Array.from({ length: result.rowCount }, (_, row) => {
    const value = result.value(row, column);
    const key = value === null ? "null" : `value ${isNumeric(type) ? canonical(value) : value}`;
    let heading = known.get(key);
    if (heading === undefined) {
      heading = { key, value, label: "", row };
      known.set(key, heading);
    }
    return heading;
  });
  const all = [...known.values()];
  const labels = categoryLabels(
    all.map(({ value }) => value),
    type,
    format,
  );
  for (const [index, heading] of all.entries()) {
    heading.label = labels[index] ?? "";
  }
  return { all, byRow };
}

/** Whether the rows of each heading follow each other, so that the query decided the order of the headings. */
function areTogether(byRow: readonly Heading[]): boolean {
  const seen = new Set<Heading>();
  return byRow.every((heading, row) => {
    const isNew = heading !== byRow[row - 1];
    const isTogether = !isNew || !seen.has(heading);
    seen.add(heading);
    return isTogether;
  });
}

/** 1 if every step between neighbours goes up, -1 if every step goes down, and 0 if some do not, or there are none. */
function directionOf(sequences: readonly (readonly Heading[])[], compare: (a: Heading, b: Heading) => number): number {
  let direction = 0;
  for (const sequence of sequences) {
    const placed = sequence.filter(({ value }) => value !== null);
    for (const [index, heading] of placed.entries()) {
      const before = placed[index - 1];
      const step = before === undefined ? 0 : Math.sign(compare(heading, before));
      if (step !== 0 && direction !== 0 && step !== direction) {
        return 0;
      }
      direction = step || direction;
    }
  }
  return direction;
}

/**
 * One order for the headings of several sequences. What comes before a heading in any of them is placed first.
 * `agrees` tells whether each of them has this order, and `isOnly` whether no other order would do as well.
 */
function merged(headings: readonly Heading[], sequences: readonly (readonly Heading[])[]) {
  const before = new Map(headings.map((heading): [Heading, Heading[]] => [heading, []]));
  for (const sequence of sequences) {
    for (const [index, heading] of sequence.entries()) {
      before.get(heading)?.push(...sequence.slice(Math.max(index - 1, 0), index));
    }
  }
  const order: Heading[] = [];
  const started = new Set<Heading>();
  for (const first of headings) {
    // A stack instead of a recursion, which long sequences would make too deep.
    const open = started.has(first) ? [] : [{ heading: first, next: 0 }];
    started.add(first);
    for (let top = open.at(-1); top !== undefined; top = open.at(-1)) {
      const previous = before.get(top.heading)?.[top.next++];
      if (previous === undefined) {
        order.push(top.heading);
        open.pop();
      } else if (!started.has(previous)) {
        started.add(previous);
        open.push({ heading: previous, next: 0 });
      }
    }
  }
  const places = new Map(order.map((heading, place) => [heading, place]));
  const isBefore = (heading: Heading, place: number) => (places.get(heading) ?? 0) < place;
  return {
    order,
    agrees: order.every((heading, place) => (before.get(heading) ?? []).every((previous) => isBefore(previous, place))),
    isOnly: order.every(
      (heading, place) => place === 0 || (before.get(heading) ?? []).some((previous) => previous === order[place - 1]),
    ),
  };
}

/**
 * The order of the rows of a table. It is that of the query if the query has one: the rows of each
 * heading follow each other, or every group has the headings in the same order. Otherwise dates and numbers, also as
 * text, get their natural order, upwards or downwards as in the query. Other names never do, because
 * the order of weekdays is not that of the alphabet.
 */
function rowsInOrder(
  all: readonly Heading[],
  byRow: readonly Heading[],
  groups: readonly Heading[] | undefined,
  type: string,
): readonly Heading[] {
  if (areTogether(byRow)) {
    return all;
  }
  const ofGroups = new Map<Heading | undefined, Heading[]>();
  for (const [row, heading] of byRow.entries()) {
    const group = groups?.[row];
    const rows = ofGroups.get(group) ?? [];
    ofGroups.set(group, rows);
    rows.push(heading);
  }
  const rowsOfGroups = [...ofGroups.values()];
  const sequences = rowsOfGroups.map((rows) => [...new Set(rows)]);
  const { order, agrees, isOnly } = merged(all, sequences);
  const hasOrder = agrees && rowsOfGroups.every(areTogether);
  const isSized = isTemporal(type) || isNumeric(type) || all.every(({ value }) => value === null || /^\d/.test(value));
  if (!isSized || (hasOrder && isOnly)) {
    return hasOrder ? order : all;
  }
  const compare = comparison(all, type);
  const sorted = inOrder(
    all.filter(({ value }) => value !== null),
    type,
    compare,
  );
  if (directionOf(sequences, compare) < 0) {
    sorted.reverse();
  }
  // NULL stays at the end where the query has it. A group with nothing else does not tell which one that is.
  const nothing = all.filter(({ value }) => value === null);
  const withNull = sequences.filter((sequence) => sequence.length > 1 && sequence.some(({ value }) => value === null));
  const isFirst = (withNull.length > 0 ? withNull : [all]).every(([first]) => first?.value === null);
  return isFirst ? [...nothing, ...sorted] : [...sorted, ...nothing];
}

/**
 * Sorts the rows of a result into cells by two of its columns, see rowsInOrder. The columns are in the
 * order of the result. Without `columnsFrom` there is one.
 */
export function crossTable(
  result: ResultSet,
  rowsFrom: number,
  columnsFrom: number | undefined,
  format: Format,
): CrossTable {
  const rows = headingsOf(result, rowsFrom, format);
  const single: Heading = { key: "", value: "", label: "", row: 0 };
  const columns = columnsFrom === undefined ? undefined : headingsOf(result, columnsFrom, format);
  const cells = new Map<Heading, Map<Heading, number[]>>();
  for (const [row, heading] of rows.byRow.entries()) {
    const column = columns?.byRow[row] ?? single;
    const line = cells.get(heading) ?? new Map<Heading, number[]>();
    cells.set(heading, line);
    const cell = line.get(column);
    if (cell === undefined) {
      line.set(column, [row]);
    } else {
      cell.push(row);
    }
  }
  return {
    rows: rowsInOrder(rows.all, rows.byRow, columns?.byRow, result.columns[rowsFrom]?.type ?? ""),
    columns: columns?.all ?? [single],
    cells,
  };
}

/** The cells that several rows of the result share: how many there are, and the first one. */
export function sharedCells(cells: Cells) {
  let count = 0;
  let example: { row: Heading; column: Heading; rows: number } | undefined;
  for (const [row, line] of cells) {
    for (const [column, { length }] of line) {
      if (length > 1) {
        count += 1;
        example ??= { row, column, rows: length };
      }
    }
  }
  return { count, example };
}
