export type Readiness = "ready" | "database-unavailable" | "server-unreachable";

export async function fetchReadiness(signal: AbortSignal): Promise<Readiness> {
  try {
    const response = await fetch("/readyz", { signal });
    if (response.ok) {
      return "ready";
    }
    // Other failures come from a proxy in front of a stopped server.
    return response.status === 503 && (await errorCode(response)) === "database_unavailable"
      ? "database-unavailable"
      : "server-unreachable";
  } catch (error) {
    signal.throwIfAborted();
    if (error instanceof TypeError) {
      return "server-unreachable";
    }
    throw error;
  }
}

async function errorCode(response: Response): Promise<string | undefined> {
  if (response.headers.get("Content-Type") !== "application/json") {
    return undefined;
  }
  const body = (await response.json()) as { error?: { code?: string } };
  return body.error?.code;
}
