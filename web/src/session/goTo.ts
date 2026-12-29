import { storageName } from "../address";

const key = storageName("provider");

/** Leaves Plotgres. A module of its own, because tests cannot replace window.location. */
export function goTo(url: string) {
  window.location.assign(url);
}

/** Keeps for this tab where a failed answer of a provider leads: to the same start as before. */
export function rememberStart(path: string) {
  try {
    sessionStorage.setItem(key, path);
  } catch {
    // Storage is blocked. Then the start is not known.
  }
}

export function startedAt(): string | undefined {
  try {
    return sessionStorage.getItem(key) ?? undefined;
  } catch {
    return undefined;
  }
}
