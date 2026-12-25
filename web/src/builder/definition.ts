/*
 * A question that is built instead of written, and what can be changed in it. The server
 * describes the parts in internal/builder/definition.go. Here every part is present and
 * empty if it is not used, so that two definitions can be compared as text.
 */
import { boxColumns, cohortColumns } from "../charts/kinds";
import type { Catalog, CatalogColumn, CatalogTable, TypeCategory } from "../sql/catalog";

export interface TableUse {
  /** One use of a table in the question. The same table can be used again under another one. */
  alias: string;
  schema: string;
  table: string;
}

export interface Source extends TableUse {
  /** Another question, in place of a table. Then the schema and the table are empty. */
  question_id: string;
}

export interface Join extends TableUse {
  type: "inner" | "left";
  left_alias: string;
  left_columns: readonly string[];
  right_columns: readonly string[];
  /** The name of a pasted list, in place of a table. Then the schema and the table are empty. Without one it is absent. */
  list?: string;
}

export type JsonType = "text" | "number" | "boolean" | "date" | "timestamp";

/** A column of a table, a value inside a JSON column, or a formula. Without any of them, the rows. */
export interface Field {
  alias: string;
  column: string;
  json_path: readonly string[];
  json_type: JsonType | "";
  /** A value that does not fit the type is empty. Otherwise it stops the query, as in questions from before there was a choice. */
  json_lenient: boolean;
  /** The name of a formula, in place of a column. */
  formula: string;
}

export type Arithmetic = "plus" | "minus" | "times" | "divide";

/** Without a column and a formula, it is the number, which is empty while somebody types. */
export interface FormulaOperand extends Field {
  /** Between what comes before and this one. The first one has none. */
  operator: Arithmetic | "";
  number: string;
  empty_as_zero: boolean;
}

/** A number that is made of others in the same row, from the first to the last. */
export interface Formula {
  name: string;
  operands: readonly FormulaOperand[];
}

export type TimeBucket = "hour" | "day" | "week" | "month" | "quarter" | "year";
export type Aggregate = "count" | "count_distinct" | "sum" | "average" | "minimum" | "maximum";
export type WindowFunction = "running_total" | "change" | "change_percent" | "percent_of_total" | "percent_of_period" | "rank";

/** A column of the result. If any has an aggregate, those without one form the groups. */
export interface Column extends Field {
  time_bucket: TimeBucket | "";
  aggregate: Aggregate | "";
  window_function: WindowFunction | "";
  label: string;
  /** A group for each value of a list. */
  each_element: boolean;
}

export type Operator =
  | "equals" | "not_equals" | "in" | "not_in" | "less" | "less_or_equal" | "greater" | "greater_or_equal" | "between" | "in_period"
  | "contains" | "not_contains" | "starts_with" | "ends_with" | "includes" | "not_includes" | "is_empty" | "is_not_empty";

export interface Filter extends Field {
  operator: Operator;
  operands: readonly string[];
  /** The parameter that gives the value instead of an operand. */
  parameter: string;
  /** A column of a pasted list in place of the operands, for "in" and "not_in". */
  list: string;
  list_column: string;
  /** Filters with the same number count as one, and are joined the other way than the rest. 0 is on its own. */
  group: number;
}

/** `column` is a position in the columns, from 0. */
export interface Sort {
  column: number;
  descending: boolean;
}

export type CohortPeriod = "week" | "month";

/** A column of a table. */
export type CohortColumn = Pick<Field, "alias" | "column">;

/** Asks who comes back, see internal/builder/cohort.go. */
export interface Cohort {
  /** Tells people apart. */
  who: CohortColumn;
  /** When they came. */
  time: CohortColumn;
  period: CohortPeriod;
  /** How many of the newest cohorts are shown, and how many periods of each. */
  periods: number;
}

/** Asks how the numbers of a field spread, see internal/builder/box.go. */
export type Box = Field;

export interface Definition {
  source: Source;
  joins: readonly Join[];
  /** A formula can use those before it. */
  formulas: readonly Formula[];
  columns: readonly Column[];
  filters: readonly Filter[];
  /** One filter, or one group of them, is enough. */
  match_any: boolean;
  sorts: readonly Sort[];
  /** 0 leaves only the limit of the connection. */
  row_limit: number;
  /** Also shows the periods of the only time group that have no rows. Without exactly one such group it does nothing, and stays for when there is one again. */
  fill_periods: boolean;
  /** There in place of columns, sorts and a limit. */
  cohort?: Cohort | undefined;
  /** There in place of calculations, sorts and a limit. The columns are then the one that forms the groups, or none. */
  box?: Box | undefined;
}

/** As the API sends it: what is empty is left out. */
export interface SentDefinition {
  source: Partial<Source> & Pick<Source, "alias">;
  joins?: readonly Join[];
  formulas?: readonly { name: string; operands: readonly Partial<FormulaOperand>[] }[];
  columns?: readonly Partial<Column>[];
  filters?: readonly (Partial<Filter> & Pick<Filter, "operator">)[];
  match_any?: boolean;
  sorts?: readonly (Partial<Sort> & Pick<Sort, "column">)[];
  row_limit?: number;
  fill_periods?: boolean;
  cohort?: Cohort | undefined;
  box?: Partial<Box> | undefined;
}

export const maxColumns = 50;
export const maxFormulas = 20;
export const maxOperands = 10;
/** Enough to see what is in a table, without reading all of it. */
export const firstRows = 1000;

