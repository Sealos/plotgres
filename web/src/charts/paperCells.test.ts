import { expect, it } from "vitest";

import { viewOf } from "../results/looks";
import { rowsOf } from "../test/draw";
import { paperCells } from "./paperCells";

const cellsOf = (...texts: (string | null)[]) =>
  paperCells(viewOf(rowsOf(Object.fromEntries(texts.map((_, index) => [`c${String(index)}`, "text"])), texts)));

it("cuts nothing but what the screen cuts too, and marks that", () => {
  const values = [
    "7f1c2a34-9b1d-4e0f-8a55-0d9c1b2e3f4a",
    "Санкт-Петербургское отделение",
    "a".repeat(300),
    "a".repeat(301),
  ];
  const cells = cellsOf(...values);
  expect(values.map((_, column) => cells.text(0, column))).toEqual([...values.slice(0, 3), `${"a".repeat(300)}…`]);
});

it("counts a missing value as wide as what paper writes for it", () => {
  expect(cellsOf(null, null).width(1)).toBeGreaterThan(cellsOf("", "").width(1) + 30);
  expect(cellsOf(null).text(0, 0)).toBe("NULL");
});

it("counts the lines of the longest value of a row", () => {
  expect(cellsOf("short", "also").lines(32)).toBe(1);
  expect(cellsOf("short", "word ".repeat(40)).lines(32)).toBeGreaterThan(3);
});
