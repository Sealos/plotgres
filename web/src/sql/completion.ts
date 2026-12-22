import { type Catalog, type CatalogIndex, estimate, indexCatalog, kindNames, type Link, type Relation } from "./catalog";
import { quoteAlways, quoteName, quoteTable } from "./quoting";
import { clauseOf, expectsTable, keywordOf, type Scope, scopeAt, type Source, type SourceColumn } from "./scope";
import { nameOf, type Token, tokenize } from "./tokens";
import { afterTableKeywords, functions, keywords, statementKeywords } from "./vocabulary";

export type SuggestionKind =
  | "join"
  | "column"
  | "source"
  | "table"
  | "schema"
  | "function"
  | "keyword"
  | "parameter";

export interface Suggestion {
  kind: SuggestionKind;
  /** What is compared with the typed text, shown and inserted. */
  label: string;
  /** Shown beside the label: a type, or what kind of table it is. */
  detail?: string;
  /** Explains the highlighted suggestion. */
  info?: string;
  /** Inserts parentheses and puts the cursor between them, or behind them if nothing goes inside. */
  call?: "empty" | "arguments";
  /** Up to 99. Higher comes first among equally good matches. */
  boost?: number;
}

export interface Suggestions {
  /** The suggestion replaces the text between these offsets. */
  from: number;
  to: number;
  items: readonly Suggestion[];
}

const none: readonly Suggestion[] = [];

/** What fits at an offset, or undefined where nothing does, such as inside of a string. */
export function suggest(
  sql: string,
  at: number,
  catalog?: Catalog,
  parameters: readonly string[] = [],
): Suggestions | undefined {
  const all = tokenize(sql);
  const last = all.findLast(({ from }) => from < at);
  if (last !== undefined && last.to >= at) {
    if (last.kind === "comment" || last.kind === "string" || last.kind === "dollar-string" || last.kind === "number") {
      return undefined;
    }
    if (last.kind === "quoted-name" && last.to === at && last.text.length > 1 && last.text.endsWith('"')) {
      return undefined;
    }
  }
  const braces = /\{\{[ \t]*(\w*)$/.exec(sql.slice(Math.max(0, at - 80), at));
  if (braces !== null) {
    return parameterSuggestions(sql, at, (braces[1] ?? "").length, parameters);
  }
  if (last !== undefined && last.to >= at && last.kind.endsWith("parameter")) {
    return undefined;
  }

  const typed = last !== undefined && last.to >= at && (last.kind === "word" || last.kind === "quoted-name") ? last : undefined;
  const from = typed?.from ?? at;
  const tokens = statementAround(all, at);
  const before = tokens.filter((token) => token.to <= from);
  const path = pathBefore(before);
  const index = catalog && indexCatalog(catalog);
  // While a word is being written it is not part of the query yet: it would be an alias.
  const scope = scopeAt(tokens.filter((token) => token !== typed), from, index);

  let items =
    path.length > 0
      ? membersOf(path, scope, index)
      : [...wordsFor(scope, typed, isUpperCase(typed, tokens)), ...namesFor(scope, from, index)];
  if (typed?.kind === "quoted-name") {
    // Only names can follow a quote, and all of them get the quotes.
    items = items.flatMap((item) =>
      item.kind === "keyword" || item.kind === "function" || item.kind === "join" || item.label.includes(".")
        ? []
        : [{ ...item, label: item.label.startsWith('"') ? item.label : quoteAlways(item.label) }],
    );
  }
  return items.length === 0 ? undefined : { from, to: typed?.kind === "quoted-name" ? typedNameEnd(sql, typed, at) : at, items };
}

/** Behind a quote that the editor closed by itself. */
function typedNameEnd(sql: string, { from, to }: Token, at: number): number {
  return sql[at] === '"' && to === at + 1 && from < at ? at + 1 : at;
}

function parameterSuggestions(sql: string, at: number, typed: number, parameters: readonly string[]): Suggestions | undefined {
  // The rest of the name and the braces that are already there.
  const rest = /^\w*(?:[ \t]*\}\}?)?/.exec(sql.slice(at))?.[0] ?? "";
  return parameters.length === 0
    ? undefined
    : {
        from: at - typed,
        to: at + rest.length,
        items: parameters.map((name) => ({ kind: "parameter", label: `${name}}}` })),
      };
}

function statementAround(tokens: readonly Token[], at: number): readonly Token[] {
  const isEnd = ({ text }: Token) => text === ";";
  const start = tokens.findLastIndex((token) => isEnd(token) && token.to <= at) + 1;
  const end = tokens.findIndex((token, index) => index >= start && isEnd(token));
  return tokens.slice(start, end < 0 ? undefined : end).filter(({ kind }) => kind !== "comment");
}

/** The names before the cursor that end with a dot, such as "schema.table.". */
function pathBefore(before: readonly Token[]): readonly string[] {
  const path: string[] = [];
  for (let at = before.length - 1; before[at]?.text === "."; at -= 2) {
    const name = nameOf(before[at - 1]);
    if (name === undefined) {
      break;
    }
    path.unshift(name);
  }
  return path;
}

