# 45. Searching with typing errors

Status: accepted

## Context

The search of the library finds what has all words of a text, see [ADR 17](0017-library.md). With one wrong letter it found nothing. PostgreSQL has the extension `pg_trgm` for that, but Plotgres must also start where its role may not create extensions.

## What was measured

10,000 questions with 121,697 different words, most of them in the SQL, on PostgreSQL 18 on a laptop. Each number is the best of five, with the checks of who may see what, unless the table says otherwise.

| | Time | "custmoers month" |
|---|---|---|
| The exact search | 19 ms | finds nothing |
| The exact search, and then a comparison with all words in the server of Plotgres | 165 ms | finds 500 questions |
| The same with eight words that nothing has, which is the slowest case | 319 ms | |
| `pg_trgm`, `word_similarity` with its default threshold, without an index and without the checks | 95 ms | finds nothing |

## Decision

**No extension.** It would not be much faster at this size, and trigrams are bad at swapped letters, which are the most frequent error: "custmoers" and "customers" have too few in common. A lower threshold finds them, together with much that has nothing to do with them.

- **Only if nothing fits exactly**, Plotgres reads the different words of what the person may see, and compares them. The usual search costs as much as before.
- A word that begins a word of the library stays as it is. Otherwise words that have it inside take its place, from three letters on. If there are none, those that differ by one error do, or by two from eight letters on. An error is a letter too many, too few or wrong, or two that are swapped. Only the beginning of the longer word counts, because people search while they type.
- Words with fewer than four letters and words with digits are not corrected. Too many others are close to them.
- **The words come only from what the person may see**, with the same condition as the search itself. So nobody learns from a corrected search that something else exists. The words of SQL count only for those who may write SQL there.
- A search with more than eight words is not corrected, because each is compared with every word.
- The public API and the tools of MCP stay exact: a program should not get something else than it asked for.

## Consequences

- With many more words, the comparison takes longer, in proportion to their number. If that becomes too slow, `pg_trgm` could be used where it exists, for choosing the words that are compared.
- The names of folders and pages in **Go to** are not corrected: there are few, and the browser knows all of them.
