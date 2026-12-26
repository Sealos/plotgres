import { type CSSProperties, use, useLayoutEffect, useRef, useState } from "react";

import { nullLabel } from "../charts/format";
import { usePaperWidth } from "../charts/paper";
import { PartContext, pointBelow } from "../charts/part";
import { CellLink } from "../results/links";
import { colorOf, type View, writerFor } from "../results/looks";
import { headingOf, isNumeric, limitNote, type ResultSet } from "../results/resultSet";
import styles from "./Figures.module.css";

const mostFigures = 6;

/** One row with a few numbers is read at once, and not as a table. */
export const isFigures = ({ rowCount, columns }: ResultSet) =>
  rowCount === 1 && columns.length > 0 && columns.length <= mostFigures && columns.every(({ type }) => isNumeric(type));

/** A warning for such a row if others are missing and nobody chose this one. One that was sorted to the top, such as the latest, was chosen. */
export function warningOfFigures(result: ResultSet): string | undefined {
  const limit = limitNote(result, "table");
  return result.truncated ? "Cut at the limit, more rows exist" : limit?.isWarning === true ? limit.text : undefined;
}

/** The numbers of a single row, large, each with the name of its column. All have one size, in which the longest fits. */
export function Figures({ result }: { result: View }) {
  const handler = use(PartContext);
  const figures = result.columns.map((described, column) => {
    const value = result.value(0, column);
    const settings = result.placed[column]?.settings;
    return {
      name: headingOf(described),
      text: value === null ? nullLabel : writerFor(described, settings, false)(value),
      color: colorOf(settings, { text: value, type: described.type }),
      address: result.link(0, column),
    };
  });
  const longest = Math.max(...figures.map(({ text }) => text.length));
  const element = useRef<HTMLDListElement>(null);
  const onPaper = usePaperWidth(element);
  /** Of one hundred parts of the width that each figure has. */
  const fitting = 100 / (longest * 0.64);
  return (
    // Digits are less than 0.64 as wide as high.
    <dl
      ref={element}
      className={styles.figures}
      data-figures
      style={{ "--fitting": onPaper === undefined ? `${fitting.toFixed(1)}cqi` : `${(((onPaper / figures.length - 8) * fitting) / 100).toFixed(1)}px` } as CSSProperties}
    >
      {figures.map(({ name, text, color, address }, column) => (
        <div key={column}>
          <dt><Name>{name}</Name></dt>
          <dd data-color={color}>
            {address !== undefined ? <CellLink address={address}>{text}</CellLink> : handler === undefined ? text : (
              <button
                type="button"
                className={styles.part}
                aria-label={`${name}: ${text}. ${handler.action}`}
                onClick={(event) => { handler.choose({ result: result.source, rows: [0], places: [], column: result.placed[column]?.position ?? column, label: name }, pointBelow(event.currentTarget)); }}
              >
                {text}
              </button>
            )}
          </dd>
        </div>
      ))}
    </dl>
  );
}

/** One line. A name that does not fit is a button, which shows all of it. */
function Name({ children: name }: { children: string }) {
  const line = useRef<HTMLSpanElement>(null);
  const [isCut, setCut] = useState(false);
  const [isWhole, setWhole] = useState(false);
  useLayoutEffect(() => {
    const element = line.current;
    if (element === null) {
      return;
    }
    // Several lines say nothing about whether one would be enough.
    const observer = new ResizeObserver(() => {
      if (element.dataset.whole === undefined) {
        setCut(element.scrollWidth > element.clientWidth);
      }
    });
    observer.observe(element);
    return () => { observer.disconnect(); };
    // The line is another one inside the button.
  }, [name, isCut]);
  const text = <span ref={line} className={styles.name} data-whole={isWhole || undefined}>{name}</span>;
  return isCut ? (
    <button type="button" className={styles.whole} aria-expanded={isWhole} title={name} onClick={() => { setWhole(!isWhole); }}>{text}</button>
  ) : text;
}
