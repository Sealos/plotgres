import type { TlsMode } from "../api/types";
import type { Catalog } from "../sql/catalog";

export interface ForeignSchema {
  name: string;
  tables: readonly string[];
}

/** What the server needs to write the SQL. See docs/api.md. */
export interface ForeignSetup {
  host: string;
  port: number;
  database: string;
  tls_mode: TlsMode;
  certificate_file: string;
  /** The code of an earlier setup, or empty for a new one. */
  setup: string;
  /** Empty for a new name. */
  remote_role: string;
  server: string;
  local_schema: string;
  schemas: readonly ForeignSchema[];
}

export interface ForeignScripts {
  there: string;
  here: string;
  undo_here: string;
  undo_there: string;
  setup: string;
  remote_role: string;
  notices: readonly string[];
}

export interface ForeignServer {
  name: string;
  host?: string;
  port?: string;
  database?: string;
  tables: number;
  readable_tables: number;
}

export interface ForeignFinding {
  state: "ok" | "warning" | "failed";
  message: string;
  advice?: string;
  detail?: string;
}

export interface ForeignReport {
  works: boolean;
  findings: readonly ForeignFinding[];
}

/** Those of which a connection may read only some columns. The SQL grants whole tables, so it would show the others. */
export const partlyHidden = ({ schemas }: Catalog): readonly string[] =>
  schemas.flatMap(({ name, tables }) =>
    tables.filter((table) => table.some_columns === true).map((table) => `${name}.${table.name}`),
  );

/** The tables of a connection that another database can show. */
export function tablesToAdd({ schemas }: Catalog): readonly ForeignSchema[] {
  return schemas
    .map(({ name, tables }) => ({
      name,
      tables: tables
        .filter(({ kind, some_columns: isPartly }) => kind !== "foreign_table" && isPartly !== true)
        .map((table) => table.name),
    }))
    .filter(({ tables }) => tables.length > 0);
}

/** Names can contain any character except this one. */
export const chosenKey = (schema: string, table: string) => `${schema}\0${table}`;

/** Every table by its name, never "all of the schema": the connection may not be able to read all of them. */
export const chosenSchemas = (
  available: readonly ForeignSchema[],
  chosen: ReadonlySet<string>,
): readonly ForeignSchema[] =>
  available
    .map(({ name, tables }) => ({ name, tables: tables.filter((table) => chosen.has(chosenKey(name, table))) }))
    .filter(({ tables }) => tables.length > 0);

/**
 * Reads one schema or table in each line, such as `public`, `public.orders` or
 * `"My schema"."a.b"`. As in SQL, capitals count only in double quotes. A line that is neither
 * is returned as the text of an error.
 */
export function parseTables(text: string): { schemas: readonly ForeignSchema[] } | { wrong: string } {
  const found = new Map<string, string[] | "all">();
  for (const line of text
    .split("\n")
    .map((each) => each.trim())
    .filter((each) => each !== "")) {
    const parts = /^("(?:[^"]|"")+"|[^".]+)(?:\.("(?:[^"]|"")+"|[^".]+))?$/.exec(line);
    if (parts?.[1] === undefined) {
      return { wrong: line };
    }
    const nameOf = (part: string) =>
      part.startsWith('"')
        ? part.slice(1, -1).replaceAll('""', '"')
        : part.replaceAll(/[A-Z]/g, (letter) => letter.toLowerCase());
    const schema = nameOf(parts[1]);
    const known = found.get(schema) ?? [];
    if (parts[2] === undefined) {
      found.set(schema, "all");
    } else if (known !== "all") {
      const table = nameOf(parts[2]);
      found.set(schema, known.includes(table) ? known : [...known, table]);
    }
  }
  return { schemas: [...found].map(([name, tables]) => ({ name, tables: tables === "all" ? [] : tables })) };
}

/** A name that needs no quotes, for something new. */
export function simpleName(text: string, fallback: string): string {
  const name = text
    .normalize("NFKD")
    .toLowerCase()
    .replaceAll("ß", "ss")
    .replaceAll(/[\u0300-\u036f]/g, "")
    .replaceAll(/[^a-z0-9]+/g, "_")
    .replaceAll(/^_+|_+$/g, "")
    .slice(0, 40);
  return /^[a-z]/.test(name) && !name.startsWith("pg_") ? name : fallback;
}

/** What to propose for another database. `name` is that of its connection, if it has one. */
export function proposedNames(name: string) {
  const local = simpleName(name, "other");
  return { local_schema: local, server: `${local}_server` };
}
