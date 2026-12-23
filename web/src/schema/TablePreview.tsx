import { lazy, Suspense, useEffect, useState } from "react";

import { useRun } from "../runs/useRun";
import { type CatalogTable, kindNames } from "../sql/catalog";
import { Button, Dialog, EmptyState, LoadingState } from "../ui";
import { type Execution, resultOf } from "../workspace/execution";
import { Answer } from "../workspace/QuestionWorkspace";
import styles from "./TablePreview.module.css";

const ResultsTable = lazy(async () => ({ default: (await import("../results/ResultsTable")).ResultsTable }));

interface Previewed {
  schema: string;
  table: CatalogTable;
}

/** The first rows of the tables of a connection, for the schema browser. Closing it stops the query. */
export function useTablePreview(connectionId: string | undefined) {
  const [shown, setShown] = useState<Previewed & { connectionId: string }>();
  return {
    onPreview: connectionId === undefined ? undefined : (schema: string, table: CatalogTable) => { setShown({ schema, table, connectionId }); },
    preview: (
      <Dialog open={shown !== undefined} wide loses={false} title={shown === undefined ? "Rows" : `Rows of ${shown.table.name}`} onClose={() => { setShown(undefined); }}>
        {shown !== undefined && <Rows {...shown} />}
      </Dialog>
    ),
  };
}

function Rows({ connectionId, schema, table: { name, kind } }: Previewed & { connectionId: string }) {
  const { answer: { execution }, start, cancel } = useRun();
  const ask = () => { void start({ path: `/api/connections/${connectionId}/preview`, body: { schema, table: name } }, { connectionId, query: `${schema}.${name}`, values: {} }); };
  // Once, when it opens. The table stays the same.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(ask, []);
  const running = execution.state === "running" || execution.state === "idle";
  const rowCount = resultOf(execution)?.rowCount;
  return (
    <div className={styles.preview}>
      <div className={styles.line}>
        <p role="status">{execution.state === "succeeded" ? factsOf(kindNames[kind], schema, rowCount) : `From the ${kindNames[kind]} ${schema}.${name}.`}</p>
        <Button onClick={running ? cancel : ask}>{running ? "Cancel" : "Read again"}</Button>
      </div>
      <div className={styles.rows}>
        {isUnfilled(kind, execution) ? (
          <EmptyState title="This view has no data yet">A materialized view keeps its rows. Somebody has to fill it with REFRESH MATERIALIZED VIEW in the database first.</EmptyState>
        ) : (
          <Answer
            execution={execution}
            draw={(result) => (
              <Suspense fallback={<LoadingState>Loading the table</LoadingState>}>
                <div className={styles.table}><ResultsTable result={result} label={`Rows of ${name}`} /></div>
              </Suspense>
            )}
          />
        )}
      </div>
    </div>
  );
}

const factsOf = (kind: string, schema: string, rows = 0) =>
  rows === 0 ? `This ${kind} in ${schema} has no rows that the connection can read.` : `${rows.toLocaleString("en")} ${rows === 1 ? "row" : "rows"} of this ${kind} in ${schema}, in no particular order.`;

/** PostgreSQL calls it object_not_in_prerequisite_state. */
const isUnfilled = (kind: CatalogTable["kind"], execution: Execution) =>
  kind === "materialized_view" && execution.state === "failed" && execution.error.sqlState === "55000";
