import type { Page } from "@playwright/test";

import { expect, screenshot, test } from "../fixtures.ts";
import { chart, type Library, unique } from "../library.ts";

const card = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const filters = (page: Page) => page.getByRole("form", { name: "Filters" });
const parameter = (name: string, type: string, changes: object = {}) =>
  ({ name, label: "", type, default_value: null, required: false, ...changes });

/** Two questions about orders that share a date and a country, and one without parameters. */
async function questions(library: Library, access = "view") {
  const connection = await library.connection({ default_access: access });
  const since = parameter("since", "date", { label: "From", default_value: "2026-01-01" });
  const country = parameter("country", "text", { label: "Country" });
  const where = "o.ordered_at >= {{since}}::date and ({{country}}::text is null or c.country = {{country}})";
  const from = "from orders o join customers c on c.id = o.customer_id";
  return {
    connection,
    months: await library.question(connection, `select date_trunc('month', o.ordered_at)::date as month, count(*) as orders ${from} where ${where} group by 1 order by 1`, {
      name: unique("Orders per month"), parameters: [since, country], ...chart("bar", "month", "orders"),
    }),
    countries: await library.question(connection, `select c.country, count(*) as orders ${from} where ${where} group by 1 order by 1`, {
      name: unique("Orders per country"), parameters: [since, country],
    }),
    products: await library.question(connection, "select count(*) as products from products", { name: unique("Products") }),
  };
}

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("a filter also works for a question from the builder", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "explore" });
    const built = await library.built(connection, {
      source: { alias: "customers", schema: "public", table: "customers" },
      columns: [{ alias: "customers", column: "country" }, { aggregate: "count" }],
      filters: [{ alias: "customers", column: "country", operator: "equals", parameter: "country" }],
    }, { parameters: [parameter("country", "text", { label: "Country" })] });
    const dashboard = await library.dashboard([{ question: built }]);
    const cell = (name: string) => card(page, built.name).getByRole("gridcell", { name, exact: true });
    await page.goto(`/dashboards/${dashboard.id}/edit`);
    await page.getByRole("button", { name: "Filters" }).click();
    await page.getByRole("button", { name: "Add filter" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Add filter" }).click();
    await page.getByRole("button", { name: "Done" }).click();
    await page.getByRole("button", { name: "Save" }).click();
    await expect(cell("ES")).toBeVisible();
    await filters(page).getByLabel(/^Country/).fill("IT");
    await page.keyboard.press("Enter");
    await expect(cell("ES")).toBeHidden();
    await expect(cell("IT")).toBeVisible();
  });

  test("filters are made and used with the keyboard alone", async ({ page, library }) => {
    const { months, countries, products } = await questions(library);
    const dashboard = await library.dashboard([{ question: months }, { question: countries, x: 6 }, { question: products, y: 4 }]);
    await page.goto(`/dashboards/${dashboard.id}/edit`);
    await page.getByRole("button", { name: "Filters" }).focus();
    await page.keyboard.press("Enter");
    const dialog = page.getByRole("dialog", { name: "Filters" });
    for (const label of ["From", "Country"]) {
      await expect(dialog.getByRole("button", { name: "Add filter" })).toBeFocused();
      await page.keyboard.press("Enter");
      await expect(dialog.getByLabel("Label")).toBeFocused();
      await expect(dialog.getByLabel("Label")).toHaveValue(label);
      await expect(dialog.getByRole("checkbox", { checked: true })).toHaveCount(2);
      if (label === "From") {
        await screenshot(page, "dashboard-filter-form");
      }
      await page.keyboard.press("Enter");
    }
    await expect(dialog.getByRole("listitem", { name: "Country" })).toContainText("2 parameters");
    await expect(dialog.getByRole("button", { name: "Add filter" })).toBeFocused();
    await screenshot(page, "dashboard-filters-dialog");
    await page.keyboard.press("Escape");
    await expect(page.getByRole("button", { name: "Filters" })).toBeFocused();
    await page.getByRole("button", { name: "Save" }).press("Enter");

    await expect(card(page, countries.name).getByRole("gridcell", { name: "IT", exact: true })).toBeVisible();
    await expect(card(page, countries.name).getByRole("gridcell", { name: "ES", exact: true })).toBeVisible();
    await filters(page).getByLabel(/^Country/).focus();
    await page.keyboard.type("IT");
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/\?country=IT$/);
    await expect(card(page, countries.name).getByRole("gridcell", { name: "ES", exact: true })).toBeHidden();
    await expect(card(page, countries.name).getByRole("gridcell", { name: "IT", exact: true })).toBeVisible();
    await screenshot(page, "dashboard-filtered");

    // Editing keeps the values too.
    await page.getByRole("link", { name: "Edit" }).click();
    await page.getByRole("main").getByRole("button", { name: "Cancel" }).first().click();
    await expect(page).toHaveURL(/\?country=IT$/);
    await expect(filters(page).getByLabel(/^Country/)).toHaveValue("IT");
  });

  test("a card whose question lost the parameter says so, and can be repaired", async ({ page, library, browserErrors }) => {
    browserErrors.expect(/status of 422/);
    const { connection, countries, products } = await questions(library);
    const dashboard = await library.dashboard(
      [{ question: countries, mappings: [{ parameter: "country", filter: "country" }] }, { question: products, x: 6 }],
      { filters: [{ name: "country", label: "Country", type: "text", default_value: null }] },
    );
    await library.send("PUT", `/api/questions/${countries.id}`, {
      connection_id: connection.id, name: countries.name, description: "", kind: "sql", version: 1, visualization: { type: "table" },
      sql: "select country, count(*) from customers where country = {{land}} group by 1", parameters: [parameter("land", "text", { default_value: "ES" })],
    });
    await page.goto(`/dashboards/${dashboard.id}?country=IT`);
    await expect(card(page, countries.name)).toContainText("The filter Country does not fit this card any more");
    await expect(card(page, products.name).getByRole("gridcell").first()).toBeVisible();
    await screenshot(page, "dashboard-filter-outdated");

    await page.getByRole("link", { name: "Edit" }).click();
    await page.getByRole("button", { name: "Filters" }).click();
    await expect(page.getByRole("listitem", { name: "Country" })).toContainText(`does not fit ${countries.name} any more`);
    await page.getByRole("button", { name: "Edit Country" }).click();
    await page.getByRole("checkbox", { name: /^land in/ }).check();
    await page.getByRole("button", { name: "Apply" }).click();
    await page.getByRole("button", { name: "Done" }).click();
    await page.getByRole("button", { name: "Save" }).click();
    await expect(card(page, countries.name).getByRole("gridcell", { name: "IT", exact: true })).toBeVisible();
  });
});

