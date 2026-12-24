const wordsOf = (search: string) => search.toLowerCase().split(/\s+/);

/** Whether the texts together contain every word of the search, in any order. */
export function matches(search: string, ...texts: readonly string[]): boolean {
  const all = texts.join("\n").toLowerCase();
  return wordsOf(search).every((word) => all.includes(word));
}

/** Whether every word of the search begins a word of the text: "rev" does in "Revenue", but not in "Preview". */
function begins(search: string, text: string): boolean {
  const all = ` ${text.toLowerCase()}`;
  return wordsOf(search).every((word) => all.includes(` ${word}`));
}

/**
 * How well a name fits a search, the best first: it is the text, begins with it, has words that begin with each of its
 * words, or anything else. The server does the same for a large library, see fitOf in internal/library/select.go.
 */
export function fit(search: string, name: string): number {
  const [text, own] = [wordsOf(search.trim()).join(" "), name.toLowerCase()];
  return own === text ? 0 : own.startsWith(text) ? 1 : begins(search.trim(), name) ? 2 : 3;
}
