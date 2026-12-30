import { describe, expect, it, vi } from "vitest";

import type { VisualizationType } from "../charts/kinds";
import { type Period, resultFromColumns, type ResultSet, type Value } from "./resultSet";
import { isOldestFirst, latestRow, momentOf, seriesBy } from "./timeline";
import saved from "./timelineCases.json";

// internal/timeline, which alerts and reports ask, has the same cases.
interface Cases {
  now: string;
  time_zone: string;
  types: Readonly<Record<string, string>>;
  periods: Readonly<Record<string, Period>>;
  cases: readonly {
    name: string;
    columns: readonly string[];
    rows: readonly (readonly Value[])[];
    visualization?: { type: VisualizationType; x: string };
    limited?: boolean;
    newest_first?: string;
    series: string | null;
    by?: string;
    latest?: number | null;
    /** Whether the first row is the oldest one although there is a later one up to now. */
    oldest?: boolean;
  }[];
}
const cases = saved as unknown as Cases;
const time = { timeZone: cases.time_zone, askedAt: Date.parse(cases.now) };

it.each(cases.cases)(
  "knows of $name whether they are a series, and the latest",
  ({ columns, rows, visualization, limited = false, newest_first: newest, series, by, latest, oldest = false }) => {
    const result: ResultSet = {
      ...resultFromColumns(
        columns.map((name) => ({
          name,
          type: cases.types[name] ?? "",
          ...(cases.periods[name] === undefined ? {} : { period: cases.periods[name] }),
          ...(newest === name ? { newest_first: true } : {}),
        })),
        columns.map((_, index) => rows.map((row) => row[index] ?? null)),
      ),
      ...time,
      limited,
    };
    const found = seriesBy(result, visualization);
    expect(found ?? null).toBe(series);
    const column = by ?? found;
    if (column !== undefined) {
      expect(isOldestFirst(result, columns.indexOf(column), momentOf(result))).toBe(oldest);
      expect(latestRow(result, columns.indexOf(column), momentOf(result))).toBe(
        typeof latest === "number" ? latest - 1 : undefined,
      );
    }
  },
);

describe("without the time zone, as for visitors", () => {
  const latest = (askedAt: string, ...days: string[]) => {
    const result = { ...resultFromColumns([{ name: "day", type: "date" }], [days]), askedAt: Date.parse(askedAt) };
    return latestRow(result, 0, momentOf(result));
  };

  it("takes the end of a series for the latest if that can be, and says nothing where it can be another one", () => {
    expect(latest("2026-12-23T12:00:00Z", "2026-12-21", "2026-12-22", "2026-12-23")).toBe(2);
    expect(latest("2026-12-23T12:00:00Z", "2026-12-21", "2026-12-22", "2027-02-01")).toBe(1);
    expect(latest("2026-12-23T12:00:00Z", "2026-12-22", "2026-12-23", "2026-12-24", "2026-12-25")).toBeUndefined();
  });
});

it("asks only once what a clock shows in the time zone", () => {
  const clocks = vi.spyOn(Intl, "DateTimeFormat");
  const moment = momentOf(time);
  for (let index = 0; index < 1000; index++) {
    moment.hasBegun("2026-12-01");
    moment.isGoingOn("2026-12-01", "month");
  }
  expect(clocks).toHaveBeenCalledTimes(1);
  clocks.mockRestore();
});
