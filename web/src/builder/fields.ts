import { type CatalogColumn, type CatalogTable, estimate, type Catalog, kindNames } from "../sql/catalog";
import type { Definition, Field, Tables } from "./definition";
import { emptyField, usesOf } from "./definition";
import type { PickerGroup } from "./Picker";
import { categoryNames } from "./words";

/** One text for a table or a column, which can have any character except this one. */
const separator = "\0";

export const tableKey = (schema: string, table: string) => [schema, table].join(separator);
export const fieldKey = ({ alias, column }: Pick<Field, "alias" | "column">) => [alias, column].join(separator);

export function fieldOf(key: string): Field {
  const [alias = "", column = ""] = key.split(separator);
  return { ...emptyField, alias, column };
}

/** Every table that can be asked, by its schema. */
export function tableGroups(catalog: Catalog | undefined, except: ReadonlySet<string> = new Set()): readonly PickerGroup[] {
  return (catalog?.schemas ?? [])
    .map(({ name: schema, tables }) => ({
      label: schema,
      options: tables
        .filter(({ name }) => !except.has(tableKey(schema, name)))
        .map(({ name, kind, comment, estimated_rows: rows }) => ({
          key: tableKey(schema, name),
          label: name,
          icon: kind === "view" ? ("eye" as const) : kind === "materialized_view" ? ("materialized-view" as const) : ("table" as const),
          detail: [kind === "table" ? "" : kindNames[kind], rows === undefined ? "" : estimate(rows)].filter((text) => text !== "").join(", "),
          ...(comment === undefined ? {} : { description: comment }),
        })),
    }))
    .filter(({ options }) => options.length > 0);
}

export function tableOf(catalog: Catalog | undefined, key: string): { schema: string; table: CatalogTable } | undefined {
  const [schema = "", name] = key.split(separator);
  const table = catalog?.schemas.find((each) => each.name === schema)?.tables.find((each) => each.name === name);
  return table && { schema, table };
}

/** The columns of every table of the question. */
export function columnGroups(
  definition: Pick<Definition, "source" | "joins">,
  tables: Tables,
  accepts: (field: Field, column: CatalogColumn) => boolean = () => true,
): readonly PickerGroup[] {
  return usesOf(definition)
    .map(({ alias }) => ({
      label: alias,
      options: (tables.table(alias)?.columns ?? [])
        .map((column) => ({ column, field: { ...emptyField, alias, column: column.name } }))
        .filter(({ column, field }) => accepts(field, column))
        .map(({ column, field }) => ({
          key: fieldKey(field),
          label: column.name,
          detail: categoryNames[tables.category(field)],
          ...(column.comment === undefined ? {} : { description: column.comment }),
        })),
    }))
    .filter(({ options }) => options.length > 0);
}

const insideMark = "\0inside";
/** The key of a value inside of a JSON column, which is chosen next. */
export const insideKey = (key: string) => `${key}${insideMark}`;
export const insideOf = (key: string) => (key.endsWith(insideMark) ? fieldOf(key.slice(0, -insideMark.length)) : undefined);

/** For a column that is chosen from a list, also if it is not there any more. */
export function columnOptions(table: CatalogTable | undefined, chosen: string) {
  const names = (table?.columns ?? []).map(({ name }) => name);
  return [...(names.includes(chosen) ? [] : [{ value: chosen, label: chosen === "" ? "Choose" : `${chosen} (missing)` }]), ...names.map((name) => ({ value: name, label: name }))];
}
