import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { orders, wide } from "../gallery/data";
import { ResultsTable } from "./ResultsTable";
import { ResultBuilder, type ResultSet, resultFromColumns } from "./resultSet";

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

it("shows the active cell only once the table has the focus", () => {
  const { container } = render(
    <>
      <ResultsTable result={orders(10)} label="Orders" />
      <button>Next</button>
    </>,
  );
  const selected = () => screen.queryAllByRole("gridcell", { selected: true }).length;
  const marked = () => container.querySelectorAll('[class*="_active_"]').length;
  // Still the one that Tab leads to.
  const first = container.querySelector<HTMLElement>('[role="gridcell"][tabindex="0"]');
  expect([selected(), marked()]).toEqual([0, 0]);
  // Nothing is chosen that it could copy.
  expect(screen.queryByRole("button", { name: "Copy" })).toBeNull();
  act(() => {
    first?.focus();
  });
  expect([selected(), marked()]).toEqual([1, 1]);
  // It is what Copy and Open cell are about, so it stays when they get the focus.
  act(() => {
    screen.getByRole("button", { name: "Copy" }).focus();
  });
  expect([selected(), marked()]).toEqual([1, 1]);
});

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
    // Focused is not enough: the active cell is in the page even if it is out of view.
    const rowTop = 30 + 49_999 * 28;
    await waitFor(() => {
      expect(grid.scrollTop).toBeGreaterThanOrEqual(rowTop + 28 - 600);
    });
    expect(grid.scrollTop).toBeLessThanOrEqual(rowTop - 30);
    expect(grid.scrollLeft).toBeGreaterThan(0);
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
    press(" ");
    expect(screen.getByText("Selected 1 whole column")).toBeDefined();
  });

  it("opens a value in full, with exact numbers inside JSON", () => {
    const { grid, press } = show(orders(100));
    press("End");
    press("Enter");
    const value = within(screen.getByRole("dialog", { name: "details" })).getByLabelText("Value");
    expect(value.textContent).toContain('"weight": 12345678901234567890');
    // Keys pressed in the dialog do not move the grid behind it.
    const active = () => grid.querySelector('[tabindex="0"]')?.getAttribute("aria-colindex");
    expect(active()).toBe("9");
    fireEvent.keyDown(value, { key: "Home" });
    expect(active()).toBe("9");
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
    // Screen readers hear "no value", and "NULL" only for the text.
    "NULLno value",
    "0.10",
    "''empty text",
    "123,456,789,012,345,678,901,234,567,890.120",
    "NULL",
    "NULLno value",
    "<b>bold</b>",
    "NaN",
  ]);
  expect(cells[0]?.innerHTML).not.toBe(cells[4]?.innerHTML);
  expect(grid.querySelector("b")).toBeNull();
});

