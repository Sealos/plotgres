import type { ExcessKind, RightsCheck } from "../api/types";
import type { ConnectionWarning } from "./connection";

/** Something that the user of a connection may do besides reading. */
export interface Right {
  kind: "attribute" | "member" | "owner" | "database" | "schema" | "table" | "sequence" | "function" | "file_function";
  can: readonly string[];
  /** The first ones. */
  objects: readonly string[];
  count: number;
  source: "itself" | "group" | "public";
  group: string | null;
  /** Who can take it away, besides a superuser. */
  run_as: string | null;
  sql: string;
  /** With a group there is a choice: `sql` takes the user out of it, and this one takes the right from everybody in it. */
  group_sql: string | null;
}

export interface RightsAnswer {
  role: string;
  rights: readonly Right[];
  cut: boolean;
  refusal: string | null;
  warnings: readonly ConnectionWarning[];
}

/** What a user can do who has the worst of these rights, in a few words and in a sentence. */
export const excessWords: Record<ExcessKind, { short: string; long: string }> = {
  controls_server: { short: "Can control the server", long: "can control the database server" },
  changes_data: { short: "Can change data", long: "can change data" },
  creates_objects: { short: "Can create objects", long: "can create objects such as tables" },
  other: { short: "Can do more than read", long: "has rights it does not need for reading" },
};

/** The worst right that is too much, or undefined if there is none or nobody wants a warning. */
export const worstExcess = (check: RightsCheck | undefined): ExcessKind | undefined =>
  check?.excess.some(({ hidden }) => !hidden) === true ? check.excess[0]?.kind : undefined;

const attributes: Record<string, string> = {
  SUPERUSER: "Do everything on this server: read and change all data, and run programs",
  CREATEROLE: "Make and change other roles, and so give itself more rights",
  CREATEDB: "Create databases",
  REPLICATION: "Read every change to all databases, whatever its other rights",
  BYPASSRLS: "See all rows, also where row-level security should hide some",
};

const members: Record<string, string> = {
  pg_write_all_data: "Change the data in every table",
  pg_read_all_data: "Read every table, also those that are created later",
  pg_execute_server_program: "Run programs on the database server",
  pg_read_server_files: "Read files of the database server",
  pg_write_server_files: "Write files on the database server",
  pg_monitor: "See the queries of everyone on this server, with the values in them",
  pg_read_all_stats: "See the queries of everyone on this server, with the values in them",
  pg_signal_backend: "Stop the queries of others",
  pg_signal_autovacuum_worker: "Stop the clean-up of tables",
  pg_maintain: "Lock and rebuild every table",
  pg_checkpoint: "Make the server write everything to the disk",
  pg_create_subscription: "Make the server copy data from other servers",
  pg_use_reserved_connections: "Take the connections that are kept for administrators",
};

const verbs: Record<string, string> = {
  INSERT: "add rows",
  UPDATE: "change rows",
  DELETE: "delete rows",
  TRUNCATE: "empty tables",
  REFERENCES: "point foreign keys at tables",
  TRIGGER: "add triggers",
  MAINTAIN: "lock and rebuild tables",
};

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);
const listOf = (parts: readonly string[]) =>
  parts.length < 2 ? parts.join("") : `${parts.slice(0, -1).join(", ")} and ${parts.at(-1) ?? ""}`;

/** What it lets the user do, as the title of it. */
export function titleOf({ kind, can }: Right): string {
  const [first = ""] = can;
  switch (kind) {
    case "attribute":
      return attributes[first] ?? first;
    case "member":
      return members[first] ?? `Everything that ${first} gives`;
    case "owner":
      return `Do everything with ${first === "DATABASE" ? "databases" : first === "SCHEMA" ? "schemas" : "tables"} that it owns`;
    case "database":
      return capital(
        listOf(
          can.map((right) =>
            right === "CREATE"
              ? "create schemas"
              : right === "TEMPORARY"
                ? "create temporary tables, which can fill the disk"
                : "connect to other databases of this server",
          ),
        ),
      );
    case "schema":
      return "Create tables and functions";
    case "table":
      return capital(listOf(can.map((right) => verbs[right] ?? right)));
    case "sequence":
      return "Use up or reset the numbers of sequences";
    case "function":
      return "Run functions with the rights of their owner";
    case "file_function":
      return "Run functions that reach the files of the database server";
  }
}

/** Where it comes from, because each needs another SQL. */
export function sourceOf(right: Right, role: string): string {
  // Such as the schema public, which has no line of its own: nobody can take it from the owner alone.
  const more =
    right.kind === "owner" && right.can[0] === "DATABASE"
      ? " The owner of a database also has what the role pg_database_owner has. From PostgreSQL 15 on, that is the schema public."
      : "";
  return placeOf(right, role) + more;
}

function placeOf({ source, group, kind }: Right, role: string): string {
  switch (source) {
    case "itself":
      return kind === "owner" ? `${role} is the owner itself.` : `It was given to ${role} itself.`;
    case "group":
      return kind === "owner"
        ? `The owner is the group ${group ?? ""}, which ${role} belongs to.`
        : `It comes from the group ${group ?? ""}, which ${role} belongs to. Taking it from ${role} alone changes nothing.`;
    case "public":
      return `Every role has it, through PUBLIC. Taking it from ${role} alone changes nothing.`;
  }
}

export const whoRuns = ({ run_as: owner, group_sql: ofGroup }: Right, isOfGroup = false) =>
  ofGroup !== null && !isOfGroup
    ? "The user loses everything that the group gives. A superuser has to run it, or whoever administers the group."
    : owner === null
      ? "A superuser has to run it."
      : `${owner} or a superuser has to run it.`;
