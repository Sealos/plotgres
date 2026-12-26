import { useEffect, useState } from "react";

import type { Named } from "../api/types";
import { useResource } from "../api/useResource";
import type { Session } from "../session/session";

/** How far an administrator is with showing a dashboard to a colleague, from GET /api/first-steps. */
export interface Showing {
  /** Whether somebody else saw one with a result. */
  seen: boolean;
  /** Whether somebody else has an account. */
  others: boolean;
  /** One to show, or null if all with a question are private. */
  dashboard: Named | null;
  /** Whether somebody else may see data on it. */
  has_access: boolean;
}

const dismissedKey = (userId: string) => `plotgres.steps.${userId}`;
const seenKey = (userId: string) => `plotgres.steps.seen.${userId}`;

function isNoted(key: string): boolean {
  try {
    return localStorage.getItem(key) !== null;
  } catch {
    return false; // Storage is blocked.
  }
}

function note(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {
    // Storage is blocked: it is forgotten when the page is loaded again.
  }
}

export const readDismissed = (userId: string) => isNoted(dismissedKey(userId));
export const noteDismissed = (userId: string) => { note(dismissedKey(userId), "dismissed"); };

const done: Showing = { seen: true, others: true, dashboard: null, has_access: true };

/**
 * Asks the server only once the other steps are done, and undefined until it answers. That somebody saw a dashboard is remembered
 * here, because the history on the server is not kept for ever, and so that nobody asks again.
 */
export function useShowing({ id, role, look }: Session["user"], isWanted: boolean): Showing | undefined {
  const [wasSeen] = useState(() => isNoted(seenKey(id)));
  const { data } = useResource<Showing>(isWanted && !wasSeen && role === "administrator" && look === undefined ? "/api/first-steps" : undefined);
  const isSeen = data?.seen === true;
  useEffect(() => {
    if (isSeen) {
      note(seenKey(id), "seen");
    }
  }, [isSeen, id]);
  return wasSeen ? done : data;
}
