import { type KeyboardEvent, lazy, type ReactNode, Suspense, useEffect, useRef, useState } from "react";

import { cx } from "./cx";
import styles from "./ListTable.module.css";

// Few installations have so much.
const LongList = lazy(async () => ({ default: (await import("./LongList")).LongList }));

/** Of a list with more lines, only those are drawn that can be seen. */
const mostDrawn = 200;

export interface ListColumn<Item> {
  header: string;
  cell: (item: Item) => ReactNode;
  /** Only for screen readers, where the cells explain themselves. */
  headerHidden?: boolean;
  /** Left out on phones, for details that also appear where the row leads. */
  wideOnly?: boolean;
  /** How wide a list from side to side has to be to have it, in rem, whatever else is on the page. For details of the same kind. */
  needs?: 26 | 40 | 52;
  /** Has more than a few words, and so more room, in a list that goes from side to side. */
  long?: boolean;
}

interface ListTableProps<Item> {
  /** Names the list for screen readers. */
  label: string;
  items: readonly Item[];
  /** The same items, split into named groups. */
  groups?:
    | readonly { /** If two can have the same title. */ key?: string; title: string; items: readonly Item[] }[]
    | undefined;
  keyOf: (item: Item) => string;
  /** The first column identifies the row, so it usually holds its link. */
  columns: readonly ListColumn<Item>[];
  /** Goes from one side of the page to the other, right below its bar. It can be of any length. */
  edge?: boolean;
  /** Loads more lines. Called when the end of a long list comes close. */
  onEnd?: (() => void) | undefined;
  /** The line that something beside the list is about, by its key. */
  marked?: string | undefined;
  /** Called when the pointer rests on a line, or the keyboard reaches it. */
  onMark?: (key: string) => void;
}

const needed = { 26: styles.needs26, 40: styles.needs40, 52: styles.needs52 };
const roomClass = ({ wideOnly, needs }: Pick<ListColumn<unknown>, "wideOnly" | "needs">) =>
  cx(wideOnly === true && styles.wideOnly, needs !== undefined && needed[needs]);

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
export function ListTable<Item>({
  label,
  items,
  groups,
  keyOf,
  columns,
  edge = false,
  onEnd,
  marked,
  onMark,
}: ListTableProps<Item>) {
  const resting = useRef<number>(undefined);
  useEffect(
    () => () => {
      window.clearTimeout(resting.current);
    },
    [],
  );
  const table = useRef<HTMLTableElement>(null);
  const [first, ...others] = columns;
  const split = groups ?? [{ key: "", title: "", items }];
  type Line = { title: string } | { item: Item };
  const lines = split.map((group): readonly Line[] => [
    ...(group.title === "" ? [] : [{ title: group.title }]),
    ...group.items.map((item) => ({ item })),
  ]);
  const count = lines.reduce((sum, { length }) => sum + length, 0);

  const draw = (line: Line, index: number, measure?: (line: Element | null) => void) => {
    // Where some lines are missing, a screen reader still says which one it is. The first one has the headings.
    const place = measure === undefined ? {} : { ref: measure, "data-index": index, "aria-rowindex": index + 2 };
    if ("title" in line) {
      return (
        <tr key="title" className={styles.group} {...place}>
          <th scope="rowgroup" colSpan={columns.length}>
            {line.title}
          </th>
        </tr>
      );
    }
    const { item } = line;
    return (
      <tr
        key={keyOf(item)}
        {...place}
        data-marked={marked === keyOf(item) || undefined}
        {...(onMark === undefined
          ? {}
          : {
              onFocus: () => {
                onMark(keyOf(item));
              },
              // A pointer on its way to somewhere else changes nothing.
              onPointerMove: () => {
                window.clearTimeout(resting.current);
                resting.current = window.setTimeout(() => {
                  onMark(keyOf(item));
                }, rest);
              },
              onPointerLeave: () => {
                window.clearTimeout(resting.current);
              },
            })}
      >
        <th scope="row">{first?.cell(item)}</th>
        {others.map(({ header, cell, long, ...room }) => (
          <td key={header} className={roomClass(room)}>
            {edge ? <div className={cx(styles.detail, long === true && styles.long)}>{cell(item)}</div> : cell(item)}
          </td>
        ))}
      </tr>
    );
  };
  /** The groups with their lines from one to another one. */
  const body = (from = 0, to = count - 1, measure?: (line: Element | null) => void) => {
    let start = 0;
    return lines.map((all, index) => {
      const begins = start;
      start += all.length;
      const shown = all.slice(Math.max(0, from - begins), Math.max(0, to + 1 - begins));
      const group = split[index];
      return (
        (all.length === 0 || shown.length > 0) && (
          <tbody key={group?.key ?? group?.title}>
            {shown.map((line, at) => draw(line, begins + Math.max(0, from - begins) + at, measure))}
          </tbody>
        )
      );
    });
  };
  // It stays so with its last page, and when more could not be loaded: made anew, the table would lose the focus and close menus.
  const [wasLong, setWasLong] = useState(false);
  const isLong = wasLong || (edge && (count > mostDrawn || onEnd !== undefined));
  if (isLong && !wasLong) {
    setWasLong(true);
  }
  const list = (
    <table
      ref={table}
      className={cx(styles.list, edge && styles.edge)}
      aria-label={label}
      aria-rowcount={isLong ? count + 1 : undefined}
      onKeyDown={moveBetweenRows}
    >
      <thead>
        <tr>
          {columns.map(({ header, headerHidden, ...room }) => (
            <th key={header} scope="col" className={roomClass(room)}>
              {headerHidden === true ? <span className="visually-hidden">{header}</span> : header}
            </th>
          ))}
        </tr>
      </thead>
      {!isLong ? (
        body()
      ) : (
        <Suspense fallback={body(0, mostDrawn / 4)}>
          <LongList count={count} size={lineHeight} list={table} onEnd={onEnd}>
            {({ first: from, last: to, before, after, measure }) => (
              <>
                {before > 0 && <Room height={before} columns={columns.length} />}
                {body(from, to, measure)}
                {after > 0 && <Room height={after} columns={columns.length} />}
              </>
            )}
          </LongList>
        </Suspense>
      )}
    </table>
  );
  return edge ? <div className={styles.fit}>{list}</div> : list;
}

/** In pixels, with a mouse. */
const lineHeight = 40;

/** The place of lines that are not drawn. */
const Room = ({ height, columns }: { height: number; columns: number }) => (
  <tbody aria-hidden="true" className={styles.room}>
    <tr>
      <td colSpan={columns} style={{ height }} />
    </tr>
  </tbody>
);
