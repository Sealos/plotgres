import { lazy, memo, Suspense } from "react";

import { Chart } from "../charts/Chart";
import type { ChartSpec } from "../charts/model";
import type { ResultSet } from "../results/resultSet";
import { LoadingState } from "../ui";
import styles from "./CardFrame.module.css";
import { Figures, isFigures } from "./Figures";

const ResultsTable = lazy(async () => ({ default: (await import("../results/ResultsTable")).ResultsTable }));

/**
 * The rows of a card: as a chart, as large numbers or as a table. Visitors with a public link see the same.
 * It is drawn again only for other rows, and not for each answer of another card.
 */
export const CardResult = memo(function CardResult({ result, spec, title }: { result: ResultSet; spec: ChartSpec | undefined; title: string }) {
  if (spec !== undefined) {
    return (
      <div className={styles.chart}>
        <Chart result={result} spec={spec} label={title} />
      </div>
    );
  }
  // The table has room to say that periods are missing.
  if (isFigures(result) && result.hasGaps !== true) {
    return <Figures result={result} />;
  }
  return (
    <Suspense fallback={<LoadingState>Loading the table</LoadingState>}>
      <div className={styles.table}>
        <ResultsTable result={result} label={title} bare />
      </div>
    </Suspense>
  );
});
