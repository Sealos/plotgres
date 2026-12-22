import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { orders, wide } from "../gallery/data";
import { ResultsTable } from "./ResultsTable";
import { type ResultSet, resultFromColumns } from "./resultSet";

beforeEach(() => {
  // jsdom has no layout, and the virtualiser needs to know how much is visible.
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(900);
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(600);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(600);
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(900);
  vi.spyOn(Element.prototype, "scrollHeight", "get").mockReturnValue(10_000_000);
  vi.spyOn(Element.prototype, "scrollWidth", "get").mockReturnValue(10_000_000);
});

function show(result: ResultSet) {
  render(<ResultsTable result={result} label="Orders" />);
  const grid = screen.getByRole("grid", { name: "Orders" });
  const start = within(grid).getAllByRole("gridcell")[0];
  start?.focus();
  const press = (key: string, modifiers: { shiftKey?: boolean; ctrlKey?: boolean; altKey?: boolean } = {}) => {
    fireEvent.keyDown(document.activeElement ?? grid, { key, ...modifiers });
  };
  const place = () => {
    const cell = document.activeElement;
    const row = cell?.closest('[role="row"]');
    return [Number(row?.getAttribute("aria-rowindex")) - 1, Number(cell?.getAttribute("aria-colindex")) - 1];
  };
  return { grid, press, place };
}

describe("virtualisation", () => {
  it("keeps few cells in the page for 50,000 rows, and says how many there are", () => {
    const { grid } = show(orders(50_000));
    expect(within(grid).getAllByRole("gridcell").length).toBeLessThan(400);
    expect(grid.getAttribute("aria-rowcount")).toBe("50001");
  });

  it("keeps few cells in the page for 200 columns", () => {
    const { grid } = show(wide(1000, 200));
    expect(within(grid).getAllByRole("gridcell").length).toBeLessThan(600);
    expect(grid.getAttribute("aria-colcount")).toBe("201");
  });

  it("reaches the last cell by keyboard, and keeps the focus on it when it is scrolled away", async () => {
    const { grid, press, place } = show(orders(50_000));
    press("End", { ctrlKey: true });
    expect(place()).toEqual([50_000, 8]);
    grid.scrollTo({ top: 0, left: 0 });
    await waitFor(() => {
      expect(within(grid).getByText("9007199254740993")).toBeDefined();
    });
    expect(place()).toEqual([50_000, 8]);
  });
});

describe("keyboard", () => {
  it("moves between cells and column headings, and stops at the edges", () => {
    const { press, place } = show(orders(100));
    press("ArrowDown");
    press("ArrowRight");
    expect(place()).toEqual([2, 2]);
    press("Home");
    press("ArrowLeft");
    expect(place()).toEqual([2, 1]);
    press("ArrowUp");
    press("ArrowUp");
    press("ArrowUp");
    expect(place()).toEqual([0, 1]);
  });

  it("selects with Shift, copies, and drops the selection with Escape", async () => {
    const writeText = vi.fn(() => Promise.resolve());
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    const { grid, press } = show(orders(100));
    press("ArrowDown", { shiftKey: true });
    const selected = () => within(grid).getAllByRole("gridcell", { selected: true });
    expect(selected().map((cell) => cell.textContent)).toEqual(["9007199254740993", "9007199254740994"]);
    press("c", { ctrlKey: true });
    expect(writeText).toHaveBeenCalledWith("9007199254740993\n9007199254740994");
    expect(await screen.findByText("Copied 2 cells")).toBeDefined();
    press("Escape");
    expect(selected()).toHaveLength(1);
  });

  it("selects a whole column and changes its width from the heading", () => {
    const { press } = show(orders(100));
    press("ArrowUp");
    const heading = document.activeElement as HTMLElement;
    const before = parseInt(heading.style.width);
    press("ArrowRight", { altKey: true });
    expect(parseInt(heading.style.width)).toBe(before + 16);
    press("Enter");
    expect(screen.getByText("Selected 100 rows by 1 column")).toBeDefined();
  });

  it("opens a value in full, with exact numbers inside JSON", () => {
    const { press } = show(orders(100));
    press("End");
    press("Enter");
    const value = within(screen.getByRole("dialog", { name: "details" })).getByLabelText("Value");
    expect(value.textContent).toContain('"weight": 12345678901234567890');
    // Keys pressed in the dialog do not move the grid behind it.
    fireEvent.keyDown(value, { key: "Home" });
    expect(screen.getByRole("dialog", { name: "details" })).toBeDefined();
  });
});

it("shows values as text, and tells NULL, an empty text and the text NULL apart", () => {
  const { grid } = show(
    resultFromColumns(
      [
        { name: "a", type: "text" },
        { name: "n", type: "numeric" },
      ],
      [
        [null, "", "NULL", "<b>bold</b>"],
        ["0.10", "123456789012345678901234567890.120", null, "NaN"],
      ],
    ),
  );
  const cells = within(grid).getAllByRole("gridcell");
  expect(cells.map((cell) => cell.textContent)).toEqual([
    "NULL", "0.10", "''empty text", "123456789012345678901234567890.120", "NULL", "NULL", "<b>bold</b>", "NaN",
  ]);
  expect(cells[0]?.innerHTML).not.toBe(cells[4]?.innerHTML);
  expect(grid.querySelector("b")).toBeNull();
});

it("says that a query returned nothing", () => {
  render(<ResultsTable result={orders(0)} label="Orders" />);
  expect(screen.getByText("The query ran and returned no rows.")).toBeDefined();
});
