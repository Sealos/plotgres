import type { CSSProperties } from "react";

import { createFormat, nullLabel } from "../charts/format";
import { isNumeric, isReference, type ResultSet } from "../results/resultSet";
import styles from "./Figures.module.css";

const mostFigures = 6;

/** One row with a few numbers is read at once, and not as a table. */
export const isFigures = ({ rowCount, columns }: ResultSet) =>
  rowCount === 1 && columns.length > 0 && columns.length <= mostFigures && columns.every(({ type }) => isNumeric(type));

/** The numbers of a single row, large, each with the name of its column. All have one size, in which the longest fits. */
export function Figures({ result }: { result: ResultSet }) {
  const format = createFormat();
  const figures = result.columns.map(({ name }, column) => {
    const value = result.value(0, column);
    return { name, text: value === null ? nullLabel : isReference(name) ? value : format.number(value) };
  });
  const longest = Math.max(...figures.map(({ text }) => text.length));
  return (
    // Digits are less than 0.64 as wide as high.
    <dl className={styles.figures} data-figures style={{ "--fitting": `${(100 / (longest * 0.64)).toFixed(1)}cqi` } as CSSProperties}>
      {figures.map(({ name, text }, column) => (
        <div key={column}>
          <dt title={name}>{name}</dt>
          <dd>{text}</dd>
        </div>
      ))}
    </dl>
  );
}
