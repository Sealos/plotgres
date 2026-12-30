import type { Catalog, CatalogColumn, CatalogTable } from "../sql/catalog";

export type SchemaRow = {
  key: string;
  name: string;
  /** Position among its neighbours, for screen readers. */
  position: number;
  siblings: number;
} & (
  | { kind: "schema"; expanded: boolean }
  | { kind: "table"; expanded: boolean; schema: string; table: CatalogTable }
  | { kind: "column"; schema: string; table: CatalogTable; column: CatalogColumn }
);

// Names can contain any character except this one.
const keyOf = (...path: string[]) => path.join("\0");

/**
 * The rows of the tree that are open. A search keeps the tables whose name contains
 * it, and those with such a column, which open to show only these columns.
 * `toggled` holds what was opened or closed by hand, which wins. `only` leaves out the tables for which it
 * is false, and schemas without others.
 */
export function visibleRows(
  { schemas }: Pick<Catalog, "schemas">,
  query: string,
  toggled: ReadonlyMap<string, boolean>,
  only?: (schema: string, table: string) => boolean,
): SchemaRow[] {
  const search = query.trim().toLowerCase();
  const matches = (name: string) => name.toLowerCase().includes(search);
  const main = schemas.find(({ name }) => name === "public") ?? schemas[0];

  const found = schemas.flatMap((schema) => {
    const wanted = only === undefined ? schema.tables : schema.tables.filter(({ name }) => only(schema.name, name));
    if (search === "") {
      return only !== undefined && wanted.length === 0
        ? []
        : [{ schema, tables: wanted.map((table) => ({ table, columns: table.columns, open: false })) }];
    }
    const tables = wanted.flatMap((table) => {
      if (matches(table.name) || matches(`${schema.name}.${table.name}`)) {
        return [{ table, columns: table.columns, open: false }];
      }
      const columns = table.columns.filter(({ name }) => matches(name));
      return columns.length === 0 ? [] : [{ table, columns, open: true }];
    });
    return tables.length === 0 && (only !== undefined || !matches(schema.name)) ? [] : [{ schema, tables }];
  });

  const rows: SchemaRow[] = [];
  for (const [schemaIndex, { schema, tables }] of found.entries()) {
    const key = keyOf(schema.name);
    const expanded = toggled.get(key) ?? (search !== "" || only !== undefined || schema === main);
    rows.push({ kind: "schema", key, name: schema.name, position: schemaIndex + 1, siblings: found.length, expanded });
    if (!expanded) {
      continue;
    }
    for (const [tableIndex, { table, columns, open }] of tables.entries()) {
      const tableKey = keyOf(schema.name, table.name);
      const tableExpanded = toggled.get(tableKey) ?? open;
      rows.push({
        kind: "table",
        key: tableKey,
        name: table.name,
        position: tableIndex + 1,
        siblings: tables.length,
        expanded: tableExpanded,
        schema: schema.name,
        table,
      });
      if (tableExpanded) {
        for (const [index, column] of columns.entries()) {
          rows.push({
            kind: "column",
            key: keyOf(schema.name, table.name, column.name),
            name: column.name,
            position: index + 1,
            siblings: columns.length,
            schema: schema.name,
            table,
            column,
          });
        }
      }
    }
  }
  return rows;
}

export const levels = { schema: 1, table: 2, column: 3 } as const;

export const isPrimaryKey = (table: CatalogTable, column: string) => table.primary_key?.includes(column) === true;

/** What a column refers to, such as "customers.id". */
export function referencesOf(table: CatalogTable, column: string): readonly string[] {
  return (table.foreign_keys ?? []).flatMap(({ columns, references }) => {
    const index = columns.indexOf(column);
    const schema = references.schema === "public" ? "" : `${references.schema}.`;
    return index < 0 ? [] : [`${schema}${references.table}.${references.columns[index] ?? ""}`];
  });
}

export const isUnique = (table: CatalogTable, column: string) =>
  table.unique?.some((columns) => columns.length === 1 && columns[0] === column) === true;
