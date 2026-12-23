import { useCallback, useEffect, useRef, useState } from "react";

import { useSession } from "../session/session";
import { nowWaiting, type Running } from "../workspace/execution";
import { type Answer, type Asked, ranFrom } from "./answer";
import { type Outcome, run, type RunRequest } from "./run";

const nothing: Answer = { execution: { state: "idle" } };

/** Runs one query at a time and has its answer. Leaving the page cancels it. */
export function useRun() {
  const { api } = useSession();
  const [answer, setAnswer] = useState(nothing);
  const running = useRef<AbortController>(undefined);
  useEffect(() => () => { running.current?.abort(); }, []);

  /**
   * Resolves with the outcome, or undefined if another run replaced this one. `finish`
   * can turn the outcome into another answer, such as that before the run.
   */
  const start = useCallback(
    async (request: RunRequest, asked: Asked, finish?: (outcome: Outcome) => Answer) => {
      let about = asked;
      running.current?.abort();
      const controller = new AbortController();
      running.current = controller;
      let execution: Running = { state: "running", startedAt: performance.now() };
      const show = (next: Running) => {
        execution = next;
        if (running.current === controller) {
          setAnswer({ execution, about });
        }
      };
      show(execution);
      const outcome = await run(api, request, controller.signal, {
        onSource: (source) => {
          about = ranFrom(asked, source);
          show(execution);
        },
        onState: (waiting) => {
          if (waiting !== execution.waiting) {
            show(nowWaiting(execution, waiting));
          }
        },
        onProgress: (result) => { show({ ...execution, result }); },
      });
      if (running.current !== controller) {
        return undefined;
      }
      running.current = undefined;
      setAnswer(finish?.(outcome) ?? { execution: outcome, about });
      return outcome;
    },
    [api],
  );
  const cancel = useCallback(() => { running.current?.abort(); }, []);
  /** Forgets the last answer, which is about something else now. */
  const reset = useCallback(() => {
    running.current?.abort();
    running.current = undefined;
    setAnswer(nothing);
  }, []);
  return { answer, start, cancel, reset };
}
