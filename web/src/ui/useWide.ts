import { useSyncExternalStore } from "react";

function watch(query: string) {
  const media = window.matchMedia(query);
  const subscribe = (listener: () => void) => {
    media.addEventListener("change", listener);
    return () => {
      media.removeEventListener("change", listener);
    };
  };
  return () => useSyncExternalStore(subscribe, () => media.matches);
}

/** Whether there is room for more than a phone has. The same limit as in the styles. */
export const useWide = watch("(width >= 48rem)");

/** Whether there is room for a third column, beside a list and its filters. */
export const useVeryWide = watch("(width >= 70rem)");

/** Whether the navigation has words from the start, and still leaves charts on a dashboard the room for their legends. */
export const useWidest = watch("(width >= 83.75rem)");
