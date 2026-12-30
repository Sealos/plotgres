import type { AccessLevel } from "../api/types";

export type Product = "metabase" | "redash";

export const productNames: Record<Product, string> = { metabase: "Metabase", redash: "Redash" };

/** An installation from which something was imported before. */
export interface ImportSource {
  id: string;
  product: Product;
  address: string;
  last_imported_at: string;
}

export interface Note {
  text: string;
  todo?: string;
}

export type ConnectionAction = "create" | "use" | "left_out";

export interface ImportedConnection {
  id: string;
  name: string;
  address: string;
  database: string;
  action: ConnectionAction;
  connection_id?: string;
  connection_name?: string;
  default_access: AccessLevel;
  problem?: string;
  notes: readonly Note[];
}

export type ItemAction =
  | "create"
  | "update"
  | "unchanged"
  | "changed_here"
  | "archived_here"
  | "deleted_here"
  | "left_out"
  | "closed_there"
  | "none";

export interface ImportedItem {
  id: string;
  name: string;
  folder: readonly string[];
  connection_id?: string;
  result: "converted" | "approximated" | "skipped";
  action: ItemAction;
  private: boolean;
  private_reason?: string;
  moves: boolean;
  /** Whether an update shows others what not everybody may see there. */
  publishes: boolean;
  /** What goes or stops here with an update, in sentences of the server. */
  ends: readonly string[];
  /** Who else sees the update, such as people without an account. */
  outside: readonly string[];
  notes: readonly Note[];
  local_id?: string;
}

/** What an import would do, or did. */
export interface ImportReport {
  plan: string;
  product: Product;
  version: string;
  tested: boolean;
  address: string;
  connections: readonly ImportedConnection[];
  questions: readonly ImportedItem[];
  dashboards: readonly ImportedItem[];
  other: readonly string[];
  /** Why this import would fail. */
  problem?: string;
}

export type ItemKind = "question" | "dashboard";

export interface Choices {
  same_as: string;
  folder_id: string;
  connections: readonly { id: string; action: ConnectionAction; connection_id: string }[];
  leave_out: readonly { kind: ItemKind; id: string }[];
  overwrite: readonly { kind: ItemKind; id: string }[];
}

export const resultNames: Record<ImportedItem["result"], string> = {
  converted: "Converted",
  approximated: "Approximated",
  skipped: "Skipped",
};

const plans: Record<ItemAction, string> = {
  create: "New",
  update: "Updated, because it changed there",
  unchanged: "Nothing to do: it is here as it is there",
  changed_here: "Stays as it is, because someone changed it here",
  archived_here: "Stays in the archive",
  deleted_here: "Stays deleted, because someone deleted it here",
  left_out: "Left out",
  closed_there: "Stays as it is: it changed there, and is no longer visible to everyone there, but others see it here",
  none: "Not imported",
};

/** What happens to something, in words. */
export function describePlan({ action, moves }: ImportedItem): string {
  if (!moves) {
    return plans[action];
  }
  if (action === "changed_here") {
    return "Moved to a team folder, with the changes that someone made here";
  }
  return action === "update" ? "Updated, and moved to a team folder" : "Moved to a team folder";
}

/** What it means to take something from there although it was left alone. */
export function describeOverwrite({ local_id: id, action, publishes }: ImportedItem): string {
  if (id === undefined) {
    return "Import it again";
  }
  if (action === "closed_there") {
    return "Update it, so that others see what is private there now";
  }
  return `Take it from there, and lose what was changed here${publishes ? ". Others then see what is private there now" : ""}`;
}

/** Whether something is written or moved. */
export const isWork = ({ action, moves }: ImportedItem) => action === "create" || action === "update" || moves;

const count = (n: number, word: string) => `${n === 1 ? "one" : n.toLocaleString("en")} ${word}${n === 1 ? "" : "s"}`;

/** Such as "3 questions and one dashboard". Empty if there are none. */
export function countItems(questions: number, dashboards: number): string {
  return [questions > 0 ? count(questions, "question") : "", dashboards > 0 ? count(dashboards, "dashboard") : ""]
    .filter((text) => text !== "")
    .join(" and ");
}

/** What the import does as a whole, in sentences. */
export function summarize({ questions, dashboards, connections }: ImportReport): string[] {
  const of = (matches: (item: ImportedItem) => boolean) =>
    countItems(questions.filter(matches).length, dashboards.filter(matches).length);
  const lines: [string, string][] = [
    ["New", of(({ action }) => action === "create")],
    ["Updated", of(({ action }) => action === "update")],
    ["Shared with the team", of(({ moves }) => moves)],
    [
      "New connections",
      connections
        .filter(({ action, problem }) => action === "create" && problem === undefined)
        .map(({ name }) => name)
        .join(", "),
    ],
    ["Not changed", of((item) => !isWork(item) && item.action !== "none" && item.action !== "left_out")],
    ["Left out", of(({ action }) => action === "left_out")],
    ["Skipped", of(({ action }) => action === "none")],
    ["Something goes or stops", of(({ ends }) => ends.length > 0)],
    ["Others see or use it", of(({ outside }) => outside.length > 0)],
  ];
  return lines.filter(([, what]) => what !== "").map(([label, what]) => `${label}: ${what}`);
}
