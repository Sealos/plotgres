/* What can be added to a definition, as the server says. See docs/api.md. */
import type { ParameterType } from "../sql/parameters";
import type {
  Aggregate,
  Column,
  Field,
  JsonType,
  Join,
  Operator,
  SourceQuestion,
  Tables,
  TimeBucket,
  WindowFunction,
} from "./definition";

export interface OperatorOption {
  operator: Operator;
  operands: "none" | "one" | "two" | "many";
  /** Those that can give the value. */
  parameter_types?: readonly ("text" | "number" | "boolean" | "date" | "timestamp" | "period")[];
  /** Such a parameter needs to have several values. */
  several?: boolean;
  /** Rows without a value match. */
  keeps_empty?: boolean;
}

export interface AggregateOption {
  aggregate: Aggregate;
  window_functions?: readonly WindowFunction[];
}

export interface Options {
  operators: readonly OperatorOption[];
  aggregates: readonly AggregateOption[];
  time_buckets?: readonly TimeBucket[];
  /** It can also form groups. */
  sortable?: boolean;
  json_path?: boolean;
  /** The values of the list can form groups. */
  each_element?: boolean;
}

export interface JoinSuggestion {
  join: Join;
  /** Empty for a guess by names and types. */
  foreign_key: string;
  multiplies_rows?: boolean;
}

export interface Choices {
  joins: readonly JoinSuggestion[];
  /** The positions of the present joins that can repeat rows. */
  multiplying_joins: readonly number[];
  /** By the `type_oid` of a column. */
  types: Readonly<Record<string, Options>>;
  json_types: Readonly<Record<JsonType, Options>>;
  /** The calculations that need no column. */
  rows: readonly AggregateOption[];
  /** The question that the definition reads, unless it reads a table or that question does not work. */
  source?: SourceQuestion | null;
  /** The pasted lists that this person may use on the connection. */
  lists?: readonly SourceQuestion[];
}

/** What can be done with a field, or undefined if that is not known, for example because it is gone. */
export function optionsOf(choices: Choices | undefined, tables: Tables, field: Field): Options | undefined {
  if (choices === undefined) {
    return undefined;
  }
  if (field.formula !== "") {
    return choices.json_types.number; // Both are a number without a limit.
  }
  if (field.column === "") {
    return { operators: [], aggregates: choices.rows };
  }
  if (field.json_type !== "") {
    return choices.json_types[field.json_type];
  }
  const column = tables.column(field);
  return column && choices.types[String(column.type_oid)];
}

/** Whether the question can be sorted by a column of its result. The type of a JSON document has no order, for example. */
export const isSortable = (choices: Choices | undefined, tables: Tables, column: Column): boolean =>
  column.aggregate !== "" || optionsOf(choices, tables, column)?.sortable === true;

export interface Notice {
  /** The path of what it is about, such as filters[2].operands[0]. */
  part: string;
  message: string;
}

/** A definition as the server understood it. Either it has problems, or SQL. */
export interface Compiled {
  problems: readonly Notice[];
  warnings: readonly Notice[];
  /** The names of the columns of the result. */
  columns: readonly string[];
  sql: string | null;
}

/** Those about a part, or about something inside of it. */
export const noticesAt = (notices: readonly Notice[], part: string) =>
  notices.filter(
    (notice) => notice.part === part || notice.part.startsWith(`${part}.`) || notice.part.startsWith(`${part}[`),
  );

/** What the parameter of a filter can be, in the types that people declare. The best one comes first. */
export function parameterTypes(option: OperatorOption, columnType: string): readonly ParameterType[] {
  return (option.parameter_types ?? []).flatMap((type): ParameterType[] => {
    if (type === "number" && /^(smallint|integer|bigint)$/.test(columnType)) {
      return ["integer"];
    }
    return type === "text" && columnType === "uuid" ? ["uuid"] : [type];
  });
}
