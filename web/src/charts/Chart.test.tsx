import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { ResultBuilder, resultFromColumns } from "../results/resultSet";
import { Chart } from "./Chart";
import type { ChartSpec } from "./model";

// It draws on a canvas, which jsdom does not have.
vi.mock("./ChartCanvas", () => ({ default: () => <p>On a canvas</p> }));
vi.mock("./MapCanvas", () => ({ default: () => <p>On a map</p> }));

const products = (count: number, type = "text") =>
  resultFromColumns(
    [
      { name: "name", type },
      { name: "n", type: "integer" },
    ],
    [
      Array.from({ length: count }, (_, index) =>
        type === "date"
          ? `2026-01-${String(index + 1).padStart(2, "0")}`
          : (["Kitchen", "Garden"][index] ?? `Product ${String(index)}`),
      ),
      Array.from({ length: count }, (_, index) => ["30000", "10000"][index] ?? "5"),
    ],
  );

async function show(result = products(2), changes: Partial<ChartSpec> = {}, width = 400) {
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(width);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(330);
  await act(async () => {
    render(
      <Chart
        result={result}
        spec={{ type: "bar", x: "name", series: [{ column: "n" }], ...changes }}
        label="Products"
      />,
    );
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

it("names the axis of a series and its form in the legend, and goals in the table", async () => {
  const result = resultFromColumns(
    [
      { name: "month", type: "date" },
      { name: "revenue", type: "integer" },
      { name: "rate", type: "numeric" },
    ],
    [
      ["2026-01-01", "2026-02-01"],
      ["40", "50"],
      ["0.1", "0.2"],
    ],
  );
  await show(result, {
    x: "month",
    series: [{ column: "revenue" }, { column: "rate", asLine: true, rightAxis: true }],
    goals: [{ label: "Target", value: 45 }],
  });
  expect(items()).toEqual(["revenue", "rate(right axis)"]);
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Show as table" }));
    await import("../results/ResultsTable");
  });
  expect(await screen.findByRole("columnheader", { name: /Target/ })).toBeDefined();
});

it("keeps the place in the table of a chart with a goal while rows arrive", async () => {
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(400);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(330);
  const builder = new ResultBuilder([
    { name: "month", type: "date" },
    { name: "n", type: "integer" },
  ]);
  const spec: ChartSpec = {
    type: "bar",
    x: "month",
    series: [{ column: "n" }],
    goals: [{ label: "Target", value: 45 }],
  };
  builder.append([["2026-01-01", "40"]]);
  const { rerender } = render(<Chart result={builder.snapshot(false, true)} spec={spec} label="Sales" />);
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Show as table" }));
    await import("../results/ResultsTable");
  });
  const grid = await screen.findByRole("grid");
  builder.append([["2026-02-01", "50"]]);
  rerender(<Chart result={builder.snapshot()} spec={spec} label="Sales" />);
  expect(await screen.findByText("2026-02-01")).toBeDefined();
  // A table that starts anew is another element.
  expect(screen.getByRole("grid")).toBe(grid);
});

it("shades the cells of a pivot table, and those below zero in another colour", async () => {
  const result = resultFromColumns(
    [
      { name: "name", type: "text" },
      { name: "n", type: "integer" },
    ],
    [
      ["a", "b", "c"],
      ["-10", "5", null],
    ],
  );
  await show(result, { type: "pivot", shading: true, totals: false });
  // jsdom does not know color-mix, so only that there is a table can be seen here. See axes.test.ts for the shares.
  expect(screen.getAllByRole("cell").map((cell) => cell.textContent)).toEqual(["-10", "5", "NULL"]);
});

it("says what the numbers of a map are, and nothing before names", async () => {
  const places = resultFromColumns(
    [
      { name: "lat", type: "numeric" },
      { name: "lng", type: "numeric" },
      { name: "revenue", type: "numeric" },
      { name: "kind", type: "text" },
    ],
    [
      ["1", "2"],
      ["1", "2"],
      ["10", "20"],
      ["Shop", "Market"],
    ],
  );
  const spec = { type: "map", x: "", latitude: "lat", longitude: "lng", series: [] } as const;
  await show(places, { ...spec, group: "revenue" });
  expect(items()).toEqual(["revenue", "10", "20"]);
  cleanup();
  await show(places, { ...spec, group: "kind" });
  expect(items()).toEqual(["Shop", "Market"]);
});

it("says that a limit can have left out rows, with a warning only if nobody chose which", async () => {
  const limited = { ...products(2), limited: true };
  await show(limited);
  expect(screen.getByText("Drawn from 2 rows. A limit can have left out others.").tagName).toBe("P");
  cleanup();
  await show({ ...limited, unsorted: true });
  expect(screen.getByText("Drawn from 2 unsorted rows. A limit can have left out others")).toBeDefined();
  cleanup();
  // Only the first row is drawn, whatever comes after it.
  await show({ ...limited, unsorted: true }, { type: "kpi" });
  expect(screen.queryByText(/A limit can have left out/)).toBeNull();
});

it("writes the shares of a pie with the same number of digits", async () => {
  const result = resultFromColumns(
    [
      { name: "name", type: "text" },
      { name: "n", type: "integer" },
    ],
    [
      ["a", "b", "c"],
      ["539", "231", "230"],
    ],
  );
  await show(result, { type: "pie" });
  expect(items()).toEqual(["a53.9%", "b23.1%", "c23.0%"]);
});
