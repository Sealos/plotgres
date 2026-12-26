import { expect, it } from "vitest";

import { firstRowOf, textOfFirstRow } from "./firstRow";
import saved from "./firstRowCases.json";
import { type Period, resultFromColumns, type ResultSet, type Value } from "./resultSet";

// internal/reports, which writes the messages, has the same cases.
interface Case {
  name: string;
  type?: string;
  period?: Period;
  more?: boolean;
  rows: readonly Value[];
  text: string | null;
  oldest?: boolean;
  going_on?: boolean;
}
const cases = saved.cases as readonly Case[];

it.each(cases)("says from which row a figure is: $name", ({ type = "date", period, more = false, rows, text, oldest = false, going_on: isGoingOn = false }) => {
  const result: ResultSet = {
    ...resultFromColumns([{ name: "at", type, ...(period === undefined ? {} : { period }) }, { name: "n", type: "bigint" }], [rows, rows.map(() => "1")], more),
    timeZone: saved.time_zone,
    askedAt: Date.parse(saved.now),
  };
  const first = firstRowOf(result);
  expect(textOfFirstRow(first) ?? null).toBe(text);
  expect(first.place === "oldest").toBe(oldest);
  expect(first.going_on === true).toBe(isGoingOn);
});

it("says nothing of dates while rows arrive, and believes the server where a visitor gets only one row", () => {
  const result = resultFromColumns([{ name: "n", type: "bigint" }], [["579"]]);
  expect(textOfFirstRow(firstRowOf({ ...result, partial: true }))).toBe("The first of more than 1 row");
  const firstRow = { rows: 24, date: "2024-07-01", period: "month", place: "oldest", each: true } as const;
  expect(textOfFirstRow(firstRowOf({ ...result, firstRow }))).toBe("Jul 2024, the oldest of 24 months");
  expect(textOfFirstRow({ rows: 24, place: "oldest", each: true })).toBe("The oldest of 24 dates");
});
