import { createContext, use, useLayoutEffect } from "react";

export interface Section {
  /** The end of its address, after #. */
  id: string;
  title: string;
}

/** Tells the list of sections about one, and returns what takes it out again. */
export const SectionsContext = createContext<((section: Section) => () => void) | undefined>(undefined);

/** Puts a part of the page into the list of sections, if the page has one and the part an address. */
export function useSection(id: string | undefined, title: string) {
  const add = use(SectionsContext);
  useLayoutEffect(() => (id === undefined ? undefined : add?.({ id, title })), [add, id, title]);
}
