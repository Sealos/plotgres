import { useCallback, useEffect, useRef, useState } from "react";

import type { Question } from "../api/types";
import { useSession } from "../session/session";
import type { Execution } from "../workspace/execution";
import { type Asked, outdatedBy, ranFrom } from "../runs/answer";
import { type Outcome, type RunRequest, run, type StoredInfo } from "../runs/run";

/**
 * Browsers open six connections to a server, and Plotgres runs six queries of a
 * dashboard at once. Four leave room for everything else on the page.
 */
export const parallelCards = 4;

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

/** The last answer, which stays while the card is refreshed. */
export interface CardRun {
  execution: Execution;
  about: Asked;
  /** The one that ran, loaded again if it was newer than what the page knew. */
  question: Question;
  refreshing: boolean;
  /** There if the rows were stored before. */
  stored?: StoredInfo | undefined;
  /** Whether the answer is for other values of the filters than those that are asked for now. */
  outdated?: boolean;
  /** The version of the dashboard that it was for. */
  version?: number | undefined;
}

/** The same card, without a stored result. */
export const asFresh = (job: CardJob): CardJob => ({ ...job, body: { ...job.body, stored: false } });

/** What a card asks: its question with the values of the filters. */
export const askedBy = ({ connection, version }: Pick<Question, "connection" | "version">, values: Asked["values"] = {}): Asked =>
  ({ connectionId: connection.id, query: version, values });

/** Whether two cards get the same values from the filters. */
export const sameValues = (a: Asked["values"] = {}, b: Asked["values"] = {}): boolean => {
  const names = Object.keys(a);
  return names.length === Object.keys(b).length && names.every((name) => Object.hasOwn(b, name) && a[name] === b[name]);
};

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

  /** Runs a card. The rows count only together with the question that they answer. */
  const runCard = useCallback(async ({ question, path, body, values }: CardJob, signal: AbortSignal): Promise<Omit<CardRun, "refreshing">> => {
    const asked = askedBy(question, values);
    let about = asked;
    let stored: StoredInfo | undefined;
    const execution = await run(api, { path, body }, signal, {
      onSource: (source) => {
        about = ranFrom(asked, source);
        ({ stored } = source);
      },
    });
    if (about.query === asked.query || signal.aborted) {
      return { execution, about, question, stored };
    }
    const changed: Outcome = { state: "failed", error: { message: "The question of this card was changed just now. Refresh to see its answer." } };
    try {
      const newer = await api.request<Question>(`/api/questions/${question.id}`, { signal });
      return newer.version === about.query ? { execution, about, question: newer, stored } : { execution: changed, about: askedBy(newer, values), question: newer };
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
        queue.push({ ...job, controller });
      }
      const startedAt = performance.now();
      setRuns((before) => {
        const next = new Map(before);
        for (const { key, question, values } of jobs) {
          const last = before.get(key) ?? { execution: { state: "running", startedAt }, about: askedBy(question, values), question };
          next.set(key, { ...last, refreshing: true, outdated: !sameValues(last.about.values, values) });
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
          if (latest.current.get(job.key) === job.controller) {
            setRuns((before) => new Map(before).set(job.key, { ...answer, refreshing: false, version: job.version }));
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
