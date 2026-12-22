import { useEffect } from "react";

import { useSession } from "../session/session";

interface AutoRefresh {
  /** null never refreshes. */
  seconds: number | null;
  /** While a refresh runs. The time counts from its end, so slow queries do not pile up. */
  busy: boolean;
  refresh: () => void;
}

/** Refreshes again and again while the page is visible. A page that was hidden for longer does so when it returns. */
export function useAutoRefresh({ seconds, busy, refresh }: AutoRefresh) {
  const { ended } = useSession();
  useEffect(() => {
    if (seconds === null || busy || ended) {
      return;
    }
    let due = false;
    const refreshIfVisible = () => {
      if (due && document.visibilityState === "visible") {
        due = false;
        refresh();
      }
    };
    const timer = window.setTimeout(() => {
      due = true;
      refreshIfVisible();
    }, seconds * 1000);
    document.addEventListener("visibilitychange", refreshIfVisible);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", refreshIfVisible);
    };
  }, [seconds, busy, ended, refresh]);
}
