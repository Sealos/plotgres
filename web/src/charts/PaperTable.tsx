import { use, useMemo } from "react";

import type { TableColumn } from "../api/types";
import { arrangement, colorOf, viewOf, writerFor } from "../results/looks";
import { gapsText, headingOf, isRightAligned, type ResultSet } from "../results/resultSet";
import { cx } from "../ui";
import { nullLabel } from "./format";
import { missingFrom, PaperContext, useFittingColumns } from "./paper";
import styles from "./Paper.module.css";
import { ShownContext } from "./shown";

const noSettings: readonly TableColumn[] = [];
/** A longer value is cut anyway. */
const maxCellText = 100;

/** A table for a sheet of paper: as many rows and columns as fit, and what is missing in words. */
export function PaperTable({ result, label, settings = noSettings }: { result: ResultSet; label: string; settings?: readonly TableColumn[] | undefined }) {
  const paper = use(PaperContext);
  const shown = use(ShownContext);
  const view = useMemo(() => {
    const { sort } = shown?.read() ?? {};
    const present = sort && result.columns[sort.column];
    return viewOf(result, arrangement(result.columns, settings), present?.name === sort?.name && present?.type === sort?.type ? sort : undefined);
  }, [result, settings, shown]);
  const { columns, placed } = view;
  const { frame, shown: fitting, isCut } = useFittingColumns(columns.length);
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
        {text.length > maxCellText ? `${text.slice(0, maxCellText)}…` : text}
      </td>
    );
  };
  const places = Array.from({ length: fitting }, (_, column) => column);
  return (
    <div ref={frame} className={styles.frame}>
      <table aria-label={label} className={styles.table}>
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
      {missing !== "" && <p className={styles.note}>{missing}</p>}
      {result.hasGaps === true && <p className={styles.note}>{gapsText}.</p>}
    </div>
  );
}