describe("changing results", () => {
  const columns = [{ name: "id", type: "text" }];
  const table = (result: ResultSet) => <ResultsTable result={result} label="Orders" />;
  const tabStops = () => screen.getByRole("grid").querySelectorAll('[tabindex="0"]').length;
  const goToEnd = () => {
    fireEvent.keyDown(screen.getAllByRole("gridcell")[0] ?? document.body, { key: "End", ctrlKey: true });
  };

  it("fits the columns to the first rows that arrive", () => {
    const builder = new ResultBuilder(columns);
    const { rerender } = render(table(builder.snapshot()));
    const width = () => parseInt(screen.getByRole("columnheader", { name: /^id/ }).style.width);
    const before = width();
    builder.append([["3f2504e0-4f89-11d3-9a0c-0305e82c3301"]]);
    rerender(table(builder.snapshot()));
    expect(width()).toBeGreaterThan(before);
  });

  it("extends from the last row that is left when there are fewer rows", () => {
    const { rerender } = render(table(resultFromColumns(columns, [["a", "b", "c", "d", "e"]])));
    goToEnd();
    rerender(table(resultFromColumns(columns, [["a", "b", "c"]])));
    fireEvent.keyDown(screen.getAllByRole("gridcell")[0] ?? document.body, { key: "ArrowUp", shiftKey: true });
    expect(screen.getAllByRole("gridcell", { selected: true }).map((cell) => cell.textContent)).toEqual(["b", "c"]);
  });

  it("keeps the focus on the nearest cell when the focused row disappears", () => {
    const { rerender } = render(table(resultFromColumns(columns, [["a", "b", "c", "d", "e"]])));
    screen.getAllByRole("gridcell")[0]?.focus();
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "End", ctrlKey: true });
    expect(document.activeElement?.textContent).toBe("e");
    rerender(table(resultFromColumns(columns, [["a", "b", "c"]])));
    expect(document.activeElement?.textContent).toBe("c");
    rerender(table(resultFromColumns(columns, [[]])));
    expect(document.activeElement).toBe(screen.getByRole("columnheader", { name: /^id/ }));
    // Rows that arrive later do not move the position away from the focus.
    rerender(table(resultFromColumns(columns, [["a", "b", "c", "d", "e"]])));
    expect(document.activeElement?.getAttribute("tabindex")).toBe("0");
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "ArrowDown" });
    expect(document.activeElement?.textContent).toBe("a");
  });

  it("does not take the focus from elsewhere when the active row disappears", () => {
    const page = (values: string[]) => (
      <>
        <button>Run</button>
        {table(resultFromColumns(columns, [values]))}
      </>
    );
    const { rerender } = render(page(["a", "b"]));
    screen.getAllByRole("gridcell")[1]?.focus();
    const run = screen.getByRole("button", { name: "Run" });
    run.focus();
    rerender(page(["a"]));
    expect(document.activeElement).toBe(run);
    run.blur();
    rerender(page([]));
    expect(document.activeElement).toBe(document.body);
  });

  it("drops a selection with Escape while it has no rows", () => {
    const { rerender } = render(table(resultFromColumns(columns, [["a", "b"]])));
    screen.getAllByRole("gridcell")[0]?.focus();
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "a", ctrlKey: true });
    rerender(table(resultFromColumns(columns, [[]])));
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
    rerender(table(resultFromColumns(columns, [["a", "b"]])));
    expect(screen.queryByText(/^Selected/)).toBeNull();
  });

  it("does not announce a selected column again for every batch of rows", () => {
    const builder = new ResultBuilder(columns);
    builder.append([["a"]]);
    const { rerender } = render(table(builder.snapshot()));
    screen.getAllByRole("gridcell")[0]?.focus();
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "ArrowUp" });
    fireEvent.keyDown(document.activeElement ?? document.body, { key: " " });
    const status = screen.getByRole("status").textContent;
    expect(status).toBe("Selected 1 whole column");
    builder.append([["b"], ["c"]]);
    rerender(table(builder.snapshot()));
    expect(screen.getByRole("status").textContent).toBe(status);
  });

  it("stays reachable by keyboard when there are fewer rows or other columns", () => {
    const { rerender } = render(table(resultFromColumns(columns, [["a", "b", "c"]])));
    goToEnd();
    rerender(table(resultFromColumns(columns, [["a"]])));
    expect(tabStops()).toBe(1);
    rerender(table(orders(100)));
    goToEnd();
    rerender(table(resultFromColumns([{ name: "other", type: "text" }], [["a"]])));
    expect(tabStops()).toBe(1);
  });
});

it("copies after a click on a row number, and then describes the next selection", async () => {
  const writeText = vi.fn(() => Promise.resolve());
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  const { press } = show(resultFromColumns([{ name: "a", type: "text" }], [["x", "y"]]));
  // False means that the default, which moves the focus away, was prevented.
  expect(fireEvent.mouseDown(screen.getByRole("rowheader", { name: "2" }))).toBe(false);
  press("c", { ctrlKey: true });
  expect(await screen.findByText("Copied 1 cell")).toBeDefined();
  expect(writeText).toHaveBeenCalledWith("y");
  press("a", { ctrlKey: true });
  expect(screen.getByText("Selected the whole result")).toBeDefined();
});

describe("selecting whole rows and columns", () => {
  it("keeps the full width when a row selection is extended by keyboard", () => {
    const { grid, press } = show(orders(10));
    fireEvent.mouseDown(within(grid).getByRole("rowheader", { name: "2" }));
    press("ArrowDown", { shiftKey: true });
    expect(screen.getByText("Selected 2 rows by 8 columns")).toBeDefined();
  });

  it.each([
    [
      "a column",
      (press: ReturnType<typeof show>["press"]) => {
        press("ArrowUp");
        press(" ");
      },
      "1\n2\n3",
    ],
    [
      "everything",
      (press: ReturnType<typeof show>["press"]) => {
        press("a", { ctrlKey: true });
      },
      "1\ta\n2\tb\n3\tc",
    ],
  ])("includes rows that arrive after %s was selected", (_, select, copied) => {
    const writeText = vi.fn(() => Promise.resolve());
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    const builder = new ResultBuilder([
      { name: "n", type: "integer" },
      { name: "t", type: "text" },
    ]);
    builder.append([["1", "a"]]);
    const { rerender } = render(<ResultsTable result={builder.snapshot()} label="Orders" />);
    screen.getAllByRole("gridcell")[0]?.focus();
    const press = (key: string, modifiers = {}) => {
      fireEvent.keyDown(document.activeElement ?? document.body, { key, ...modifiers });
    };
    select(press);
    builder.append([
      ["2", "b"],
      ["3", "c"],
    ]);
    rerender(<ResultsTable result={builder.snapshot()} label="Orders" />);
    press("c", { ctrlKey: true });
    expect(writeText).toHaveBeenCalledWith(copied);
  });
});

