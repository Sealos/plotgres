import { optionalPartsIn } from "./parameters";
import { type Token, tokenize } from "./tokens";

/** Something that PostgreSQL will refuse, and the text that it would take. */
export interface Advice {
  message: string;
  sql: string;
}

/** What cannot follow WHERE: it needs a condition first. */
const endsCondition = new Set(["and", "group", "order", "having", "limit", "offset", "fetch", "for", "window", "union", "intersect", "except", "returning"]);

const isWord = (token: Token | undefined, word: string) => token?.kind === "word" && token.text.toLowerCase() === word;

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
    let next = at + 1;
    let part = parts.find(({ from }) => from === code[next]?.from);
    if (part === undefined) {
      return [];
    }
    while (part !== undefined) {
      const { from, to } = part;
      const inside = tokens.filter((other) => other.from >= from && other.to <= to && !brackets.has(other));
      const [first] = inside;
      const last = inside.at(-1);
      // Its author joins it to what follows, or a comment or an OR makes it unclear what it means.
      if (first === undefined || last === undefined || inside.some(({ kind }) => kind === "comment") || isWord(first, "or") || isWord(last, "or") || isWord(last, "and")) {
        return [];
      }
      if (!isWord(first, "and")) {
        const several = inside.some((other) => isWord(other, "or"));
        changes.push({ from: first.from, to: first.from, text: several ? "AND (" : "AND " });
        if (several) {
          changes.push({ from: last.to, to: last.to, text: ")" });
        }
      }
      next = code.findIndex((other) => other.from >= to);
      part = next === -1 ? undefined : parts.find((other) => other.from === code[next]?.from);
    }
    const after = next === -1 ? undefined : code[next];
    const isAlone = after === undefined || after.text === ")" || after.text === ";" || (after.kind === "word" && endsCondition.has(after.text.toLowerCase()));
    return isAlone ? changes : [];
  });
}

/** Looks for mistakes that are easy to make and hard to understand from what PostgreSQL says about them. */
export function adviceFor(sql: string): Advice | undefined {
  if (!sql.includes("[[") && !sql.includes("==")) {
    return undefined;
  }
  const tokens = tokenize(sql);
  const equals = tokens.filter(({ kind, text }) => kind === "operator" && text === "==").map(({ from, to }) => ({ from, to, text: "=" }));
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
      ...(wheres.length > 0 ? ["Without a value, nothing is left after WHERE. Begin with a condition that is always there, such as true."] : []),
      ...(equals.length > 0 ? ["PostgreSQL compares with a single =."] : []),
    ].join(" "),
    sql: fixed + sql.slice(end),
  };
}
