import { fireEvent, render, screen, within } from "@testing-library/react";
import { expect, it } from "vitest";

import { resultFromColumns } from "../results/resultSet";
import { Chart } from "./Chart";
import type { ChartSpec } from "./model";

const pivot: ChartSpec = { type: "pivot", x: "day", group: "channel", series: [{ column: "orders" }] };
const result = (size: number, truncated = false) =>
  resultFromColumns(
    [
      { name: "day", type: "text" },
      { name: "channel", type: "text" },
      { name: "orders", type: "integer" },
    ],
    [
      Array.from({ length: size }, (_, row) => `day ${String(row)}`),
      Array.from({ length: size }, (_, row) => `<i>${String(row % 2)}</i>`),
      Array.from({ length: size }, () => "1000"),
    ],
    truncated,
  );

it("shows a pivot table with headings, totals and the result behind it", () => {
  render(<Chart result={result(3)} spec={pivot} label="Orders" />);
  expect(screen.getAllByRole("columnheader").map(({ textContent }) => textContent)).toEqual([
    "dayorders by channel",
    "<i>0</i>",
    "<i>1</i>",
    "Total",
  ]);
  expect(
    within(screen.getAllByRole("row").at(-1) ?? document.body)
      .getAllByRole("cell")
      .map(({ textContent }) => textContent),
  ).toEqual(["2,000", "1,000", "3,000"]);
  expect(screen.getByRole("button", { name: "Show as table" })).toBeDefined();
});

it("adds rows of a long pivot table on request, and its totals have them from the start", () => {
  render(<Chart result={result(450)} spec={pivot} label="Orders" />);
  const count = () => screen.getAllByRole("rowheader").length - 1;
  expect(count()).toBe(200);
  expect(screen.getByText("Showing 200 of 450 rows.")).toBeDefined();
  expect(screen.getByText("450,000")).toBeDefined();
  fireEvent.click(screen.getByRole("button", { name: "Show more rows" }));
  fireEvent.click(screen.getByRole("button", { name: "Show more rows" }));
  expect(count()).toBe(450);
  expect(screen.queryByRole("button", { name: "Show more rows" })).toBeNull();
});

it("says that long gaps are not filled, in the chart and in its table", async () => {
  render(<Chart result={{ ...result(3), hasGaps: true }} spec={pivot} label="Orders" />);
  expect(screen.getByText("Some periods without rows are missing")).toBeDefined();
  fireEvent.click(screen.getByRole("button", { name: "Show as table" }));
  expect(await screen.findAllByText("Some periods without rows are missing")).toHaveLength(1);
});

it("says that columns are missing", () => {
  render(<Chart result={result(90)} spec={{ ...pivot, x: "channel", group: "day" }} label="Orders" />);
  expect(screen.getByText("Showing the first 60 of 90 columns.")).toBeDefined();
  expect(screen.getByText("The totals include everything.")).toBeDefined();
});

it("has a column for each value without groups", () => {
  render(
    <Chart
      result={result(2)}
      spec={{ type: "pivot", x: "day", series: [{ column: "orders" }, { column: "orders", label: "Again" }] }}
      label="Orders"
    />,
  );
  expect(screen.getAllByRole("columnheader").map(({ textContent }) => textContent)).toEqual(["day", "orders", "Again"]);
});

it("compares the number of a card with another one", () => {
  const values = resultFromColumns(
    ["now", "before"].map((name) => ({ name, type: "bigint" })),
    [["9007199254740993"], ["9007199254740992"]],
  );
  render(
    <Chart
      result={values}
      spec={{ type: "kpi", x: "", compare: "before", series: [{ column: "now", label: "Orders" }] }}
      label="Orders"
    />,
  );
  expect(screen.getByText("9,007,199,254,740,993")).toBeDefined();
  expect(screen.getByText(/^\+?1/, { exact: false, selector: "span" }).textContent).toBe("▲ +1 (less than 0.1%)");
});

it.each<[ChartSpec["format"], string, string, string]>([
  [{ decimals: 0, prefix: "€" }, "1.025", "1", "▲ +€0.025 (+2.5%)"],
  [{ decimals: 0 }, "0.9996", "1", "▼ -0.0004 (less than 0.1%)"],
  [{ numbers: "percent" }, "0.50001", "0.5", "▲ +0.001% (less than 0.1%)"],
  [{ decimals: 0 }, "1.0", "1", "= 0 (0%)"],
])("shows a change that is too small for the settings, with %o", (format, now, before, expected) => {
  const values = resultFromColumns(
    ["now", "before"].map((name) => ({ name, type: "numeric" })),
    [[now], [before]],
  );
  render(
    <Chart
      result={values}
      spec={{ type: "kpi", x: "", compare: "before", series: [{ column: "now" }], ...(format && { format }) }}
      label="Orders"
    />,
  );
  expect(screen.getByText(/%\)$/, { selector: "span" }).textContent).toBe(expected);
});

it("shows NULL on a card as a word", () => {
  const values = resultFromColumns(
    [
      { name: "now", type: "bigint" },
      { name: "before", type: "bigint" },
    ],
    [[null], ["0"]],
  );
  render(
    <Chart
      result={values}
      spec={{ type: "kpi", x: "", compare: "before", series: [{ column: "now" }] }}
      label="Orders"
    />,
  );
  expect(screen.getByText("NULL")).toBeDefined();
  expect(screen.getByText("before: 0")).toBeDefined();
});

it("compares numbers that are larger than those of JavaScript", () => {
  const values = resultFromColumns(
    ["now", "before"].map((name) => ({ name, type: "numeric" })),
    [["3e308"], ["2e308"]],
  );
  render(
    <Chart
      result={values}
      spec={{ type: "kpi", x: "", compare: "before", series: [{ column: "now" }] }}
      label="Orders"
    />,
  );
  expect(screen.getByText(/\(\+50%\)/)).toBeDefined();
});
