import { useCallback, useEffect, useRef, useState } from "react";

import type { Question } from "../api/types";
import { useSession } from "../session/session";
import { type Execution, nowWaiting, type Waiting } from "../workspace/execution";
import { type Asked, outdatedBy, ranFrom } from "../runs/answer";
import { type Outcome, type RunRequest, run, type Source, type StoredInfo } from "../runs/run";
import { distanceOf, type Distances, distancesFromScreen } from "./onScreen";
import { sameValues } from "./values";

/**
 * How many cards run at once on one connection. One person can run three queries there if it
 * has the usual five places. Where there are fewer, the server lets the others wait for them.
 */
export const parallelCards = 3;

/** On all connections together. Browsers open six to a server without HTTP/2, and one stays free for the rest of the page. */
export const parallelInAll = 5;

/**
 * The same over HTTP/2, where requests share one connection: as many as the server runs at once for one person of one dashboard, see
 * MaxPerDashboard in internal/query. More would only wait there, and the cards could not change their order any more.
 */
export const parallelMultiplexed = 6;

/** Whether this page came over a connection that many requests can share. */
function isMultiplexed(): boolean {
  const [page] = performance.getEntriesByType("navigation") as readonly Partial<PerformanceNavigationTiming>[];
  return /^h[23]/.test(page?.nextHopProtocol ?? "");
}

export interface CardJob extends RunRequest {
  /** Identifies the card. */
  key: string;
  /** As this page knows it. */
  question: Question;
  /** What the filters give its parameters. */
  values?: Readonly<Record<string, string>>;
  /** Of the dashboard whose card it is. */
  version?: number;
}

type StartedJob = CardJob & { controller: AbortController };

/** The last answer, which stays while the card is refreshed. */
export interface CardRun {
  execution: Execution;
  about: Asked;
  /** The one that ran, loaded again if it was newer than what the page knew. */
  question: Question;
  refreshing: boolean;
  /** There if the rows were stored before. */
  stored?: StoredInfo | undefined;
  /** See Source. */
  periods?: Source["periods"];
  /** Whether the answer is for other values of the filters than those that are asked for now. */
  outdated?: boolean;
  /** The version of the dashboard that it was for. */
  version?: number | undefined;
}

/** The same card, without a stored result. */
export const asFresh = (job: CardJob): CardJob => ({ ...job, body: { ...job.body, stored: false } });

/** The same card, when the dashboard refreshes by itself. The history has these apart. */
export const asRepeated = (job: CardJob): CardJob => ({ ...job, body: { ...job.body, refresh: true } });

/** What a card asks: its question with the values of the filters. */
export const askedBy = (
  { connection, version }: Pick<Question, "connection" | "version">,
  values: Asked["values"] = {},
): Asked => ({ connectionId: connection.id, query: version, values });

/** The question that a card shows: its own, or that of its answer if it is newer. */
export const newestQuestion = (question: Question, run: CardRun | undefined): Question =>
  run?.question.id === question.id && run.question.version > question.version ? run.question : question;

/** A run without its answer, if that is about another version of the question or another connection. */
export const runFor = (run: CardRun | undefined, question: Question): CardRun | undefined =>
  run !== undefined &&
  outdatedBy(run.about, { connectionId: question.connection.id, query: question.version }) !== undefined
    ? undefined
    : run;

/**
 * Takes the job that is next out of the queue. Cards on the screen go first. Among them, and among the others, the
 * connection with the fewest running goes first, so that the cards of one that is slow do not hold up all others,
 * and then what is nearest to the screen.
 */
export function takeNext<Job extends CardJob>(
  queue: Job[],
  active: ReadonlySet<Job>,
  look: () => Distances,
): Job | undefined {
  if (active.size >= (isMultiplexed() ? parallelMultiplexed : parallelInAll)) {
    return undefined;
  }
  const running = new Map<string, number>();
  for (const { question } of active) {
    running.set(question.connection.id, (running.get(question.connection.id) ?? 0) + 1);
  }
  const possible = queue.flatMap(({ key, question }, index) => {
    const count = running.get(question.connection.id) ?? 0;
    return count < parallelCards ? [{ index, key, count }] : [];
  });
  const distances: Distances = possible.length > 1 ? look() : new Map();
  let best: { index: number; order: readonly number[] } | undefined;
  for (const { index, key, count } of possible) {
    const distance = distanceOf(distances, key);
    const order = [distance === 0 ? 0 : 1, count, distance];
    if (best === undefined || isBefore(order, best.order)) {
      best = { index, order };
    }
  }
  return best && queue.splice(best.index, 1)[0];
}

