import { firstRowOf, shortTextsOfFirstRow, textOfFirstRow } from "../results/firstRow";
import { writePeriod } from "../results/readable";
import type { Period, ResultSet } from "../results/resultSet";

/** Which of several rows a large number is from. It stands with the number wherever that is shown. */
export interface FigureRow {
  text: string;
  /** Shorter forms of it, for a small card. */
  short: readonly string[];
  /** Whether there is a later row up to now, so that the number is probably not the one that people expect. */
  isOldest: boolean;
}

/** The beginning of a period, such as "Dec 2026" or "the week of Dec 21, 2026". */
export const writeStart = (text: string, period: Period | undefined) =>
  `${period === "week" ? "the week of " : ""}${writePeriod(text, period)}`;
export const notOver = (period: string) =>
  `${period.replace(/^t/, "T")} is not over yet, so its values can still change.`;

/** What has to be said of a number that is from the first row. */
export function figureOf(result: ResultSet): { row: FigureRow | undefined; notes: readonly string[] } {
  if (result.firstRow !== undefined) {
    const isOldest = result.firstRow.place === "oldest";
    const place = isOldest ? "oldest" : "first";
    return {
      row: {
        text: `The ${place} of several values`,
        short: isOldest ? ["Oldest of several", "Oldest"] : ["First of several"],
        isOldest,
      },
      notes: [],
    };
  }
  if (result.partial === true) {
    return { row: undefined, notes: [] }; // Nobody knows yet whether there are others.
  }
  const first = firstRowOf(result);
  const text = textOfFirstRow(first);
  return {
    row:
      text === undefined ? undefined : { text, short: shortTextsOfFirstRow(first), isOldest: first.place === "oldest" },
    notes:
      first.going_on === true
        ? [notOver(first.date === undefined ? "this period" : writeStart(first.date, first.period))]
        : [],
  };
}