export const emptyField: Field = { alias: "", column: "", json_path: [], json_type: "", json_lenient: false, formula: "" };
const emptyOperand: FormulaOperand = { ...emptyField, operator: "", number: "", empty_as_zero: false };
const emptyFilter: Filter = { ...emptyField, operator: "is_not_empty", operands: [], parameter: "", list: "", list_column: "", group: 0 };
const emptyColumn: Column = { ...emptyField, time_bucket: "", aggregate: "", window_function: "", label: "", each_element: false };

/* Both have their parts in one order, whatever that of the changes is, because definitions are compared as text. */
export const newColumn = (changes: Partial<Column>): Column => ({ ...emptyColumn, ...changes });
export const newFilter = (changes: Partial<Filter> & Pick<Filter, "operator">): Filter => ({ ...emptyFilter, ...changes });
export const newOperand = (changes: Partial<FormulaOperand>): FormulaOperand => ({ ...emptyOperand, ...changes });

/** The same for a whole definition, which can also be one of the API. */

export function fromSent({ source, joins = [], formulas = [], columns = [], filters = [], match_any = false, sorts = [], row_limit = 0, fill_periods = false, cohort, box }: SentDefinition): Definition {
  return {
    source: { alias: source.alias, schema: source.schema ?? "", table: source.table ?? "", question_id: source.question_id ?? "" },
    joins: joins.map(({ alias, schema, table, type, left_alias, left_columns, right_columns, list = "" }) =>
      ({ alias, schema, table, type, left_alias, left_columns, right_columns, ...(list === "" ? {} : { list }) })),
    formulas: formulas.map(({ name, operands }) => ({ name, operands: operands.map(newOperand) })),
    columns: columns.map((column) => newColumn(column)),
    filters: filters.map((filter) => newFilter(filter)),
    match_any,
    sorts: sorts.map(({ column, descending = false }) => ({ column, descending })),
    row_limit,
    fill_periods,
    ...(cohort === undefined ? {} : { cohort: {
      who: { alias: cohort.who.alias, column: cohort.who.column }, time: { alias: cohort.time.alias, column: cohort.time.column }, period: cohort.period, periods: cohort.periods,
    } }),
    ...(box === undefined ? {} : { box: plainField(box) }),
  };
}

const plainField = ({ alias = "", column = "", json_path = [], json_type = "", json_lenient = false, formula = "" }: Partial<Field>): Field => ({ alias, column, json_path, json_type, json_lenient, formula });

/** Whether something has the shape of a definition, in which what is empty can be missing. It can come from the storage of the browser. */
export function isDefinition(value: unknown): value is SentDefinition {
  if (typeof value !== "object" || value === null) {
    return false;
  }
  const { source, joins, columns, filters, sorts, row_limit } = value as Partial<SentDefinition>;
  return (
    typeof source?.alias === "string" &&
    (typeof source.table === "string" || typeof source.question_id === "string") &&
    [joins, columns, filters, sorts].every((parts: unknown) =>
      Array.isArray(parts) && parts.every((part) => typeof part === "object" && part !== null)) &&
    typeof row_limit === "number"
  );
}

/** Whether it summarizes rows, and does not list them. */
export const isSummary = ({ columns, box }: Pick<Definition, "columns" | "box">) => box !== undefined || columns.some(({ aggregate }) => aggregate !== "");

/** Whether it has exactly one group of periods, which is what missing periods and comparisons need. */
export const hasPeriods = (definition: Pick<Definition, "columns">) =>
  isSummary(definition) && definition.columns.filter(({ time_bucket }) => time_bucket !== "").length === 1;

const isChange = ({ window_function }: Pick<Column, "window_function">) => window_function === "change" || window_function === "change_percent";

/**
 * Shows the periods without rows if a change needs them: without them it would compare with
 * one that is further back. Whoever looks at the question can turn it off again.
 */
export const withPeriods = (definition: Definition): Definition =>
  definition.columns.some(isChange) && hasPeriods(definition) ? { ...definition, fill_periods: true } : definition;

/** Where the pasted lists are in a catalog. No schema has this name. */
const listSchema = "\0lists";

/** Every use of a table, the first one first. A question is one without a schema, which has its identifier as the name. */
export const usesOf = ({ source, joins }: Pick<Definition, "source" | "joins">): readonly TableUse[] =>
  [source.question_id === "" ? source : { alias: source.alias, schema: "", table: source.question_id },
    ...joins.map((join) => (join.list === undefined ? join : { alias: join.alias, schema: listSchema, table: join.list }))];

/** The parameters that filters use. */
export const parametersOf = ({ filters }: Pick<Definition, "filters">): ReadonlySet<string> =>
  new Set(filters.map(({ parameter }) => parameter).filter((name) => name !== ""));

/**
 * Whether a filter still waits for a value. Only the person who builds the question has such
 * ones: they are left out of what is asked.
 */
export const isUnfinished = ({ operator, operands, parameter, list, list_column: column }: Filter) => (list !== "" ? column === "" :
  operator !== "is_empty" && operator !== "is_not_empty" && parameter === "" &&
  (operands.length === 0 || (operator === "between" && (operands.length < 2 || operands.includes("")))));

/** What an unfinished filter needs. */
export const missingIn = ({ operator, list }: Pick<Filter, "operator" | "list">) => (list !== "" ? "a column of the list" : operator === "between" ? "both values" : operator === "in_period" ? "a period" : "a value");

