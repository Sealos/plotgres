import type { ApiClient } from "../api/client";
import { isAborted } from "../api/errors";
import { toApiError } from "../api/failures";
import type { Question, TableColumn } from "../api/types";
import { ResultBuilder, type ResultColumn, type ResultSet, type Value } from "../results/resultSet";
import type { PeriodDays } from "../sql/periods";
import type { Execution, QueryError, Waiting } from "../workspace/execution";

/** What to run: a route of the API that streams a result, and its body. */
export interface RunRequest {
  path: string;
  body: object;
  /** Of a saved question whose text the page compares, and not its version: the version that has this text. */
  questionVersion?: number;
}

/** What the server says about an answer that was stored before. */
export interface StoredInfo {
  /** When its query ran. */
  at: string;
  /** A newer one should be there by now. */
  old: boolean;
  /** Why it is not, for people who may know. */
  problem?: string;
}

/**
 * Runs a saved question. With `stored`, the stored result of a scheduled one is enough. Without it, the
 * answer to its default values becomes the stored one.
 */
export const savedRun = (
  { id, scheduled }: Pick<Question, "id" | "scheduled">,
  values: object,
  { stored }: { stored: boolean },
): RunRequest => ({
  path: `/api/questions/${id}/run`,
  body: { values, ...(stored && scheduled === true ? { stored: true } : {}) },
});

/** Exports a saved question. If its rows on the screen were stored, those are what the file has. */
export const savedExport = (
  { id }: Pick<Question, "id">,
  values: object,
  shown: StoredInfo | undefined,
): RunRequest => ({
  path: `/api/questions/${id}/export`,
  body: { values, ...(shown === undefined ? {} : { stored: true }) },
});

export type FileFormat = "csv" | "xlsx";

/** The same export for a file of Excel, which looks as the table on the screen. A CSV file has every column as it is.
 * Links and colours are not in the file, and can be half written. */
export const exportAs = (
  { body, ...request }: RunRequest,
  format: FileFormat,
  columns: readonly TableColumn[],
): RunRequest => ({
  ...request,
  body:
    format === "csv"
      ? body
      : { ...body, format, columns: columns.map((column) => ({ ...column, link: null, colors: [] })) },
});

export type Outcome = Extract<Execution, { state: "succeeded" | "failed" | "cancelled" }>;

/** What the server really ran for a saved question or a card. It can be newer than what the page knows. */
export interface Source {
  connection_id: string;
  question_version: number;
  /** There if it did not run now. */
  stored?: StoredInfo;
  /** The days that its periods mean, by the name of the parameter. */
  periods?: Readonly<Record<string, PeriodDays>>;
}

/** The lines of a result, see docs/api.md. */
type Line = readonly Value[] | Source | StateLine | { columns: readonly ResultColumn[]; time_zone?: string } | LastLine;

/** Sent at each change, and again and again so that no proxy takes the connection for dead. */
interface StateLine {
  state: "waiting_for_own" | "waiting_for_others" | "running";
}

const waitingIn: Record<StateLine["state"], Waiting | undefined> = {
  waiting_for_own: "own",
  waiting_for_others: "others",
  running: undefined,
};

interface LastLine {
  row_count: number;
  duration_ms: number;
  truncated: boolean;
  has_gaps?: boolean;
  limited?: boolean;
  single_row?: boolean;
  unsorted?: boolean;
  error?: {
    code: string;
    message: string;
    sqlstate?: string;
    detail?: string;
    hint?: string;
    position?: number;
    /** There only if the server log says more. */
    request_id?: string;
  };
}

const isRow = (line: Line): line is readonly Value[] => Array.isArray(line);

/** How often the rows that arrived so far are shown. Drawing each batch would slow down the rest. */
const progressInterval = 150;

function readError({
  code,
  message,
  sqlstate,
  detail,
  hint,
  position,
  request_id,
}: NonNullable<LastLine["error"]>): QueryError {
  return {
    code,
    message,
    ...(sqlstate === undefined ? {} : { sqlState: sqlstate }),
    ...(detail === undefined ? {} : { detail }),
    ...(hint === undefined ? {} : { hint }),
    ...(position === undefined ? {} : { position }),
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
  {
    onSource,
    onState,
    onProgress,
  }: {
    onSource?: (source: Source) => void;
    /** What it waits for, or undefined once it runs. Also called when nothing changed. */
    onState?: (waiting: Waiting | undefined) => void;
    onProgress?: (result: ResultSet) => void;
  } = {},
): Promise<Outcome> {
  const startedAt = performance.now();
  let rows = new ResultBuilder([]);
  let hasColumns = false;
  let shownAt = -Infinity;
  let storedAt: number | undefined;
  try {
    for await (const lines of api.stream<Line>(path, { method: "POST", body, signal })) {
      const arrived: (readonly Value[])[] = [];
      let last: LastLine | undefined;
      for (const line of lines) {
        if (isRow(line)) {
          arrived.push(line);
        } else if ("question_version" in line) {
          storedAt = line.stored && Date.parse(line.stored.at);
          onSource?.(line);
        } else if ("state" in line) {
          onState?.(waitingIn[line.state]);
        } else if ("columns" in line) {
          rows = new ResultBuilder(line.columns, { timeZone: line.time_zone, askedAt: storedAt ?? Date.now() });
          hasColumns = true;
        } else {
          last = line;
        }
      }
      rows.append(arrived);
      if (last !== undefined) {
        const duration = last.duration_ms;
        if (last.error === undefined) {
          return {
            state: "succeeded",
            result: rows.snapshot(last.truncated, false, {
              hasGaps: last.has_gaps ?? false,
              limited: last.limited ?? false,
              singleRow: last.single_row ?? false,
              unsorted: last.unsorted ?? false,
            }),
            duration,
          };
        }
        return last.error.code === "query_canceled"
          ? { state: "cancelled", duration }
          : { state: "failed", error: readError(last.error), duration };
      }
      if (onProgress !== undefined && hasColumns && performance.now() - shownAt >= progressInterval) {
        onProgress(rows.snapshot(false, true));
        shownAt = performance.now();
      }
    }
    return {
      state: "failed",
      error: { message: "The connection was lost before the result was complete. Run the query again." },
    };
  } catch (failure) {
    if (isAborted(failure, signal)) {
      return { state: "cancelled", duration: performance.now() - startedAt };
    }
    const { code, message, requestId } = toApiError(failure);
    return {
      state: "failed",
      error: { code, message, refusal: code, ...(requestId === undefined ? {} : { requestId }) },
    };
  }
}
