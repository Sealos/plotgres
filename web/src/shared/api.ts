import { onServer } from "../address";
import { ApiError, errorFromResponse, isAborted } from "../api/errors";
import { toApiError } from "../api/failures";
import { readLines } from "../api/ndjson";
import type { ClickValue, Place, Visualization } from "../api/types";
import type { ChartEvent } from "../charts/events";
import { readTiles, type Tiles } from "../charts/mapBackground";
import { type OnlyRow, ResultBuilder, type ResultColumn, type ResultSet, type Value } from "../results/resultSet";
import type { Choices, FoundChoices } from "../sql/choices";
import type { ParameterType } from "../sql/parameters";
import type { SentValue } from "../sql/several";
import type { Door } from "./door";

export interface SharedFilter {
  name: string;
  label: string;
  type: ParameterType;
  default_value: string | null;
  multiple?: boolean;
  default_values?: readonly string[];
  /** There if the link shows lists. */
  choices?: Choices;
  required: boolean;
  /** Whether every value but the default is refused, because it takes only those of a list that the link does not show. */
  fixed?: boolean;
}

export interface SharedCard extends Place {
  key: string;
  kind: "question" | "text";
  title: string;
  /** The key of its tab, if there are tabs. */
  tab?: string;
  body?: string;
  format?: "markdown" | "plain";
  visualization?: Visualization;
  /** What happened, if the link shows it. */
  events?: readonly ChartEvent[];
  /** The names of the filters that act on it. */
  filters: readonly string[];
  /** Those of them that do not fit its question any more. It gets their values all the same, and refuses them. */
  outdated_filters?: readonly string[];
  /** The filters that a click sets, all of which the visitor can change too. */
  click?: { values: readonly { column: string; filter: string; period?: ClickValue["period"] }[] };
}

export interface SharedDashboard {
  /** Empty if the link is for one card. */
  name: string;
  description: string;
  refresh_seconds: number | null;
  version: number;
  filters: readonly SharedFilter[];
  /** Those that show something. */
  tabs?: readonly { key: string; name: string }[];
  cards: readonly SharedCard[];
  /** The sites that may learn the height of the page. */
  embed_origins: readonly string[];
}

export interface SharedAnswer {
  result: ResultSet;
  /** When its query ran, if it was stored. */
  storedAt?: string;
}

type Line =
  | readonly Value[]
  | { stored_at: string }
  | { state: "waiting" | "running" }
  | { columns: readonly ResultColumn[] }
  | {
      row_count: number;
      truncated: boolean;
      has_gaps?: boolean;
      limited?: boolean;
      unsorted?: boolean;
      first_row?: OnlyRow;
      error?: { code: string; message: string };
    };

/** What an answer is that asks to come again. */
const busy = "busy";
const mostAttempts = 5;

/** Whether the link itself does not work, now or ever. */
export const isGone = (error: unknown): boolean => error instanceof ApiError && error.code === "link_not_found";

/** Whether the token of another site ended, and no new one came. */
export const isExpired = (error: unknown): boolean => error instanceof ApiError && error.code === "embed_expired";

async function send(door: Door, path: string, body: object | undefined, signal: AbortSignal): Promise<Response> {
  try {
    return await sendOnce(door, path, body, signal);
  } catch (error) {
    if (!isExpired(error) || door.renew === undefined || !(await door.renew(signal))) {
      throw error;
    }
    return sendOnce(door, path, body, signal);
  }
}

async function sendOnce(door: Door, path: string, body: object | undefined, signal: AbortSignal): Promise<Response> {
  let response: Response;
  try {
    response = await fetch(onServer(door.base + path), {
      method: body === undefined ? "GET" : "POST",
      // Whoever is signed in at this browser makes no difference.
      credentials: "omit",
      referrerPolicy: "no-referrer",
      headers: { ...door.headers(), ...(body === undefined ? {} : { "Content-Type": "application/json" }) },
      ...(body === undefined ? {} : { body: JSON.stringify(body) }),
      signal,
    });
  } catch (cause) {
    if (isAborted(cause, signal)) {
      throw cause;
    }
    throw new ApiError("unreachable", "There is no connection. Check your network and try again.", { cause });
  }
  if (!response.ok) {
    throw await errorFromResponse(response, signal);
  }
  return response;
}

/** Waits a moment, a little longer each time and not as long as everybody else. */
const pause = (attempt: number, signal: AbortSignal) =>
  new Promise<void>((resolve, reject) => {
    const timer = setTimeout(resolve, 1000 * 2 ** attempt * (0.5 + Math.random()));
    signal.addEventListener(
      "abort",
      () => {
        clearTimeout(timer);
        reject(signal.reason as Error);
      },
      { once: true },
    );
  });

async function whileBusy<T>(attempt: () => Promise<T>, signal: AbortSignal): Promise<T> {
  for (let count = 0; ; count++) {
    try {
      return await attempt();
    } catch (error) {
      if (!(error instanceof ApiError) || error.code !== busy || count >= mostAttempts - 1) {
        throw isAborted(error, signal) ? error : toApiError(error);
      }
      await pause(count, signal);
    }
  }
}

export const loadShared = (door: Door, signal: AbortSignal): Promise<SharedDashboard> =>
  whileBusy(async () => (await (await send(door, "/dashboard", undefined, signal)).json()) as SharedDashboard, signal);

/** Finds the pictures below maps. */
export const loadSharedTiles = (door: Door): Promise<Tiles | null> => {
  const { signal } = new AbortController(); // The answer is for all maps, so none of them ends it.
  return whileBusy(async () => readTiles(await send(door, "/map", undefined, signal)), signal);
};

/** Runs a card. The values are those of its own filters. */
export const runShared = (
  door: Door,
  key: string,
  body: { version: number; filters: Readonly<Record<string, SentValue>> },
  signal: AbortSignal,
): Promise<SharedAnswer> =>
  whileBusy(async () => {
    const response = await send(door, `/cards/${encodeURIComponent(key)}/run`, body, signal);
    let rows = new ResultBuilder([]);
    let storedAt: string | undefined;
    if (response.body !== null) {
      for await (const lines of readLines(response.body, signal)) {
        for (const line of lines as Line[]) {
          if ("stored_at" in line) {
            storedAt = line.stored_at;
          } else if ("columns" in line) {
            rows = new ResultBuilder(line.columns, {
              askedAt: storedAt === undefined ? Date.now() : Date.parse(storedAt),
            });
          } else if ("row_count" in line) {
            if (line.error !== undefined) {
              throw new ApiError(line.error.code, line.error.message);
            }
            return {
              result: rows.snapshot(line.truncated, false, {
                hasGaps: line.has_gaps ?? false,
                limited: line.limited ?? false,
                unsorted: line.unsorted ?? false,
                firstRow: line.first_row,
              }),
              ...(storedAt === undefined ? {} : { storedAt }),
            };
          } else if (!("state" in line)) {
            rows.append([line]);
          }
        }
      }
    }
    throw new ApiError("connection_lost", "The connection was lost. Try again.");
  }, signal);

/** Searches the list of a filter. */
export const listShared = (door: Door, filter: string, body: object, signal: AbortSignal): Promise<FoundChoices> =>
  whileBusy(
    async () =>
      (await (await send(door, `/filters/${encodeURIComponent(filter)}/choices`, body, signal)).json()) as FoundChoices,
    signal,
  );
