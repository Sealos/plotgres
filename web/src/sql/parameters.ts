import type { Choices } from "./choices";
import { isDate, readPeriod } from "./periods";
import { readList, sameSentValue, type SentValue, toSentValue } from "./several";
import { listOf, type Token, tokenize } from "./tokens";

export type ParameterType = "text" | "integer" | "number" | "boolean" | "date" | "timestamp" | "uuid" | "period";

/** How a question describes one of its parameters. */
export interface ParameterDeclaration {
  /** As written between the braces. */
  name: string;
  /** Shown above the input instead of the name. */
  label: string;
  type: ParameterType;
  /** Whether it can have several values, which SQL gets as one array. Texts then have the form of several.ts. */
  multiple?: boolean;
  /** Used when no value is given. Text in every type, so that numbers keep their digits. */
  defaultValue: string | null;
  /** The query does not run without a value. Otherwise it gets NULL. */
  required: boolean;
  /** The list from which people choose. Without one, they type. */
  choices?: Choices | undefined;
}

export interface ParameterUse {
  name: string;
  /** Which side of a period it is. Absent for a whole value. */
  side?: "start" | "end";
  from: number;
  to: number;
}

/** A piece of the text that is left out while one of these parameters has no value, with its brackets. */
export interface OptionalPart {
  names: readonly string[];
  from: number;
  to: number;
}

/** Something that the grammar refuses. */
export interface Mistake {
  from: number;
  to: number;
  message: string;
}

export interface ParametersInText {
  uses: readonly ParameterUse[];
  /** The lists that are read like tables. */
  lists: readonly ParameterUse[];
  parts: readonly OptionalPart[];
  malformed: readonly Mistake[];
}

function readUse({ text, from, to }: Token): ParameterUse {
  const [name = "", side] = text.slice(2, -2).trim().split(".");
  return { name, from, to, ...(side === "start" || side === "end" ? { side } : {}) };
}

export const usesIn = (tokens: readonly Token[]): readonly ParameterUse[] =>
  tokens.filter(({ kind }) => kind === "parameter").map(readUse);

const listsIn = (tokens: readonly Token[]): readonly ParameterUse[] =>
  tokens.flatMap((token) => {
    const name = listOf(token);
    return name === undefined ? [] : [{ name, from: token.from, to: token.to }];
  });

/** The optional parts in a text, and the tokens that are their brackets, also those of malformed ones. */
export function optionalPartsIn(tokens: readonly Token[]) {
  const parts: OptionalPart[] = [];
  const malformed: Mistake[] = [];
  const brackets = new Set<Token>();
  /** Those that are open, without the ones of a part. */
  let open = 0;
  let afterArray = false;
  /** The last one before that is no comment. */
  let previous: Token | undefined;
  let part: { from: number; names: Set<string>; isUsed: boolean } | undefined;
  for (const [at, token] of tokens.entries()) {
    const { kind, text, from } = token;
    if (kind === "comment" || brackets.has(token)) {
      continue;
    }
    const before = previous;
    previous = token;
    const followsArray = afterArray;
    afterArray = kind === "word" && text.toLowerCase() === "array";
    if (kind === "parameter" || kind === "malformed-parameter") {
      if (part !== undefined) {
        part.isUsed = true;
        if (kind === "parameter") {
          part.names.add(readUse(token).name);
        }
      }
      continue;
    }
    if (kind !== "punctuation" || (text !== "[" && text !== "]")) {
      continue;
    }
    const next = tokens[at + 1];
    const isDouble = next?.kind === "punctuation" && next.text === text && next.from === token.to;
    if (text === "[" && isDouble && open === 0 && !followsArray) {
      if (part === undefined) {
        part = { from, names: new Set(), isUsed: false };
      } else {
        malformed.push({ from, to: from + 2, message: "An optional part [[ … ]] cannot be inside another one." });
      }
    } else if (text === "[") {
      if (isDouble && !followsArray && before?.text !== "[" && before?.text !== ",") {
        malformed.push({
          from,
          to: from + 2,
          message: "An optional part [[ … ]] cannot be inside other brackets, such as those of an array.",
        });
      }
      open++;
      continue;
    } else if (open > 0) {
      open--;
      continue;
    } else if (part !== undefined && isDouble) {
      if (part.isUsed) {
        parts.push({ from: part.from, to: next.to, names: [...part.names] });
      } else {
        malformed.push({
          from: part.from,
          to: next.to,
          message: "An optional part [[ … ]] needs a parameter. It is left out while that has no value.",
        });
      }
      part = undefined;
    } else {
      continue;
    }
    brackets.add(token).add(next);
  }
  if (part !== undefined) {
    malformed.push({
      from: part.from,
      to: part.from + 2,
      message: "This optional part is not closed. It is written [[ … ]].",
    });
  }
  return { parts, malformed, brackets };
}

