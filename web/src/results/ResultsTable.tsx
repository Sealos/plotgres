import { defaultRangeExtractor, type Range, useVirtualizer } from "@tanstack/react-virtual";
import {
  type KeyboardEvent,
  type MouseEvent,
  type PointerEvent,
  type SyntheticEvent,
  use,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";

import type { TableColumn } from "../api/types";
import { type ChartPart, PartContext, pointBelow, type ScreenPoint } from "../charts/part";
import { ShownContext } from "../charts/shown";
import { Badge, Button, cx, Dialog, EmptyState, ErrorBoundary } from "../ui";
import { CellDetail } from "./CellDetail";
import { type CellRange, copyText, rangeToText } from "./clipboard";
import styles from "./ResultsTable.module.css";
import { CellLink } from "./links";
import { arrangement, colorOf, type View, viewOf, writerFor } from "./looks";
import {
  gapsText,
  limitNote,
  headingOf,
  isNumeric,
  isRightAligned,
  type ResultColumn,
  type ResultSet,
  type Value,
} from "./resultSet";
import { nextSort, type TableSort } from "./sorting";

const rowHeight = 28;
const headerHeight = 30;
const minColumnWidth = 48;
const headerRow = -1;
/** Longer values are cut in the grid and shown whole in the detail view. */
const maxCellText = 300;

/** A cell, or a column heading if the row is `headerRow`. */
interface Position {
  row: number;
  column: number;
}

interface ResultsTableProps {
  result: ResultSet;
  /** Names the table for screen readers. */
  label: string;
  /** Without the numbers of the rows and without a ground of its own, for a card. */
  bare?: boolean;
  /** Which columns it shows, and how. */
  settings?: readonly TableColumn[] | undefined;
  /** Keeps a width as a setting, and returns whether it did. Without it, a width that somebody chose lasts as long as the table. */
  onWidth?: ((column: ResultColumn, width: number) => boolean) | undefined;
  /** Sorts the question itself, so that the database looks at every row. Absent where that is not simple. */
  onSort?: ((column: ResultColumn, descending: boolean) => void) | undefined;
  /** Whether the database can sort by a column. Every one is, unless this says no. */
  canSort?: ((column: ResultColumn) => boolean) | undefined;
}

/**
 * What was selected. "all" keeps its meaning while rows arrive, and when a selection
 * of whole rows is extended.
 */
interface Selection {
  rows: readonly [from: number, to: number] | "all";
  columns: readonly [from: number, to: number] | "all";
}

/** The selected cells, or undefined if some of them no longer exist. */
function rangeOf({ rows, columns }: Selection, rowCount: number, columnCount: number): CellRange | undefined {
  const [top, bottom] = rows === "all" ? [0, rowCount - 1] : [Math.min(...rows), Math.max(...rows)];
  const [left, right] = columns === "all" ? [0, columnCount - 1] : [Math.min(...columns), Math.max(...columns)];
  return rowCount === 0 || bottom >= rowCount ? undefined : { top, bottom, left, right };
}

const clamp = (value: number, min: number, max: number) => Math.min(Math.max(value, min), max);
const count = (n: number, noun: string) => `${n.toLocaleString("en")} ${noun}${n === 1 ? "" : "s"}`;

/** Wide enough for the longest text among the first rows. */
function fittingWidth(
  result: ResultSet,
  column: number,
  write: (text: string) => string,
  sample: number,
  maxWidth: number,
): number {
  const { name = "", title, type = "" } = result.columns[column] ?? {};
  let longest = Math.max((title ?? name).length * 1.05, 4);
  for (let row = 0; row < Math.min(sample, result.rowCount); row++) {
    const value = result.value(row, column);
    // A long text is as wide as a column can be, whatever is made of it.
    longest = Math.max(longest, (value === null || value.length > maxCellText ? value : write(value))?.length ?? 0);
  }
  const commas = isNumeric(type) ? 1 : 0;
  return clamp(Math.ceil((longest + commas) * 7.2) + 26, 64, maxWidth);
}

/** Keeps the active cell in the page while it is scrolled away, and with it the focus. */
function including(index: number) {
  return (range: Range) => {
    const visible = defaultRangeExtractor(range);
    if (index < 0 || index >= range.count || visible.includes(index)) {
      return visible;
    }
    return [...visible, index].sort((a, b) => a - b);
  };
}

/**
 * A query result as a grid. Only the cells in view are in the page, so results
 * with many rows or columns stay fast. It fills the height of its container.
 *
 * It is made of `div`s with grid roles because a `table` loses its semantics
 * once its rows are positioned. The aria-*index attributes tell screen readers
 * where the cells in the page belong.
 *
 * The snapshots of one ResultBuilder share their columns, so the position and the
 * widths survive while rows arrive. Other columns are another result: it starts anew.
 */
export function ResultsTable({
  result,
  label,
  bare = false,
  settings = noSettings,
  onWidth,
  onSort,
  canSort = () => true,
}: ResultsTableProps) {
  const [shown, setShown] = useState({ columns: result.columns, key: 0 });
  if (shown.columns !== result.columns) {
    setShown({ columns: result.columns, key: shown.key + 1 });
  }
  // Only on this screen. A refresh keeps it, and another result does not.
  const [chosen, setChosen] = useState<TableSort & ResultColumn>();
  const present = chosen && result.columns[chosen.column];
  const sort = present?.name === chosen?.name && present?.type === chosen?.type ? chosen : undefined;
  const memory = use(ShownContext);
  useEffect(() => {
    memory?.keep({ sort });
  }, [memory, sort]);
  const arranged = useMemo(() => arrangement(result.columns, settings), [result.columns, settings]);
  // While rows arrive, each batch would move those that somebody reads.
  const view = useMemo(
    () => viewOf(result, arranged, result.partial === true ? undefined : sort),
    [result, arranged, sort],
  );
  if (view.columns.length === 0 && result.columns.length > 0) {
    return (
      <EmptyState title="Every column is hidden">
        The settings of this table hide all that the query returns.
      </EmptyState>
    );
  }
  return (
    <ErrorBoundary title="The table cannot be shown" resetKey={result}>
      <Grid
        key={shown.key}
        result={view}
        label={label}
        bare={bare}
        sort={sort}
        onWidth={onWidth}
        onHeading={(column) => {
          const next = nextSort(sort, column);
          const described = result.columns[column];
          setChosen(next && described && { ...described, ...next });
        }}
        onKeep={
          sort === undefined || onSort === undefined || !canSort(sort)
            ? undefined
            : () => {
                setChosen(undefined);
                onSort(sort, sort.descending);
              }
        }
      />
    </ErrorBoundary>
  );
}

const noSettings: readonly TableColumn[] = [];

interface GridProps extends Omit<ResultsTableProps, "settings" | "onSort" | "canSort"> {
  result: View;
  /** Its column is that of the result, and not of the table, here and below. */
  sort: TableSort | undefined;
  /** Called when a heading was pressed. */
  onHeading: (column: number) => void;
  /** Lets the database sort in the same way. */
  onKeep: (() => void) | undefined;
}

function Grid({ result, label, bare = false, sort, onHeading, onKeep, onWidth }: GridProps) {
  const { columns, rowCount, placed } = result;
  const id = useId();
  const handler = use(PartContext);
  /** What a cell stands for: its row, whose groups are in other columns. While rows arrive, nobody knows what is missing. */
  const partOf = ({ row, column }: Position): ChartPart => ({
    result: result.source,
    rows: [row],
    places: [],
    column: placeOf(column),
  });
  const deeper = result.partial === true ? undefined : handler;
  /** Where a press began, because one that selects several cells is no click. */
  const pressed = useRef<Position>(undefined);
  const goDeeper = (cell: Position, at?: ScreenPoint) => {
    const element = document.getElementById(`${id}-${String(cell.row)}-${String(cell.column)}`);
    deeper?.choose(partOf(cell), at ?? (element === null ? { x: 0, y: 0 } : pointBelow(element)));
  };
  const scroller = useRef<HTMLDivElement>(null);
  const fit = () => {
    const writers = columns.map((column, index) => writerFor(column, placed[index]?.settings, true));
    return {
      toRows: rowCount > 0,
      columns,
      writers,
      widths: writers.map((write, column) => fittingWidth(result, column, write, 100, 360)),
    };
  };
  const [fitted, setFitted] = useState(fit);
  if ((!fitted.toRows && rowCount > 0) || fitted.columns !== columns) {
    // The columns were shown before the first rows arrived, or have other settings now.
    setFitted(fit);
  }
  /** By the place of the column in the result, because it can move. */
  const [resized, setResized] = useState<ReadonlyMap<number, number>>(new Map());
  const placeOf = (column: number) => placed[column]?.position ?? -1;
  const chosenWidth = (column: number) => {
    const [saved, own] = [placed[column]?.settings?.width ?? undefined, resized.get(placeOf(column))];
    return onWidth === undefined ? (own ?? saved) : (saved ?? own);
  };
  // Few columns share what is left of the width, so that they do not stand together at one side.
  const [room, setRoom] = useState(0);
  useLayoutEffect(() => {
    const element = scroller.current;
    if (element === null) {
      return;
    }
    const observer = new ResizeObserver(() => {
      setRoom(element.clientWidth);
    });
    observer.observe(element);
    return () => {
      observer.disconnect();
    };
  }, []);
  /** The number of the first column that has values, for screen readers. */
  const firstColumn = bare ? 1 : 2;
  const gutterWidth = bare ? 0 : Math.max(String(rowCount).length * 7 + 20, 40);
  // Not too far apart, or a line is hard to follow.
  const [fixed, flexible] = fitted.widths.reduce(
    ([set, free], width, column) => {
      const saved = placed[column]?.settings?.width ?? undefined;
      return saved === undefined ? [set, free + width] : [set + saved, free];
    },
    [0, 0],
  );
  const stretch = Math.min(Math.max((room - gutterWidth - fixed) / Math.max(flexible, 1), 1), 2.2);
  const widths = columns.map(
    (_, column) => chosenWidth(column) ?? Math.floor((fitted.widths[column] ?? 120) * stretch),
  );
  const widthOf = (column: number) => widths[column] ?? 120;
  const allWidths = widths.join(" ");

  const [position, setActive] = useState<Position>({ row: rowCount > 0 ? 0 : headerRow, column: 0 });
  const [anchorPosition, setAnchor] = useState<Position>({ row: 0, column: 0 });
  const [intent, setIntent] = useState<Selection>();
  const [detail, setDetail] = useState<Position>();
  const [notice, setNotice] = useState("");
  /** Whether it asks before other rows come. */
  const [asking, setAsking] = useState(false);
  const isLimited = result.limited === true && result.singleRow !== true && !result.truncated;
  const limit = limitNote(result, "table");
  // Until someone uses the table, nothing in it looks selected.
  const [used, setUsed] = useState(false);
  const focusActive = useRef(false);
  const hasFocus = useRef(false);

  // A newer view of the same result can have fewer rows, and other settings fewer columns.
  const lastColumn = Math.max(columns.length - 1, 0);
  const active = { row: Math.min(position.row, rowCount - 1), column: Math.min(position.column, lastColumn) };
  const anchor = {
    row: clamp(anchorPosition.row, 0, Math.max(rowCount - 1, 0)),
    column: Math.min(anchorPosition.column, lastColumn),
  };
  const selection = intent && rangeOf(intent, rowCount, columns.length);
  const setSelection = (next: Selection | undefined) => {
    setIntent(next);
    setNotice("");
  };

  // The React Compiler, which this rule prepares for, is not in use.
  // oxlint-disable-next-line react/incompatible-library
  const rows = useVirtualizer({
    count: rowCount,
    getScrollElement: () => scroller.current,
    estimateSize: () => rowHeight,
    paddingStart: headerHeight,
    scrollPaddingStart: headerHeight,
    overscan: 8,
    rangeExtractor: including(active.row),
  });
  const cells = useVirtualizer({
    count: columns.length,
    horizontal: true,
    getScrollElement: () => scroller.current,
    estimateSize: widthOf,
    paddingStart: gutterWidth,
    scrollPaddingStart: gutterWidth,
    overscan: 2,
    rangeExtractor: including(active.column),
  });

  // The virtualizer keeps the sizes it has seen until it is told to look again.
  useLayoutEffect(() => {
    cells.measure();
  }, [cells, allWidths]);

  useLayoutEffect(() => {
    if (focusActive.current) {
      focusActive.current = false;
      document
        .getElementById(`${id}-${String(position.row)}-${String(position.column)}`)
        ?.focus({ preventScroll: true });
    }
  }, [id, position]);

  // The browser drops the focus without an event when the focused row disappears.
  useLayoutEffect(() => {
    if (hasFocus.current && document.activeElement === document.body) {
      document.getElementById(`${id}-${String(active.row)}-${String(active.column)}`)?.focus({ preventScroll: true });
    }
  }, [id, active.row, active.column]);

  function moveTo(target: Position, extend: boolean, wholeRows = false) {
    const next = {
      row: clamp(target.row, extend ? 0 : headerRow, rowCount - 1),
      column: clamp(target.column, 0, columns.length - 1),
    };
    if (extend) {
      setSelection({
        rows: [anchor.row, next.row],
        columns: wholeRows ? "all" : [anchor.column, next.column],
      });
    } else {
      setAnchor({ row: Math.max(next.row, 0), column: next.column });
      setSelection(undefined);
    }
    focusActive.current = true;
    setActive(next);
    if (next.row !== headerRow) {
      rows.scrollToIndex(next.row);
    }
    cells.scrollToIndex(next.column);
  }

  function selectColumn(column: number, extend: boolean) {
    const from = extend ? anchor.column : column;
    focusActive.current = true;
    setActive({ row: headerRow, column });
    setAnchor({ row: 0, column: from });
    setSelection({ rows: "all", columns: [from, column] });
  }

  function sortBy(column: number) {
    focusActive.current = true;
    setActive({ row: headerRow, column });
    setAnchor({ row: 0, column });
    // The cells that were selected are at other places now.
    setSelection(undefined);
    onHeading(placeOf(column));
  }

  function selectRow(row: number, extend: boolean) {
    const from = extend ? anchor.row : row;
    focusActive.current = true;
    setActive({ row, column: 0 });
    setAnchor({ row: from, column: 0 });
    setSelection({ rows: [from, row], columns: "all" });
  }

  function resize(column: number, width: number) {
    const next = clamp(Math.round(width), minColumnWidth, 1200);
    const described = columns[column];
    if (described === undefined || onWidth?.(described, next) !== true) {
      setResized(new Map(resized).set(placeOf(column), next));
    }
  }

  const selected: CellRange | undefined =
    selection ??
    (active.row === headerRow || !used
      ? undefined
      : { top: active.row, bottom: active.row, left: active.column, right: active.column });

  function copy() {
    if (selected === undefined) {
      return;
    }
    const size = (selected.bottom - selected.top + 1) * (selected.right - selected.left + 1);
    copyText(rangeToText(result, selected)).then(
      () => {
        setNotice(`Copied ${count(size, "cell")}`);
      },
      () => {
        setNotice("The browser did not allow copying");
      },
    );
  }

  function onKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const { row, column } = active;
    const extend = event.shiftKey && row !== headerRow;
    const command = event.ctrlKey || event.metaKey;
    const wholeRows = intent?.columns === "all";
    const page = Math.max(Math.floor((event.currentTarget.clientHeight - headerHeight) / rowHeight) - 1, 1);

    if (event.altKey) {
      if (row === headerRow && (event.key === "ArrowLeft" || event.key === "ArrowRight")) {
        event.preventDefault();
        resize(column, widthOf(column) + (event.key === "ArrowRight" ? 16 : -16));
      }
      return;
    }
    switch (event.key) {
      case "ArrowUp":
        moveTo({ row: command ? 0 : row - 1, column }, extend, wholeRows);
        break;
      case "ArrowDown":
        moveTo({ row: command ? rowCount - 1 : row + 1, column }, extend, wholeRows);
        break;
      case "ArrowLeft":
        moveTo({ row, column: command ? 0 : column - 1 }, extend, wholeRows);
        break;
      case "ArrowRight":
        moveTo({ row, column: command ? columns.length - 1 : column + 1 }, extend, wholeRows);
        break;
      case "PageUp":
        moveTo({ row: Math.max(row - page, 0), column }, extend, wholeRows);
        break;
      case "PageDown":
        moveTo({ row: row + page, column }, extend, wholeRows);
        break;
      case "Home":
        moveTo({ row: command ? 0 : row, column: 0 }, extend, wholeRows);
        break;
      case "End":
        moveTo({ row: command ? rowCount - 1 : row, column: columns.length - 1 }, extend, wholeRows);
        break;
      case "Enter":
      case " ":
        if (row === headerRow && event.key === "Enter" && !event.shiftKey) {
          sortBy(column);
        } else if (row === headerRow) {
          selectColumn(column, event.shiftKey);
        } else if (deeper?.isChosen === true && event.key === "Enter" && result.link(row, column) === undefined) {
          goDeeper(active);
        } else {
          setDetail(active);
        }
        break;
      case "Escape":
        // Also one that is not shown, because its rows are missing for now.
        if (intent === undefined) {
          return;
        }
        setSelection(undefined);
        break;
      case "a":
      case "A":
        if (!command || rowCount === 0) {
          return;
        }
        setSelection({ rows: "all", columns: "all" });
        break;
      case "c":
      case "C":
        if (!command) {
          return;
        }
        copy();
        break;
      default:
        return;
    }
    event.preventDefault();
  }

  function positionOf(event: SyntheticEvent): Position | undefined {
    const cell = (event.target as Element).closest<HTMLElement>("[data-row]");
    return cell === null ? undefined : { row: Number(cell.dataset.row), column: Number(cell.dataset.column) };
  }

  function onMouseDown(event: MouseEvent) {
    const target = positionOf(event);
    pressed.current = event.shiftKey ? undefined : target;
    if (target === undefined || event.button !== 0) {
      return;
    }
    if (target.row === headerRow) {
      // Without Shift, the click sorts.
      if (event.shiftKey) {
        event.preventDefault();
        selectColumn(target.column, true);
      }
    } else if (target.column < 0) {
      // The number cannot hold the focus, and pressing it would take it from the grid.
      event.preventDefault();
      selectRow(target.row, event.shiftKey);
    } else {
      moveTo(target, event.shiftKey);
    }
  }

  function onMouseMove(event: MouseEvent) {
    const target = event.buttons === 1 ? positionOf(event) : undefined;
    if (
      target !== undefined &&
      target.row !== headerRow &&
      target.column >= 0 &&
      active.row !== headerRow &&
      (target.row !== active.row || target.column !== active.column)
    ) {
      moveTo(target, true);
    }
  }

  const activeLink = active.row === headerRow ? undefined : result.link(active.row, active.column);
  const visibleColumns = cells.getVirtualItems();
  const width = cells.getTotalSize();
  const isSelected = (row: number, column: number) =>
    selected !== undefined &&
    row >= selected.top &&
    row <= selected.bottom &&
    column >= selected.left &&
    column <= selected.right;

  return (
    <div className={cx(styles.frame, bare && styles.bare)}>
      <div
        ref={scroller}
        role="grid"
        aria-label={label}
        aria-describedby={`${id}-help`}
        aria-rowcount={rowCount + 1}
        aria-colcount={columns.length + firstColumn - 1}
        aria-multiselectable="true"
        className={styles.scroller}
        onFocus={(event) => {
          hasFocus.current = true;
          setUsed(true);
          // Differs after rows disappeared. It must not go back when they return.
          const target = positionOf(event);
          if (target !== undefined && (target.row !== position.row || target.column !== position.column)) {
            setActive(target);
          }
        }}
        onBlur={(event) => {
          // Another window can take the focus, and the cell gets it back afterwards.
          hasFocus.current = event.currentTarget.contains(document.activeElement);
        }}
        onKeyDown={onKeyDown}
        onMouseDown={onMouseDown}
        onMouseMove={onMouseMove}
        onClick={(event) => {
          const target = positionOf(event);
          if (target?.row === headerRow && !event.shiftKey) {
            sortBy(target.column);
          } else if (event.shiftKey) {
            event.preventDefault(); // It selects cells, and must not open their links.
          } else if (
            deeper?.isChosen === true &&
            target !== undefined &&
            target.column >= 0 &&
            target.row === pressed.current?.row &&
            target.column === pressed.current.column &&
            result.link(target.row, target.column) === undefined
          ) {
            goDeeper(target, { x: event.clientX, y: event.clientY });
          }
        }}
        onDoubleClick={(event) => {
          const target = positionOf(event);
          if (target !== undefined && target.row !== headerRow && target.column >= 0) {
            setDetail(target);
          }
        }}
      >
        <div role="rowgroup" className={styles.header} style={{ width, height: headerHeight }}>
          <div role="row" aria-rowindex={1}>
            {!bare && (
              <div role="columnheader" aria-colindex={1} className={styles.corner} style={{ width: gutterWidth }}>
                <span className="visually-hidden">Row</span>
              </div>
            )}
            {visibleColumns.map(({ index, start, size }) => {
              const column = columns[index];
              return (
                column && (
                  <HeaderCell
                    key={index}
                    id={`${id}-${String(headerRow)}-${String(index)}`}
                    column={column}
                    index={index}
                    position={index + firstColumn}
                    start={start}
                    width={size}
                    tabStop={active.row === headerRow && active.column === index}
                    marked={used}
                    sorted={
                      sort?.column === placeOf(index) ? (sort.descending ? "descending" : "ascending") : undefined
                    }
                    onResize={(next) => {
                      resize(index, next);
                    }}
                    onFit={() => {
                      resize(index, fittingWidth(result, index, fitted.writers[index] ?? ((text) => text), 1000, 800));
                    }}
                  />
                )
              );
            })}
          </div>
        </div>
        <div role="rowgroup" style={{ width, height: rows.getTotalSize() - headerHeight }}>
          {rows.getVirtualItems().map(({ index: row, start }) => (
            <div
              key={row}
              role="row"
              aria-rowindex={row + 2}
              className={styles.row}
              style={{ width, height: rowHeight, top: start }}
            >
              {!bare && (
                <div
                  role="rowheader"
                  aria-colindex={1}
                  data-row={row}
                  data-column={-1}
                  className={styles.gutter}
                  style={{ width: gutterWidth }}
                >
                  {row + 1}
                </div>
              )}
              {visibleColumns.map(({ index: column, start: left, size }) => {
                const type = columns[column]?.type ?? "";
                const isActive = active.row === row && active.column === column;
                const value = result.value(row, column);
                const address = result.link(row, column);
                return (
                  <div
                    key={column}
                    id={`${id}-${String(row)}-${String(column)}`}
                    role="gridcell"
                    aria-colindex={column + firstColumn}
                    aria-selected={isSelected(row, column)}
                    tabIndex={isActive ? 0 : -1}
                    data-row={row}
                    data-column={column}
                    data-color={colorOf(placed[column]?.settings, { text: value, type })}
                    className={cx(styles.cell, isRightAligned(type) && styles.right, isActive && used && styles.active)}
                    style={{ left, width: size }}
                  >
                    {/* The keys of the grid lead to it too: it is also below the table. */}
                    {address === undefined ? (
                      <CellText value={value} write={fitted.writers[column]} />
                    ) : (
                      <CellLink address={address} className={styles.link} tabIndex={-1}>
                        <CellText value={value} write={fitted.writers[column]} />
                      </CellLink>
                    )}
                  </div>
                );
              })}
            </div>
          ))}
        </div>
      </div>
      {rowCount === 0 && <p className={styles.empty}>The query ran and returned no rows.</p>}
      <div className={styles.footer}>
        <span>
          {count(rowCount, "row")}, {count(columns.length, "column")}
        </span>
        {result.truncated && (
          <Badge tone="warning">
            {sort === undefined ? "Cut at the limit, more rows exist" : "Only these rows are sorted, more exist"}
          </Badge>
        )}
        {limit !== undefined &&
          sort === undefined &&
          (limit.isWarning ? <Badge tone="warning">{limit.text}</Badge> : <span>{limit.text}</span>)}
        {isLimited && sort !== undefined && (
          <Badge tone="warning">{`Only these ${count(rowCount, "row")} are sorted. A limit can have left out others`}</Badge>
        )}
        {sort !== undefined && result.partial === true && <span>Sorted once all rows are here</span>}
        {onKeep !== undefined && result.partial !== true && (
          <Button
            variant="quiet"
            onClick={() => {
              if (isLimited || result.truncated) {
                setAsking(true);
              } else {
                onKeep();
              }
            }}
          >
            {result.truncated ? "Sort all rows in the database" : "Keep this order in the question"}
          </Button>
        )}
        {result.hasGaps === true && <Badge tone="warning">{gapsText}</Badge>}
        <span role="status" className={styles.notice}>
          {notice !== "" ? notice : intent !== undefined && selection !== undefined && describe(intent, selection)}
        </span>
        {used && <code className={styles.type}>{columns[active.column]?.type}</code>}
        {/* They act on what is selected, so they come with it. */}
        {selected !== undefined && (
          <>
            {activeLink !== undefined && (
              <CellLink address={activeLink} className={styles.follow}>
                Open link
              </CellLink>
            )}
            {active.row !== headerRow && deeper !== undefined && (
              <Button
                variant="quiet"
                onClick={(event) => {
                  goDeeper(active, pointBelow(event.currentTarget));
                }}
              >
                {deeper.action}
              </Button>
            )}
            {active.row !== headerRow && (
              <Button
                variant="quiet"
                keys={deeper?.isChosen === true ? "Space" : "Enter"}
                onClick={() => {
                  setDetail(active);
                }}
              >
                Open cell
              </Button>
            )}
            <Button variant="quiet" keys="Mod+C" onClick={copy}>
              Copy
            </Button>
          </>
        )}
      </div>
      <p id={`${id}-help`} hidden>
        Use the arrow keys to move, with Shift to select. Enter opens a cell. On a column heading, Enter sorts by the
        column, Space selects it, and Alt with the left or right arrow changes its width.
      </p>
      {onKeep !== undefined && (
        <Dialog
          open={asking}
          title="Other rows can come"
          onClose={() => {
            setAsking(false);
          }}
          actions={
            <>
              <Button
                onClick={() => {
                  setAsking(false);
                }}
              >
                Cancel
              </Button>
              <Button
                variant="primary"
                onClick={() => {
                  setAsking(false);
                  onKeep();
                }}
              >
                Sort in the question
              </Button>
            </>
          }
        >
          <p>
            {result.truncated
              ? "The result ends at the limit of the connection"
              : `The question returns at most ${count(rowCount, "row")}`}
            , and the order decides which rows these are. With this one, the database can choose others than those that
            you see now. That also holds for dashboards, alerts and reports once you save the question.
          </p>
        </Dialog>
      )}
      {/* Outside the grid, which would otherwise react to keys pressed in it. */}
      {detail !== undefined && detail.row < rowCount && detail.column < columns.length && (
        <CellDetail
          result={result}
          {...detail}
          address={result.link(detail.row, detail.column)}
          action={deeper?.action}
          onAction={() => {
            // The menu would be below the dialog.
            const cell = detail;
            setDetail(undefined);
            window.requestAnimationFrame(() => {
              goDeeper(cell);
            });
          }}
          onClose={() => {
            setDetail(undefined);
          }}
        />
      )}
    </div>
  );
}

