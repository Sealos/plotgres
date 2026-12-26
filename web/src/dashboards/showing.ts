import type { Named } from "../api/types";
import { useResource } from "../api/useResource";
import type { Session } from "../session/session";

/** How far an administrator is with showing a dashboard to a colleague, from GET /api/first-steps. */
export interface Showing {
  /** Whether somebody else than its owner saw one with a result. */
  seen: boolean;
  /** Whether somebody else has an account. */
  others: boolean;
  /** One to show, or null if all with a question are private. */
  dashboard: Named | null;
  /** Whether somebody else may see data on it. */
  has_access: boolean;
}

const dismissedKey = (userId: string) => `plotgres.steps.${userId}`;

export function readDismissed(userId: string): boolean {
  try {
    return localStorage.getItem(dismissedKey(userId)) !== null;
  } catch {
    return false; // Storage is blocked.
  }
}

export function noteDismissed(userId: string) {
  try {
    localStorage.setItem(dismissedKey(userId), "dismissed");
  } catch {
    // Storage is blocked: they stay away until the page is loaded again.
  }
}

/** Asks the server only once the other steps are done, and is undefined until it answers. */
export function useShowing({ role, look }: Session["user"], isWanted: boolean): Showing | undefined {
  return useResource<Showing>(isWanted && role === "administrator" && look === undefined ? "/api/first-steps" : undefined).data;
}
