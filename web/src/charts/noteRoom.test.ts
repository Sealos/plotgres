import { expect, it } from "vitest";

import { fitNote, heightOfNumber, linesOfNumber, sizeWithNote } from "./noteRoom";
import { numberParts } from "./numberParts";

const texts = ["Jul 2024, the oldest of 24 months", "Oldest: Jul 2024", "Oldest"];
const room = (width: number, height: number, letters = 12) => ({ width, height, rest: [], letters });
const number = (width: number, letters = 12) => heightOfNumber("579", width, 0.68, 1.1, letters) + 4;

it("shortens a note until the number has room, and not before", () => {
  // The rooms of cards that have two or three columns and two rows, in windows of 1440 and 820 pixels.
  expect(fitNote(texts, room(209, 72), number(209)).form).toBe(0);
  expect(fitNote(texts, room(125, 72), number(125)).form).toBe(1);
  expect(fitNote(texts, room(80, 53), number(80)).form).toBe(2);
  // Larger letters need more room.
  expect(fitNote(texts, room(209, 72, 18), number(209, 18)).form).toBeGreaterThan(0);
});

it("is there even without room, in the longest form that is no higher than the shortest one", () => {
  expect(fitNote(texts, room(300, 10), number(300))).toEqual({ form: 0, height: 17 });
  expect(fitNote(texts, room(160, 10), number(160))).toEqual({ form: 1, height: 17 });
  expect(fitNote(texts, room(60, 10), number(60)).form).toBe(2);
});

it("is whole where nobody knows the room, as on paper", () => {
  expect(fitNote(texts, undefined, 0).form).toBe(0);
});

it("knows how many lines a long number takes in the smallest letters", () => {
  expect(heightOfNumber("579", 200, 0.68, 1, 12)).toBeCloseTo(20);
  expect(heightOfNumber("1,234,567,890", 200, 0.68, 1, 12)).toBeCloseTo(20);
  expect(heightOfNumber("1,234,567,890", 80, 0.68, 1, 12)).toBeCloseTo(24);
});

it("lets the number grow only into room that nothing else needs", () => {
  const size = (height: number, ...rest: number[]) => {
    const [, , pixels = ""] =
      /(45cqb, )?([\d.]+)px/.exec(sizeWithNote(["Oldest"], "579", { ...room(209, height), rest }, 0.68).size) ?? [];
    return Number(pixels);
  };
  // With a label that fits below the note, and with one that does not. Then the number is as large as it was without any note.
  expect(size(90, 24)).toBeCloseTo((90 - 17 - 4 - 24) / 1.1, 1);
  expect(size(90, 60)).toBe(20);
  // The note comes before the size of the number.
  expect(size(40, 24)).toBeCloseTo((40 - 17 - 4) / 1.1, 1);
});

it("shows what is below the note as a whole or not at all, from the top", () => {
  const shown = (height: number) =>
    sizeWithNote(["Oldest"], "579", { ...room(209, height), rest: [24, 42] }, 0.68).shown;
  expect([53, 72, 120].map(shown)).toEqual([0, 1, 2]);
  expect(sizeWithNote(["Oldest"], "579", undefined, 0.68).shown).toBe(Infinity);
});

it("breaks numbers after a separator of thousands and before the decimals, in every language", () => {
  expect(numberParts("€1,234,567,890.12", "en")).toEqual(["€1,", "234,", "567,", "890", ".12"]);
  expect(numberParts("1.234.567,5 %", "de")).toEqual(["1.", "234.", "567", ",5 %"]);
  // With a space that does not break, and with an apostrophe.
  for (const language of ["fr", "de-CH"]) {
    const written = new Intl.NumberFormat(language).format(1234567.5);
    expect(numberParts(written, language).map(({ length }) => length)).toEqual([2, 4, 3, 2]);
    expect(numberParts(written, language).join("")).toBe(written);
  }
  // Groups of two digits, and digits that are not 0 to 9.
  expect(numberParts("1,23,45,678.5", "en-IN")).toEqual(["1,", "23,", "45,", "678", ".5"]);
  expect(numberParts(new Intl.NumberFormat("ar-EG").format(1234567.5), "ar-EG").map(({ length }) => length)).toEqual([
    2, 4, 3, 2,
  ]);
  expect(numberParts("NULL", "en")).toEqual(["NULL"]);
  // Ten digits have room in a line, but no line can end after eight of them.
  expect(linesOfNumber("1,234,567,890.12", 100, 1, 10)).toBe(2);
  expect(linesOfNumber("1234567890123", 100, 1, 10)).toBe(2);
  expect(linesOfNumber("1,234,567", 100, 1, 10)).toBe(1);
  // A part that fills its line leaves no room for the next one.
  expect(linesOfNumber("1,234,567,890", 40, 1, 10)).toBe(4);
});
