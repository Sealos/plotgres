import { expect, it } from "vitest";

import { rangeToText } from "./clipboard";
import { ResultBuilder } from "./resultSet";

const builder = new ResultBuilder([
  { name: "id", type: "bigint" },
  { name: "note", type: "text" },
  { name: "paid", type: "boolean" },
]);
builder.append([
  ["9007199254740993", 'two\nlines and "quotes"', "t"],
  ["1.10", null, "f"],
]);
const result = builder.snapshot();

it("copies one cell exactly", () => {
  expect(rangeToText(result, { top: 0, bottom: 0, left: 1, right: 1 })).toBe('two\nlines and "quotes"');
});

it("copies a range so that a spreadsheet keeps its cells apart", () => {
  expect(rangeToText(result, { top: 0, bottom: 1, left: 0, right: 2 })).toBe(
    '9007199254740993\t"two\nlines and ""quotes"""\ttrue\n1.10\t\tfalse',
  );
});

it("keeps earlier snapshots as they were while rows arrive", () => {
  const growing = new ResultBuilder([{ name: "n", type: "integer" }]);
  growing.append([["1"]]);
  const before = growing.snapshot();
  growing.append([["2"], ["3"]]);
  expect([before.rowCount, growing.snapshot().rowCount]).toEqual([1, 3]);
});
