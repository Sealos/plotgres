import { useEffect } from "react";

/** Loads something again while it is not there, every quarter of a minute and when the network comes back. */
export function useRetry(isMissing: boolean, reload: () => void) {
  useEffect(() => {
    if (!isMissing) {
      return;
    }
    const timer = window.setTimeout(reload, 15_000);
    window.addEventListener("online", reload);
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener("online", reload);
    };
  }, [isMissing, reload]);
}
