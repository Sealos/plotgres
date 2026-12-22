/*
 * The grammar of parameters. The server parses the same text on its own, and both
 * are tested with parameter-cases.json. Change the three together.
 *
 *   parameter = "{{" blank* name blank* "}}"
 *   blank     = space | tab
 *   name      = [A-Za-z_] [A-Za-z0-9_]{0,62}
 *
 * 1. Names are case-sensitive. The same name can appear many times and is one
 *    parameter. Parameters are numbered in the order of their first appearance.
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
 * 5. A query with a malformed parameter does not run.
 */
const parameter = /\{\{[ \t]*([A-Za-z_][A-Za-z0-9_]{0,62})[ \t]*\}\}/y;
const wordCharacter = /[A-Za-z0-9_$\u0080-\uffff]/;

/** The same grammar, for the formatter, which takes the source of an expression. */
export const parameterPattern = String.raw`\{\{[ \t]*[A-Za-z_][A-Za-z0-9_]{0,62}[ \t]*\}\}`;

/** Reads the parameter that starts at an offset where the text is SQL. */
export function parameterAt(sql: string, at: number): { valid: boolean; to: number } | undefined {
  if (!sql.startsWith("{{", at)) {
    return undefined;
  }
  parameter.lastIndex = at;
  if (!parameter.test(sql)) {
    return { valid: false, to: at + 2 };
  }
  const to = parameter.lastIndex;
  const touches = wordCharacter.test(sql.charAt(at - 1)) || wordCharacter.test(sql.charAt(to));
  return { valid: !touches, to };
}
