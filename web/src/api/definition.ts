/*
 * A question that is built instead of written. The server
 * describes the parts in internal/builder/definition.go. Here every part is present and
 * empty if it is not used, so that two definitions can be compared as text.
 */
export interface TableUse {
  /** One use of a table in the question. The same table can be used again under another one. */
  alias: string;
  schema: string;
  table: string;
}

export interface Source extends TableUse {
  /** Another question, in place of a table. Then the schema and the table are empty. */
  question_id: string;
}

export interface Join extends TableUse {
  type: "inner" | "left";
  left_alias: string;
  left_columns: readonly string[];
  right_columns: readonly string[];
  /** The name of a pasted list, in place of a table. Then the schema and the table are empty. Without one it is absent. */
  list?: string;
}

export type JsonType = "text" | "number" | "boolean" | "date" | "timestamp";

/** A column of a table, a value inside a JSON column, or a formula. Without any of them, the rows. */
export interface Field {
  alias: string;
  column: string;
  json_path: readonly string[];
  json_type: JsonType | "";
  /** A value that does not fit the type is empty. Otherwise it stops the query, as in questions from before there was a choice. */
  json_lenient: boolean;
  /** The name of a formula, in place of a column. */
  formula: string;
}

export type Arithmetic = "plus" | "minus" | "times" | "divide";

/** Without a column and a formula, it is the number, which is empty while somebody types. */
export interface FormulaOperand extends Field {
  /** Between what comes before and this one. The first one has none. */
  operator: Arithmetic | "";
  number: string;
  empty_as_zero: boolean;
}

/** A number that is made of others in the same row, from the first to the last. */
export interface Formula {
  name: string;
  operands: readonly FormulaOperand[];
}

export type TimeBucket = "hour" | "day" | "week" | "month" | "quarter" | "year";
export type Aggregate = "count" | "count_distinct" | "sum" | "average" | "minimum" | "maximum";
export type WindowFunction =
  | "running_total"
  | "change"
  | "change_percent"
  | "percent_of_total"
  | "percent_of_period"
  | "rank";

/** A column of the result. If any has an aggregate, those without one form the groups. */
export interface Column extends Field {
  time_bucket: TimeBucket | "";
  aggregate: Aggregate | "";
  window_function: WindowFunction | "";
  label: string;
  /** A group for each value of a list. */
  each_element: boolean;
}

export type Operator =
  | "equals"
  | "not_equals"
  | "in"
  | "not_in"
  | "less"
  | "less_or_equal"
  | "greater"
  | "greater_or_equal"
  | "between"
  | "in_period"
  | "contains"
  | "not_contains"
  | "starts_with"
  | "ends_with"
  | "includes"
  | "not_includes"
  | "is_empty"
  | "is_not_empty";

export interface Filter extends Field {
  operator: Operator;
  operands: readonly string[];
  /** The parameter that gives the value instead of an operand. */
  parameter: string;
  /** A column of a pasted list in place of the operands, for "in" and "not_in". */
  list: string;
  list_column: string;
  /** Filters with the same number count as one, and are joined the other way than the rest. 0 is on its own. */
  group: number;
}

/** `column` is a position in the columns, from 0. */
export interface Sort {
  column: number;
  descending: boolean;
}

export type CohortPeriod = "week" | "month";

/** A column of a table. */
export type CohortColumn = Pick<Field, "alias" | "column">;

/** Asks who comes back, see internal/builder/cohort.go. */
export interface Cohort {
  /** Tells people apart. */
  who: CohortColumn;
  /** When they came. */
  time: CohortColumn;
  period: CohortPeriod;
  /** How many of the newest cohorts are shown, and how many periods of each. */
  periods: number;
}

/** Asks how the numbers of a field spread, see internal/builder/box.go. */
export type Box = Field;

/** Asks how often the numbers of a field occur, see internal/builder/histogram.go. A zero leaves it to the server. */
export interface Histogram extends Field {
  /** About how many groups there are. */
  groups: number;
  /** How wide each one is. */
  width: number;
}

export interface Definition {
  source: Source;
  joins: readonly Join[];
  /** A formula can use those before it. */
  formulas: readonly Formula[];
  columns: readonly Column[];
  filters: readonly Filter[];
  /** One filter, or one group of them, is enough. */
  match_any: boolean;
  sorts: readonly Sort[];
  /** 0 leaves only the limit of the connection. */
  row_limit: number;
  /** Also shows the periods of the only time group that have no rows. Without exactly one such group it does nothing, and stays for when there is one again. */
  fill_periods: boolean;
  /** There in place of columns, sorts and a limit. */
  cohort?: Cohort | undefined;
  /** There in place of calculations, sorts and a limit. The columns are then the one that forms the groups, or none. */
  box?: Box | undefined;
  histogram?: Histogram | undefined;
}

/** As the API sends it: what is empty is left out. */
export interface SentDefinition {
  source: Partial<Source> & Pick<Source, "alias">;
  joins?: readonly Join[];
  formulas?: readonly { name: string; operands: readonly Partial<FormulaOperand>[] }[];
  columns?: readonly Partial<Column>[];
  filters?: readonly (Partial<Filter> & Pick<Filter, "operator">)[];
  match_any?: boolean;
  sorts?: readonly (Partial<Sort> & Pick<Sort, "column">)[];
  row_limit?: number;
  fill_periods?: boolean;
  cohort?: Cohort | undefined;
  box?: Partial<Box> | undefined;
  histogram?: Partial<Histogram> | undefined;
}
