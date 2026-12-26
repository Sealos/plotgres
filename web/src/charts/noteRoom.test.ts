import { expect, it } from "vitest";

import { fitNote, heightOfNumber, sizeWithNote } from "./noteRoom";

const texts = ["Jul 2024, the oldest of 24 months", "Oldest: Jul 2024", "Oldest"];
const room = (width: number, height: number, letters = 12) => ({ width, height, rest: 0, letters });
const number = (width: number, letters = 12) => heightOfNumber("579", width, 0.68, 1.1, letters) + 6;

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
  expect(heightOfNumber("579", 200, 0.68, 1, 12)).toBeCloseTo(20.4);
  expect(heightOfNumber("1,234,567,890", 200, 0.68, 1, 12)).toBeCloseTo(20.4);
  expect(heightOfNumber("1,234,567,890", 80, 0.68, 1, 12)).toBeCloseTo(24);
});

it("lets the number grow only into room that nothing else needs", () => {
  const size = (height: number, rest: number) => {
    const [, , pixels = ""] = /(45cqb, )?([\d.]+)px/.exec(sizeWithNote(["Oldest"], "579", { ...room(209, height), rest }, 0.68).size) ?? [];
    return Number(pixels);
  };
  // With a label that fits below the note, and with one that does not. Then the number is as large as it was without any note.
  expect(size(90, 24)).toBeCloseTo((90 - 17 - 6 - 24) / 1.1, 1);
  expect(size(90, 60)).toBe(20);
  // The note comes before the size of the number.
  expect(size(40, 24)).toBeCloseTo((40 - 17 - 6) / 1.1, 1);
});
