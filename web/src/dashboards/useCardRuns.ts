import { useCallback, useEffect, useRef, useState } from "react";

import { useSession } from "../session/session";
import { type RunRequest, run } from "../runs/run";
import type { Execution } from "../workspace/execution";

/**
 * Browsers open six connections to a server, and Plotgres runs six queries of a
 * dashboard at once. Four leave room for everything else on the page.
 */
export const parallelCards = 4;

export interface CardJob extends RunRequest {
  /** Identifies the card. */
  key: string;
}

export interface CardRun {
  /** The last answer, which stays while the card is refreshed. */
  execution: Execution;
  refreshing: boolean;
}

/** Runs the queries of cards, a few at a time. One that fails does not stop the others. */
export function useCardRuns() {
  const { api } = useSession();
  const [runs, setRuns] = useState<ReadonlyMap<string, CardRun>>(new Map());
  /** When the last answer arrived. */
  const [finishedAt, setFinishedAt] = useState<number>();
  const work = useRef({ queue: [] as (CardJob & { controller: AbortController })[], active: 0 });
  const latest = useRef(new Map<string, AbortController>());

  useEffect(() => {
    const current = latest.current;
    const { queue } = work.current;
    return () => {
      queue.length = 0;
      for (const controller of current.values()) {
        controller.abort();
      }
      current.clear();
    };
  }, []);

  const start = useCallback(
    (jobs: readonly CardJob[]) => {
      const { queue } = work.current;
      const keys = new Set(jobs.map(({ key }) => key));
      for (let index = queue.length - 1; index >= 0; index--) {
        if (keys.has(queue[index]?.key ?? "")) {
          queue.splice(index, 1);
        }
      }
      for (const job of jobs) {
        latest.current.get(job.key)?.abort();
        const controller = new AbortController();
        latest.current.set(job.key, controller);
        queue.push({ ...job, controller });
      }
      const startedAt = performance.now();
      setRuns((before) => {
        const next = new Map(before);
        for (const key of keys) {
          const known = before.get(key)?.execution;
          next.set(key, { execution: known ?? { state: "running", startedAt }, refreshing: true });
        }
        return next;
      });

      const runNext = () => {
        const job = work.current.active < parallelCards ? queue.shift() : undefined;
        if (job === undefined) {
          return;
        }
        work.current.active++;
        void run(api, job, job.controller.signal).then((execution) => {
          work.current.active--;
          if (latest.current.get(job.key) === job.controller) {
            setRuns((before) => new Map(before).set(job.key, { execution, refreshing: false }));
            setFinishedAt(Date.now());
          }
          runNext();
        });
        runNext();
      };
      runNext();
    },
    [api],
  );

  return { runs, start, finishedAt, running: [...runs.values()].some(({ refreshing }) => refreshing) };
}
