const relative = new Intl.RelativeTimeFormat("en", { numeric: "auto" });
const absolute = new Intl.DateTimeFormat("en", { dateStyle: "medium", timeStyle: "short" });
const day = new Intl.DateTimeFormat("en", { dateStyle: "medium" });

const units = [
  ["day", 86_400],
  ["hour", 3600],
  ["minute", 60],
] as const;

/** "2 hours ago", or the day if it is more than a week ago. */
export function timeAgo(timestamp: string, now = Date.now()): string {
  const date = new Date(timestamp);
  const seconds = (date.getTime() - now) / 1000;
  if (Math.abs(seconds) >= 7 * 86_400) {
    return day.format(date);
  }
  for (const [unit, length] of units) {
    if (Math.abs(seconds) >= length) {
      return relative.format(Math.trunc(seconds / length), unit);
    }
  }
  return "just now";
}

export const exactTime = (timestamp: string | number) => absolute.format(new Date(timestamp));
