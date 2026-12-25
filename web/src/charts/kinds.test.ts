import { describe, expect, it } from "vitest";

import { resultFromColumns } from "../results/resultSet";
import drawn from "./drawnCases.json";
import shared from "./kinds.json";
import { chartTypes, kindOf, visualizationTypes } from "./kinds";
import { prepareChart } from "./model";

// TestKindsAreThoseOfTheWebApp in internal/questions checks the same file.
it("are the same as on the server", () => {
  expect(visualizationTypes.map((type) => {
    const { places, whole, located, groups, compares, axes, stacks, lines, secondAxis, shades, ranges, inOrder, series, reads } = kindOf(type);
    return { type, places: places !== undefined, whole, located, groups: groups !== undefined, compares, axes, stacks, lines, second_axis: secondAxis, shades, ranges, in_order: inOrder, series: series === Infinity ? 0 : series, ...(reads === undefined ? {} : { reads }) };
  })).toEqual(shared);
});

describe.each(chartTypes)("a %s", (type) => {
  const result = resultFromColumns([{ name: "day", type: "date" }, { name: "orders", type: "integer" }, { name: "place", type: "geometry" }], [["2026-01-01", "2026-01-02"], ["1", "2"], [`{"type":"Point","coordinates":[4,52]}`, null]]);

  it.skipIf(kindOf(type).reads !== undefined)("can be drawn", () => {
    expect(prepareChart(result, { type, x: kindOf(type).located ? "place" : "day", series: [{ column: "orders" }] }).state).toBe("ready");
  });

  it("has an example of what visitors get", () => {
    expect(drawn.filter(({ visualization, columns }) => visualization.type === type && columns !== null)).not.toEqual([]);
  });
});
