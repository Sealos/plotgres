import { render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { shortTextsOfFirstRow } from "../results/firstRow";
import { resultFromColumns, type ResultSet } from "../results/resultSet";
import { CardResult } from "../dashboards/CardResult";
import type { ChartSpec } from "./model";
import { PaperContext } from "./paper";

const monthly: ResultSet = {
  ...resultFromColumns(
    [
      { name: "month", type: "date", period: "month" },
      { name: "orders", type: "bigint" },
    ],
    [
      ["2026-10-01", "2026-11-01"],
      ["851", "812"],
    ],
  ),
  timeZone: "UTC",
  askedAt: Date.parse("2026-12-23T12:00:00Z"),
};
const kpi: ChartSpec = { type: "kpi", x: "", series: [{ column: "orders" }] };
const chosen: ResultSet = {
  ...resultFromColumns([{ name: "amount", type: "integer" }], [["5"]]),
  limited: true,
  unsorted: true,
};

/** Every element has this size, as jsdom draws nothing. */
function sized(width: number, height: number) {
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(width);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(height);
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
}
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it("a small key figure has a short note, and all of it for whoever asks", () => {
  sized(80, 53);
  render(<CardResult result={monthly} spec={kpi} title="Orders" />);
  expect(screen.getByText("851")).toBeDefined();
  const note = screen.getByRole("button", { name: "Oldest" });
  expect(document.getElementById(note.getAttribute("aria-describedby") ?? "")?.textContent).toBe(
    "Oct 2026, the oldest of 2 months",
  );
  expect(note.closest("p")?.dataset.warning).toBe("true");
});

it("the name of a number is there as a whole or only for screen readers, and a long number stays one text", () => {
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(18);
  const long: ResultSet = {
    ...monthly,
    value: (row, column) => (column === 1 ? "1234567890.12" : monthly.value(row, column)),
  };
  sized(80, 53);
  const { unmount } = render(<CardResult result={long} spec={kpi} title="Orders" />);
  expect(screen.getByText("orders").closest("p")?.className).toContain("visually-hidden");
  const number = screen.getByText("1,234,567,890.12");
  expect(number.textContent).toBe("1,234,567,890.12");
  expect(number.querySelectorAll("wbr")).toHaveLength(4);
  unmount();
  sized(209, 140);
  render(<CardResult result={{ ...long }} spec={kpi} title="Orders" />);
  expect(screen.getByText("orders").closest("p")?.className).not.toContain("visually-hidden");
});

it("a gauge gives up its drawing before the note", async () => {
  sized(80, 53);
  const { container } = render(<CardResult result={monthly} spec={{ ...kpi, type: "gauge" }} title="Orders" />);
  expect(await screen.findByRole("button", { name: "Oldest" })).toBeDefined();
  expect(container.querySelector("[data-low]")).not.toBeNull();
  // Its ends stay for screen readers.
  expect(container.querySelector("p.visually-hidden")?.textContent).toMatch(/to /);
});

it("visitors read neither a date nor how many there are, also in the short form", () => {
  sized(110, 60);
  const { container } = render(
    <CardResult
      result={{ ...resultFromColumns([{ name: "orders", type: "bigint" }], [["851"]]), firstRow: { place: "oldest" } }}
      spec={kpi}
      title="Orders"
    />,
  );
  expect(container.textContent).toMatch(/oldest/i);
  expect(container.textContent).not.toMatch(/20\d\d|of \d/);
});

it("large numbers have a short warning on a small card, and keep the names for screen readers", () => {
  sized(112, 88);
  render(<CardResult result={chosen} spec={undefined} title="Amount" />);
  expect(screen.getByText("5")).toBeDefined();
  expect(screen.getByRole("button", { name: "Unsorted row" })).toBeDefined();
  // Where even their names have no room, nothing that nobody sees can get the focus.
  sized(80, 40);
  render(<CardResult result={{ ...chosen }} spec={undefined} title="Another amount" />);
  expect(screen.getAllByText("amount").map((name) => name.className === "visually-hidden" && name.tagName)).toEqual([
    false,
    "DT",
  ]);
});

it("numbers get smaller before their names go, and several never lose them", () => {
  const two: ResultSet = {
    ...resultFromColumns(
      [
        { name: "amount", type: "integer" },
        { name: "tax", type: "integer" },
      ],
      [["5"], ["1"]],
    ),
    limited: true,
    unsorted: true,
  };
  sized(300, 65);
  const { container, unmount } = render(<CardResult result={two} spec={undefined} title="Amounts" />);
  expect(container.querySelectorAll("dt.visually-hidden")).toHaveLength(0);
  // Beside a name of 18 pixels, 15 are left for the number.
  expect(
    Number.parseFloat(
      container.querySelector<HTMLElement>("[style*='--most']")?.style.getPropertyValue("--most") ?? "",
    ),
  ).toBeCloseTo(15, 0);
  unmount();
  sized(300, 30);
  expect(
    render(<CardResult result={{ ...two }} spec={undefined} title="Amounts" />).container.querySelectorAll(
      "dt.visually-hidden",
    ),
  ).toHaveLength(0);
});

it("the whole sentence stands where there is room, on paper, and on a phone, whose cards are as high as they need", () => {
  const whole = "The database chose this row. A limit can have left out others";
  sized(400, 300);
  const { unmount } = render(<CardResult result={chosen} spec={undefined} title="Amount" />);
  expect(screen.queryByRole("button")).toBeNull();
  expect(screen.getByText(whole)).toBeDefined();
  unmount();
  sized(100, 50);
  const paper = render(
    <PaperContext value={{ kind: "paper", height: 100, rows: 10 }}>
      <CardResult result={chosen} spec={undefined} title="Amount" />
    </PaperContext>,
  );
  expect(screen.queryByRole("button")).toBeNull();
  expect(screen.getByText(whole)).toBeDefined();
  paper.unmount();
  sized(350, 95);
  vi.stubGlobal("matchMedia", () => ({ matches: true }));
  render(<CardResult result={chosen} spec={undefined} title="Amount" />);
  expect(screen.queryByRole("button")).toBeNull();
  expect(screen.getByText(whole)).toBeDefined();
});

it.each([
  [{ rows: 24, date: "2024-07-01", period: "month", place: "oldest", each: true }, ["Oldest: Jul 2024", "Oldest"]],
  [{ rows: 24, date: "2026-06-01", period: "month", place: "latest", each: true }, ["Latest: Jun 2026", "Latest"]],
  [{ rows: 24, date: "2027-01-01", period: "month" }, ["First row: Jan 2027", "First row"]],
  [{ rows: 24, date: "2026-06-01 12:15:00.123+02", place: "oldest" }, ["Oldest"]],
  [{ rows: 6 }, ["First of 6 rows", "First row"]],
  // Nobody knows how many there are.
  [{ rows: 1000, more: true }, ["First row"]],
] as const)("shortens %j", (first, short) => {
  expect(shortTextsOfFirstRow(first)).toEqual(short);
});
