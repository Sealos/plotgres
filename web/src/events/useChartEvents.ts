import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import type { ApiClient } from "../api/client";
import { isAborted } from "../api/errors";
import { toApiError } from "../api/failures";
import type { ChartEvent, ChartEvents } from "../charts/events";
import { useSession } from "../session/session";
import { drawnEventsPath, eventQuestionsPath, type EventList, type EventQuestion, type FoundEvents } from "./types";
import { describeArchived, describeLeftOut } from "./words";

/** What one question gave, and what there is to say about it. */
interface Found {
  events: readonly ChartEvent[];
  notes: readonly string[];
  /** Whether all of them are here. */
  isComplete?: boolean;
}

/** How long the events of questions stay while a dashboard refreshes by itself, in milliseconds. */
const stays = 5 * 60_000;

async function ask(api: ApiClient, { id, question: { name } }: EventQuestion, signal: AbortSignal): Promise<Found> {
  try {
    const { events, more, skipped } = await api.request<FoundEvents>(`${eventQuestionsPath}/${id}/run`, {
      method: "POST",
      body: {},
      signal,
    });
    return {
      events: events.map((event) => ({ ...event, from: name })),
      notes: [
        ...(more ? [`Only the first ${events.length.toLocaleString("en")} events of ${name} are shown.`] : []),
        ...(skipped > 0
          ? [
              `${skipped === 1 ? "1 row" : `${skipped.toLocaleString("en")} rows`} of ${name} ${skipped === 1 ? "is" : "are"} left out, without a name or a date.`,
            ]
          : []),
      ],
    };
  } catch (error) {
    if (isAborted(error, signal)) {
      throw error;
    }
    const { status, message } = toApiError(error);
    // It was hidden a moment ago, so nothing may be said about it.
    return { events: [], notes: status === 404 ? [] : [`The events of ${name} could not be loaded. ${message}`] };
  }
}

/**
 * The events for the charts of a page, whose dashboard or question is in this folder. Nothing is loaded until a chart asks,
 * and then once for all of them, one question after the other. `loaded` is something new each time that the page was
 * loaded again, and `repeats` tells whether it did so by itself.
 */
export function useChartEvents(
  folderId: string,
  { hidden = false, loaded, repeats }: { hidden?: boolean; loaded?: unknown; repeats?: () => boolean } = {},
) {
  const { api } = useSession();
  const [isWanted, setIsWanted] = useState(false);
  const [found, setFound] = useState<Found>({ events: [], notes: [] });
  const askForEvents = useCallback(() => {
    setIsWanted(true);
  }, []);
  /** The last answers of the questions, by the identifier of the event question. */
  const known = useRef<{ at: number; answers: ReadonlyMap<string, Found> }>(undefined);
  const mayRepeat = useRef(repeats);
  useEffect(() => {
    mayRepeat.current = repeats;
  });
  const isOn = isWanted && !hidden;

  const running = useRef<AbortController>(undefined);
  // Before the one below, which starts anew then.
  useEffect(
    () => () => {
      running.current?.abort();
      running.current = undefined;
    },
    [api, folderId, isOn],
  );
  useEffect(() => {
    // Questions can take longer than a dashboard waits until it refreshes, and would never end if each time began anew.
    if (!isOn || (running.current !== undefined && mayRepeat.current?.() === true)) {
      return;
    }
    running.current?.abort();
    const controller = new AbortController();
    running.current = controller;
    const { signal } = controller;
    const kept =
      mayRepeat.current?.() === true && known.current !== undefined && performance.now() - known.current.at < stays
        ? known.current
        : undefined;
    const load = async () => {
      let list: EventList;
      try {
        list = await api.request<EventList>(drawnEventsPath(folderId), { signal });
      } catch (error) {
        if (!isAborted(error, signal)) {
          setFound({
            events: [],
            notes: [`The events could not be loaded. ${toApiError(error).message}`],
            isComplete: true,
          });
        }
        return;
      }
      const notes = [
        ...describeLeftOut(list),
        ...(list.more_questions
          ? [`Only the events of the first ${String(list.questions.length)} questions are shown.`]
          : []),
        ...describeArchived(list.archived_questions),
      ];
      const answers = new Map<string, Found>();
      const show = (isComplete = false) => {
        const all = list.questions.flatMap(({ id }) => answers.get(id) ?? known.current?.answers.get(id) ?? []);
        setFound({
          events: [...list.events, ...all.flatMap(({ events }) => events)],
          notes: [...notes, ...all.flatMap((each) => each.notes)],
          isComplete,
        });
      };
      show();
      for (const question of list.questions) {
        const answer = kept?.answers.get(question.id) ?? (await ask(api, question, signal));
        if (signal.aborted) {
          return;
        }
        answers.set(question.id, answer);
        show();
      }
      known.current = { at: kept?.at ?? performance.now(), answers };
      show(true);
    };
    load()
      .catch((error: unknown) => {
        if (!isAborted(error, signal)) {
          throw error;
        }
      })
      .finally(() => {
        if (running.current === controller) {
          running.current = undefined;
        }
      });
  }, [api, folderId, isOn, loaded]);

  const context = useMemo<ChartEvents | undefined>(
    () =>
      hidden
        ? undefined
        : {
            events: found.events,
            ask: askForEvents,
            loading: isOn && found.isComplete !== true,
            notes: isOn ? found.notes : [],
          },
    [hidden, found, askForEvents, isOn],
  );
  return { context, notes: isOn ? found.notes : [] };
}
