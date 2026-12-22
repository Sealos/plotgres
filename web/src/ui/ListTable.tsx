import type { ReactNode } from "react";

import { cx } from "./cx";
import styles from "./ListTable.module.css";

export interface ListColumn<Item> {
  header: string;
  cell: (item: Item) => ReactNode;
  /** Left out on phones, for details that also appear where the row leads. */
  wideOnly?: boolean;
}

interface ListTableProps<Item> {
  /** Names the list for screen readers. */
  label: string;
  items: readonly Item[];
  keyOf: (item: Item) => string;
  /** The first column identifies the row, so it usually holds its link. */
  columns: readonly ListColumn<Item>[];
}

/**
 * A compact list of things to open, such as questions or connections, one line each.
 * For the rows of a query use ResultsTable.
 */
export function ListTable<Item>({ label, items, keyOf, columns }: ListTableProps<Item>) {
  const [first, ...others] = columns;
  return (
    <table className={styles.list} aria-label={label}>
      <thead>
        <tr>
          {columns.map(({ header, wideOnly }) => (
            <th key={header} scope="col" className={cx(wideOnly === true && styles.wideOnly)}>
              {header}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {items.map((item) => (
          <tr key={keyOf(item)}>
            <th scope="row">{first?.cell(item)}</th>
            {others.map(({ header, cell, wideOnly }) => (
              <td key={header} className={cx(wideOnly === true && styles.wideOnly)}>
                {cell(item)}
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}