it("shows spaces, which can explain why a filter finds nothing", () => {
  const { grid } = show(resultFromColumns([{ name: "a", type: "text" }], [["  a  b ", "   ", "a\nb"]]));
  expect(
    within(grid)
      .getAllByRole("gridcell")
      .map((cell) => cell.textContent),
  ).toEqual(["  a  b ", "'   'only spaces", "a↵b"]);
});

it("counts the column with the numbers of the rows only where there is one", () => {
  const numbers = () => {
    const grid = screen.getByRole("grid");
    const first = [
      grid.querySelector('[role="columnheader"][data-column="0"]'),
      grid.querySelector('[role="gridcell"]'),
    ];
    return [grid.getAttribute("aria-colcount"), ...first.map((cell) => cell?.getAttribute("aria-colindex"))];
  };
  const result = wide(2, 3);
  const { rerender } = render(<ResultsTable result={result} label="Orders" />);
  expect(numbers()).toEqual(["4", "2", "2"]);
  rerender(<ResultsTable result={result} label="Orders" bare />);
  expect(numbers()).toEqual(["3", "1", "1"]);
});

it("writes what the builder made for people, and copies what PostgreSQL wrote", async () => {
  const writeText = vi.fn(() => Promise.resolve());
  vi.stubGlobal("navigator", { language: "en-GB", clipboard: { writeText } });
  const { press } = show(
    resultFromColumns(
      [
        { name: "at_month", type: "timestamp with time zone", title: "Month of at", period: "month" },
        { name: "count", type: "bigint", title: "Number of rows" },
      ],
      [
        ["2025-01-01 00:00:00+00", null],
        ["7", "8"],
      ],
    ),
  );
  expect(screen.getByRole("columnheader", { name: /^Month of at/ }).title).toBe("at_month\ntimestamp with time zone");
  expect(screen.getByRole("gridcell", { name: "Jan 2025" })).toBeDefined();
  await screen.findByRole("button", { name: /^Copy/ });
  press("c", { ctrlKey: true });
  await waitFor(() => {
    expect(writeText).toHaveBeenCalledWith("2025-01-01 00:00:00+00");
  });
  press("Enter");
  const dialog = within(screen.getByRole("dialog", { name: "Month of at" }));
  expect(dialog.getByText("at_month", { selector: "code" })).toBeDefined();
  expect(dialog.getByLabelText("Value").textContent).toBe("2025-01-01 00:00:00+00");
  vi.unstubAllGlobals();
});

