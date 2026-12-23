import { type Token, tokenize } from "./tokens";

export type ParameterType = "text" | "integer" | "number" | "boolean" | "date" | "timestamp" | "uuid";

/** How a question describes one of its parameters. */
export interface ParameterDeclaration {
  /** As written between the braces. */
  name: string;
  /** Shown above the input instead of the name. */
  label: string;
  type: ParameterType;
  /** Used when no value is given. Text in every type, so that numbers keep their digits. */
  defaultValue: string | null;
  /** The query does not run without a value. Otherwise it gets NULL. */
  required: boolean;
}

export interface ParameterUse {
  name: string;
  from: number;
  to: number;
}

export interface ParametersInText {
  uses: readonly ParameterUse[];
  malformed: readonly Token[];
}

export const usesIn = (tokens: readonly Token[]): readonly ParameterUse[] =>
  tokens
    .filter(({ kind }) => kind === "parameter")
    .map(({ from, to, text }) => ({ name: text.slice(2, -2).trim(), from, to }));

/** Every parameter in the text, by the grammar in parameterGrammar.ts. */
export function findParameters(sql: string): ParametersInText {
  if (!sql.includes("{{")) {
    return { uses: [], malformed: [] };
  }
  const tokens = tokenize(sql);
  return {
    uses: usesIn(tokens),
    malformed: tokens.filter(({ kind }) => kind === "malformed-parameter"),
  };
}

/** Explains what is wrong with a malformed parameter. */
export function malformedParameterMessage({ text }: Token): string {
  return text.length > 2
    ? `${text} stands for a whole value, so it cannot be part of a name or a number.`
    : "A parameter is written {{name}}, with letters without accents, digits and underscores. It cannot start with a digit.";
}

/**
 * One declaration for each parameter in the text, in order. Those not declared yet
 * are optional texts. Pass all that were ever declared: one that is taken out of the
 * text and put back then keeps its settings.
 */
export function declarationsFor(
  sql: string,
  declared: readonly ParameterDeclaration[],
): readonly ParameterDeclaration[] {
  const names = new Set(findParameters(sql).uses.map(({ name }) => name));
  return [...names].map(
    (name) =>
      declared.find((declaration) => declaration.name === name) ?? {
        name,
        label: "",
        type: "text",
        defaultValue: null,
        required: false,
      },
  );
}

export function labelOf({ label, name }: ParameterDeclaration): string {
  return label.trim() === "" ? name : label;
}

function isDate(text: string): boolean {
  const match = /^(\d{4})-(\d\d)-(\d\d)$/.exec(text);
  if (match === null) {
    return false;
  }
  // Rejects the 31st of February, which Date moves to March.
  const date = new Date(`${text}T00:00:00Z`);
  return !Number.isNaN(date.getTime()) && date.toISOString().startsWith(text);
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
      isDate(text.slice(0, 10)) && /^.{10}[T ]([01]\d|2[0-3]):[0-5]\d(:[0-5]\d(\.\d{1,6})?)?(Z|[+-](0\d|1[0-5])(:?[0-5]\d)?)?$/.test(text),
    message: "Enter a date and a time such as 2026-01-31 18:00.",
  },
  uuid: {
    accepts: (text) => /^[\da-f]{8}(-[\da-f]{4}){3}-[\da-f]{12}$/i.test(text),
    message: "Enter a UUID such as 0f3c2a4e-5b7d-4c1a-9e8f-1a2b3c4d5e6f.",
  },
};

/** What is wrong with a value of this type, or undefined. Empty means no value, which is valid. */
export function problemWithValue(type: ParameterType, text: string): string | undefined {
  return text === "" || formats[type].accepts(text) ? undefined : formats[type].message;
}

/** What people entered, by the name of the parameter. An empty text is no value. */
export type ParameterInput = Readonly<Record<string, string>>;

export type ResolvedParameters =
  | { ok: true; values: Readonly<Record<string, string | null>> }
  /** Messages by the name of the parameter. */
  | { ok: false; problems: Readonly<Record<string, string>> };

/** The values to send: what was entered, otherwise the default, otherwise null. */
export function resolveParameters(
  declarations: readonly ParameterDeclaration[],
  input: ParameterInput,
): ResolvedParameters {
  const values: [string, string | null][] = [];
  const problems: [string, string][] = [];
  for (const { name, type, defaultValue, required } of declarations) {
    const entered = Object.hasOwn(input, name) ? (input[name] ?? "") : "";
    const text = entered === "" ? (defaultValue ?? "") : entered;
    const problem = text === "" && required ? "Enter a value." : problemWithValue(type, text);
    if (problem === undefined) {
      values.push([name, text === "" ? null : text]);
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
  sent: Readonly<Record<string, string | null>>,
): boolean {
  const resolved = resolveParameters(declarations, input);
  return resolved.ok && Object.entries(resolved.values).every(([name, value]) => sent[name] === value);
}
