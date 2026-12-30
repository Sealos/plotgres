import type { Page } from "@playwright/test";

import { expect, screenshot, test } from "../fixtures.ts";
import { chart, type Library, unique } from "../library.ts";

const card = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const filters = (page: Page) => page.getByRole("form", { name: "Filters" });
const parameter = (name: string, type: string, changes: object = {}) => ({
  name,
  label: "",
  type,
  default_value: null,
  required: false,
  ...changes,
});

/** Two questions about orders that share a date and a country, and one without parameters. */
async function questions(library: Library, access = "view") {
  const connection = await library.connection({ default_access: access });
  const since = parameter("since", "date", { label: "From", default_value: "2026-01-01" });
  const country = parameter("country", "text", { label: "Country" });
  const where = "o.ordered_at >= {{since}}::date and ({{country}}::text is null or c.country = {{country}})";
  const from = "from orders o join customers c on c.id = o.customer_id";
  return {
    connection,
    months: await library.question(
      connection,
      `select date_trunc('month', o.ordered_at)::date as month, count(*) as orders ${from} where ${where} group by 1 order by 1`,
      {
        name: unique("Orders per month"),
        parameters: [since, country],
        ...chart("bar", "month", "orders"),
      },
    ),
    countries: await library.question(
      connection,
      `select c.country, count(*) as orders ${from} where ${where} group by 1 order by 1`,
      {
        name: unique("Orders per country"),
        parameters: [since, country],
      },
    ),
    products: await library.question(connection, "select count(*) as products from products", {
      name: unique("Products"),
    }),
  };
}

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("a filter also works for a question from the builder", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "explore" });
    const built = await library.built(
      connection,
      {
        source: { alias: "customers", schema: "public", table: "customers" },
        columns: [{ alias: "customers", column: "country" }, { aggregate: "count" }],
        filters: [{ alias: "customers", column: "country", operator: "equals", parameter: "country" }],
      },
      { parameters: [parameter("country", "text", { label: "Country" })] },
    );
    const dashboard = await library.dashboard([{ question: built }]);
    const cell = (name: string) => card(page, built.name).getByRole("gridcell", { name, exact: true });
    await page.goto(`/dashboards/${dashboard.id}/edit`);
    await page.getByRole("button", { name: "Filters" }).click();
    await page.getByRole("button", { name: "Add filter" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Add filter" }).click();
    await page.getByRole("button", { name: "Done" }).click();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(cell("ES")).toBeVisible();
    await filters(page)
      .getByLabel(/^Country/)
      .fill("IT");
    await page.keyboard.press("Enter");
    await expect(cell("ES")).toBeHidden();
    await expect(cell("IT")).toBeVisible();
  });

  test("filters are made and used with the keyboard alone", async ({ page, library }) => {
    const { months, countries, products } = await questions(library);
    const dashboard = await library.dashboard([
      { question: months },
      { question: countries, x: 6 },
      { question: products, y: 4 },
    ]);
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
    await expect(dialog.getByRole("listitem", { name: "Country" })).toContainText(/No default\s*Changes /);
    await expect(dialog.getByRole("button", { name: "Add filter" })).toBeFocused();
    await screenshot(page, "dashboard-filters-dialog");
    await page.keyboard.press("Escape");
    await expect(page.getByRole("button", { name: "Filters" })).toBeFocused();
    await page.getByRole("button", { name: "Save", exact: true }).press("Enter");

    await expect(card(page, countries.name).getByRole("gridcell", { name: "IT", exact: true })).toBeVisible();
    await expect(card(page, countries.name).getByRole("gridcell", { name: "ES", exact: true })).toBeVisible();
    await filters(page)
      .getByLabel(/^Country/)
      .focus();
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

    // So does the way to a question.
    await card(page, countries.name).getByRole("link", { name: countries.name }).press("Enter");
    await expect(page).toHaveURL(/\/questions\/[^/?]+\?(.*&)?country=IT(&|$)/);
    await expect(page.getByLabel(/^Country/)).toHaveValue("IT");
    await expect(page.getByRole("gridcell", { name: "IT", exact: true })).toBeVisible();
    await expect(page.getByRole("gridcell", { name: "ES", exact: true })).toBeHidden();
  });

  test("a card whose question lost the parameter says so, and can be repaired", async ({
    page,
    library,
    browserErrors,
  }) => {
    browserErrors.expect(/status of 422/);
    const { connection, countries, products } = await questions(library);
    const dashboard = await library.dashboard(
      [
        { question: countries, mappings: [{ parameter: "country", filter: "country" }] },
        { question: products, x: 6 },
      ],
      { filters: [{ name: "country", label: "Country", type: "text", default_value: null }] },
    );
    await library.send("PUT", `/api/questions/${countries.id}`, {
      connection_id: connection.id,
      name: countries.name,
      description: "",
      kind: "sql",
      version: 1,
      visualization: { type: "table" },
      sql: "select country, count(*) from customers where country = {{land}} group by 1",
      parameters: [parameter("land", "text", { default_value: "ES" })],
    });
    await page.goto(`/dashboards/${dashboard.id}?country=IT`);
    await expect(card(page, countries.name)).toContainText("The filter Country does not fit this card any more");
    await expect(card(page, products.name).getByRole("definition")).toBeVisible();
    await screenshot(page, "dashboard-filter-outdated");

    await page.getByRole("link", { name: "Edit" }).click();
    await page.getByRole("button", { name: "Filters" }).click();
    await expect(page.getByRole("listitem", { name: "Country" })).toContainText(
      `does not fit ${countries.name} any more`,
    );
    await page.getByRole("button", { name: "Edit Country" }).click();
    await page.getByRole("checkbox", { name: /^land in/ }).check();
    await page.getByRole("button", { name: "Apply" }).click();
    await page.getByRole("button", { name: "Done" }).click();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(card(page, countries.name).getByRole("gridcell", { name: "IT", exact: true })).toBeVisible();
  });
});

