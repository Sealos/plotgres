import { expect, it } from "vitest";

import { growth, linear } from "./growth";

/** Reads a text to its end from each of `starts` places. */
const reading = (starts: (size: number) => number) => (size: number) => {
  const text = "x".repeat(size);
  return () => {
    let seen = 0;
    for (let start = 0; start < starts(size); start++) {
      for (let at = 0; at < size; at++) {
        seen += text.charCodeAt(at);
      }
    }
    return seen;
  };
};

it("tells a time that grows with the size from one that grows with its square", () => {
  expect(growth(reading(() => 100))).toBeLessThan(linear);
  expect(
    growth(
      reading((size) => size),
      100,
    ),
  ).toBeGreaterThan(linear);
});
