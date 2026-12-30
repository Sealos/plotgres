import type { CatalogColumn, CatalogIndex, Relation } from "./catalog";
import { isReserved } from "./quoting";
import { listOf, nameOf, type Token } from "./tokens";

/*
 * Finds out which tables and columns can be used at a place in a query. The query is
 * usually unfinished, so nothing here is an error: what cannot be understood is
 * skipped. It works on the tokens and their parentheses, not on a full grammar.
 */

export interface SourceColumn {
  name: string;
  /** Unknown for computed columns. */
  type?: string;
  comment?: string;
  /** The column of a table whose values these are, if a query in between passes them on. See `originOf`. */
  origin?: ColumnOrigin;
}

export interface ColumnOrigin {
  relation: Relation;
  column: CatalogColumn;
}

/** Something in FROM, by the name that the query uses for it. */
export interface Source {
  name: string;
  columns: readonly SourceColumn[];
  /** Present if it is a table or view of the catalog. */
  relation?: Relation;
  /** Where it starts in the text. */
  from: number;
}

/** A query named in WITH. */
export interface NamedQuery {
  name: string;
  columns: readonly SourceColumn[];
}

export interface Scope {
  /** Inside of FROM only those that PostgreSQL can already see there. */
  sources: readonly Source[];
  /** Of the queries around this one, which a subquery can refer to. */
  outer: readonly Source[];
  named: readonly NamedQuery[];
  /** The tokens before the cursor at its own level of parentheses, without what is in brackets. */
  before: readonly Token[];
  /** The tokens before the parenthesis around the cursor, or undefined outside of any. */
  beforeParenthesis?: readonly Token[];
}

interface Group {
  open: Token;
  /** Absent while it is being written. */
  close?: Token;
  nodes: readonly Node[];
}
type Node = Token | Group;

const isGroup = (node: Node | undefined): node is Group => node !== undefined && "open" in node;
const isMark = (node: Node | undefined, text: string) => node !== undefined && !isGroup(node) && node.text === text;

/** The word in lower case, or undefined. A quoted name is never a keyword. */
export function keywordOf(node: Node | undefined): string | undefined {
  return node !== undefined && !isGroup(node) && node.kind === "word" ? node.text.toLowerCase() : undefined;
}
const nameAt = (node: Node | undefined) => (node === undefined || isGroup(node) ? undefined : nameOf(node));

function nest(tokens: readonly Token[]): readonly Node[] {
  interface Open {
    open: Token;
    close?: Token;
    nodes: Node[];
  }
  const root: Node[] = [];
  const stack: Open[] = [];
  for (const token of tokens) {
    const current = stack.at(-1)?.nodes ?? root;
    if (token.text === "(") {
      const group: Open = { open: token, nodes: [] };
      current.push(group);
      stack.push(group);
    } else if (token.text === ")") {
      const group = stack.pop();
      if (group !== undefined) {
        group.close = token;
      }
    } else {
      current.push(token);
    }
  }
  return root;
}

const setOperations = new Set(["union", "intersect", "except"]);
const afterFrom = new Set([
  "where",
  "group",
  "having",
  "order",
  "limit",
  "offset",
  "fetch",
  "for",
  "window",
  "set",
  "returning",
  "values",
  "select",
]);
/** Not reserved, but cannot be an alias where they appear after a table. */
const notAliases = new Set(["set", "values"]);

const isQuery = (nodes: readonly Node[]) =>
  ["select", "with", "values", "insert", "update", "delete", "table"].includes(keywordOf(nodes[0]) ?? "");

class Reader {
  readonly #catalog: CatalogIndex | undefined;
  constructor(catalog: CatalogIndex | undefined) {
    this.#catalog = catalog;
  }