test.describe("with periods and lists", () => {
  test.use({ role: "editor" });

  /** Orders by country and status, with six filters. */
  async function board(library: Library) {
    const connection = await library.connection({ default_access: "explore" });
    const names = await library.question(
      connection,
      "select distinct country, 'Land ' || country as name from customers order by 1",
      { name: unique("Countries") },
    );
    const where = `true [[ and o.ordered_at >= {{period.start}} and o.ordered_at < {{period.end}} ]] [[ and c.country = any({{country}}) ]]
      [[ and c.name = {{person}} ]] [[ and o.status::text = any({{status}}) ]] [[ and o.id >= {{first}} ]] [[ and c.email ilike '%' || {{email}} || '%' ]]`;
    const declared = [
      parameter("period", "period"),
      parameter("country", "text", { multiple: true }),
      parameter("person", "text"),
      parameter("status", "text", { multiple: true }),
      parameter("first", "integer"),
      parameter("email", "text"),
    ];
    const orders = await library.question(
      connection,
      `select c.country, count(*) as orders from orders o join customers c on c.id = o.customer_id where ${where} group by 1 order by 1`,
      {
        name: unique("Orders per country"),
        parameters: declared,
      },
    );
    const filter = (name: string, label: string, changes: object = {}) => ({
      name,
      label,
      type: "text",
      default_value: null,
      ...changes,
    });
    const dashboard = await library.dashboard(
      [{ question: orders, width: 12, mappings: declared.map(({ name }) => ({ parameter: name, filter: name })) }],
      {
        filters: [
          filter("period", "Period", { type: "period", default_value: "last-2-years-including-current" }),
          filter("country", "Country", { multiple: true, choices: { from: "question", question_id: names.id } }),
          filter("person", "Customer", {
            choices: {
              from: "column",
              connection_id: connection.id,
              schema: "public",
              table: "customers",
              value_column: "name",
              depends_on: [{ on: "country", target: "country" }],
            },
          }),
          filter("status", "Status", {
            multiple: true,
            choices: {
              from: "values",
              only: true,
              values: [
                { value: "paid", label: "Paid" },
                { value: "shipped", label: "On its way" },
              ],
            },
          }),
          filter("first", "First order", { type: "integer" }),
          filter("email", "Email"),
        ],
      },
    );
    return { dashboard, orders, connection };
  }

  test("a period, several countries and their customers are chosen with the keyboard", async ({ page, library }) => {
    const { dashboard, orders } = await board(library);
    const cell = (name: string) => card(page, orders.name).getByRole("gridcell", { name, exact: true });
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(cell("ES")).toBeVisible();
    await expect(
      filters(page).getByRole("button", { name: "Period: Last 2 years, including this year" }),
    ).toBeVisible();
    // The days that the server used.
    await expect(filters(page)).toContainText(/1 Jan \d{4} to 31 Dec \d{4}/);
    await screenshot(page, "filters-six");
    await expect(filters(page).getByRole("button", { name: "Apply" })).toBeHidden();

    await filters(page).getByRole("button", { name: "Country: No filter" }).focus();
    await page.keyboard.press("Enter");
    const list = page.getByRole("dialog", { name: "Country" });
    await expect(list.getByRole("combobox")).toBeFocused();
    await expect(list.getByRole("option", { name: /^Land IT/ })).toBeVisible();
    await page.keyboard.type("land it");
    await expect(list.getByRole("option", { name: /^Land / })).toHaveCount(1);
    await page.keyboard.press("Enter");
    await page.keyboard.type("land es");
    await expect(list.getByRole("option", { name: /^Land ES/ })).toBeVisible();
    await expect(list.getByRole("option", { name: /^Land / })).toHaveCount(1);
    await page.keyboard.press("Enter");
    await expect(list.getByRole("option", { selected: true })).toHaveCount(2);
    await screenshot(page, "filters-list", { fullPage: false });
    await page.keyboard.press("Escape");
    await expect(filters(page).getByRole("button", { name: "Country: Land IT, Land ES" })).toBeFocused();
    await expect(page).toHaveURL(/country=IT&country=ES/);
    await expect(cell("IT")).toBeVisible();
    await expect(cell("DE")).toBeHidden();

    // The customers are those of the chosen countries, and one of another country goes away.
    await filters(page).getByRole("button", { name: "Customer: No filter" }).click();
    const person =
      (await page.getByRole("dialog", { name: "Customer" }).getByRole("option").first().textContent()) ?? "";
    await page.keyboard.press("Enter");
    await expect(filters(page).getByRole("button", { name: `Customer: ${person}` })).toBeVisible();
    await filters(page)
      .getByRole("button", { name: /^Country: / })
      .click();
    await list.getByRole("option", { name: /^Land IT/ }).click();
    await list.getByRole("option", { name: /^Land ES/ }).click();
    await page.keyboard.type("land de");
    await expect(list.getByRole("option", { name: /^Land / })).toHaveCount(1);
    await page.keyboard.press("Enter");
    await list.getByRole("button", { name: "Done" }).click();
    await expect(filters(page)).toContainText(
      `Taken away, because the list does not have it any more: ${person}. It has no value now.`,
    );
    await expect(filters(page).getByRole("button", { name: "Customer: No filter" })).toBeVisible();
    await expect(cell("DE")).toBeVisible();
    await expect(cell("IT")).toBeHidden();

    await filters(page)
      .getByRole("button", { name: /^Period: / })
      .click();
    await expect(page.getByRole("button", { name: "Today", exact: true })).toBeFocused();
    await screenshot(page, "filters-period", { fullPage: false });
    await page.getByRole("button", { name: "This year", exact: true }).click();
    await expect(page).toHaveURL(/period=this-year/);
    await page.reload();
    await expect(filters(page).getByRole("button", { name: "Period: This year" })).toBeVisible();
    await filters(page).getByRole("button", { name: "Reset" }).click();
    await expect(cell("ES")).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`/dashboards/${dashboard.id}$`));
  });

  test("a typed value and what it takes away are one step back", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "explore" });
    const customers = await library.question(
      connection,
      "select country, name from customers where true [[ and country = {{country}} ]] [[ and name = {{person}} ]] order by 1, 2",
      {
        name: unique("Customers"),
        parameters: [parameter("country", "text"), parameter("person", "text")],
      },
    );
    const filter = (name: string, label: string, changes: object = {}) => ({
      name,
      label,
      type: "text",
      default_value: null,
      ...changes,
    });
    const dashboard = await library.dashboard(
      [
        {
          question: customers,
          width: 12,
          mappings: ["country", "person"].map((name) => ({ parameter: name, filter: name })),
        },
      ],
      {
        filters: [
          filter("country", "Country"),
          filter("person", "Customer", {
            choices: {
              from: "column",
              only: true,
              connection_id: connection.id,
              schema: "public",
              table: "customers",
              value_column: "name",
              depends_on: [{ on: "country", target: "country" }],
            },
          }),
        ],
      },
    );
    const cells = (name: string) => card(page, customers.name).getByRole("gridcell", { name, exact: true });
    await page.goto(`/dashboards/${dashboard.id}?country=IT`);
    await filters(page).getByRole("button", { name: "Customer: No filter" }).click();
    const person =
      (await page.getByRole("dialog", { name: "Customer" }).getByRole("option").first().textContent()) ?? "";
    await page.keyboard.press("Enter");
    await expect(cells("IT")).toHaveCount(1);
    const before = page.url();
    expect(before).toContain("person=");

    const country = filters(page).getByLabel(/^Country/);
    await country.fill("");
    await country.pressSequentially("DE");
    // Half a word is no value, so nothing happened yet.
    await expect(filters(page).getByRole("button", { name: `Customer: ${person}` })).toBeVisible();
    expect(page.url()).toBe(before);
    await page.keyboard.press("Tab");
    await expect(filters(page)).toContainText(
      `Taken away, because the list does not have it any more: ${person}. It has no value now.`,
    );
    await expect(cells("DE").first()).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`/dashboards/${dashboard.id}\\?country=DE$`));
    await screenshot(page, "filters-taken-away");
    await page.goBack();
    await expect(page).toHaveURL(before);
    await expect(filters(page).getByRole("button", { name: `Customer: ${person}` })).toBeVisible();
    await expect(country).toHaveValue("IT");
    await expect(cells("IT")).toHaveCount(1);
    await expect(filters(page)).not.toContainText("Taken away");
  });

  test("a question runs with what is typed, and not with a value of the choice before", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "explore" });
    const list = {
      from: "column",
      schema: "public",
      table: "customers",
      value_column: "id",
      label_column: "email",
      depends_on: [{ on: "country", target: "country" }],
    };
    const question = await library.question(
      connection,
      "select id, email, country from customers where true [[ and country = {{country}} ]] [[ and id = {{customer}} ]] order by id",
      {
        name: unique("Customers"),
        parameters: [
          parameter("country", "text", { label: "Country" }),
          parameter("customer", "integer", { label: "Customer", choices: list }),
        ],
      },
    );
    await page.goto(`/questions/${question.id}`);
    const inputs = page.getByRole("form", { name: "Parameters" });
    const table = page.getByRole("region", { name: "Result" });
    const run = page.getByRole("button", { name: /^Run/ });
    await expect(page.getByText(/^[\d,]+ rows in/)).toBeVisible();
    await inputs.getByLabel(/^Country/).fill("IT");
    await inputs.getByRole("button", { name: "Customer: No value" }).click();
    const panel = page.getByRole("dialog", { name: "Customer" });
    // The address is followed by the number, which is the value.
    const name = ((await panel.getByRole("option").first().textContent()) ?? "").replace(/\d+$/, "");
    // The press on Run closes the list, and what is typed in it counts all the same.
    await panel.getByRole("combobox").fill(name.slice(0, -1));
    await run.click();
    await expect(inputs.getByRole("button", { name: `Customer: ${name}` })).toBeVisible();
    await expect(page.getByText(/^1 row in/)).toBeVisible();
    await expect(table.getByRole("gridcell", { name, exact: true })).toBeVisible();

    // The customer is not of that country, so nothing would be found.
    await inputs.getByLabel(/^Country/).fill("DE");
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(inputs).toContainText("Taken away, because the list does not have it any more");
    await expect(table.getByRole("gridcell", { name: "DE", exact: true }).first()).toBeVisible();
    await expect(page.getByText("Rows of earlier values")).toBeHidden();
    await screenshot(page, "filters-question-taken-away");
  });

  test("six filters take one line on a phone", async ({ page, library }) => {
    const { dashboard, orders } = await board(library);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`/dashboards/${dashboard.id}?country=IT`);
    await expect(card(page, orders.name).getByRole("gridcell", { name: "IT", exact: true })).toBeVisible();
    await expect(filters(page)).toBeHidden();
    await screenshot(page, "filters-phone");
    await page.getByRole("button", { name: /^Filters / }).click();
    await expect(filters(page).getByRole("button", { name: "Country: Land IT" })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
    await screenshot(page, "filters-phone-open");
    await filters(page)
      .getByRole("button", { name: /^Status: / })
      .click();
    await page.getByRole("option", { name: /^On its way/ }).click();
    await screenshot(page, "filters-phone-list");
    await page.getByRole("dialog", { name: "Status" }).getByRole("button", { name: "Done" }).click();
    await expect(page).toHaveURL(/status=shipped/);
  });

  test("an editor gives a filter a list from a column", async ({ page, library }) => {
    const { connection } = await board(library);
    const question = await library.question(
      connection,
      "select count(*) as customers from customers where true [[ and country = {{country}} ]]",
      {
        name: unique("Customers"),
        parameters: [parameter("country", "text", { label: "Country" })],
      },
    );
    const dashboard = await library.dashboard([{ question }]);
    await page.goto(`/dashboards/${dashboard.id}/edit`);
    await page.getByRole("button", { name: "Filters" }).click();
    const dialog = page.getByRole("dialog", { name: "Filters" });
    await dialog.getByRole("button", { name: "Add filter" }).click();
    await dialog.getByLabel("Choose from").selectOption("The values of a column");
    await dialog.getByLabel("Connection").selectOption(connection.id);
    await dialog.getByRole("button", { name: "Choose a table" }).click();
    await page.getByRole("combobox", { name: "Search tables" }).fill("customers");
    await page.keyboard.press("Enter");
    await dialog.getByLabel("Column with the value").selectOption("country");
    await expect(dialog.getByRole("checkbox", { name: "Only values of this list" })).toHaveAccessibleDescription(
      /people without access to that connection have only the default/,
    );
    await screenshot(page, "filters-list-settings");
    await dialog.getByRole("button", { name: "Add filter" }).click();
    await dialog.getByRole("button", { name: "Done" }).click();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await filters(page).getByRole("button", { name: "Country: No filter" }).click();
    await page.getByRole("option", { name: "IT", exact: true }).click();
    await expect(page).toHaveURL(/country=IT/);
  });
});

