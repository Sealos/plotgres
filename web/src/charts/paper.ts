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
    const measure = () => { setWidth(element.current?.clientWidth); };
    if (isPaper) {
      measure();
    }
  }, [isPaper, element]);
  return width;
}

/** Variables for a size of letters, and for the same part of the paper: 703 pixels are the width of the sheet that was measured. */
export const paperSize = (pixels: number) => ({ "--size": `${pixels.toFixed(1)}px`, "--of-paper": `${((pixels / 703) * 97).toFixed(2)}vw` }) as CSSProperties;

/** More columns than this never fit on a sheet, so they are not even measured. */
export const mostPaperColumns = 24;

/** In percent: the width of a table in its frame, and that of each column in the table. */
export interface ColumnShares {
  table: number;
  columns: readonly number[];
}

/** The style of a table whose columns have shares. */
export const fixedTable = (shares: ColumnShares | undefined): CSSProperties | undefined =>
  shares && (shares.columns.length === 0 ? undefined : { tableLayout: "fixed", minWidth: 0, width: `${shares.table.toFixed(3)}%` });

/**
 * Finds out how many columns of a table fit into its frame. The headings of those that can go have `data-fits`, in their
 * order. Without a frame that has a width, all of them do. `isCut` is whether what has to stay is still too wide.
 * `shares` are the widths that were measured, in percent, for FixedColumns: otherwise the browser divides the table anew when it
 * prints, and a number that had room breaks into two lines.
 */
export function useFittingColumns(count: number) {
  const isPaper = use(PaperContext) !== undefined;
  const frame = useRef<HTMLDivElement>(null);
  const [{ shown, isCut, shares }, setFitting] = useState<{ shown: number; isCut: boolean; shares?: ColumnShares }>({ shown: Math.min(count, mostPaperColumns), isCut: false });
  useLayoutEffect(() => {
    const element = frame.current;
    const table = element?.querySelector("table");
    if (!isPaper || shares !== undefined || element == null || table == null) {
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
        shown, isCut: over > 1,
        shares: { table: Math.min((100 * width) / element.clientWidth, 100), columns: cells.map((cell) => (100 * cell.getBoundingClientRect().width) / width) },
      });
    }
  }, [isPaper, shown, shares]);
  return { frame, shown, isCut, shares };
}

const count = (n: number) => n.toLocaleString("en");

/** Says which rows and columns of a table are missing, or is an empty text. `more` is whether the result itself goes on. */
export function missingFrom({ rows, allRows, more = false, columns, allColumns, isCut = false }: { rows: number; allRows: number; more?: boolean; columns: number; allColumns: number; isCut?: boolean }): string {
  const ofRows = rows < allRows || more ? `the first ${count(rows)} of ${more ? "more than " : ""}${count(allRows)} rows` : "";
  const ofColumns = columns < allColumns ? `the first ${count(columns)} of ${count(allColumns)} columns` : "";
  const parts = [ofRows, ofColumns].filter((part) => part !== "");
  return [
    ...(parts.length === 0 ? [] : [`Only ${parts.join(" and ")} are here.`]),
    ...(isCut ? ["The table is wider than the paper, so its right side can be missing."] : []),
  ].join(" ");
}