  /** Reads WITH. `body` is the group of each query, to find the one around the cursor. */
  named(nodes: readonly Node[], outer: readonly NamedQuery[]) {
    const queries: (NamedQuery & { body: Group; visible: readonly NamedQuery[] })[] = [];
    let at = 0;
    if (keywordOf(nodes[0]) !== "with") {
      return { queries, rest: nodes };
    }
    at++;
    const recursive = keywordOf(nodes[at]) === "recursive";
    if (recursive) {
      at++;
    }
    for (;;) {
      const name = nameAt(nodes[at]);
      if (name === undefined) {
        break;
      }
      at++;
      const names = nodes[at];
      if (isGroup(names)) {
        at++;
      }
      while (["as", "not", "materialized"].includes(keywordOf(nodes[at]) ?? "")) {
        at++;
      }
      const body = nodes[at];
      if (!isGroup(body)) {
        break;
      }
      at++;
      const before = [...outer, ...queries];
      const columns = renamed(this.output(body.nodes, before), names);
      queries.push({ name, columns, body, visible: recursive ? [...before, { name, columns }] : before });
      if (!isMark(nodes[at], ",")) {
        break;
      }
      at++;
    }
    return { queries, rest: nodes.slice(at) };
  }

  /** The columns that a query returns. */
  output(nodes: readonly Node[], outer: readonly NamedQuery[]): readonly SourceColumn[] {
    const { queries, rest } = this.named(nodes, outer);
    const named = [...outer, ...queries];
    // The first part of a UNION names the columns, whose values come from all parts.
    const [first = [], ...others] = segments(rest);
    if (others.length > 0) {
      return this.output(first, named).map(({ name, type, comment }) => ({
        name,
        ...(type !== undefined && { type }),
        ...(comment !== undefined && { comment }),
      }));
    }
    if (keywordOf(first[0]) === "values") {
      const row = first[1];
      return isGroup(row) ? splitAtCommas(row.nodes).map((_, index) => ({ name: `column${String(index + 1)}` })) : [];
    }
    if (first.length === 1 && isGroup(first[0])) {
      return this.output(first[0].nodes, named);
    }
    let start = first.findIndex((node) => ["select", "returning"].includes(keywordOf(node) ?? ""));
    if (start < 0) {
      return [];
    }
    start++;
    if (keywordOf(first[start]) === "distinct" || keywordOf(first[start]) === "all") {
      start++;
      if (keywordOf(first[start]) === "on") {
        start += 2;
      }
    }
    let end = first.findIndex((node, index) => index >= start && isFrom(first, index, keywordOf(node)));
    end = end < 0 ? first.length : end;
    const insert = insertParts(first);
    const sources = insert === undefined ? this.sources(first, named) : this.sources(insert.target, named);
    return splitAtCommas(first.slice(start, end)).flatMap((item) => outputOf(item, sources));
  }

  /** The tables of one SELECT, UPDATE, INSERT or DELETE. */
  sources(nodes: readonly Node[], named: readonly NamedQuery[], inFrom = false): readonly Source[] {
    const sources: Source[] = [];
    let expected = inFrom;
    let listing = inFrom;
    for (let at = 0; at < nodes.length;) {
      const node = nodes[at];
      const keyword = keywordOf(node);
      if (expected) {
        expected = false;
        const { found, next } = this.#source(nodes, at, named);
        if (next > at) {
          sources.push(...found);
          at = next;
          continue;
        }
      }
      if (isFrom(nodes, at, keyword) || (keyword === "using" && !isGroup(nodes[at + 1]))) {
        expected = true;
        listing = true;
      } else if (
        keyword === "join" ||
        keyword === "into" ||
        (keyword === "update" && !["for", "do"].includes(keywordOf(nodes[at - 1]) ?? ""))
      ) {
        expected = true;
      } else if (keyword !== undefined && afterFrom.has(keyword)) {
        listing = false;
      } else if (listing && isMark(node, ",")) {
        expected = true;
      }
      at++;
    }
    return sources;
  }

