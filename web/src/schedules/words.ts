import type { ScheduleTimes } from "../api/types";

export const dayNames = ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"] as const;

const list = new Intl.ListFormat("en", { type: "conjunction" });

function describeDays(weekdays: readonly number[]): string {
  switch (weekdays.join()) {
    case "1,2,3,4,5":
      return "weekday";
    case "1,2,3,4,5,6,7":
      return "day";
    default:
      return list.format(weekdays.map((day) => dayNames[day - 1] ?? ""));
  }
}

/** "Every weekday at 07:00, Europe/Rome". */
export function describeSchedule({
  frequency,
  interval_minutes = 0,
  time = "",
  weekdays = [],
  month_day = 0,
  time_zone = "",
}: ScheduleTimes): string {
  const at = `at ${time}, ${time_zone}`;
  switch (frequency) {
    case "interval":
      if (interval_minutes % 60 !== 0) {
        return `Every ${String(interval_minutes)} minutes`;
      }
      return interval_minutes === 60 ? "Every hour" : `Every ${String(interval_minutes / 60)} hours`;
    case "daily":
      return `Every day ${at}`;
    case "weekly":
      return `Every ${describeDays(weekdays)} ${at}`;
    case "monthly":
      return month_day === 31
        ? `On the last day of every month ${at}`
        : `On day ${String(month_day)} of every month ${at}`;
  }
}

const clock = new Intl.DateTimeFormat("en", { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
const date = new Intl.DateTimeFormat("en", { day: "numeric", month: "short" });
const longDate = new Intl.DateTimeFormat("en", { day: "numeric", month: "short", year: "numeric" });

/** A day near the reader's, in words. */
function nearDay(at: Date, now: Date): string | undefined {
  const days = Math.round((new Date(at).setHours(0, 0, 0, 0) - new Date(now).setHours(0, 0, 0, 0)) / 86_400_000);
  return new Map([
    [-1, "yesterday"],
    [0, "today"],
    [1, "tomorrow"],
  ]).get(days);
}
const farDay = (at: Date, now: Date) => (at.getFullYear() === now.getFullYear() ? date : longDate).format(at);

/** "today at 07:00" or "Dec 3 at 07:00", where the reader is. */
export function describeTime(timestamp: string, now = Date.now()): string {
  const [at, today] = [new Date(timestamp), new Date(now)];
  return `${nearDay(at, today) ?? farDay(at, today)} at ${clock.format(at)}`;
}

/** The age of a stored result: "From 07:00 today". */
export function describeAge(timestamp: string, now = Date.now()): string {
  const [at, today] = [new Date(timestamp), new Date(now)];
  return `From ${clock.format(at)} ${nearDay(at, today) ?? `on ${farDay(at, today)}`}`;
}

/** Only the first letter: a date after it keeps its own. */
export const withinSentence = (text: string) => text.charAt(0).toLowerCase() + text.slice(1);

/** When something runs next. Says whose time it is, if the schedule has another time zone with another time. */
export function describeNextRun(timestamp: string, { time }: Pick<ScheduleTimes, "time">, now = Date.now()): string {
  const isElsewhere = time !== undefined && clock.format(new Date(timestamp)) !== time;
  return `Next run: ${describeTime(timestamp, now)}${isElsewhere ? ", your time" : ""}`;
}

export const ownTimeZone = () => new Intl.DateTimeFormat().resolvedOptions().timeZone;
