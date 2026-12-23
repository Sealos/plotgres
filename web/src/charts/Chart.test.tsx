import { act, fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { resultFromColumns } from "../results/resultSet";
import { Chart } from "./Chart";
import type { ChartSpec } from "./model";

// It draws on a canvas, which jsdom does not have.
vi.mock("./ChartCanvas", () => ({ default: () => <p>On a canvas</p> }));

const products = (count: number, type = "text") =>
  resultFromColumns(
    [{ name: "name", type }, { name: "n", type: "integer" }],
    [
      Array.from({ length: count }, (_, index) => (type === "date" ? `2026-01-${String(index + 1).padStart(2, "0")}` : (["Kitchen", "Garden"][index] ?? `Product ${String(index)}`))),
      Array.from({ length: count }, (_, index) => (["30000", "10000"][index] ?? "5")),
    ],
  );

async function show(result = products(2), changes: Partial<ChartSpec> = {}, width = 400) {
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(width);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(330);
  await act(async () => {
    render(<Chart result={result} spec={{ type: "bar", x: "name", series: [{ column: "n" }], ...changes }} label="Products" />);
    await import("./ChartCanvas");
  });
}
const items = () => screen.queryAllByRole("listitem").map((item) => item.textContent);

it("names the slices of a pie in a list beside it, with their shares", async () => {
  await show(products(2), { type: "pie", legend: false });
  expect(await screen.findByText("On a canvas")).toBeDefined();
  expect(items()).toEqual(["Kitchen75%", "Garden25%"]);
  fireEvent.click(screen.getByRole("button", { name: /^Garden/ }));
  expect(items()).toEqual(["Kitchen100%", "Garden"]);
});

it("adds the values to that list if they are wanted", async () => {
  await show(products(2), { type: "pie", labels: true });
  expect(items()).toEqual(["Kitchen30,00075%", "Garden10,00025%"]);
});

it("lets the bars of things with names lie, with all their names and values", async () => {
  await show();
  expect(items()).toEqual(["Kitchen30,000", "Garden10,000"]);
  expect(screen.getByRole("list", { name: "Bar chart of n by name, with 2 points." })).toBeDefined();
  expect(screen.queryByText("On a canvas")).toBeNull();
});

it("lets them scroll rather than stand without their names", async () => {
  await show(products(30));
  expect(items()).toHaveLength(30);
});

it.each<[string, Parameters<typeof show>]>([
  ["over time", [products(3, "date")]],
  ["with a vertical axis that was set", [products(2), { yMax: 50_000 }]],
  ["with a title for an axis", [products(2), { yTitle: "Sold" }]],
])("lets bars stand %s", async (_, parameters) => {
  await show(...parameters);
  expect(await screen.findByText("On a canvas")).toBeDefined();
});

it("says that names are missing when there are too many", async () => {
  await show(products(100));
  expect(await screen.findByText(/^There is no room for every name/)).toBeDefined();
});
