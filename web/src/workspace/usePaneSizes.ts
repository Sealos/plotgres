import { useState } from "react";

import { storageName } from "../address";

const storageKey = storageName("workspace");

export interface PaneSizes {
  /** Pixels. */
  browser: number;
  builder: number;
  /** Percent of the height. */
  editor: number;
  browserOpen: boolean;
  builderOpen: boolean;
  /** What the pane at the side shows: the list of questions, or what belongs to this one. */
  pane: "list" | "own";
}
export const defaultSizes: PaneSizes = {
  browser: 256,
  builder: 340,
  editor: 40,
  browserOpen: true,
  builderOpen: true,
  pane: "own",
};

function read(): PaneSizes {
  try {
    const stored: unknown = JSON.parse(localStorage.getItem(storageKey) ?? "{}");
    const known = Object.entries((stored ?? {}) as Partial<Record<keyof PaneSizes, unknown>>).filter(
      ([name, value]) =>
        Object.hasOwn(defaultSizes, name) && typeof value === typeof defaultSizes[name as keyof PaneSizes],
    );
    return { ...defaultSizes, ...(Object.fromEntries(known) as Partial<PaneSizes>) };
  } catch {
    // Storage is blocked or holds something else.
    return defaultSizes;
  }
}

/** How a person arranged the workspace, kept in the browser. */
export function usePaneSizes(): [PaneSizes, (changes: Partial<PaneSizes>) => void] {
  const [sizes, setSizes] = useState(read);
  return [
    sizes,
    (changes) => {
      const next = { ...sizes, ...changes };
      setSizes(next);
      try {
        localStorage.setItem(storageKey, JSON.stringify(next));
      } catch {
        // Storage is blocked: the sizes last until the page is closed.
      }
    },
  ];
}
