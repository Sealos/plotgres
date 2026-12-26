import { lazy, memo, Suspense, use, useMemo } from "react";

import { Chart } from "../charts/Chart";
import type { ChartSpec } from "../charts/model";
import { PaperContext } from "../charts/paper";
import { PaperTable } from "../charts/PaperTable";
import type { TableColumn } from "../api/types";
import { arrangement, viewOf } from "../results/looks";
import { limitNote, type ResultSet } from "../results/resultSet";
import { Badge, LoadingState } from "../ui";
import styles from "./CardFrame.module.css";
import { Figures, isFigures } from "./Figures";

const ResultsTable = lazy(async () => ({ default: (await import("../results/ResultsTable")).ResultsTable }));

const noColumns: readonly TableColumn[] = [];

interface CardResultProps {
  result: ResultSet;
  spec: ChartSpec | undefined;
  /** The settings of the table, also of the one behind a chart. Visitors get none for a chart. */
  columns?: readonly TableColumn[] | undefined;
  title: string;
}

/** The settings come anew each time that the dashboard is loaded, most often the same ones. */
const isSame = (before: CardResultProps, now: CardResultProps) =>
  before.result === now.result && before.spec === now.spec && before.title === now.title &&
  (before.columns === now.columns || JSON.stringify(before.columns) === JSON.stringify(now.columns));

/**
 * The rows of a card: as a chart, as large numbers or as a table. Visitors with a public link see the same.
 * It is drawn again only for other rows or settings, and not for each answer of another card.
 */
export const CardResult = memo(function CardResult({ result, spec, columns = noColumns, title }: CardResultProps) {
  const arranged = useMemo(() => arrangement(result.columns, columns), [result.columns, columns]);
  const paper = use(PaperContext);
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
    // A row that was sorted to the top, such as the latest one, was chosen by the author.
    const limit = limitNote(result, "table");
    return limit?.isWarning !== true ? <Figures result={view} /> : (
      <div className={styles.figures}>
        <Figures result={view} />
        <p className={styles.limit}><Badge tone="warning">{limit.text}</Badge></p>
      </div>
    );
  }
  if (paper !== undefined) {
    return <PaperTable result={result} label={title} settings={columns} />;
  }
  return (
    <Suspense fallback={<LoadingState>Loading the table</LoadingState>}>
      <div className={styles.table}>
        <ResultsTable result={result} label={title} settings={columns} bare />
      </div>
    </Suspense>
  );
}, isSame);
