import { useCallback, useEffect, useRef, useState } from "react";

import { isAborted } from "../api/errors";
import { toApiError } from "../api/failures";
import { distancesFromScreen, takeNearest } from "../dashboards/onScreen";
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
  /** Those on the open tab. Only they ask for their rows. */
  cards: readonly SharedCard[];
  values: Readonly<Record<string, string>>;
  /** The link stopped working, or the dashboard is another one now. */
  onOutdated: () => void;
}

/** Runs the cards of a public link, a few at a time, and first those on the screen: all on the open tab when the dashboard arrives, and then those whose filters change or whose tab opens. */
export function useSharedCards({ door, dashboard, cards, values, onOutdated }: Options) {
  const [states, setStates] = useState<ReadonlyMap<string, CardState>>(new Map());
  const work = useRef({
    queue: [] as { key: string; run: () => Promise<void> }[],
    active: 0,
    current: new Map<string, AbortController>(),
    running: new Map<string, AbortController>(),
  });
  /** What each card was asked with last, for this dashboard. */
  const last = useRef<{ dashboard: SharedDashboard; asked: Map<string, Options["values"]> }>(undefined);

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
      const next = takeNearest(queue, distancesFromScreen);
      if (next === undefined) {
        return;
      }
      work.current.active++;
      void next.run().finally(() => {
        work.current.active--;
        runAgain.current();
      });
    }
  }, []);
  const runAgain = useRef(runNext);

  const start = useCallback(
    (card: SharedCard, given: Readonly<Record<string, string>>) => {
      const { queue, current } = work.current;
      current.get(card.key)?.abort();
      const controller = new AbortController();
      const { signal } = controller;
      const sent = Object.fromEntries(
        Object.entries(given).map(([name, value]) => [
          name,
          toSentValue(value, dashboard.filters.find((filter) => filter.name === name)?.multiple),
        ]),
      );
      current.set(card.key, controller);
      const { running } = work.current;
      running.set(card.key, controller);
      const done = () => {
        if (running.get(card.key) === controller) {
          running.delete(card.key);
        }
      };
      setStates((before) => {
        const known = before.get(card.key);
        return new Map(before).set(card.key, {
          ...(known?.answer === undefined ? {} : { answer: known.answer }),
          loading: true,
          values: given,
        });
      });
      // An entry from before would wait until its card is the nearest one. A page that is loaded again all the time would collect them.
      const before = queue.findIndex(({ key }) => key === card.key);
      if (before >= 0) {
        queue.splice(before, 1);
      }
      queue.push({
        key: card.key,
        run: async () => {
          if (signal.aborted) {
            return;
          }
          try {
            const answer = await runShared(door, card.key, { version: dashboard.version, filters: sent }, signal);
            signal.throwIfAborted();
            done();
            setStates((before) => new Map(before).set(card.key, { answer, loading: false, values: given }));
          } catch (error) {
            if (isAborted(error, signal)) {
              return;
            }
            done();
            const { code, message } = toApiError(error);
            setStates((before) => new Map(before).set(card.key, { error: message, loading: false, values: given }));
            if (isGone(error) || isExpired(error) || code === "dashboard_changed") {
              onOutdated();
            }
          }
        },
      });
    },
    [door, dashboard, onOutdated],
  );

  useEffect(() => {
    if (last.current?.dashboard !== dashboard) {
      last.current = { dashboard, asked: new Map() };
    }
    const { asked } = last.current;
    // What still runs for another tab gives its place to this one, and runs again when that opens.
    for (const [key, controller] of work.current.running) {
      if (!cards.some((card) => card.key === key)) {
        controller.abort();
        work.current.running.delete(key);
        asked.delete(key);
      }
    }
    for (const card of cards) {
      const next = valuesOf(card, values);
      const before = asked.get(card.key);
      if (card.kind === "question" && (before === undefined || !sameValues(before, next))) {
        asked.set(card.key, next);
        start(card, next);
      }
    }
    runNext();
  }, [dashboard, cards, values, start, runNext]);

  return states;
}
