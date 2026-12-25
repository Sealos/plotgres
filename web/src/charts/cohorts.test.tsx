import { render, screen, within } from "@testing-library/react";
import { expect, it } from "vitest";

import { resultFromColumns, type ResultSet } from "../results/resultSet";
import { Chart } from "./Chart";
import { PartContext } from "./part";

/** Three cohorts of months. The last month is not over: 1 of 2 came back in it, and 4 people are new so far. */
const rows = [
  ["2026-01-01", "3", "0", "3", "100.00", "t"], ["2026-01-01", "3", "1", "0", "0.00", "t"], ["2026-01-01", "3", "2", "3", "100.00", "f"],
  ["2026-02-01", "1000", "0", "1000", "100.00", "t"], ["2026-02-01", "1000", "1", "1", "0.10", "f"],
  ["2026-03-01", "4", "0", "4", "100.00", "f"],
];

function result(truncated = false, all = rows): ResultSet {
  const columns = [
    { name: "cohort", type: "date", title: "First month", period: "month" as const }, { name: "people_in_cohort", type: "bigint", title: "People" }, { name: "periods_later", type: "integer", title: "Months later" },
    { name: "people", type: "bigint", title: "People who came" }, { name: "percent", type: "numeric", title: "Percent of the cohort" }, { name: "is_over", type: "boolean", title: "The month is over" },
  ];
  return resultFromColumns(columns, columns.map((_, column) => all.map((row) => row[column] ?? null)), truncated);
}

const show = (column: "percent" | "people", of = result()) => {
  render(
    <PartContext value={{ choose: () => { throw new Error("A cell does nothing"); }, action: "Go deeper", isChosen: false }}>
      <Chart result={of} spec={{ type: "cohort", x: "", series: [{ column }] }} label="Customers" />
    </PartContext>,
  );
  return within(screen.getByRole("table")).getAllByRole("row").map((row) => within(row).queryAllByRole("cell").map(({ textContent }) => textContent));
};

it("shows percent beside the size of each cohort, with empty cells for what nobody can have reached", () => {
  const [, january, february, march, average] = show("percent");
  expect(january).toEqual(["3", "100%", "0%", "100%, this month is not over yet"]);
  expect(february).toEqual(["1,000", "100%", "0.1%, this month is not over yet", ""]);
  expect(march).toEqual(["4", "100%, this month is not over yet", "", ""]);
  // Without the months that are not over, and with nothing where there are only such.
  expect(average).toEqual(["501.5", "100%", "0%", ""]);
  expect(screen.getAllByRole("columnheader").map(({ textContent }) => textContent)).toEqual(["First monthPercent by months later", "People", "0", "1", "2"]);
  expect(screen.getByRole("rowheader", { name: "Average" })).toBeTruthy();
  expect(screen.getByText("Pale numbers are of a month that is not over yet. The averages leave them out.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: /Go deeper/ })).toBeNull();
});

it("shows numbers, with shades that still follow the percent", () => {
  const [, january, , , average] = show("people");
  expect(january).toEqual(["3", "3", "0", "3, this month is not over yet"]);
  expect(average).toEqual(["501.5", "501.5", "0", ""]);
  const [full, none, unfinished] = screen.getAllByRole("cell").slice(1);
  expect(full?.style.background).toContain("45%");
  expect(none?.style.background).toContain(" 0%");
  expect(unfinished?.style.background).toBe("");
});

it("weighs each cohort by its people, and does not write a few as none", () => {
  const all = [
    ["2025-01-01", "1", "0", "1", "100.00", "t"], ["2025-01-01", "1", "1", "1", "100.00", "t"],
    ["2025-02-01", "9999", "0", "9999", "100.00", "t"], ["2025-02-01", "9999", "1", "4", "0.04", "t"],
    ["2025-03-01", "30000", "0", "30000", "100.00", "t"], ["2025-03-01", "30000", "1", "1", "0.00", "t"], ["2025-03-01", "30000", "2", "29999", "100.00", "t"],
  ];
  const [, , february, march, average] = show("percent", result(false, all));
  expect(february?.[2]).toBe("< 0.1%");
  expect(march?.slice(2)).toEqual(["< 0.1%", "> 99.9%"]);
  // The average of both shares would be 50%.
  expect(average?.[2]).toBe("< 0.1%");
  expect(screen.queryByText(/Pale/)).toBeNull();
});

it("has no averages of a result that is cut", () => {
  expect(show("percent", result(true))).toHaveLength(4);
  expect(screen.getByText("There are no averages, because rows are missing.")).toBeTruthy();
});

it("says what is missing", () => {
  render(<Chart result={resultFromColumns([{ name: "cohort", type: "date" }], [["2026-01-01"]])} spec={{ type: "cohort", x: "", series: [{ column: "percent" }] }} label="Customers" />);
  expect(screen.getByText(/Cohorts need the columns cohort, people_in_cohort/)).toBeTruthy();
});
