/* The words of the builder, for people who do not write SQL. */
import type { TypeCategory } from "../sql/catalog";
import { describePeriod } from "../sql/periods";
import {
  type Aggregate,
  type Arithmetic,
  type Cohort,
  type CohortColumn,
  type Column,
  type Definition,
  type Field,
  type Histogram,
  type Filter,
  filterUnits,
  type Formula,
  hasPeriods,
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
  in_period: "is within",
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

/** The condition of a filter in words, which its value follows. */
export const conditionName = ({ operator, list }: Pick<Filter, "operator" | "list">, category: TypeCategory) =>
  list === "" ? operatorName(operator, category) : operator === "in" ? "is in the list" : "is not in the list";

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
  change_percent: "Change since the period before, in percent",
  percent_of_total: "Percent of the total",
  percent_of_period: "Percent of the period",
  rank: "Rank, from the largest",
};

/** What is added for periods without rows, as in internal/builder/periods.go. */
export const fillHelp = (bucket: TimeBucket) =>
  `Fills the gap between two ${bucketNames[bucket]}s with data, if they are at most 1,000 ${bucketNames[bucket]}s apart and the result stays within a million rows. Counts and sums show 0. The result says if some are still missing.`;

/** What a comparison does with the order and with missing periods, in a sentence or two. */
export function windowHelp(
  { aggregate, window_function: window }: Column,
  { columns, fill_periods: filled }: Pick<Definition, "columns" | "fill_periods">,
): string | undefined {
  const buckets = columns.flatMap(({ time_bucket: bucket }) => (bucket === "" ? [] : [bucket]));
  // With two groups of dates, there is no period before, and no total of one.
  const bucket = buckets.length === 1 ? buckets[0] : undefined;
  if (bucket === undefined && window !== "" && window !== "rank" && window !== "percent_of_total") {
    return buckets.length === 0
      ? "This needs a date in For each, such as by month."
      : "This needs only one date in For each.";
  }
  const period = bucket === undefined ? "period" : bucketNames[bucket];
  const isGrouped = columns.some(({ aggregate, time_bucket }) => aggregate === "" && time_bucket === "");
  const each = isGrouped ? ", separately for each group" : "";
  const added = aggregate === "count" || aggregate === "count_distinct" || aggregate === "sum";
  switch (window) {
    case "":
      return undefined;
    case "running_total":
      return `Adds up from the first ${period} to this one${each}, whatever the result is sorted by.`;
    case "change":
    case "change_percent":
      return filled
        ? `Compares with the ${period} right before${each}. A ${period} without rows ${added ? "counts as 0" : "has no value"}.${window === "change_percent" ? " After 0 there is no percentage." : ""}`
        : `Compares with the ${period} right before${each}. It is empty if that ${period} has no rows.`;
    case "percent_of_total":
      return "The share of everything in the result, including rows that a limit leaves out.";
    case "percent_of_period":
      return isGrouped
        ? `The share of the total of its ${period}.`
        : `This needs another group besides the ${period}, because each ${period} would be 100 percent.`;
    case "rank":
      return `1 is the largest${bucket !== undefined && isGrouped ? ` in each ${period}` : ""}. Equal values share a rank.`;
  }
}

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

/** A key inside of JSON can be an empty text, and so can a value. */
export const keyName = (key: string) => (key === "" ? "(empty)" : key);

/** The value, and its table if the question has several. */
export function fieldName({ alias, column, json_path, formula }: Field, definition: Pick<Definition, "joins">): string {
  if (formula !== "") {
    return formula;
  }
  const table = definition.joins.length > 0 ? `${alias}.` : "";
  return [`${table}${column}`, ...json_path.map(keyName)].join(" › ");
}

export const arithmeticSymbols: Record<Arithmetic, string> = { plus: "+", minus: "−", times: "×", divide: "÷" };

