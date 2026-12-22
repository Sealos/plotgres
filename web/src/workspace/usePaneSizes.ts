import { useState } from "react";

const storageKey = "plotgres.workspace";

export interface PaneSizes {
  /** Pixels. */
  browser: number;
  /** Percent of the height. */
  editor: number;
  browserOpen: boolean;
}
export const defaultSizes: PaneSizes = { browser: 260, editor: 42, browserOpen: true };

function read(): PaneSizes {
  try {
    const stored: unknown = JSON.parse(localStorage.getItem(storageKey) ?? "{}");
    const { browser, editor, browserOpen } = (stored ?? {}) as Partial<Record<keyof PaneSizes, unknown>>;
    return {
      browser: typeof browser === "number" ? browser : defaultSizes.browser,
      editor: typeof editor === "number" ? editor : defaultSizes.editor,
      browserOpen: typeof browserOpen === "boolean" ? browserOpen : defaultSizes.browserOpen,
    };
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
