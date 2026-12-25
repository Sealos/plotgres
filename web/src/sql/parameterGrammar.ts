/*
 * The grammar of parameters. The server parses the same text on its own, and both
 * are tested with parameter-cases.json. Change the three together.
 *
 *   parameter = "{{" blank* name side? blank* "}}"
 *   side      = ".start" | ".end"
 *   blank     = space | tab
 *   name      = [A-Za-z_] [A-Za-z0-9_]{0,62}
 *
 * 1. Names are case-sensitive. The same name can appear many times and is one
 *    parameter. Parameters are numbered in the order of their first appearance.
 *    A period has two sides, "{{day.start}}" and "{{day.end}}", which are values of
 *    their own in what PostgreSQL gets. No other parameter has them.
 * 2. "{{" has this meaning only in SQL itself. It is ordinary text inside
 *      - strings: '...' with '' for a quote, also after B, X, N and U&;
 *      - E'...' strings, where a backslash also escapes the next character. After a
 *        line break, another '...' continues such a string by the same rules;
 *      - quoted names: "..." with "" for a quote, also after U&;
 *      - dollar quotes: $$...$$ and $tag$...$tag$. A "$" inside a word or a name
 *        does not open one: a$b$ is a name;
 *      - comments: -- until the end of the line (\n or \r), and nested block comments.
 *    What is not closed lasts until the end of the text. PostgreSQL reports it.
 * 3. A parameter stands for a whole value. It is malformed if it touches a word, a
 *    number, or a "$" on either side, that is [A-Za-z0-9_$] or any character above
 *    U+007F, because $1 would then become part of it: "orders_{{year}}".
 * 4. Any other "{{" outside of the text in rule 2 is malformed: PostgreSQL has no
 *    use for it, so it is a mistake. After reporting it, reading goes on behind the
 *    two braces, or behind the whole parameter in the case of rule 3.
 * 5. A query with a malformed parameter or optional part does not run.
 *
 *   optional part = "[[" SQL "]]"
 *
 * 6. An optional part is left out while one of its parameters has no value, and it has
 *    at least one. "[[" and "]]" have this meaning only in SQL itself, as in rule 2.
 * 7. PostgreSQL has "[[" only in arrays of arrays. So it opens no optional part right
 *    after the word ARRAY, where space and comments do not count, or inside of other
 *    brackets. Inside of a part, brackets that are open are closed first:
 *    "[[ AND a[b[{{i}}]]]]" ends with its last two. A "]]" that closes nothing is left to
 *    PostgreSQL. Inside of brackets, PostgreSQL has "[[" only right after ARRAY, "[" or ",".
 *    Anywhere else it is malformed there, because it was meant to be a part.
 * 8. A part cannot be inside of another one. What is not closed is malformed at its start.
 * 9. A bracket pair of a part that is there becomes two spaces, and a part that is left
 *    out becomes one, so that the words around it stay apart.
 *
 *   list = "{{" blank* "list:" blank* name blank* "}}"
 *
 * 10. A list that somebody pasted is read like a table: "FROM {{list:vip}} AS v". It is no
 *    parameter, so it has no value and does not decide about an optional part. Rules 2 to 5
 *    hold for it too.
 */
const parameter = /\{\{[ \t]*([A-Za-z_][A-Za-z0-9_]{0,62})(?:\.(?:start|end))?[ \t]*\}\}/y;
const list = /\{\{[ \t]*list:[ \t]*([A-Za-z_][A-Za-z0-9_]{0,62})[ \t]*\}\}/y;
const wordCharacter = /[A-Za-z0-9_$\u0080-\uffff]/;

/** The same grammar, also for lists, for the formatter, which takes the source of an expression. */
export const parameterPattern = String.raw`\{\{[ \t]*(?:list:[ \t]*[A-Za-z_][A-Za-z0-9_]{0,62}|[A-Za-z_][A-Za-z0-9_]{0,62}(?:\.(?:start|end))?)[ \t]*\}\}`;

/** Reads the parameter or the list that starts at an offset where the text is SQL. */
export function parameterAt(sql: string, at: number): { valid: boolean; isList: boolean; to: number } | undefined {
  if (!sql.startsWith("{{", at)) {
    return undefined;
  }
  parameter.lastIndex = list.lastIndex = at;
  const isList = list.test(sql);
  if (!isList && !parameter.test(sql)) {
    return { valid: false, isList: false, to: at + 2 };
  }
  const to = isList ? list.lastIndex : parameter.lastIndex;
  const touches = wordCharacter.test(sql.charAt(at - 1)) || wordCharacter.test(sql.charAt(to));
  return { valid: !touches, isList, to };
}
