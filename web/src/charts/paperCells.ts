import { type View, writerFor } from "../results/looks";
import { headingOf } from "../results/resultSet";
import { nullLabel } from "./format";
import { textWidth } from "./names";

/** As in the table on the screen. Paper cuts nothing else: a long value takes several lines. */
const maxCellText = 300;
/** The widest a value gets, in pixels, without the space around it. The same as in Paper.module.css. */
const widest = 228;
const around = 12;

/** What the cells of a table say on paper, and about how much room they need. The sheet asks for it before anything is drawn. */
export function paperCells(view: View) {
  const writers = view.columns.map((column, index) => writerFor(column, view.placed[index]?.settings, true));
  const text = (row: number, column: number) => {
    const value = view.value(row, column);
    const written = value === null ? nullLabel : (writers[column]?.(value) ?? value).replace(/\s+/g, " ");
    return written.length > maxCellText ? `${written.slice(0, maxCellText)}…` : written;
  };
  /** Whether it can need more than one line. */
  const isLong = (written: string) => textWidth(written) > widest;
  const some = (rows: number) => Array.from({ length: Math.min(view.rowCount, rows) }, (_, row) => row);
  const places = view.columns.map((_, column) => column);
  return {
    text,
    isLong,
    /** With all columns, by its first rows. */
    width: (rows: number) =>
      view.columns.reduce(
        (sum, column, index) =>
          sum +
          around +
          Math.min(
            Math.max(textWidth(headingOf(column)), ...some(rows).map((row) => textWidth(text(row, index)))),
            widest,
          ),
        0,
      ),
    lines: (rows: number) =>
      some(rows).reduce(
        (sum, row) => sum + Math.max(1, ...places.map((column) => Math.ceil(textWidth(text(row, column)) / widest))),
        0,
      ),
  };
}
