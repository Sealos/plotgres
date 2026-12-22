import { useSyncExternalStore } from "react";

const wideScreen = window.matchMedia("(width >= 48rem)");

function subscribe(listener: () => void) {
  wideScreen.addEventListener("change", listener);
  return () => { wideScreen.removeEventListener("change", listener); };
}

/** Whether there is room for more than a phone has. The same limit as in the styles. */
export const useWide = () => useSyncExternalStore(subscribe, () => wideScreen.matches);
