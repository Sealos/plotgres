import { parameterAt } from "./parameterGrammar";

export type TokenKind =
  | "word"
  | "quoted-name"
  | "string"
  | "dollar-string"
  | "number"
  | "positional"
  | "parameter"
  /** Somebody's list, which is read like a table: {{list:name}}. */
  | "list"
  | "malformed-parameter"
  | "comment"
  | "operator"
  | "punctuation";

export interface Token {
  kind: TokenKind;
  /** Offsets in the text, in UTF-16 units. */
  from: number;
  to: number;
  text: string;
}

const space = /[ \t\n\r\f\v]+/y;
const lineComment = /--[^\n\r]*/y;
const word = /[A-Za-z_\u0080-\uffff][A-Za-z0-9_$\u0080-\uffff]*/y;
const number = /(?:\d[\d_]*(?:\.(?!\.)[\d_]*)?|\.\d[\d_]*)(?:[eE][+-]?\d+)?/y;
const positional = /\$\d+/y;
const dollarQuote = /\$(?:[A-Za-z_\u0080-\uffff][A-Za-z0-9_\u0080-\uffff]*)?\$/y;
const operator = /(?:(?!--|\/\*)[-+*/<>=~!@#%^&|`?])+/y;
/**
 * Whitespace with a line break, after which PostgreSQL continues a string. Each text
 * matches in one way only, otherwise long comments would take forever.
 */
const continuation = /[ \t\f\v]*(?:--[^\n\r]*)?[\n\r](?:[ \t\n\r\f\v]|--[^\n\r]*[\n\r])*'/y;

function endOf(pattern: RegExp, sql: string, at: number): number {
  pattern.lastIndex = at;
  return pattern.test(sql) ? pattern.lastIndex : at;
}

/** After the closing quote, or the end of the text if there is none. A doubled quote is part of the text. */
function endOfQuoted(sql: string, start: number, quote: string, backslashes: boolean): number {
  for (let at = start; at < sql.length; at++) {
    if (backslashes && sql[at] === "\\") {
      at++;
    } else if (sql[at] === quote) {
      if (sql[at + 1] !== quote) {
        return at + 1;
      }
      at++;
    }
  }
  return sql.length;
}

function endOfString(sql: string, start: number, backslashes: boolean): number {
  let end = endOfQuoted(sql, start, "'", backslashes);
  // Only matters with backslashes: other strings can be read as two.
  for (let next = end; backslashes && (next = endOf(continuation, sql, end)) !== end;) {
    end = endOfQuoted(sql, next, "'", true);
  }
  return end;
}

/** Block comments can contain others. */
function endOfBlockComment(sql: string, start: number): number {
  let depth = 0;
  for (let at = start; at < sql.length; at++) {
    if (sql.startsWith("/*", at)) {
      depth++;
      at++;
    } else if (sql.startsWith("*/", at)) {
      depth--;
      at++;
      if (depth === 0) {
        return at + 1;
      }
    }
  }
  return sql.length;
}

/**
 * Splits a text by the lexical rules of PostgreSQL, with standard_conforming_strings
 * on, which is its default. Never fails: what is not closed lasts until the end.
 */
export function tokenize(sql: string): Token[] {
  const tokens: Token[] = [];
  let at = 0;
  while ((at = endOf(space, sql, at)) < sql.length) {
    const from = at;
    const [kind, to, signsTo = to] = next(sql, from);
    tokens.push({ kind, from, to, text: sql.slice(from, to) });
    for (at = to; at < signsTo; at++) {
      tokens.push({ kind, from: at, to: at + 1, text: sql.charAt(at) });
    }
  }
  return tokens;
}

/** The kind and the end of a token. Behind an operator, single signs can follow until the third. */
function next(sql: string, at: number): [TokenKind, number, number?] {
  switch (sql[at]) {
    case "'":
      return ["string", endOfString(sql, at + 1, false)];
    case '"':
      return ["quoted-name", endOfQuoted(sql, at + 1, '"', false)];
    case "-":
      if (sql[at + 1] === "-") {
        return ["comment", endOf(lineComment, sql, at)];
      }
      break;
    case "/":
      if (sql[at + 1] === "*") {
        return ["comment", endOfBlockComment(sql, at)];
      }
      break;
    case "$": {
      const opened = endOf(dollarQuote, sql, at);
      if (opened > at) {
        const close = sql.indexOf(sql.slice(at, opened), opened);
        return ["dollar-string", close < 0 ? sql.length : close + opened - at];
      }
      const end = endOf(positional, sql, at);
      if (end > at) {
        return ["positional", end];
      }
      break;
    }
    case "{": {
      const parameter = parameterAt(sql, at);
      if (parameter !== undefined) {
        return [!parameter.valid ? "malformed-parameter" : parameter.isList ? "list" : "parameter", parameter.to];
      }
      break;
    }
  }
  const wordEnd = endOf(word, sql, at);
  if (wordEnd > at) {
    const prefix = sql.slice(at, wordEnd).toLowerCase();
    if (sql[wordEnd] === "'" && ["e", "b", "x", "n"].includes(prefix)) {
      return ["string", endOfString(sql, wordEnd + 1, prefix === "e")];
    }
    if (prefix === "u" && sql[wordEnd] === "&") {
      if (sql[wordEnd + 1] === "'") {
        return ["string", endOfString(sql, wordEnd + 2, false)];
      }
      if (sql[wordEnd + 1] === '"') {
        return ["quoted-name", endOfQuoted(sql, wordEnd + 2, '"', false)];
      }
    }
    return ["word", wordEnd];
  }
  const numberEnd = endOf(number, sql, at);
  if (numberEnd > at) {
    return ["number", numberEnd];
  }
  const signsEnd = endOf(operator, sql, at);
  if (signsEnd > at) {
    return ["operator", endOfOperator(sql, at, signsEnd), signsEnd];
  }
  return ["punctuation", at + (sql.startsWith("::", at) ? 2 : 1)];
}

/**
 * An operator of several characters ends with a sign only if it has unusual ones: "=-1" is
 * "=" and "-1". The signs that are cut off are operators of their own. Reading them again,
 * each up to the end of a long row, would take forever.
 */
function endOfOperator(sql: string, at: number, signsEnd: number): number {
  let end = signsEnd;
  if (!/[~!@#%^&|`?]/.test(sql.slice(at, end))) {
    while (end > at + 1 && /[-+]/.test(sql.charAt(end - 1))) {
      end--;
    }
  }
  return end;
}

/** The name of the list that a token reads, or undefined. */
export const listOf = (token: Token | undefined): string | undefined =>
  token?.kind === "list" ? token.text.slice(2, -2).trim().slice("list:".length).trim() : undefined;

/** Undoes the escapes of U&"…". Other escape characters, chosen with UESCAPE, are not supported. */
const unescaped = (text: string) =>
  text.replace(/\\(?:([\dA-Fa-f]{4})|\+(0[\dA-Fa-f]{5}|10[\dA-Fa-f]{4})|\\)/g, (_, short?: string, long?: string) => {
    const code = short ?? long;
    return code === undefined ? "\\" : String.fromCodePoint(Number.parseInt(code, 16));
  });

/** The name that a token stands for in PostgreSQL, or undefined if it is not a name. */
export function nameOf(token: Token | undefined): string | undefined {
  if (token?.kind === "word") {
    return token.text.replace(/[A-Z]+/g, (letters) => letters.toLowerCase());
  }
  if (token?.kind === "quoted-name") {
    const start = token.text.indexOf('"') + 1;
    const name = token.text
      .slice(start, token.text.length > start && token.text.endsWith('"') ? -1 : undefined)
      .replaceAll('""', '"');
    return start > 1 ? unescaped(name) : name;
  }
  return undefined;
}

/** How many characters come before an offset, counted as PostgreSQL does: by code points. */
export function charactersBefore(text: string, offset: number): number {
  return Array.from(text.slice(0, offset)).length;
}
