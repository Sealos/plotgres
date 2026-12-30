import { lazy, Suspense, useEffect, useState } from "react";

import type { ResultSet } from "../results/resultSet";
import { useRun } from "../runs/useRun";
import { type CatalogTable, kindNames } from "../sql/catalog";
import { Button, Dialog, EmptyState, LoadingState } from "../ui";
import type { Execution } from "../workspace/execution";
import { Answer } from "../workspace/Answer";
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
    onPreview:
      connectionId === undefined
        ? undefined
        : (schema: string, table: CatalogTable) => {
            setShown({ schema, table, connectionId });
          },
    preview: (
      <Dialog
        open={shown !== undefined}
        wide
        loses={false}
        title={shown === undefined ? "Rows" : `Rows of ${shown.table.name}`}
        onClose={() => {
          setShown(undefined);
        }}
      >
        {shown !== undefined && <Rows {...shown} />}
      </Dialog>
    ),
  };
}

function Rows({ connectionId, schema, table: { name, kind } }: Previewed & { connectionId: string }) {
  const {
    answer: { execution },
    start,
    cancel,
  } = useRun();
  const ask = () => {
    void start(
      { path: `/api/connections/${connectionId}/preview`, body: { schema, table: name } },
      { connectionId, query: `${schema}.${name}`, values: {} },
    );
  };
  // Once, when it opens. The table stays the same.
  // oxlint-disable-next-line react/exhaustive-deps
  useEffect(ask, []);
  const running = execution.state === "running" || execution.state === "idle";
  return (
    <div className={styles.preview}>
      <div className={styles.line}>
        {/* Not on the close button, whose tooltip would take the first Escape. */}
        <p role="status" tabIndex={-1} data-autofocus>
          {execution.state === "succeeded"
            ? factsOf(kindNames[kind], schema, execution.result)
            : `From the ${kindNames[kind]} ${schema}.${name}.`}
        </p>
        <Button onClick={running ? cancel : ask}>{running ? "Cancel" : "Refresh"}</Button>
      </div>
      <div className={styles.rows}>
        {isUnfilled(kind, execution) ? (
          <EmptyState title="This view has no data yet">
            A materialized view keeps its rows. Someone has to fill it with REFRESH MATERIALIZED VIEW in the database
            first.
          </EmptyState>
        ) : (
          <Answer
            execution={execution}
            draw={(result) => (
              <Suspense fallback={<LoadingState>Loading the table</LoadingState>}>
                <div className={styles.table}>
                  <ResultsTable result={result} label={`Rows of ${name}`} />
                </div>
              </Suspense>
            )}
          />
        )}
      </div>
    </div>
  );
}

function factsOf(kind: string, schema: string, { rowCount: rows, truncated }: ResultSet): string {
  if (rows === 0) {
    return truncated
      ? `The first row of this ${kind} in ${schema} is larger than the connection allows.`
      : `This ${kind} in ${schema} has no rows that the connection can read.`;
  }
  return `${rows.toLocaleString("en")} ${rows === 1 ? "row" : "rows"} of this ${kind} in ${schema}, in no particular order.${truncated ? " The limits of the connection allow no more." : ""}`;
}

const isUnfilled = (kind: CatalogTable["kind"], execution: Execution) =>
  kind === "materialized_view" && execution.state === "failed" && execution.error.code === "view_not_filled";
