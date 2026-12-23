import { browserLanguage, parseTime } from "../charts/format";
import type { Period, ResultColumn } from "./resultSet";

const midnight = / 00:00:00([+-][\d:]+)?$/;

/**
 * Writes the beginning of a period for people: "Jan 2025" for a month. internal/readable does the
 * same for messages, always in British English, and readableCases.json has examples for both. What is
 * no beginning, or has no period, only loses a midnight.
 */
export function writePeriod(text: string, period: Period | undefined, language = browserLanguage()): string {
  const time = parseTime(text);
  const plain = text.replace(midnight, "");
  if (time === null || period === undefined) {
    return plain;
  }
  const date = new Date(time.clock);
  if (time.clock !== startOf(time.clock, period)) {
    return plain;
  }
  const write = (options: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat(language, { ...options, timeZone: "UTC" }).format(date);
  switch (period) {
    case "hour":
      return write({ day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });
    case "day":
    case "week":
      return write({ day: "numeric", month: "short", year: "numeric" });
    case "month":
      return write({ month: "short", year: "numeric" });
    case "quarter":
      return `Q${String(Math.floor(date.getUTCMonth() / 3) + 1)} ${String(date.getUTCFullYear())}`;
    case "year":
      return String(date.getUTCFullYear());
  }
}

/** How a column writes its dates, or undefined if they stay as PostgreSQL wrote them. */
export const dateWriter = ({ period }: Pick<ResultColumn, "period">) =>
  period === undefined ? undefined : (text: string) => writePeriod(text, period);

/** The beginning of the period with a clock time, see parseTime. */
export function startOf(clock: number, period: Period): number {
  const date = new Date(clock);
  const [year, month] = [date.getUTCFullYear(), date.getUTCMonth()];
  const from = (m: number, d: number) => {
    const start = new Date(0);
    start.setUTCFullYear(year, m, d); // Date.UTC takes the years before 100 for those of the last century.
    return start.getTime();
  };
  switch (period) {
    case "hour":
      return Math.floor(clock / 3_600_000) * 3_600_000;
    case "day":
      return from(month, date.getUTCDate());
    case "week":
      return from(month, date.getUTCDate() - ((date.getUTCDay() + 6) % 7));
    case "month":
      return from(month, 1);
    case "quarter":
      return from(month - (month % 3), 1);
    case "year":
      return from(0, 1);
  }
}
