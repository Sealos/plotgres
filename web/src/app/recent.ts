import { storageName } from "../address";
import type { LibraryKind } from "./library";

/*
 * What a person opened in this browser, the last first. Only addresses: the names come from the
 * lists, which know what the person may see.
 */
const most = 40;
const keyFor = (userId: string) => storageName(`recent.${userId}`);

export type Recent = readonly string[];

export const recentKey = (kind: LibraryKind, id: string) => `${kind}/${id}`;

export function readRecent(userId: string): Recent {
  try {
    return (localStorage.getItem(keyFor(userId)) ?? "").split(" ").filter((key) => key !== "");
  } catch {
    return []; // Storage is blocked.
  }
}

export function noteRecent(userId: string, kind: LibraryKind, id: string) {
  const key = recentKey(kind, id);
  try {
    localStorage.setItem(
      keyFor(userId),
      [key, ...readRecent(userId).filter((other) => other !== key)].slice(0, most).join(" "),
    );
  } catch {
    // Storage is blocked: the lists stay in the order of the alphabet.
  }
}

/** So many are still found at once. */
const shown = 5;

/**
 * For a list: what was opened last, and then the others in their order. undefined if there is nothing to split. If not all of the
 * list is loaded, `known` has what was opened, wherever it is in the list.
 */
export function groupByRecent<Item extends { id: string }>(
  items: readonly Item[],
  kind: LibraryKind,
  recent: Recent,
  known = items,
) {
  const byKey = new Map(known.map((item) => [recentKey(kind, item.id), item]));
  const opened = recent.flatMap((key) => byKey.get(key) ?? []).slice(0, shown);
  const others = items.filter(({ id }) => !opened.some((item) => item.id === id));
  return opened.length === 0 || others.length === 0
    ? undefined
    : [
        { title: "Opened last", items: opened },
        { title: "Others", items: others },
      ];
}
