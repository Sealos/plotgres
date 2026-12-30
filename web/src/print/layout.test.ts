import { expect, it } from "vitest";

import { bandsOf, type LaidCard, pageHeight } from "./layout";

const card = (
  key: string,
  x: number,
  y: number,
  width: number,
  height: number,
  more: Partial<LaidCard> = {},
): LaidCard => ({ key, x, y, width, height, needs: 3, paperHeight: 200, ...more });
const placesOf = (...cards: LaidCard[]) =>
  bandsOf(cards).map((band) =>
    band.map(
      ({ key, column, span, row, rows }) => `${key} ${String(column)}/${String(span)} ${String(row)}/${String(rows)}`,
    ),
  );

it("keeps cards beside each other where they can be read", () => {
  expect(placesOf(card("b", 6, 0, 6, 4), card("a", 0, 0, 6, 4), card("c", 0, 4, 12, 4))).toEqual([
    ["a 1/6 1/1", "b 7/6 1/1"],
    ["c 1/12 1/1"],
  ]);
});

it("keeps a high card beside two low ones", () => {
  expect(placesOf(card("high", 0, 0, 6, 8), card("one", 6, 0, 6, 4), card("two", 6, 4, 6, 4))).toEqual([
    ["high 1/6 1/2", "one 7/6 1/1", "two 7/6 2/1"],
  ]);
});

it("moves a card into a line of its own if it needs more room, and fills each line", () => {
  expect(
    placesOf(
      card("chart", 0, 0, 6, 4),
      card("table", 6, 0, 6, 4, { needs: 9 }),
      card("text", 0, 4, 3, 4),
      card("number", 3, 4, 3, 4),
    ),
  ).toEqual([["chart 1/12 1/1"], ["table 1/12 1/1"], ["text 1/3 1/1", "number 4/3 1/1"]]);
});

it("never makes a band that is higher than a page", () => {
  const half = pageHeight / 2 + 1;
  const bands = placesOf(
    card("side", 0, 0, 4, 12),
    card("one", 4, 0, 8, 6, { paperHeight: half }),
    card("two", 4, 6, 8, 6, { paperHeight: half }),
  );
  expect(bands).toEqual([["side 1/4 1/1", "one 5/8 1/1"], ["two 1/12 1/1"]]);
});

it("shows every card once, whatever they need", () => {
  const cards = Array.from({ length: 30 }, (_, index) =>
    card(
      String(index),
      (index * 5) % 12,
      index - (index % 4),
      Math.min(2 + (index % 7), 12 - ((index * 5) % 12)),
      3 + (index % 3),
      { needs: 1 + ((index * 7) % 12) },
    ),
  );
  const places = bandsOf(cards).flat();
  expect(places.map(({ key }) => Number(key)).sort((a, b) => a - b)).toEqual(cards.map((_, index) => index));
  for (const { key, column, span } of places) {
    expect(column + span, key).toBeLessThanOrEqual(13);
    expect(span, key).toBeGreaterThanOrEqual(cards[Number(key)]?.needs ?? 0);
  }
});
