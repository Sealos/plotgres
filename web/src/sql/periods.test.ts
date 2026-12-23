import { describe, expect, it } from "vitest";

import { problemWithValue } from "./parameters";
import cases from "./period-cases.json";
import { describeDays, describePeriod, readPeriod, usualPeriods, writePeriod } from "./periods";
import { hintsFor } from "./values";

describe("periods", () => {
  it.each(cases.cases)("reads $value", ({ value, words, start, end }) => {
    const period = readPeriod(value);
    expect(period && writePeriod(period)).toBe(value);
    expect(describePeriod(value)).toBe(words);
    expect(problemWithValue("period", value)).toBeUndefined();
    const isOpen = start === "-infinity" || end === "infinity";
    expect(describeDays(value, { start, end }) !== undefined).toBe(period?.kind !== "range" && !isOpen);
  });

  it.each(cases.invalid)("refuses %j", (value) => {
    expect(readPeriod(value)).toBeUndefined();
    expect(describePeriod(value)).toBe(value);
  });

  it("offers only what the server knows", () => {
    expect(usualPeriods.every((value) => readPeriod(value) !== undefined)).toBe(true);
  });

  it("says which days a word meant, with the last one", () => {
    const since = { name: "since", defaultValue: "last-week" };
    const periods = { since: { start: "2026-12-14", end: "2026-12-21" } };
    expect(hintsFor([since], {}, periods)).toEqual({ since: "14 Dec 2026 to 20 Dec 2026" });
    expect(hintsFor([since], { since: "2026-12-14..2026-12-20" }, periods)).toEqual({});
    expect(hintsFor([since], {})).toEqual({});
  });
});
