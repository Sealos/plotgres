import {
  type Catalog,
  type CatalogIndex,
  estimate,
  indexCatalog,
  kindNames,
  type Link,
  type Relation,
} from "./catalog";
import {
  canHaveCommonValues,
  commonValues,
  fixedValues,
  type KnownValues,
  type ValuePlace,
  valuePlace,
} from "./columnValues";
import { optionalPartsIn, usesIn } from "./parameters";
import { needsSchema, quoteAlways, quoteName } from "./quoting";
import {
  clauseOf,
  expectsTable,
  isJoinCondition,
  keywordOf,
  type Scope,
  scopeAt,
  type Source,
  type SourceColumn,
} from "./scope";
import { nameOf, type Token, tokenize } from "./tokens";
import { afterTableKeywords, functions, keywords, statementKeywords } from "./vocabulary";

export type SuggestionKind =
  | "join"
  | "column"
  | "source"
  | "table"
  | "schema"
  | "list"
  | "function"
  | "keyword"
  | "parameter"
  | "value";

export interface Suggestion {
  kind: SuggestionKind;
  /** What is compared with the typed text, shown and inserted. */
  label: string;
  /** Inserted in front of the label: the schema of a table, if it is needed. */
  prefix?: string;
  /** Inserted behind the label: the quote that ends a value. */
  suffix?: string;
  /** Shown beside the label: a type, or what kind of table it is. */
  detail?: string;
  /** Explains the highlighted suggestion. */
  info?: string;
  /** Inserts parentheses and puts the cursor between them, or behind them if nothing goes inside. */
  call?: "empty" | "arguments";
  /** From -99 to 99. Higher comes first among equally good matches. */
  boost?: number;
}

export interface Suggestions {
  /** The suggestion replaces the text between these offsets. */
  from: number;
  to: number;
  items: readonly Suggestion[];
  /** The place is inside of a string, so all of the string up to `to` is replaced. */
  inString?: boolean;
  /** A value of a column belongs here, and the schema does not say which there are. See `suggestCommon`. */
  unknown?: ValuePlace;
}

const none: readonly Suggestion[] = [];

/**
 * What fits at an offset, or undefined where nothing does, such as inside of a comment.
 * The parameters that the text already uses do not need to be in `parameters`.
 */
