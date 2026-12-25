import { expect, it } from "vitest";

import { rangeToText } from "./clipboard";
import formulaCases from "./formulaCases.json";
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

it("copies one cell exactly, quoted only if it would spread over several cells", () => {
  const copied = (value: string) => {
    const one = new ResultBuilder([{ name: "a", type: "text" }]);
    one.append([[value]]);
    return rangeToText(one.snapshot(), { top: 0, bottom: 0, left: 0, right: 0 });
  };
  expect(copied('{"a": 1}')).toBe('{"a": 1}');
  expect(copied('two\nlines and "quotes"')).toBe('"two\nlines and ""quotes"""');
  expect(copied("a\tb")).toBe('"a\tb"');
  expect(copied("a\rb")).toBe('"a\rb"');
});

// The server is tested with the same cases, for exports.
it.each(formulaCases)("makes plain text of a formula, and of nothing else: $value", ({ value, formula }) => {
  const one = new ResultBuilder([{ name: "a", type: "text" }]);
  one.append([[value]]);
  const copied = rangeToText(one.snapshot(), { top: 0, bottom: 0, left: 0, right: 0 });
  expect(copied.replace(/^"([^]*)"$/, "$1")).toBe(formula ? `'${value}` : value);
});

it("copies a range so that a spreadsheet keeps its cells apart", () => {
  expect(rangeToText(result, { top: 0, bottom: 1, left: 0, right: 2 })).toBe(
    '9007199254740993\t"two\nlines and ""quotes"""\ttrue\n1.10\t\tfalse',
  );
});

it("keeps a spreadsheet from running text as a formula, without touching numbers", () => {
  const formulas = new ResultBuilder([
    { name: "text", type: "text" },
    { name: "number", type: "numeric" },
  ]);
  formulas.append([
    ["=1+1", "-5"],
    ["+A1", "1"],
    ["-A1", "1"],
    ["@SUM(A1)", "1"],
    ["\t=1", "1"],
    ["\r=1", "1"],
    ["a=1", "1"],
  ]);
  const all = formulas.snapshot();
  expect(rangeToText(all, { top: 0, bottom: 6, left: 0, right: 1 })).toBe(
    "'=1+1\t-5\n'+A1\t1\n'-A1\t1\n'@SUM(A1)\t1\n\"'\t=1\"\t1\n\"'\r=1\"\t1\na=1\t1",
  );
  // Also one cell alone, because it can go into a spreadsheet too.
  expect(rangeToText(all, { top: 0, bottom: 0, left: 0, right: 0 })).toBe("'=1+1");
  expect(rangeToText(all, { top: 0, bottom: 0, left: 1, right: 1 })).toBe("-5");
  expect(rangeToText(all, { top: 6, bottom: 6, left: 0, right: 0 })).toBe("a=1");
});

it("keeps earlier snapshots as they were while rows arrive", () => {
  const growing = new ResultBuilder([{ name: "n", type: "integer" }]);
  growing.append([["1"]]);
  const before = growing.snapshot();
  growing.append([["2"], ["3"]]);
  expect([before.rowCount, growing.snapshot().rowCount]).toEqual([1, 3]);
});
