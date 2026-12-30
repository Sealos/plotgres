import { expect, it } from "vitest";

import { missingRowsText, rowsText } from "../workspace/execution";
import { isIdentifier, limitNote, resultFromColumns, type ResultSet } from "./resultSet";

const rows = (count: number, changes: Partial<ResultSet> = {}): ResultSet => ({
  ...resultFromColumns([{ name: "n", type: "integer" }], [Array.from({ length: count }, String)]),
  ...changes,
});
const unsorted = { limited: true, unsorted: true };

it("says nothing of a whole result", () => {
  expect([rowsText(rows(1000), true), missingRowsText(rows(1000), true), limitNote(rows(1000), "chart")]).toEqual([
    "1,000 rows",
    undefined,
    undefined,
  ]);
});

it("says nothing of a limit on the only row that there is", () => {
  const only = rows(1, { limited: true, singleRow: true });
  expect([rowsText(only), missingRowsText(only), limitNote(only, "table")]).toEqual(["1 row", undefined, undefined]);
});

it("says that more rows can exist if the limit of the question was reached, and that they do after that of the connection", () => {
  expect([rowsText(rows(1000, unsorted), true), missingRowsText(rows(1000, unsorted), true)]).toEqual([
    "First 1,000 rows",
    "Row limit reached, more rows can exist",
  ]);
  // SQL can have an offset, so these are perhaps not the first ones, and fewer than its limit.
  expect([rowsText(rows(95, { limited: true })), missingRowsText(rows(95, { limited: true }))]).toEqual([
    "95 rows",
    "Limited by the question, more rows can exist",
  ]);
  expect([rowsText(rows(9, { truncated: true })), missingRowsText(rows(9, { truncated: true }))]).toEqual([
    "First 9 rows",
    "Limit reached, more rows exist",
  ]);
});

it("warns of a limit only if nobody chose the rows, and leaves that of the connection to other words", () => {
  expect(limitNote(rows(1000, unsorted), "chart")).toEqual({
    text: "Drawn from 1,000 unsorted rows. A limit can have left out others",
    isWarning: true,
  });
  expect(limitNote(rows(10, { limited: true }), "chart")).toEqual({
    text: "Drawn from 10 rows. A limit can have left out others",
    isWarning: false,
  });
  expect(limitNote(rows(1000, unsorted), "table")).toEqual({
    text: "These rows are unsorted. A limit can have left out others",
    isWarning: true,
  });
  expect(limitNote(rows(10, { limited: true }), "table")).toEqual({
    text: "A limit can have left out other rows",
    isWarning: false,
  });
  expect(limitNote(rows(1, unsorted), "table")).toEqual({
    text: "The database chose this row. A limit can have left out others",
    isWarning: true,
  });
  expect(limitNote(rows(10, { truncated: true, unsorted: true }), "chart")).toBeUndefined();
});

it.each<[string, boolean]>([
  ["id", true],
  ["customer_id", true],
  ["customerId", true],
  ["orderID", true],
  ["max_id", true],
  ["count_distinct_customer_id", false],
  ["unique_id", true],
  ["distinct_id", true],
  ["number_id", true],
  ["paid", false],
  ["highestBid", false],
  ["total", false],
])("knows whether %s only names something", (name, expected) => {
  expect(isIdentifier({ name })).toBe(expected);
});