export function suggest(
  sql: string,
  at: number,
  catalog?: Catalog,
  parameters: readonly string[] = [],
): Suggestions | undefined {
  const all = tokenize(sql);
  const last = all.findLast(({ from }) => from < at);
  if (last !== undefined && last.to >= at) {
    if (last.kind === "string") {
      return catalog && valuesInString(sql, at, all, last, catalog);
    }
    if (last.kind === "comment" || last.kind === "dollar-string" || last.kind === "number") {
      return undefined;
    }
    if (
      last.kind === "quoted-name" &&
      ((last.to === at && last.text.length > 1 && last.text.endsWith('"')) || hasLineBreak(sql.slice(last.from, at)))
    ) {
      return undefined;
    }
  }
  const list = /\{\{[ \t]*list:[ \t]*(\w*)$/.exec(sql.slice(Math.max(0, at - 80), at));
  if (list !== null) {
    return namesInBraces(
      sql,
      at,
      (list[1] ?? "").length,
      "list",
      (catalog?.lists ?? []).map(({ name }) => name),
    );
  }
  const braces = /\{\{[ \t]*([\w.]*)$/.exec(sql.slice(Math.max(0, at - 80), at));
  if (braces !== null) {
    // Not the one at the cursor, whose name is not complete yet.
    const used = usesIn(all).filter(({ from, to }) => at <= from || at >= to);
    const names = new Set([
      ...parameters,
      ...used.map(({ name, side }) => (side === undefined ? name : `${name}.${side}`)),
    ]);
    const typed = (braces[1] ?? "").length;
    const items = [
      ...(namesInBraces(sql, at, typed, "parameter", [...names])?.items ?? []),
      ...(namesInBraces(
        sql,
        at,
        typed,
        "list",
        (catalog?.lists ?? []).map(({ name }) => `list:${name}`),
      )?.items ?? []),
    ];
    return items.length === 0 ? undefined : { from: at - typed, to: at + restOfName(sql, at), items };
  }
  if (last !== undefined && last.to >= at && (last.kind.endsWith("parameter") || last.kind === "list")) {
    return undefined;
  }

  const typed =
    last !== undefined && last.to >= at && (last.kind === "word" || last.kind === "quoted-name") ? last : undefined;
  const from = typed?.from ?? at;
  const tokens = statementAround(all, at);
  const before = tokens.filter((token) => token.to <= from);
  const path = pathBefore(before);
  const index = catalog && indexCatalog(catalog);
  // While a word is being written it is not part of the query yet: it would be an alias.
  const scope = scopeAt(
    tokens.filter((token) => token !== typed),
    from,
    index,
  );

  const target = targetColumns({ ...scope, before: withoutPath(scope.before) });
  let items: readonly Suggestion[];
  let unknown: ValuePlace | undefined;
  if (target !== undefined) {
    items = path.length > 0 ? none : target.map((column) => columnSuggestion(column, 20));
  } else if (path.length > 0) {
    items = membersOf(path, scope, index);
  } else {
    const upperCase = isUpperCase(typed, tokens);
    const place =
      catalog &&
      valuePlace(
        tokens.filter((token) => token !== typed),
        from,
        scope,
        false,
      );
    const values = catalog && valuesAt(place, catalog, { upperCase });
    unknown = values?.unknown;
    items = withValues(values?.items ?? none, [...wordsFor(scope, typed, upperCase), ...namesFor(scope, index)]);
  }
  if (typed?.kind === "quoted-name") {
    // Only names can follow a quote, and all of them get the quotes.
    items = items.flatMap((item) =>
      item.kind === "keyword" ||
      item.kind === "function" ||
      item.kind === "join" ||
      item.kind === "value" ||
      (item.kind === "column" && isQualified(item.label))
        ? []
        : [
            {
              ...item,
              label: item.label.includes('"') ? item.label : quoteAlways(item.label),
              ...(item.prefix !== undefined &&
                !item.prefix.includes('"') && { prefix: `${quoteAlways(item.prefix.slice(0, -1))}.` }),
            },
          ],
    );
  }
  return items.length === 0
    ? undefined
    : {
        from,
        to: typed === undefined ? at : typedNameEnd(sql, all, typed, at),
        items,
        ...(unknown !== undefined && { unknown }),
      };
}

/** Strings such as E'…' have other rules, and what is written there stays as it is. */
const isPlainString = ({ kind, text }: Token) => kind === "string" && text.startsWith("'");
/** Whether something in quotes lasts until the end of the text because nothing closes it. */
const isOpen = ({ kind, text }: Token) =>
  (kind === "string" && (/^e/i.test(text) ? text.replace(/\\./gs, "") : text).split("'").length % 2 === 0) ||
  (kind === "quoted-name" && text.split('"').length % 2 === 0);

/** The values that fit in the string around the cursor. */
function valuesInString(
  sql: string,
  at: number,
  tokens: readonly Token[],
  string: Token,
  catalog: Catalog,
): Suggestions | undefined {
  // A value has no line break, so what is above belongs to something else.
  if (!isPlainString(string) || (string.to === at && !isOpen(string)) || hasLineBreak(sql.slice(string.from, at))) {
    return undefined;
  }
  const ends = isClosed(sql, at, tokens, string);
  const others = ends
    ? tokens.filter((token) => token !== string)
    : [
        ...tokens.filter(({ to }) => to <= string.from),
        ...tokenize(sql.slice(at)).map((token) => ({ ...token, from: token.from + at, to: token.to + at })),
      ];
  const statement = statementAround(others, string.from);
  const place = valuePlace(statement, string.from, scopeAt(statement, string.from, indexCatalog(catalog)), true);
  const { items, unknown } = valuesAt(place, catalog, { inString: true });
  return items.length === 0 && unknown === undefined
    ? undefined
    : {
        from: string.from + 1,
        to: ends ? string.to : at,
        items,
        inString: true,
        ...(unknown !== undefined && { unknown }),
      };
}

const hasLineBreak = (text: string) => /[\n\r]/.test(text);

/** Words behind which something in quotes can start. Types are not here, because names such as "Order date" end with one. */
const beforeQuotes = new Set([
  "and",
  "as",
  "between",
  "by",
  "case",
  "distinct",
  "else",
  "from",
  "ilike",
  "in",
  "into",
  "is",
  "join",
  "like",
  "not",
  "on",
  "or",
  "select",
  "then",
  "update",
  "using",
  "when",
  "where",
]);

/**
 * Whether the quote at the end of a string or a name belongs to it. While a quote is open, the next one seems to
 * close it, and what follows is read wrong. A suggestion replaces everything up to that quote, so
 * in doubt it belongs to something else.
 */
function isClosed(sql: string, at: number, tokens: readonly Token[], quoted: Token): boolean {
  const rest = sql.slice(at, quoted.to - 1);
  if (isOpen(quoted) || hasLineBreak(rest)) {
    return false;
  }
  if (rest === "") {
    return true;
  }
  // What would be the start of another string has its text at once. Behind an end, SQL goes on.
  if (!/^(?:$|[\s),;:\].|=<>!+*/-])/.test(sql.slice(quoted.to))) {
    return false;
  }
  const inside = tokenize(rest);
  if (/\s/.test(rest) && inside.some(({ kind, text }) => kind === "operator" && /[=<>]/.test(text))) {
    return false;
  }
  const inFront = inside.at(-1);
  const canStart =
    inFront?.kind === "operator" ||
    (inFront?.kind === "punctuation" && inFront.text !== ")") ||
    beforeQuotes.has(keywordOf(inFront) ?? "");
  // Then it is the end only if there is a quote too many in the other way of reading, and not in this one.
  const isOdd = (all: readonly Token[]) => all.some(isOpen);
  return !canStart || (!isOdd(tokens) && isOdd(tokenize(sql.slice(at))));
}

/** Behind the string around an offset, or the offset itself if nothing closes the string. */
export function endOfStringAt(sql: string, at: number): number {
  const tokens = tokenize(sql);
  const string = tokens.find(({ kind, from, to }) => kind === "string" && from < at && at <= to);
  return string !== undefined && isClosed(sql, at, tokens, string) ? string.to : at;
}

interface ValueStyle {
  inString?: boolean;
  upperCase?: boolean;
}

/** The values that the schema fixes, or the place if only the data can tell. */
function valuesAt(
  place: ValuePlace | undefined,
  catalog: Catalog,
  style: ValueStyle,
): Pick<Suggestions, "items" | "unknown"> {
  if (place === undefined) {
    return { items: none };
  }
  const known = fixedValues(place, catalog);
  return known === undefined && canHaveCommonValues(place, catalog, style.inString === true)
    ? { items: none, unknown: place }
    : { items: valueSuggestions(place, known, style) };
}

/** Suggestions for the same place from values that were found in the data. */
export function suggestCommon(
  { from, to, inString = false, unknown }: Suggestions,
  values: readonly string[],
  catalog: Catalog,
): Suggestions | undefined {
  const items =
    unknown === undefined ? none : valueSuggestions(unknown, commonValues(unknown, catalog, values), { inString });
  return items.length === 0 ? undefined : { from, to, items, inString };
}

/** What to write for each value. Those that the list has already come last. */
function valueSuggestions(
  { used }: ValuePlace,
  known: KnownValues | undefined,
  { inString = false, upperCase = false }: ValueStyle,
): readonly Suggestion[] {
  if (known === undefined || (inString && !known.isText)) {
    return none;
  }
  return known.values.map((value): Suggestion => {
    const text = value.replaceAll("'", "''");
    const written = known.isText ? `'${text}'` : upperCase ? value.toUpperCase() : value;
    return {
      kind: "value",
      label: inString ? text : written,
      ...(inString && { suffix: "'" }),
      info: known.info,
      boost: (inString ? 0 : 60) - (used.has(written) ? 50 : 0),
    };
  });
}

/** The values first. True and false are keywords too. */
function withValues(values: readonly Suggestion[], others: readonly Suggestion[]): readonly Suggestion[] {
  const labels = new Set(values.map(({ label }) => label));
  return values.length === 0
    ? others
    : [...values, ...others.filter(({ kind, label }) => kind !== "keyword" || !labels.has(label))];
}

/** Not a single name that contains a dot. */
const isQualified = (label: string) => label.includes(".") && tokenize(label).length > 1;

/** The end of the name around the cursor. */
function typedNameEnd(sql: string, tokens: readonly Token[], typed: Token, at: number): number {
  return typed.kind === "word" || isClosed(sql, at, tokens, typed) ? typed.to : at;
}

/** How long the rest of the name is, with the braces that are already there. */
const restOfName = (sql: string, at: number) => /^[\w.]*(?:[ \t]*\}\}?)?/.exec(sql.slice(at))?.[0].length ?? 0;