  #source(
    nodes: readonly Node[],
    start: number,
    named: readonly NamedQuery[],
  ): { found: readonly Source[]; next: number } {
    let at = start;
    while (keywordOf(nodes[at]) === "only" || keywordOf(nodes[at]) === "lateral") {
      at++;
    }
    const node = nodes[at];
    let source: Source;
    if (isGroup(node)) {
      at++;
      if (!isQuery(node.nodes) && !isGroup(node.nodes[0])) {
        return { found: this.sources(node.nodes, named, true), next: at };
      }
      source = { name: "", columns: this.output(node.nodes, named), from: node.open.from };
    } else {
      const list = listOf(node);
      if (list !== undefined) {
        const columns = this.#catalog?.lists.find(({ name }) => name === list)?.columns ?? [];
        return this.#named({ name: list, columns, from: node?.from ?? 0 }, nodes, at + 1, start);
      }
      const from = node?.from ?? 0;
      const path: string[] = [];
      for (;;) {
        const name = nameAt(nodes[at]);
        if (name === undefined || isReserved(keywordOf(nodes[at]) ?? "")) {
          break;
        }
        path.push(name);
        at++;
        if (!isMark(nodes[at], ".")) {
          break;
        }
        at++;
      }
      const name = path.at(-1);
      if (name === undefined) {
        return { found: [], next: start };
      }
      if (isGroup(nodes[at]) && keywordOf(nodes[start - 1]) !== "into") {
        // A function that returns rows. Its columns are not in the catalog.
        at++;
        source = { name, columns: [], from };
      } else {
        source = { ...this.#resolve(path, name, named), from };
      }
      if (isMark(nodes[at], "*")) {
        at++;
      }
    }
    return this.#named(source, nodes, at, start);
  }

  /** What is in FROM with the alias behind it. */
  #named(
    source: Source,
    nodes: readonly Node[],
    at: number,
    start: number,
  ): { found: readonly Source[]; next: number } {
    if (keywordOf(nodes[at]) === "with" && keywordOf(nodes[at + 1]) === "ordinality") {
      at += 2;
    }
    const as = keywordOf(nodes[at]) === "as";
    if (as) {
      at++;
    }
    const word = keywordOf(nodes[at]);
    const alias =
      word !== undefined && (isReserved(word) || (!as && notAliases.has(word))) ? undefined : nameAt(nodes[at]);
    if (alias !== undefined) {
      at++;
      // In "insert into t as a (…)" they are the columns to fill, not new names.
      const names = keywordOf(nodes[start - 1]) === "into" ? undefined : nodes[at];
      source = { ...source, name: alias, columns: renamed(source.columns, names) };
      if (isGroup(names)) {
        at++;
      }
    }
    return { found: source.name === "" ? [] : [source], next: at };
  }

  #resolve(path: readonly string[], name: string, named: readonly NamedQuery[]): Omit<Source, "from"> {
    if (path.length === 1) {
      const query = named.findLast((candidate) => candidate.name === name);
      if (query !== undefined) {
        return { name, columns: query.columns };
      }
    }
    const relation =
      path.length === 1 ? this.#catalog?.byName.get(name) : this.#catalog?.schemas.get(path.at(-2) ?? "")?.get(name);
    return relation === undefined ? { name, columns: [] } : { name, columns: relation.table.columns, relation };
  }
}

/** Not the FROM of "is distinct from". */
function isFrom(nodes: readonly Node[], at: number, keyword: string | undefined): boolean {
  return (
    keyword === "from" &&
    !(keywordOf(nodes[at - 1]) === "distinct" && ["is", "not"].includes(keywordOf(nodes[at - 2]) ?? ""))
  );
}

function segments(nodes: readonly Node[]): readonly (readonly Node[])[] {
  const parts: Node[][] = [[]];
  for (const node of nodes) {
    if (setOperations.has(keywordOf(node) ?? "")) {
      parts.push([]);
    } else if (keywordOf(node) !== "all" || parts.at(-1)?.length !== 0) {
      parts.at(-1)?.push(node);
    }
  }
  return parts;
}

function splitAtCommas(nodes: readonly Node[]): readonly (readonly Node[])[] {
  const parts: Node[][] = [[]];
  for (const node of nodes) {
    if (isMark(node, ",")) {
      parts.push([]);
    } else {
      parts.at(-1)?.push(node);
    }
  }
  return parts;
}

