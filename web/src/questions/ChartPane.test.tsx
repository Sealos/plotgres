import { cleanup, fireEvent, render, renderHook, screen } from "@testing-library/react";
import { type ComponentProps, useState } from "react";
import { expect, it, vi } from "vitest";

import type { ChartType } from "../charts/kinds";
import { resultFromColumns, type Value } from "../results/resultSet";
import { changeType } from "./changeType";
import { ChartPane } from "./ChartPane";
import { useChartSettings } from "./useChartSettings";
import { type NamedChartSpec, tableVisualization, toVisualization } from "./visualization";

// It draws on a canvas, which jsdom does not have.
vi.mock("../charts/ChartCanvas", () => ({ default: () => null }));

const result = (names: Record<string, string>, ...rows: Value[][]) =>
  resultFromColumns(
    Object.entries(names).map(([name, type]) => ({ name, type })),
    Object.keys(names).map((_, column) => rows.map((row) => row[column] ?? null)),
  );
const orders = result(
  { day: "date", channel: "text", orders: "integer", costs: "numeric" },
  ["2026-01-01", "Online", "5", "1.5"],
  ["2026-01-01", "Online", "6", "2.5"],
);

/** Shows the pane, and returns what would be saved. */
function show(rows = orders, initial?: NamedChartSpec, props: Partial<ComponentProps<typeof ChartPane>> = {}) {
  let latest: NamedChartSpec | undefined;
  function Page() {
    const [chart, setChart] = useState(initial);
    return (
      <ChartPane
        result={rows}
        label="Orders"
        chart={chart}
        columns={[]}
        onChange={(next) => {
          latest = next;
          setChart(next);
        }}
        {...props}
      />
    );
  }
  render(<Page />);
  return () => toVisualization(latest, tableVisualization);
}
const set = (label: string | RegExp, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
const choose = (type: string) => fireEvent.click(screen.getByRole("radio", { name: type }));
const optionsOf = (label: string) =>
  [...screen.getByLabelText<HTMLSelectElement>(label).options].map(({ text }) => text);

it("asks how to combine rows only when they can meet", async () => {
  const saved = show();
  expect(screen.queryByLabelText("Combine rows")).toBeNull();
  expect(optionsOf("Group by")).toEqual(["None", "channel", "orders", "costs"]);
  set("Group by", "channel");
  expect(await screen.findByText(/^2 rows have the same/)).toBeDefined();
  set("Combine rows", "sum");
  expect(await screen.findByText("1 value adds up several rows.")).toBeDefined();
  set("Value", "costs");
  expect(saved()).toMatchObject({
    type: "line",
    group_column: "channel",
    combine: "sum",
    series: [{ column: "costs" }],
  });
  set("Group by", "");
  expect(saved()).toMatchObject({ group_column: null, combine: "none" });
});

it("changes to a pivot table that adds up, with totals", async () => {
  const saved = show();
  choose("Pivot table");
  set("Columns", "channel");
  expect(await screen.findByRole("rowheader", { name: "Total" })).toBeDefined();
  expect(saved()).toMatchObject({
    type: "pivot",
    x_column: "day",
    group_column: "channel",
    combine: "sum",
    show_totals: true,
  });
  set("Combine rows", "none");
  expect(screen.getByLabelText<HTMLInputElement>("Totals").disabled).toBe(true);
});

it("suggests its settings again once the columns are gone, and changes nothing by itself", () => {
  const chart: NamedChartSpec = { type: "bar", x: "city", series: [{ column: "sales", label: "Sold" }] };
  const saved = show(orders, chart);
  expect(screen.getByLabelText<HTMLSelectElement>("Horizontal axis").value).toBe("city");
  fireEvent.click(screen.getByRole("button", { name: "Suggest a new chart" }));
  expect(saved()).toMatchObject({ type: "line", x_column: "day", series: [{ column: "orders" }, { column: "costs" }] });
  expect(screen.queryByRole("button", { name: "Suggest a new chart" })).toBeNull();
});

it("says that a type does not fit also if it never did", () => {
  show();
  choose("Box plot");
  expect(screen.getByText("The result does not have the columns that this chart needs.")).toBeDefined();
});

it("starts with a card for a number alone, and asks for an axis after it", () => {
  const saved = show(result({ count: "bigint" }, ["12"]));
  expect(screen.getByText("12")).toBeDefined();
  expect(screen.queryByLabelText("Horizontal axis")).toBeNull();
  choose("Bar chart");
  expect(screen.getByText("Choose a column for the horizontal axis.")).toBeDefined();
  choose("KPI card");
  expect(saved()).toMatchObject({ type: "kpi", x_column: null });
});

it("keeps the settings that are folded away", () => {
  const saved = show();
  set("Vertical title", "Orders per day");
  set("Lowest", "10");
  set("Highest", "5");
  expect(screen.getByText("Must be above the lowest.")).toBeDefined();
  set("Highest", "");
  set("Numbers", "compact");
  set("Decimals", "12");
  set("Before", "€ ");
  set("Dates", "month");
  set("Name of orders", "Sold");
  set("Colour of orders", "3");
  fireEvent.click(screen.getByLabelText("Legend"));
  expect(saved()).toMatchObject({
    y_title: "Orders per day",
    y_min: 10,
    y_max: null,
    number_style: "compact",
    decimals: 10,
    number_prefix: "€ ",
    date_style: "month",
    show_legend: false,
    series: [
      { column: "orders", label: "Sold", color: 3 },
      { column: "costs", label: "", color: null },
    ],
  });
  set("Decimals", "");
  set("Colour of orders", "0");
  expect(saved()).toMatchObject({ decimals: null, series: [{ label: "Sold", color: null }, {}] });
});

it("offers formats for dates only if there are any", () => {
  show(result({ city: "text", n: "integer" }, ["Rome", "1"]));
  expect(screen.queryByLabelText("Dates")).toBeNull();
  expect(screen.getByLabelText("Numbers")).toBeDefined();
});

it("drops the values that another type does not show, until there is one that does", () => {
  const saved = show();
  set("Name of costs", "Spent");
  set("Colour of costs", "3");
  set("Axis of costs", "right");
  const before = saved();
  choose("KPI card");
  expect(saved().series).toMatchObject([{ column: "orders", label: "", color: null }]);
  expect(saved().series).toHaveLength(1);
  set("Name of orders", "Sold");
  choose("Pie chart");
  choose("Line chart");
  expect(saved()).toEqual({ ...before, series: [{ ...before.series[0], label: "Sold" }, before.series[1]] });
  // Also after the other one was chosen.
  choose("Pie chart");
  set("Value", "costs");
  choose("Line chart");
  expect(saved()).toEqual({ ...before, series: [{ ...before.series[0], label: "Sold" }, before.series[1]] });
  // Without the others, there is nothing to bring back.
  fireEvent.click(screen.getByRole("checkbox", { name: "costs" }));
  choose("Pie chart");
  set("Value", "costs");
  choose("Line chart");
  expect(saved().series.map(({ column }) => column)).toEqual(["costs"]);
});

it("stacks again, and draws the lines among bars again, after a type without them", () => {
  const saved = show();
  choose("Bar chart");
  fireEvent.click(screen.getByLabelText("Stacked"));
  set("Draw costs as", "line");
  const before = saved();
  for (const type of ["Line chart", "Scatter chart", "Pivot table"]) {
    choose(type);
    expect(saved()).toMatchObject({ stacked: false, series: [{ as_line: false }, { as_line: false }] });
  }
  choose("Bar chart");
  expect(saved()).toEqual(before);
});

it("never compares the number of a card with itself", () => {
  const saved = show();
  choose("KPI card");
  set("Compare with", "costs");
  expect(saved()).toMatchObject({ series: [{ column: "orders" }], compare_column: "costs" });
  set("Value", "costs");
  expect(saved()).toMatchObject({ series: [{ column: "costs" }], compare_column: null });
  expect(screen.getByLabelText<HTMLSelectElement>("Compare with").value).toBe("");
});

it("makes a map of numbers and of whole places, and forgets its columns afterwards", async () => {
  vi.doMock("../charts/MapCanvas", () => ({ default: () => null }));
  const saved = show(
    result(
      { name: "text", north: "numeric", east: "numeric", sales: "integer", place: "geometry" },
      ["Shop", "52", "4", "5", null],
      ["Depot", "51", "5", "6", '{"type":"Point","coordinates":[1,2]}'],
    ),
  );
  expect(await screen.findByText("1 row has no place.")).toBeDefined();
  set("Size by", "sales");
  expect(saved()).toMatchObject({
    type: "map",
    x_column: "place",
    group_column: "name",
    size_column: "sales",
    latitude_column: null,
  });
  set("Places", "");
  set("Latitude", "north");
  set("Longitude", "east");
  expect(saved()).toMatchObject({
    type: "map",
    x_column: null,
    latitude_column: "north",
    longitude_column: "east",
    size_column: "sales",
  });
  fireEvent.click(screen.getByLabelText("name", { selector: "input" }));
  expect(saved().series.map(({ column }) => column)).toEqual(["north", "east", "sales"]);
  choose("Bar chart");
  expect(saved()).toMatchObject({
    type: "bar",
    x_column: "name",
    latitude_column: null,
    longitude_column: null,
    size_column: null,
  });
});

it("asks for the places of a map if no column obviously has them", () => {
  show();
  choose("Map");
  expect(optionsOf("Latitude")).toEqual(["Choose a column", "orders", "costs"]);
  expect(screen.getByText(/^Choose the column with the places/)).toBeDefined();
});

it("takes no place for the axis after a card", () => {
  const saved = show(result({ name: "text", place: "geometry", sales: "integer" }, ["Shop", null, "5"]));
  choose("KPI card");
  choose("Bar chart");
  expect(saved()).toMatchObject({ type: "bar", x_column: "name" });
});

it("forgets goals and the second axis when it becomes a map, and keeps the table", () => {
  const saved = show();
  set("Axis of costs", "right");
  fireEvent.click(screen.getByRole("button", { name: "Add a goal" }));
  set("Value of goal", "7");
  expect(saved()).toMatchObject({ goals: [{ value: 7 }], series: [{ right_axis: false }, { right_axis: true }] });
  choose("Map");
  set("Latitude", "orders");
  set("Longitude", "costs");
  expect(saved()).toMatchObject({
    type: "map",
    goals: [],
    right_title: "",
    latitude_column: "orders",
    longitude_column: "costs",
  });
  expect(saved().series.some(({ right_axis: right }) => right)).toBe(false);
  expect(screen.queryByRole("button", { name: "Add a goal" })).toBeNull();
  expect(screen.queryByText("Second axis")).toBeNull();
});

it("has all of the chart again after a map, and all of the map after the chart", () => {
  const saved = show();
  set("Name of costs", "Spent");
  set("Colour of costs", "3");
  set("Axis of costs", "right");
  set("Title of the right axis", "Euros");
  set("Vertical title", "Orders");
  fireEvent.click(screen.getByRole("button", { name: "Add a goal" }));
  set("Value of goal", "7");
  set("Name of goal", "Target");
  const before = saved();
  // A card between them hides even more.
  choose("KPI card");
  choose("Map");
  set("Latitude", "orders");
  set("Longitude", "costs");
  set("Colour by", "channel");
  set("Decimals", "1");
  const map = saved();
  choose("Line chart");
  expect(saved()).toEqual({ ...before, decimals: 1 });
  choose("Map");
  expect(saved()).toEqual(map);
});

it("does not take the places of a map for amounts", () => {
  vi.doMock("../charts/MapCanvas", () => ({ default: () => null }));
  const saved = show(
    result(
      { name: "text", latitude: "numeric", longitude: "numeric", sales: "integer" },
      ["Shop", "52", "4", "5"],
      ["Depot", "51", "5", "6"],
    ),
  );
  expect(screen.getByRole<HTMLInputElement>("radio", { name: "Map" }).checked).toBe(true);
  choose("Bar chart");
  expect(saved()).toMatchObject({ type: "bar", x_column: "name", series: [{ column: "sales" }] });
  expect(saved().series).toHaveLength(1);
});

it("puts a series on the right axis, among bars as a line, and never the last one", () => {
  const saved = show();
  choose("Line chart");
  set("Axis of costs", "right");
  expect(optionsOf("Axis of orders")).toEqual(["Left"]);
  expect(screen.getByText(/^Both axes have the same unit/)).toBeDefined();
  set("Before, right", "€");
  expect(screen.queryByText(/^Both axes have the same unit/)).toBeNull();
  set("Title of the right axis", "Costs in euros");
  choose("Bar chart");
  expect(screen.getByLabelText<HTMLSelectElement>("Draw costs as").value).toBe("right");
  expect(saved()).toMatchObject({
    type: "bar",
    series: [
      { as_line: false, right_axis: false },
      { as_line: true, right_axis: true },
    ],
    right_title: "Costs in euros",
    right_number_prefix: "€",
  });
  set("Draw costs as", "line");
  expect(saved()).toMatchObject({
    series: [{ as_line: false }, { as_line: true, right_axis: false }],
    right_title: "",
    right_number_prefix: "",
  });
});

it("adds goals with a number or a column, and removes them", () => {
  const saved = show();
  fireEvent.click(screen.getByRole("button", { name: "Add a goal" }));
  expect(saved().goals).toEqual([]);
  set("Value of goal", "7.5");
  set("Name of goal", "Target");
  fireEvent.click(screen.getByRole("button", { name: "Add another goal" }));
  set("Number of goal 2", "costs");
  expect(saved().goals).toEqual([
    { label: "Target", value: 7.5, column: null, right_axis: false },
    { label: "", value: null, column: "costs", right_axis: false },
  ]);
  fireEvent.click(screen.getByRole("button", { name: "Remove goal 1" }));
  expect(saved().goals).toEqual([{ label: "", value: null, column: "costs", right_axis: false }]);
});

it("draws the only series that is left as bars, because nothing could change a line back", () => {
  const saved = show();
  choose("Bar chart");
  set("Draw costs as", "line");
  fireEvent.click(screen.getByRole("checkbox", { name: "orders" }));
  expect(screen.queryByLabelText("Draw costs as")).toBeNull();
  expect(saved().series).toMatchObject([{ column: "costs", as_line: false }]);
});

it("keeps one of the series that are drawn on the left", () => {
  const names = Array.from({ length: 9 }, (_, index) => `n${String(index)}`);
  const saved = show(
    result({ day: "date", ...Object.fromEntries(names.map((name) => [name, "integer"])) }, [
      "2026-01-01",
      ...names.map(() => "1"),
    ]),
  );
  fireEvent.click(screen.getByRole("checkbox", { name: "n8" }));
  for (const name of names.slice(0, 7)) {
    set(`Axis of ${name}`, "right");
  }
  expect(optionsOf("Axis of n7")).toEqual(["Left"]);
  expect(optionsOf("Axis of n8")).toEqual(["Left", "Right"]);
  expect(saved().series.map(({ right_axis: right }) => right)).toEqual([
    true,
    true,
    true,
    true,
    true,
    true,
    true,
    false,
    false,
  ]);
});

it("says when two axes do not share zero", () => {
  show();
  set("Axis of costs", "right");
  expect(screen.getByText(/Zero is at the same height on both, unless the fixed ends/)).toBeDefined();
});

it("shows the value that was chosen last in every type with one value, and all of them after it", () => {
  const saved = show();
  const values = () => saved().series.map(({ column }) => column);
  choose("Bar chart");
  choose("Pie chart");
  set("Value", "costs");
  choose("KPI card");
  expect(values()).toEqual(["costs"]);
  choose("Map");
  choose("Pie chart");
  expect(values()).toEqual(["costs"]);
  set("Value", "orders");
  choose("KPI card");
  expect(values()).toEqual(["orders"]);
  set("Value", "costs");
  choose("Pie chart");
  expect(values()).toEqual(["costs"]);
  choose("Bar chart");
  expect(values()).toEqual(["orders", "costs"]);
});

const old = { x: "month", series: [{ column: "profit" }, { column: "loss" }], goals: [{ value: 3 }] };
it.each<[string, NamedChartSpec, ChartType, Partial<NamedChartSpec>]>([
  [
    "a chart after a map",
    { type: "map", x: "channel", series: [], formerly: { chart: { type: "line", ...old } } },
    "bar",
    { x: "day", series: [{ column: "orders" }, { column: "costs" }] },
  ],
  [
    "an empty chart after a map",
    { type: "map", x: "channel", series: [], formerly: { chart: { type: "kpi", x: "", series: [] } } },
    "kpi",
    { x: "day", series: [{ column: "orders" }] },
  ],
  [
    "a map after a chart",
    {
      type: "bar",
      x: "day",
      series: [{ column: "orders" }],
      formerly: { map: { type: "map", x: "", latitude: "north", longitude: "east", series: [] } },
    },
    "map",
    { x: "", series: ["day", "channel", "orders", "costs"].map((column) => ({ column })) },
  ],
  [
    "values after a pie",
    {
      type: "pie",
      x: "day",
      series: [{ column: "orders" }],
      formerly: {
        chart: { type: "bar", x: "day", series: [{ column: "orders" }, { column: "profit" }, { column: "costs" }] },
      },
    },
    "bar",
    { x: "day", series: [{ column: "orders" }, { column: "costs" }] },
  ],
  ["an axis after a card", { type: "kpi", x: "month", series: [{ column: "costs" }] }, "bar", { x: "day" }],
])("does not bring back columns that are gone: %s", (_, spec, type, expected) => {
  const next = changeType(orders, spec, type);
  expect(next).toMatchObject({ type, ...expected });
  expect(next.latitude).toBeUndefined();
  expect(next.goals).toBeUndefined();
});

it("offers only what draws cohorts rightly, and says why", () => {
  const cohorts = result(
    {
      cohort: "date",
      people_in_cohort: "bigint",
      periods_later: "integer",
      people: "bigint",
      percent: "numeric",
      is_over: "boolean",
    },
    ["2026-01-01", "2", "0", "2", "100.00", "t"],
    ["2026-01-01", "2", "1", "1", "50.00", "t"],
  );
  const saved = show(cohorts);
  expect(screen.getAllByRole("radio").map((radio) => radio.getAttribute("aria-label"))).toEqual([
    "Line chart",
    "Area chart",
    "Bar chart",
    "Scatter chart",
    "Pivot table",
    "Cohorts",
  ]);
  expect(screen.getByText(/percents of different cohorts cannot be added up/)).toBeDefined();
  set("Show", "people");
  choose("Bar chart");
  expect(saved()).toMatchObject({
    type: "bar",
    x_column: "periods_later",
    group_column: "cohort",
    stacked: false,
    series: [{ column: "people" }],
  });
  for (const label of ["Stacked", "Group by", "Horizontal axis"]) {
    expect(screen.queryByLabelText(label)).toBeNull();
  }
  choose("Pivot table");
  expect(saved()).toMatchObject({
    type: "pivot",
    x_column: "cohort",
    group_column: "periods_later",
    show_totals: false,
    series: [{ column: "people" }],
  });
  expect(screen.queryByLabelText("Totals")).toBeNull();
  choose("Cohorts");
  expect(saved()).toMatchObject({ type: "cohort", x_column: null, series: [{ column: "people" }] });
});

it("divides a gauge into ranges, with one goal", () => {
  const saved = show();
  choose("Gauge");
  set("Highest", "100");
  fireEvent.click(screen.getByRole("button", { name: "Add a range" }));
  set("Name of range 1", "Low");
  fireEvent.click(screen.getByRole("button", { name: "Add another range" }));
  set("Start of range 2", "80");
  set("Colour of range 2", "blue");
  fireEvent.click(screen.getByRole("button", { name: "Add a goal" }));
  set("Value of goal", "90");
  expect(screen.queryByRole("button", { name: "Add another goal" })).toBeNull();
  expect(saved()).toMatchObject({
    type: "gauge",
    x_column: null,
    y_min: null,
    y_max: 100,
    series: [{ column: "orders" }],
    ranges: [
      { from: 0, label: "Low", color: "green" },
      { from: 80, label: "", color: "blue" },
    ],
    goals: [{ value: 90 }],
  });
  set("Start of range 2", "120");
  expect(screen.getByText("Must be below the highest value.")).toBeDefined();
  // Another chart has no ranges.
  choose("KPI card");
  expect(saved()).toMatchObject({ type: "kpi", y_max: null, ranges: [], goals: [] });
});

it("lets the start of a range be typed anew", () => {
  const saved = show(orders, {
    type: "gauge",
    x: "",
    series: [{ column: "orders" }],
    ranges: [{ from: 50, color: "red" }],
  });
  set("Start of range 1", "");
  expect(screen.getByLabelText<HTMLInputElement>("Start of range 1").value).toBe("");
  set("Start of range 1", "7");
  expect(saved().ranges).toEqual([{ from: 7, label: "", color: "red" }]);
});

it("keeps a chart while somebody tries a box plot, which does not fit", () => {
  const saved = show(orders, {
    type: "bar",
    x: "day",
    group: "channel",
    combine: "max",
    series: [{ column: "costs", label: "Spent", color: 5 }],
    goals: [{ value: 3 }],
  });
  choose("Box plot");
  expect(screen.getByText(/A box plot draws what PostgreSQL worked out/)).toBeDefined();
  choose("Bar chart");
  expect(saved()).toMatchObject({
    type: "bar",
    x_column: "day",
    group_column: "channel",
    combine: "max",
    series: [{ column: "costs", label: "Spent", color: 5 }],
    goals: [{ value: 3 }],
  });
});

it("asks where flows start and end, and lets both trade places", () => {
  const pages = result(
    { day: "date", target: "text", source: "text", visits: "integer" },
    ["2026-01-01", "Shop", "Home", "5"],
    ["2026-01-01", "Paid", "Shop", "3"],
  );
  const saved = show(pages);
  choose("Sankey diagram");
  expect(saved()).toMatchObject({
    type: "sankey",
    x_column: "source",
    group_column: "target",
    combine: "none",
    series: [{ column: "visits" }],
  });
  expect(optionsOf("To")).not.toContain("None");
  set("From", "target");
  expect(saved()).toMatchObject({ x_column: "target", group_column: "source" });
  choose("Line chart");
  expect(saved()).toMatchObject({ type: "line", x_column: "target", group_column: "source" });
});

it("remembers whether the settings stand beside the chart in a narrow window", () => {
  localStorage.clear();
  // The styles show one of the two buttons: this is the one where both fit.
  const button = () =>
    screen.getAllByRole("button", { name: /settings$/ }).find((each) => each.hasAttribute("aria-expanded"));
  show();
  expect(button()?.getAttribute("aria-expanded")).toBe("false");
  fireEvent.click(button() ?? document.body);
  expect(button()?.getAttribute("aria-expanded")).toBe("true");
  cleanup();
  show();
  expect(button()?.getAttribute("aria-expanded")).toBe("true");
  // Somebody else at the same browser has their own choice.
  const { result: other } = renderHook(() => useChartSettings("u2"));
  expect(other.current[0]).toBe(false);
  localStorage.clear();
});

it("suggests to summarize raw rows, and still draws them if somebody chooses a type", () => {
  const onSummarize = vi.fn();
  const customers = result({ id: "integer", joined_at: "date" }, ["1", "2026-01-01"], ["2", "2026-01-02"]);
  const saved = show(customers, undefined, { rows: "listed", onSummarize });
  expect(screen.getByRole("heading", { name: "Summarize the rows first" })).toBeDefined();
  expect(screen.getAllByRole<HTMLInputElement>("radio").some(({ checked }) => checked)).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "Add a calculation" }));
  expect(onSummarize).toHaveBeenCalledOnce();
  const line = screen.getByRole("radio", { name: "Line chart" });
  line.focus();
  choose("Line chart");
  expect(document.activeElement).toBe(line);
  expect(line.isConnected).toBe(true);
  expect(saved()).toMatchObject({ type: "line", x_column: "joined_at", series: [{ column: "id" }] });
  expect(screen.queryByRole("heading", { name: "Summarize the rows first" })).toBeNull();
});

