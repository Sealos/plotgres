/** PostgreSQL's text form of a value. Never converted, so no digit is lost. */
export type Value = string | null;

export interface ResultColumn {
  name: string;
  /** As PostgreSQL names it: "bigint", "timestamp with time zone", "text[]". */
  type: string;
}

/** An immutable view of a result, however it is stored. */
export interface ResultSet {
  readonly columns: readonly ResultColumn[];
  readonly rowCount: number;
  /** The row or byte limit was reached, so rows are missing at the end. */
  readonly truncated: boolean;
  value(row: number, column: number): Value;
}

/** Values stored by column: `values[column][row]`. */
export function resultFromColumns(
  columns: readonly ResultColumn[],
  values: readonly (readonly Value[])[],
  truncated = false,
): ResultSet {
  return {
    columns,
    rowCount: values[0]?.length ?? 0,
    truncated,
    value: (row, column) => values[column]?.[row] ?? null,
  };
}

/**
 * Collects rows while they arrive. Each snapshot is a new view of the same
 * storage, so showing progress does not copy the rows received so far.
 */
export class ResultBuilder {
  readonly #columns: readonly ResultColumn[];
  readonly #rows: (readonly Value[])[] = [];

  constructor(columns: readonly ResultColumn[]) {
    this.#columns = columns;
  }

  append(rows: readonly (readonly Value[])[]) {
    for (const row of rows) {
      this.#rows.push(row);
    }
  }

  snapshot(truncated = false): ResultSet {
    const rows = this.#rows;
    return {
      columns: this.#columns,
      rowCount: rows.length,
      truncated,
      value: (row, column) => rows[row]?.[column] ?? null,
    };
  }
}

const numericTypes = new Set(["smallint", "integer", "bigint", "numeric", "real", "double precision"]);

export function isNumeric(type: string): boolean {
  return numericTypes.has(type);
}

/** Types written with digits, which are easier to compare aligned to the right. */
export function isRightAligned(type: string): boolean {
  return isNumeric(type) || type === "money" || type === "oid";
}

export function isTemporal(type: string): boolean {
  return type === "date" || type.startsWith("timestamp");
}

/** What a person reads. Only booleans differ from PostgreSQL's text, "t" and "f". */
export function displayText(value: string, type: string): string {
  if (type === "boolean") {
    return value === "t" ? "true" : value === "f" ? "false" : value;
  }
  return value;
}

/** "1234567.80" as "1,234,567.80". It stays the text of PostgreSQL, so no digit is lost. */
export const groupDigits = (text: string) =>
  text.replace(/^(-?)(\d+)(?=\.|$)/, (_, sign: string, whole: string) => sign + whole.replace(/\B(?=(\d{3})+$)/g, ","));

/** Numbers that name something, such as an order or a year, are no amounts. */
export const isReference = (name: string) => /(^|_)(id|year|number|no|code|zip)$/i.test(name) || /[a-z]Id$/.test(name);

/** Groups digits from five on, as charts do. Four digits are often years. */
export const groupLarge = (text: string) => (/^-?\d{5}/.test(text) ? groupDigits(text) : text);

const months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/** "2026-06-22" as "22 Jun 2026", or as "Jun 2026" if `ofMonth`. Any other text stays as it is. */
export function readableDate(text: string, ofMonth = false): string {
  const [, year, month, day] = /^(\d{4})-(\d\d)-(\d\d)(?: 00:00:00(?:[+-][\d:]+)?)?$/.exec(text) ?? [];
  const name = months[Number(month) - 1];
  return year === undefined || day === undefined || name === undefined ? text : `${ofMonth ? "" : `${String(Number(day))} `}${name} ${year}`;
}
