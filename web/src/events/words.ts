import { browserLanguage } from "../charts/format";
import type { ChartEvent } from "../charts/events";
import type { EventList } from "./types";

/** "12 Mar 2026", or with the time where the reader is. */
export function whenOf({ day, at = "" }: Pick<ChartEvent, "day" | "at">): string {
  const date = { year: "numeric", month: "short", day: "numeric" } as const;
  return day === undefined
    ? new Intl.DateTimeFormat(browserLanguage(), { ...date, hour: "2-digit", minute: "2-digit" }).format(new Date(at))
    : new Intl.DateTimeFormat(browserLanguage(), { ...date, timeZone: "UTC" }).format(new Date(`${day}T00:00:00Z`));
}

const two = (number: number) => String(number).padStart(2, "0");

/** What the fields of the form have, where the reader is. The time is empty for a whole day. */
export function toFields({ day, at }: Pick<ChartEvent, "day" | "at">): { day: string; time: string } {
  if (at === undefined) {
    return { day: day ?? "", time: "" };
  }
  const date = new Date(at);
  return {
    day: `${String(date.getFullYear()).padStart(4, "0")}-${two(date.getMonth() + 1)}-${two(date.getDate())}`,
    time: `${two(date.getHours())}:${two(date.getMinutes())}`,
  };
}

/** What the server gets, from the fields of the form. A moment whose fields did not change stays exactly as it is. */
export function fromFields(
  day: string,
  time: string,
  before: Pick<ChartEvent, "day" | "at"> = {},
): { day: string } | { at: string } {
  if (time === "") {
    return { day };
  }
  const known = toFields(before);
  return {
    at:
      before.at !== undefined && known.day === day && known.time === time
        ? before.at
        : new Date(`${day}T${time}`).toISOString(),
  };
}

/** Names the events that visitors see, for the list of what is shared. */
export const describeEvents = (events: readonly ChartEvent[] = []) =>
  events.length === 0
    ? ""
    : ` With ${events.length === 1 ? "the event" : `${String(events.length)} events:`} ${events.map(({ name }) => name).join(", ")}.`;

/** More names than this are only counted. */
const mostNamed = 3;
const listed = new Intl.ListFormat("en", { type: "conjunction" });

/** Says whose events are missing because the questions are in the archive, in one line or none. */
export function describeArchived(questions: EventList["archived_questions"]): readonly string[] {
  if (questions.length === 0) {
    return [];
  }
  const isOne = questions.length === 1;
  const names = questions.flatMap(({ name }) => name ?? []);
  const what =
    names.length === questions.length && names.length <= mostNamed
      ? listed.format(names)
      : isOne
        ? "a question"
        : `${questions.length.toLocaleString("en")} questions`;
  return [
    `The events of ${what} are missing, because ${isOne ? "it is" : "they are"} in the archive. An editor can restore ${isOne ? "it" : "them"} in the library.`,
  ];
}

/** Says which events are left out. People and programs have a limit each, so an old one of a person can be there without a newer one of a program. */
export function describeLeftOut({
  events,
  more,
  more_from_programs: moreFromPrograms,
}: Pick<EventList, "events" | "more" | "more_from_programs">): readonly string[] {
  const latest = (fromPrograms: boolean) =>
    events.filter((event) => (event.by_program === true) === fromPrograms).length.toLocaleString("en");
  return [
    ...(more ? [`Of the events that people wrote, only the latest ${latest(false)} are shown.`] : []),
    ...(moreFromPrograms ? [`Of the events that programs sent, only the latest ${latest(true)} are shown.`] : []),
  ];
}
