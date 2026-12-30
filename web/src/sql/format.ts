import { findParameters, type OptionalPart, optionalPartsIn } from "./parameters";
import { type Token, tokenize } from "./tokens";

export type FormatResult = { ok: true; sql: string } | { ok: false; message: string };

/** Only the space around comments and inside of them may change. */
const contentOf = ({ kind, text }: Token) => (kind === "comment" ? text.replace(/\s+/g, " ").trim() : text);

/** Whether two texts have the same tokens, so that only the space between them differs. */
function sameContent(a: string, b: string): boolean {
  const [before, after] = [tokenize(a), tokenize(b)];
  // Strings that follow each other are one, but only across a line break.
  const continued = (sql: string, tokens: readonly Token[]) =>
    tokens
      .filter(({ kind }) => kind !== "comment")
      .map(({ kind, from }, index, rest) => {
        const previous = rest[index - 1];
        return kind === "string" && previous?.kind === "string" && /[\n\r]/.test(sql.slice(previous.to, from));
      })
      .join();
  // Two brackets that were apart can become an optional part.
  const inParts = (tokens: readonly Token[]) => {
    const { brackets } = optionalPartsIn(tokens);
    return tokens.map((token) => brackets.has(token)).join();
  };
  return (
    continued(a, before) === continued(b, after) &&
    inParts(before) === inParts(after) &&
    before.length === after.length &&
    before.every((token, index) => {
      const other = after[index];
      return token.kind === other?.kind && contentOf(token) === contentOf(other);
    })
  );
}

const [hiddenStart, hiddenEnd] = ["/*[[*/", "/*]]*/"];

/** The library does not know optional parts, but it leaves comments where they are. */
function hideParts(sql: string, parts: readonly OptionalPart[]): string {
  let end = 0;
  let hidden = "";
  for (const { from, to } of parts) {
    hidden += `${sql.slice(end, from)}${hiddenStart}${sql.slice(from + 2, to - 2)}${hiddenEnd}`;
    end = to;
  }
  return hidden + sql.slice(end);
}

/** If the text has such comments itself, it then differs, and stays as it is. */
const unhideParts = (sql: string) => sql.replaceAll(hiddenStart, "[[").replaceAll(hiddenEnd, "]]");

/**
 * Lays out SQL. The text stays as it is, with the reason, if it is not valid or if
 * the library would change more than space: strings, dollar quotes, parameters and
 * names always survive as they are written.
 */
export async function formatSql(sql: string): Promise<FormatResult> {
  if (sql.trim() === "") {
    return { ok: true, sql };
  }
  const { malformed, parts } = findParameters(sql);
  if (malformed.length > 0) {
    return { ok: false, message: "Not formatted: correct the marked parameter or optional part first." };
  }
  let library: typeof import("./formatter");
  try {
    library = await import("./formatter");
  } catch {
    return {
      ok: false,
      message: "Not formatted: the formatter could not be loaded. Check your connection and load the page again.",
    };
  }
  let formatted: string;
  try {
    formatted = unhideParts(library.formatWithLibrary(hideParts(sql, parts)));
  } catch (error) {
    const line = /line (\d+)/.exec(error instanceof Error ? error.message : "")?.[1];
    return {
      ok: false,
      message: `Not formatted: the SQL is not complete or not valid${line === undefined ? "" : ` near line ${line}`}.`,
    };
  }
  return sameContent(sql, formatted)
    ? { ok: true, sql: formatted }
    : { ok: false, message: "Not formatted: this SQL uses something that the formatter does not know." };
}

/** Where a cursor belongs after formatting: behind the same characters, not counting space. */
export function cursorAfterFormat(before: string, cursor: number, after: string): number {
  let left = before.slice(0, cursor).replace(/\s/g, "").length;
  if (left === 0) {
    return 0;
  }
  for (let at = 0; at < after.length; at++) {
    if (!/\s/.test(after.charAt(at)) && --left === 0) {
      return at + 1;
    }
  }
  return after.length;
}
