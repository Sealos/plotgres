/*
 * What a part of a chart means as groups of a question, and as values of filters and parameters. docs/adr/0046 has the
 * reasons. Where the rows of the part do not tell it exactly, there is a sentence that says so, and never a guess.
 */
import type { ClickValue } from "../api/types";
import { writePeriod } from "../results/readable";
import { displayText, headingOf, isTemporal, type Period, type ResultSet, type Value } from "../results/resultSet";
import { problemWithValue } from "../sql/parameters";
import type { ChartPart } from "./part";

/** What a column of the definition has in a part, as the server takes it. */
export interface PartGroup {
  /** Its place in the columns. */
  column: number;
  values?: readonly string[];
  /** Whether the group without a value is there. */
  empty?: boolean;
}

export interface Problem {
  problem: string;
}

const mostGroups = 1000;
/** More would make an address that not every server takes. */
const mostInAddress = 100;

const isWhole = ({ truncated, limited, partial }: ResultSet) => !truncated && limited !== true && partial !== true;

const distinct = ({ result, rows }: ChartPart, column: number): readonly Value[] => [
  ...new Set(rows.map((row) => result.value(row, column))),
];

/** Whether these values describe the rows of the part and no others of the result. */
function areOnly({ result, rows }: ChartPart, sets: ReadonlyMap<number, ReadonlySet<Value>>): boolean {
  const own = new Set(rows);
  const matching = Array.from({ length: result.rowCount }, (_, row) => row).filter((row) =>
    [...sets].every(([column, values]) => values.has(result.value(row, column))),
  );
  return matching.length === own.size;
}

/**
 * The groups that a part has, out of the columns that form groups. One row has a value in each. Several rows have the values of
 * the columns that placed them, if the result is whole: at a limit, others with the same values can be missing.
 */
export function groupsOf(part: ChartPart, groups: readonly number[]): readonly PartGroup[] | Problem {
  const of = (columns: readonly number[]) =>
    new Map(columns.map((column) => [column, new Set(distinct(part, column))]));
  let sets = of(groups);
  if (part.rows.length !== 1) {
    const combinations = [...sets.values()].reduce((product, values) => product * values.size, 1);
    if (combinations !== part.rows.length) {
      sets = of(groups.filter((column) => part.places.includes(column)));
      if (!isWhole(part.result)) {
        return {
          problem:
            "This stands for several rows of a result that was cut at a limit, so nobody can say what else belongs to it.",
        };
      }
      if (!areOnly(part, sets)) {
        return {
          problem:
            "This stands for several rows that have no values in common, so nobody can say what belongs to it. Show it as a table and choose one row.",
        };
      }
    }
  }
  if ([...sets.values()].some(({ size }) => size > mostGroups)) {
    return {
      problem: `This stands for more than ${mostGroups.toLocaleString("en")} values, which is too many to continue with.`,
    };
  }
  return [...sets].map(([column, values]) => {
    const texts = [...values].filter((value) => value !== null);
    return { column, ...(texts.length === 0 ? {} : { values: texts }), ...(values.has(null) ? { empty: true } : {}) };
  });
}

const day = 86_400_000;

/** The days of a period that begins with a date of PostgreSQL, as a filter for a period takes them. */
export function daysFrom(text: string, period: Exclude<Period, "hour">): string | undefined {
  const [, year, month, date] =
    /^(\d{4})-(\d\d)-(\d\d)(?: \d\d:\d\d(?::[\d.]+)?(?:[+-][\d:]+)?)?$/.exec(text)?.map(Number) ?? [];
  if (year === undefined || month === undefined || date === undefined) {
    return undefined;
  }
  const at = (y: number, m: number, d: number) => {
    const moment = new Date(0);
    moment.setUTCFullYear(y, m, d); // Date.UTC takes the years before 100 for those of the last century.
    return moment;
  };
  const next = {
    day: () => at(year, month - 1, date + 1),
    week: () => at(year, month - 1, date + 7),
    month: () => at(year, month, date),
    quarter: () => at(year, month + 2, date),
    year: () => at(year + 1, month - 1, date),
  }[period]();
  const last = new Date(next.getTime() - day).toISOString().slice(0, 10);
  return `${text.slice(0, 10)}..${last}`;
}

/** The values that a click gives to filters or parameters, by their names. */
export function clickedValues(
  part: ChartPart,
  values: readonly ClickValue[],
): { values: Readonly<Record<string, readonly string[]>> } | Problem {
  const { result } = part;
  const found: Record<string, readonly string[]> = {};
  for (const { column: name, name: target = "", type = "text", multiple, period: said } of values) {
    const column = result.columns.findIndex((each) => each.name === name);
    const described = result.columns[column];
    if (described === undefined || result.columns.some((each, index) => index !== column && each.name === name)) {
      return {
        problem: `The result has no column ${name} any more, or several. Someone who can edit the dashboard can choose another one.`,
      };
    }
    const heading = headingOf(described);
    const texts = distinct(part, column);
    if (texts.some((text) => text === null || text === "")) {
      return { problem: `${heading} has no value here, and a filter cannot look for that.` };
    }
    if (texts.length > 1 && multiple !== true) {
      return {
        problem: `This stands for ${texts.length.toLocaleString("en")} values of ${heading}, and the filter takes one.`,
      };
    }
    if (texts.length > mostInAddress) {
      return {
        problem: `This stands for ${texts.length.toLocaleString("en")} values of ${heading}, which are too many for a filter.`,
      };
    }
    const converted: string[] = [];
    for (const text of texts as readonly string[]) {
      const value = toFilter(text, described.type, type, described.period ?? said);
      if (value === undefined || problemWithValue(type, value) !== undefined) {
        return { problem: `The filter cannot take ${displayText(text, described.type)}.` };
      }
      converted.push(value);
    }
    found[target] = [...new Set(converted)];
  }
  return { values: found };
}

function toFilter(text: string, from: string, to: ClickValue["type"], period: Period | undefined): string | undefined {
  if (to === "period") {
    return period === undefined || period === "hour" ? undefined : daysFrom(text, period);
  }
  if (to === "date") {
    return /^\d{4}-\d\d-\d\d( |$)/.test(text) ? text.slice(0, 10) : undefined;
  }
  return displayText(text, from);
}

/** A value of a column in a few words. */
export function valueText({ result }: ChartPart, column: number, value: Value): string {
  const { type = "", period, ...described } = result.columns[column] ?? { name: "" };
  if (value === null || value === "") {
    return `${value === null ? "no" : "empty"} ${headingOf(described)}`;
  }
  const text = isTemporal(type) ? writePeriod(value, period) : displayText(value, type);
  return text.length > 60 ? `${text.slice(0, 60)}…` : text;
}

/** What a part is called, by the columns that form its groups, or by the cell that was pressed. */
export function labelOfPart(part: ChartPart, groups: readonly number[]): string {
  if (part.label !== undefined) {
    return part.label;
  }
  const columns = groups.length > 0 ? groups : part.column === undefined ? [] : [part.column];
  return columns
    .map((column) =>
      distinct(part, column)
        .slice(0, 3)
        .map((value) => valueText(part, column, value))
        .join(", "),
    )
    .join(", ");
}

/** The address of a page with these values, as its filters or its parameters read them. */
export function addressWith(path: string, values: Readonly<Record<string, readonly string[]>>): string {
  const address = new URLSearchParams(
    Object.entries(values).flatMap(([name, all]) => all.map((value) => [name, value])),
  );
  return address.size === 0 ? path : `${path}?${address.toString()}`;
}
