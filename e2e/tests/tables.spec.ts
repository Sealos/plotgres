import type { Page } from "@playwright/test";

import { expectAccessible } from "../accessibility.ts";
import { path } from "../environment.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { type Library, unique } from "../library.ts";

const settings = (page: Page) => page.getByRole("form", { name: "Columns of the table" });
const headings = (page: Page) => page.getByRole("columnheader").filter({ hasNotText: "Row" });

const invoices = `select o.id, c.name as customer, c.country, o.status, sum(l.quantity * l.unit_price) as total, o.ordered_at::date as ordered
  from orders o join customers c on c.id = o.customer_id join order_lines l on l.order_id = o.id group by 1, 2, 3, 4, 6 order by o.id limit 40`;

const column = (name: string, changes: object = {}) => ({ column: name, ...changes });

/** A dashboard about one country, and a question whose table leads to it. */
async function shop(library: Library) {
  const connection = await library.connection({ default_access: "sql" });
  const customers = await library.question(
    connection,
    "select id, name, country from customers where country = {{country}} order by id limit 20",
    {
      name: unique("Customers"),
      parameters: [{ name: "country", label: "", type: "text", default_value: "IT", required: false }],
    },
  );
  const country = await library.dashboard(
    [{ question: customers, title: "Its customers", mappings: [{ parameter: "country", filter: "country" }] }],
    {
      name: unique("One country"),
      filters: [{ name: "country", label: "Country", type: "text", default_value: null }],
    },
  );
  const orders = await library.question(connection, invoices, {
    name: unique("Orders"),
    visualization: {
      type: "table",
      columns: [
        column("customer", { label: "Customer", link: { kind: "url", url: "https://crm.example/customers/{{id}}" } }),
        column("country", {
          label: "Country",
          link: {
            kind: "dashboard",
            dashboard_id: country.id,
            filters: [{ filter_id: country.filters[0]?.id, column: "country" }],
          },
        }),
        column("status", {
          label: "Status",
          colors: [
            { operator: "equals", value: "cancelled", color: "red" },
            { operator: "equals", value: "paid", color: "green" },
            { operator: "equals", value: "pending", color: "orange" },
          ],
        }),
        column("total", {
          label: "Total",
          number_prefix: "€",
          decimals: 2,
          colors: [{ operator: "greater", value: "500", color: "blue" }],
        }),
        column("ordered", { label: "Ordered", date_style: "long" }),
        column("id", { hidden: true }),
      ],
    },
  });
  const overview = await library.dashboard([{ question: orders, title: "Latest orders", width: 12, height: 8 }], {
    name: unique("Sales"),
  });
  return { connection, orders, country, overview };
}

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("a table is arranged, and keeps it on a dashboard", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "sql" });
    const question = await library.question(connection, invoices);
    const target = await library.dashboard([{ body: "Text", title: "Text" }], {
      name: unique("Target"),
      filters: [{ name: "country", label: "Country", type: "text", default_value: null }],
    });
    await page.goto(`/questions/${question.id}`);
    await expect(headings(page)).toHaveCount(6);
    await page.getByRole("button", { name: "Columns" }).click();
    await settings(page).getByRole("button", { name: "Hide id" }).click();
    await settings(page).getByRole("button", { name: "Move total up" }).click();
    await settings(page).getByRole("button", { name: "total", exact: true }).click();
    await settings(page).getByLabel("Heading").fill("Total");
    await settings(page).getByLabel("Decimals").fill("2");
    await settings(page).getByLabel("Before").fill("€");
    await settings(page).getByRole("button", { name: "Add a colour" }).click();
    await settings(page).getByLabel("Value", { exact: true }).fill("100");
    await expect(page.getByRole("gridcell", { name: /^€[\d,]+\.\d\d$/ }).first()).toBeVisible();
    await screenshot(page, "table-settings");
    await settings(page).getByRole("button", { name: "country", exact: true }).click();
    await settings(page).getByLabel("Leads to").selectOption("A dashboard");
    await settings(page).getByLabel("Dashboard").selectOption(target.name);
    await settings(page).getByLabel("Filter Country").selectOption("country");
    await expect(page.getByRole("gridcell").getByRole("link").first()).toHaveAttribute(
      "href",
      new RegExp(`^${path}/dashboards/${target.id}\\?country=[A-Z]{2}$`),
    );
    await screenshot(page, "table-link-settings");
    await expectAccessible(page, async () => {
      await expect(settings(page).or(page.getByRole("grid")).first()).toBeVisible();
    });
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByText("Not saved")).toBeHidden();

    await page.reload();
    await expect(headings(page).first()).toContainText("customer");
    await expect(headings(page)).toHaveCount(5);
    const dashboard = await library.dashboard([{ question, width: 12 }]);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(headings(page).nth(2)).toContainText("Total");
    await expect(headings(page)).toHaveCount(5);
  });

  test("a value leads to another dashboard, and back", async ({ page, library }) => {
    const { overview, country } = await shop(library);
    await page.goto(`/dashboards/${overview.id}`);
    const cell = page
      .getByRole("gridcell")
      .getByRole("link", { name: /^[A-Z]{2}$/ })
      .first();
    const chosen = await cell.innerText();
    await expect(page.getByRole("gridcell").getByRole("link").first()).toHaveAttribute(
      "href",
      /^https:\/\/crm\.example\/customers\/\d+$/,
    );
    await screenshot(page, "table-on-dashboard");
    await cell.click();
    await expect(page.getByRole("heading", { name: country.name })).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`\\?country=${chosen}$`));
    await expect(page.getByRole("textbox", { name: /^Country/ })).toHaveValue(chosen);
    await expect(page.getByRole("gridcell", { name: chosen, exact: true }).first()).toBeVisible();
    await page.goBack();
    await expect(page.getByRole("heading", { name: overview.name })).toBeVisible();
  });

  test("a table is exported to Excel", async ({ page, library }) => {
    const { orders } = await shop(library);
    await page.goto(`/questions/${orders.id}`);
    await expect(page.getByRole("gridcell").first()).toBeVisible();
    const downloading = page.waitForEvent("download");
    await page.getByRole("button", { name: "Export as Excel" }).click();
    expect((await downloading).suggestedFilename()).toBe(`${orders.name}.xlsx`);
  });
});

test.describe("on a phone", () => {
  test.use({ role: "editor", viewport: { width: 390, height: 844 } });

  test("a table and its settings have room", async ({ page, library }) => {
    const { orders, overview } = await shop(library);
    await page.goto(`/dashboards/${overview.id}`);
    await expect(page.getByRole("gridcell").first()).toBeVisible();
    await screenshot(page, "table-phone");
    await page.goto(`/questions/${orders.id}`);
    // Nothing in the same line covers the tabs.
    await page.getByRole("tab", { name: "Chart" }).click();
    await page.getByRole("tab", { name: "Table" }).click();
    await expect(page.getByRole("gridcell").first()).toBeVisible();
    await page.getByRole("button", { name: "Columns" }).click();
    await settings(page).getByRole("button", { name: "Status", exact: true }).click();
    await expect(settings(page).getByLabel("Heading")).toHaveValue("Status");
    await screenshot(page, "table-settings-phone");
  });
});