/** Applies a list of names in parentheses, as in "t (a, b)", which can be shorter. */
function renamed(columns: readonly SourceColumn[], names: Node | undefined): readonly SourceColumn[] {
  if (!isGroup(names)) {
    return columns;
  }
  const list = splitAtCommas(names.nodes).flatMap(([first]) => nameAt(first) ?? []);
  return Array.from({ length: Math.max(columns.length, list.length) }, (_, index) => {
    const column = columns[index];
    return { ...column, name: list[index] ?? column?.name ?? "" };
  });
}

interface InsertParts {
  target: readonly Node[];
  /** The query whose rows are inserted. */
  query: readonly Node[];
  /** ON CONFLICT and RETURNING, which see the target again. */
  rest: readonly Node[];
}

/** Splits an INSERT, because its query does not see the table that it inserts into. */
function insertParts(nodes: readonly Node[]): InsertParts | undefined {
  if (keywordOf(nodes[0]) !== "insert") {
    return undefined;
  }
  const find = (matches: (keyword: string | undefined, index: number) => boolean) => {
    const at = nodes.findIndex((node, index) => matches(keywordOf(node), index));
    return at < 0 ? nodes.length : at;
  };
  const rest = find(
    (keyword, at) => keyword === "returning" || (keyword === "on" && keywordOf(nodes[at + 1]) === "conflict"),
  );
  const query = Math.min(
    find((keyword) => keyword === "select" || keyword === "with"),
    rest,
  );
  return { target: nodes.slice(0, query), query: nodes.slice(query, rest), rest: nodes.slice(rest) };
}

/** Whether an expression can end with this, so that a name behind it is an alias. */
function endsExpression(node: Node | undefined): boolean {
  const keyword = keywordOf(node);
  if (keyword !== undefined) {
    return (
      keyword === "end" ||
      keyword === "null" ||
      keyword === "true" ||
      keyword === "false" ||
      !(isReserved(keyword) || keyword === "over")
    );
  }
  return (
    isGroup(node) ||
    isMark(node, "]") ||
    (node !== undefined && node.kind !== "operator" && node.kind !== "punctuation")
  );
}

/** Without OVER, FILTER and WITHIN GROUP behind a function. */
function withoutSuffixes(item: readonly Node[]): readonly Node[] {
  const previous = keywordOf(item.at(-2));
  if (previous === "over" || (previous === "filter" && isGroup(item.at(-1)))) {
    return withoutSuffixes(item.slice(0, -2));
  }
  return previous === "group" && keywordOf(item.at(-3)) === "within" ? withoutSuffixes(item.slice(0, -3)) : item;
}

const isPath = (nodes: readonly Node[]) =>
  nodes.length % 2 === 1 &&
  nodes.every((node, index) => (index % 2 === 0 ? nameAt(node) !== undefined : isMark(node, ".")));

/** The columns that one item of a SELECT list returns, or none if its name is unknown. */
function outputOf(item: readonly Node[], sources: readonly Source[]): readonly SourceColumn[] {
  const last = item.at(-1);
  if (isMark(last, "*") && (item.length === 1 || isMark(item.at(-2), "."))) {
    const of = nameAt(item.at(-3));
    return (item.length === 1 ? sources : sources.filter(({ name }) => name === of)).flatMap((source) =>
      source.relation === undefined ? source.columns : source.columns.map((_, index) => traced(source, index)),
    );
  }
  const name = nameAt(last);
  const as = keywordOf(item.at(-2)) === "as";
  const isWord = keywordOf(last) !== undefined && isReserved(keywordOf(last) ?? "");
  if (name !== undefined && (as || (!isWord && endsExpression(item.at(-2))))) {
    const { type, origin } = columnAt(item.slice(0, as ? -2 : -1), sources) ?? {};
    return [{ name, ...(type !== undefined && { type }), ...(origin !== undefined && { origin }) }];
  }
  const cast = item.findIndex((node) => isMark(node, "::"));
  if (cast > 0) {
    return outputOf(item.slice(0, cast), sources).map((column) => ({ name: column.name }));
  }
  const expression = withoutSuffixes(item);
  const call = expression.slice(0, -1);
  if (isGroup(expression.at(-1)) && isPath(call)) {
    const called = nameAt(call.at(-1)) ?? "";
    // Not "not (…)", but left() and right() are functions as well.
    return isReserved(called) && called !== "left" && called !== "right" ? [] : [{ name: called }];
  }
  if (keywordOf(item[0]) === "case" && keywordOf(last) === "end") {
    return [{ name: "case" }];
  }
  return isPath(item) && name !== undefined && !(isWord && item.length === 1)
    ? [columnAt(item, sources) ?? { name }]
    : [];
}

