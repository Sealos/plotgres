/*
 * What the API says about the schema of a connection. The server describes the
 * fields in internal/catalog/catalog.go. Names and comments are untrusted text.
 */
export type TableKind = "table" | "partitioned_table" | "view" | "materialized_view" | "foreign_table";

export interface Catalog {
  loaded_at: string;
  /** Too large to be complete. */
  truncated?: boolean;
  schemas: readonly CatalogSchema[];
  /** By the `type_oid` of a column. */
  types?: Readonly<Record<string, CatalogType>>;
  /** Where foreign tables lead. Only administrators get it. */
  foreign_servers?: readonly { name: string; host?: string; port?: string; database?: string }[];
  /** The pasted lists that this person may use there. The server has them apart from the schema. */
  lists?: readonly { name: string; columns: readonly { name: string; type: string }[] }[];
}

/** Groups types that accept the same filters and calculations. */
export type TypeCategory =
  | "number"
  | "text"
  | "boolean"
  | "date"
  | "time"
  | "timestamp"
  | "interval"
  | "uuid"
  | "json"
  | "jsonb"
  | "binary"
  | "network"
  | "enum"
  | "array"
  | "range"
  | "other";

export interface CatalogType {
  category: TypeCategory;
  /** What an array or a range contains. */
  element?: TypeCategory;
  /** The labels of an enum. Absent if they are too many to load. */
  values?: readonly string[];
  /** All values that a domain accepts, if its conditions list them. */
  allowed?: readonly string[];
}

export interface CatalogSchema {
  name: string;
  comment?: string;
  tables: readonly CatalogTable[];
}

export interface CatalogTable {
  name: string;
  kind: TableKind;
  comment?: string;
  /** The planner's estimate. Absent until the table is analyzed. */
  estimated_rows?: number;
  has_children?: boolean;
  /** The connection may read only some columns, and the others are not here. */
  some_columns?: boolean;
  /** Where the rows of a foreign table are. The names are absent if it is no table of PostgreSQL. */
  foreign?: { server: string; schema?: string; table?: string };
  columns: readonly CatalogColumn[];
  primary_key?: readonly string[];
  unique?: readonly (readonly string[])[];
  foreign_keys?: readonly CatalogForeignKey[];
}

export interface CatalogColumn {
  name: string;
  position: number;
  type: string;
  type_oid: number;
  nullable?: boolean;
  comment?: string;
  /** All values that the conditions of the table accept, if they list them. */
  allowed?: readonly string[];
}

export interface CatalogForeignKey {
  name: string;
  columns: readonly string[];
  references: { schema: string; table: string; columns: readonly string[] };
}

export const kindNames: Record<TableKind, string> = {
  table: "table",
  partitioned_table: "partitioned table",
  view: "view",
  materialized_view: "materialized view",
  foreign_table: "foreign table",
};

/** Where the rows of a foreign table come from, in words. */
export function foreignSource({ foreign }: CatalogTable, servers: Catalog["foreign_servers"] = []): readonly string[] {
  if (foreign === undefined) {
    return [];
  }
  const { server, schema, table } = foreign;
  const place = servers.find(({ name }) => name === server);
  return [
    table === undefined
      ? `Read from the foreign server ${server}`
      : `Shows ${schema === undefined ? "" : `${schema}.`}${table} of the foreign server ${server}`,
    ...(place === undefined
      ? []
      : [
          `Which is ${place.database ?? "a database"} on ${place.host ?? "an unknown host"}, port ${place.port ?? "5432"}`,
        ]),
  ];
}

/** A table and the schema it is in. */
export interface Relation {
  schema: string;
  table: CatalogTable;
}

/** Column `from[i]` of one table equals column `to[i]` of the other. */
export interface Link {
  relation: Relation;
  pairs: readonly { from: string; to: string }[];
}

export interface CatalogIndex {
  relations: readonly Relation[];
  schemas: ReadonlyMap<string, ReadonlyMap<string, Relation>>;
  /** Without a schema: the table in "public", otherwise the first with this name. */
  byName: ReadonlyMap<string, Relation>;
  /** The names that tables of more than one schema have. */
  inSeveral: ReadonlySet<string>;
  /** Whether it has every table, so that a name can be known to be the only one. */
  complete: boolean;
  /** Tables that a foreign key connects, in both directions. */
  links: ReadonlyMap<CatalogTable, readonly Link[]>;
  lists: NonNullable<Catalog["lists"]>;
}

function build(catalog: Catalog): CatalogIndex {
  const schemas = new Map<string, Map<string, Relation>>();
  const byName = new Map<string, Relation>();
  const inSeveral = new Set<string>();
  const relations: Relation[] = [];
  for (const { name: schema, tables } of catalog.schemas) {
    const inSchema = new Map<string, Relation>();
    schemas.set(schema, inSchema);
    for (const table of tables) {
      const relation = { schema, table };
      relations.push(relation);
      inSchema.set(table.name, relation);
      if (byName.has(table.name)) {
        inSeveral.add(table.name);
      }
      if (schema === "public" || !byName.has(table.name)) {
        byName.set(table.name, relation);
      }
    }
  }
  const links = new Map<CatalogTable, Link[]>();
  const add = (from: CatalogTable, link: Link) => {
    const known = links.get(from);
    if (known === undefined) {
      links.set(from, [link]);
    } else {
      known.push(link);
    }
  };
  for (const relation of relations) {
    for (const { columns, references } of relation.table.foreign_keys ?? []) {
      const target = schemas.get(references.schema)?.get(references.table);
      if (target !== undefined) {
        const pairs = columns.map((from, index) => ({ from, to: references.columns[index] ?? "" }));
        add(relation.table, { relation: target, pairs });
        if (target !== relation) {
          add(target.table, { relation, pairs: pairs.map(({ from, to }) => ({ from: to, to: from })) });
        }
      }
    }
  }
  return {
    relations,
    schemas,
    byName,
    inSeveral,
    complete: catalog.truncated !== true,
    links,
    lists: catalog.lists ?? [],
  };
}

const indexes = new WeakMap<Catalog, CatalogIndex>();

/** Built once for each catalog, which must not change. */
export function indexCatalog(catalog: Catalog): CatalogIndex {
  let index = indexes.get(catalog);
  if (index === undefined) {
    index = build(catalog);
    indexes.set(catalog, index);
  }
  return index;
}

const compact = new Intl.NumberFormat("en", { notation: "compact", maximumSignificantDigits: 2 });

/** Short, and marked as an estimate: "≈ 1.2M". */
export function estimate(rows: number): string {
  return `≈ ${compact.format(rows)}`;
}
