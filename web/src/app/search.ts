const wordsOf = (search: string) => search.toLowerCase().split(/\s+/);

/** Whether the texts together contain every word of the search, in any order. */
export function matches(search: string, ...texts: readonly string[]): boolean {
  const all = texts.join("\n").toLowerCase();
  return wordsOf(search).every((word) => all.includes(word));
}

/** Whether every word of the search begins a word of the text: "rev" does in "Revenue", but not in "Preview". */
export function begins(search: string, text: string): boolean {
  const all = ` ${text.toLowerCase()}`;
  return wordsOf(search).every((word) => all.includes(` ${word}`));
}
