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
function timeRank(text: string): number {
  const time = parseTime(text);
  if (time !== null) {
    return time.instant;
  }
  const [, year, month, day, clock = "0:0:0", before] = /^(\d+)-(\d\d)-(\d\d)(?: (\d\d:\d\d:[\d.]+))?.*?( BC)?$/.exec(text) ?? [];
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
  const sizes = new Map(headings.map((heading) => [heading, temporal ? timeRank(heading.value ?? "") : Number(heading.value)]));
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

function headingsOf(result: ResultSet, column: number, format: Format) {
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
  const labels = categoryLabels(all.map(({ value }) => value), type, format);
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
 * One order that agrees with each of the sequences, if there is one. What comes before a heading
 * in any of them is placed first. Where they contradict each other, the first row decides.
 */
function merged(headings: readonly Heading[], sequences: readonly (readonly Heading[])[]): Heading[] {
  const before = new Map<Heading, Heading[]>();
  for (const sequence of sequences) {
    for (const [index, heading] of sequence.entries()) {
      const previous = sequence[index - 1];
      if (previous !== undefined) {
        const all = before.get(heading) ?? [];
        before.set(heading, all);
        all.push(previous);
      }
    }
  }
  const order: Heading[] = [];
  const started = new Set<Heading>();
  for (const first of headings) {
    if (started.has(first)) {
      continue;
    }
    // A stack instead of a recursion, which long sequences would make too deep.
    const open = [first];
    for (let heading = open.at(-1); heading !== undefined; heading = open.at(-1)) {
      started.add(heading);
      const next = before.get(heading)?.pop();
      if (next === undefined) {
        order.push(heading);
        open.pop();
      } else if (!started.has(next)) {
        open.push(next);
      }
    }
  }
  return order;
}

/**
 * The order of the rows of a table. It is that of the result where the query decided it. Rows of
 * several groups are combined, and then no group has all of them: dates and numbers get their natural order,
 * upwards or downwards as in the query, and names one that agrees with every group.
 */
function rowsInOrder(all: readonly Heading[], byRow: readonly Heading[], groups: readonly Heading[] | undefined, type: string): readonly Heading[] {
  const isTogether = areTogether(byRow);
  const isSized = isTemporal(type) || isNumeric(type);
  if ((isTogether || !isSized) && groups === undefined) {
    return all;
  }
  // Ordered by the group first, the query says nothing about the order of what different groups have.
  if (isTogether && !isSized && groups !== undefined && !areTogether(groups)) {
    return all;
  }
  const ofGroups = new Map<Heading | undefined, Set<Heading>>();
  for (const [row, heading] of byRow.entries()) {
    const group = groups?.[row];
    const sequence = ofGroups.get(group) ?? new Set();
    ofGroups.set(group, sequence.add(heading));
  }
  const several = [...ofGroups.values()].map((sequence) => [...sequence]).filter(({ length }) => length > 1);
  // If no group has two rows, all of them together show the direction.
  const sequences = several.length === 0 && isSized ? [all] : several;
  const compare = comparison(all, type);
  const direction = directionOf(sequences, compare);
  if (!isSized && direction === 0) {
    return merged(all, sequences);
  }
  const placed = inOrder(all.filter(({ value }) => value !== null), type, compare);
  const nothing = all.filter(({ value }) => value === null);
  const places = sequences.map((sequence) => sequence.findIndex(({ value }) => value === null)).filter((place) => place >= 0);
  const isFirst = places.length > 0 && places.every((place) => place === 0);
  const sorted = direction < 0 ? placed.reverse() : placed;
  return isFirst ? [...nothing, ...sorted] : [...sorted, ...nothing];
}

/**
 * Sorts the rows of a result into cells by two of its columns, see rowsInOrder. The columns are in the
 * order of the result. Without `columnsFrom` there is one.
 */
export function crossTable(result: ResultSet, rowsFrom: number, columnsFrom: number | undefined, format: Format): CrossTable {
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
  return { rows: rowsInOrder(rows.all, rows.byRow, columns?.byRow, result.columns[rowsFrom]?.type ?? ""), columns: columns?.all ?? [single], cells };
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