/** Whether the first number that differs is lower. */
function isBefore(one: readonly number[], other: readonly number[]): boolean {
  const at = one.findIndex((value, index) => value !== other[index]);
  return at >= 0 && (one[at] ?? 0) < (other[at] ?? 0);
}

/** Runs the queries of cards, a few at a time, and first those on the screen. One that fails does not stop the others. */
export function useCardRuns() {
  const { api } = useSession();
  const [runs, setRuns] = useState<ReadonlyMap<string, CardRun>>(new Map());
  /** When the last answer arrived. */
  const [finishedAt, setFinishedAt] = useState<number>();
  const work = useRef({ queue: [] as StartedJob[], active: new Set<StartedJob>() });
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
  const runCard = useCallback(
    async (
      { question, path, body, values }: CardJob,
      signal: AbortSignal,
      onState: (waiting: Waiting | undefined) => void,
    ): Promise<Omit<CardRun, "refreshing">> => {
      const asked = askedBy(question, values);
      let about = asked;
      let stored: StoredInfo | undefined;
      let periods: Source["periods"];
      const execution = await run(api, { path, body }, signal, {
        onSource: (source) => {
          about = ranFrom(asked, source);
          ({ stored, periods } = source);
        },
        onState,
      });
      if (about.query === asked.query || signal.aborted) {
        return { execution, about, question, stored, periods };
      }
      const changed: Outcome = {
        state: "failed",
        error: { message: "The question of this card was changed just now. Refresh to see its result." },
      };
      try {
        const newer = await api.request<Question>(`/api/questions/${question.id}`, { signal });
        return newer.version === about.query
          ? { execution, about, question: newer, stored, periods }
          : { execution: changed, about: askedBy(newer, values), question: newer };
      } catch {
        return { execution: changed, about: asked, question };
      }
    },
    [api],
  );

  const start = useCallback(
    (jobs: readonly CardJob[]) => {
      const { queue, active } = work.current;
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
      const runNext = () => {
        const job = takeNext(queue, active, distancesFromScreen);
        if (job === undefined) {
          return;
        }
        active.add(job);
        const isLatest = () => latest.current.get(job.key) === job.controller;
        const onState = (waiting: Waiting | undefined) => {
          if (!isLatest()) {
            return;
          }
          setRuns((before) => {
            const last = before.get(job.key);
            // The last answer of a card stays while it is refreshed.
            return last?.execution.state === "running" && last.execution.waiting !== waiting
              ? new Map(before).set(job.key, { ...last, execution: nowWaiting(last.execution, waiting) })
              : before;
          });
        };
        void runCard(job, job.controller.signal, onState).then((answer) => {
          active.delete(job);
          if (isLatest()) {
            setRuns((before) => new Map(before).set(job.key, { ...answer, refreshing: false, version: job.version }));
            setFinishedAt(Date.now());
          }
          runNext();
        });
        runNext();
      };
      runNext();

      const startedAt = performance.now();
      const queued = new Set(queue.map(({ key }) => key));
      setRuns((before) => {
        const next = new Map(before);
        for (const { key, question, values } of jobs) {
          const known = before.get(key);
          // The card does not show an answer to an earlier version, so there is none to keep.
          const last = runFor(known, newestQuestion(question, known));
          const hasAnswer = last?.execution.state === "succeeded" || last?.execution.state === "failed";
          next.set(
            key,
            hasAnswer
              ? { ...last, refreshing: true, outdated: !sameValues(last.about.values, values) }
              : {
                  // One that is still in the queue here waits like one that the server lets wait.
                  execution: { state: "running", startedAt, waiting: queued.has(key) ? "own" : undefined },
                  about: askedBy(question, values),
                  question,
                  refreshing: true,
                },
          );
        }
        return next;
      });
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
    setRuns((before) =>
      [...before.keys()].some(isGone) ? new Map([...before].filter(([key]) => !isGone(key))) : before,
    );
  }, []);

  /** Ends all runs. Cards that had an answer keep it. */
  const cancel = useCallback(() => {
    work.current.queue.length = 0;
    for (const controller of latest.current.values()) {
      controller.abort();
    }
    latest.current.clear();
    setRuns(
      (before) =>
        new Map(
          [...before].map(([key, run]) => [
            key,
            {
              ...run,
              refreshing: false,
              execution: run.execution.state === "running" ? { state: "cancelled" } : run.execution,
            },
          ]),
        ),
    );
  }, []);

  return { runs, start, stop, cancel, finishedAt, running: [...runs.values()].some(({ refreshing }) => refreshing) };
}
