import { expect, it } from "vitest";

import cases from "./placeCases.json";
import { placeText } from "./places";

it.each(cases)("writes $value", ({ value, text }) => {
  expect(placeText(value) ?? null).toBe(text);
});