const isSameField = (a: Filter, b: Filter) => a.formula === b.formula && a.alias === b.alias && a.column === b.column && JSON.stringify(a.json_path) === JSON.stringify(b.json_path);

/**
 * Whether a filter waits for a value now that the shown rows were filtered by. Then they stay until it has one:
 * whoever clears a value to type another one must not get the rows of everything meanwhile. `before` is the last
 * definition to which the rows belonged, with the filters that waited then: those have nothing to do with it.
 */
export function waitsAgain({ filters }: Pick<Definition, "filters">, before: Pick<Definition, "filters">): boolean {
  const split = (all: readonly Filter[]) => ({ waiting: all.filter(isUnfinished), applied: all.filter((filter) => !isUnfinished(filter)) });
  const without = (all: readonly Filter[], known: readonly Filter[]) => {
    const texts = new Set(known.map((filter) => JSON.stringify(filter)));
    return all.filter((filter) => !texts.has(JSON.stringify(filter)));
  };
  const [now, then] = [split(filters), split(before.filters)];
  const lost = without(then.applied, now.applied);
  return (now.waiting.length > then.waiting.length && now.applied.length < then.applied.length) ||
    without(now.waiting, then.waiting).some((filter) => lost.some((other) => isSameField(filter, other)));
}

/** Whether two definitions ask with the same filters. */
export const filtersAlike = (a: Definition, b: Definition) => JSON.stringify([asAsked(a).filters, a.match_any]) === JSON.stringify([asAsked(b).filters, b.match_any]);

/** The question without the filters that wait for a value. It is the same one if there are none. */
export function asAsked(definition: Definition): Definition {
  const filters = definition.filters.filter((filter) => !isUnfinished(filter));
  return filters.length === definition.filters.length ? definition : { ...definition, filters };
}

/** What the server says about asAsked, at the places of the definition itself. */
export function placedIn<T extends { part: string }>(notices: readonly T[], { filters }: Pick<Definition, "filters">): readonly T[] {
  const places = [...filters.keys()].filter((index) => !isUnfinished(filters[index] ?? emptyFilter));
  return notices.map((notice) => ({
    ...notice,
    part: notice.part.replace(/^filters\[(\d+)\]/, (_, index: string) => `filters[${String(places[Number(index)] ?? index)}]`),
  }));
}

/** What the schema says about the tables of a definition. */
export interface Tables {
  /** Undefined if the database does not have it, or the connection cannot read it. */
  table: (alias: string) => CatalogTable | undefined;
  column: (field: Pick<Field, "alias" | "column">) => CatalogColumn | undefined;
  /** Of the value, also of one inside a JSON column. */
  category: (field: Field) => TypeCategory;
  /** Of what a list or a range contains, or of the value itself. */
  element: (field: Field) => TypeCategory;
  /** All values that the schema allows, for the column or for what its lists contain: of an enum, or of a check. None if they are not known. */
  values: (field: Field) => readonly string[];
}

export function findTable(catalog: Catalog | undefined, { schema, table }: Pick<TableUse, "schema" | "table">): CatalogTable | undefined {
  return catalog?.schemas.find(({ name }) => name === schema)?.tables.find(({ name }) => name === table);
}

export function tablesOf(catalog: Catalog | undefined, definition: Pick<Definition, "source" | "joins">): Tables {
  const found = new Map(usesOf(definition).map((use) => [use.alias, findTable(catalog, use)]));
  const table = (alias: string) => found.get(alias);
  const column: Tables["column"] = (field) => table(field.alias)?.columns.find(({ name }) => name === field.column);
  const type = (field: Field) => {
    const known = column(field);
    return known && catalog?.types?.[String(known.type_oid)];
  };
  const category: Tables["category"] = (field) => {
    if (field.column === "") { // The number of rows, or that of a formula.
      return "number";
    }
    return field.json_type === "" ? (type(field)?.category ?? "other") : field.json_type;
  };
  return {
    table,
    column,
    category,
    element: (field) => (field.json_type === "" ? type(field)?.element : undefined) ?? category(field),
    values: (field) => (field.json_type === "" ? (column(field)?.allowed ?? type(field)?.allowed ?? type(field)?.values ?? []) : []),
  };
}

const rowColumns = (alias: string, columns: readonly CatalogColumn[]) =>
  columns.map(({ name }) => newColumn({ alias, column: name }));

/** A question that another one can read, with the columns that it returns. */
export interface SourceQuestion {
  name: string;
  /** Its name is the identifier of the question. */
  table: CatalogTable;
  types: NonNullable<Catalog["types"]>;
}

/** The catalog with that question in it, where usesOf looks for it. */
export const withSource = (catalog: Catalog | undefined, question: SourceQuestion | null | undefined): Catalog | undefined =>
  catalog === undefined || question == null ? catalog : {
    ...catalog,
    schemas: [...catalog.schemas, { name: "", tables: [question.table] }],
    types: { ...catalog.types, ...question.types },
  };

/** The same for the pasted lists that this person may use. */
export const withLists = (catalog: Catalog | undefined, lists: readonly SourceQuestion[] = []): Catalog | undefined =>
  catalog === undefined || lists.length === 0 ? catalog : {
    ...catalog,
    schemas: [...catalog.schemas, { name: listSchema, tables: lists.map(({ table }) => table) }],
    types: Object.assign({}, ...lists.map(({ types }) => types), catalog.types) as NonNullable<Catalog["types"]>,
  };

