import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { expect, it, vi } from "vitest";

import { resultFromColumns, type Value } from "../results/resultSet";
import { ChartPane } from "./ChartPane";
import { type NamedChartSpec, tableVisualization, toVisualization } from "./visualization";

// It draws on a canvas, which jsdom does not have.
vi.mock("../charts/ChartCanvas", () => ({ default: () => null }));

const result = (names: Record<string, string>, ...rows: Value[][]) =>
  resultFromColumns(
    Object.entries(names).map(([name, type]) => ({ name, type })),
    Object.keys(names).map((_, column) => rows.map((row) => row[column] ?? null)),
  );
const orders = result({ day: "date", channel: "text", orders: "integer", costs: "numeric" }, ["2026-01-01", "Online", "5", "1.5"], ["2026-01-01", "Online", "6", "2.5"]);

/** Shows the pane, and returns what would be saved. */
function show(rows = orders) {
  let latest: NamedChartSpec | undefined;
  function Page() {
    const [chart, setChart] = useState<NamedChartSpec>();
    return <ChartPane result={rows} label="Orders" chart={chart} onChange={(next) => { latest = next; setChart(next); }} />;
  }
  render(<Page />);
  return () => toVisualization(latest, tableVisualization);
}
const set = (label: string | RegExp, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const choose = (type: string) => fireEvent.click(screen.getByRole("radio", { name: type }));
const optionsOf = (label: string) => [...(screen.getByLabelText<HTMLSelectElement>(label)).options].map(({ text }) => text);

it("asks how to combine rows only when they can meet", async () => {
  const saved = show();
  expect(screen.queryByLabelText("Rows for the same place")).toBeNull();
  expect(optionsOf("Group by")).toEqual(["None", "channel", "orders", "costs"]);
  set("Group by", "channel");
  expect(await screen.findByText(/^2 rows have the same/)).toBeDefined();
  set("Rows for the same place", "sum");
  expect(await screen.findByText("1 value adds up several rows.")).toBeDefined();
  set("Value", "costs");
  expect(saved()).toMatchObject({ type: "line", group_column: "channel", combine: "sum", series: [{ column: "costs" }] });
  set("Group by", "");
  expect(saved()).toMatchObject({ group_column: null, combine: "none" });
});

it("changes to a pivot table that adds up, with totals", async () => {
  const saved = show();
  choose("Pivot table");
  set("Columns", "channel");
  expect(await screen.findByRole("rowheader", { name: "Total" })).toBeDefined();
  expect(saved()).toMatchObject({ type: "pivot", x_column: "day", group_column: "channel", combine: "sum", show_totals: true });
  set("Rows for the same place", "none");
  expect(screen.getByLabelText<HTMLInputElement>("Totals").disabled).toBe(true);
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
    y_title: "Orders per day", y_min: 10, y_max: null, number_style: "compact", decimals: 10, number_prefix: "€ ", date_style: "month", show_legend: false,
    series: [{ column: "orders", label: "Sold", color: 3 }, { column: "costs", label: "", color: null }],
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

it("drops the values that another type does not show", () => {
  const saved = show();
  choose("KPI card");
  choose("Line chart");
  expect(saved().series).toMatchObject([{ column: "orders", label: "", color: null }]);
  expect(saved().series).toHaveLength(1);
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
  expect(saved()).toMatchObject({ type: "bar", series: [{ as_line: false, right_axis: false }, { as_line: true, right_axis: true }], right_title: "Costs in euros", right_number_prefix: "€" });
  set("Draw costs as", "line");
  expect(saved()).toMatchObject({ series: [{ as_line: false }, { as_line: true, right_axis: false }], right_title: "", right_number_prefix: "" });
});

it("adds goals with a number or a column, and removes them", () => {
  const saved = show();
  fireEvent.click(screen.getByRole("button", { name: "Add a goal" }));
  expect(saved().goals).toEqual([]);
  set("Value of goal", "7.5");
  set("Name of goal", "Target");
  fireEvent.click(screen.getByRole("button", { name: "Add another goal" }));
  set("Number of goal 2", "costs");
  expect(saved().goals).toEqual([{ label: "Target", value: 7.5, column: null, right_axis: false }, { label: "", value: null, column: "costs", right_axis: false }]);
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
  const saved = show(result({ day: "date", ...Object.fromEntries(names.map((name) => [name, "integer"])) }, ["2026-01-01", ...names.map(() => "1")]));
  fireEvent.click(screen.getByRole("checkbox", { name: "n8" }));
  for (const name of names.slice(0, 7)) {
    set(`Axis of ${name}`, "right");
  }
  expect(optionsOf("Axis of n7")).toEqual(["Left"]);
  expect(optionsOf("Axis of n8")).toEqual(["Left", "Right"]);
  expect(saved().series.map(({ right_axis: right }) => right)).toEqual([true, true, true, true, true, true, true, false, false]);
});

it("says when two axes do not share zero", () => {
  show();
  set("Axis of costs", "right");
  expect(screen.getByText(/zero at the same height, unless fixed ends/)).toBeDefined();
});
