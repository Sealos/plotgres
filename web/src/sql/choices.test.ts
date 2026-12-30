import { expect, it } from "vitest";

import { distance } from "./choices";
import cases from "./distanceCases.json";

// The server is tested with the same cases.
it.each(cases)(
  "tells how far $value with the label $label is from $typed",
  ({ value, label, typed, distance: expected }) => {
    expect(distance({ value, label }, typed)).toBe(expected);
  },
);
