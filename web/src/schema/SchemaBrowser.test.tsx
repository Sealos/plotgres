import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { hugeCatalog, shop } from "../test/catalog";
import { growth, linear } from "../test/growth";
import { type PublicPlace, type PublicTablesAnswer, toPublicTables } from "./publicTables";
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
const names = () =>
  within(tree())
    .getAllByRole("treeitem")
    .map((item) => item.querySelector("[title]")?.textContent);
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
    const tables = [
      {
        name: "stock",
        kind: "foreign_table" as const,
        columns: [],
        foreign: { server: "warehouse", schema: "old", table: "stock_2" },
      },
    ];
    const catalog = { loaded_at: "", schemas: [{ name: "public", tables }] };
    const { unmount } = render(<SchemaBrowser catalog={catalog} onRefresh={vi.fn()} />);
    fireEvent.click(screen.getByRole("treeitem", { name: /^stock/ }));
    expect(screen.getByText("Shows old.stock_2 of the foreign server warehouse")).toBeDefined();
    expect(screen.queryByText(/^Which is/)).toBeNull();
    unmount();
    open({
      catalog: {
        ...catalog,
        foreign_servers: [{ name: "warehouse", host: "db.example.com", port: "5433", database: "goods" }],
      },
    });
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
    const { onInsert } = open({
      catalog: { ...shop, schemas: [...shop.schemas, { name: "archive", tables: main?.tables.slice(0, 1) ?? [] }] },
    });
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

  describe("with public links", () => {
    const place = (more: Partial<PublicPlace> = {}): PublicPlace => ({
      dashboard: { id: "d1", name: "Sales" },
      question: { id: "q1", name: "By city" },
      links: 1,
      paused: false,
      doubt: "",
      ...more,
    });
    const show = (answer: PublicTablesAnswer | undefined, error?: string) => {
      const retry = vi.fn();
      render(
        <MemoryRouter>
          <SchemaBrowser catalog={shop} onRefresh={vi.fn()} publicTables={toPublicTables(answer, error, retry)} />
        </MemoryRouter>,
      );
      return retry;
    };
    const table = (name: string, places = [0], schema = "public") => ({ schema, name, places });
    const row = (name: RegExp) => screen.getByRole("treeitem", { name });

    it("marks the tables that they use, with the way to where that is", () => {
      show({ tables: [table("orders")], places: [place({ links: 2 })] });
      expect(row(/^orders/).textContent).toContain(", used by a public link");
      expect(row(/^customers/).textContent).not.toContain("public link");
      fireEvent.click(row(/^orders/));
      const list = within(screen.getByRole("list", { name: "Public links that use this table" }));
      expect(list.getByRole("listitem").textContent).toBe("By city on Sales, 2 links");
      expect(list.getByRole("link", { name: "Sales" }).getAttribute("href")).toBe("/dashboards/d1");
      expect(list.getByRole("link", { name: "By city" }).getAttribute("href")).toBe("/questions/q1");
      fireEvent.click(row(/^customers/));
      expect(screen.getByLabelText("Details").textContent).not.toContain("public link");
    });

    it("keeps the mark on a schema that is closed, and tells tables with the same name apart", () => {
      show({ tables: [table("bins", [0], "Stock"), table("orders", [0], "Stock")], places: [place()] });
      expect(row(/^Stock/).textContent).toContain("has tables used by public links");
      expect(row(/^public/).textContent).not.toContain("public links");
      expect(row(/^orders/).textContent).not.toContain("public link");
      fireEvent.click(row(/^Stock/));
      expect(row(/^Stock/).textContent).not.toContain("public links");
      expect(row(/^bins/).textContent).toContain("used by a public link");
    });

    it("shows only these tables when that is asked", () => {
      show({ tables: [table("orders"), table("bins", [0], "Stock"), table("not_in_the_schema")], places: [place()] });
      const filter = screen.getByRole("button", { name: /^2 tables used by public links/ });
      fireEvent.click(filter);
      expect(filter.getAttribute("aria-pressed")).toBe("true");
      expect(names()).toEqual(["public", "orders", "Stock", "bins"]);
      fireEvent.change(screen.getByRole("searchbox"), { target: { value: "customers" } });
      expect(screen.getByText(/^No table that public links use has/)).toBeDefined();
      fireEvent.change(screen.getByRole("searchbox"), { target: { value: "" } });
      fireEvent.click(filter);
      expect(names()).toContain("customers");
    });

    it("does not let a table look private if a question can read more than is known", () => {
      show({ tables: [table("orders")], places: [place({ doubt: "function", functions: ["peek"] })] });
      expect(row(/^orders/).textContent).toContain(", used by a public link");
      expect(row(/^customers/).textContent).toContain(", may be used by a public link");
      expect(row(/^Stock/).textContent).toContain("has tables that may be used by public links");
      expect(screen.getByText("Public links may use other tables too")).toBeDefined();
      fireEvent.click(row(/^customers/));
      expect(screen.getByLabelText("Details").textContent).toContain(
        "By city on Sales calls peek, and a function of the database can read any table",
      );
    });

    it("keeps the question mark beside the mark of another site, also on a schema that is closed", () => {
      show({
        tables: [table("orders"), table("bins", [0], "Stock")],
        places: [place({ embedded: true }), place({ doubt: "function", dashboard: { id: "d2", name: "Linked" } })],
      });
      expect(row(/^orders/).textContent).toContain(
        "used in a dashboard of another site, and may be used by a public link",
      );
      expect(row(/^orders/).textContent).toContain("?");
      expect(row(/^Stock/).textContent).toContain(
        "has tables used in dashboards of another site, and tables that may be used by public links",
      );
      fireEvent.click(row(/^orders/));
      const details = screen.getByLabelText("Details").textContent;
      expect(details).toContain("Used in a dashboard of another site.");
      expect(details).toContain("May be used by a public link.");
      expect(details).toContain("on Linked");
    });

    it("does not call the doubt about another site one about public links", () => {
      show({ tables: [table("orders")], places: [place({ embedded: true, doubt: "function" })] });
      expect(row(/^customers/).textContent).toContain("may be used in a dashboard of another site");
      expect(screen.getByText("Other sites may show other tables too")).toBeDefined();
      expect(screen.queryByText(/^Public links may use/)).toBeNull();
      fireEvent.click(row(/^customers/));
      expect(screen.getByLabelText("Details").textContent).not.toContain("public link");
    });

    it("says so while it is not known", () => {
      const retry = vi.fn();
      const { unmount } = render(
        <SchemaBrowser catalog={shop} onRefresh={vi.fn()} publicTables={toPublicTables(undefined, undefined, retry)} />,
      );
      // The answer is on its way, which is no doubt. Nothing says that it is private either.
      expect(row(/^orders/).textContent).not.toContain("used");
      expect(row(/^Stock/).textContent).not.toContain("used");
      expect(screen.getByText("Looking for tables that public links use.")).toBeDefined();
      fireEvent.click(row(/^orders/));
      expect(screen.getByLabelText("Details").textContent).toContain(
        "Plotgres is looking whether a public link uses it.",
      );
      unmount();
      const again = show({ tables: [], places: [] }, "The server did not answer.");
      expect(row(/^orders/).textContent).toContain("may be used");
      expect(screen.getByRole("status").textContent).toContain("The server did not answer.");
      fireEvent.click(screen.getByRole("button", { name: "Try again" }));
      expect(again).toHaveBeenCalledOnce();
    });

    it("names the lists of filters", () => {
      show({
        tables: [table("orders", [0, 1, 2])],
        places: [
          place({ question: null, list: { filter: "City", from: "column" } }),
          place({ question: { id: "q2", name: "Cities" }, list: { filter: "City", from: "question" } }),
          place({ dashboard: null, question: null, list: { filter: null, from: "question" } }),
        ],
      });
      fireEvent.click(row(/^orders/));
      expect(
        within(screen.getByRole("list", { name: "Public links that use this table" }))
          .getAllByRole("listitem")
          .map(({ textContent }) => textContent),
      ).toEqual([
        "The list of the filter “City” on Sales",
        "Cities, for the list of the filter “City” on Sales",
        "The list of a filter on a dashboard that you cannot see",
      ]);
    });

    it("has no mark for paused links, but names them, and hides what the person may not see", () => {
      show({
        tables: [table("orders"), table("customers", [1])],
        places: [place({ paused: true, doubt: "failed" }), place({ dashboard: null, question: null })],
      });
      expect(row(/^orders/).textContent).not.toContain("public link");
      fireEvent.click(row(/^orders/));
      expect(screen.getByRole("list", { name: "Paused links that use this table" }).textContent).toBe(
        "By city on Sales",
      );
      fireEvent.click(row(/^customers/));
      expect(screen.getByRole("list", { name: "Public links that use this table" }).textContent).toBe(
        "A question on a dashboard that you cannot see",
      );
    });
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
  expect(
    growth(
      (tables) => {
        const catalog = hugeCatalog(tables);
        return () => visibleRows(catalog, "column_1", new Map());
      },
      100,
      400,
    ),
  ).toBeLessThan(linear);
});
