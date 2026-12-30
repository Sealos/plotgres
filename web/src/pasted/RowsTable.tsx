import type { ReactNode } from "react";

import styles from "./pasted.module.css";
import type { ListColumn, Row } from "./types";

/** Rows of a list, as they are stored. An empty cell says so. */
export function RowsTable({
  label,
  columns,
  rows,
  header,
}: {
  label: string;
  columns: readonly ListColumn[];
  rows: readonly Row[];
  header: (column: ListColumn, index: number) => ReactNode;
}) {
  return (
    // It scrolls on its own, also with the keyboard.
    <div className={styles.scroll} role="region" aria-label={label} tabIndex={0}>
      <table className={styles.rows}>
        <thead>
          <tr>
            {columns.map((column, index) => (
              <th key={index} scope="col">
                {header(column, index)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, at) => (
            <tr key={at}>
              {row.map((value, index) => (
                <td key={index} data-type={columns[index]?.type}>
                  {value ?? <span className={styles.empty}>empty</span>}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
