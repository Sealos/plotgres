import { use, useMemo } from "react";

import type { TableColumn } from "../api/types";
import { arrangement, colorOf, viewOf, writerFor } from "../results/looks";
import { gapsText, headingOf, isRightAligned, type ResultSet } from "../results/resultSet";
import { cx } from "../ui";
import { nullLabel } from "./format";
import { FixedColumns } from "./FixedColumns";
import { shortNames, textWidth } from "./names";
import { fixedTable, missingFrom, PaperContext, useFittingColumns } from "./paper";
import styles from "./Paper.module.css";
import { ShownContext } from "./shown";

const noSettings: readonly TableColumn[] = [];
/** In pixels, without the space around it. A wider value would leave no room for other columns, so it ends with dots. */
const mostCellWidth = 228;
/** About how wide a value is at most. The sheet decides with it which tables need its whole width. */
export const cellWidth = (text: string) => Math.min(textWidth(text), mostCellWidth) + 12;

/** A table for a sheet of paper: as many rows and columns as fit, and what is missing in words. */
export function PaperTable({ result, label, settings = noSettings }: { result: ResultSet; label: string; settings?: readonly TableColumn[] | undefined }) {
  const paper = use(PaperContext);
  const shown = use(ShownContext);
  const { view, isSorted } = useMemo(() => {
    const { sort } = shown?.read() ?? {};
    const present = sort && result.columns[sort.column];
    const own = present?.name === sort?.name && present?.type === sort?.type ? sort : undefined;
    return { view: viewOf(result, arrangement(result.columns, settings), own), isSorted: own !== undefined };
  }, [result, settings, shown]);
  const { columns, placed } = view;
  const { frame, shown: fitting, isCut, shares } = useFittingColumns(columns.length);
  const writers = columns.map((column, index) => writerFor(column, placed[index]?.settings, true));
  if (columns.length === 0 && result.columns.length > 0) {
    return <p className={styles.note}>Every column is hidden.</p>;
  }
  const rows = Math.min(paper?.rows ?? Infinity, view.rowCount);
  const missing = missingFrom({ rows, allRows: view.rowCount, more: view.truncated, columns: fitting, allColumns: columns.length, isCut });
  const cell = (row: number, column: number) => {
    const value = view.value(row, column);
    const text = value === null ? nullLabel : (writers[column]?.(value) ?? value).replace(/\s+/g, " ");
    const type = columns[column]?.type ?? "";
    return (
      <td key={column} data-color={colorOf(placed[column]?.settings, { text: value, type })} className={cx(isRightAligned(type) && styles.right, value === null && styles.null)}>
        {shortNames([text.slice(0, 200)], mostCellWidth)[0]}
      </td>
    );
  };
  const places = Array.from({ length: fitting }, (_, column) => column);
  return (
    <div ref={frame}>
      <table aria-label={label} className={styles.table} style={fixedTable(shares)}>
        <FixedColumns shares={shares} />
        <thead>
          <tr>
            {places.map((column) => {
              const described = columns[column];
              const heading = described === undefined ? "" : headingOf(described);
              return <th key={column} scope="col" data-fits className={cx(isRightAligned(described?.type ?? "") && styles.right)}>{heading === "" ? `Column ${String(column + 1)}` : heading}</th>;
            })}
          </tr>
        </thead>
        <tbody>
          {Array.from({ length: rows }, (_, row) => <tr key={row}>{places.map((column) => cell(row, column))}</tr>)}
        </tbody>
      </table>
      {view.rowCount === 0 && <p className={styles.note}>The query ran and returned no rows.</p>}
      {/* Otherwise the first ones would seem to be the largest of all. */}
      {isSorted && view.truncated && <p className={styles.note}>{`Only the first ${view.rowCount.toLocaleString("en")} rows of the query are sorted, and more exist.`}</p>}
      {isSorted && !view.truncated && result.limited === true && <p className={styles.note}>{`Only these ${view.rowCount.toLocaleString("en")} rows are sorted. A limit can have left out others.`}</p>}
      {missing !== "" && <p className={styles.note}>{missing}</p>}
      {result.hasGaps === true && <p className={styles.note}>{gapsText}.</p>}
    </div>
  );
}
