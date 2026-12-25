import type { Named } from "../api/types";

/** The types that a column of a list can have, as the server calls them. */
export type ListType = "text" | "integer" | "number" | "date" | "timestamp" | "boolean";

export const typeNames: Readonly<Record<ListType, string>> = {
  text: "Text",
  integer: "Whole number",
  number: "Number",
  date: "Day",
  timestamp: "Day and time",
  boolean: "Yes or no",
};

export interface ListColumn {
  name: string;
  type: ListType;
}

/** A list that somebody pasted. */
export interface PastedList {
  id: string;
  name: string;
  connection: Named;
  private: boolean;
  owner: Named;
  columns: readonly ListColumn[];
  row_count: number;
  version: number;
  updated_at: string;
  updated_by: Named;
  /** Whether this person may replace, share and delete it. */
  may_change: boolean;
}

/** Where a list is used, as far as this person may know. */
export interface ListUsage {
  questions: readonly (Named & { gives_events: boolean })[];
  /** Those that people outside see. */
  dashboards: readonly (Named & { public_link: boolean; embedded: boolean })[];
}

export type Row = readonly (string | null)[];

export type Separator = "tab" | "semicolon" | "comma" | "nothing";
export type Numbers = "point" | "comma";
export type Days = "day" | "month";

/** What is sent, with how to read it. What is left out is found out. */
export interface Pasted {
  text: string;
  is_file: boolean;
  separator?: Separator;
  header?: boolean;
  numbers?: Numbers;
  days?: Days;
  columns?: readonly ListColumn[];
}

/** What the server made of it. */
export interface Reading {
  /** Empty if each row can be one number or two cells. */
  separator: Separator | "";
  header: boolean;
  columns: readonly ListColumn[];
  asks_numbers: boolean;
  numbers: Numbers | "";
  asks_days: boolean;
  days: Days | "";
  row_count: number;
  rows: readonly Row[];
  problems: readonly { row: number; column: string; value: string; message: string }[];
  problem_count: number;
}

/** How SQL names a list. */
export const inSql = (name: string) => `{{list:${name}}}`;
