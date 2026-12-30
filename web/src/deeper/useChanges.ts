import { useCallback, useRef, useState } from "react";

import type { Outcome, RunRequest } from "../runs/run";
import { useRun } from "../runs/useRun";
import type { Running } from "../workspace/execution";

export interface Changes {
  /** By the position of the column. */
  outcomes: ReadonlyMap<number, Outcome>;
  /** The column whose query runs now, or waits for its place. */
  current: number | undefined;
  running: Running | undefined;
  /** Starts anew, one column after another. */
  begin: (columns: readonly number[], requestFor: (column: number) => RunRequest) => void;
  /** One more column, which comes next. */
  add: (column: number, requestFor: (column: number) => RunRequest) => void;
  stop: () => void;
}

/** Compares by several columns, with one query at a time. After one that failed or was stopped, the others wait to be chosen. */
export function useChanges(connectionId: string): Changes {
  const {
    answer: { execution },
    start,
    cancel,
  } = useRun();
  const [outcomes, setOutcomes] = useState<ReadonlyMap<number, Outcome>>(new Map());
  const [current, setCurrent] = useState<number>();
  const waiting = useRef<readonly number[]>([]);
  const round = useRef(0);

  const work = useCallback(
    async (requestFor: (column: number) => RunRequest) => {
      round.current++;
      const own = round.current;
      for (;;) {
        const [next, ...others] = waiting.current;
        if (next === undefined) {
          setCurrent(undefined);
          return;
        }
        waiting.current = others;
        setCurrent(next);
        const outcome = await start(requestFor(next), { connectionId, query: "", values: {} });
        if (outcome === undefined || round.current !== own) {
          return; // Another round began.
        }
        setOutcomes((before) => new Map(before).set(next, outcome));
        if (outcome.state !== "succeeded") {
          waiting.current = [];
        }
      }
    },
    [connectionId, start],
  );

  const begin = useCallback<Changes["begin"]>(
    (columns, requestFor) => {
      waiting.current = columns;
      setOutcomes(new Map());
      void work(requestFor);
    },
    [work],
  );
  const isBusy = current !== undefined;
  const add = useCallback<Changes["add"]>(
    (column, requestFor) => {
      waiting.current = [column, ...waiting.current.filter((each) => each !== column)];
      if (!isBusy) {
        void work(requestFor);
      }
    },
    [isBusy, work],
  );
  const stop = useCallback(() => {
    waiting.current = [];
    cancel();
  }, [cancel]);
  return { outcomes, current, running: execution.state === "running" ? execution : undefined, begin, add, stop };
}
