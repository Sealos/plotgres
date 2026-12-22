import { useCallback, useEffect, useRef, useState } from "react";

import { useSession } from "../session/session";
import type { Execution } from "../workspace/execution";
import { type Outcome, run, type RunRequest } from "./run";

/** Runs one query at a time and has its state. Leaving the page cancels it. */
export function useRun() {
  const { api } = useSession();
  const [execution, setExecution] = useState<Execution>({ state: "idle" });
  const running = useRef<AbortController>(undefined);
  useEffect(() => () => { running.current?.abort(); }, []);

  /**
   * Resolves with the outcome, or undefined if another run replaced this one. `finish`
   * can turn the outcome into another state, such as that before the run.
   */
  const start = useCallback(
    async (request: RunRequest, finish: (outcome: Outcome) => Execution = (outcome) => outcome) => {
      running.current?.abort();
      const controller = new AbortController();
      running.current = controller;
      const startedAt = performance.now();
      setExecution({ state: "running", startedAt });
      const outcome = await run(api, request, controller.signal, (result) => {
        if (running.current === controller) {
          setExecution({ state: "running", startedAt, result });
        }
      });
      if (running.current !== controller) {
        return undefined;
      }
      running.current = undefined;
      setExecution(finish(outcome));
      return outcome;
    },
    [api],
  );
  const cancel = useCallback(() => { running.current?.abort(); }, []);
  /** Forgets the last result, which is about something else now. */
  const reset = useCallback(() => {
    running.current?.abort();
    running.current = undefined;
    setExecution({ state: "idle" });
  }, []);
  return { execution, start, cancel, reset };
}
