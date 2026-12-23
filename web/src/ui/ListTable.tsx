import { type KeyboardEvent, type ReactNode, useEffect, useRef } from "react";

import { cx } from "./cx";
import styles from "./ListTable.module.css";

export interface ListColumn<Item> {
  header: string;
  cell: (item: Item) => ReactNode;
  /** Only for screen readers, where the cells explain themselves. */
  headerHidden?: boolean;
  /** Left out on phones, for details that also appear where the row leads. */
  wideOnly?: boolean;
}

interface ListTableProps<Item> {
  /** Names the list for screen readers. */
  label: string;
  items: readonly Item[];
  /** The same items, split into named groups. */
  groups?: readonly { /** If two can have the same title. */ key?: string; title: string; items: readonly Item[] }[] | undefined;
  keyOf: (item: Item) => string;
  /** The first column identifies the row, so it usually holds its link. */
  columns: readonly ListColumn<Item>[];
  /** Goes from one side of the page to the other, right below its bar. */
  edge?: boolean;
  /** The line that something beside the list is about, by its key. */
  marked?: string | undefined;
  /** Called when the pointer rests on a line, or the keyboard reaches it. */
  onMark?: (key: string) => void;
}

/** How long a pointer stays on a line that somebody looks at, in milliseconds. */
const rest = 120;

/** The up and down arrows go from line to line. */
function moveBetweenRows(event: KeyboardEvent<HTMLElement>) {
  const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
  const links = [...event.currentTarget.querySelectorAll<HTMLElement>("tbody th a")];
  const current = links.indexOf(event.target as HTMLElement);
  if (step !== undefined && current >= 0) {
    event.preventDefault();
    links[current + step]?.focus();
  }
}

/**
 * A compact list of things to open, such as questions or connections, one line each.
 * For the rows of a query use ResultsTable.
 */
export function ListTable<Item>({ label, items, groups, keyOf, columns, edge = false, marked, onMark }: ListTableProps<Item>) {
  const resting = useRef<number>(undefined);
  useEffect(() => () => { window.clearTimeout(resting.current); }, []);
  const [first, ...others] = columns;
  return (
    <table className={cx(styles.list, edge && styles.edge)} aria-label={label} onKeyDown={moveBetweenRows}>
      <thead>
        <tr>
          {columns.map(({ header, headerHidden, wideOnly }) => (
            <th key={header} scope="col" className={cx(wideOnly === true && styles.wideOnly)}>
              {headerHidden === true ? <span className="visually-hidden">{header}</span> : header}
            </th>
          ))}
        </tr>
      </thead>
      {(groups ?? [{ key: "", title: "", items }]).map((group) => (
        <tbody key={group.key ?? group.title}>
          {group.title !== "" && (
            <tr className={styles.group}>
              <th scope="rowgroup" colSpan={columns.length}>{group.title}</th>
            </tr>
          )}
          {group.items.map((item) => (
            <tr
              key={keyOf(item)}
              data-marked={marked === keyOf(item) || undefined}
              {...(onMark === undefined ? {} : {
                onFocus: () => { onMark(keyOf(item)); },
                // A pointer on its way to somewhere else changes nothing.
                onPointerMove: () => {
                  window.clearTimeout(resting.current);
                  resting.current = window.setTimeout(() => { onMark(keyOf(item)); }, rest);
                },
                onPointerLeave: () => { window.clearTimeout(resting.current); },
              })}
            >
              <th scope="row">{first?.cell(item)}</th>
              {others.map(({ header, cell, wideOnly }) => (
                <td key={header} className={cx(wideOnly === true && styles.wideOnly)}>
                  {cell(item)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      ))}
    </table>
  );
}