/** The columns of a list whose values can be compared with those of a category. */
export const comparableColumns = ({ table, types }: SourceQuestion, category: TypeCategory): readonly string[] =>
  table.columns.filter(({ type_oid: type }) => types[String(type)]?.category === category).map(({ name }) => name);

/** The source for a table, or for a question if its name is given. The alias is what the SQL calls it. */
const sourceOf = (schema: string, table: CatalogTable, question?: string): Source => {
  if (question === undefined) {
    return { alias: table.name, schema, table: table.name, question_id: "" };
  }
  const alias = cutName(question.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, "_").replace(/^_+|_+$/g, "")) || "question";
  return { alias, schema: "", table: "", question_id: table.name };
};

/** The start of a question: the first rows of a table, with all that fits. `question` is the name of a question that is read like one. */
export function startWith(schema: string, table: CatalogTable, question?: string): Definition {
  const source = sourceOf(schema, table, question);
  return {
    source,
    joins: [],
    formulas: [],
    columns: rowColumns(source.alias, table.columns).slice(0, maxColumns),
    filters: [],
    match_any: false,
    sorts: [],
    row_limit: firstRows,
    fill_periods: false,
  };
}

/** Lists rows again after the last calculation is gone. */
function listRows(definition: Definition, tables: Tables): Definition {
  const { alias } = definition.source;
  const columns = rowColumns(alias, tables.table(alias)?.columns ?? []).slice(0, maxColumns);
  return { ...definition, columns, sorts: [], row_limit: definition.row_limit === 0 ? firstRows : definition.row_limit, fill_periods: false };
}

/** What can be done with a field, as far as cohorts need it. */
type CohortOptions = (field: Field) => { sortable?: boolean; time_buckets?: readonly TimeBucket[] } | undefined;

const personName = /(customer|client|user|account|member|person|visitor|patient|buyer|subscriber|contact|company)/i;

/** The columns that most likely say who came and when. Undefined if no table has a time. */
export function guessCohort(definition: Definition, tables: Tables, optionsFor: CohortOptions): Cohort | undefined {
  const fields = usesOf(definition).flatMap(({ alias }) => (tables.table(alias)?.columns ?? []).map(({ name }) => ({ ...emptyField, alias, column: name })));
  const times = fields.filter((field) => optionsFor(field)?.time_buckets?.includes("month") === true);
  const others = fields.filter((field) => optionsFor(field)?.sortable === true && !times.includes(field));
  const isKey = ({ alias, column }: Field) => tables.table(alias)?.foreign_keys?.some(({ columns }) => columns.length === 1 && columns[0] === column) === true;
  const who = others.find((field) => personName.test(field.column) && (isKey(field) || /_?id$/i.test(field.column))) ??
    others.find(({ column }) => personName.test(column) || /e?mail/i.test(column)) ?? others.find(isKey) ?? others[0];
  const [time] = times;
  return who === undefined || time === undefined ? undefined : {
    who: { alias: who.alias, column: who.column }, time: { alias: time.alias, column: time.column }, period: "month", periods: 12,
  };
}

/** Asks who comes back, of the same rows. */
export const startCohort = (definition: Definition, cohort: Cohort): Definition => ({ ...definition, columns: [], sorts: [], row_limit: 0, fill_periods: false, cohort });

/** Lists the rows again. */
export function stopCohort(definition: Definition, tables: Tables): Definition {
  const next = listRows(definition, tables);
  delete next.cohort;
  return next;
}

/** What can be done with a field, as far as boxes need it. */
type BoxOptions = (field: Field) => { aggregates: readonly { aggregate: string }[]; sortable?: boolean; time_buckets?: readonly TimeBucket[] } | undefined;

const isNumberField = (field: Field, optionsFor: BoxOptions) => optionsFor(field)?.aggregates.some(({ aggregate }) => aggregate === "sum") === true;

/** The number that most likely says something, and what it could be split by. Undefined if no table has an amount. */
export function guessBox(definition: Definition, tables: Tables, optionsFor: BoxOptions): { box: Box; by: Column | undefined } | undefined {
  const isName = ({ alias, column }: Field) => {
    const table = tables.table(alias);
    return table?.primary_key?.includes(column) === true || table?.foreign_keys?.some(({ columns }) => columns.includes(column)) === true || /(^|_)id$/i.test(column);
  };
  const fields = usesOf(definition).flatMap(({ alias }) => (tables.table(alias)?.columns ?? []).map(({ name }) => ({ ...emptyField, alias, column: name })));
  const box = fields.find((field) => tables.category(field) === "number" && !isName(field) && isNumberField(field, optionsFor));
  if (box === undefined) {
    return undefined;
  }
  // What was grouped before is what somebody is interested in.
  const group = isSummary(definition) ? definition.columns.find(({ aggregate }) => aggregate === "") : undefined;
  return { box, by: group && { ...group, label: "" } };
}

/** Asks how numbers spread, of the same rows. */
export const startBox = (definition: Definition, box: Box, by: Column | undefined): Definition =>
  ({ ...definition, columns: by === undefined ? [] : [by], sorts: [], row_limit: 0, fill_periods: false, box });

/** Lists the rows again. */
export function stopBox(definition: Definition, tables: Tables): Definition {
  const { box, ...rest } = definition;
  return box === undefined ? definition : listRows(rest, tables);
}

