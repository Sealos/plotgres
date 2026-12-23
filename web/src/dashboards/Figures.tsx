import { type CSSProperties, useLayoutEffect, useRef, useState } from "react";

import { nullLabel } from "../charts/format";
import { headingOf, isNumeric, type ResultSet } from "../results/resultSet";
import { numberWriter } from "../results/writeNumber";
import styles from "./Figures.module.css";

const mostFigures = 6;

/** One row with a few numbers is read at once, and not as a table. */
export const isFigures = ({ rowCount, columns }: ResultSet) =>
  rowCount === 1 && columns.length > 0 && columns.length <= mostFigures && columns.every(({ type }) => isNumeric(type));

/** The numbers of a single row, large, each with the name of its column. All have one size, in which the longest fits. */
export function Figures({ result }: { result: ResultSet }) {
  const figures = result.columns.map((described, column) => {
    const { name } = described;
    const value = result.value(0, column);
    return { name: headingOf(described), text: value === null ? nullLabel : numberWriter(name, false)(value) };
  });
  const longest = Math.max(...figures.map(({ text }) => text.length));
  return (
    // Digits are less than 0.64 as wide as high.
    <dl className={styles.figures} data-figures style={{ "--fitting": `${(100 / (longest * 0.64)).toFixed(1)}cqi` } as CSSProperties}>
      {figures.map(({ name, text }, column) => (
        <div key={column}>
          <dt><Name>{name}</Name></dt>
          <dd>{text}</dd>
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
