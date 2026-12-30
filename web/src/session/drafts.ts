import { storageName } from "../address";

/*
 * Unsaved work, kept in this browser tab until it is saved or discarded. It survives a
 * reload, leaving the page and an ended session, but not signing out, in whichever tab of
 * the browser that happens. What the browser
 * cannot store survives everything except the reload, which then asks first.
 */
const prefix = storageName("draft.");

const keyOf = (userId: string, name: string) => `${prefix}${userId}.${name}`;

/** What the browser did not store, by its key. */
const unstored = new Map<string, string>();
const warn = (event: BeforeUnloadEvent) => {
  event.preventDefault();
};

function hold(key: string, text: string | undefined) {
  if (text === undefined) {
    unstored.delete(key);
  } else {
    unstored.set(key, text);
  }
  if (unstored.size > 0) {
    window.addEventListener("beforeunload", warn);
  } else {
    window.removeEventListener("beforeunload", warn);
  }
}

function draftKeys(): string[] {
  let stored: string[] = [];
  try {
    stored = Object.keys(sessionStorage).filter((key) => key.startsWith(prefix));
  } catch {
    // Storage is blocked.
  }
  return [...new Set([...stored, ...unstored.keys()])];
}

function remove(key: string) {
  hold(key, undefined);
  try {
    sessionStorage.removeItem(key);
  } catch {
    // Storage is blocked, so there is nothing.
  }
}

export function readDraft(userId: string, name: string): unknown {
  const key = keyOf(userId, name);
  try {
    return JSON.parse(unstored.get(key) ?? sessionStorage.getItem(key) ?? "null") as unknown;
  } catch {
    return null; // Storage is blocked, or holds something else.
  }
}

/** Removes the draft if `value` is undefined. Returns false if a reload would lose it. */
export function writeDraft(userId: string, name: string, value: unknown): boolean {
  const key = keyOf(userId, name);
  if (value === undefined) {
    remove(key);
    return true;
  }
  const text = JSON.stringify(value);
  try {
    sessionStorage.setItem(key, text);
    hold(key, undefined);
    return true;
  } catch {
    // Blocked or full. An older version must not come back instead of this one.
    remove(key);
    hold(key, text);
    return false;
  }
}

/** Removes the draft if it is still this one. */
export function dropDraft(userId: string, name: string, value: unknown) {
  if (!hasNewerDraft(userId, name, value)) {
    writeDraft(userId, name, undefined);
  }
}

/** Whether there is a draft that is not this one. */
export function hasNewerDraft(userId: string, name: string, value: unknown): boolean {
  const kept = readDraft(userId, name);
  return kept !== null && JSON.stringify(kept) !== JSON.stringify(value);
}

export const hasDrafts = () => draftKeys().length > 0;

/** The names of the drafts of a user. */
export function draftNames(userId: string): string[] {
  const start = keyOf(userId, "");
  return draftKeys()
    .filter((key) => key.startsWith(start))
    .map((key) => key.slice(start.length));
}

/** Forgets every draft, except those of one user. */
export function clearDrafts(exceptUserId?: string) {
  const kept = exceptUserId === undefined ? undefined : keyOf(exceptUserId, "");
  for (const key of draftKeys()) {
    if (kept === undefined || !key.startsWith(kept)) {
      remove(key);
    }
  }
}

/** All tabs share the last sign-out. Each one remembers which it knows, also while the browser has unloaded it. */
export const signOutKey = storageName("sign-out");
/**
 * The session of this tab begins when the tab first sees that person signed in after nobody
 * or somebody else, and a sign-out that was asked for before that removes nothing from it.
 *
 * This is that time and the person, or only the time once the session has ended.
 */
const sessionKey = storageName("session");

const sessionOfTab = () => (sessionStorage.getItem(sessionKey) ?? "0").split(" ");

/** Call it whenever the server says who is signed in, after noticing sign-outs. */
export function seeSession(userId: string) {
  try {
    if (sessionOfTab()[1] !== userId) {
      sessionStorage.setItem(sessionKey, `${String(Date.now())} ${userId}`);
    }
  } catch {
    // Storage is blocked, and then no sign-out is noticed either.
  }
}

/** The next session that this tab sees is a new one, also of the same person. */
export function endSession() {
  try {
    sessionStorage.setItem(sessionKey, sessionOfTab()[0] ?? "0");
  } catch {
    // As above.
  }
}

/**
 * Forgets the drafts of this tab, and makes the other ones do the same. `askedAt` is when
 * the person asked for it, in the time of Date.now(): the answer can take long.
 */
export function announceSignOut(askedAt: number) {
  clearDrafts();
  endSession();
  try {
    const signOut = `${String(askedAt)}.${String(Math.random())}`;
    sessionStorage.setItem(signOutKey, signOut);
    localStorage.setItem(signOutKey, signOut);
  } catch {
    // Storage is blocked, so other tabs have only what is on their screens.
  }
}

/**
 * Forgets the drafts if someone signed out in another tab since the last call, and returns
 * whether that is so. One from before the session of this tab has nothing to remove.
 */
export function noticeSignOut(): boolean {
  try {
    const signOut = localStorage.getItem(signOutKey);
    if (signOut === null || signOut === sessionStorage.getItem(signOutKey)) {
      return false;
    }
    if (Number.parseFloat(signOut) < Number(sessionOfTab()[0])) {
      sessionStorage.setItem(signOutKey, signOut);
      return false;
    }
    clearDrafts();
    endSession();
    sessionStorage.setItem(signOutKey, signOut);
    return true;
  } catch {
    return false;
  }
}
