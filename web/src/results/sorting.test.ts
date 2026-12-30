import { expect, it } from "vitest";

import { resultFromColumns, type Value } from "./resultSet";
import { nextSort, sorted } from "./sorting";

function order(type: string, values: readonly Value[], descending = false): readonly Value[] {
  const result = sorted(
    resultFromColumns(
      [
        { name: "x", type },
        { name: "row", type: "integer" },
      ],
      [values, values.map((_, index) => String(index))],
    ),
    { column: 0, descending },
  );
  return values.map((_, row) => result.value(row, 0));
}

it.each<[string, readonly Value[], readonly Value[]]>([
  ["integer", ["10", "9", null, "-1", "100"], ["-1", "9", "10", "100", null]],
  ["bigint", ["9007199254740993", "9007199254740992"], ["9007199254740992", "9007199254740993"]],
  ["numeric", ["NaN", "1.10", "Infinity", "1.09", "-Infinity"], ["-Infinity", "1.09", "1.10", "Infinity", "NaN"]],
  ["double precision", ["1e+20", "5e-05", "3"], ["5e-05", "3", "1e+20"]],
  [
    "date",
    ["10000-01-01", "2026-01-02", "infinity", "0044-03-15 BC", "2025-12-31"],
    ["0044-03-15 BC", "2025-12-31", "2026-01-02", "10000-01-01", "infinity"],
  ],
  // The later clock time is the earlier moment.
  [
    "timestamp with time zone",
    ["2026-10-25 02:00:00+01", "2026-10-25 02:30:00+02"],
    ["2026-10-25 02:30:00+02", "2026-10-25 02:00:00+01"],
  ],
  [
    "interval",
    ["1 mon", "29 days", "-1 days", "00:10:00", "1 day 02:00:00", "2 years"],
    ["-1 days", "00:10:00", "1 day 02:00:00", "29 days", "1 mon", "2 years"],
  ],
  ["money", ["$1,000.00", "-$2.00", "$9.50"], ["-$2.00", "$9.50", "$1,000.00"]],
  ["text", ["Zebra", "apple", "Äpfel", "10", "9"], ["10", "9", "Äpfel", "apple", "Zebra"]],
  ["boolean", ["t", "f"], ["f", "t"]],
  ["time without time zone", ["10:00:00", "09:30:00"], ["09:30:00", "10:00:00"]],
])("sorts %s by its value, with NULL last", (type, values, expected) => {
  expect(order(type, values)).toEqual(expected);
  const backwards = order(type, values, true);
  expect(backwards.filter((value) => value !== null)).toEqual(expected.filter((value) => value !== null).toReversed());
  expect(backwards.indexOf(null)).toBe(values.includes(null) ? values.length - 1 : -1);
});

it("keeps equal rows in their order, both ways, and whole rows together", () => {
  const result = resultFromColumns(
    [
      { name: "x", type: "integer" },
      { name: "row", type: "text" },
    ],
    [
      ["2", "1", "2", "1.0"],
      ["a", "b", "c", "d"],
    ],
  );
  const rows = (descending: boolean) =>
    [0, 1, 2, 3].map((row) => sorted(result, { column: 0, descending }).value(row, 1));
  expect(rows(false)).toEqual(["b", "d", "a", "c"]);
  expect(rows(true)).toEqual(["a", "c", "b", "d"]);
});

it("goes up, down and back to the order of the query", () => {
  const up = nextSort(undefined, 1);
  expect(up).toEqual({ column: 1, descending: false });
  expect(nextSort(up, 1)).toEqual({ column: 1, descending: true });
  expect(nextSort(nextSort(up, 1), 1)).toBeUndefined();
  expect(nextSort(up, 0)).toEqual({ column: 0, descending: false });
});
