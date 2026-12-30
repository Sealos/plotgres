import type { TableColumn, TableLink, TableRule } from "../api/types";
import { compareNumbers } from "../charts/decimal";
import { createFormat, type FormatSpec } from "../charts/format";
import { placeWriter } from "./places";
import { dateWriter } from "./readable";
import { displayText, isNumeric, isTemporal, type ResultColumn, type ResultSet, type Value } from "./resultSet";
import type { TableSort } from "./sorting";
import { sorted } from "./sorting";
import { numberWriter } from "./writeNumber";

// How a table shows the columns of a result. The server does the same for reports and files, in
// internal/questions/table.go and links.go, and tableCases.json has examples that the tests of both check.

/** A column of a table: its place in the result, and its settings if it has any. */
export interface Placed {
  position: number;
  settings: TableColumn | undefined;
}

const uniqueIndex = (names: readonly string[], name: string) => {
  const at = names.indexOf(name);
  return names.lastIndexOf(name) === at ? at : -1;
};

/**
 * All columns in the order of the table, also hidden ones. One that the settings do not know follows the one that is
 * before it in the result.
 */
export function inTableOrder(names: readonly string[], settings: readonly TableColumn[]): Placed[] {
  const order: Placed[] = settings
    .map((each) => ({ position: uniqueIndex(names, each.column), settings: each }))
    .filter(({ position }) => position >= 0);
  const known = new Set(order.map(({ position }) => position));
  for (const position of names.keys()) {
    if (!known.has(position)) {
      order.splice(order.findIndex((other) => other.position === position - 1) + 1, 0, {
        position,
        settings: undefined,
      });
    }
  }
  return order;
}

/** Those that are shown. Hiding a name hides every column that has it. */
export function arrange(names: readonly string[], settings: readonly TableColumn[]): Placed[] {
  const hidden = new Set(settings.filter((each) => each.hidden).map(({ column }) => column));
  return inTableOrder(names, settings).filter(({ position }) => !hidden.has(names[position] ?? ""));
}

/** A value as PostgreSQL writes it, with its type. */
export interface Cell {
  text: Value;
  type: string;
}