/** Puts columns in place of the present ones. `from` has the earlier position of each, or -1, which moves the sorts. */
function withColumns(definition: Definition, columns: readonly Column[], from: readonly number[]): Definition {
  const sorts = definition.sorts
    .map((sort) => ({ ...sort, column: from.indexOf(sort.column) }))
    .filter(({ column }) => column >= 0);
  return { ...definition, columns, sorts };
}

export const positions = (length: number) => Array.from({ length }, (_, index) => index);

function insertColumn(definition: Definition, at: number, column: Column): Definition {
  return withColumns(
    definition,
    definition.columns.toSpliced(at, 0, column),
    positions(definition.columns.length).toSpliced(at, 0, -1),
  );
}

export function changeColumn(definition: Definition, at: number, changes: Partial<Column>): Definition {
  return { ...definition, columns: definition.columns.map((column, index) => (index === at ? { ...column, ...changes } : column)) };
}

/**
 * Shows a number in another way. The first change also shows the periods without rows, see withPeriods. Later ones do
 * not: somebody can have turned that off since.
 */
export function withWindow(definition: Definition, at: number, chosen: Column["window_function"]): Definition {
  const next = changeColumn(definition, at, { window_function: chosen });
  return definition.columns.some(isChange) ? next : withPeriods(next);
}

/** Adds a column to a list of rows. */
export const addColumn = (definition: Definition, column: Column) => insertColumn(definition, definition.columns.length, column);

export function removeColumns(definition: Definition, isRemoved: (column: Column, index: number) => boolean, tables: Tables): Definition {
  const kept = positions(definition.columns.length).filter((index) => {
    const column = definition.columns[index];
    return column !== undefined && !isRemoved(column, index);
  });
  const next = withColumns(definition, definition.columns.filter((_, index) => kept.includes(index)), kept);
  return isSummary(definition) && !isSummary(next) ? listRows(next, tables) : next;
}

/** Lists every column of a table, or none. Those that are listed already stay as they are. */
export function setAllColumns(definition: Definition, alias: string, tables: Tables, listed: boolean): Definition {
  const isPlain = (column: Column) => column.alias === alias && column.json_path.length === 0;
  if (!listed) {
    return removeColumns(definition, isPlain, tables);
  }
  const present = new Set(definition.columns.filter(isPlain).map(({ column }) => column));
  const missing = (tables.table(alias)?.columns ?? []).filter(({ name }) => !present.has(name));
  return rowColumns(alias, missing).slice(0, maxColumns - definition.columns.length).reduce(addColumn, definition);
}

/** Moves a column one place among those of its kind: groups stay before calculations. */
export function moveColumn(definition: Definition, at: number, step: -1 | 1): Definition {
  const to = at + step;
  const [moved, other] = [definition.columns[at], definition.columns[to]];
  if (moved === undefined || other === undefined || (moved.aggregate === "") !== (other.aggregate === "")) {
    return definition;
  }
  const swap = <T>(items: readonly T[], a: T, b: T) => items.with(at, b).with(to, a);
  return withColumns(definition, swap(definition.columns, moved, other), swap(positions(definition.columns.length), at, to));
}

/** Sorts by a column first, and then by the others as before. */
export const sortFirst = (definition: Definition, column: number, descending: boolean): Definition =>
  ({ ...definition, sorts: [{ column, descending }, ...definition.sorts.filter((sort) => sort.column !== column)] });

/** Adds a calculation. The first one replaces the rows. */
export function addSummary(definition: Definition, column: Column): Definition {
  if (isSummary(definition)) {
    return addColumn(definition, column);
  }
  return { ...definition, columns: [column], sorts: [], row_limit: definition.row_limit === firstRows ? 0 : definition.row_limit };
}

/** Adds a group, after counting rows if nothing is calculated yet, and an order that makes sense if there is none. */
export function addGroup(definition: Definition, group: Column): Definition {
  const summary = isSummary(definition) ? definition : addSummary(definition, newColumn({ aggregate: "count" }));
  const at = summary.columns.findIndex(({ aggregate }) => aggregate !== "");
  const inserted = insertColumn(summary, at, group);
  const next = group.time_bucket === "" ? inserted : withPeriods(inserted);
  if (next.sorts.length > 0) {
    return next;
  }
  // Time goes on, and of anything else the most come first.
  return { ...next, sorts: [group.time_bucket === "" ? { column: at + 1, descending: true } : { column: at, descending: false }] };
}

/** The name, with a number if it is used already, and so that PostgreSQL does not cut it. */
function freeName(name: string, used: ReadonlySet<string>): string {
  let free = cutName(name);
  for (let count = 2; used.has(free); count++) {
    const suffix = `_${String(count)}`;
    free = cutName(name, longestName - suffix.length) + suffix;
  }
  return free;
}

/** An alias that is not used yet. */
export const freeAlias = (definition: Pick<Definition, "source" | "joins">, table: string): string =>
  freeName(table, new Set(usesOf(definition).map(({ alias }) => alias)));

/** What a column is called without a heading. */
function plainName({ column, formula, json_path: path, time_bucket: bucket, aggregate, window_function: window }: Column): string {
  if (column === "" && formula === "") {
    return [aggregate, window].filter((part) => part !== "").join("_");
  }
  const name = path.at(-1) ?? (formula === "" ? column : formula);
  if (bucket !== "") {
    return `${name}_${bucket}`;
  }
  return aggregate === "" ? name : `${aggregate}_${name}${window === "" ? "" : `_${window}`}`;
}