it("offers the first step also for rows without any number", () => {
  show(result({ name: "text", city: "text" }, ["Ada", "Rome"]), undefined, { rows: "listed" });
  expect(screen.getByRole("heading", { name: "Summarize the rows first" })).toBeDefined();
  expect(screen.queryByText(/choose a chart in the settings/)).toBeNull();
});

it("says that the columns of a chart are gone also if nothing else is suggested, with a way out", () => {
  const onSummarize = vi.fn();
  show(
    result({ id: "integer", joined_at: "date" }, ["1", "2026-01-01"], ["2", "2026-01-02"]),
    { type: "bar", x: "city", series: [{ column: "sales" }] },
    { rows: "listed", onSummarize },
  );
  expect(screen.getByText(/^The result does not have the columns that this chart needs/)).toBeDefined();
  fireEvent.click(screen.getByRole("button", { name: "Add a calculation" }));
  expect(onSummarize).toHaveBeenCalledOnce();
});

it("does not tell people to summarize what they cannot change, or what is summarized", () => {
  show(result({ id: "integer", count: "bigint" }, ["1", "5"], ["2", "6"]), undefined, { isFixed: true });
  expect(screen.getByRole("radio", { name: "Bar chart", checked: true })).toBeDefined();
  expect(screen.queryByRole("heading", { name: "Summarize the rows first" })).toBeNull();
  cleanup();
  show(result({ region: "text", user_id: "integer" }, ["North", "5"], ["South", "6"]), undefined, {
    rows: "summarized",
    onSummarize: vi.fn(),
  });
  expect(screen.getByRole("heading", { name: "No obvious chart" })).toBeDefined();
  expect(screen.queryByRole("button", { name: "Add a calculation" })).toBeNull();
  cleanup();
  show(result({ region: "text" }, ["North"], ["South"]), undefined, { rows: "summarized" });
  expect(screen.getByText("The result has no column with numbers.")).toBeDefined();
  expect(screen.queryByText(/identifiers/)).toBeNull();
  cleanup();
  show(
    result({ region: "text" }, ["North"], ["South"]),
    { type: "bar", x: "city", series: [{ column: "sales" }] },
    { isFixed: true },
  );
  expect(screen.getByText("The result does not have the columns that this chart needs.")).toBeDefined();
});

