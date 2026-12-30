import type { Catalog, TypeCategory } from "./catalog";
import { isReserved } from "./quoting";
import { type ColumnOrigin, keywordOf, originOf, type Scope, type Source } from "./scope";
import { nameOf, type Token } from "./tokens";

/*
 * Finds out which column a value is compared with, and which values it can have. Only a
 * plain column that comes from a table counts: nothing is known about the rest.
 */

/** A place in a query where the value of a column belongs. */
export interface ValuePlace {
  origin: ColumnOrigin;
  /** The value is an element of the column, which is an array. */
  isElement: boolean;
  /** The other values of the same list, as they are written. */
  used: ReadonlySet<string>;
}

export interface KnownValues {
  values: readonly string[];
  /** Whether they are strings in SQL. */
  isText: boolean;
  /** Where they come from, for people. */
  info: string;
}

/** What is in front of a value. Its column is at the end of `operand`. */
interface Comparison {
  operand: readonly Token[];
  isElement?: boolean;
  isListed?: boolean;
}

/** The column that a value at `at` is compared with. The tokens are those of the statement, without the value. */
export function valuePlace(
  tokens: readonly Token[],
  at: number,
  scope: Scope,
  isWritten: boolean,
): ValuePlace | undefined {
  const next = tokens.findIndex(({ from }) => from >= at);
  const split = next < 0 ? tokens.length : next;
  const found = comparisonBefore(scope, tokens[split - 1]);
  const path = found && pathAtEnd(found.operand);
  const column =
    path !== undefined
      ? { path, isElement: found?.isElement === true }
      : isWritten
        ? comparedBehind(scope, tokens.slice(split))
        : undefined;
  const origin = column && resolve(column.path, scope);
  return origin === undefined || column === undefined
    ? undefined
    : { origin, isElement: column.isElement, used: found?.isListed === true ? listed(tokens, split) : new Set() };
}

const isComparison = (token: Token | undefined) => token?.kind === "operator" && ["=", "<>", "!="].includes(token.text);
const isArrayOperator = (token: Token | undefined) =>
  token?.kind === "operator" && ["=", "<>", "!=", "@>", "<@", "&&"].includes(token.text);
const isQuantifier = (token: Token | undefined) => ["any", "some", "all"].includes(keywordOf(token) ?? "");

function comparisonBefore(
  { before, beforeParenthesis = [] }: Scope,
  previous: Token | undefined,
): Comparison | undefined {
  if (isComparison(before.at(-1))) {
    return { operand: before.slice(0, -1) };
  }
  // In parentheses, `scopeAt` leaves out this FROM.
  const distinct =
    keywordOf(before.at(-1)) === "from" ? before.slice(0, -1) : beforeParenthesis.length > 0 ? before : [];
  if (keywordOf(distinct.at(-1)) === "distinct") {
    const rest = distinct.slice(0, keywordOf(distinct.at(-2)) === "not" ? -2 : -1);
    return keywordOf(rest.at(-1)) === "is" ? { operand: rest.slice(0, -1) } : undefined;
  }
  if (keywordOf(before.at(-1)) === "when") {
    return caseOperand(before.slice(0, -1));
  }
  if ((before.length === 0 || before.at(-1)?.text === ",") && keywordOf(beforeParenthesis.at(-1)) === "in") {
    return {
      operand: beforeParenthesis.slice(0, keywordOf(beforeParenthesis.at(-2)) === "not" ? -2 : -1),
      isListed: true,
    };
  }
  // What is in the brackets is not in `before`.
  if (
    before.at(-1)?.text === "[" &&
    keywordOf(before.at(-2)) === "array" &&
    (previous?.text === "[" || previous?.text === ",")
  ) {
    const inFront = before.slice(0, -2);
    if (inFront.length === 0 && isQuantifier(beforeParenthesis.at(-1)) && isComparison(beforeParenthesis.at(-2))) {
      return { operand: beforeParenthesis.slice(0, -2), isListed: true };
    }
    if (isArrayOperator(inFront.at(-1))) {
      return { operand: inFront.slice(0, -1), isElement: true, isListed: true };
    }
  }
  return undefined;
}

/** What "case … when" compares, or undefined if each WHEN has a condition of its own. */
function caseOperand(before: readonly Token[]): Comparison | undefined {
  let depth = 0;
  for (let at = before.length - 1, end = before.length; at >= 0; at--) {
    const keyword = keywordOf(before[at]);
    if (keyword === "end") {
      depth++;
    } else if (keyword === "case" && depth > 0) {
      depth--;
    } else if (keyword === "case") {
      const operand = before.slice(at + 1, end);
      // All of it has to be the column.
      return operand.length > 0 && operand.length === 2 * (pathAtEnd(operand)?.length ?? 0) - 1
        ? { operand }
        : undefined;
    } else if (keyword === "when" && depth === 0) {
      end = at;
    }
  }
  return undefined;
}

/** What can be in front of a condition. Behind anything else, a name is only a part of what is compared. */
const beforeConditions = new Set([
  "all",
  "and",
  "by",
  "case",
  "distinct",
  "else",
  "having",
  "not",
  "on",
  "or",
  "returning",
  "select",
  "set",
  "then",
  "when",
  "where",
]);
const startsCondition = (token: Token | undefined) =>
  token === undefined || token.text === "," || beforeConditions.has(keywordOf(token) ?? "");

