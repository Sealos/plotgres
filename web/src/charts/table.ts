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

/** Numbers and times by size, names by the alphabet, and NULL at the end. */
export function inOrder(headings: readonly Heading[], type: string): Heading[] {
  const temporal = isTemporal(type);
  // Close numbers are only told apart by all their digits.
  const sizes = new Map(headings.map(({ value }) => [value, temporal ? (parseTime(value)?.instant ?? Infinity) : Number(value)]));
  const compare = (a: string, b: string) => {
    if (temporal || isNumeric(type)) {
      const [left = 0, right = 0] = [sizes.get(a), sizes.get(b)];
      return left < right ? -1 : left > right ? 1 : temporal ? 0 : compareNumbers(a, b);
    }
    return names.compare(a, b);
  };
  return [...headings].sort((a, b) =>
    a.value === null ? 1 : b.value === null ? -1 : compare(a.value, b.value) || (a.value < b.value ? -1 : 1),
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

/** The order of the result, which can be a choice, unless it makes times go back and forth. */
function withoutJumps(headings: readonly Heading[], type: string): readonly Heading[] {
  if (!isTemporal(type)) {
    return headings;
  }
  const sorted = inOrder(headings, type);
  const isSame = (other: readonly Heading[]) => other.every((heading, index) => heading === headings[index]);
  return isSame([...sorted].reverse()) ? headings : sorted;
}

/**
 * Sorts the rows of a result into cells by two of its columns. Rows and columns are in the
 * order of the result, except for times that would go back and forth. Without `columnsFrom` there is one column.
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
  return { rows: withoutJumps(rows.all, result.columns[rowsFrom]?.type ?? ""), columns: columns?.all ?? [single], cells };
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
