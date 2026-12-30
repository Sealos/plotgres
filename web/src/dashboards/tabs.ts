import type { Card, Named } from "../api/types";

/** Its tab in the address of a dashboard. No filter can have this name, because of the hyphen. */
export const tabParameter = "tab-id";

/** A tab while the dashboard is edited. New ones have no id yet. */
export interface EditedTab {
  /** Stays the same while editing. The id of a saved tab. */
  key: string;
  id?: string | undefined;
  name: string;
}

/** The tab with a key. It is the first one if none has it, for example because somebody removed it. */
export const tabFor = <Tab extends { key: string }>(
  tabs: readonly Tab[],
  key: string | null | undefined,
): Tab | undefined => tabs.find((tab) => tab.key === key) ?? tabs[0];

export const toEditedTabs = (tabs: readonly Named[] = []): readonly EditedTab[] =>
  tabs.map(({ id, name }) => ({ key: id, id, name }));

/** The cards on a tab, or all if there are no tabs. */
export const cardsOn = (cards: readonly Card[], tabId: string | undefined): readonly Card[] =>
  tabId === undefined ? cards : cards.filter((card) => card.tab_id === tabId);

/** The address of a dashboard that opens with a tab. */
export function withTab(address: URLSearchParams, tabId: string | undefined): URLSearchParams {
  const next = new URLSearchParams(address);
  if (tabId === undefined) {
    next.delete(tabParameter);
  } else {
    next.set(tabParameter, tabId);
  }
  return next;
}

/** A path, with the open tab if it leads to the dashboard at `pathname`, which is open. One that names a tab itself keeps that. */
export function keepingTab(path: string, pathname: string, tab: string | null): string {
  const open = /^\/dashboards\/([^/]+)/.exec(pathname)?.[1];
  const [, address = "", id, query = "", hash = ""] =
    /^(\/dashboards\/([^/?#]+))\/?(?:\?([^#]*))?(#.*)?$/.exec(path) ?? [];
  if (
    tab === null ||
    open === undefined ||
    id?.toLowerCase() !== open.toLowerCase() ||
    new URLSearchParams(query).has(tabParameter)
  ) {
    return path;
  }
  return `${address}?${query === "" ? "" : `${query}&`}${tabParameter}=${encodeURIComponent(tab)}${hash}`;
}

/** A key that no tab has. A draft can already have new ones. */
export function newTabKey(tabs: readonly EditedTab[]): string {
  let count = 1;
  while (tabs.some(({ key }) => key === `new-${String(count)}`)) {
    count++;
  }
  return `new-${String(count)}`;
}
