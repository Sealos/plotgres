import { displayText, groupDigits, isNumeric, type ResultSet } from "../results/resultSet";
import styles from "./Figures.module.css";

const mostFigures = 6;

/** One row with a few numbers is read at once, and not as a table. */
export const isFigures = ({ rowCount, columns }: ResultSet) =>
  rowCount === 1 && columns.length > 0 && columns.length <= mostFigures && columns.every(({ type }) => isNumeric(type));

/** The numbers of a single row, large, each with the name of its column. */
export function Figures({ result }: { result: ResultSet }) {
  return (
    <dl className={styles.figures} data-figures>
      {result.columns.map(({ name, type }, column) => {
        const value = result.value(0, column);
        const text = value === null ? "NULL" : groupDigits(displayText(value, type));
        return (
          <div key={column}>
            <dt title={name}>{name}</dt>
            <dd title={text}>{text}</dd>
          </div>
        );
      })}
    </dl>
  );
}
