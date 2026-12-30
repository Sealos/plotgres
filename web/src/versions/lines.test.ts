import { expect, it } from "vitest";

import { compareLines, shorten } from "./lines";

const marks = { same: " ", removed: "-", added: "+" };
const show = (before: string, after: string) => compareLines(before, after).map(({ kind, text }) => marks[kind] + text);

it.each([
  ["a\nb\nc", "a\nb\nc", [" a", " b", " c"]],
  ["", "a", ["+a"]],
  ["a", "", ["-a"]],
  ["", "", []],
  ["a\nb\nc", "a\nx\nc", [" a", "-b", "+x", " c"]],
  ["a\nb\nc", "b\nc\nd", ["-a", " b", " c", "+d"]],
  ["a\r\nb", "a\nb", [" a", " b"]],
  [
    "select a\nfrom t\nwhere x\norder by 1",
    "select a, b\nfrom t\norder by 1\nlimit 5",
    ["-select a", "+select a, b", " from t", "-where x", " order by 1", "+limit 5"],
  ],
])("compares %j with %j", (before, after, lines) => {
  expect(show(before, after)).toEqual(lines);
});

it("gives both texts back, with as few changes as there are", () => {
  // Every text of up to four lines out of two.
  const texts = Array.from({ length: 31 }, (_, n) => (n + 1).toString(2).slice(1).split(""));
  /** The longest text that both have, the slow and simple way. */
  const common = (a: readonly string[], b: readonly string[]): number =>
    a.length === 0 || b.length === 0
      ? 0
      : a[0] === b[0]
        ? 1 + common(a.slice(1), b.slice(1))
        : Math.max(common(a.slice(1), b), common(a, b.slice(1)));
  for (const a of texts) {
    for (const b of texts) {
      const lines = compareLines(a.join("\n"), b.join("\n"));
      expect(lines.filter(({ kind }) => kind !== "added").map(({ text }) => text)).toEqual(a);
      expect(lines.filter(({ kind }) => kind !== "removed").map(({ text }) => text)).toEqual(b);
      expect(lines.filter(({ kind }) => kind === "same")).toHaveLength(common(a, b));
    }
  }
});

it("shows a text that is all different as one block", () => {
  const [before, after] = ["a", "b"].map((letter) =>
    Array.from({ length: 3000 }, (_, i) => letter + String(i)).join("\n"),
  );
  const lines = compareLines(before ?? "", after ?? "");
  expect(lines).toHaveLength(6000);
  expect(lines[2999]?.kind).toBe("removed");
  expect(lines[3000]?.kind).toBe("added");
});

it("leaves out what is far from a change", () => {
  const numbers = Array.from({ length: 20 }, (_, i) => String(i));
  const short = shorten(compareLines(numbers.join("\n"), numbers.map((n) => (n === "10" ? "ten" : n)).join("\n")));
  expect(short.map((line) => (typeof line === "number" ? line : line.text))).toEqual([
    7,
    "7",
    "8",
    "9",
    "10",
    "ten",
    "11",
    "12",
    "13",
    6,
  ]);
  // One line takes no more room than what says that it is missing.
  expect(
    shorten(compareLines("x\na\nb\nc\nd\ne\nf\ng\ny", "1\na\nb\nc\nd\ne\nf\ng\n2")).some(
      (line) => typeof line === "number",
    ),
  ).toBe(false);
});
