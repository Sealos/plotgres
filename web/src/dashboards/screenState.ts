import type { ApiError } from "../api/errors";

/** What a screen on the wall has to say about its numbers. */
export interface ScreenState {
  /** Whether nobody should trust the numbers without looking at the time. */
  isWarning: boolean;
  text: string;
}

const day = new Intl.DateTimeFormat("en", { day: "numeric", month: "long" });
const clock = new Intl.DateTimeFormat("en", { hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" });

/** With the day, unless it is today. */
const timeOf = (at: number, now: number) =>
  (new Date(at).toDateString() === new Date(now).toDateString() ? clock.format(at) : `${clock.format(at)} on ${day.format(at)}`);

const intervalOf = (seconds: number) =>
  (seconds % 3600 === 0 ? (seconds === 3600 ? "every hour" : `every ${String(seconds / 3600)} hours`)
    : seconds % 60 === 0 ? (seconds === 60 ? "every minute" : `every ${String(seconds / 60)} minutes`)
    : `every ${String(seconds)} seconds`);

interface Seen {
  now: number;
  /** When the last answer of the cards on the screen arrived. */
  updatedAt: number | undefined;
  /** How often the dashboard refreshes itself. */
  seconds: number | null;
  online: boolean;
  /** Why it could not be loaded the last time. */
  error: ApiError | undefined;
}

export function screenState({ now, updatedAt, seconds, online, error }: Seen): ScreenState {
  const from = updatedAt === undefined ? "" : ` These numbers are from ${timeOf(updatedAt, now)}.`;
  if (!online || error?.code === "unreachable") {
    return { isWarning: true, text: `The connection is lost.${from}` };
  }
  if (error !== undefined) {
    return { isWarning: true, text: `The last refresh failed. ${error.message}${from}` };
  }
  if (updatedAt === undefined) {
    return { isWarning: false, text: "" };
  }
  // One refresh can be missing, and queries need their time.
  if (seconds !== null && now - updatedAt > (2 * seconds + 30) * 1000) {
    return { isWarning: true, text: `These numbers are old: from ${timeOf(updatedAt, now)}.` };
  }
  return { isWarning: false, text: `Updated ${timeOf(updatedAt, now)}, ${seconds === null ? "does not refresh itself" : intervalOf(seconds)}` };
}