/**
 * The names of the columns of the result, as names() in internal/builder/columns.go gives
 * them. Both are tested with column-names.json. The server refuses a heading that is there
 * twice, and here the second one gets a number: so each name always stands for one column,
 * also while somebody types.
 */
export function columnNames(columns: readonly Column[], taken: readonly string[] = []): readonly string[] {
  const used = new Set<string>(taken);
  const take = (name: string) => {
    const free = freeName(name === "" ? "value" : name, used);
    used.add(free);
    return free;
  };
  const headings = new Map<number, string>();
  columns.forEach(({ label }, index) => {
    if (label !== "" && !used.has(label)) {
      used.add(label);
      headings.set(index, label);
    }
  });
  return columns.map((column, index) => headings.get(index) ?? take(column.label === "" ? plainName(column) : column.label));
}

/**
 * The place that each column has after a change, or -1. Those that are still the same are
 * found wherever they are. If exactly one is another now, at the same place, it is what the
 * column became. More than one were replaced, unless only the name of the formula that they use is another.
 */
export function newPlaces(before: readonly Column[], after: readonly Column[]): readonly number[] {
  if (before === after) {
    return positions(before.length);
  }
  const [from, to] = [before, after].map((columns) => columns.map((column) => JSON.stringify(column))) as [string[], string[]];
  const free = new Set(positions(to.length));
  const places = from.map((text, index) => (text === to[index] && free.delete(index) ? index : -1));
  const fill = (find: (index: number) => number | undefined) => {
    places.forEach((place, index) => {
      const found = place === -1 ? find(index) : undefined;
      if (found !== undefined && free.delete(found)) {
        places[index] = found;
      }
    });
  };
  fill((index) => [...free].find((at) => to[at] === from[index]));
  if (from.length === to.length && (free.size === 1 || isRenaming(before, after, free))) {
    fill((index) => index);
  }
  return places;
}

/** Whether the columns at these places differ only in the name of a formula, which is the same one for all of them. */
function isRenaming(before: readonly Column[], after: readonly Column[], places: ReadonlySet<number>): boolean {
  const names = new Set<string>();
  const areAlike = [...places].every((at) => {
    const [from, to] = [before[at], after[at]];
    if (from === undefined || to === undefined || from.formula === "" || to.formula === "") {
      return false;
    }
    names.add(JSON.stringify([from.formula, to.formula]));
    return JSON.stringify({ ...from, formula: to.formula }) === JSON.stringify(to);
  });
  return areAlike && names.size === 1;
}

/**
 * The columns that probably connect two tables without a foreign key, by their names. Two
 * columns "id" say nothing, so without a better guess they are empty and a person chooses.
 */
export function guessPair(left: CatalogTable, right: CatalogTable): [left: string, right: string] {
  const keyOf = ({ primary_key: key, columns }: CatalogTable) => (key?.length === 1 ? key[0] : columns.find(({ name }) => name === "id")?.name);
  const refersTo = (from: CatalogTable, to: CatalogTable) =>
    from.columns.find(({ name }) => [to.name, to.name.replace(/s$/, ""), to.name.replace(/ies$/, "y")].some((word) => name === `${word}_id`))?.name;
  const [toRight, toLeft, rightKey, leftKey] = [refersTo(left, right), refersTo(right, left), keyOf(right), keyOf(left)];
  if (toRight !== undefined && rightKey !== undefined) {
    return [toRight, rightKey];
  }
  if (toLeft !== undefined && leftKey !== undefined) {
    return [leftKey, toLeft];
  }
  const same = left.columns.find(({ name, type }) => /._id$/.test(name) && right.columns.some((other) => other.name === name && other.type === type));
  return same === undefined ? ["", ""] : [same.name, same.name];
}

const noNames: readonly string[] = [];
/** The names that the result has besides those of the columns. A box has some, so a column that is called like one of them gets a number. */
export const namesBesides = (definition: Pick<Definition, "box"> | undefined): readonly string[] => (definition?.box === undefined ? noNames : boxColumns);

/** The names of the columns of the result. */
export const resultNames = ({ cohort, box, columns }: Pick<Definition, "cohort" | "box" | "columns">): readonly string[] =>
  (cohort !== undefined ? cohortColumns : [...columnNames(columns, namesBesides({ box })), ...namesBesides({ box })]);

/** What the column is called that names the boxes, if there is one. */
export const nameOfBoxes = ({ columns }: Pick<Definition, "columns">): string | undefined => columnNames(columns, boxColumns)[0];

/** Adds a table. A list of rows also gets its columns, except those that repeat the other side. */
export function addJoin(definition: Definition, join: Join, table: CatalogTable | undefined): Definition {
  const next = { ...definition, joins: [...definition.joins, join] };
  if (isSummary(definition) || definition.cohort !== undefined || table === undefined) {
    return next;
  }
  const names = new Set(columnNames(definition.columns));
  const added = rowColumns(join.alias, table.columns.filter(({ name }) => !join.right_columns.includes(name)));
  const used = new Set([...names, ...added.map(({ column }) => column)]);
  const told = added.map((column) => {
    if (!names.has(column.column)) {
      return column;
    }
    const label = freeName(`${join.alias} ${column.column}`, used);
    used.add(label);
    return { ...column, label };
  });
  return { ...next, columns: [...definition.columns, ...told].slice(0, maxColumns) };
}

/** In bytes. PostgreSQL cuts longer names. */
const longestName = 63;

