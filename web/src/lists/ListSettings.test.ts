import { expect, it } from "vitest";

import { problemWithList, readValues, writeValues } from "./ListSettings";

it("reads a list with one value on each line, and writes it again", () => {
  const values = readValues("IT = Italy\n\n  DE\nx=y = a = b ");
  expect(values).toEqual([
    { value: "IT", label: "Italy" },
    { value: "DE", label: "" },
    { value: "x=y", label: "a = b" },
  ]);
  expect(readValues(writeValues(values))).toEqual(values);
});

it("says what is missing in a list", () => {
  expect(problemWithList({ from: "values", values: [] })).toMatch(/at least one value/);
  expect(problemWithList({ from: "column", table: "places" })).toMatch(/column/);
  expect(problemWithList({ from: "question" })).toMatch(/question/);
  expect(
    [
      undefined,
      { from: "" as const, hidden: true },
      { from: "values" as const, values: [{ value: "a", label: "" }] },
    ].map(problemWithList),
  ).toEqual([undefined, undefined, undefined]);
});
