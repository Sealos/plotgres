import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { useState } from "react";
import { beforeEach, expect, it, vi } from "vitest";

import type { TableColumn } from "../api/types";
import { InnerLinksContext } from "../results/links";
import { resultFromColumns } from "../results/resultSet";
import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { plainColumn } from "./tableColumns";
import { TablePane } from "./TablePane";

beforeEach(() => {
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(900);
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(600);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(600);
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(900);
  vi.spyOn(Element.prototype, "scrollHeight", "get").mockReturnValue(10_000_000);
  vi.spyOn(Element.prototype, "scrollWidth", "get").mockReturnValue(10_000_000);
});

const result = resultFromColumns(
  [
    { name: "id", type: "integer" },
    { name: "city", type: "text" },
    { name: "total", type: "numeric" },
    { name: "day", type: "date" },
  ],
  [
    ["1", "2"],
    ["Oslo", null],
    ["5", "1500"],
    ["2026-01-31", "2026-02-01"],
  ],
);

const answers: Record<string, unknown> = {
  "/api/dashboards": { dashboards: [{ id: "d1", name: "One city", tags: [] }] },
  "/api/dashboards/d1": {
    filters: [
      { id: "f1", name: "town", label: "Town", type: "text", default_value: null },
      { id: "f2", name: "days", label: "Days", type: "period", default_value: null },
    ],
  },
};

async function show(start: readonly TableColumn[] = [], shownResult = result) {
  let latest = start;
  const session = testSession();
  vi.spyOn(session.api, "request").mockImplementation((path) => Promise.resolve(answers[path] as never));
  const go = vi.fn();
  function Page() {
    const [settings, setSettings] = useState(start);
    latest = settings;
    return <TablePane result={shownResult} label="Orders" settings={settings} open onChange={setSettings} />;
  }
  render(
    <SessionContext value={session}>
      <InnerLinksContext value={{ hrefOf: (path) => path, go }}>
        <Page />
      </InnerLinksContext>
    </SessionContext>,
  );
  const grid = await screen.findByRole("grid", { name: "Orders" });
  const headings = () =>
    within(grid)
      .getAllByRole("columnheader")
      .slice(1)
      .map((heading) => heading.querySelector('[class*="name"]')?.textContent);
  return { grid, headings, go, settings: () => latest };
}

const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const enter = (label: string, value: string) => {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
};

it("moves, hides and renames columns", async () => {
  const { headings, settings } = await show();
  press("Move total up");
  expect(headings()).toEqual(["id", "total", "city", "day"]);
  expect(screen.getByText("total is number 2 of 4")).toBeDefined();
  press("Hide id");
  expect(headings()).toEqual(["total", "city", "day"]);
  press("city");
  enter("Heading", "Town");
  expect(headings()).toEqual(["total", "Town", "day"]);
  press("Hide total");
  press("Hide day");
  expect(screen.getByRole<HTMLButtonElement>("button", { name: "Hide Town" }).disabled).toBe(true);
  press("Show id");
  expect(settings().map(({ column, hidden }) => [column, hidden])).toEqual([
    ["total", true],
    ["city", false],
    ["day", true],
  ]);
  press("Reset all columns");
  expect(headings()).toEqual(["id", "city", "total", "day"]);
});

it("hides columns that share a name, all together", async () => {
  const joined = resultFromColumns(
    [
      { name: "id", type: "integer" },
      { name: "city", type: "text" },
      { name: "id", type: "integer" },
    ],
    [["1"], ["Oslo"], ["2"]],
  );
  const { headings, settings } = await show([], joined);
  expect(headings()).toEqual(["id", "city", "id"]);
  press("Hide 2 columns named id");
  expect(headings()).toEqual(["city"]);
  expect(settings()).toEqual([{ ...plainColumn("id"), hidden: true }]);
  expect(screen.getByRole<HTMLButtonElement>("button", { name: "Hide city" }).disabled).toBe(true);
  press("Show 2 columns named id");
  expect(headings()).toEqual(["id", "city", "id"]);
  expect(settings()).toEqual([]);
  press("Hide city");
  expect(screen.getByRole<HTMLButtonElement>("button", { name: "Hide 2 columns named id" }).disabled).toBe(true);
});

it("formats numbers and dates, and colours values", async () => {
  const { grid } = await show();
  press("total");
  enter("Decimals", "2");
  enter("Before", "€");
  press("Add a colour");
  enter("Value", "10");
  const small = within(grid).getByText("€5.00");
  expect(small.dataset.color).toBe("red");
  expect(within(grid).getByText("€1,500.00").dataset.color).toBeUndefined();
  press("day");
  enter("Dates", "year");
  expect(within(grid).getAllByText("2026")).toHaveLength(2);
});

