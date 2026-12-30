import { optionalPartsIn } from "./parameters";
import { type Token, tokenize } from "./tokens";

/** Something that PostgreSQL will refuse, and the text that it would take. */
export interface Advice {
  message: string;
  sql: string;
}

/** What cannot follow WHERE: it needs a condition first. */
const endsCondition = new Set([
  "and",
  "group",
  "order",
  "having",
  "limit",
  "offset",
  "fetch",
  "for",
  "window",
  "union",
  "intersect",
  "except",
  "returning",
]);

const isWord = (token: Token | undefined, word: string) => token?.kind === "word" && token.text.toLowerCase() === word;

/** Whether a condition ends before this token, or goes on with AND. */
const isEnd = (token: Token | undefined) =>
  token === undefined ||
  token.text === ")" ||
  token.text === ";" ||
  (token.kind === "word" && endsCondition.has(token.text.toLowerCase()));

/** The changes that give every WHERE a condition of its own if it has only optional parts. */
function lonelyWheres(tokens: readonly Token[]): readonly { from: number; to: number; text: string }[] {
  const { parts, malformed, brackets } = optionalPartsIn(tokens);
  if (malformed.length > 0) {
    return [];
  }
  const code = tokens.filter((token) => token.kind !== "comment");
  return code.flatMap((token, at) => {
    if (!isWord(token, "where")) {
      return [];
    }
    const changes = [{ from: token.to, to: token.to, text: " true" }];
    let next: number = at + 1;
    let hasOr = false;
    let count = 0;
    let isClause = false;
    for (;;) {
      const part = parts.find(({ from }) => from === code[next]?.from);
      if (part === undefined) {
        break;
      }
      const inside = tokens
        .filter(({ from, to }) => from >= part.from && to <= part.to)
        .filter((other) => !brackets.has(other));
      const [first] = inside;
      const last = inside.at(-1);
      if (isEnd(first) && !isWord(first, "and")) {
        isClause = true; // Such as [[ ORDER BY … ]].
        break;
      }
      // Its author joins it to what follows, or a comment or an OR makes it unclear what it means.
      if (
        first === undefined ||
        last === undefined ||
        inside.some(({ kind }) => kind === "comment") ||
        isWord(first, "or") ||
        isWord(last, "or") ||
        isWord(last, "and")
      ) {
        return [];
      }
      const several = inside.some((other) => isWord(other, "or"));
      hasOr ||= several;
      count++;
      if (!isWord(first, "and")) {
        changes.push({ from: first.from, to: first.from, text: several ? "AND (" : "AND " });
        if (several) {
          changes.push({ from: last.to, to: last.to, text: ")" });
        }
      }
      next = code.findIndex(({ from }) => from >= part.to);
      if (next === -1) {
        break;
      }
    }
    const after = next === -1 ? undefined : code[next];
    // Parentheses around an OR would change what an AND behind it belongs to.
    if (count === 0 || (hasOr && (count > 1 || isWord(after, "and")))) {
      return [];
    }
    return isClause || isEnd(after) ? changes : [];
  });
}

/** Looks for mistakes that are easy to make and hard to understand from what PostgreSQL says about them. */
export function adviceFor(sql: string): Advice | undefined {
  if (!sql.includes("[[") && !sql.includes("==")) {
    return undefined;
  }
  const tokens = tokenize(sql);
  const equals = tokens
    .filter(({ kind, text }) => kind === "operator" && text === "==")
    .map(({ from, to }) => ({ from, to, text: "=" }));
  const wheres = lonelyWheres(tokens);
  const changes = [...equals, ...wheres].sort((a, b) => a.from - b.from);
  if (changes.length === 0) {
    return undefined;
  }
  let fixed = "";
  let end = 0;
  for (const { from, to, text } of changes) {
    fixed += sql.slice(end, from) + text;
    end = to;
  }
  return {
    message: [
      ...(wheres.length > 0
        ? ["Without a value, nothing is left after WHERE. Begin with a condition that is always true, such as true."]
        : []),
      ...(equals.length > 0 ? ["PostgreSQL compares with a single =."] : []),
    ].join(" "),
    sql: fixed + sql.slice(end),
  };
}