export function cutName(name: string, bytes = longestName): string {
  const space = new Uint8Array(bytes);
  // It writes only whole characters.
  const { read } = new TextEncoder().encodeInto(name, space);
  return name.slice(0, read);
}

/** Removes a table and all that needs it. */
export function removeJoin(definition: Definition, at: number, tables: Tables): Definition {
  const gone = new Set<string>();
  const joins = definition.joins.filter(({ alias, left_alias }, index) => {
    if (index === at || gone.has(left_alias)) {
      gone.add(alias);
      return false;
    }
    return true;
  });
  const next = withoutFormulas({ ...definition, joins }, ({ operands }) => operands.some(({ alias }) => gone.has(alias)), tables);
  const filters = tidyGroups(next.filters.filter(({ alias }) => !gone.has(alias)));
  const rest = removeColumns({ ...next, filters }, ({ alias }) => gone.has(alias), tables);
  // Without who or when, there is no question about who comes back.
  if (rest.cohort !== undefined && [rest.cohort.who, rest.cohort.time].some(({ alias }) => gone.has(alias))) {
    return stopCohort(rest, tables);
  }
  return rest.box !== undefined && gone.has(rest.box.alias) ? stopBox(rest, tables) : rest;
}

export function changeJoin(definition: Definition, at: number, changes: Partial<Join>): Definition {
  return { ...definition, joins: definition.joins.map((join, index) => (index === at ? { ...join, ...changes } : join)) };
}

/** How much of what the definition uses of an alias is also in another table, from 0 to 1. */
export function fit({ joins, formulas, columns, filters, cohort, box }: Definition, alias: string, table: CatalogTable): number {
  const has = new Set(table.columns.map(({ name }) => name));
  const used = [
    ...[...(cohort === undefined ? [] : [cohort.who, cohort.time]), ...(box === undefined ? [] : [box]), ...columns, ...filters, ...formulas.flatMap(({ operands }) => operands)].filter((field) => field.alias === alias && field.column !== "").map(({ column }) => column),
    ...joins.flatMap((join) => [
      ...(join.left_alias === alias ? join.left_columns : []),
      ...(join.alias === alias ? join.right_columns : []),
    ]),
  ];
  return used.length === 0 ? 1 : used.filter((name) => has.has(name)).length / used.length;
}

/**
 * Asks another table. If the question works with it, the rest stays. So does it if the
 * earlier table is gone and this one is much like it, because that repairs a question.
 * Otherwise it starts again. The alias follows the table, because people read it.
 */
export function changeSource(definition: Definition, schema: string, table: CatalogTable, tables: Tables, question?: string): Definition {
  const { source: { alias: before }, joins, formulas, columns, filters, cohort, box } = definition;
  if (fit(definition, before, table) < (tables.table(before) === undefined ? 0.5 : 1)) {
    return startWith(schema, table, question);
  }
  const source = sourceOf(schema, table, question);
  if (joins.some(({ alias }) => alias === source.alias)) {
    source.alias = freeAlias({ source, joins }, source.alias);
  }
  const renamed = <T extends { alias: string }>(field: T): T => (field.alias === before ? { ...field, alias: source.alias } : field);
  return {
    ...definition,
    source,
    joins: joins.map((join) => (join.left_alias === before ? { ...join, left_alias: source.alias } : join)),
    formulas: formulas.map((formula) => ({ ...formula, operands: formula.operands.map(renamed) })),
    columns: columns.map(renamed),
    filters: filters.map(renamed),
    ...(cohort === undefined ? {} : { cohort: { ...cohort, who: renamed(cohort.who), time: renamed(cohort.time) } }),
    ...(box === undefined ? {} : { box: renamed(box) }),
  };
}

export function changeFilter(definition: Definition, at: number, changes: Partial<Filter>): Definition {
  return { ...definition, filters: definition.filters.map((filter, index) => (index === at ? { ...filter, ...changes } : filter)) };
}

/** The positions of the filters that count as one, in the order in which the first of each comes. */
export function filterUnits(filters: readonly Pick<Filter, "group">[]): readonly (readonly number[])[] {
  const units = new Map<string, number[]>();
  filters.forEach(({ group }, index) => {
    const key = group === 0 ? `alone ${String(index)}` : String(group);
    units.set(key, [...(units.get(key) ?? []), index]);
  });
  return [...units.values()];
}

/** Numbers the groups again. One filter alone is no group. */
function tidyGroups(filters: readonly Filter[]): readonly Filter[] {
  let count = 0;
  const groups = filterUnits(filters).map((unit) => ({ unit, group: unit.length > 1 ? ++count : 0 }));
  return filters.map((filter, index) => {
    const group = groups.find(({ unit }) => unit.includes(index))?.group ?? 0;
    return filter.group === group ? filter : { ...filter, group };
  });
}

export const removeFilter = (definition: Definition, at: number): Definition =>
  ({ ...definition, filters: tidyGroups(definition.filters.toSpliced(at, 1)) });

/** Adds a filter that counts together with the one at a position, or on its own. It returns where the new one is. */
export function addFilter(definition: Definition, filter: Filter, beside?: number): { definition: Definition; at: number } {
  const { filters } = definition;
  const other = beside === undefined ? undefined : filters[beside];
  if (other === undefined || beside === undefined) {
    return { definition: { ...definition, filters: [...filters, filter] }, at: filters.length };
  }
  const group = other.group === 0 ? Math.max(0, ...filters.map((each) => each.group)) + 1 : other.group;
  const joined = filters.with(beside, { ...other, group });
  const at = joined.findLastIndex((each) => each.group === group) + 1;
  return { definition: { ...definition, filters: tidyGroups(joined.toSpliced(at, 0, { ...filter, group })) }, at };
}