test.describe("as a viewer", () => {
  test.use({ role: "viewer" });

  const country = [{ name: "country", label: "Country", type: "text", default_value: null }];
  const mapped = (...names: string[]) => names.map((name) => ({ parameter: name, filter: name }));

  test("Back and a reload keep the filters", async ({ page, library }) => {
    const { countries, products } = await questions(library);
    const dashboard = await library.dashboard(
      [
        { question: countries, mappings: mapped("country", "since") },
        { question: products, x: 6 },
      ],
      { filters: [...country, { name: "since", label: "From", type: "date", default_value: null }] },
    );
    const cell = (name: string) => card(page, countries.name).getByRole("gridcell", { name, exact: true });
    await page.goto(`/dashboards/${dashboard.id}?country=IT&since=2026-03-01`);
    await expect(cell("IT")).toBeVisible();
    await expect(filters(page).getByLabel(/^From/)).toHaveValue("2026-03-01");
    await filters(page)
      .getByLabel(/^Country/)
      .fill("ES");
    // Leaving the field is enough.
    await filters(page).getByLabel(/^From/).focus();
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

  test("a filter says which cards it leaves out, with the keyboard and on a phone", async ({ page, library }) => {
    const { months, countries, products } = await questions(library);
    const dashboard = await library.dashboard(
      [
        { question: countries, mappings: mapped("country") },
        { question: months, x: 6 },
        { question: products, y: 4 },
      ],
      { filters: country },
    );
    const unfiltered = (name: string) => card(page, name).getByText("Not filtered by Country");
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(filters(page).getByRole("button", { name: "Reset" })).toHaveCount(0);
    await expect(unfiltered(products.name)).toHaveCount(0);
    await filters(page)
      .getByLabel(/^Country/)
      .fill("IT");
    await page.keyboard.press("Enter");
    await expect(unfiltered(products.name)).toBeVisible();
    await expect(unfiltered(months.name)).toBeVisible();
    await expect(unfiltered(countries.name)).toHaveCount(0);
    await page.keyboard.press("Tab");
    const reach = filters(page).getByRole("button", { name: "Filters 1 of 3 cards" });
    await expect(reach).toBeFocused();
    await page.keyboard.press("Enter");
    const names = page.getByRole("group", { name: "Cards and Country" });
    await expect(names.getByRole("listitem")).toHaveCount(3);
    await screenshot(page, "filter-reach", { fullPage: false });
    await page.keyboard.press("Escape");
    await expect(names).toBeHidden();
    await expect(reach).toBeFocused();
    // The button goes only when the keyboard does.
    await page.keyboard.press("Tab");
    const reset = filters(page).getByRole("button", { name: "Reset" });
    await expect(reset).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(unfiltered(products.name)).toHaveCount(0);
    await expect(reset).toBeFocused();
    await page.keyboard.press("Shift+Tab");
    await expect(reset).toHaveCount(0);

    await page.setViewportSize({ width: 390, height: 844 });
    await expect(filters(page)).toBeHidden();
    await page.getByRole("button", { name: "Filters None set" }).click();
    await reach.click();
    await expect(names).toBeInViewport({ ratio: 1 });
  });

  test("a value that is missing or wrong stops only the cards that need it", async ({
    page,
    library,
    browserErrors,
  }) => {
    browserErrors.expect(/status of 422/);
    const { connection, products } = await questions(library);
    const needs = await library.question(connection, "select {{day}}::date as day", {
      name: unique("Day"),
      parameters: [parameter("day", "date", { required: true })],
    });
    const dashboard = await library.dashboard(
      [
        { question: needs, mappings: mapped("day") },
        { question: products, x: 6 },
      ],
      { filters: [{ name: "day", label: "Day", type: "date", default_value: null }] },
    );
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(card(page, needs.name)).toContainText("Enter a value for the filter Day.");
    await expect(card(page, products.name).getByRole("definition")).toBeVisible();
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
    const dashboard = await library.dashboard([{ question: countries, mappings: mapped("country", "since") }], {
      filters: [...country, { name: "since", label: "From", type: "date", default_value: null }],
    });
    const cell = (name: string) => card(page, countries.name).getByRole("gridcell", { name, exact: true });
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(cell("ES")).toBeVisible();
    // Without the filter for the country, and with another default for the date.
    await library.send("PUT", `/api/dashboards/${dashboard.id}`, {
      name: dashboard.name,
      version: 1,
      filters: [{ name: "since", label: "Start", type: "date", default_value: "2026-03-01" }],
      known_filters: dashboard.filters.map(({ id }) => id),
      cards: dashboard.cards.map(({ id }) => ({ id, x: 0, y: 0, width: 6, height: 4, mappings: mapped("since") })),
    });
    await filters(page)
      .getByLabel(/^Country/)
      .fill("IT");
    await page.keyboard.press("Enter");
    await expect(filters(page).getByLabel(/^Start/)).toBeVisible();
    await expect(filters(page).getByLabel(/^Country/)).toBeHidden();
    await expect(cell("ES")).toBeVisible();
  });

  test("filters of cards that this person cannot see are not shown", async ({ page, library }) => {
    const { countries } = await questions(library);
    const secret = await questions(library, "none");
    const dashboard = await library.dashboard(
      [
        { question: countries, mappings: mapped("country") },
        { question: secret.countries, x: 6, mappings: [{ parameter: "country", filter: "hidden_name" }] },
      ],
      {
        filters: [
          ...country,
          { name: "hidden_name", label: "Hidden label", type: "text", default_value: "Hidden value" },
        ],
      },
    );
    const loaded = page.waitForResponse(`**/api/dashboards/${dashboard.id}`);
    await page.goto(`/dashboards/${dashboard.id}`);
    expect(await (await loaded).text()).not.toMatch(/hidden/i);
    await expect(filters(page).getByLabel(/^Country/)).toBeVisible();
    await expect(filters(page).getByRole("textbox")).toHaveCount(1);
  });
});

test.describe("as a viewer", () => {
  test.use({ role: "viewer" });

  test("the title of a card leads to a question that works, also without access to the list of its parameter", async ({
    page,
    library,
    browserErrors,
  }) => {
    browserErrors.expect(/status of 422/); // They do not get the list itself.
    const [open, secret] = [await library.connection(), await library.connection({ default_access: "none" })];
    const list = await library.question(secret, "select distinct country from customers order by 1");
    const question = await library.question(
      open,
      "select country, count(*) as customers from customers where country = {{country}} group by 1",
      {
        name: unique("Customers"),
        parameters: [
          {
            name: "country",
            label: "Country",
            type: "text",
            default_value: null,
            required: true,
            choices: { from: "question", only: true, question_id: list.id },
          },
        ],
      },
    );
    const dashboard = await library.dashboard([{ question, mappings: [{ parameter: "country", filter: "country" }] }], {
      filters: [{ name: "country", label: "Country", type: "text", default_value: "IT" }],
    });
    await page.goto(`/dashboards/${dashboard.id}`);
    const italy = page.getByRole("gridcell", { name: "IT", exact: true });
    await expect(italy).toBeVisible();
    await page.getByRole("link", { name: question.name }).click();
    await expect(page).toHaveURL(new RegExp(`/questions/${question.id}\\?country=IT$`));
    await expect(italy).toBeVisible();
    await screenshot(page, "question-from-a-card");
  });
});
