import { useEffect, useRef, useState } from "react";

/** Asks the browser for the whole screen. It allows that only right after a click or a key. Not every phone can do it: then the page is alone in the window. */
export function enterFullScreen() {
  const root = document.documentElement as Partial<Pick<HTMLElement, "requestFullscreen">>;
  root.requestFullscreen?.().catch(() => undefined);
}

/** While `on`, Escape leaves the full screen, whether the browser or only this page has it. */
export function useFullScreen(on: boolean, leave: () => void) {
  const latest = useRef(leave);
  useEffect(() => { latest.current = leave; });
  useEffect(() => {
    if (!on) {
      return;
    }
    // The browser keeps the key for itself while it shows the whole screen, and only says that this ended.
    const onChange = () => {
      if (document.fullscreenElement == null) {
        latest.current();
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !event.defaultPrevented && document.querySelector("dialog[open]") === null) {
        latest.current();
      }
    };
    document.addEventListener("fullscreenchange", onChange);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("fullscreenchange", onChange);
      document.removeEventListener("keydown", onKeyDown);
      // null in browsers that have it, and undefined in others.
      if (document.fullscreenElement != null) {
        document.exitFullscreen().catch(() => undefined);
      }
    };
  }, [on]);
}

/** Keeps the screen from going dark, where the browser can do that: it needs HTTPS, or localhost. */
export function useAwake() {
  useEffect(() => {
    const { wakeLock } = navigator as { wakeLock?: WakeLock };
    if (wakeLock === undefined) {
      return;
    }
    let lock: WakeLockSentinel | undefined;
    let isOver = false;
    const ask = () => {
      // The browser ends it whenever the page is hidden.
      if (document.visibilityState === "visible" && (lock === undefined || lock.released)) {
        wakeLock.request("screen").then((next) => {
          if (isOver) {
            void next.release();
          } else {
            lock = next;
          }
        }, () => undefined); // Such as when the battery is low.
      }
    };
    ask();
    document.addEventListener("visibilitychange", ask);
    return () => {
      isOver = true;
      document.removeEventListener("visibilitychange", ask);
      void lock?.release();
    };
  }, []);
}

/** Whether the browser has any network. It says nothing about the server. */
export function useOnline(): boolean {
  const [online, setOnline] = useState(navigator.onLine);
  useEffect(() => {
    const update = () => { setOnline(navigator.onLine); };
    window.addEventListener("online", update);
    window.addEventListener("offline", update);
    return () => {
      window.removeEventListener("online", update);
      window.removeEventListener("offline", update);
    };
  }, []);
  return online;
}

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

/** The time, again and again. */
export function useNow(everyMs: number): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = window.setInterval(() => { setNow(Date.now()); }, everyMs);
    return () => { window.clearInterval(timer); };
  }, [everyMs]);
  return now;
}
