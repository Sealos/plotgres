import { act, fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { resultFromColumns } from "../results/resultSet";
import { Chart } from "./Chart";
import type { ChartSpec } from "./model";

// It draws on a canvas, which jsdom does not have.
vi.mock("./ChartCanvas", () => ({
  default: ({ radius }: { radius?: number }) => <p>{radius === undefined ? "Without labels" : "With labels"}</p>,
}));

const spec: ChartSpec = { type: "pie", x: "name", series: [{ column: "n" }] };
const result = resultFromColumns(
  [{ name: "name", type: "text" }, { name: "n", type: "integer" }],
  [["Kitchen", "Garden"], ["3", "1"]],
);

async function show(width: number) {
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(width);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(330);
  await act(async () => {
    render(<Chart result={result} spec={spec} label="Products" />);
    await import("./ChartCanvas");
  });
}

it("names the slices of a pie once: beside it if there is room", async () => {
  await show(400);
  expect(await screen.findByText("With labels")).toBeDefined();
  expect(screen.queryByRole("list", { name: "Series" })).toBeNull();
});

it("names them in the legend otherwise, with their shares", async () => {
  await show(180);
  expect(await screen.findByText("Without labels")).toBeDefined();
  expect(screen.getAllByRole("listitem").map((item) => item.textContent)).toEqual(["Kitchen75%", "Garden25%"]);
  fireEvent.click(screen.getByRole("button", { name: /^Garden/ }));
  expect(screen.getAllByRole("listitem").map((item) => item.textContent)).toEqual(["Kitchen100%", "Garden"]);
});