/** Without the number of rows if it grows while they arrive: each change is announced. */
function describe(intent: Selection, { top, bottom, left, right }: CellRange): string {
  if (intent.rows === "all") {
    return intent.columns === "all"
      ? "Selected the whole result"
      : `Selected ${count(right - left + 1, "whole column")}`;
  }
  return `Selected ${count(bottom - top + 1, "row")} by ${count(right - left + 1, "column")}`;
}

function CellText({ value, write = (text) => text }: { value: Value; write: ((text: string) => string) | undefined }) {
  if (value === null) {
    return (
      <span className={styles.null}>
        <span aria-hidden="true">NULL</span>
        <span className="visually-hidden">no value</span>
      </span>
    );
  }
  if (value === "") {
    return (
      <span className={styles.emptyText}>
        <span aria-hidden="true">&apos;&apos;</span>
        <span className="visually-hidden">empty text</span>
      </span>
    );
  }
  const text = write(value);
  const shown = (text.length > maxCellText ? `${text.slice(0, maxCellText)}…` : text).replace(/\r\n|\r|\n/g, "↵");
  if (text.trim() === "") {
    return (
      <span className={styles.emptyText}>
        <span aria-hidden="true">&apos;{shown}&apos;</span>
        <span className="visually-hidden">only spaces</span>
      </span>
    );
  }
  return shown;
}

