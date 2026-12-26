import type { FigureRow } from "./figureRow";
import styles from "./RowOfFigure.module.css";

/** Says with a large number from which row it is. The oldest one stands out, because people take a number for the latest. */
export function RowOfFigure({ row }: { row: FigureRow | undefined }) {
  return row === undefined ? null : <p className={styles.row} data-oldest={row.isOldest || undefined}>{row.text}</p>;
}
