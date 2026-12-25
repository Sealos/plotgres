import { fireEvent, render, screen, within } from "@testing-library/react";
import { expect, it } from "vitest";

import type { TableColumn } from "../api/types";
import { Chart } from "../charts/Chart";
import { rememberShown, ShownContext } from "../charts/shown";
import { rowsOf } from "../test/draw";
import { DashboardSheet, type PaperCard, QuestionSheet } from "./Sheet";

const column = (name: string, more: Partial<TableColumn> = {}): TableColumn =>
  ({ column: name, label: "", hidden: false, width: null, number_style: "auto", decimals: null, number_prefix: "", number_suffix: "", date_style: "auto", colors: [], link: null, ...more });
const place = { x: 0, y: 0, width: 12, height: 5 };
const people = rowsOf({ person: "text", salary: "integer" }, ...Array.from({ length: 50 }, (_, row) => [`Person ${String(row + 1)}`, String(row * 1111)]));

it("has the name, the tab, the filters and the time, and never a hidden column", () => {
  const card: PaperCard = { key: "a", title: "People", place, content: { kind: "rows", result: people, spec: undefined, columns: [column("salary", { hidden: true })] } };
  render(<DashboardSheet title="Team" tab="Today" filters="City: Bari" at={Date.UTC(2026, 11, 25, 14, 32)} cards={[card]} />);
  expect(screen.getByRole("heading", { level: 1 }).textContent).toBe("Team");
  for (const text of ["Today", "City: Bari", /^As of Dec 25, 2026, \d\d:\d\d/, "Only the first 32 of 50 rows are here."]) {
    expect(screen.getByText(text)).toBeDefined();
  }
  expect(screen.getAllByRole("columnheader").map(({ textContent }) => textContent)).toEqual(["person"]);
  expect(document.body.textContent).not.toMatch(/salary|1,?111/);
});

it("says that a result went on, and shows the rows in the order of the screen", () => {
  const memory = rememberShown()("");
  memory.keep({ sort: { name: "person", type: "text", column: 0, descending: true } });
  render(<QuestionSheet title="People" at={0} shown={memory} content={{ kind: "rows", result: { ...people, truncated: true }, spec: undefined, columns: [column("salary", { hidden: true })] }} />);
  expect(screen.getAllByRole("cell")[0]?.textContent).toBe("Person 9");
  expect(screen.getByText("Only the first 50 of more than 50 rows are here.")).toBeDefined();
});

it("says what is missing in place of a card", () => {
  render(<DashboardSheet title="Team" at={0} cards={[{ key: "a", title: "Late", place, content: { kind: "note", text: "This card has no answer." } }]} />);
  expect(within(screen.getByRole("region", { name: "Late" })).getByText("This card has no answer.")).toBeDefined();
});

it("has a chart as somebody left it on the screen: the same colours, no series that is off, and no buttons to press", () => {
  const shares = rowsOf({ country: "text", share: "integer" }, ["Italy", "50"], ["Sweden", "30"], ["Portugal", "20"]);
  const spec = { type: "pie", x: 0, series: [{ column: 1 }] } as const;
  const memory = rememberShown()("");
  const { unmount } = render(<ShownContext value={memory}><Chart result={shares} spec={spec} label="Countries" /></ShownContext>);
  const colorOf = (name: string) => screen.getByRole("button", { name: new RegExp(name), hidden: true }).querySelector("span")?.getAttribute("style");
  const color = colorOf("Sweden");
  fireEvent.click(screen.getByRole("button", { name: /Italy/ }));
  unmount();
  render(<QuestionSheet title="Countries" at={0} shown={memory} content={{ kind: "rows", result: shares, spec }} />);
  expect(screen.queryByText("Italy")).toBeNull();
  expect(colorOf("Sweden")).toBe(color);
  expect(screen.queryByRole("button", { name: /Show as table|Save as a picture/ })).toBeNull();
});
