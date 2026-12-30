import { useMemo } from "react";

import { tokenize } from "../sql/tokens";
import { keywords, statementKeywords } from "../sql/vocabulary";
import styles from "./SqlText.module.css";

const vocabulary = new Set([...keywords, ...statementKeywords].flatMap((phrase) => phrase.split(" ")));
/** Longer ones are shown without colours. */
const longestColored = 30_000;

/** SQL to read, with the colours of the editor but without loading it. What is around it says how it is laid out. */
export function SqlText({ text }: { text: string }) {
  const parts = useMemo(() => {
    const found: { kind: string | undefined; text: string }[] = [];
    let end = 0;
    for (const { kind, from, to } of text.length > longestColored ? [] : tokenize(text)) {
      const word = text.slice(from, to);
      found.push(
        { kind: undefined, text: text.slice(end, from) },
        { kind: kind === "word" && vocabulary.has(word.toLowerCase()) ? "keyword" : kind, text: word },
      );
      end = to;
    }
    return [...found, { kind: undefined, text: text.slice(end) }];
  }, [text]);
  return (
    <span className={styles.sql}>
      {parts.map((part, index) =>
        part.kind === undefined ? (
          part.text
        ) : (
          <span key={index} data-kind={part.kind}>
            {part.text}
          </span>
        ),
      )}
    </span>
  );
}
