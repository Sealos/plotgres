/*
 * People go on working while a request runs. An answer that arrives late may only change
 * what nobody changed since, and only if nothing newer took its place:
 *
 *   const signal = latest.begin();
 *   const answer = await api.request(path, { signal });
 *   if (signal.aborted) return;
 *
 * Do not give the signal to a request that changes something: the server goes on with it
 * anyway, so its answer is still worth telling.
 */
import { useCallback, useEffect, useRef, useState } from "react";
import { type NavigateOptions, useNavigate } from "react-router";

export interface Latest {
  /** Starts something that replaces what was started before. Its signal is aborted once the answer does not count any more. */
  begin: () => AbortSignal;
  /** What was started does not count any more, for example because a dialog was closed. */
  stop: () => void;
}

/** Only the last thing that was started counts, and nothing once the component is gone. */
export function useLatest(): Latest {
  const [latest] = useState<Latest>(() => {
    let running: AbortController | undefined;
    const stop = () => {
      running?.abort();
    };
    return {
      begin: () => {
        stop();
        running = new AbortController();
        return running.signal;
      },
      stop,
    };
  });
  useEffect(() => latest.stop, [latest]);
  return latest;
}

/** Goes to another page, unless the person already left this one. */
export function usePageNavigate() {
  const navigate = useNavigate();
  const open = useRef(true);
  useEffect(() => {
    open.current = true;
    return () => {
      open.current = false;
    };
  }, []);
  return useCallback(
    async (to: string, options?: NavigateOptions) => {
      if (open.current) {
        await navigate(to, options);
      }
    },
    [navigate],
  );
}

/**
 * Call it when a button is pressed that goes away once the answer arrives. What it returns
 * then moves the focus, unless the person moved it meanwhile.
 */
export function holdFocus(): (to: HTMLElement | null) => void {
  const pressed = document.activeElement;
  return (to) => {
    if (document.activeElement === pressed || document.activeElement === document.body) {
      to?.focus();
    }
  };
}

/** What was stored replaces what was sent. Fields that somebody changed meanwhile stay. */
export function settle<T extends object>(current: T, sent: T, stored: Partial<T>): T {
  const next = { ...current };
  for (const key of Object.keys(stored) as (keyof T)[]) {
    if (current[key] === sent[key]) {
      Object.assign(next, { [key]: stored[key] });
    }
  }
  return next;
}
