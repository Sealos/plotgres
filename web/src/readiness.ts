import { onServer } from "./address";

export type Readiness = "ready" | "starting" | "database-unavailable" | "server-unreachable";

export async function fetchReadiness(signal: AbortSignal): Promise<Readiness> {
  try {
    const response = await fetch(onServer("/readyz"), { signal });
    const body = await readBody(response);
    if (response.ok && body?.status === "ready") {
      return "ready";
    }
    switch (body?.error?.code) {
      case "starting":
        return "starting";
      case "database_unavailable":
        return "database-unavailable";
      default:
        // The answer comes from something else, such as a proxy or its sign-in page.
        return "server-unreachable";
    }
  } catch (error) {
    signal.throwIfAborted();
    if (error instanceof TypeError || error instanceof SyntaxError) {
      return "server-unreachable";
    }
    throw error;
  }
}

interface Body {
  status?: string;
  error?: { code?: string };
}

async function readBody(response: Response): Promise<Body | null> {
  if (!/^application\/json\s*(;|$)/i.test(response.headers.get("Content-Type") ?? "")) {
    return null;
  }
  return (await response.json()) as Body | null;
}
