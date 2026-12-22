import { useCallback, useEffect, useRef, useState } from "react";

import type { Question } from "../api/types";
import { useSession } from "../session/session";
import type { Execution } from "../workspace/execution";
import { type Asked, outdatedBy } from "../runs/answer";
import { type RunRequest, run } from "../runs/run";

/**
 * Browsers open six connections to a server, and Plotgres runs six queries of a
 * dashboard at once. Four leave room for everything else on the page.
 */
export const parallelCards = 4;

export interface CardJob extends RunRequest {
  /** Identifies the card. */
  key: string;
  about: Asked;
}

/** The last answer, which stays while the card is refreshed. */
export interface CardRun {
  execution: Execution;
  about: Asked;
  refreshing: boolean;
}

/** What a card asks: its question with the default values. */
export const askedBy = ({ connection, version }: Pick<Question, "connection" | "version">): Asked =>
  ({ connectionId: connection.id, query: version, values: {} });

/** A run without its answer, if that is about another version of the question or another connection. */
export const runFor = (run: CardRun | undefined, question: Question): CardRun | undefined =>
  run !== undefined && outdatedBy(run.about, { connectionId: question.connection.id, query: question.version }) !== undefined ? undefined : run;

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
        for (const { key, about } of jobs) {
          next.set(key, { ...(before.get(key) ?? { execution: { state: "running", startedAt }, about }), refreshing: true });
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
            setRuns((before) => new Map(before).set(job.key, { execution, about: job.about, refreshing: false }));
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

  /** Ends the runs of cards that are not shown any more, and forgets their answers. */
  const stop = useCallback((isGone: (key: string) => boolean) => {
    const { queue } = work.current;
    queue.splice(0, queue.length, ...queue.filter(({ key }) => !isGone(key)));
    for (const [key, controller] of latest.current) {
      if (isGone(key)) {
        controller.abort();
        latest.current.delete(key);
      }
    }
    setRuns((before) => ([...before.keys()].some(isGone) ? new Map([...before].filter(([key]) => !isGone(key))) : before));
  }, []);

  return { runs, start, stop, finishedAt, running: [...runs.values()].some(({ refreshing }) => refreshing) };
}
