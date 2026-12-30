import { onServer } from "../address";
import { takeAhead } from "./ahead";
import { announceChange } from "./changes";
import { ApiError, errorFromResponse, isAborted } from "./errors";
import { readLines } from "./ndjson";

export interface RequestOptions {
  method?: "GET" | "POST" | "PUT" | "PATCH" | "DELETE";
  /** Sent as JSON. */
  body?: unknown;
  signal?: AbortSignal;
  /** What this client got from the same path before. If nothing changed since, it is not sent again, and this is the answer. */
  known?: unknown;
}

export interface ApiClient {
  /** Resolves with the JSON body, or undefined if there is none. */
  request<T>(path: string, options?: RequestOptions): Promise<T>;
  /** Yields the values of an NDJSON body in batches, as they arrive. */
  stream<T>(path: string, options?: RequestOptions): AsyncGenerator<T[]>;
  /** Resolves with a file and the name that the server gave it, once all of it has arrived. */
  download(path: string, options?: RequestOptions): Promise<{ file: Blob; name: string }>;
}

const ndjson = "application/x-ndjson";

interface ApiClientOptions {
  /**
   * For whom the requests are. The server refuses them once somebody else is signed in,
   * so nothing that one person started is done as another. Each person has a client of their own.
   */
  userId?: string;
  onSignedOut: (sentAt: number) => void;
  onOtherUser?: () => void;
}

/**
 * All methods throw an ApiError, or the reason of the signal if it cancels them.
 * T is trusted, not checked: the server and this app are one binary.
 *
 * `onSignedOut` is the only place that reacts to an ended session. Wrong
 * credentials are also a 401, but with another code, and do not call it. It gets
 * the time of performance.now() when the request was sent, because the person may
 * have signed in again since.
 */
export function createApiClient({ userId, onSignedOut, onOtherUser }: ApiClientOptions): ApiClient {
  /** What the server calls the state of the answers that it can compare. */
  const states = new WeakMap<object, string>();
  async function send(path: string, options: RequestOptions, accept: string): Promise<Response> {
    const { method = "GET", body, signal, known } = options;
    const headers: Record<string, string> = { Accept: accept };
    if (accept === ndjson) {
      headers["Plotgres-Result-States"] = "1"; // This app knows the lines about the state.
    }
    if (userId !== undefined) {
      headers["Plotgres-User-Id"] = userId;
    }
    if (method !== "GET") {
      // Required even without a body: an HTML form of another site cannot send it.
      headers["Content-Type"] = "application/json";
    }
    const state = typeof known === "object" && known !== null ? states.get(known) : undefined;
    if (state !== undefined) {
      headers["If-None-Match"] = state;
    }
    // One sent ahead names no user, so it is only for a client that does not either.
    const ahead = method === "GET" && userId === undefined && signal?.aborted !== true ? takeAhead(path) : undefined;
    if (ahead !== undefined) {
      signal?.addEventListener(
        "abort",
        () => {
          ahead.stop(signal.reason);
        },
        { once: true },
      );
    }
    const sentAt = ahead?.sentAt ?? performance.now();
    let response: Response;
    try {
      response = await (ahead?.response ??
        fetch(onServer(path), {
          method,
          headers,
          ...(body === undefined ? {} : { body: JSON.stringify(body) }),
          ...(signal === undefined ? {} : { signal }),
        }));
    } catch (cause) {
      if (isAborted(cause, signal)) {
        throw cause;
      }
      if (method !== "GET") {
        announceChange(path); // The server can have done it.
      }
      throw new ApiError("unreachable", "Plotgres does not answer. Check your network and try again.", { cause });
    }
    if (!response.ok && response.status !== 304) {
      const error = await errorFromResponse(response, signal);
      if (error.code === "sign_in_required") {
        onSignedOut(sentAt);
      } else if (error.code === "other_user") {
        onOtherUser?.();
      }
      throw error;
    }
    if (method !== "GET") {
      announceChange(path);
    }
    return response;
  }

  return {
    async request<T>(path: string, options: RequestOptions = {}) {
      const response = await send(path, options, "application/json");
      if (response.status === 204) {
        return undefined as T;
      }
      if (response.status === 304) {
        return options.known as T;
      }
      try {
        const answer = (await response.json()) as T;
        const state = response.headers.get("ETag");
        if (state !== null && typeof answer === "object" && answer !== null) {
          states.set(answer, state);
        }
        return answer;
      } catch (cause) {
        if (isAborted(cause, options.signal)) {
          throw cause;
        }
        throw new ApiError("unexpected_response", "The answer from Plotgres could not be read.", {
          status: response.status,
          cause,
        });
      }
    },
    async *stream<T>(path: string, options: RequestOptions = {}) {
      const sentAt = performance.now();
      const response = await send(path, options, ndjson);
      if (response.body === null) {
        return;
      }
      for await (const lines of readLines(response.body, options.signal)) {
        // The session can end after the answer began. It has a status of 200 then.
        if (isSignedOut(lines.at(-1))) {
          onSignedOut(sentAt);
        }
        yield lines as T[];
      }
    },
    async download(path: string, options: RequestOptions = {}) {
      const response = await send(path, options, "*/*");
      try {
        return { file: await response.blob(), name: fileName(response.headers.get("Content-Disposition")) };
      } catch (cause) {
        if (isAborted(cause, options.signal)) {
          throw cause;
        }
        // The server cuts the connection when an export fails, so that no file looks complete.
        throw new ApiError("connection_lost", "The file did not arrive completely. The query may have failed.", {
          cause,
        });
      }
    },
  };
}

/** Whether the last line of a stream has the error that is otherwise a 401. */
const isSignedOut = (line: unknown): boolean =>
  (line as { error?: { code?: unknown } | null } | null | undefined)?.error?.code === "sign_in_required";

/** Reads `attachment; filename=a.csv` and `filename*=UTF-8''a.csv`, which has any character. */
function fileName(disposition: string | null): string {
  const [, encoded] = /filename\*=UTF-8''([^;]+)/i.exec(disposition ?? "") ?? [];
  const [, plain] = /filename="?([^";]+)"?/i.exec(disposition ?? "") ?? [];
  try {
    return encoded === undefined ? (plain ?? "download") : decodeURIComponent(encoded);
  } catch {
    return "download";
  }
}