/** Moves a filter to another one, with which it then counts together, or takes it out of its group. */
export function joinFilter(definition: Definition, at: number, beside?: number): { definition: Definition; at: number } {
  const filter = definition.filters[at];
  if (filter === undefined || at === beside) {
    return { definition, at };
  }
  // On its own, it goes behind those that it leaves.
  const last = definition.filters.findLastIndex(({ group }) => group === filter.group);
  const rest = definition.filters.toSpliced(at, 1);
  if (beside === undefined) {
    return { definition: { ...definition, filters: tidyGroups(rest.toSpliced(last, 0, { ...filter, group: 0 })) }, at: last };
  }
  return addFilter({ ...definition, filters: rest }, { ...filter, group: 0 }, beside > at ? beside - 1 : beside);
}

const arithmeticNames: Record<Arithmetic, string> = { plus: "plus", minus: "minus", times: "times", divide: "by" };

/** What a formula is called until a person gives it another name, such as price_times_quantity. */
function formulaName(operands: readonly FormulaOperand[], used: ReadonlySet<string>): string {
  const words = operands.flatMap(({ operator, column, formula, json_path: path, number }) => [
    ...(operator === "" ? [] : [arithmeticNames[operator]]),
    path.at(-1) ?? (formula !== "" ? formula : column !== "" ? column : number.replace("-", "minus ")),
  ]);
  return freeName(words.join(" ").replace(/[^\p{L}\p{N}]+/gu, "_").replace(/^_+|_+$/g, "") || "formula", used);
}

const formulaNames = ({ formulas }: Pick<Definition, "formulas">, except = -1) =>
  new Set(formulas.filter((_, index) => index !== except).map(({ name }) => name));

/** Adds a formula of the first two numbers of the tables, which people then change. */
export function addFormula(definition: Definition, tables: Tables): { definition: Definition; name: string } {
  const found = usesOf(definition).flatMap(({ alias }) => {
    const table = tables.table(alias);
    const keys = new Set([...(table?.primary_key ?? []), ...(table?.foreign_keys ?? []).flatMap(({ columns }) => columns)]);
    return (table?.columns ?? [])
      .filter(({ name }) => !keys.has(name) && !/(^|_)id$/i.test(name) && tables.category({ ...emptyField, alias, column: name }) === "number")
      .map(({ name }) => newOperand({ alias, column: name }));
  });
  const [first = newOperand({ number: "1" }), second = newOperand({ number: "1" })] = found;
  const operands = [first, { ...second, operator: "times" as const }];
  const name = formulaName(operands, formulaNames(definition));
  return { definition: { ...definition, formulas: [...definition.formulas, { name, operands }] }, name };
}

/** Changes a formula, and its name wherever it is used. A name that was made from its values follows them. */
export function changeFormula(definition: Definition, at: number, changes: Partial<Formula>): Definition {
  const formula = definition.formulas[at];
  if (formula === undefined) {
    return definition;
  }
  const next = { ...formula, ...changes };
  const others = formulaNames(definition, at);
  if (changes.name === undefined && formula.name === formulaName(formula.operands, others)) {
    next.name = formulaName(next.operands, others);
  }
  const renamed = <T extends Field>(field: T): T => (field.formula !== "" && field.formula === formula.name ? { ...field, formula: next.name } : field);
  return {
    ...definition,
    formulas: definition.formulas.map((each, index) => (index === at ? next : { ...each, operands: each.operands.map(renamed) })),
    columns: definition.columns.map(renamed),
    filters: definition.filters.map(renamed),
    ...(definition.box === undefined ? {} : { box: renamed(definition.box) }),
  };
}

/** Removes formulas and all that needs them. */
function withoutFormulas(definition: Definition, isGone: (formula: Formula, index: number) => boolean, tables: Tables): Definition {
  const gone = new Set<string>();
  const formulas = definition.formulas.filter((formula, index) => {
    if (isGone(formula, index) || formula.operands.some((operand) => gone.has(operand.formula))) {
      gone.add(formula.name);
      return false;
    }
    return true;
  });
  if (gone.size === 0) {
    return definition;
  }
  const filters = tidyGroups(definition.filters.filter(({ formula }) => !gone.has(formula)));
  const rest = removeColumns({ ...definition, formulas, filters }, ({ formula }) => gone.has(formula), tables);
  return rest.box !== undefined && gone.has(rest.box.formula) ? stopBox(rest, tables) : rest;
}

export const removeFormula = (definition: Definition, at: number, tables: Tables): Definition =>
  withoutFormulas(definition, (_, index) => index === at, tables);

/** A name for a parameter that its column suggests and that is not used yet. */
export function parameterName(column: string, used: ReadonlySet<string>): string {
  const plain = column.normalize("NFD").replace(/[^A-Za-z0-9]+/g, "_").replace(/^_+|_+$/g, "").toLowerCase().slice(0, 50);
  const base = plain === "" ? "value" : /^\d/.test(plain) ? `_${plain}` : plain;
  let name = base;
  for (let count = 2; used.has(name); count++) {
    name = `${base}_${String(count)}`;
  }
  return name;
}