it("chooses up to four rings of a sunburst, each with a column of its own", () => {
  const paths = result(
    { region: "text", shop: "text", kind: "text", sold: "integer" },
    ["North", "A", "Shoes", "5"],
    ["South", "B", "Hats", "4"],
  );
  const saved = show(paths, { type: "pie", x: "region", series: [{ column: "sold" }] });
  choose("Sunburst");
  expect(saved()).toMatchObject({ type: "sunburst", x_column: "region", group_column: "shop", level_columns: [] });
  expect(optionsOf("Third ring")).toEqual(["None", "kind", "sold"]);
  expect(screen.queryByLabelText("Fourth ring")).toBeNull();
  set("Third ring", "kind");
  set("Fourth ring", "sold");
  expect(saved()).toMatchObject({ level_columns: ["kind", "sold"] });
  set("Third ring", "");
  expect(saved()).toMatchObject({ level_columns: ["sold"] });
  set("Second ring", "sold");
  expect(saved()).toMatchObject({ group_column: "sold", level_columns: [] });
});

it("forgets the second ring that it chose by itself", () => {
  const paths = result({ region: "text", shop: "text", sold: "integer" }, ["North", "A", "5"], ["South", "B", "4"]);
  const bars: NamedChartSpec = { type: "bar", x: "region", series: [{ column: "sold" }] };
  const rings = changeType(paths, bars, "sunburst");
  expect(rings).toMatchObject({ group: "shop" });
  expect(changeType(paths, rings, "bar").group).toBeUndefined();
  // One that a person chose stays.
  const kinds = result(
    { region: "text", shop: "text", kind: "text", sold: "integer" },
    ["North", "A", "Shoes", "5"],
    ["South", "B", "Hats", "4"],
  );
  expect(changeType(kinds, { ...changeType(kinds, bars, "sunburst"), group: "kind" }, "treemap").group).toBe("kind");
  // Without another column, it says what is missing and loses nothing.
  const amounts = result(
    { region: "text", orders: "integer", sold: "integer" },
    ["North", "1", "5"],
    ["South", "2", "4"],
  );
  const pie: NamedChartSpec = { type: "pie", x: "region", series: [{ column: "sold", label: "Sold" }] };
  expect(changeType(amounts, changeType(amounts, pie, "sunburst"), "pie").series).toEqual([
    { column: "sold", label: "Sold" },
  ]);
  expect(changeType(paths, changeType(paths, { ...bars, group: "shop" }, "sunburst"), "bar").group).toBe("shop");
});
