import { useCallback, useEffect, useRef, useState } from "react";

import { isAborted } from "../api/errors";
import { toApiError } from "../api/failures";
import { sameValues } from "../dashboards/values";
import { toSentValue } from "../sql/several";
import type { Door } from "./door";
import { isExpired, isGone, runShared, type SharedAnswer, type SharedCard, type SharedDashboard } from "./api";

/** All visitors of a link share a small number of places, so more would only wait. */
const parallel = 2;

export interface CardState {
  /** The last one. It stays while the card is loaded again. */
  answer?: SharedAnswer;
  error?: string;
  loading: boolean;
  /** Those of the filters that it was asked with. */
  values: Readonly<Record<string, string>>;
}

const valuesOf = (card: SharedCard, values: Readonly<Record<string, string>>) =>
  Object.fromEntries(card.filters.flatMap((name) => (Object.hasOwn(values, name) ? [[name, values[name] ?? ""]] : [])));

interface Options {
  door: Door;
  dashboard: SharedDashboard;
  values: Readonly<Record<string, string>>;
  /** The link stopped working, or the dashboard is another one now. */
  onOutdated: () => void;
}

/** Runs the cards of a public link, a few at a time: all when the dashboard arrives, and then those whose filters change. */
export function useSharedCards({ door, dashboard, values, onOutdated }: Options) {
  const [states, setStates] = useState<ReadonlyMap<string, CardState>>(new Map());
  const work = useRef({ queue: [] as (() => Promise<void>)[], active: 0, current: new Map<string, AbortController>() });
  const last = useRef<{ dashboard: SharedDashboard; values: Options["values"] }>(undefined);

  useEffect(() => {
    const { current, queue } = work.current;
    return () => {
      queue.length = 0;
      for (const controller of current.values()) {
        controller.abort();
      }
      current.clear();
      last.current = undefined;
    };
  }, []);

  const runNext = useCallback(() => {
    const { queue } = work.current;
    while (work.current.active < parallel) {
      const next = queue.shift();
      if (next === undefined) {
        return;
      }
      work.current.active++;
      void next().finally(() => {
        work.current.active--;
        runAgain.current();
      });
    }
  }, []);
  const runAgain = useRef(runNext);

  const start = useCallback((card: SharedCard, given: Readonly<Record<string, string>>) => {
    const { queue, current } = work.current;
    current.get(card.key)?.abort();
    const controller = new AbortController();
    const { signal } = controller;
    const sent = Object.fromEntries(Object.entries(given).map(([name, value]) => [name, toSentValue(value, dashboard.filters.find((filter) => filter.name === name)?.multiple)]));
    current.set(card.key, controller);
    setStates((before) => {
      const known = before.get(card.key);
      return new Map(before).set(card.key, { ...(known?.answer === undefined ? {} : { answer: known.answer }), loading: true, values: given });
    });
    queue.push(async () => {
      if (signal.aborted) {
        return;
      }
      try {
        const answer = await runShared(door, card.key, { version: dashboard.version, filters: sent }, signal);
        signal.throwIfAborted();
        setStates((before) => new Map(before).set(card.key, { answer, loading: false, values: given }));
      } catch (error) {
        if (isAborted(error, signal)) {
          return;
        }
        const { code, message } = toApiError(error);
        setStates((before) => new Map(before).set(card.key, { error: message, loading: false, values: given }));
        if (isGone(error) || isExpired(error) || code === "dashboard_changed") {
          onOutdated();
        }
      }
    });
  }, [door, dashboard, onOutdated]);

  useEffect(() => {
    const before = last.current;
    last.current = { dashboard, values };
    for (const card of dashboard.cards) {
      const next = valuesOf(card, values);
      if (card.kind === "question" && (before?.dashboard !== dashboard || !sameValues(valuesOf(card, before.values), next))) {
        start(card, next);
      }
    }
    runNext();
  }, [dashboard, values, start, runNext]);

  return states;
}
