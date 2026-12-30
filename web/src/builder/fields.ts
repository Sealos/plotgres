import { type CatalogTable, estimate, type Catalog, kindNames } from "../sql/catalog";
import type { QuestionSummary } from "../api/types";
import type { PublicTables } from "../schema/publicTables";
import type { Definition, Field, SourceQuestion, Tables } from "./definition";
import { emptyField, maxFormulas, usesOf } from "./definition";
import type { PickerGroup } from "./Picker";
import { categoryNames, formulaWords } from "./words";

/** One text for a table or a column, which can have any character except this one. */
const separator = "\0";

export const tableKey = (schema: string, table: string) => [schema, table].join(separator);
export const fieldKey = ({ alias, column, formula = "" }: Pick<Field, "alias" | "column"> & { formula?: string }) =>
  (formula === "" ? [alias, column] : ["", "", "", formula]).join(separator);

export function fieldOf(key: string): Field {
  const [alias = "", column = "", , formula = ""] = key.split(separator);
  return { ...emptyField, alias, column, formula };
}

/** Of what starts a new formula in a list of columns. No formula is without a name. */
export const newFormulaKey = ["", "", "", ""].join(separator);

/** Every table that can be asked, by its schema. */
export function tableGroups(catalog: Catalog | undefined, publicTables?: PublicTables): readonly PickerGroup[] {
  return (catalog?.schemas ?? [])
    .map(({ name: schema, tables }) => ({
      label: schema,
      options: tables.map(({ name, kind, comment, estimated_rows: rows }) => ({
        key: tableKey(schema, name),
        label: name,
        publicStatus: publicTables?.statusOf(schema, name),
        icon:
          kind === "view"
            ? ("eye" as const)
            : kind === "materialized_view"
              ? ("materialized-view" as const)
              : ("table" as const),
        detail: [kind === "table" ? "" : kindNames[kind], rows === undefined ? "" : estimate(rows)]
          .filter((text) => text !== "")
          .join(", "),
        ...(comment === undefined ? {} : { description: comment }),
      })),
    }))
    .filter(({ options }) => options.length > 0);
}

const questionPrefix = ["", ""].join(separator);

/** The questions that can be read like a table: those that were built on the same connection. */
export function questionGroups(
  questions: readonly QuestionSummary[],
  connectionId: string,
  except: string | undefined,
): readonly PickerGroup[] {
  const options = questions
    .filter(({ id, kind, connection }) => kind === "builder" && connection.id === connectionId && id !== except)
    .map(({ id, name, description }) => ({
      key: `${questionPrefix}${id}`,
      label: name,
      icon: "questions" as const,
      detail: "question",
      ...(description === "" ? {} : { description }),
    }));
  return options.length === 0 ? [] : [{ label: "Questions", options }];
}

const listPrefix = "\0\0list ";

/** The pasted lists, to join them like tables. */
export const listGroups = (lists: readonly SourceQuestion[]): readonly PickerGroup[] =>
  lists.length === 0
    ? []
    : [
        {
          label: "Lookup tables",
          options: lists.map(({ name }) => ({
            key: `${listPrefix}${name}`,
            label: name,
            icon: "list" as const,
            detail: "lookup table",
          })),
        },
      ];

/** The list of a key of listGroups. */
export const listOf = (key: string) => (key.startsWith(listPrefix) ? key.slice(listPrefix.length) : undefined);

/** The question of a key of questionGroups. No table has an empty schema. */
export const questionOf = (key: string) =>
  key.startsWith(questionPrefix) ? key.slice(questionPrefix.length) : undefined;

export function tableOf(
  catalog: Catalog | undefined,
  key: string,
): { schema: string; table: CatalogTable } | undefined {
  const [schema = "", name] = key.split(separator);
  const table = catalog?.schemas.find((each) => each.name === schema)?.tables.find((each) => each.name === name);
  return table && { schema, table };
}

/** The formulas, and the columns of every table of the question. */
export function columnGroups(
  definition: Pick<Definition, "source" | "joins" | "formulas">,
  tables: Tables,
  accepts: (field: Field) => boolean = () => true,
): readonly PickerGroup[] {
  return [
    ...tableColumns(definition, tables, accepts),
    ...formulaGroups(definition).filter(() => accepts({ ...emptyField, formula: "formula" })),
  ];
}

/** The formulas of the question, and with `canAdd` what makes a new one. */
export function formulaGroups(
  definition: Pick<Definition, "joins" | "formulas">,
  canAdd = false,
): readonly PickerGroup[] {
  const options = [
    ...definition.formulas.map((formula) => ({
      key: fieldKey({ ...emptyField, formula: formula.name }),
      label: formula.name,
      detail: "formula",
      description: formulaWords(formula, definition),
    })),
    ...(canAdd && definition.formulas.length < maxFormulas
      ? [
          {
            key: newFormulaKey,
            label: "New formula",
            description: "Calculate between columns, such as price × quantity",
            icon: "plus" as const,
            leadsOn: true,
          },
        ]
      : []),
  ];
  return options.length === 0 ? [] : [{ label: "Formulas", options }];
}

/** The columns of the tables alone. */
export function tableColumns(
  definition: Pick<Definition, "source" | "joins">,
  tables: Tables,
  accepts: (field: Field) => boolean = () => true,
): readonly PickerGroup[] {
  return usesOf(definition)
    .map(({ alias }) => ({
      label: alias,
      options: (tables.table(alias)?.columns ?? [])
        .map((column) => ({ column, field: { ...emptyField, alias, column: column.name } }))
        .filter(({ field }) => accepts(field))
        .map(({ column, field }) => ({
          key: fieldKey(field),
          label: column.name,
          detail: categoryNames[tables.category(field)],
          ...(column.comment === undefined ? {} : { description: column.comment }),
        })),
    }))
    .filter(({ options }) => options.length > 0);
}

/** The key of a value inside of a JSON column, which is chosen next. No name has a separator, so only this key has two. */
export const insideKey = (key: string) => `${key}${separator}`;
export const insideOf = (key: string) => (key.split(separator).length === 3 ? fieldOf(key) : undefined);

/** For a column that is chosen from a list, also if it is not there any more. */
export function columnOptions(table: CatalogTable | undefined, chosen: string) {
  const names = (table?.columns ?? []).map(({ name }) => name);
  return [
    ...(names.includes(chosen) ? [] : [{ value: chosen, label: chosen === "" ? "Choose" : `${chosen} (missing)` }]),
    ...names.map((name) => ({ value: name, label: name })),
  ];
}
