import type { ApiClient } from "../api/client";
import { isAborted } from "../api/errors";
import { toApiError } from "../api/failures";
import { ResultBuilder, type ResultColumn, type ResultSet, type Value } from "../results/resultSet";
import type { Execution, QueryError } from "../workspace/execution";

/** What to run: a route of the API that streams a result, and its body. */
export interface RunRequest {
  path: string;
  body: object;
}

export type Outcome = Extract<Execution, { state: "succeeded" | "failed" | "cancelled" }>;

/** What the server really ran for a saved question or a card. It can be newer than what the page knows. */
export interface Source {
  connection_id: string;
  question_version: number;
}

/** The lines of a result, see docs/api.md. */
type Line = readonly Value[] | Source | { columns: readonly ResultColumn[] } | LastLine;

interface LastLine {
  row_count: number;
  duration_ms: number;
  truncated: boolean;
  error?: {
    code: string;
    message: string;
    sqlstate?: string;
    detail?: string;
    hint?: string;
    position?: number;
    limit?: string;
    /** There only if the server log says more. */
    request_id?: string;
  };
}

const isRow = (line: Line): line is readonly Value[] => Array.isArray(line);

/** How often the rows that arrived so far are shown. Drawing each batch would slow down the rest. */
const progressInterval = 150;

function readError({ code, message, sqlstate, detail, hint, position, limit, request_id }: NonNullable<LastLine["error"]>): QueryError {
  return {
    code,
    message,
    ...(sqlstate === undefined ? {} : { sqlState: sqlstate }),
    ...(detail === undefined ? {} : { detail }),
    ...(hint === undefined ? {} : { hint }),
    ...(position === undefined ? {} : { position }),
    ...(limit === undefined ? {} : { limit }),
    ...(request_id === undefined ? {} : { requestId: request_id }),
  };
}

/**
 * Runs a query and collects its result. It never throws: how it ended is the outcome.
 * Cancelling closes the connection, which makes the server stop the query, whichever
 * instance of it runs the query.
 */
export async function run(
  api: ApiClient,
  { path, body }: RunRequest,
  signal: AbortSignal,
  { onSource, onProgress }: { onSource?: (source: Source) => void; onProgress?: (result: ResultSet) => void } = {},
): Promise<Outcome> {
  const startedAt = performance.now();
  let rows = new ResultBuilder([]);
  let shownAt = -Infinity;
  try {
    for await (const lines of api.stream<Line>(path, { method: "POST", body, signal })) {
      const arrived: (readonly Value[])[] = [];
      let last: LastLine | undefined;
      for (const line of lines) {
        if (isRow(line)) {
          arrived.push(line);
        } else if ("question_version" in line) {
          onSource?.(line);
        } else if ("columns" in line) {
          rows = new ResultBuilder(line.columns);
        } else {
          last = line;
        }
      }
      rows.append(arrived);
      if (last !== undefined) {
        const duration = last.duration_ms;
        if (last.error === undefined) {
          return { state: "succeeded", result: rows.snapshot(last.truncated), duration };
        }
        return last.error.code === "query_canceled"
          ? { state: "cancelled", duration }
          : { state: "failed", error: readError(last.error), duration };
      }
      if (onProgress !== undefined && performance.now() - shownAt >= progressInterval) {
        onProgress(rows.snapshot());
        shownAt = performance.now();
      }
    }
    return { state: "failed", error: { message: "The connection was lost before the result was complete. Run the query again." } };
  } catch (failure) {
    if (isAborted(failure, signal)) {
      return { state: "cancelled", duration: performance.now() - startedAt };
    }
    const { code, message, requestId } = toApiError(failure);
    return { state: "failed", error: { code, message, refusal: code, ...(requestId === undefined ? {} : { requestId }) } };
  }
}