test.describe("as a viewer", () => {
  test.use({ role: "viewer" });

  const country = [{ name: "country", label: "Country", type: "text", default_value: null }];
  const mapped = (...names: string[]) => names.map((name) => ({ parameter: name, filter: name }));

  test("Back and a reload keep the filters", async ({ page, library }) => {
    const { countries, products } = await questions(library);
    const dashboard = await library.dashboard(
      [{ question: countries, mappings: mapped("country", "since") }, { question: products, x: 6 }],
      { filters: [...country, { name: "since", label: "From", type: "date", default_value: null }] },
    );
    const cell = (name: string) => card(page, countries.name).getByRole("gridcell", { name, exact: true });
    await page.goto(`/dashboards/${dashboard.id}?country=IT&since=2026-03-01`);
    await expect(cell("IT")).toBeVisible();
    await expect(filters(page).getByLabel(/^From/)).toHaveValue("2026-03-01");
    await filters(page).getByLabel(/^Country/).fill("ES");
    await filters(page).getByRole("button", { name: "Apply" }).click();
    await expect(cell("ES")).toBeVisible();
    await page.reload();
    await expect(cell("ES")).toBeVisible();
    await expect(filters(page).getByLabel(/^Country/)).toHaveValue("ES");

    await page.getByRole("link", { name: countries.name }).click();
    // The card has the same heading.
    await expect(page).toHaveURL(new RegExp(`/questions/${countries.id}`));
    await expect(page.getByRole("heading", { name: countries.name })).toBeVisible();
    await page.goBack();
    await expect(page).toHaveURL(/country=ES/);
    await expect(cell("ES")).toBeVisible();
    await page.goBack();
    await expect(cell("IT")).toBeVisible();
    await expect(filters(page).getByLabel(/^Country/)).toHaveValue("IT");
    await filters(page).getByRole("button", { name: "Reset" }).click();
    await expect(cell("ES")).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`/dashboards/${dashboard.id}$`));

    await page.setViewportSize({ width: 390, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
    await screenshot(page, "dashboard-filters-phone");
  });

  test("a value that is missing or wrong stops only the cards that need it", async ({ page, library, browserErrors }) => {
    browserErrors.expect(/status of 422/);
    const { connection, products } = await questions(library);
    const needs = await library.question(connection, "select {{day}}::date as day", { name: unique("Day"), parameters: [parameter("day", "date", { required: true })] });
    const dashboard = await library.dashboard(
      [{ question: needs, mappings: mapped("day") }, { question: products, x: 6 }],
      { filters: [{ name: "day", label: "Day", type: "date", default_value: null }] },
    );
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(card(page, needs.name)).toContainText("Enter a value for the filter Day.");
    await expect(card(page, products.name).getByRole("gridcell").first()).toBeVisible();
    await screenshot(page, "dashboard-filter-required");
    await page.goto(`/dashboards/${dashboard.id}?day=soon`);
    await expect(card(page, needs.name)).toContainText("The value of Day must be a date");
    await expect(filters(page)).toContainText("Enter a date such as 2026-01-31.");
    await filters(page).getByLabel("Day").fill("2026-05-04");
    await page.keyboard.press("Enter");
    await expect(card(page, needs.name).getByRole("gridcell", { name: "2026-05-04" })).toBeVisible();
  });

  test("an open page follows a change that someone else makes", async ({ page, library, browserErrors }) => {
    browserErrors.expect(/status of 409/);
    const { countries } = await questions(library);
    const dashboard = await library.dashboard(
      [{ question: countries, mappings: mapped("country", "since") }],
      { filters: [...country, { name: "since", label: "From", type: "date", default_value: null }] },
    );
    const cell = (name: string) => card(page, countries.name).getByRole("gridcell", { name, exact: true });
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(cell("ES")).toBeVisible();
    // Without the filter for the country, and with another default for the date.
    await library.send("PUT", `/api/dashboards/${dashboard.id}`, {
      name: dashboard.name, version: 1, filters: [{ name: "since", label: "Start", type: "date", default_value: "2026-03-01" }],
      known_filters: dashboard.filters.map(({ id }) => id),
      cards: dashboard.cards.map(({ id }) => ({ id, x: 0, y: 0, width: 6, height: 4, mappings: mapped("since") })),
    });
    await filters(page).getByLabel(/^Country/).fill("IT");
    await page.keyboard.press("Enter");
    await expect(filters(page).getByLabel(/^Start/)).toBeVisible();
    await expect(filters(page).getByLabel(/^Country/)).toBeHidden();
    await expect(cell("ES")).toBeVisible();
  });

  test("filters of cards that this person cannot see are not shown", async ({ page, library }) => {
    const { countries } = await questions(library);
    const secret = await questions(library, "none");
    const dashboard = await library.dashboard(
      [{ question: countries, mappings: mapped("country") }, { question: secret.countries, x: 6, mappings: [{ parameter: "country", filter: "hidden_name" }] }],
      { filters: [...country, { name: "hidden_name", label: "Hidden label", type: "text", default_value: "Hidden value" }] },
    );
    const loaded = page.waitForResponse(`**/api/dashboards/${dashboard.id}`);
    await page.goto(`/dashboards/${dashboard.id}`);
    expect(await (await loaded).text()).not.toMatch(/hidden/i);
    await expect(filters(page).getByLabel(/^Country/)).toBeVisible();
    await expect(filters(page).getByRole("textbox")).toHaveCount(1);
  });
});
