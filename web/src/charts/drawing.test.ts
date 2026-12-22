import { afterEach, describe, expect, it, vi } from "vitest";

import { draw, largestError, rowsOf } from "../test/draw";
import type { ChartSpec } from "./model";

const units: Record<string, number> = { "": 1, K: 1e3, M: 1e6, B: 1e9, T: 1e12, 万: 1e4, 億: 1e8, 亿: 1e8, L: 1e5, Cr: 1e7, "%": 0.01 };
const read = (text: string) => {
  const [, digits = "", unit = ""] = /^(-?[\d.,]+)\s?(\D*)$/.exec(text) ?? [];
  const factor = units[unit];
  if (digits === "" || factor === undefined) {
    throw new Error(`"${text}" is not a number`);
  }
  return Number(digits.replaceAll(",", "")) * factor;
};
const textsOf = (ticks: readonly { text: string }[]) => ticks.map(({ text }) => text);
const speak = (language: string) => vi.spyOn(navigator, "language", "get").mockReturnValue(language);
afterEach(() => { vi.restoreAllMocks(); });

const bars: ChartSpec = { type: "bar", x: "x", series: [{ column: "n" }] };
const line: ChartSpec = { ...bars, type: "line" };
const values = (...numbers: string[]) => rowsOf({ x: "text", n: "numeric" }, ...numbers.map((number, index) => [`name ${String(index)}`, number]));

describe("the ticks of the vertical axis", () => {
  const stack = rowsOf({ x: "text", g: "text", n: "bigint" }, ...["a", "b", "c", "d"].map((group) => ["Jan", group, "600000"]), ["Feb", "a", "300000"]);

  it("are right for a stack, which is higher than its values", () => {
    const { vertical } = draw(stack, { ...bars, group: "g", stacked: true });
    expect(textsOf(vertical)).toEqual(["0", "500K", "1M", "1.5M", "2M", "2.5M"]);
    expect(largestError(vertical, read)).toBeLessThan(1);
  });

  it.each(["en", "ja", "en-IN", "zh"])("are right in %s, whatever its units", (language) => {
    speak(language);
    for (const highest of ["25000", "130000", "1500000", "15000000", "250000000"]) {
      const { vertical } = draw(values("5", highest), line);
      expect(new Set(textsOf(vertical)).size).toBe(vertical.length);
      expect(largestError(vertical, read), textsOf(vertical).join(" ")).toBeLessThan(1);
    }
  });

  it.each<[string, string[], Partial<ChartSpec>]>([
    ["a low end", ["10", "90"], { yMin: 2.5, yMax: 100 }],
    ["an end with more digits than the others", ["12000", "90000"], { yMin: 12_345.678 }],
    ["both ends close together", ["12000", "12050", "900000"], { yMin: 12_000, yMax: 12_100 }],
    ["very small numbers", ["0", "3e-10"], {}],
    ["percentages", ["0.0105", "0.0145"], { format: { numbers: "percent", decimals: 0 } }],
    ["short numbers", ["1234100", "1234450"], { format: { numbers: "compact", decimals: 0 } }],
    ["negative numbers", ["-1250000", "300000"], {}],
  ])("are right with %s", (_, numbers, changes) => {
    const { vertical } = draw(values(...numbers), { ...line, ...changes });
    expect(new Set(textsOf(vertical)).size).toBe(vertical.length);
    expect(largestError(vertical, read), textsOf(vertical).join(" ")).toBeLessThan(1);
  });

  it.each<[string, ChartSpec, string[]]>([
    ["the lowest", { ...line, yMin: 200 }, ["100", "150"]],
    ["the highest", { ...line, yMax: 50 }, ["100", "150"]],
    ["the lowest, for bars below zero", { ...bars, yMin: 5 }, ["-100", "-150"]],
    ["the highest, for bars above zero", { ...bars, yMax: -5 }, ["100", "150"]],
    ["the lowest, for the same value", { ...line, yMin: 100 }, ["100", "100"]],
  ])("grow upwards when %s is beyond every value", (_, spec, numbers) => {
    const { vertical } = draw(values(...numbers), spec);
    const [low, high] = [read(vertical[0]?.text ?? ""), read(vertical.at(-1)?.text ?? "")];
    expect(low).toBeLessThan(high);
    if (spec.yMin === 200) {
      expect(low).toBe(200);
    }
  });
});

describe("the labels of the horizontal axis", () => {
  const hours = rowsOf({ x: "timestamp without time zone", n: "integer" }, ...Array.from({ length: 24 }, (_, hour) => [`2026-01-05 ${String(hour).padStart(2, "0")}:00:00`, "1"]));

  it.each([300, 700, 1200])("never cut a time, at %d pixels", (width) => {
    const { horizontal, chart } = draw(hours, bars, { width });
    expect(horizontal.length).toBeGreaterThan(0);
    for (const { text } of horizontal) {
      expect(chart.x).toContain(text);
    }
  });

  it("never cut a number or a month as text", () => {
    const names = Array.from({ length: 24 }, (_, index) => `20${String(24 + Math.floor(index / 12))}-${String((index % 12) + 1).padStart(2, "0")}`);
    for (const some of [names, names.slice(0, 8)]) {
      for (const { text } of draw(rowsOf({ x: "text", n: "integer" }, ...some.map((name) => [name, "1"])), bars, { width: 500 }).horizontal) {
        expect(names).toContain(text);
      }
    }
    const numbers = Array.from({ length: 12 }, (_, index) => String(1_234_567_890_123 + index));
    for (const { text } of draw(rowsOf({ x: "bigint", n: "integer" }, ...numbers.map((name) => [name, "1"])), bars, { width: 700 }).horizontal) {
      expect(numbers).toContain(text);
    }
  });
});

it("draws the names of a grouped chart in the order of the query", () => {
  const months = rowsOf({ x: "text", g: "text", n: "integer" }, ["2026-01", "IT", "1"], ["2026-03", "IT", "3"], ["2026-01", "ES", "1"], ["2026-02", "ES", "2"]);
  for (const type of ["line", "bar"] as const) {
    expect(textsOf(draw(months, { ...bars, type, group: "g" }).horizontal)).toEqual(["2026-01", "2026-02", "2026-03"]);
  }
});

it("writes the value of a bar below zero at its lower end", () => {
  const { labels, vertical } = draw(values("100", "-80"), { ...bars, labels: true });
  const zero = vertical.find(({ text }) => text === "0")?.y ?? 0;
  const at = (text: string) => labels.find((label) => label.text === text)?.y ?? Number.NaN;
  expect(at("100")).toBeLessThan(zero - 50);
  expect(at("-80")).toBeGreaterThan(zero + 50);
});
