/*
 * Unsaved SQL, kept in this browser tab until it is saved or discarded. It survives a
 * reload, leaving the page and an ended session, but not signing out.
 */
const prefix = "plotgres.draft.";

const keyOf = (userId: string, name: string) => `${prefix}${userId}.${name}`;

export function readDraft(userId: string, name: string): unknown {
  try {
    return JSON.parse(sessionStorage.getItem(keyOf(userId, name)) ?? "null") as unknown;
  } catch {
    return null; // Storage is blocked, or holds something else.
  }
}

/** Removes the draft if `value` is undefined. */
export function writeDraft(userId: string, name: string, value: unknown) {
  try {
    if (value === undefined) {
      sessionStorage.removeItem(keyOf(userId, name));
    } else {
      sessionStorage.setItem(keyOf(userId, name), JSON.stringify(value));
    }
  } catch {
    // Storage is blocked or full: the draft lasts as long as the page.
  }
}

export function hasDrafts(): boolean {
  try {
    return Object.keys(sessionStorage).some((key) => key.startsWith(prefix));
  } catch {
    return false;
  }
}

/** The names of the drafts of a user. */
export function draftNames(userId: string): string[] {
  try {
    const start = keyOf(userId, "");
    return Object.keys(sessionStorage).filter((key) => key.startsWith(start)).map((key) => key.slice(start.length));
  } catch {
    return [];
  }
}

/** Forgets every draft, except those of one user. */
export function clearDrafts(exceptUserId?: string) {
  try {
    const kept = exceptUserId === undefined ? undefined : keyOf(exceptUserId, "");
    for (const key of Object.keys(sessionStorage)) {
      if (key.startsWith(prefix) && (kept === undefined || !key.startsWith(kept))) {
        sessionStorage.removeItem(key);
      }
    }
  } catch {
    // Storage is blocked, so there are none.
  }
}
