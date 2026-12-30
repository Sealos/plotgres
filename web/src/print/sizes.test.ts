import { expect, it } from "vitest";

import tokens from "../styles/tokens.css?raw";
import sizes from "./sizes.module.css?raw";

const read = (css: string, unit: string) =>
  new Map(
    [...css.matchAll(new RegExp(`(--[\\w-]+): ([\\d.]+)${unit};`, "g"))].map(([, name = "", size]) => [
      name,
      Number(size),
    ]),
  );

it("gives paper the sizes that a mouse gets", () => {
  // Those for fingers follow in the same file.
  const ofMouse = read(tokens.slice(0, tokens.indexOf("(pointer: coarse)")), "rem");
  const ofPaper = read(sizes, "px");
  expect(ofPaper.size).toBeGreaterThan(10);
  for (const [name, size] of ofPaper) {
    expect(size, name).toBe((ofMouse.get(name) ?? 0) * 16);
  }
  const changed = [...tokens.slice(tokens.indexOf("(pointer: coarse)")).matchAll(/(--[\w-]+):/g)].map(
    ([, name]) => name,
  );
  expect(changed.filter((name) => name !== "--text-control" && !ofPaper.has(name ?? ""))).toEqual([]);
});
