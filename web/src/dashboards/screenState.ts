import type { ApiError } from "../api/errors";
import type { FailedCard } from "./useLastGood";

/** What a screen on the wall has to say about its numbers. */
export interface ScreenState {
  /** Whether nobody should trust the numbers without looking at the time. */
  isWarning: boolean;
  text: string;
}

const day = new Intl.DateTimeFormat("en", { day: "numeric", month: "long" });
const clock = new Intl.DateTimeFormat("en", {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hourCycle: "h23",
});

/** With the day, unless it is today. */
const timeOf = (at: number, now: number) =>
  new Date(at).toDateString() === new Date(now).toDateString()
    ? clock.format(at)
    : `${clock.format(at)} on ${day.format(at)}`;

const intervalOf = (seconds: number) =>
  seconds % 3600 === 0
    ? seconds === 3600
      ? "every hour"
      : `every ${String(seconds / 3600)} hours`
    : seconds % 60 === 0
      ? seconds === 60
        ? "every minute"
        : `every ${String(seconds / 60)} minutes`
      : `every ${String(seconds)} seconds`;

interface Seen {
  now: number;
  /** When the last answer of the cards on the screen arrived. */
  updatedAt: number | undefined;
  /** How often the dashboard refreshes itself. */
  seconds: number | null;
  online: boolean;
  /** Why it could not be loaded the last time. */
  error: ApiError | undefined;
  /** The cards on the screen whose last run failed. */
  failed: readonly FailedCard[];
}

export function screenState({ now, updatedAt, seconds, online, error, failed }: Seen): ScreenState {
  const from = updatedAt === undefined ? "" : ` These numbers are from ${timeOf(updatedAt, now)}.`;
  if (!online || error?.code === "unreachable") {
    return { isWarning: true, text: `The connection is lost.${from}` };
  }
  if (error !== undefined) {
    return { isWarning: true, text: `The last refresh failed. ${error.message}${from}` };
  }
  if (failed.length > 0) {
    const times = failed.flatMap(({ from: at }) => at ?? []);
    const what =
      failed.length === 1 ? "A card could not be refreshed." : `${String(failed.length)} cards could not be refreshed.`;
    return {
      isWarning: true,
      text: `${what}${times.length === 0 ? "" : ` ${failed.length === 1 ? "Its" : "Their"} numbers are from ${timeOf(Math.min(...times), now)}.`}`,
    };
  }
  if (updatedAt === undefined) {
    return { isWarning: false, text: "" };
  }
  // One refresh can be missing, and queries need their time.
  if (seconds !== null && now - updatedAt > (2 * seconds + 30) * 1000) {
    return { isWarning: true, text: `These numbers are out of date. They are from ${timeOf(updatedAt, now)}.` };
  }
  return {
    isWarning: false,
    text: `Updated ${timeOf(updatedAt, now)}, ${seconds === null ? "does not refresh itself" : intervalOf(seconds)}`,
  };
}
