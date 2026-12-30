import { render, screen } from "@testing-library/react";
import { expect, it } from "vitest";

import { GivesFilesContext } from "../print/context";
import { resultFromColumns } from "../results/resultSet";
import { Chart } from "./Chart";
import { boxColumns } from "./kinds";
import type { ChartSpec } from "./model";

const numbers = resultFromColumns(
  [
    { name: "step", type: "text" },
    { name: "n", type: "integer" },
  ],
  [["Paid"], ["5"]],
);
const box = resultFromColumns(
  boxColumns.map((name) => ({ name, type: name === "outliers" ? "double precision[]" : "double precision" })),
  boxColumns.map((name) => [name === "outliers" ? "{}" : "1"]),
);
const specs: readonly ChartSpec[] = [
  { type: "funnel", x: "step", series: [{ column: "n" }] },
  { type: "gauge", x: "", series: [{ column: "n" }] },
  { type: "boxplot", x: "", series: [] },
];

it.each(specs)(
  "offers a $type as a picture, but not to an administrator who sees Plotgres as somebody else",
  (spec) => {
    for (const gives of [true, false]) {
      const { unmount } = render(
        <GivesFilesContext value={gives}>
          <Chart result={spec.type === "boxplot" ? box : numbers} spec={spec} label="Numbers" />
        </GivesFilesContext>,
      );
      expect(screen.queryAllByRole("button", { name: "Save as a picture" })).toHaveLength(gives ? 1 : 0);
      unmount();
    }
  },
);