function namesInBraces(
  sql: string,
  at: number,
  typed: number,
  kind: "parameter" | "list",
  names: readonly string[],
): Suggestions | undefined {
  return names.length === 0
    ? undefined
    : {
        from: at - typed,
        to: at + restOfName(sql, at),
        items: names.map((name) => ({ kind, label: `${name}}}` })),
      };
}

function statementAround(tokens: readonly Token[], at: number): readonly Token[] {
  const isEnd = ({ text }: Token) => text === ";";
  const start = tokens.findLastIndex((token) => isEnd(token) && token.to <= at) + 1;
  const end = tokens.findIndex((token, index) => index >= start && isEnd(token));
  // What is in an optional part is SQL like the rest.
  const { brackets } = optionalPartsIn(tokens);
  return tokens
    .slice(start, end < 0 ? undefined : end)
    .filter((token) => token.kind !== "comment" && !brackets.has(token));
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

/** Found by its name alone, also if it is inserted with its schema. */
function tableSuggestion({ schema, table }: Relation, withSchema: boolean): Suggestion {
  const rows = table.estimated_rows;
  return {
    kind: "table",
    label: quoteName(table.name),
    ...(withSchema && { prefix: `${quoteName(schema)}.` }),
    boost: schema === "public" ? 5 : 0,
    detail: [
      ...(withSchema ? [schema] : []),
      kindNames[table.kind],
      ...(rows === undefined ? [] : [`${estimate(rows)} rows`]),
    ].join(", "),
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
  return tables === undefined ? none : [...tables.values()].map((relation) => tableSuggestion(relation, false));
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

/**
 * Where only a column of the table that is changed can be, without the name of the
 * table: what SET assigns to, and the columns of ON CONFLICT.
 */
function targetColumns({ before, beforeParenthesis = [], sources }: Scope): readonly SourceColumn[] | undefined {
  const isAssigned = (tokens: readonly Token[]) =>
    clauseOf(tokens) === "set" && (keywordOf(tokens.at(-1)) === "set" || tokens.at(-1)?.text === ",");
  const isConflict = (tokens: readonly Token[]) =>
    keywordOf(tokens.at(-1)) === "conflict" && keywordOf(tokens.at(-2)) === "on";
  const inList =
    (before.length === 0 || before.at(-1)?.text === ",") &&
    (isAssigned(beforeParenthesis) || isConflict(beforeParenthesis));
  return isAssigned(before) || inList ? sources[0]?.columns : undefined;
}

function namesFor(scope: Scope, index: CatalogIndex | undefined): readonly Suggestion[] {
  const { before, beforeParenthesis, sources, outer, named } = scope;
  if (keywordOf(before.at(-1)) === "as") {
    return none;
  }
  if (beforeParenthesis !== undefined) {
    const listed = columnList(beforeParenthesis, sources);
    if (listed !== undefined) {
      return listed.map((column) => columnSuggestion(column, 20));
    }
  }
  if (expectsTable(before) || startsInFrom(scope)) {
    return tableNames(scope, index);
  }
  if (isAfterTable(before) || (before.length === 0 && beforeParenthesis === undefined)) {
    return none;
  }
  if (sources.length + outer.length === 0) {
    // FROM is not written yet. The tables show what there is to choose from.
    return [...named.map(({ name }) => sourceSuggestion(name)), ...tableOptions(index)];
  }
  // A table hides those of the queries around it that have the same name.
  const reachable = outer.filter(
    ({ name }, at) => ![...sources, ...outer.slice(at + 1)].some((nearer) => nearer.name === name),
  );
  return [
    ...(isJoinCondition(before) ? joinConditions(sources) : none),
    ...columnsOf(sources, sources, 20),
    ...columnsOf(reachable, [...sources, ...outer], 10),
    ...[...sources, ...reachable].map(({ name, relation }) => sourceSuggestion(name, relation)),
  ];
}

const sourceSuggestion = (name: string, relation?: Relation): Suggestion => ({
  kind: "source",
  label: quoteName(name),
  boost: 15,
  ...(relation !== undefined && relation.table.name !== name && { detail: relation.table.name }),
});

/** In parentheses that hold a list of columns: of a table for INSERT, or common ones for USING. */
function columnList(
  beforeParenthesis: readonly Token[],
  sources: readonly Source[],
): readonly SourceColumn[] | undefined {
  const clause = clauseOf(beforeParenthesis);
  if (keywordOf(beforeParenthesis.at(-1)) === "using") {
    const joined = sources.at(-1);
    return joined?.columns.filter(({ name }) =>
      sources.slice(0, -1).some(({ columns }) => columns.some((column) => column.name === name)),
    );
  }
  return clause === "into" && nameOf(beforeParenthesis.at(-1)) !== undefined ? sources.at(-1)?.columns : undefined;
}

/**
 * The columns of `sources`, with the name of their table where another of `visible` has
 * the same: it would be ambiguous, or silently mean the column of the inner query.
 */
function columnsOf(sources: readonly Source[], visible: readonly Source[], boost: number): readonly Suggestion[] {
  const counts = new Map<string, number>();
  for (const { columns } of visible) {
    for (const { name } of columns) {
      counts.set(name, (counts.get(name) ?? 0) + 1);
    }
  }
  // An inner table whose columns are not known can have any of them.
  const unknown = visible.some((source) => source.columns.length === 0 && !sources.includes(source));
  return sources.flatMap(({ name: source, columns }) =>
    columns.map((column) =>
      columnSuggestion(column, boost, unknown || (counts.get(column.name) ?? 0) > 1 ? `${quoteName(source)}.` : ""),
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
      ...index.relations.map((relation) =>
        tableSuggestion(relation, needsSchema(relation.schema, relation.table.name, index)),
      ),
      ...[...index.schemas.keys()].map((name): Suggestion => ({
        kind: "schema",
        label: quoteName(name),
        detail: "schema",
      })),
      ...index.lists.map(({ name, columns }): Suggestion => ({
        kind: "list",
        label: `{{list:${name}}}`,
        detail: "lookup table",
        info: columns.map((column) => column.name).join(", "),
      })),
    ];
    tableOptionsOf.set(index, options);
  }
  return options;
}

function tableNames({ before, sources, named }: Scope, index: CatalogIndex | undefined): readonly Suggestion[] {
  const joins: Suggestion[] = [];
  const related = new Set<Relation>();
  if (index !== undefined && keywordOf(before.at(-1)) === "join") {
    const conditional = takesCondition(before);
    for (const source of sources) {
      for (const link of linksOf(source, index)) {
        const { schema, table } = link.relation;
        // A table that is already there needs an alias, which only its author can choose.
        if (conditional && !sources.some(({ name }) => name === table.name)) {
          const alias = quoteName(table.name);
          const withSchema = needsSchema(schema, table.name, index);
          joins.push({
            kind: "join",
            label: `${alias} on ${condition(link, quoteName(source.name), alias)}`,
            ...(withSchema && { prefix: `${quoteName(schema)}.` }),
            detail: withSchema ? `${schema}, foreign key` : "foreign key",
            boost: 25,
          });
        }
        related.add(link.relation);
      }
    }
  }
  return [
    ...joins,
    ...named.map(({ name }) => ({ ...sourceSuggestion(name), detail: "from WITH", boost: 30 })),
    // The tables come first, in the order of the relations.
    ...tableOptions(index).map((option, at) => {
      const relation = index?.relations[at];
      return relation !== undefined && related.has(relation) ? { ...option, boost: 28 } : option;
    }),
  ];
}

/** Not CROSS JOIN and NATURAL JOIN. */
function takesCondition(before: readonly Token[]): boolean {
  const type = before
    .slice(0, -1)
    .findLast((token) => !["left", "right", "full", "inner", "outer"].includes(keywordOf(token) ?? ""));
  return !["cross", "natural"].includes(keywordOf(type) ?? "");
}

/** The name that a query uses for a column of a table, which an alias list can change. */
const nameIn = ({ relation, columns }: Source, column: string) =>
  columns[relation?.table.columns.findIndex(({ name }) => name === column) ?? -1]?.name ?? column;

const linksOf = (source: Source, { links }: CatalogIndex): readonly Link[] =>
  ((source.relation && links.get(source.relation.table)) ?? []).map(({ relation, pairs }) => ({
    relation,
    pairs: pairs.map(({ from, to }) => ({ from: nameIn(source, from), to })),
  }));

const condition = ({ pairs }: Pick<Link, "pairs">, from: string, to: string) =>
  pairs.map((pair) => `${to}.${quoteName(pair.to)} = ${from}.${quoteName(pair.from)}`).join(" and ");

/** Conditions between the table that was joined last and those before it. */
function joinConditions(sources: readonly Source[]): readonly Suggestion[] {
  const joined = sources.at(-1);
  if (joined?.relation === undefined) {
    return none;
  }
  const { relation: target } = joined;
  return sources.slice(0, -1).flatMap((source) => {
    if (source.relation === undefined) {
      return [];
    }
    const conditions = [
      ...foreignKeys(source.relation, target),
      ...foreignKeys(target, source.relation).map((pairs) => pairs.map(({ from, to }) => ({ from: to, to: from }))),
    ].map((pairs) =>
      condition(
        { pairs: pairs.map(({ from, to }) => ({ from: nameIn(source, from), to: nameIn(joined, to) })) },
        quoteName(source.name),
        quoteName(joined.name),
      ),
    );
    return [...new Set(conditions)].map((label): Suggestion => ({
      kind: "join",
      label,
      detail: "foreign key",
      boost: 40,
    }));
  });
}

const foreignKeys = (from: Relation, to: Relation) =>
  (from.table.foreign_keys ?? [])
    .filter(({ references }) => references.schema === to.schema && references.table === to.table.name)
    .map(({ columns, references }) =>
      columns.map((column, index) => ({ from: column, to: references.columns[index] ?? "" })),
    );