it("takes a width from the field and from the table, once it is complete", async () => {
  const { grid, settings } = await show();
  press("city");
  enter("Width in pixels", "1");
  expect(settings()).toEqual([]);
  expect(screen.getByText("From 48 to 1200.")).toBeDefined();
  enter("Width in pixels", "150");
  const heading = within(grid).getByRole("columnheader", { name: /city/ });
  expect(heading.style.width).toBe("150px");
  act(() => {
    heading.focus();
  });
  fireEvent.keyDown(heading, { key: "ArrowRight", altKey: true });
  expect(settings()).toMatchObject([{ column: "city", width: 166 }]);
  expect(screen.getByLabelText<HTMLInputElement>("Width in pixels").value).toBe("166");
});

it("leads to other sites and to dashboards with the value as a filter", async () => {
  const { grid, go, settings } = await show();
  press("city");
  enter("Leads to", "address");
  expect(screen.getByText(/write the host yourself/)).toBeDefined();
  enter("Address", "https://example.org/{{id}}");
  const outside = within(grid).getByRole("link", { name: "Oslo" });
  expect([outside.getAttribute("href"), outside.getAttribute("target"), outside.getAttribute("rel")]).toEqual([
    "https://example.org/1",
    "_blank",
    "noopener noreferrer",
  ]);
  enter("Leads to", "dashboard");
  await screen.findByRole("option", { name: "One city" });
  enter("Dashboard", "d1");
  enter("Leads to", "dashboard");
  await screen.findByRole("option", { name: "One city" });
  enter("Dashboard", "d1");
  await waitFor(() => {
    expect(screen.getByLabelText("Filter Town")).toBeDefined();
  });
  expect(screen.queryByLabelText("Filter Days")).toBeNull();
  enter("Filter Town", "city");
  const inside = within(grid).getByRole("link", { name: "Oslo" });
  expect(inside.getAttribute("href")).toBe("/dashboards/d1?town=Oslo");
  fireEvent.click(inside);
  expect(go).toHaveBeenCalledWith("/dashboards/d1?town=Oslo");
  // The one that is NULL leads nowhere, and the active one also has its link below the table.
  expect(within(grid).getAllByRole("link")).toHaveLength(1);
  act(() => {
    inside.closest<HTMLElement>('[role="gridcell"]')?.focus();
  });
  expect(screen.getByRole("link", { name: "Open link" }).getAttribute("href")).toBe("/dashboards/d1?town=Oslo");
  expect(settings()[0]?.link).toMatchObject({
    kind: "dashboard",
    dashboard_id: "d1",
    filters: [{ filter_id: "f1", column: "city" }],
  });
});
it("takes a dragged column to the place of another one, also the last", async () => {
  const { headings } = await show();
  const row = (name: string) => screen.getByRole("button", { name }).closest("li > div") ?? document.body;
  const dataTransfer = { effectAllowed: "" };
  fireEvent.dragStart(row("id"), { dataTransfer });
  fireEvent.dragOver(row("day"), { dataTransfer });
  fireEvent.drop(row("day"), { dataTransfer });
  expect(headings()).toEqual(["city", "total", "day", "id"]);
});

it("selects cells with Shift and does not open their links", async () => {
  const link = {
    kind: "url" as const,
    url: "https://example.org/{{id}}",
    dashboard_id: null,
    dashboard_name: null,
    filters: [],
  };
  const { grid } = await show([{ ...plainColumn("city"), link }]);
  const cell = within(grid).getByRole("link", { name: "Oslo" });
  expect(fireEvent.click(cell, { shiftKey: true })).toBe(false);
  expect(fireEvent.click(cell)).toBe(true);
});

it("finds a dashboard that is not among the first ones of a large library", async () => {
  const far = { id: "d9", name: "Far away", tags: [], description: "" };
  const first = { id: "d1", name: "One city", tags: [], description: "" };
  const small = answers["/api/dashboards"];
  answers["/api/dashboards"] = { dashboards: [first], more: true, total: 300 };
  answers["/api/library/items?kind=dashboard"] = { items: [first], next_after: "x" };
  answers["/api/library/items?kind=dashboard&q=far"] = { items: [far], next_after: null };
  answers["/api/dashboards/d9"] = { filters: [] };
  try {
    const { settings } = await show();
    press("city");
    enter("Leads to", "dashboard");
    const button = await screen.findByRole("button", { name: "Dashboard: Choose a dashboard" });
    const popover = document.getElementById(button.getAttribute("popovertarget") ?? "");
    act(() => {
      popover?.dispatchEvent(Object.assign(new Event("toggle"), { newState: "open" }));
    });
    fireEvent.change(screen.getByRole("combobox", { name: "Search dashboards", hidden: true }), {
      target: { value: "far" },
    });
    fireEvent.click(await screen.findByRole("option", { name: "Far away", hidden: true }));
    expect(settings()).toMatchObject([{ column: "city", link: { dashboard_id: "d9", dashboard_name: "Far away" } }]);
    expect(await screen.findByRole("button", { name: "Dashboard: Far away" })).toBeDefined();
  } finally {
    answers["/api/dashboards"] = small;
  }
});
