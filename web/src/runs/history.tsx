import type { ExecutionStatus, HistoryEntry } from "../api/types";
import type { Page } from "../app/PagedView";
import { TimeAgo } from "../app/TimeAgo";
import { Badge } from "../ui";
import { formatDuration } from "../workspace/execution";

export interface HistoryPage extends Page {
  executions: readonly HistoryEntry[];
}

export const statusNames: Record<ExecutionStatus, string> = {
  running: "Running",
  succeeded: "Succeeded",
  failed: "Failed",
  canceled: "Cancelled",
  timed_out: "Timed out",
  interrupted: "Interrupted",
};

export function StatusBadge({ status }: { status: ExecutionStatus }) {
  return (
    <Badge
      tone={status === "succeeded" ? "success" : status === "running" || status === "canceled" ? "neutral" : "danger"}
    >
      {statusNames[status]}
    </Badge>
  );
}

/** How a query went, as a row of short texts. */
export function RunFacts({ entry, explained }: { entry: HistoryEntry; explained: boolean }) {
  const { status, started_at, duration_ms, row_count, connection, question } = entry;
  return (
    <>
      <StatusBadge status={status} />
      {explained && <Badge>Plan</Badge>}
      <TimeAgo time={started_at} />
      {duration_ms !== null && <span>{formatDuration(duration_ms)}</span>}
      {row_count !== null && !explained && (
        <span>{`${row_count.toLocaleString("en")} ${row_count === 1 ? "row" : "rows"}`}</span>
      )}
      {connection !== null && <span>{connection.name}</span>}
      {question !== null && <span>{question.name}</span>}
    </>
  );
}