function columnAt(path: readonly Node[], sources: readonly Source[]): SourceColumn | undefined {
  const name = nameAt(path.at(-1));
  const isQualified = path.length === 3 && isMark(path[1], ".");
  const candidates =
    path.length === 1 ? sources : isQualified ? sources.filter((source) => source.name === nameAt(path[0])) : [];
  for (const source of candidates) {
    const index = source.columns.findIndex((candidate) => candidate.name === name);
    if (index >= 0) {
      return traced(source, index);
    }
  }
  return undefined;
}

/** The column of a table that the column at an index of a source is, or undefined if it is computed or not known. */
export function originOf({ columns, relation }: Source, index: number): ColumnOrigin | undefined {
  const column = relation?.table.columns[index];
  return relation === undefined || column === undefined ? columns[index]?.origin : { relation, column };
}

function traced(source: Source, index: number): SourceColumn {
  const column = source.columns[index] ?? { name: "" };
  const origin = originOf(source, index);
  return origin === undefined ? column : { ...column, origin };
}

const contains = ({ open, close }: Group, at: number) => open.to <= at && (close === undefined || at <= close.from);
const startOf = (node: Node) => (isGroup(node) ? node.open.from : node.from);
const flat = (nodes: readonly Node[]): readonly Token[] =>
  nodes.flatMap((node) => (isGroup(node) ? [node.open, ...(node.close === undefined ? [] : [node.close])] : [node]));

/** Without the contents of [ and ], whose commas do not separate tables or assignments. */
function withoutBrackets(tokens: readonly Token[]): readonly Token[] {
  let depth = 0;
  return tokens.filter(({ text }) => {
    if (text === "]") {
      depth = Math.max(depth - 1, 0);
    }
    const outside = depth === 0;
    if (text === "[") {
      depth++;
    }
    return outside;
  });
}

/** What can be used at an offset. `tokens` are those of one statement, without comments. */
export function scopeAt(tokens: readonly Token[], at: number, catalog: CatalogIndex | undefined): Scope {
  const reader = new Reader(catalog);

  function visit(
    nodes: readonly Node[],
    around: Pick<Scope, "sources" | "outer" | "named">,
    beforeParenthesis: readonly Token[] | undefined,
    /** Where the joins in parentheses start, which see nothing in front of them. */
    joinsFrom = 0,
  ): Scope {
    let { sources, outer, named } = around;
    const { queries, rest } = reader.named(nodes, named);
    const inside = queries.find(({ body }) => contains(body, at));
    if (inside !== undefined) {
      return visit(inside.body.nodes, { sources: [], outer, named: inside.visible }, []);
    }
    named = [...named, ...queries];
    let part = rest;
    if (beforeParenthesis === undefined || isQuery(nodes)) {
      const parts = segments(rest);
      part = parts.findLast((candidate) => candidate[0] !== undefined && startOf(candidate[0]) <= at) ?? parts[0] ?? [];
      outer = [...outer, ...sources];
      const insert = insertParts(part);
      if (insert === undefined) {
        sources = reader.sources(part, named);
      } else {
        const [query, after] = [insert.query[0], insert.rest[0]];
        if (query !== undefined && startOf(query) <= at && (after === undefined || at < startOf(after))) {
          return visit(insert.query, { sources: [], outer: [], named }, undefined);
        }
        sources = reader.sources(insert.target, named);
        if (keywordOf(after) === "on" && insert.rest.some((node) => keywordOf(node) === "do" && startOf(node) < at)) {
          // The row that was in conflict.
          sources = [...sources, ...sources.map((source) => ({ ...source, name: "excluded" }))];
        }
      }
    }
    const child = part.findIndex((node) => isGroup(node) && contains(node, at));
    const group = part[child];
    if (isGroup(group)) {
      const before = withoutBrackets(flat(part.slice(0, child)));
      // A query in FROM does not see its neighbours, unless it is LATERAL.
      const inFrom = expectsTable(before);
      const joins = inFrom && !isQuery(group.nodes);
      const separate = isQuery(group.nodes) && inFrom && keywordOf(before.at(-1)) !== "lateral";
      return visit(
        group.nodes,
        {
          sources: separate ? [] : visibleSources(sources, before, joins ? at : group.open.from, joinsFrom),
          outer,
          named,
        },
        before,
        joins ? group.open.from : 0,
      );
    }
    let before = withoutBrackets(flat(part.filter((node) => startOf(node) < at)));
    if (
      beforeParenthesis !== undefined &&
      beforeParenthesis.length > 0 &&
      !isQuery(nodes) &&
      !expectsTable(beforeParenthesis)
    ) {
      // As in "extract(year from …)", where FROM belongs to the function.
      before = before.filter((token) => keywordOf(token) !== "from");
    }
    return {
      sources: visibleSources(sources, before, at, joinsFrom),
      outer,
      named,
      before,
      ...(beforeParenthesis !== undefined && { beforeParenthesis }),
    };
  }

  return visit(nest(tokens), { sources: [], outer: [], named: [] }, undefined);
}

