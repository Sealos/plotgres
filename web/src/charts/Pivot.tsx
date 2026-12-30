import { memo, use, useMemo, useState } from "react";

import type { Value } from "../results/resultSet";
import { Button, cx } from "../ui";
import { FixedColumns } from "./FixedColumns";
import { nullLabel } from "./format";
import type { PivotTable } from "./model";
import { fixedTable, missingFrom, PaperContext, useFittingColumns } from "./paper";
import { PartContext, pointBelow } from "./part";
import styles from "./Pivot.module.css";
import { mostShade } from "./shades";

/** Rows that are in the page at first, and that each press of the button adds. */
const rowStep = 200;
/** Columns of numbers. More of them cannot be compared, and make the page slow. */
const mostColumns = 60;

/** A table with the values of one column across. It adds up what it shows, so it is only drawn again for another chart. */
export const Pivot = memo(function Pivot({ chart, label }: { chart: PivotTable; label: string }) {
  const {
    rows,
    columns,
    values: allValues,
    columnLabel,
    rowLabel,
    cell,
    partAt,
    shade,
    pale,
    beside,
    totals,
    format,
  } = chart;
  const handler = use(PartContext);
  const paper = use(PaperContext);
  // Without groups, the values themselves are the columns.
  const {
    frame,
    shown: fitting,
    isCut,
    shares,
  } = useFittingColumns(columnLabel === undefined ? allValues.length : columns.length);
  const values = paper !== undefined && columnLabel === undefined ? allValues.slice(0, fitting) : allValues;
  const [onScreen, setShownRows] = useState(rowStep);
  const shownRows = paper?.rows ?? onScreen;
  const mostShown = Math.min(
    Math.max(Math.floor(mostColumns / values.length), 1),
    paper === undefined || columnLabel === undefined ? Infinity : fitting,
  );
  const shownColumns = columns.slice(0, mostShown);
  const missingColumns = columns.length - shownColumns.length;
  const missingRows = rows.length - shownRows;

  const missing = missingFrom({
    rows: Math.min(shownRows, rows.length),
    allRows: rows.length,
    isCut,
    ...(columnLabel === undefined
      ? { columns: values.length, allColumns: allValues.length }
      : { columns: shownColumns.length, allColumns: columns.length }),
  });

  // The totals go through the whole result, so not again for each press of the button.
  const footer = useMemo(
    () =>
      totals && {
        columns: shownColumnsTotals(chart, mostShown, values.length),
        all: chart.values.slice(0, values.length).map((_, value) => totals.ofAll?.(value)),
      },
    [chart, totals, mostShown, values.length],
  );

  // One line of headings is enough if they would only repeat each other.
  const names = values.length > 1 || columnLabel === undefined;
  const lines = (columnLabel === undefined ? 0 : 1) + (names ? 1 : 0);
  const write = (value: Value | undefined) =>
    value === undefined ? null : value === null ? (
      <span className={styles.null}>{nullLabel}</span>
    ) : (
      (chart.write ?? format.number)(value)
    );
  const totalOfRow = totals?.ofRow !== undefined && columnLabel !== undefined;

  return (
    <div ref={frame} className={styles.frame} role="region" aria-label={`Table of ${label}`} tabIndex={0}>
      <table className={styles.table} style={fixedTable(shares)}>
        <FixedColumns shares={shares} />
        <thead>
          {columnLabel !== undefined && (
            <tr>
              <th scope="col" rowSpan={lines} className={cx(styles.corner, beside !== undefined && styles.short)}>
                {rowLabel}
                <span className={styles.across}>
                  {names ? "" : `${values[0] ?? ""} `}by {columnLabel}
                </span>
              </th>
              {beside !== undefined && (
                <th scope="col" rowSpan={lines}>
                  {beside.label}
                </th>
              )}
              {shownColumns.map(({ key, value, label: name }) => (
                <th
                  key={key}
                  scope={names ? "colgroup" : "col"}
                  colSpan={values.length}
                  title={name}
                  data-fits
                  className={cx(value === null && styles.null)}
                >
                  {name}
                </th>
              ))}
              {totalOfRow && (
                <th scope={names ? "colgroup" : "col"} colSpan={values.length} className={styles.total}>
                  {totals.label}
                </th>
              )}
            </tr>
          )}
          {names && (
            <tr className={cx(lines === 2 && styles.second)}>
              {columnLabel === undefined && (
                <th scope="col" className={styles.corner}>
                  {rowLabel}
                </th>
              )}
              {shownColumns.flatMap(({ key }) =>
                values.map((name, index) => (
                  <th
                    key={`${String(index)} ${key}`}
                    scope="col"
                    title={name}
                    data-fits={columnLabel === undefined || undefined}
                  >
                    {name}
                  </th>
                )),
              )}
              {totalOfRow &&
                values.map((name, index) => (
                  <th key={index} scope="col" title={name} className={styles.total}>
                    {name}
                  </th>
                ))}
            </tr>
          )}
        </thead>
        <tbody>
          {rows.slice(0, shownRows).map((row) => (
            <tr key={row.key}>
              <th scope="row" title={row.label} className={cx(row.value === null && styles.null)}>
                {row.label}
              </th>
              {beside !== undefined && <td className={styles.beside}>{beside.ofRow(row)}</td>}
              {shownColumns.flatMap((column) =>
                values.map((_, index) => {
                  const value = cell(row, column, index);
                  const shaded = shade?.(value, index, row, column);
                  const why = pale?.(row, column);
                  const part = handler && partAt(row, column, index);
                  return (
                    <td
                      key={`${String(index)} ${column.key}`}
                      className={cx(why !== undefined && styles.pale)}
                      title={why && `${why.charAt(0).toUpperCase()}${why.slice(1)}`}
                      style={
                        shaded && {
                          background: `color-mix(in srgb, var(--chart-${shaded.isBelow ? "8" : "1"}) ${String(Math.round(shaded.share * mostShade))}%, var(--chart-ground))`,
                        }
                      }
                    >
                      {handler === undefined || part === undefined ? (
                        write(value)
                      ) : (
                        <button
                          type="button"
                          className={styles.part}
                          aria-label={`${part.label ?? ""}: ${value == null ? nullLabel : format.number(value)}. ${handler.action}`}
                          onClick={(event) => {
                            handler.choose(part, pointBelow(event.currentTarget));
                          }}
                        >
                          {write(value)}
                        </button>
                      )}
                      {why !== undefined && <span className="visually-hidden">, {why}</span>}
                    </td>
                  );
                }),
              )}
              {totalOfRow &&
                values.map((_, index) => (
                  <td key={index} className={styles.total}>
                    {write(totals.ofRow?.(row, index))}
                  </td>
                ))}
            </tr>
          ))}
        </tbody>
        {totals !== undefined && footer !== undefined && (
          <tfoot>
            <tr>
              <th scope="row">{totals.label}</th>
              {beside !== undefined && <td>{beside.total}</td>}
              {footer.columns.map((value, index) => (
                <td key={index}>{write(value)}</td>
              ))}
              {totalOfRow &&
                footer.all.map((value, index) => (
                  <td key={index} className={styles.total}>
                    {write(value)}
                  </td>
                ))}
            </tr>
          </tfoot>
        )}
      </table>
      {paper !== undefined
        ? missing !== "" && (
            <p className={styles.more}>
              {missing}
              {totals?.ofRow !== undefined &&
                (missingRows > 0 || missingColumns > 0) &&
                " The totals include everything."}
            </p>
          )
        : (missingRows > 0 || missingColumns > 0) && (
            <div className={styles.more}>
              {missingRows > 0 && (
                <>
                  <span>
                    Showing {shownRows.toLocaleString("en")} of {rows.length.toLocaleString("en")} rows.
                  </span>
                  <Button
                    variant="quiet"
                    onClick={() => {
                      setShownRows(shownRows + rowStep);
                    }}
                  >
                    Show more rows
                  </Button>
                </>
              )}
              {missingColumns > 0 && (
                <span>
                  Showing the first {shownColumns.length.toLocaleString("en")} of {columns.length.toLocaleString("en")}{" "}
                  columns.
                </span>
              )}
              {totals?.ofRow !== undefined && <span>The totals include everything.</span>}
            </div>
          )}
    </div>
  );
});

const shownColumnsTotals = (
  { columns, values, totals }: PivotTable,
  most: number,
  mostValues: number,
): (Value | undefined)[] =>
  columns
    .slice(0, most)
    .flatMap((column) => values.slice(0, mostValues).map((_, value) => totals?.ofColumn(column, value)));
