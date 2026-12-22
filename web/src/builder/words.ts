/* The words of the builder, for people who do not write SQL. */
import type { TypeCategory } from "../sql/catalog";
import {
  type Aggregate,
  type Column,
  type Definition,
  type Field,
  type Filter,
  isSummary,
  type Join,
  type Operator,
  type TimeBucket,
  type WindowFunction,
} from "./definition";

const isTime = (category: TypeCategory) => category === "date" || category === "timestamp" || category === "time";

const operatorNames: Record<Operator, string> = {
  equals: "is",
  not_equals: "is not",
  in: "is any of",
  not_in: "is none of",
  less: "is less than",
  less_or_equal: "is at most",
  greater: "is more than",
  greater_or_equal: "is at least",
  between: "is between",
  contains: "contains",
  not_contains: "does not contain",
  starts_with: "starts with",
  ends_with: "ends with",
  includes: "includes",
  not_includes: "does not include",
  is_empty: "has no value",
  is_not_empty: "has a value",
};

/** A day is meant as a whole, so a time of day has other words. */
const timeOperatorNames: Partial<Record<Operator, string>> = {
  less: "is before",
  less_or_equal: "is on or before",
  greater: "is after",
  greater_or_equal: "is on or after",
};

export const operatorName = (operator: Operator, category: TypeCategory) =>
  (isTime(category) ? timeOperatorNames[operator] : undefined) ?? operatorNames[operator];

export const bucketNames: Record<TimeBucket, string> = {
  hour: "hour",
  day: "day",
  week: "week",
  month: "month",
  quarter: "quarter",
  year: "year",
};

export const aggregateName = (aggregate: Aggregate, category: TypeCategory): string => {
  const names: Record<Aggregate, string> = {
    count: "Number of values",
    count_distinct: "Different values",
    sum: "Sum",
    average: "Average",
    minimum: isTime(category) ? "Earliest" : category === "text" ? "First in the alphabet" : "Smallest",
    maximum: isTime(category) ? "Latest" : category === "text" ? "Last in the alphabet" : "Largest",
  };
  return names[aggregate];
};

export const windowNames: Record<WindowFunction, string> = {
  running_total: "Running total",
  change: "Change since the period before",
  percent_of_total: "Percent of the total",
};

export const categoryNames: Record<TypeCategory, string> = {
  number: "number",
  text: "text",
  boolean: "true or false",
  date: "date",
  time: "time of day",
  timestamp: "date and time",
  interval: "duration",
  uuid: "identifier",
  json: "JSON",
  jsonb: "JSON",
  binary: "binary",
  network: "network address",
  enum: "choice",
  array: "list",
  range: "range",
  other: "other",
};

/** A key inside of JSON can be an empty text. */
export const keyName = (key: string) => (key === "" ? "(empty)" : key);

/** The value, and its table if the question has several. */
export function fieldName({ alias, column, json_path }: Field, definition: Pick<Definition, "joins">): string {
  const table = definition.joins.length > 0 ? `${alias}.` : "";
  return [`${table}${column}`, ...json_path.map(keyName)].join(" › ");
}

export function columnName(column: Column, definition: Pick<Definition, "joins">, category: TypeCategory): string {
  const field = fieldName(column, definition);
  if (column.aggregate === "") {
    return column.time_bucket === "" ? field : `${field} by ${bucketNames[column.time_bucket]}`;
  }
  const calculation = column.column === "" ? "Number of rows" : `${aggregateName(column.aggregate, category)} of ${field}`;
  return column.window_function === "" ? calculation : `${calculation}, ${windowNames[column.window_function].toLowerCase()}`;
}

/** The parameter is named by its label. */
export function filterValue({ operator, operands, parameter }: Filter, labelOf: (parameter: string) => string): string {
  if (parameter !== "") {
    return `(asks for ${labelOf(parameter)})`;
  }
  if (operator === "is_empty" || operator === "is_not_empty") {
    return "";
  }
  if (operator === "between") {
    return operands.map((value) => (value === "" ? "…" : value.replace("T", " "))).join(" and ") || "…";
  }
  const shown = operands.slice(0, 4).map((value) => value.replace(/^(\d{4}-\d\d-\d\d)T/, "$1 "));
  return operands.length === 0 ? "…" : shown.join(", ") + (operands.length > shown.length ? ` and ${String(operands.length - shown.length)} more` : "");
}

export const filterName = (filter: Filter, definition: Pick<Definition, "joins">, category: TypeCategory, labelOf = (name: string) => name) =>
  `${fieldName(filter, definition)} ${operatorName(filter.operator, category)} ${filterValue(filter, labelOf)}`.trim();

/**
 * How many rows of a joined table belong to one row on the left, and by which columns. Those
 * of the foreign key say it, because several can refer to the same table. `isOnLeft` is
 * whether the table on the left has the key.
 */
export const matchWords = (
  { left_alias, left_columns, right_columns }: Pick<Join, "left_alias" | "left_columns" | "right_columns">,
  multiplies: boolean,
  isOnLeft: boolean,
) =>
  `${multiplies ? "can be several" : "at most one"} for each row of ${left_alias}, by ${(isOnLeft ? left_columns : right_columns).join(" and ")}`;

/** A definition in one text, for places that do not show the builder. */
export function describeDefinition(definition: Definition): string {
  const { source, joins, columns, filters, row_limit } = definition;
  const named = (all: readonly Column[]) => all.map((column) => columnName(column, definition, "other")).join(", ");
  const lines = [`Table: ${[source, ...joins].map(({ table }) => table).join(", ")}`];
  if (isSummary(definition)) {
    lines.push(`Summarize: ${named(columns.filter(({ aggregate }) => aggregate !== ""))}`);
    const groups = columns.filter(({ aggregate }) => aggregate === "");
    if (groups.length > 0) {
      lines.push(`For each: ${named(groups)}`);
    }
  } else {
    lines.push(`Columns: ${named(columns)}`);
  }
  lines.push(...filters.map((filter) => `Filter: ${filterName(filter, definition, "other")}`));
  if (row_limit > 0) {
    lines.push(`At most ${row_limit.toLocaleString("en")} rows`);
  }
  return lines.join("\n");
}
