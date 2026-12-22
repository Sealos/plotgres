import { useCallback, useEffect, useRef, useState } from "react";

import type { Question } from "../api/types";
import { useSession } from "../session/session";
import type { Execution } from "../workspace/execution";
import { type Asked, outdatedBy, ranFrom } from "../runs/answer";
import { type Outcome, type RunRequest, run } from "../runs/run";

/** One person can run three queries at once on a connection with the usual five places. */
export const parallelCards = 3;

/**
 * How often a card is tried again if it waited too long for other queries of the same
 * person. This happens on a connection with fewer places, or if other tabs run queries.
 * The server lets each try wait for some seconds.
 */
export const maxRetries = 5;

const ownLimits: readonly (string | undefined)[] = ["principal", "principal_connection"];
const waitedForOwn = (execution: Execution) => execution.state === "failed" && ownLimits.includes(execution.error.limit);

export interface CardJob extends RunRequest {
  /** Identifies the card. */
  key: string;
  /** As this page knows it. */
  question: Question;
}

/** The last answer, which stays while the card is refreshed. */
export interface CardRun {
  execution: Execution;
  about: Asked;
  /** The one that ran, loaded again if it was newer than what the page knew. */
  question: Question;
  refreshing: boolean;
}

/** What a card asks: its question with the default values. */
export const askedBy = ({ connection, version }: Pick<Question, "connection" | "version">): Asked =>
  ({ connectionId: connection.id, query: version, values: {} });

/** The question that a card shows: its own, or that of its answer if it is newer. */
export const newestQuestion = (question: Question, run: CardRun | undefined): Question =>
  run?.question.id === question.id && run.question.version > question.version ? run.question : question;

/** A run without its answer, if that is about another version of the question or another connection. */
export const runFor = (run: CardRun | undefined, question: Question): CardRun | undefined =>
  run !== undefined && outdatedBy(run.about, { connectionId: question.connection.id, query: question.version }) !== undefined ? undefined : run;

/** Runs the queries of cards, a few at a time. One that fails does not stop the others. */
export function useCardRuns() {
  const { api } = useSession();
  const [runs, setRuns] = useState<ReadonlyMap<string, CardRun>>(new Map());
  /** When the last answer arrived. */
  const [finishedAt, setFinishedAt] = useState<number>();
  const work = useRef({ queue: [] as (CardJob & { controller: AbortController; retries: number })[], active: 0 });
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

  /** Runs a card. The rows count only together with the question that they answer. */
  const runCard = useCallback(async ({ question, path, body }: CardJob, signal: AbortSignal): Promise<Omit<CardRun, "refreshing">> => {
    const asked = askedBy(question);
    let about = asked;
    const execution = await run(api, { path, body }, signal, { onSource: (source) => { about = ranFrom(asked, source); } });
    if (about.query === asked.query || signal.aborted) {
      return { execution, about, question };
    }
    const changed: Outcome = { state: "failed", error: { message: "The question of this card was changed just now. Refresh to see its answer." } };
    try {
      const newer = await api.request<Question>(`/api/questions/${question.id}`, { signal });
      return newer.version === about.query ? { execution, about, question: newer } : { execution: changed, about: askedBy(newer), question: newer };
    } catch {
      return { execution: changed, about: asked, question };
    }
  }, [api]);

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
        queue.push({ ...job, controller, retries: maxRetries });
      }
      const startedAt = performance.now();
      setRuns((before) => {
        const next = new Map(before);
        for (const { key, question } of jobs) {
          next.set(key, { ...(before.get(key) ?? { execution: { state: "running", startedAt }, about: askedBy(question), question }), refreshing: true });
        }
        return next;
      });

      const runNext = () => {
        const job = work.current.active < parallelCards ? queue.shift() : undefined;
        if (job === undefined) {
          return;
        }
        work.current.active++;
        void runCard(job, job.controller.signal).then((answer) => {
          work.current.active--;
          const isLatest = latest.current.get(job.key) === job.controller;
          if (isLatest && job.retries > 0 && waitedForOwn(answer.execution)) {
            queue.unshift({ ...job, retries: job.retries - 1 });
            if (work.current.active > 0) {
              return; // The next one of them that ends makes room, and starts it.
            }
          } else if (isLatest) {
            setRuns((before) => new Map(before).set(job.key, { ...answer, refreshing: false }));
            setFinishedAt(Date.now());
          }
          runNext();
        });
        runNext();
      };
      runNext();
    },
    [runCard],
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
