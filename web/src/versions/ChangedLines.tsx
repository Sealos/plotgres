import { useMemo } from "react";

import { compareLines, shorten } from "./lines";
import styles from "./VersionsDialog.module.css";

const marks = { same: " ", removed: "−", added: "+" };

/** The lines of a text that changed, with some around them. */
export function ChangedLines({ name, before, after }: { name: string; before: string; after: string }) {
  const lines = useMemo(() => shorten(compareLines(before, after)), [before, after]);
  return (
    <div>
      <h3 className={styles.title}>{name}</h3>
      <div className={styles.lines} role="region" aria-label={`Changed lines of the ${name}`} tabIndex={0}>
        {lines.map((line, index) =>
          typeof line === "number" ? (
            <div key={index} className={styles.gap}>
              {line === 1 ? "1 equal line" : `${String(line)} equal lines`}
            </div>
          ) : (
            <div key={index} data-kind={line.kind}>
              <span aria-hidden="true">{marks[line.kind]}</span>
              {line.kind !== "same" && (
                <span className="visually-hidden">{line.kind === "added" ? "Added: " : "Removed: "}</span>
              )}
              <code>{line.text === "" ? " " : line.text}</code>
            </div>
          ),
        )}
      </div>
    </div>
  );
}