/** Every parameter and optional part in the text, by the grammar in parameterGrammar.ts. */
export function findParameters(sql: string): ParametersInText {
  if (!sql.includes("{{") && !sql.includes("[[")) {
    return { uses: [], lists: [], parts: [], malformed: [] };
  }
  const tokens = tokenize(sql);
  const { parts, malformed } = optionalPartsIn(tokens);
  return {
    uses: usesIn(tokens),
    lists: listsIn(tokens),
    parts,
    malformed: [
      ...tokens
        .filter(({ kind }) => kind === "malformed-parameter")
        .map((token) => ({ from: token.from, to: token.to, message: malformedMessage(token) })),
      ...malformed,
    ].sort((a, b) => a.from - b.from),
  };
}

const isIn = (parts: readonly OptionalPart[], { from }: ParameterUse) =>
  parts.some((part) => part.from < from && from < part.to);

/** The parameters that are only in optional parts, so that the query works without a value for them. */
export function onlyOptionalIn(sql: string): ReadonlySet<string> {
  const { uses, parts } = findParameters(sql);
  const outside = new Set(uses.filter((use) => !isIn(parts, use)).map(({ name }) => name));
  return new Set(uses.map(({ name }) => name).filter((name) => !outside.has(name)));
}

/** The parameters that are NULL somewhere in the query, because they have no value and are not only in optional parts. */
export function nullsIn(sql: string, values: Readonly<Record<string, unknown>>): readonly string[] {
  const { uses, parts } = findParameters(sql);
  return [...new Set(uses.filter((use) => values[use.name] === null && !isIn(parts, use)).map(({ name }) => name))];
}

