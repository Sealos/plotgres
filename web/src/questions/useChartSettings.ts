import { useState } from "react";

import { storageName } from "../address";

const keyOf = (userId: string) => storageName(`chartSettings.${userId}`);

function read(userId: string): boolean {
  try {
    return localStorage.getItem(keyOf(userId)) === "shown";
  } catch {
    return false; // Storage is blocked.
  }
}

/** Whether the settings of a chart stand beside it where there is little room, which each person chooses for this browser. */
export function useChartSettings(userId: string): [boolean, (shown: boolean) => void] {
  const [chosen, setChosen] = useState(() => ({ userId, shown: read(userId) }));
  if (chosen.userId !== userId) {
    setChosen({ userId, shown: read(userId) });
  }
  return [
    chosen.shown,
    (shown) => {
      setChosen({ userId, shown });
      try {
        localStorage.setItem(keyOf(userId), shown ? "shown" : "hidden");
      } catch {
        // Storage is blocked: it lasts until the page is closed.
      }
    },
  ];
}