/** Such as "(price + shipping) × quantity". It has parentheses where people would otherwise read another order. */
export function formulaWords({ operands }: Formula, definition: Pick<Definition, "joins">): string {
  const isSum = (operator: Arithmetic | "") => operator === "plus" || operator === "minus";
  return operands.reduce((before, operand, index) => {
    const value =
      operand.column === "" && operand.formula === "" ? operand.number || "…" : fieldName(operand, definition);
    if (operand.operator === "") {
      return value;
    }
    const isMixed = index > 1 && !isSum(operand.operator) && isSum(operands[index - 1]?.operator ?? "");
    return `${isMixed ? `(${before})` : before} ${arithmeticSymbols[operand.operator]} ${value}`;
  }, "");
}

export function columnName(column: Column, definition: Pick<Definition, "joins">, category: TypeCategory): string {
  const field = fieldName(column, definition);
  if (column.aggregate === "") {
    if (column.each_element) {
      return `each value of ${field}`;
    }
    return column.time_bucket === "" ? field : `${field} by ${bucketNames[column.time_bucket]}`;
  }
  const calculation =
    column.column === "" && column.formula === ""
      ? "Number of rows"
      : `${aggregateName(column.aggregate, category)} of ${field}`;
  return column.window_function === ""
    ? calculation
    : `${calculation}, ${windowNames[column.window_function].toLowerCase()}`;
}

/** The parameter is named by its label. */
export function filterValue(
  { operator, operands, parameter, list, list_column: column }: Filter,
  labelOf: (parameter: string) => string,
): string {
  if (list !== "") {
    return column === "" ? list : `${list} (${column})`;
  }
  if (parameter !== "") {
    return `(asks for ${labelOf(parameter)})`;
  }
  if (operator === "is_empty" || operator === "is_not_empty") {
    return "";
  }
  if (operator === "between") {
    return operands.map((value) => (value === "" ? "…" : value.replace("T", " "))).join(" and ") || "…";
  }
  if (operator === "in_period" && operands[0] !== undefined) {
    const words = describePeriod(operands[0]);
    return words.charAt(0).toLowerCase() + words.slice(1);
  }
  const shown = operands.slice(0, 4).map((value) => keyName(value.replace(/^(\d{4}-\d\d-\d\d)T/, "$1 ")));
  return operands.length === 0
    ? "…"
    : shown.join(", ") + (operands.length > shown.length ? ` and ${String(operands.length - shown.length)} more` : "");
}

export const filterName = (
  filter: Filter,
  definition: Pick<Definition, "joins">,
  category: TypeCategory,
  labelOf = (name: string) => name,
) => `${fieldName(filter, definition)} ${conditionName(filter, category)} ${filterValue(filter, labelOf)}`.trim();

/** The item of the panel that a part belongs to, such as filters[2] for filters[2].operands[0]. The row limit is one too. */
export const itemOf = (part: string) => /^(joins|formulas|columns|filters|sorts)\[\d+\]|^row_limit$/.exec(part)?.[0];

/** What a part of a definition is called within a sentence: "the filter on country". */
export function partName(part: string, definition: Definition): string {
  if (part === "row_limit") {
    return "the row limit";
  }
  const [, list, position] = /^(joins|formulas|columns|filters|sorts)\[(\d+)\]/.exec(part) ?? [];
  const index = Number(position);
  const [filter, column, join, sort] = [
    definition.filters[index],
    definition.columns[index],
    definition.joins[index],
    definition.sorts[index],
  ];
  const named = (each: Column | undefined) =>
    each === undefined ? undefined : `“${columnName(each, definition, "other")}”`;
  switch (list) {
    case "filters":
      return filter === undefined ? "a filter" : `the filter on ${fieldName(filter, definition)}`;
    case "formulas":
      return `the formula ${definition.formulas[index]?.name ?? ""}`.trim();
    case "columns":
      return named(column) ?? "a column";
    case "joins":
      return join === undefined
        ? "a table"
        : join.list === undefined
          ? `the table ${join.table}`
          : `the list ${join.list}`;
    case "sorts":
      return `the sort by ${named(sort && definition.columns[sort.column]) ?? "a column"}`;
    default:
      return "the question";
  }
}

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

