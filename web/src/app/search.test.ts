import { expect, it } from "vitest";

import cases from "./fitCases.json";
import { fit } from "./search";

// The server is tested with the same cases.
it.each(cases)("tells how well $name fits $search", ({ search, name, fit: expected }) => {
  expect(fit(search, name)).toBe(expected);
});