/** Keywords follow the case that the query already uses. */
function isUpperCase(typed: Token | undefined, tokens: readonly Token[]): boolean {
  const example = typed ?? tokens.find((token) => keywords.includes(keywordOf(token) ?? ""));
  return example !== undefined && /[A-Z]/.test(example.text) && example.text === example.text.toUpperCase();
}

const columnSuggestion = ({ name, type, comment }: SourceColumn, boost: number, prefix = ""): Suggestion => ({
  kind: "column",
  label: prefix + quoteName(name),
  boost,
  ...(type !== undefined && { detail: type }),
  ...(comment !== undefined && { info: comment }),
});

function tableSuggestion({ schema, table }: Relation, label: string, boost = 0): Suggestion {
  const rows = table.estimated_rows;
  return {
    kind: "table",
    label,
    boost: boost + (schema === "public" ? 5 : 0),
    detail: rows === undefined ? kindNames[table.kind] : `${kindNames[table.kind]}, ${estimate(rows)} rows`,
    ...(table.comment !== undefined && { info: table.comment }),
  };
}

/** What can follow "name." or "schema.table.". */
function membersOf(path: readonly string[], scope: Scope, index: CatalogIndex | undefined): readonly Suggestion[] {
  const [first = "", second] = path;
  if (second !== undefined) {
    const relation = index?.schemas.get(first)?.get(second);
    return relation?.table.columns.map((column) => columnSuggestion(column, 0)) ?? none;
  }
  if (!expectsTable(withoutPath(scope.before))) {
    // The innermost query comes first, as in PostgreSQL.
    const source = [...scope.sources, ...scope.outer.toReversed()].find(({ name }) => name === first);
    if (source !== undefined) {
      return source.columns.map((column) => columnSuggestion(column, 0));
    }
  }
  const tables = index?.schemas.get(first);
  return tables === undefined
    ? none
    : [...tables.values()].map((relation) => tableSuggestion(relation, quoteName(relation.table.name)));
}

function withoutPath(before: readonly Token[]): readonly Token[] {
  let end = before.length;
  while (before[end - 1]?.text === ".") {
    end -= 2;
  }
  return before.slice(0, Math.max(end, 0));
}

/** Directly behind a table in FROM, where an alias can be. */
function isAfterTable(before: readonly Token[]): boolean {
  const last = before.at(-1);
  return (
    ["from", "join", "into", "update"].includes(clauseOf(before) ?? "") &&
    !expectsTable(before) &&
    (nameOf(last) !== undefined || last?.text === ")")
  );
}

/** Directly behind the parenthesis that opens a subquery in FROM. */
const startsInFrom = ({ before, beforeParenthesis }: Scope) =>
  before.length === 0 && beforeParenthesis !== undefined && expectsTable(beforeParenthesis);

function wordsFor(scope: Scope, typed: Token | undefined, upperCase: boolean): readonly Suggestion[] {
  const { before, beforeParenthesis } = scope;
  if (keywordOf(before.at(-1)) === "as") {
    return none;
  }
  const show = (words: readonly string[]): Suggestion[] =>
    words.map((word) => ({ kind: "keyword", label: upperCase ? word.toUpperCase() : word }));

  if (before.length === 0 && beforeParenthesis === undefined) {
    return show(statementKeywords);
  }
  if (isAfterTable(before)) {
    // One letter is more likely to be an alias.
    return typed?.text.length === 1 ? none : show(afterTableKeywords);
  }
  if (startsInFrom(scope)) {
    return show(["select", "values", "with"]);
  }
  if (expectsTable(before)) {
    return show(["lateral", "only"]);
  }
  return [
    ...show(keywords),
    ...functions.map(([name, args, about]): Suggestion => ({
      kind: "function",
      label: upperCase ? name.toUpperCase() : name,
      info: about,
      ...(args !== undefined && { detail: `(${args})`, call: args === "" ? "empty" : "arguments" }),
    })),
  ];
}

function namesFor(scope: Scope, at: number, index: CatalogIndex | undefined): readonly Suggestion[] {
  const { before, beforeParenthesis, sources, outer, named } = scope;
  // In the condition of a join, those behind it do not count yet.
  const joined = sources.filter((source) => source.from < at);
  if (keywordOf(before.at(-1)) === "as") {
    return none;
  }
  if (beforeParenthesis !== undefined) {
    const listed = columnList(beforeParenthesis, joined);
    if (listed !== undefined) {
      return listed.map((column) => columnSuggestion(column, 20));
    }
  }
  if (expectsTable(before) || startsInFrom(scope)) {
    return tableNames({ ...scope, sources: joined }, index);
  }
  if (isAfterTable(before) || (before.length === 0 && beforeParenthesis === undefined)) {
    return none;
  }
  if (sources.length + outer.length === 0) {
    // FROM is not written yet. The tables show what there is to choose from.
    return [...named.map(({ name }) => sourceSuggestion(name)), ...tableOptions(index)];
  }
  return [
    ...(clauseOf(before) === "on" ? joinConditions(joined) : none),
    ...columnsOf(sources, 20),
    ...columnsOf(outer, 10),
    ...[...sources, ...outer].map(({ name, relation }) => sourceSuggestion(name, relation)),
  ];
}

