import { expect, it } from "vitest";

import { resultFromColumns } from "../results/resultSet";
import { changeType } from "./changeType";
import type { NamedChartSpec } from "./chartSpec";

const result = resultFromColumns(
  [{ name: "city", type: "text" }, { name: "product", type: "text" }, { name: "shop", type: "text" }, { name: "sales", type: "numeric" }, { name: "costs", type: "numeric" }],
  [["Oslo"], ["Hats"], ["North"], ["5"], ["3"]],
);
const bar: NamedChartSpec = { type: "bar", x: "city", series: [{ column: "sales" }, { column: "costs" }] };

it("gives a chart back as it was after a Sankey diagram", () => {
  const flows = changeType(result, bar, "sankey");
  expect(flows).toMatchObject({ x: "city", group: "product", series: [{ column: "sales" }] });
  const again = changeType(result, flows, "bar");
  expect(again).toMatchObject(bar);
  expect(again.group).toBeUndefined();
});

it("keeps the ends that a person chose for the flows", () => {
  const flows = changeType(result, bar, "sankey");
  expect(changeType(result, { ...flows, group: "shop" }, "bar")).toMatchObject({ x: "city", group: "shop" });
});
