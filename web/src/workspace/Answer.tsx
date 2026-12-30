import { type ReactNode, useState } from "react";

import type { ResultSet } from "../results/resultSet";
import { EmptyState, ErrorState, LoadingState } from "../ui";
import styles from "./Answer.module.css";
import { type Execution, type QueryError, runningText } from "./execution";

/** The result, or what there is instead of one. */
export function Answer({
  execution,
  idle = <EmptyState title="No result yet">Run the query to see its rows here.</EmptyState>,
  errorAction,
  shape = "rows",
  keeps = () => false,
  draw,
}: {
  execution: Execution;
  idle?: ReactNode;
  errorAction?: ReactNode;
  /** Of its outline while it is awaited. */
  shape?: "rows" | "bars";
  /** Whether the earlier rows stay, dimmed, while the same place waits for new ones. */
  keeps?: (earlier: ResultSet) => boolean;
  draw: (result: ResultSet) => ReactNode;
}) {
  const [earlier, setEarlier] = useState<ResultSet>();
  const next = execution.state === "succeeded" ? execution.result : execution.state === "running" ? earlier : undefined;
  if (next !== earlier) {
    setEarlier(next);
  }
  switch (execution.state) {
    case "idle":
      return idle;
    case "running":
    case "succeeded": {
      const isEarlier = execution.result === undefined;
      const shown = execution.result ?? (earlier !== undefined && keeps(earlier) ? earlier : undefined);
      return shown === undefined ? (
        <LoadingState shape={shape} visible={execution.state === "running" && execution.waiting !== undefined}>
          {execution.state === "running" ? runningText(execution) : ""}
        </LoadingState>
      ) : (
        // The same element before and after, so that what was opened or switched off in it stays.
        <div className={styles.answer} data-earlier={isEarlier || undefined} inert={isEarlier}>
          {draw(shown)}
        </div>
      );
    }
    case "cancelled":
      return <EmptyState title="Cancelled">The query was stopped before it finished.</EmptyState>;
    case "failed":
      return <Failure error={execution.error} action={errorAction} />;
  }
}

function Failure({ error, action }: { error: QueryError; action: ReactNode }) {
  const { code, message, detail, hint, sqlState, requestId } = error;
  if (code === "view_not_filled") {
    // Nothing is wrong with the question.
    return (
      <EmptyState title="No data yet">
        {message}
        {detail !== undefined && <span className={styles.message}>{detail}</span>}
      </EmptyState>
    );
  }
  return (
    <ErrorState title="The query failed" action={action} requestId={requestId}>
      <span className={styles.message}>{message}</span>
      {detail !== undefined && <span className={styles.message}>{detail}</span>}
      {hint !== undefined && <span className={styles.message}>Hint: {hint}</span>}
      {sqlState !== undefined && <span className={styles.message}>PostgreSQL error {sqlState}</span>}
    </ErrorState>
  );
}