const sourceSuggestion = (name: string, relation?: Relation): Suggestion => ({
  kind: "source",
  label: quoteName(name),
  boost: 15,
  ...(relation !== undefined && relation.table.name !== name && { detail: relation.table.name }),
});

/** In parentheses that hold a list of columns: of a table for INSERT, or common ones for USING. */
function columnList(beforeParenthesis: readonly Token[], sources: readonly Source[]): readonly SourceColumn[] | undefined {
  const clause = clauseOf(beforeParenthesis);
  if (keywordOf(beforeParenthesis.at(-1)) === "using") {
    const joined = sources.at(-1);
    return joined?.columns.filter(({ name }) =>
      sources.slice(0, -1).some(({ columns }) => columns.some((column) => column.name === name)),
    );
  }
  return clause === "into" && nameOf(beforeParenthesis.at(-1)) !== undefined ? sources.at(-1)?.columns : undefined;
}

function columnsOf(sources: readonly Source[], boost: number): readonly Suggestion[] {
  const counts = new Map<string, number>();
  for (const { columns } of sources) {
    for (const { name } of columns) {
      counts.set(name, (counts.get(name) ?? 0) + 1);
    }
  }
  return sources.flatMap(({ name: source, columns }) =>
    columns.map((column) =>
      // Without the name of its table such a column is ambiguous.
      columnSuggestion(column, boost, (counts.get(column.name) ?? 0) > 1 ? `${quoteName(source)}.` : ""),
    ),
  );
}

const tableOptionsOf = new WeakMap<CatalogIndex, readonly Suggestion[]>();

/** Every table and schema. The same objects each time, because there can be thousands. */
function tableOptions(index: CatalogIndex | undefined): readonly Suggestion[] {
  if (index === undefined) {
    return none;
  }
  let options = tableOptionsOf.get(index);
  if (options === undefined) {
    options = [
      ...index.relations.map((relation) => tableSuggestion(relation, quoteTable(relation.schema, relation.table.name, index))),
      ...[...index.schemas.keys()].map((name): Suggestion => ({ kind: "schema", label: quoteName(name), detail: "schema" })),
    ];
    tableOptionsOf.set(index, options);
  }
  return options;
}

function tableNames({ before, sources, named }: Scope, index: CatalogIndex | undefined): readonly Suggestion[] {
  const joins: Suggestion[] = [];
  const related = new Set<string>();
  if (index !== undefined && keywordOf(before.at(-1)) === "join") {
    for (const source of sources) {
      for (const link of linksOf(source, index)) {
        const { schema, table } = link.relation;
        const label = quoteTable(schema, table.name, index);
        // A table that is already there needs an alias, which only its author can choose.
        if (!sources.some(({ name }) => name === table.name)) {
          const alias = quoteName(table.name);
          joins.push({ kind: "join", label: `${label} on ${condition(link, quoteName(source.name), alias)}`, detail: "foreign key", boost: 25 });
        }
        related.add(label);
      }
    }
  }
  return [
    ...joins,
    ...named.map(({ name }) => ({ ...sourceSuggestion(name), detail: "from WITH", boost: 30 })),
    ...tableOptions(index).map((option) => (related.has(option.label) ? { ...option, boost: 28 } : option)),
  ];
}

const linksOf = ({ relation }: Source, index: CatalogIndex | undefined): readonly Link[] =>
  (relation && index?.links.get(relation.table)) ?? [];

const condition = ({ pairs }: Pick<Link, "pairs">, from: string, to: string) =>
  pairs.map((pair) => `${to}.${quoteName(pair.to)} = ${from}.${quoteName(pair.from)}`).join(" and ");

/** Conditions between the table that was joined last and those before it. */
function joinConditions(sources: readonly Source[]): readonly Suggestion[] {
  const joined = sources.at(-1);
  if (joined?.relation === undefined) {
    return none;
  }
  const { relation: target, name } = joined;
  return sources.slice(0, -1).flatMap((source) => {
    if (source.relation === undefined) {
      return [];
    }
    const conditions = [
      ...foreignKeys(source.relation, target).map((pairs) => condition({ pairs }, quoteName(source.name), quoteName(name))),
      ...foreignKeys(target, source.relation).map((pairs) =>
        condition({ pairs: pairs.map(({ from, to }) => ({ from: to, to: from })) }, quoteName(source.name), quoteName(name)),
      ),
    ];
    return [...new Set(conditions)].map((label): Suggestion => ({ kind: "join", label, detail: "foreign key", boost: 40 }));
  });
}

const foreignKeys = (from: Relation, to: Relation) =>
  (from.table.foreign_keys ?? [])
    .filter(({ references }) => references.schema === to.schema && references.table === to.table.name)
    .map(({ columns, references }) =>
      columns.map((column, index) => ({ from: column, to: references.columns[index] ?? "" })),
    );
