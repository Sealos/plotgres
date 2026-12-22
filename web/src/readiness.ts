export type Readiness = "ready" | "starting" | "database-unavailable" | "server-unreachable";

export async function fetchReadiness(signal: AbortSignal): Promise<Readiness> {
  try {
    const response = await fetch("/readyz", { signal });
    if (response.ok) {
      return "ready";
    }
    switch (await errorCode(response)) {
      case "starting":
        return "starting";
      case "database_unavailable":
        return "database-unavailable";
      default:
        // The answer comes from a proxy in front of a stopped server.
        return "server-unreachable";
    }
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
