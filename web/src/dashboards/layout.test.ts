import { describe, expect, it } from "vitest";

import cases from "./arrangeCases.json";
import { arrange, type Direction, freePlace, moveStep, type Placed } from "./layout";

/** "a 0 0 6 4" is the item a at column 0, row 0, 6 wide and 4 high. */
const parse = (...items: string[]): Placed[] =>
  items.map((text) => {
    const [key = "", ...numbers] = text.split(" ");
    const [x = 0, y = 0, width = 0, height = 0] = numbers.map(Number);
    return { key, place: { x, y, width, height } };
  });
const print = (items: readonly Placed[]) =>
  items.map(({ key, place: { x, y, width, height } }) => [key, x, y, width, height].join(" "));

describe("arrange", () => {
  // The server is tested with the same cases.
  it.each(cases)("$name", ({ cards, first, arranged }) => {
    const named = (places: readonly string[]) => places.map((place, index) => `${String(index)} ${place}`);
    const items = parse(...named(cards));
    expect(print(arrange(items, ({ key }) => (key === String(first) ? 0 : 1)))).toEqual(named(arranged));
  });

  it("returns the same array if nothing moves", () => {
    const items = parse("a 0 0 6 4", "b 6 0 6 4");
    expect(arrange(items)).toBe(items);
  });
});

describe("moving with the keyboard", () => {
  const items = parse("a 0 0 6 4", "b 6 0 6 4", "c 0 4 12 2");

  it.each<[string, Direction, string[]]>([
    // Swaps with what is below, however high it is.
    ["a", "down", ["a 0 6 6 4", "b 6 0 6 4", "c 0 4 12 2"]],
    ["c", "up", ["a 0 2 6 4", "b 6 2 6 4", "c 0 0 12 2"]],
    // Pushes away what is beside it.
    ["a", "right", ["a 1 0 6 4", "b 6 4 6 4", "c 0 8 12 2"]],
  ])("moves %s %s", (key, direction, expected) => {
    expect(print(moveStep(items, key, direction))).toEqual(expected);
  });

  it.each<[string, Direction]>([
    ["a", "left"],
    ["a", "up"],
    ["b", "right"],
    ["c", "down"],
    ["c", "right"],
  ])("does not move %s %s, beyond the edge", (key, direction) => {
    expect(moveStep(items, key, direction)).toBe(items);
  });

  it("comes back with the opposite key", () => {
    expect(print(moveStep(moveStep(items, "c", "up"), "c", "down"))).toEqual(print(items));
  });
});

describe("the place of a new card", () => {
  it.each<[string, string[], [number, number]]>([
    ["the start of an empty dashboard", [], [0, 0]],
    ["beside the last card", ["a 0 0 6 5"], [6, 0]],
    ["below, if there is no room beside it", ["a 0 0 8 5"], [0, 5]],
    ["below a full row", ["a 0 0 6 5", "b 6 0 6 5"], [0, 5]],
  ])("is %s", (_, items, [x, y]) => {
    expect(
      freePlace(
        parse(...items).map(({ place }) => place),
        6,
        5,
      ),
    ).toEqual({ x, y, width: 6, height: 5 });
  });
});
