import { useState } from "react";

const keyOf = (userId: string) => `plotgres.words.${userId}`;

function read(userId: string): boolean {
  try {
    return localStorage.getItem(keyOf(userId)) !== "hidden";
  } catch {
    return true; // Storage is blocked.
  }
}

/** Whether the rail has words beside its icons, which each person chooses for this browser. At first it has. */
export function useRailWords(userId: string): [boolean, (shown: boolean) => void] {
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