const plainName = (token: Token | undefined) => (isReserved(keywordOf(token) ?? "") ? undefined : nameOf(token));

/** The names of the column that the tokens end with, or undefined if they end with something else. */
function pathAtEnd(tokens: readonly Token[]): readonly string[] | undefined {
  const path: string[] = [];
  let at = tokens.length;
  do {
    const name = plainName(tokens[at - 1]);
    if (name === undefined) {
      return undefined;
    }
    path.unshift(name);
    at -= 2;
  } while (tokens[at]?.text === ".");
  return startsCondition(tokens[at]) ? path : undefined;
}

/** The column in "'value' = column" and "'value' = any (column)". */
function comparedBehind(
  { before }: Scope,
  after: readonly Token[],
): { path: readonly string[]; isElement: boolean } | undefined {
  if (!startsCondition(before.at(-1)) || !isComparison(after[0])) {
    return undefined;
  }
  const isElement = isQuantifier(after[1]) && after[2]?.text === "(";
  const path: string[] = [];
  let at = isElement ? 3 : 1;
  for (; ; at += 2) {
    const name = plainName(after[at]);
    if (name === undefined) {
      return undefined;
    }
    path.push(name);
    if (after[at + 1]?.text !== ".") {
      break;
    }
  }
  const next = after[at + 1];
  const ends = isElement
    ? next?.text === ")"
    : next === undefined || next.kind === "word" || [")", ",", ";"].includes(next.text);
  return ends ? { path, isElement } : undefined;
}

function resolve(path: readonly string[], { sources, outer }: Scope): ColumnOrigin | undefined {
  const [name = "", table, schema] = path.toReversed();
  const isNamed = (source: Source) =>
    (table === undefined || source.name === table) &&
    (schema === undefined || (source.relation?.schema === schema && source.relation.table.name === table));
  // The innermost query comes first, as in PostgreSQL.
  for (const source of path.length > 3 ? [] : [...sources, ...outer.toReversed()]) {
    const index = isNamed(source) ? source.columns.findIndex((column) => column.name === name) : -1;
    if (index >= 0) {
      return originOf(source, index);
    }
  }
  return undefined;
}

/** The constants in the parentheses or brackets around the place between two tokens. */
function listed(tokens: readonly Token[], split: number): ReadonlySet<string> {
  const used = new Set<string>();
  const collect = (step: 1 | -1, opens: string, closes: string) => {
    let depth = 0;
    for (let at = step > 0 ? split : split - 1; at >= 0 && at < tokens.length; at += step) {
      const { kind, text } = tokens[at] ?? { kind: "comment", text: "" };
      if (opens.includes(text)) {
        depth++;
      } else if (closes.includes(text) && --depth < 0) {
        return;
      } else if (depth === 0 && (kind === "string" || kind === "number" || kind === "word")) {
        used.add(text);
      }
    }
  };
  collect(-1, ")]", "([");
  collect(1, "([", ")]");
  return used;
}

const trueAndFalse = ["true", "false"];

/** The values that the schema fixes, or undefined if the column can have others. */
export function fixedValues(
  { origin: { relation, column }, isElement }: ValuePlace,
  catalog: Catalog,
): KnownValues | undefined {
  const type = catalog.types?.[String(column.type_oid)];
  const category = categoryOf(type, isElement);
  if (type === undefined || category === undefined) {
    return undefined;
  }
  if (category === "boolean") {
    return { values: trueAndFalse, isText: false, info: `Allowed by the type ${column.type}` };
  }
  const ofColumn = isElement ? undefined : column.allowed;
  // Those of an array are about its elements.
  const ofType = category === "array" ? undefined : (type.allowed ?? (category === "enum" ? type.values : undefined));
  const values = (ofColumn ?? ofType)?.filter(isPlain) ?? [];
  return values.length === 0
    ? undefined
    : {
        values,
        isText: category !== "number",
        info:
          ofColumn === undefined
            ? `Allowed by the type ${column.type}`
            : `Allowed by a check of the table ${relation.table.name}`,
      };
}

/** Whether the data can have a few values that are worth looking for, where the schema fixes none. */
export function canHaveCommonValues(
  { origin: { column }, isElement }: ValuePlace,
  catalog: Catalog,
  inString: boolean,
): boolean {
  const category = isElement ? undefined : catalog.types?.[String(column.type_oid)]?.category;
  return category === "text" || (category === "number" && !inString);
}

/** The values that the server found in the data. */
export function commonValues(
  { origin: { column } }: ValuePlace,
  catalog: Catalog,
  values: readonly string[],
): KnownValues {
  return {
    values: values.filter(isPlain),
    isText: catalog.types?.[String(column.type_oid)]?.category !== "number",
    info: "One of the most common values. There can be newer ones",
  };
}

function categoryOf(
  type: { category: TypeCategory; element?: TypeCategory } | undefined,
  isElement: boolean,
): TypeCategory | undefined {
  return isElement ? (type?.category === "array" ? type.element : undefined) : type?.category;
}

/** Line breaks and other signs without a look are not shown, and some would change in the editor. */
const isPlain = (value: string) => !/\p{Cc}/u.test(value);
