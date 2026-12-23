import { expect, it } from "vitest";

import { writePeriod } from "./readable";
import cases from "./readableCases.json";
import type { Period } from "./resultSet";

it.each(cases)("writes $text of each $period as $written", ({ period, text, written }) => {
  expect(writePeriod(text, period === "" ? undefined : (period as Period), "en-GB")).toBe(written);
});

it("follows the language of the browser", () => {
  expect(writePeriod("2025-05-01", "month", "de")).toBe("Mai 2025");
});
