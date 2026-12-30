import { createContext, type CSSProperties, type RefObject, use, useLayoutEffect, useRef, useState } from "react";

/**
 * Set where a card is drawn a second time, for a sheet of paper or for a picture. Nobody can press, point or scroll there. So
 * charts leave out their buttons, and say in words what does not fit.
 */
export interface Paper {
  kind: "paper" | "picture";
  /** The height of a drawing in pixels. Names, notes and lists around it take what they need. */
  height: number;
  /** How many rows a table shows at most. */
  rows: number;
}

export const PaperContext = createContext<Paper | undefined>(undefined);

/** Put on an element while something in it is not drawn yet. Whoever prints waits until there is none. */
export const waitingMark = { "data-waiting": "" } as const;

/** The width of an element on paper, and undefined on the screen. Not every browser knows the units of containers when it prints. */
export function usePaperWidth(element: RefObject<HTMLElement | null>): number | undefined {
  const isPaper = use(PaperContext) !== undefined;
  const [width, setWidth] = useState<number>();
  useLayoutEffect(() => {
    const measure = () => {
      setWidth(element.current?.clientWidth);
    };
    if (isPaper) {
      measure();
    }
  }, [isPaper, element]);
  return width;
}

/** More columns than this never fit on a sheet, so they are not even measured. */
export const mostPaperColumns = 24;

/** How high a row with a single line is, in pixels: 1.83 em in Paper.module.css. */
export const paperLine = 22;

/** In percent: the width of a table in its frame, and that of each column in the table. */
export interface ColumnShares {
  table: number;
  columns: readonly number[];
}

/** The style of a table whose columns have shares. */
export const fixedTable = (shares: ColumnShares | undefined): CSSProperties | undefined =>
  shares &&
  (shares.columns.length === 0
    ? undefined
    : { tableLayout: "fixed", minWidth: 0, width: `${shares.table.toFixed(3)}%` });

/**
 * Finds out how many columns of a table fit into its frame. The headings of those that can go have `data-fits`, in their
 * order. Without a frame that has a width, all of them do. `isCut` is whether what has to stay is still too wide.
 * `shares` are the widths that were measured, in percent, for FixedColumns: otherwise the browser divides the table anew when it
 * prints, and a number that had room breaks into two lines. `rows` is how many of its rows are together no higher than `lines`
 * single ones: a long value takes several.
 */
export function useFittingColumns(count: number, lines = Infinity) {
  const isPaper = use(PaperContext) !== undefined;
  const frame = useRef<HTMLDivElement>(null);
  const [{ shown, isCut, shares, rows }, setFitting] = useState<{
    shown: number;
    isCut: boolean;
    shares?: ColumnShares;
    rows?: number;
  }>({ shown: Math.min(count, mostPaperColumns), isCut: false });
  useLayoutEffect(() => {
    const element = frame.current;
    const table = element?.querySelector("table");
    if (!isPaper || rows !== undefined || element == null || table == null) {
      return;
    }
    if (shares !== undefined) {
      // Only now, because a wider column needs fewer lines.
      const top = table.querySelector("tbody")?.getBoundingClientRect().top ?? 0;
      const fitting = [...table.querySelectorAll("tbody tr")].filter(
        (row) => row.getBoundingClientRect().bottom - top <= (lines + 0.5) * paperLine,
      ).length;
      setFitting({ shown, isCut, shares, rows: Math.max(fitting, 1) });
      return;
    }
    let over = table.offsetWidth - element.clientWidth;
    let fitting = shown;
    for (const heading of [...table.querySelectorAll<HTMLElement>("[data-fits]")].reverse()) {
      if (over <= 0 || fitting <= 1) {
        break;
      }
      over -= heading.offsetWidth;
      fitting -= 1;
    }
    const width = table.getBoundingClientRect().width;
    if (fitting !== shown) {
      setFitting({ shown: fitting, isCut: over > 1 });
    } else if (width > 0) {
      const cells = [...(table.querySelector("tbody tr")?.children ?? [])];
      setFitting({
        shown,
        isCut: over > 1,
        shares: {
          table: Math.min((100 * width) / element.clientWidth, 100),
          columns: cells.map((cell) => (100 * cell.getBoundingClientRect().width) / width),
        },
      });
    }
  }, [isPaper, shown, isCut, shares, rows, lines]);
  return { frame, shown, isCut, shares, rows: rows ?? lines };
}

const count = (n: number) => n.toLocaleString("en");

/** Says which rows and columns of a table are missing, or is an empty text. `more` is whether the result itself goes on. */
export function missingFrom({
  rows,
  allRows,
  more = false,
  columns,
  allColumns,
  isCut = false,
}: {
  rows: number;
  allRows: number;
  more?: boolean;
  columns: number;
  allColumns: number;
  isCut?: boolean;
}): string {
  const ofRows =
    rows < allRows || more ? `the first ${count(rows)} of ${more ? "more than " : ""}${count(allRows)} rows` : "";
  const ofColumns = columns < allColumns ? `the first ${count(columns)} of ${count(allColumns)} columns` : "";
  const parts = [ofRows, ofColumns].filter((part) => part !== "");
  return [
    ...(parts.length === 0 ? [] : [`Only ${parts.join(" and ")} are here.`]),
    ...(isCut ? ["The table is wider than the paper, so its values take several lines."] : []),
  ].join(" ");
}