/** A join of a foreign table, which has no keys: only names and types speak for it. */
export const guessWords = (
  { left_alias, left_columns, right_columns }: Pick<Join, "left_alias" | "left_columns" | "right_columns">,
  multiplies: boolean,
) =>
  `${multiplies ? "can be several" : "at most one"} for each row of ${left_alias}, by the names ${left_alias}.${left_columns.join(" and ")} and ${right_columns.join(" and ")}. Check that they mean the same`;

/** Such as "customer_id, by the month of ordered_at, 12 months". */
export const cohortWords = ({ who, time, period, periods }: Cohort, definition: Pick<Definition, "joins">) => {
  const named = (column: CohortColumn) =>
    definition.joins.length > 0 ? `${column.alias}.${column.column}` : column.column;
  return `${named(who)}, by the ${period} of ${named(time)}, ${String(periods)} ${period}s`;
};

/** What a definition does, step by step, for places that do not show the builder. */
export function stepsOf(definition: Definition): readonly { step: string; does: string }[] {
  const {
    source,
    joins,
    formulas,
    columns,
    filters,
    match_any: matchAny,
    sorts,
    row_limit,
    fill_periods,
    cohort,
    box,
    histogram,
  } = definition;
  const nameOf = (column: Column) => columnName(column, definition, "other");
  const named = (all: readonly Column[]) => all.map(nameOf).join(", ");
  const isSum = isSummary(definition);
  const groups = columns.filter(({ aggregate }) => aggregate === "");
  const sorted = sorts.flatMap(({ column, descending }) => {
    const by = columns[column];
    return by === undefined ? [] : [`${nameOf(by)}${descending ? ", descending" : ""}`];
  });
  const units = filterUnits(filters).map((unit) => {
    const words = unit
      .flatMap((index) => filters[index] ?? [])
      .map((filter) => filterName(filter, definition, "other"))
      .join(matchAny ? " and " : " or ");
    return matchAny && unit.length > 1 ? `(${words})` : words;
  });
  return [
    {
      step: "Table",
      does: [
        source.question_id === "" ? source.table : `the question ${source.alias}`,
        ...joins.map(({ table, list }) => (list === undefined ? table : `the list ${list}`)),
      ].join(", "),
    },
    ...formulas.map((formula) => ({ step: "Formula", does: `${formula.name} = ${formulaWords(formula, definition)}` })),
    ...(cohort !== undefined
      ? [{ step: "Retention (cohorts)", does: cohortWords(cohort, definition) }]
      : histogram !== undefined
        ? [{ step: "Distribution (histogram)", does: histogramWords(histogram, definition) }]
        : box !== undefined
          ? [{ step: "Distribution (box plot)", does: fieldName(box, definition) }]
          : isSum
            ? [{ step: "Summarize", does: named(columns.filter(({ aggregate }) => aggregate !== "")) }]
            : [{ step: "Columns", does: named(columns) }]),
    ...(isSum && groups.length > 0
      ? [
          {
            step: "For each",
            does: `${named(groups)}${fill_periods && hasPeriods(definition) ? ", also periods without rows" : ""}`,
          },
        ]
      : []),
    ...(matchAny && units.length > 0 ? [units.join(" or ")] : units).map((does) => ({ step: "Filter", does })),
    ...(sorted.length > 0 ? [{ step: "Sort", does: sorted.join("; ") }] : []),
    ...(row_limit > 0 ? [{ step: "Limit", does: `${row_limit.toLocaleString("en")} rows` }] : []),
  ];
}

/** "total, about 30 groups" */
export const histogramWords = ({ groups, width, ...field }: Histogram, definition: Definition) =>
  `${fieldName(field, definition)}${width > 0 ? `, groups of ${String(width)}` : groups > 0 ? `, about ${String(groups)} groups` : ""}`;

/** A definition in one text. */
export const describeDefinition = (definition: Definition) =>
  stepsOf(definition)
    .map(({ step, does }) => `${step}: ${does}`)
    .join("\n");