/** Explains what is wrong with a malformed parameter. */
function malformedMessage({ text }: Token): string {
  if (/^\{\{\s*list:/.test(text)) {
    return `${text} is read like a table, so it cannot be part of a name or a number.`;
  }
  return text.length > 2
    ? `${text} stands for a whole value, so it cannot be part of a name or a number.`
    : "A parameter is written {{name}}, with letters without accents, digits and underscores. It cannot start with a digit.";
}

/**
 * One declaration for each parameter in the text, in order. Those not declared yet
 * are optional texts, or periods if the text has their sides. Pass all that were ever declared: one that is taken out of the
 * text and put back then keeps its settings. One that is only in optional parts is never required, because they are for
 * the case that it has no value.
 */
export function declarationsFor(
  sql: string,
  declared: readonly ParameterDeclaration[],
): readonly ParameterDeclaration[] {
  const { uses } = findParameters(sql);
  const optional = onlyOptionalIn(sql);
  const names = new Set(uses.map(({ name }) => name));
  const periods = new Set(uses.filter(({ side }) => side !== undefined).map(({ name }) => name));
  return [...names].map((name) => {
    const known = declared.find((declaration) => declaration.name === name);
    if (known !== undefined) {
      return known.required && optional.has(name) ? { ...known, required: false } : known;
    }
    return { name, label: "", type: periods.has(name) ? "period" : "text", defaultValue: null, required: false };
  });
}

export function labelOf({ label, name }: ParameterDeclaration): string {
  return label.trim() === "" ? name : label;
}

const formats: Record<ParameterType, { accepts: (text: string) => boolean; message: string }> = {
  text: { accepts: () => true, message: "" },
  integer: { accepts: (text) => /^[+-]?\d+$/.test(text), message: "Enter a whole number." },
  number: {
    accepts: (text) => /^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d{1,4})?$/.test(text),
    message: "Enter a number, with a point for decimals.",
  },
  boolean: { accepts: (text) => text === "true" || text === "false", message: "Choose true or false." },
  date: { accepts: isDate, message: "Enter a date such as 2026-01-31." },
  timestamp: {
    accepts: (text) =>
      isDate(text.slice(0, 10)) &&
      /^.{10}[T ]([01]\d|2[0-3]):[0-5]\d(:[0-5]\d(\.\d{1,6})?)?(Z|[+-](0\d|1[0-5])(:?[0-5]\d)?)?$/.test(text),
    message: "Enter a date and a time such as 2026-01-31 18:00.",
  },
  uuid: {
    accepts: (text) => /^[\da-f]{8}(-[\da-f]{4}){3}-[\da-f]{12}$/i.test(text),
    message: "Enter a UUID such as 0f3c2a4e-5b7d-4c1a-9e8f-1a2b3c4d5e6f.",
  },
  period: { accepts: (text) => readPeriod(text) !== undefined, message: "Choose a period." },
};

/** What is wrong with a value of this type, or undefined. Empty means no value, which is valid. */
export function problemWithValue(type: ParameterType, text: string): string | undefined {
  return text === "" || formats[type].accepts(text) ? undefined : formats[type].message;
}

const mostValues = 1000;

/** The same for a parameter, which can have several values. */
export function problemWith(
  { type, multiple }: Pick<ParameterDeclaration, "type" | "multiple">,
  text: string,
): string | undefined {
  if (multiple !== true) {
    return problemWithValue(type, text);
  }
  const values = readList(text);
  if (values.length > mostValues) {
    return `There can be at most ${mostValues.toLocaleString("en")} values.`;
  }
  const wrong = values.find((value) => problemWithValue(type, value) !== undefined);
  return wrong === undefined ? undefined : `${wrong}: ${problemWithValue(type, wrong) ?? ""}`;
}

/** Types whose parameters can have several values. */
export const canBeSeveral = (type: ParameterType): boolean => type !== "period" && type !== "boolean";

/** Types whose values can be chosen from a list. The others have a field of their own. */
export const canHaveList = canBeSeveral;

/** Whether a value is chosen and not typed, so that it is complete at once. */
export const isChosen = ({
  type,
  multiple,
  choices,
}: Pick<ParameterDeclaration, "type" | "multiple" | "choices">): boolean =>
  multiple === true || choices !== undefined || type === "period" || type === "boolean";

/** What people entered, by the name of the parameter. An empty text is no value. */
export type ParameterInput = Readonly<Record<string, string>>;

export type ResolvedParameters =
  | { ok: true; values: Readonly<Record<string, SentValue>> }
  /** Messages by the name of the parameter. */
  | { ok: false; problems: Readonly<Record<string, string>> };

/** The values to send: what was entered, otherwise the default, otherwise null. */
export function resolveParameters(
  declarations: readonly ParameterDeclaration[],
  input: ParameterInput,
): ResolvedParameters {
  const values: [string, SentValue][] = [];
  const problems: [string, string][] = [];
  for (const declaration of declarations) {
    const { name, defaultValue, required, multiple } = declaration;
    const entered = Object.hasOwn(input, name) ? (input[name] ?? "") : "";
    const text = entered === "" ? (defaultValue ?? "") : entered;
    const problem = text === "" && required ? "Enter a value." : problemWith(declaration, text);
    if (problem === undefined) {
      values.push([name, toSentValue(text, multiple)]);
    } else {
      problems.push([name, problem]);
    }
  }
  return problems.length > 0
    ? { ok: false, problems: Object.fromEntries(problems) }
    : { ok: true, values: Object.fromEntries(values) };
}

/** Whether these are the values that were sent before, for the parameters of that query. */
export function areSent(
  declarations: readonly ParameterDeclaration[],
  input: ParameterInput,
  sent: Readonly<Record<string, SentValue>>,
): boolean {
  const resolved = resolveParameters(declarations, input);
  return resolved.ok && Object.entries(resolved.values).every(([name, value]) => sameSentValue(sent[name], value));
}