/** Tables see only those before them, and the condition of a join only those that it joins. */
function visibleSources(
  sources: readonly Source[],
  before: readonly Token[],
  at: number,
  joinsFrom: number,
): readonly Source[] {
  if (isJoinCondition(before)) {
    const start = before.findLast(
      (token, index) => token.text === "," || isFrom(before, index, keywordOf(token)) || isDeleteUsing(before, index),
    );
    return sources.filter(({ from }) => from >= Math.max(start?.to ?? 0, joinsFrom) && from < at);
  }
  return ["from", "join", "using"].includes(clauseOf(before) ?? "") || expectsTable(before)
    ? sources.filter(({ from }) => from < at)
    : sources;
}

/** The USING of "delete from a using b", which is a list of tables. */
const isDeleteUsing = (tokens: readonly Token[], at: number) =>
  keywordOf(tokens[at]) === "using" && keywordOf(tokens[0]) === "delete" && tokens[at + 1]?.text !== "(";

/** Behind the ON of a join, not that of DISTINCT ON or ON CONFLICT. */
export function isJoinCondition(before: readonly Token[]): boolean {
  const at = clauseAt(before);
  return (
    keywordOf(before[at]) === "on" &&
    keywordOf(before[at - 1]) !== "distinct" &&
    keywordOf(before[at + 1]) !== "conflict" &&
    !before.slice(at).some(({ text }) => text === ",")
  );
}

/** The keyword that decides what can follow, or undefined at the start. */
export const clauseOf = (before: readonly Token[]) => keywordOf(before[clauseAt(before)]);

const clauseAt = (before: readonly Token[]) =>
  before.findLastIndex((token, at) => {
    const word = keywordOf(token);
    return word === "from" ? isFrom(before, at, word) : word !== undefined && clauses.has(word);
  });
const clauses = new Set([
  "select",
  "join",
  "on",
  "using",
  "where",
  "group",
  "having",
  "order",
  "limit",
  "offset",
  "fetch",
  "into",
  "update",
  "set",
  "values",
  "returning",
  "window",
  "with",
]);

/** Whether the next name is that of a table. */
export function expectsTable(before: readonly Token[]): boolean {
  const last = keywordOf(before.at(-1));
  if (last === "only" || last === "lateral") {
    return expectsTable(before.slice(0, -1));
  }
  const clause = clauseOf(before);
  if (before.at(-1)?.text === ",") {
    return (
      ["from", "join", "on", "using"].includes(clause ?? "") &&
      before.some((token, at) => isFrom(before, at, keywordOf(token)))
    );
  }
  if (last === "using") {
    return keywordOf(before[0]) === "delete";
  }
  if (last === "update" && ["for", "do"].includes(keywordOf(before.at(-2)) ?? "")) {
    return false;
  }
  return last !== undefined && last === clause && ["from", "join", "into", "update"].includes(last);
}