describe("sorting by a heading", () => {
  const columns = [
    { name: "n", type: "integer" },
    { name: "city", type: "text" },
  ];
  const values = [
    ["10", "9", null, "100"],
    ["Rome", "Oslo", "Bern", "Paris"],
  ];
  const shown = (column: number) =>
    screen
      .getAllByRole("row")
      .slice(1)
      .map((row) => within(row).getAllByRole("gridcell")[column]?.textContent);
  const heading = (name: string) => screen.getByRole("columnheader", { name: new RegExp(name) });
  const cities = () => shown(1);

  it("sorts by the type with a click, then the other way, then not at all", () => {
    show(resultFromColumns(columns, values));
    fireEvent.click(heading("^n"));
    expect(cities()).toEqual(["Oslo", "Rome", "Paris", "Bern"]);
    expect(heading("n").getAttribute("aria-sort")).toBe("ascending");
    fireEvent.click(heading("n"));
    expect(cities()).toEqual(["Paris", "Rome", "Oslo", "Bern"]);
    expect(heading("n").getAttribute("aria-sort")).toBe("descending");
    fireEvent.click(heading("n"));
    expect(cities()).toEqual(["Rome", "Oslo", "Bern", "Paris"]);
    expect(heading("^n").getAttribute("aria-sort")).toBeNull();
    // Changing a width is no wish to sort.
    fireEvent.click(screen.getByTestId("resize-0"));
    expect(heading("^n").getAttribute("aria-sort")).toBeNull();
  });

  it("works with the keyboard, copies what is shown, and stays after a refresh", async () => {
    const writeText = vi.fn(() => Promise.resolve());
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    const { rerender } = render(<ResultsTable result={resultFromColumns(columns, values)} label="Orders" />);
    act(() => {
      screen.getAllByRole("gridcell")[1]?.focus();
    });
    const press = (key: string, more: object = {}) => {
      fireEvent.keyDown(document.activeElement ?? document.body, { key, ...more });
    };
    press("ArrowUp");
    press("Enter");
    expect(cities()).toEqual(["Bern", "Oslo", "Paris", "Rome"]);
    expect(document.activeElement).toBe(heading("city"));
    press("ArrowDown");
    press("c", { ctrlKey: true });
    await waitFor(() => {
      expect(writeText).toHaveBeenCalledWith("Bern");
    });
    rerender(
      <ResultsTable
        result={resultFromColumns(
          [...columns],
          [
            ["1", "2"],
            ["Rome", "Bari"],
          ],
        )}
        label="Orders"
      />,
    );
    expect(cities()).toEqual(["Bari", "Rome"]);
    rerender(
      <ResultsTable
        result={resultFromColumns(
          [
            { name: "n", type: "integer" },
            { name: "town", type: "text" },
          ],
          [
            ["1", "2"],
            ["Rome", "Bari"],
          ],
        )}
        label="Orders"
      />,
    );
    expect(cities()).toEqual(["Rome", "Bari"]);
    vi.unstubAllGlobals();
  });

  it("says that only a part is sorted, and offers the database where it can", () => {
    const onSort = vi.fn();
    const { rerender } = render(<ResultsTable result={resultFromColumns(columns, values, true)} label="Orders" />);
    fireEvent.click(heading("^n"));
    expect(screen.getByText("Only these rows are sorted, more exist")).toBeDefined();
    expect(screen.queryByRole("button", { name: /in the database/ })).toBeNull();
    rerender(<ResultsTable result={resultFromColumns(columns, values, true)} label="Orders" onSort={onSort} />);
    fireEvent.click(heading("n"));
    fireEvent.click(screen.getByRole("button", { name: "Sort all rows in the database" }));
    fireEvent.click(screen.getByRole("button", { name: "Sort in the question" }));
    expect(onSort).toHaveBeenCalledWith(expect.objectContaining({ name: "n" }), true);
    expect(cities()).toEqual(["Rome", "Oslo", "Bern", "Paris"]);
  });

  it("says that the question has a limit, and that another order can bring other rows", () => {
    const onSort = vi.fn();
    const limited = (is: boolean) => ({ ...resultFromColumns(columns, values), limited: is });
    const { rerender } = render(<ResultsTable result={limited(true)} label="Orders" onSort={onSort} />);
    expect(screen.getByText("A limit can have left out other rows")).toBeDefined();
    fireEvent.click(heading("^n"));
    expect(screen.getByText("Only these 4 rows are sorted. A limit can have left out others")).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Keep this order in the question" }));
    expect(screen.getByRole("dialog", { name: "Other rows can come" }).textContent).toContain(
      "The question returns at most 4 rows, and the order decides which rows these are.",
    );
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onSort).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Keep this order in the question" }));
    fireEvent.click(screen.getByRole("button", { name: "Sort in the question" }));
    expect(onSort).toHaveBeenCalledTimes(1);
    // Without a limit that was reached, all rows are the same ones.
    rerender(<ResultsTable result={limited(false)} label="Orders" onSort={onSort} />);
    fireEvent.click(heading("^n"));
    fireEvent.click(screen.getByRole("button", { name: "Keep this order in the question" }));
    expect(onSort).toHaveBeenCalledTimes(2);
  });

  it("says nothing of a limit on the only row that there is, also once it is sorted", () => {
    const onSort = vi.fn();
    render(
      <ResultsTable
        result={{ ...resultFromColumns([{ name: "n", type: "integer" }], [["5"]]), limited: true, singleRow: true }}
        label="Orders"
        onSort={onSort}
      />,
    );
    fireEvent.click(heading("^n"));
    expect(screen.queryByText(/A limit can have left out/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Keep this order in the question" }));
    expect(onSort).toHaveBeenCalledOnce();
  });

  it("waits until every row is here", () => {
    const rows = new ResultBuilder(columns);
    rows.append([
      ["2", "Rome"],
      ["1", "Oslo"],
    ]);
    const { rerender } = render(<ResultsTable result={rows.snapshot(false, true)} label="Orders" />);
    fireEvent.click(heading("^n"));
    expect(cities()).toEqual(["Rome", "Oslo"]);
    expect(screen.getByText("Sorted once all rows are here")).toBeDefined();
    rerender(<ResultsTable result={rows.snapshot()} label="Orders" />);
    expect(cities()).toEqual(["Oslo", "Rome"]);
  });
});

it("says that a query returned nothing", () => {
  render(<ResultsTable result={orders(0)} label="Orders" />);
  expect(screen.getByText("The query ran and returned no rows.")).toBeDefined();
});

it("groups the digits of amounts, but not those of names", () => {
  const names = ["orders", "customer_id", "year", "zip", "price"];
  const { grid } = show(
    resultFromColumns(
      names.map((name) => ({ name, type: "numeric" })),
      names.map(() => ["1234567.50"]),
    ),
  );
  expect(
    within(grid)
      .getAllByRole("gridcell")
      .map((cell) => cell.textContent),
  ).toEqual(["1,234,567.50", "1234567.50", "1234567.50", "1234567.50", "1,234,567.50"]);
});
