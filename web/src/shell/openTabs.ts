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

interface State {
  tabs: readonly OpenTab[];
  pathname: string;
  /** One that is closed as soon as the page changes, unless the person stays to save something. */
  leaving?: OpenTab | undefined;
  /** The part of an address after the path, such as the filters of a dashboard. Not stored: it can have personal data. */
  searches: ReadonlyMap<string, string>;
}

/** The dashboards and questions that are open in this tab of the browser, in the order in which they were opened. */
export function useOpenTabs(userId: string, { pathname, search }: { pathname: string; search: string }) {
  const [state, setState] = useState<State>(() => ({ tabs: read(userId), pathname: "", searches: new Map() }));
  const current = tabOf(pathname);
  if (state.pathname !== pathname) {
    const { leaving } = state;
    const kept = leaving === undefined || isSame(leaving, current) ? state.tabs : state.tabs.filter((tab) => !isSame(tab, leaving));
    setState({
      ...state,
      tabs: current === undefined || kept.some((tab) => isSame(tab, current)) ? kept : [...kept, current].slice(-most),
      pathname,
      leaving: undefined,
    });
  }
  const path = current && pathOf(current);
  if (path !== undefined && (state.searches.get(path) ?? "") !== search) {
    setState((last) => ({ ...last, searches: new Map(last.searches).set(path, search) }));
  }
  const { tabs, searches } = state;
  useEffect(() => {
    try {
      sessionStorage.setItem(keyFor(userId), tabs.map(pathOf).join(" "));
    } catch {
      // Storage is blocked: they last until the page is closed.
    }
  }, [userId, tabs]);
  return {
    tabs,
    /** Where a tab leads: to what its page showed last. */
    addressOf: (tab: OpenTab) => pathOf(tab) + (searches.get(pathOf(tab)) ?? ""),
    close: (tab: OpenTab) => {
      setState((last) => (isSame(tab, current) ? { ...last, leaving: tab } : { ...last, tabs: last.tabs.filter((other) => !isSame(other, tab)) }));
    },
    keepOnly: (tab: OpenTab) => { setState((last) => ({ ...last, tabs: last.tabs.filter((other) => isSame(other, tab)) })); },
  };
}
