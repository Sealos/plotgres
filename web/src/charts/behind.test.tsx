import { act, fireEvent, render, screen } from "@testing-library/react";
import type { ReactElement } from "react";
import { beforeEach, expect, it, vi } from "vitest";

import type { TableColumn } from "../api/types";
import { CardResult } from "../dashboards/CardResult";
import { ChartPane } from "../questions/ChartPane";
import { plainColumn } from "../questions/tableColumns";
import { resultFromColumns } from "../results/resultSet";
import { Chart } from "./Chart";
import type { ChartSpec } from "./model";

// They draw on a canvas, which jsdom does not have.
vi.mock("./ChartCanvas", () => ({ default: () => null }));
vi.mock("./MapCanvas", () => ({ default: () => null }));

const result = resultFromColumns(
  [
    { name: "name", type: "text" },
    { name: "lat", type: "numeric" },
    { name: "lng", type: "numeric" },
    { name: "sold", type: "integer" },
    { name: "plan", type: "integer" },
  ],
  [["Kitchen"], ["52"], ["4"], ["5"], ["6"]],
);
// Another order, and what the charts draw is hidden: the series, the goal and the places.
const columns: TableColumn[] = [
  { ...plainColumn("sold"), hidden: true },
  { ...plainColumn("plan"), hidden: true },
  { ...plainColumn("lng"), hidden: true },
  { ...plainColumn("lat"), label: "Latitude", number_suffix: " deg" },
  {
    ...plainColumn("name"),
    link: { kind: "url", url: "https://example.org/{{sold}}", dashboard_id: null, dashboard_name: null, filters: [] },
    colors: [{ operator: "equals", value: "Kitchen", color: "red" }],
  },
];
const bars: ChartSpec = { type: "bar", x: "name", series: [{ column: "sold" }], goals: [{ column: "plan" }] };
const map: ChartSpec = { type: "map", x: "", latitude: "lat", longitude: "lng", series: [{ column: "sold" }] };

beforeEach(() => {
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(600);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(330);
});

async function headingsBehind(chart: ReactElement) {
  render(chart);
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Show as table" }));
    await import("../results/ResultsTable");
  });
  await screen.findByRole("grid");
  return screen
    .getAllByRole("columnheader")
    .map(({ title }) => title.split("\n")[0])
    .filter((name) => name !== "");
}

it.each<[string, ReactElement]>([
  ["bars", <Chart result={result} spec={bars} label="Shops" columns={columns} />],
  ["a map", <Chart result={result} spec={map} label="Shops" columns={columns} />],
  ["a card of a dashboard", <CardResult result={result} spec={bars} title="Shops" columns={columns} />],
  [
    "the page of a question",
    <ChartPane result={result} label="Shops" chart={undefined} columns={columns} onChange={vi.fn()} />,
  ],
])("follows the settings of the table behind %s", async (_, chart) => {
  expect(await headingsBehind(chart)).toEqual(["lat", "name"]);
  expect(screen.getByRole("columnheader", { name: /^Latitude/ })).toBeDefined();
  expect(screen.getByText("52 deg")).toBeDefined();
  expect(document.querySelector("[data-color=red]")?.textContent).toContain("Kitchen");
  // A link can use a hidden column.
  expect(document.querySelector('a[href="https://example.org/5"]')).not.toBeNull();
});

it("does not take a goal for the column that has its name", async () => {
  const sold = [{ ...plainColumn("sold"), hidden: true }];
  expect(
    await headingsBehind(
      <Chart result={result} spec={{ ...bars, goals: [{ label: "sold", value: 9 }] }} label="Shops" columns={sold} />,
    ),
  ).toEqual(["name", "lat", "lng", "plan", "sold (goal)"]);
  expect(screen.getByRole("columnheader", { name: /^sold/ })).toBeDefined();
});
