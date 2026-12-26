import { useState } from "react";

const storageKey = "plotgres.chartSettings";

function read(): boolean {
  try {
    return localStorage.getItem(storageKey) === "shown";
  } catch {
    return false; // Storage is blocked.
  }
}

/** Whether the settings of a chart stand beside it where there is little room, which each person chooses for this browser. */
export function useChartSettings(): [boolean, (shown: boolean) => void] {
  const [shown, setShown] = useState(read);
  return [
    shown,
    (next) => {
      setShown(next);
      try {
        localStorage.setItem(storageKey, next ? "shown" : "hidden");
      } catch {
        // Storage is blocked: it lasts until the page is closed.
      }
    },
  ];
}
