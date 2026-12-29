import { useState } from "react";

import { storageName } from "../address";

const keyOf = (userId: string) => storageName(`words.${userId}`);

/** What the person chose, or undefined. */
function read(userId: string): boolean | undefined {
  try {
    const stored = localStorage.getItem(keyOf(userId));
    return stored === null ? undefined : stored !== "hidden";
  } catch {
    return undefined; // Storage is blocked.
  }
}

/** Whether the rail has words beside its icons. Each person chooses for this browser, and until then it depends on the room. */
export function useRailWords(userId: string, hasRoom: boolean): [boolean, (shown: boolean) => void] {
  const [chosen, setChosen] = useState(() => ({ userId, shown: read(userId) }));
  if (chosen.userId !== userId) {
    setChosen({ userId, shown: read(userId) });
  }
  return [
    chosen.shown ?? hasRoom,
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
