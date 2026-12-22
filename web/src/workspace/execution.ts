import type { SqlProblem } from "../editor/SqlEditor";
import type { ResultSet } from "../results/resultSet";

/** What PostgreSQL or Plotgres said about a query that failed. */
export interface QueryError extends SqlProblem {
  detail?: string;
  hint?: string;
  /** The code of PostgreSQL, such as 42P01. */
  sqlState?: string;
  requestId?: string;
  /** What the API calls it, also after the query started. */
  code?: string;
  /** Of an answer that refused the query before it started. */
  refusal?: string;
  /** The limit that was reached if the query waited too long for others, see docs/api.md. */
  limit?: string;
}

/** The state of the last run. Durations are in milliseconds. */
export type Execution =
  | { state: "idle" }
  /** `startedAt` is a time of performance.now(). The rows that already arrived can be shown. */
  | { state: "running"; startedAt: number; result?: ResultSet; cancelling?: boolean }
  | { state: "succeeded"; result: ResultSet; duration: number }
  | { state: "failed"; error: QueryError; duration?: number }
  | { state: "cancelled"; duration?: number };

/** The rows that there are, also while more arrive. */
export const resultOf = (execution: Execution): ResultSet | undefined => ("result" in execution ? execution.result : undefined);

/** "0.31 s", "12.4 s" or "2 min 5 s". */
export function formatDuration(milliseconds: number): string {
  if (milliseconds < 5) {
    return "less than 0.01 s";
  }
  const seconds = milliseconds / 1000;
  if (seconds < 10) {
    return `${seconds.toFixed(2)} s`;
  }
  // Rounded first, so that 59.96 does not become "60.0 s".
  const tenths = Math.round(seconds * 10);
  if (tenths < 600) {
    return `${(tenths / 10).toFixed(1)} s`;
  }
  const whole = Math.round(seconds);
  return `${String(Math.floor(whole / 60))} min ${String(whole % 60)} s`;
}

export function rowsText({ rowCount, truncated }: ResultSet): string {
  const rows = `${rowCount.toLocaleString("en")} ${rowCount === 1 ? "row" : "rows"}`;
  return truncated ? `First ${rows}` : rows;
}
