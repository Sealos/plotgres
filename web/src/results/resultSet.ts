/** PostgreSQL's text form of a value. Never converted, so no digit is lost. */
export type Value = string | null;

export interface ResultColumn {
  name: string;
  /** As PostgreSQL names it: "bigint", "timestamp with time zone", "text[]". */
  type: string;
  /** What people read in place of the name. Only the builder gives one. */
  title?: string;
  /** What the builder cut its dates to. */
  period?: Period;
  /** Whether the question sorts by it before anything else, downwards. */
  newest_first?: boolean;
}

export type Period = "hour" | "day" | "week" | "month" | "quarter" | "year";

/** The heading of a column. The name stays what files, charts and alerts use. */
export const headingOf = ({ name, title }: Pick<ResultColumn, "name" | "title">) => title ?? name;

/** What the server says of a row whose others it keeps back. Without a place, it is only the first one. */
export interface OnlyRow {
  place?: "oldest";
}

/** An immutable view of a result, however it is stored. */
export interface ResultSet {
  readonly columns: readonly ResultColumn[];
  readonly rowCount: number;
  /** The row or byte limit was reached, so rows are missing at the end. */
  readonly truncated: boolean;
  /** More rows are on their way. */
  readonly partial?: boolean;
  /** That of the connection, in which periods begin and end. */
  readonly timeZone?: string | undefined;
  /** When the query ran, in milliseconds. */
  readonly askedAt?: number | undefined;
  /** Periods without rows should be there, and some are not, because there would be too many. */
  readonly hasGaps?: boolean;
  /** There are as many rows as the question itself returns at most, so others can be left out. */
  readonly limited?: boolean;
  /** Nothing is missing although it is limited, because the question returns only one row anyway. */
  readonly singleRow?: boolean;
  /** Rows are missing or can be, and the question sorts by nothing, so the database decided which ones are here. */
  readonly unsorted?: boolean;
  /** There if a visitor got the first of several rows of a key figure. They do not learn how many there are, nor its date. */
  readonly firstRow?: OnlyRow | undefined;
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
  readonly #time: Pick<ResultSet, "timeZone" | "askedAt">;

  constructor(columns: readonly ResultColumn[], time: Pick<ResultSet, "timeZone" | "askedAt"> = {}) {
    this.#columns = columns;
    this.#time = time;
  }

  append(rows: readonly (readonly Value[])[]) {
    for (const row of rows) {
      this.#rows.push(row);
    }
  }

  snapshot(
    truncated = false,
    partial = false,
    {
      hasGaps = false,
      limited = false,
      singleRow = false,
      unsorted = false,
      firstRow,
    }: Pick<ResultSet, "hasGaps" | "limited" | "singleRow" | "unsorted" | "firstRow"> = {},
  ): ResultSet {
    const rows = this.#rows;
    return {
      ...this.#time,
      columns: this.#columns,
      rowCount: rows.length,
      truncated,
      partial,
      hasGaps,
      limited,
      singleRow,
      unsorted,
      firstRow,
      value: (row, column) => rows[row]?.[column] ?? null,
    };
  }
}

/**
 * Said of rows that a limit of the question itself can have cut, or undefined. A limit in a chosen order, such as the ten largest, is most often meant,
 * so it is only a note. Without an order it is a warning: nobody chose these rows. `truncated` has words of its own, because then more rows certainly exist.
 */
export function limitNote(
  {
    rowCount,
    truncated,
    limited,
    singleRow,
    unsorted,
  }: Pick<ResultSet, "rowCount" | "truncated" | "limited" | "singleRow" | "unsorted">,
  of: "table" | "chart",
): { text: string; isWarning: boolean } | undefined {
  if (limited !== true || singleRow === true || truncated) {
    return undefined;
  }
  if (of === "table" && rowCount === 1 && unsorted === true) {
    return { text: "The database chose this row. A limit can have left out others", isWarning: true };
  }
  const rows = `${rowCount.toLocaleString("en")} ${unsorted === true ? "unsorted " : ""}${rowCount === 1 ? "row" : "rows"}`;
  const start = of === "chart" ? `Drawn from ${rows}. ` : unsorted === true ? "These rows are unsorted. " : "";
  return {
    text: `${start}A limit can have left out ${start === "" ? "other rows" : "others"}`,
    isWarning: unsorted === true,
  };
}

/** Said wherever a result with `hasGaps` is shown. */
export const gapsText = "Some periods without rows are missing";

const numericTypes = new Set(["smallint", "integer", "bigint", "numeric", "real", "double precision"]);

export function isNumeric(type: string): boolean {
  return numericTypes.has(type);
}

/** Types written with digits, which are easier to compare aligned to the right. */
export function isRightAligned(type: string): boolean {
  return isNumeric(type) || type === "money" || type === "oid";
}

export function isTemporal(type: string): boolean {
  return type === "date" || (type.startsWith("timestamp") && !type.endsWith("[]"));
}

/** What a person reads. Only booleans differ from PostgreSQL's text, "t" and "f". */
export function displayText(value: string, type: string): string {
  if (type === "boolean") {
    return value === "t" ? "true" : value === "f" ? "false" : value;
  }
  return value;
}

/**
 * Whether a column only names something, so that nobody adds it up. "orderId" has two words. What counts them, such as
 * count_distinct_customer_id of the builder, is an amount.
 */
export const isIdentifier = ({ name, type = "" }: { name: string; type?: string }) =>
  type === "uuid" ||
  (/(^|[^a-z])(id|uuid|guid)$/i.test(name.replace(/([a-z\d])([A-Z])/g, "$1_$2")) &&
    !/^(count|sum|number_of)[^a-z]/i.test(name));

/** Whole words, or endings, that only look like "id" or "zip": amount_paid, highestBid, size_gzip, sales_per_year. */
const noReference =
  /(^|[^a-z])(bid|aid|valid|invalid|void|solid|liquid|fluid|grid|hybrid|covid|gzip)$|paid$|per[^a-z]?year$/i;

/**
 * Numbers that name something, such as an order or a year, are no amounts. The short words only
 * count on their own, because many others end like them: "casino", "phone_version". IsReference in
 * internal/timeline/timeline.go does the same.
 */
export function isReference(name: string): boolean {
  // "highestBid" has two words, and "orderID" ends with one in capitals.
  const words = name.trim().replace(/([a-z\d])([A-Z])/g, "$1_$2");
  return /(id|zip|code|year)$|(^|[^a-z])(ids|number|no|nr|phone|version)$/i.test(words) && !noReference.test(words);
}
