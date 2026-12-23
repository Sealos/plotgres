import { fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { hugeCatalog, shop } from "../test/catalog";
import { growth, linear } from "../test/growth";
import { SchemaBrowser, type SchemaBrowserProps } from "./SchemaBrowser";
import { visibleRows } from "./tree";

beforeEach(() => {
  // jsdom has no layout, and the virtualiser needs to know how much is visible.
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(400);
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(240);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(400);
  vi.spyOn(Element.prototype, "scrollHeight", "get").mockReturnValue(10_000_000);
});

function open(props: Partial<SchemaBrowserProps> = {}) {
  const onInsert = vi.fn();
  const onRefresh = vi.fn();
  render(<SchemaBrowser catalog={shop} onRefresh={onRefresh} onInsert={onInsert} {...props} />);
  return { onInsert, onRefresh };
}
const tree = () => screen.getByRole("tree");
const names = () => within(tree()).getAllByRole("treeitem").map((item) => item.querySelector("[title]")?.textContent);
const active = () => document.getElementById(tree().getAttribute("aria-activedescendant") ?? "");
const press = (...keys: string[]) => {
  for (const key of keys) {
    fireEvent.keyDown(tree(), { key });
  }
};

describe("SchemaBrowser", () => {
  it("opens the main schema and tells screen readers the place of each row", () => {
    open();
    expect(names()).toEqual(["public", "customers", "orders", "order_lines", "daily_orders", "Stock"]);
    const orders = screen.getByRole("treeitem", { name: /^orders/ });
    expect(orders.getAttribute("aria-level")).toBe("2");
    expect(orders.getAttribute("aria-posinset")).toBe("2");
    expect(orders.getAttribute("aria-setsize")).toBe("4");
    expect(orders.getAttribute("aria-expanded")).toBe("false");
  });

  it("says from which server a foreign table comes, and where that is only if it knows", () => {
    const tables = [{ name: "stock", kind: "foreign_table" as const, columns: [], foreign: { server: "warehouse", schema: "old", table: "stock_2" } }];
    const catalog = { loaded_at: "", schemas: [{ name: "public", tables }] };
    const { unmount } = render(<SchemaBrowser catalog={catalog} onRefresh={vi.fn()} />);
    fireEvent.click(screen.getByRole("treeitem", { name: /^stock/ }));
    expect(screen.getByText("Shows old.stock_2 of the foreign server warehouse")).toBeDefined();
    expect(screen.queryByText(/^Which is/)).toBeNull();
    unmount();
    open({ catalog: { ...catalog, foreign_servers: [{ name: "warehouse", host: "db.example.com", port: "5433", database: "goods" }] } });
    fireEvent.click(screen.getByRole("treeitem", { name: /^stock/ }));
    expect(screen.getByText("Which is goods on db.example.com, port 5433")).toBeDefined();
  });

  it("is used with the keyboard", () => {
    const { onInsert } = open();
    press("ArrowDown", "ArrowDown", "ArrowRight");
    expect(names()).toContain("Order Date");
    press("ArrowRight");
    expect(active()?.textContent).toMatch(/^id, primary key/);
    press("End", "ArrowUp", "o");
    expect(active()?.textContent).toContain("orders");
    press("ArrowDown", "ArrowDown", "ArrowDown", "ArrowDown", "Enter");
    expect(onInsert).toHaveBeenLastCalledWith('"Order Date"');
    press("ArrowLeft");
    expect(active()?.textContent).toContain("orders");
    press("ArrowLeft");
    expect(names()).not.toContain("Order Date");
  });

  it("offers the rows of a table, and only of a table", () => {
    const onPreview = vi.fn();
    open({ onPreview });
    press("ArrowDown", "ArrowUp");
    expect(active()?.textContent).toContain("public");
    expect(screen.queryByRole("button", { name: "Preview" })).toBeNull();
    press("o");
    fireEvent.click(screen.getByRole("button", { name: "Preview" }));
    expect(onPreview).toHaveBeenCalledWith("public", expect.objectContaining({ name: "orders" }));
    press("ArrowRight", "ArrowRight");
    expect(screen.queryByRole("button", { name: "Preview" })).toBeNull();
  });

  it("inserts names with their schema where it is needed", () => {
    const { onInsert } = open();
    fireEvent.click(screen.getByRole("treeitem", { name: /Stock/ }));
    fireEvent.click(screen.getByRole("treeitem", { name: /bins/ }));
    fireEvent.click(screen.getByRole("button", { name: "Insert" }));
    expect(onInsert).toHaveBeenCalledWith('"Stock".bins');
  });

  it("inserts the schema public where another schema has the same name", () => {
    const [main] = shop.schemas;
    const { onInsert } = open({ catalog: { ...shop, schemas: [...shop.schemas, { name: "archive", tables: main?.tables.slice(0, 1) ?? [] }] } });
    press("ArrowDown", "Enter");
    expect(onInsert).toHaveBeenLastCalledWith("public.customers");
    press("ArrowDown", "Enter");
    expect(onInsert).toHaveBeenLastCalledWith("orders");
  });

  it("says that the number of rows is an estimate", () => {
    open();
    const customers = screen.getByRole("treeitem", { name: /customers/ });
    expect(customers.textContent).toContain("estimated rows: ≈ 1.2K");
    fireEvent.click(customers);
    expect(screen.getByLabelText("Details").textContent).toContain("About 1,200 rows, an estimate");
  });

  it("shows the keys and the comment", () => {
    open();
    fireEvent.click(screen.getByRole("treeitem", { name: /^orders/ }));
    expect(screen.getByLabelText("Details").textContent).toContain("One row for each order");
    fireEvent.click(screen.getByRole("treeitem", { name: /customer_id, foreign key/ }));
    expect(screen.getByLabelText("Details").textContent).toContain("Refers to customers.id");
  });

  it("finds tables and columns, and returns to the rows that were open", () => {
    open();
    fireEvent.click(screen.getByRole("treeitem", { name: /customers/ }));
    const before = names();
    const search = screen.getByRole("searchbox", { name: "Search tables and columns" });
    fireEvent.change(search, { target: { value: "WAREHOUSE" } });
    expect(names()).toEqual(["Stock", "bins", "warehouse", "moves", "warehouse"]);
    fireEvent.change(search, { target: { value: "nothing like it" } });
    expect(screen.getByText("Nothing found")).toBeDefined();
    fireEvent.change(search, { target: { value: "" } });
    expect(names()).toEqual(before);
  });

  it("keeps the schema when reading it again fails", () => {
    const { onRefresh } = open({ error: "The host does not answer." });
    expect(screen.getByRole("alert").textContent).toContain("The host does not answer.");
    expect(tree()).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(onRefresh).toHaveBeenCalledOnce();
  });

  it("has only the rows in view in the page", () => {
    open({ catalog: hugeCatalog() });
    expect(within(tree()).getAllByRole("treeitem").length).toBeLessThan(40);
    press("End");
    expect(active()?.textContent).toContain("table_999");
  });
});

it("searches 20,000 columns in a time that grows with their number", () => {
  expect(visibleRows(hugeCatalog(), "column_1", new Map()).length).toBe(1 + 1000 * 12);
  expect(growth((tables) => {
    const catalog = hugeCatalog(tables);
    return () => visibleRows(catalog, "column_1", new Map());
  }, 100, 400)).toBeLessThan(linear);
});
