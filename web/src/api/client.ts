import { ApiError, errorFromResponse, isAborted } from "./errors";
import { readLines } from "./ndjson";

export interface RequestOptions {
  method?: "GET" | "POST" | "PUT" | "PATCH" | "DELETE";
  /** Sent as JSON. */
  body?: unknown;
  signal?: AbortSignal;
}

export interface ApiClient {
  /** Resolves with the JSON body, or undefined if there is none. */
  request<T>(path: string, options?: RequestOptions): Promise<T>;
  /** Yields the values of an NDJSON body in batches, as they arrive. */
  stream<T>(path: string, options?: RequestOptions): AsyncGenerator<T[]>;
}

/**
 * Both methods throw an ApiError, or the reason of the signal if it cancels them.
 * T is trusted, not checked: the server and this app are one binary.
 *
 * `onSignedOut` is the only place that reacts to an ended session. Wrong
 * credentials are also a 401, but with another code, and do not call it.
 */
export function createApiClient({ onSignedOut }: { onSignedOut: () => void }): ApiClient {
  async function send(path: string, options: RequestOptions, accept: string): Promise<Response> {
    const { method = "GET", body, signal } = options;
    const headers: Record<string, string> = { Accept: accept };
    if (method !== "GET") {
      // Required even without a body: an HTML form of another site cannot send it.
      headers["Content-Type"] = "application/json";
    }
    let response: Response;
    try {
      response = await fetch(path, {
        method,
        headers,
        ...(body === undefined ? {} : { body: JSON.stringify(body) }),
        ...(signal === undefined ? {} : { signal }),
      });
    } catch (cause) {
      if (isAborted(cause, signal)) {
        throw cause;
      }
      throw new ApiError("unreachable", "Plotgres does not answer. Check your network and try again.", { cause });
    }
    if (!response.ok) {
      const error = await errorFromResponse(response, signal);
      if (error.code === "sign_in_required") {
        onSignedOut();
      }
      throw error;
    }
    return response;
  }

  return {
    async request<T>(path: string, options: RequestOptions = {}) {
      const response = await send(path, options, "application/json");
      if (response.status === 204) {
        return undefined as T;
      }
      try {
        return (await response.json()) as T;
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
      const response = await send(path, options, "application/x-ndjson");
      if (response.body !== null) {
        yield* readLines(response.body, options.signal) as AsyncGenerator<T[]>;
      }
    },
  };
}
