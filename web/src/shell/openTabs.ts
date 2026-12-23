import { useEffect, useState } from "react";

import type { LibraryKind } from "../app/library";

export interface OpenTab {
  kind: LibraryKind;
  id: string;
}

/** More could not be told apart in one line. The one that was opened first gives way. */
const most = 12;

export const pathOf = ({ kind, id }: OpenTab) => `/${kind}/${id}`;
export const isSame = (a: OpenTab, b: OpenTab | undefined) => a.kind === b?.kind && a.id === b.id;

/** The saved dashboard or question at an address. */
export function tabOf(pathname: string): OpenTab | undefined {
  const [, kind, id] = /^\/(dashboards|questions)\/([^/]+)/.exec(pathname) ?? [];
  return kind === undefined || id === undefined || id === "new" || id === "build" ? undefined : { kind: kind as LibraryKind, id };
}

// Only what is open, without names: those come from the lists, which know what a person may see.
const keyFor = (userId: string) => `plotgres.open.${userId}`;

function read(userId: string): readonly OpenTab[] {
  try {
    return (sessionStorage.getItem(keyFor(userId)) ?? "").split(" ").flatMap((path) => tabOf(path) ?? []);
  } catch {
    return [];
  }
}

/** The dashboards and questions that are open in this tab of the browser, in the order in which they were opened. */
export function useOpenTabs(userId: string, pathname: string) {
  const [state, setState] = useState(() => ({ tabs: read(userId), pathname: "" }));
  const write = (tabs: readonly OpenTab[]) => { setState({ tabs, pathname }); };
  if (state.pathname !== pathname) {
    const current = tabOf(pathname);
    write(current === undefined || state.tabs.some((tab) => isSame(tab, current)) ? state.tabs : [...state.tabs, current].slice(-most));
  }
  const { tabs } = state;
  useEffect(() => {
    try {
      sessionStorage.setItem(keyFor(userId), tabs.map(pathOf).join(" "));
    } catch {
      // Storage is blocked: they last until the page is closed.
    }
  }, [userId, tabs]);
  return {
    tabs,
    close: (tab: OpenTab) => { write(tabs.filter((other) => !isSame(other, tab))); },
    keepOnly: (tab: OpenTab) => { write(tabs.filter((other) => isSame(other, tab))); },
  };
}
