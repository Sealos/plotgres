import { browserLanguage } from "../charts/format";
import type { ChartEvent } from "../charts/events";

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
export function fromFields(day: string, time: string, before: Pick<ChartEvent, "day" | "at"> = {}): { day: string } | { at: string } {
  if (time === "") {
    return { day };
  }
  const known = toFields(before);
  return { at: before.at !== undefined && known.day === day && known.time === time ? before.at : new Date(`${day}T${time}`).toISOString() };
}

/** Names the events that visitors see, for the list of what is shared. */
export const describeEvents = (events: readonly ChartEvent[] = []) =>
  (events.length === 0 ? "" : ` With ${events.length === 1 ? "the event" : `${String(events.length)} events:`} ${events.map(({ name }) => name).join(", ")}.`);
