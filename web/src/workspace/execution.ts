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
}

/** For whose queries one waits that has no place yet: other ones of the same person, or also those of others. */
export type Waiting = "own" | "others";

export interface Running {
  state: "running";
  /** A time of performance.now(): when it began to run or, while it waits, to wait. */
  startedAt: number;
  waiting?: Waiting | undefined;
  /** The rows that already arrived. */
  result?: ResultSet;
  cancelling?: boolean;
}

/** The state of the last run. Durations are in milliseconds. */
export type Execution =
  | { state: "idle" }
  | Running
  | { state: "succeeded"; result: ResultSet; duration: number }
  | { state: "failed"; error: QueryError; duration?: number }
  | { state: "cancelled"; duration?: number };

/** The rows that there are, also while more arrive. */
export const resultOf = (execution: Execution): ResultSet | undefined =>
  "result" in execution ? execution.result : undefined;

/** What the server says that a query does now. The time starts again when it stops waiting. */
export const nowWaiting = (execution: Running, waiting: Waiting | undefined): Running => ({
  ...execution,
  waiting,
  startedAt: (execution.waiting === undefined) === (waiting === undefined) ? execution.startedAt : performance.now(),
});

export function runningText({ waiting }: Running): string {
  switch (waiting) {
    case "own":
      return "Waiting for your other queries";
    case "others":
      return "Waiting for a free place";
    case undefined:
      return "Running the query";
  }
}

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

/** `hasRowLimit` is whether only a row limit can have left out rows. An offset, which SQL can have, leaves out the first ones. */
export function rowsText({ rowCount, truncated, limited }: ResultSet, hasRowLimit = false): string {
  const rows = `${rowCount.toLocaleString("en")} ${rowCount === 1 ? "row" : "rows"}`;
  return truncated || (hasRowLimit && limited === true) ? `First ${rows}` : rows;
}

/** Said beside the number of rows if these are not all, or perhaps not all. */
export function missingRowsText({ truncated, limited, singleRow }: ResultSet, hasRowLimit = false): string | undefined {
  if (truncated) {
    return "Limit reached, more rows exist";
  }
  return limited !== true || singleRow === true
    ? undefined
    : `${hasRowLimit ? "Row limit reached" : "Limited by the question"}, more rows can exist`;
}
