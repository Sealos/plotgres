import { lazy, Suspense, useMemo } from "react";

import { Chart } from "../charts/Chart";
import type { ChartSpec } from "../charts/model";
import type { TableColumn } from "../api/types";
import { arrangement, viewOf } from "../results/looks";
import type { ResultSet } from "../results/resultSet";
import { LoadingState } from "../ui";
import styles from "./CardFrame.module.css";
import { Figures, isFigures } from "./Figures";

const ResultsTable = lazy(async () => ({ default: (await import("../results/ResultsTable")).ResultsTable }));

const noColumns: readonly TableColumn[] = [];

/** The rows of a card: as a chart, as large numbers or as a table. Visitors with a public link see the same. */
export function CardResult({ result, spec, columns = noColumns, title }: {
  result: ResultSet;
  spec: ChartSpec | undefined;
  /** The settings of the table, also of the one behind a chart. Visitors get none for a chart. */
  columns?: readonly TableColumn[] | undefined;
  title: string;
}) {
  const arranged = useMemo(() => arrangement(result.columns, columns), [result.columns, columns]);
  if (spec !== undefined) {
    return (
      <div className={styles.chart}>
        <Chart result={result} spec={spec} label={title} columns={columns} />
      </div>
    );
  }
  // The table has room to say that periods are missing.
  const view = viewOf(result, arranged);
  if (isFigures(view) && result.hasGaps !== true) {
    return <Figures result={view} />;
  }
  return (
    <Suspense fallback={<LoadingState>Loading the table</LoadingState>}>
      <div className={styles.table}>
        <ResultsTable result={result} label={title} settings={columns} bare />
      </div>
    </Suspense>
  );
}
