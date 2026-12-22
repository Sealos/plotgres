/** A failed request. `code` is stable and meant for code; `message` is for people. */
export class ApiError extends Error {
  override readonly name = "ApiError";
  readonly code: string;
  /** Undefined if no answer arrived. */
  readonly status: number | undefined;
  /** Finds the request in the server log. */
  readonly requestId: string | undefined;

  constructor(
    code: string,
    message: string,
    details: { status?: number; requestId?: string; cause?: unknown } = {},
  ) {
    super(message, { cause: details.cause });
    this.code = code;
    this.status = details.status;
    this.requestId = details.requestId;
  }
}

/**
 * Whether the caller itself cancelled the request, which needs no message. Pass the
 * signal if it may be cancelled with a reason, because the reason is then the error.
 */
export function isAborted(error: unknown, signal?: AbortSignal): boolean {
  return signal?.aborted === true || (error instanceof Error && error.name === "AbortError");
}

function field(value: unknown, name: string): unknown {
  return typeof value === "object" && value !== null
    ? (value as Record<string, unknown>)[name]
    : undefined;
}

/** Reads `{"error": {"code", "message", "request_id"}}`, the shape of every API error. */
export async function errorFromResponse(response: Response, signal?: AbortSignal): Promise<ApiError> {
  const { status } = response;
  let body: unknown;
  try {
    body = await response.json();
  } catch (cause) {
    if (isAborted(cause, signal)) {
      throw cause;
    }
    // Not JSON: this is a proxy in front of the server.
  }
  const error = field(body, "error");
  const code = field(error, "code");
  const message = field(error, "message");
  const requestId = field(error, "request_id");
  if (typeof code !== "string" || typeof message !== "string") {
    return new ApiError(
      "unexpected_response",
      `Plotgres did not answer as expected (HTTP ${String(status)}). Try again in a moment.`,
      { status },
    );
  }
  return new ApiError(code, message, {
    status,
    ...(typeof requestId === "string" && requestId !== "" ? { requestId } : {}),
  });
}
