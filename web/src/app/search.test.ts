import { expect, it } from "vitest";

import { fit } from "./search";

it("tells how well a name fits a search", () => {
  const names = ["Presales reporting", "A sales report", "Sales reports", "Sales report"];
  expect(names.map((name) => fit("  SALES  report ", name))).toEqual([3, 2, 1, 0]);
});