const placeholder = /\{\{(.+?)\}\}/g;
/** What no address has: it has to be encoded, or browsers read it in different ways. */
const unsafe = /[\u0000-\u0020\u007f-\u00a0\u1680\u2000-\u200f\u2028-\u202f\u205f-\u206f\u3000\ufeff\\<>"]/;
const outside = /^https?:\/\/([a-z0-9.-]+|\[[0-9a-f:.]+\])(:\d{1,5})?([/?#].*)?$/i;
const inside = /^\/([^/].*)?$/;
const whole = /^https?:\/\/[^/?#@]+([/?#].*)?$/i;
/** Whether a part of the path is . or .., which leads to another path. */
const leavesPath = (address: string) => /(^|\/)(\.|%2e){1,2}(\/|$)/i.test(address.split(/[?#]/, 1)[0] ?? "");
const longest = 2000;

/** Whether an address can be saved: it names its host itself, and only what follows has values. */
export function isTemplate(address: string): boolean {
  const plain = address.replace(placeholder, "{}");
  return !unsafe.test(plain) && !leavesPath(plain) && (outside.test(plain) || inside.test(plain));
}

/** Whether a link leads to a dashboard that can be opened, with every value that its author wanted. */
export const leadsToDashboard = ({ dashboard_id: id, dashboard_name: name, filters }: TableLink) =>
  id !== null && name !== null && filters.every((filter) => filter.name !== undefined && filter.type !== "period");

/** A value as a filter takes it. */
function forFilter({ text, type }: Cell, kind: string | undefined): string | undefined {
  if (text === null || text === "") {
    return undefined;
  }
  const shown = displayText(text, type);
  return kind !== "date" ? shown : /^\d{4}-\d\d-\d\d( |$)/.test(shown) ? shown.slice(0, 10) : undefined;
}

function encoded(text: string): string | undefined {
  try {
    return encodeURIComponent(text);
  } catch {
    return undefined; // Half of a character.
  }
}

/**
 * Where a value leads: an address with http or https, or a path inside of Plotgres. Undefined if there is no link. A
 * value never decides about the protocol or the host, unless it is the whole address, which people then read.
 */
export function addressOf(
  link: TableLink | null | undefined,
  own: Cell,
  valueOf: (column: string) => Cell | undefined,
): string | undefined {
  if (link == null || own.text === null) {
    return undefined;
  }
  let address: string;
  if (link.kind === "dashboard") {
    if (!leadsToDashboard(link)) {
      return undefined;
    }
    const values = link.filters.map(({ name = "", type, column }) => {
      const cell = valueOf(column);
      const value = cell && forFilter(cell, type);
      const [first, second] = [encoded(name), value === undefined ? undefined : encoded(value)];
      return first === undefined || second === undefined ? undefined : `${first}=${second}`;
    });
    if (values.includes(undefined)) {
      return undefined;
    }
    address = `/dashboards/${link.dashboard_id ?? ""}${values.length === 0 ? "" : `?${values.join("&")}`}`;
  } else if (link.url === "") {
    address = own.text;
    if (unsafe.test(address) || !whole.test(address)) {
      return undefined;
    }
  } else {
    let isMissing = !isTemplate(link.url);
    address = link.url.replace(placeholder, (_, name: string) => {
      const { text = null, type = "" } = valueOf(name) ?? {};
      const part = text === null || text === "" ? undefined : encoded(displayText(text, type));
      isMissing ||= part === undefined;
      return part ?? "";
    });
    if (isMissing || leavesPath(address)) {
      return undefined;
    }
  }
  // In bytes, as the server counts.
  return new TextEncoder().encode(address).length > longest ? undefined : address;
}

/** Short enough to be calculated with. */
const isNumber = (text: string) => text.length <= 1000 && /^[+-]?\d+(\.\d*)?(e[+-]?\d{1,3})?$/i.test(text);

/** The order of a value and that of a rule, if both are numbers or times. If the rule has only a day, so has the value then. */
function compare(text: string, rule: string, type: string): number | undefined {
  if (isNumeric(type)) {
    return isNumber(text) && isNumber(rule) ? compareNumbers(text, rule) : undefined;
  }
  if (
    !isTemporal(type) ||
    !/^\d{4}-\d\d-\d\d( \d\d:\d\d(:\d\d)?)?$/.test(rule) ||
    !/^\d{4}-\d\d-\d\d( |$)/.test(text) ||
    text.endsWith(" BC")
  ) {
    return undefined;
  }
  const moment = rule.length === 16 ? `${rule}:00` : rule;
  const value = (text.length === 10 ? `${text} 00:00:00` : text).slice(0, moment.length);
  return value < moment ? -1 : value > moment ? 1 : 0;
}

function matches({ operator, value: wanted }: TableRule, { text, type }: Cell): boolean {
  if (text === null || text === "" || operator === "is_empty") {
    return operator === "is_empty" && (text === null || text === "");
  }
  const shown = displayText(text, type);
  if (operator === "contains") {
    return shown.toLowerCase().includes(wanted.toLowerCase());
  }
  const order = compare(shown, wanted, type);
  switch (operator) {
    case "equals":
      return order === undefined ? shown === wanted : order === 0;
    case "not_equals":
      return order === undefined ? shown !== wanted : order !== 0;
    case "less":
      return order !== undefined && order < 0;
    case "less_or_equal":
      return order !== undefined && order <= 0;
    case "greater":
      return order !== undefined && order > 0;
    case "greater_or_equal":
      return order !== undefined && order >= 0;
  }
}

/** The colour of a value. The first rule that is true decides. */
export const colorOf = (settings: TableColumn | undefined, cell: Cell) =>
  settings?.colors.find((rule) => matches(rule, cell))?.color;

export const formatOf = ({
  number_style: numbers,
  decimals,
  number_prefix: prefix,
  number_suffix: suffix,
  date_style: dates,
}: TableColumn): FormatSpec => ({ numbers, ...(decimals === null ? {} : { decimals }), prefix, suffix, dates });

const hasNumberFormat = ({ number_style, decimals, number_prefix, number_suffix }: TableColumn) =>
  number_style !== "auto" || decimals !== null || number_prefix !== "" || number_suffix !== "";

/** How the values of a column are written, in the language of the browser. */
export function writerFor(
  { name, type, period }: ResultColumn,
  settings: TableColumn | undefined,
  inTable: boolean,
): (text: string) => string {
  if (isNumeric(type)) {
    if (settings === undefined || !hasNumberFormat(settings)) {
      return numberWriter(name, inTable);
    }
    const format = createFormat(formatOf(settings));
    return (text) => format.number(text);
  }
  if (isTemporal(type) && settings !== undefined && settings.date_style !== "auto") {
    const format = createFormat(formatOf(settings));
    return (text) => format.date(text, text.includes(":") && !/ 00:00:00([+-][\d:]+)?$/.test(text));
  }
  return dateWriter(period) ?? placeWriter({ type }) ?? ((text) => displayText(text, type));
}

/** A result with the columns that a table shows. */
export interface View extends ResultSet {
  /** The settings of each column, and its place in the result. */
  readonly placed: readonly Placed[];
  /** All of the result, with its rows in the order of the table. */
  readonly source: ResultSet;
  /** Where a cell leads. */
  link: (row: number, column: number) => string | undefined;
}

/** What is the same for all rows. It keeps its columns, so that a table can tell another result from more rows. */
export function arrangement(columns: readonly ResultColumn[], settings: readonly TableColumn[] = []) {
  const names = columns.map(({ name }) => name);
  const placed = arrange(names, settings);
  const shown = placed.flatMap(({ position, settings: own }) => {
    const column = columns[position];
    return column === undefined
      ? []
      : [own === undefined || own.label === "" ? column : { ...column, title: own.label }];
  });
  return { placed, columns: settings.length === 0 ? columns : shown, find: (name: string) => uniqueIndex(names, name) };
}

/** A result as a table shows it. A sort is about a column of the result. */
export function viewOf(
  result: ResultSet,
  { placed, columns, find } = arrangement(result.columns),
  sort?: TableSort,
): View {
  const rows = sort === undefined ? result : sorted(result, sort);
  const cell = (row: number, position: number): Cell => ({
    text: rows.value(row, position),
    type: result.columns[position]?.type ?? "",
  });
  return {
    ...rows,
    columns,
    placed,
    source: rows,
    value: (row, column) => rows.value(row, placed[column]?.position ?? -1),
    link: (row, column) => {
      const { position = -1, settings } = placed[column] ?? {};
      return addressOf(settings?.link, cell(row, position), (name) => {
        const at = find(name);
        return at < 0 ? undefined : cell(row, at);
      });
    },
  };
}