interface HeaderCellProps {
  id: string;
  column: ResultColumn;
  index: number;
  /** Its number for screen readers, which count that of the rows. */
  position: number;
  start: number;
  width: number;
  /** Whether it is the active cell, which Tab leads to. */
  tabStop: boolean;
  /** Whether the active cell is shown as such. */
  marked: boolean;
  /** Whether the rows are sorted by it. */
  sorted: "ascending" | "descending" | undefined;
  onResize: (width: number) => void;
  onFit: () => void;
}

function HeaderCell({
  id,
  column,
  index,
  position,
  start,
  width,
  tabStop,
  marked,
  sorted: direction,
  onResize,
  onFit,
}: HeaderCellProps) {
  const drag = useRef<{ x: number; width: number }>(undefined);
  const { name, type } = column;
  const heading = headingOf(column);
  return (
    <div
      id={id}
      role="columnheader"
      aria-colindex={position}
      aria-sort={direction}
      tabIndex={tabStop ? 0 : -1}
      data-row={headerRow}
      data-column={index}
      title={`${name}\n${type}`}
      className={cx(styles.heading, isRightAligned(type) && styles.right, tabStop && marked && styles.active)}
      style={{ left: start, width }}
    >
      <span className={styles.name}>
        {direction !== undefined && <span aria-hidden="true">{direction === "ascending" ? "\u2191 " : "\u2193 "}</span>}
        {heading === "" ? `Column ${String(index + 1)}` : heading}
      </span>
      <span className="visually-hidden">{type}</span>
      {/* Alt and the arrow keys do the same. */}
      <span
        aria-hidden="true"
        data-testid={`resize-${String(index)}`}
        className={styles.handle}
        onMouseDown={(event) => {
          event.stopPropagation();
        }}
        onClick={(event) => {
          event.stopPropagation();
        }}
        onPointerDown={(event: PointerEvent<HTMLSpanElement>) => {
          event.currentTarget.setPointerCapture(event.pointerId);
          drag.current = { x: event.clientX, width };
        }}
        onPointerMove={(event) => {
          if (drag.current !== undefined) {
            onResize(drag.current.width + event.clientX - drag.current.x);
          }
        }}
        onLostPointerCapture={() => {
          drag.current = undefined;
        }}
        onDoubleClick={onFit}
      />
    </div>
  );
}
