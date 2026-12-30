import { storageName } from "../address";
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

const dismissedKey = (userId: string) => storageName(`steps.${userId}`);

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

/**
 * What the server knows for an administrator, and whether that is settled: also for everybody else, who does not ask, and
 * if the server could not say it.
 */
export function useShowing(
  { role, look }: Session["user"],
  isWanted: boolean,
): { showing: Showing | undefined; isSettled: boolean } {
  const isAsked = isWanted && role === "administrator" && look === undefined;
  const { data, error } = useResource<Showing>(isAsked ? "/api/first-steps" : undefined);
  return { showing: data, isSettled: !isAsked || data !== undefined || error !== undefined };
}
