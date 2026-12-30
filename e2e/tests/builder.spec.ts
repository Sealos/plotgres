import { readFile } from "node:fs/promises";

import type { Page } from "@playwright/test";

import { metadata } from "../environment.ts";
import { expect, screenshot, signedOut, signIn, test } from "../fixtures.ts";
import { type Library, listed, unique } from "../library.ts";
import { connect } from "../sample.ts";

const result = (page: Page) => page.getByRole("region", { name: "Result" });
const panel = (page: Page) => page.getByRole("region", { name: "Question", exact: true });

/** Chooses something from the list behind a button, with the keyboard. */
async function add(page: Page, button: string, text: string) {
  await page.getByRole("button", { name: button }).click();
  const search = page.getByRole("combobox", { name: button });
  await expect(search).toBeFocused();
  await search.fill(text);
  await search.press("Enter");
  await expect(search).toBeHidden();
}

async function startWith(page: Page, connection: { id: string }, table: string) {
  await page.goto(`/questions/build?connection=${connection.id}`);
  const search = page.getByRole("combobox", { name: "Search tables" });
  await expect(search).toBeFocused();
  await search.fill(table);
  await page.getByRole("option", { name: new RegExp(`^${table}`) }).click();
  await expect(page.getByText(/ rows? in /)).toBeVisible();
}

/** The rows that the export of the page has, without the header. */
async function exported(page: Page) {
  const downloading = page.waitForEvent("download");
  await page.getByRole("button", { name: "Export as CSV" }).click();
  return (await readFile(await (await downloading).path(), "utf8")).split("\r\n").slice(1);
}

/** The same rows from SQL that a person wrote. */
async function written(library: Library, connection: { id: string }, sql: string) {
  return (await library.export(connection, sql)).split("\r\n").slice(1);
}

async function save(page: Page, name: string) {
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await page.getByRole("textbox", { name: "Name" }).fill(name);
  await page.getByRole("button", { name: "Save question" }).click();
  await expect(page).toHaveURL(/\/questions\/[\da-f-]{36}$/);
}

test.describe("someone who may explore but not write SQL", () => {
  test.use({ role: "editor" });

  test("sees that a list ends at its row limit, and what to do about it", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "explore", row_limit: 2000 });
    const note = page.getByRole("button", { name: "Row limit reached, more rows can exist" });
    const limit = page.getByRole("textbox", { name: "Row limit" });
    await startWith(page, connection, "order_lines");
    await expect(page.getByText(/^First 1,000 rows in/)).toBeVisible();
    await expect(page.getByText("These rows are unsorted. A limit can have left out others")).toBeVisible();
    await screenshot(page, "builder-limit");

    // Nothing in these rows is worth drawing before they are summarized, but a person can still do it.
    await page.getByRole("tab", { name: "Chart" }).click();
    await expect(page.getByRole("heading", { name: "Summarize the rows first" })).toBeVisible();
    await screenshot(page, "builder-raw-chart");
    await result(page).getByRole("button", { name: "Add a calculation" }).click();
    await expect(panel(page).getByRole("button", { name: "Add a calculation" })).toBeFocused();
    await page.getByText("Scatter", { exact: true }).click();
    await expect(page.getByText("Drawn from 1,000 unsorted rows. A limit can have left out others")).toBeVisible();
    await page.getByRole("tab", { name: "Table" }).click();

    for (const width of [820, 390, 320]) {
      await page.setViewportSize({ width, height: 844 });
      const uncover = page.getByRole("button", { name: "Result", exact: true });
      if (width < 768 && (await uncover.isVisible())) {
        await uncover.click(); // The panel covers it on a phone.
      }
      await expect(note).toBeInViewport({ ratio: 1 });
      for (const name of ["Export as Excel", "Export as CSV", "Columns"]) {
        await expect(result(page).getByRole("button", { name, exact: true })).toBeInViewport({ ratio: 1 });
      }
      await screenshot(page, `builder-limit-${String(width)}`);
    }
    await page.setViewportSize({ width: 390, height: 844 });
    await note.click();
    await expect(limit).toBeFocused();
    await page.getByRole("button", { name: "Remove the row limit" }).click();
    await page.setViewportSize({ width: 1440, height: 900 });
    await expect(page.getByText("Limit reached, more rows exist")).toBeVisible();
    await expect(page.getByText(/^First 2,000 rows in/)).toBeVisible();
    await expect(note).toBeHidden();
  });

  test("asks a question about two tables and puts its chart on a dashboard", async ({ page, library, browser }) => {
    const connection = await library.connection({ default_access: "explore" });
    const [name, dashboard] = [unique("Revenue per month"), unique("Sales")];
    await page.goto("/questions");
    // What is offered depends on every connection, so the address says which one is meant.
    await startWith(page, connection, "order_lines");
    await expect(page.getByText(/^First 1,000 rows in/)).toBeVisible();

    await test.step("add the orders", async () => {
      await page.getByRole("button", { name: "Add a table" }).click();
      await page.getByRole("option", { name: /^orders at most one for each row of order_lines/ }).click();
      await expect(panel(page).getByText("At most one for each row of order_lines.")).toBeVisible();
      await expect(page.getByRole("columnheader", { name: /^status/ })).toBeVisible();
    });

    await test.step("filter", async () => {
      await add(page, "Add a filter", "status");
      await expect(page.getByRole("checkbox", { name: "pending" })).toBeFocused();
      await expect(panel(page).getByText("Not applied: enter a value.")).toBeVisible();
      await page.getByRole("checkbox", { name: "delivered" }).check();
      await page.getByRole("checkbox", { name: "shipped" }).check();
      await screenshot(page, "builder-filter");
    });

    await test.step("summarize for each month", async () => {
      await add(page, "Add a calculation", "quantity");
      await expect(page.getByLabel("Calculate")).toHaveValue("sum");
      await add(page, "Add a group", "ordered_at");
      await page.getByRole("combobox", { name: "Each", exact: true }).selectOption("quarter");
      await expect(page.getByText(/^8 rows in/)).toBeVisible();
      expect(await exported(page)).toEqual(
        await written(
          library,
          connection,
          `
        select date_trunc('quarter', o.ordered_at), sum(l.quantity) from order_lines l join orders o on o.id = l.order_id
        where o.status in ('shipped', 'delivered') group by 1 order by 1`,
        ),
      );
    });

    await test.step("look at the SQL, which cannot be changed", async () => {
      await page.getByRole("tab", { name: "SQL" }).click();
      await expect(page.getByRole("group", { name: "SQL" })).toContainText("LEFT JOIN public.orders");
      await expect(page.getByRole("button", { name: "Continue in SQL" })).toBeHidden();
    });

    await test.step("draw and save it", async () => {
      await page.getByRole("tab", { name: "Chart" }).click();
      await expect(
        page.getByRole("img", { name: /^Line chart of Sum of quantity by Quarter of ordered at, with 8 points/ }),
      ).toBeVisible();
      await screenshot(page, "builder-chart");
      await save(page, name);
      await expect(page).toHaveTitle(`${name} - Plotgres`);
      await expect(page.getByText("Not saved")).toBeHidden();
    });

    await test.step("put it on a dashboard", async () => {
      await page.getByRole("button", { name: "Create" }).click();
      await page.getByRole("menuitem", { name: "Dashboard" }).click();
      await page.getByRole("textbox", { name: "Name" }).fill(dashboard);
      await page.getByRole("button", { name: "Create dashboard" }).click();
      await page.getByRole("button", { name: "Add question" }).click();
      await page.getByLabel("Search questions").fill(name);
      await page.getByRole("dialog").getByRole("checkbox", { name }).check();
      await page.getByRole("button", { name: "Add 1 question" }).click();
      await expect(page.getByRole("region", { name }).getByRole("img", { name: /with 8 points/ })).toBeVisible();
      await page.getByRole("button", { name: "Save", exact: true }).click();
      await expect(page.getByRole("button", { name: "Refresh" })).toBeVisible();
    });

    await test.step("a viewer sees the answer and not how it is made", async () => {
      const context = await browser.newContext({ storageState: signedOut });
      const account = await library.user("viewer");
      await signIn(context.request, account);
      const viewer = await context.newPage();
      await viewer.goto(page.url());
      await expect(viewer.getByRole("region", { name }).getByRole("img", { name: /with 8 points/ })).toBeVisible();
      await viewer.goto(listed("questions", name));
      await viewer.getByRole("link", { name }).click();
      await expect(viewer.getByRole("img", { name: /with 8 points/ })).toBeVisible();
      await expect(viewer.getByRole("tab", { name: "SQL" })).toHaveCount(0);
      await expect(viewer.getByRole("button", { name: "Save", exact: true })).toHaveCount(0);
      await context.close();
    });
  });

  test("gets the builder and nothing that needs SQL", async ({ page, library, browserErrors }) => {
    const connection = await library.connection({ default_access: "view" });
    const person = await library.user("editor");
    await library.grant(connection, person, "explore");
    await page.context().clearCookies();
    await signIn(page.request, person);
    // Other tests have connections on which everyone may write SQL.
    await page.route("**/api/connections", async (route) => {
      const response = await route.fetch();
      const { connections } = (await response.json()) as { connections: { id: string }[] };
      await route.fulfill({ response, json: { connections: connections.filter(({ id }) => id === connection.id) } });
    });
    await page.goto("/questions");
    await page.getByRole("button", { name: "Create" }).click();
    await expect(page.getByRole("menuitem")).toHaveText(["Question", "Dashboard"]);
    await page.keyboard.press("Escape");
    await expect(page.getByRole("link", { name: "Write SQL" })).toHaveCount(0);
    await page.goto(`/questions/new?connection=${connection.id}`);
    await expect(page.getByText(/Writing SQL needs the access level SQL/)).toBeVisible();
    await page.getByRole("link", { name: "Build a question without SQL" }).click();
    await expect(page.getByRole("combobox", { name: "Search tables" })).toBeFocused();
    browserErrors.expect(/status of 403/);
    const refused = await page.request.post(`/api/connections/${connection.id}/run`, { data: { sql: "select 1" } });
    expect(refused.status()).toBe(403);
  });
});

test.describe("someone who may write SQL", () => {
  test.use({ role: "administrator" });

  test("filters by a period and by values that a column has", async ({ page, library }) => {
    const connection = await library.connection({ time_zone: "Europe/Rome" });
    await startWith(page, connection, "orders");
    await add(page, "Add a filter", "ordered_at");
    await expect(panel(page).getByText("Not applied: enter a period.")).toBeVisible();
    await page.getByRole("button", { name: "Period: No value" }).click();
    await page.getByRole("button", { name: "This year", exact: true }).click();
    await add(page, "Add a filter", "customer_id");
    await page.getByLabel("Condition").selectOption("is any of");
    await page.getByRole("button", { name: "Values: No value" }).click();
    for (const value of ["1", "2"]) {
      await page.getByRole("option", { name: value, exact: true }).click();
    }
    await page.getByRole("button", { name: "Done", exact: true }).click();
    // Not with an open list: a picture of the whole page can change its size, which closes it.
    await screenshot(page, "builder-period");
    await add(page, "Add a group", "status");
    const expected = await written(
      library,
      connection,
      `select status, count(*) from orders
      where ordered_at >= date_trunc('year', current_date) and ordered_at < date_trunc('year', current_date) + interval '1 year' and customer_id in (1, 2) group by 1 order by 2 desc, 1`,
    );
    await expect(page.getByText(new RegExp(`^${String(expected.length - 1)} rows? in`))).toBeVisible();
    const sorted = (rows: unknown[]) => rows.map((row) => JSON.stringify(row)).sort();
    expect(sorted(await exported(page))).toEqual(sorted(expected));
    await page.getByRole("tab", { name: "SQL" }).click();
    await expect(page.getByRole("tabpanel")).toContainText("date_trunc('year', current_date)");
  });

  test("offers the values that a check of the table allows", async ({ page, library }) => {
    const connection = await library.connection();
    await startWith(page, connection, "returns");
    await add(page, "Add a filter", "reason");
    const values = page.getByRole("group", { name: "Values of reason" });
    await expect(values.getByRole("checkbox")).toHaveCount(3);
    await values.getByRole("checkbox", { name: "Damaged" }).check();
    await values.getByRole("checkbox", { name: "Wrong size" }).check();
    await screenshot(page, "builder-check-values");
    const [count = ""] = await written(
      library,
      connection,
      "select count(*) from warehouse.returns where reason in ('Damaged', 'Wrong size')",
    );
    await expect(page.getByText(new RegExp(`^${count} rows in`))).toBeVisible();
  });

  test("asks for a value, and continues in SQL with the same answer", async ({ page, library }) => {
    const connection = await library.connection();
    const name = unique("Orders per status");
    await startWith(page, connection, "orders");
    await add(page, "Add a filter", "ordered_at");
    await page.getByLabel("Condition").selectOption("is on or after");
    await page.getByRole("textbox", { name: "Value", exact: true }).fill("2026-01-01");
    await page.getByRole("checkbox", { name: "Ask for this value each time" }).check();
    await page.getByRole("textbox", { name: "Label" }).fill("Since");
    await add(page, "Add a group", "status");
    await expect(page.getByText(/^6 rows in/)).toBeVisible();
    const expected = (since: string) =>
      written(
        library,
        connection,
        `select status, count(*) from orders where ordered_at >= '${since}' group by 1 order by 2 desc`,
      );
    expect(await exported(page)).toEqual(await expected("2026-01-01"));
    await page.getByLabel(/^Since/).fill("2026-06-01");
    await page.getByLabel(/^Since/).press("Enter");
    await expect(page.getByText("Rows of earlier values")).toBeHidden();
    expect(await exported(page)).toEqual(await expected("2026-06-01"));
    await screenshot(page, "builder-parameter");
    await save(page, name);
    const { pathname } = new URL(page.url());

    await page.getByRole("tab", { name: "SQL" }).click();
    await screenshot(page, "builder-sql");
    await page.getByRole("button", { name: "Continue in SQL" }).click();
    await expect(page).toHaveURL(/\/questions\/new\?/);
    await expect(page.getByRole("textbox", { name: `SQL of ${name} (SQL)` })).toContainText("{{ordered_at}}");
    await page.getByRole("button", { name: "Run", exact: true }).click();
    await expect(page.getByText(/^6 rows in/)).toBeVisible();
    expect(await exported(page)).toEqual(await expected("2026-01-01"));
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await page.getByRole("button", { name: "Save question" }).click();
    await expect(page).toHaveURL(/\/questions\/[\da-f-]{36}$/);

    // The first one is still there, and still built.
    expect(new URL(page.url()).pathname).not.toBe(pathname);
    await page.goto(pathname);
    await expect(page.getByRole("heading", { name, exact: true })).toBeVisible();
    await expect(panel(page).getByRole("button", { name: "Add a filter" })).toBeVisible();
    expect(
      await page.evaluate(() => Object.keys(sessionStorage).filter((key) => key.startsWith("plotgres.draft"))),
    ).toEqual([]);
  });

  test("is warned where a join repeats rows, and can count each only once", async ({ page, library }) => {
    const connection = await library.connection();
    await startWith(page, connection, "orders");
    await add(page, "Add a table", "order_lines can be several");
    await expect(panel(page).getByText(/Several rows can match each row of orders/)).toBeVisible();
    await add(page, "Add a calculation", "Number of rows");
    await expect(
      panel(page)
        .getByRole("listitem")
        .getByText(/Rows of orders can count more than once/),
    ).toBeVisible();
    await expect(page.getByRole("gridcell", { name: "20000" })).toBeHidden();
    await screenshot(page, "builder-warning");
    await page.getByRole("button", { name: "Count each row of orders once" }).click();
    await expect(page.getByRole("gridcell", { name: "20000" })).toBeVisible();
    await expect(panel(page).getByText(/can count more than once/)).toBeHidden();
  });

  test("reads values inside of JSON, compares periods and keeps unsaved work", async ({ page, library }) => {
    const connection = await library.connection();
    await startWith(page, connection, "customers");
    await add(page, "Add a filter", "preferences");
    await page.getByRole("button", { name: "Choose a value inside" }).click();
    await page.getByRole("option", { name: /^language/ }).click();
    await page.getByLabel("Condition").selectOption("is");
    await page.getByRole("textbox", { name: "Value", exact: true }).fill("de");
    await add(page, "Add a group", "created_at");
    await page.getByRole("combobox", { name: "Each", exact: true }).selectOption("year");
    await page.getByRole("button", { name: "Number of rows" }).first().click();
    await page.getByLabel("Show it as").selectOption("Running total");
    await expect(page.getByText(/^3 rows in/)).toBeVisible();
    await expect(page.getByRole("columnheader", { name: /Number of rows, running total/ })).toBeVisible();
    const expected = await written(
      library,
      connection,
      `
      select date_trunc('year', created_at), sum(count(*)) over (order by date_trunc('year', created_at))
      from customers where preferences ->> 'language' = 'de' group by 1 order by 1`,
    );
    expect(await exported(page)).toEqual(expected);
    await screenshot(page, "builder-json");
    await page.reload();
    await expect(page.getByText(/^3 rows in/)).toBeVisible();
    expect(await exported(page)).toEqual(expected);
  });

  test("compares months, also those without rows", async ({ page, library }) => {
    const connection = await library.connection();
    await startWith(page, connection, "orders");
    await add(page, "Add a filter", "discount_percent");
    await page.getByLabel("Condition").selectOption("is");
    await page.getByRole("button", { name: "Value: No value" }).click();
    await page.getByRole("combobox", { name: /for Value$/ }).fill("20");
    await page
      .getByRole("dialog", { name: "Value" })
      .getByRole("option", { name: /^20(\.0+)?$/ })
      .click();
    await add(page, "Add a filter", "customer_id");
    await page.getByLabel("Condition").selectOption("is less than");
    await page.getByRole("textbox", { name: "Value", exact: true }).fill("30");
    await add(page, "Add a group", "ordered_at");
    await page.getByRole("button", { name: "Number of rows" }).first().click();
    await page.getByLabel("Show it as").selectOption("Change since the period before");
    await expect(
      page.getByText("Compares with the month right before. A month without rows counts as 0."),
    ).toBeVisible();
    const months = await written(
      library,
      connection,
      `
      with counts as (
        select m, (select count(*) from orders where discount_percent = 20 and customer_id < 30 and date_trunc('month', ordered_at) = m) as n
        from (select min(date_trunc('month', ordered_at)) as a, max(date_trunc('month', ordered_at)) as b from orders
          where discount_percent = 20 and customer_id < 30) s, generate_series(a, b, interval '1 month') m)
      select m, n - lag(n) over (order by m) from counts order by m`,
    );
    await expect(page.getByText(new RegExp(`^${String(months.length - 1)} rows in`))).toBeVisible();
    expect(await exported(page)).toEqual(months);
    await screenshot(page, "builder-periods");
  });

  test("counts the rows for each value of a list", async ({ page, library }) => {
    const connection = await library.connection();
    await startWith(page, connection, "customers");
    await add(page, "Add a group", "interests");
    await expect(page.getByLabel("A group for")).toHaveValue("each");
    await expect(page.getByRole("columnheader", { name: /^interests/ })).toBeVisible();
    expect((await exported(page)).toSorted()).toEqual(
      (
        await written(
          library,
          connection,
          "select interest, count(*) from customers cross join unnest(interests) interest group by 1",
        )
      ).toSorted(),
    );
    await screenshot(page, "builder-list");
  });

  test("offers values inside of JSON as columns", async ({ page, library }) => {
    const connection = await library.connection();
    await startWith(page, connection, "products");
    await add(page, "Choose columns", "A value inside attributes");
    await page.getByRole("button", { name: "Choose a value inside" }).click();
    await expect(page.getByRole("option", { name: /^size/ })).toContainText("has values inside, in 100 %");
    await screenshot(page, "builder-json-keys", { fullPage: false }); // See combine-databases.spec.ts: the list stays open.
    await page.getByRole("option", { name: /^size/ }).click();
    await page.getByRole("button", { name: "Choose a value further inside" }).click();
    await page.getByRole("option", { name: /^width/ }).click();
    await expect(page.getByRole("checkbox", { name: "Leave a value empty if it is not a number" })).toBeChecked();
    await expect(page.getByRole("columnheader", { name: /^width/ })).toBeVisible();
    await screenshot(page, "builder-json-column");
  });

  test("warns of a materialized view without data, and shows the state of others", async ({ page, library }) => {
    await using database = await connect(metadata.login);
    const schema = unique("night").replace(" ", "_");
    await database.client.query(`
      CREATE SCHEMA ${schema}; GRANT USAGE ON SCHEMA ${schema} TO reader;
      CREATE MATERIALIZED VIEW ${schema}.totals AS SELECT 5 AS orders WITH NO DATA; GRANT SELECT ON ${schema}.totals TO reader`);
    try {
      const connection = await library.connection();
      await page.goto(`/connections/${connection.id}/schema`);
      await page.getByRole("treeitem", { name: /^monthly_sales/ }).click();
      const details = page.getByRole("complementary", { name: "Details" });
      await expect(details.getByText(/kB with its indexes/)).toBeVisible();
      await expect(details.getByText(/^Statistics made/)).toBeVisible();
      await details.getByText("Definition").click();
      await expect(details.getByText(/count\(DISTINCT o\.id\)/)).toBeVisible();
      await screenshot(page, "materialized-view");

      await page.goto(`/questions/build?connection=${connection.id}`);
      await page.getByRole("combobox", { name: "Search tables" }).fill(schema);
      await page.getByRole("option", { name: /^totals/ }).click();
      await expect(panel(page).getByText(/^totals has no data yet/)).toBeVisible();
      await expect(result(page).getByRole("heading", { name: "No data yet" })).toBeVisible();
      await screenshot(page, "materialized-view-not-filled");
      await database.client.query(`REFRESH MATERIALIZED VIEW ${schema}.totals`);
      await page.getByRole("button", { name: "Run", exact: true }).click();
      await expect(page.getByRole("gridcell", { name: "5" })).toBeVisible();
      await expect(panel(page).getByText(/^totals has no data yet/)).toBeHidden();
    } finally {
      await database.client.query(`DROP SCHEMA ${schema} CASCADE`);
    }
  });

  test("opens and repairs a question whose column disappeared", async ({ page, library, browserErrors }) => {
    // A table of this test alone, beside the sample database. Everyone may read it.
    await using database = await connect(metadata.login);
    const schema = unique("shop").replace(" ", "_");
    await database.client.query(`
      CREATE SCHEMA ${schema};
      CREATE TABLE ${schema}.visits AS SELECT n AS id, n * 2 AS pages FROM generate_series(1, 5) n;
      GRANT USAGE ON SCHEMA ${schema} TO reader; GRANT SELECT ON ${schema}.visits TO reader`);
    try {
      const connection = await library.connection();
      const name = unique("Pages");
      const definition = {
        source: { alias: "visits", schema, table: "visits" },
        columns: [{ alias: "visits", column: "pages", aggregate: "sum", label: "Pages" }],
      };
      const question = await library.built(connection, definition, { name });
      await page.goto(`/questions/${question.id}`);
      await expect(page.getByRole("gridcell", { name: "30" })).toBeVisible();
      await database.client.query(`ALTER TABLE ${schema}.visits RENAME pages TO page_count`);

      await page.reload();
      await expect(
        result(page).getByText('The column "visits.pages" does not exist, or the connection cannot read it.'),
      ).toBeVisible();
      // Nobody has to know that the tables are read again.
      await expect(
        panel(page)
          .getByRole("listitem")
          .getByText('The column "visits.pages" does not exist, or the connection cannot read it.'),
      ).toBeVisible();
      await page.getByRole("button", { name: /^Sum of pages/ }).click();
      await screenshot(page, "builder-missing-column");
      await page.getByLabel("Use another column").selectOption("page_count");
      await expect(page.getByRole("gridcell", { name: "30" })).toBeVisible();
      await page.getByRole("button", { name: "Save", exact: true }).click();
      await expect(page.getByText("Not saved")).toBeHidden();

      await database.client.query(`DROP TABLE ${schema}.visits`);
      browserErrors.expect(/status of 422/);
      const card = await library.dashboard([{ question }]);
      await page.goto(`/dashboards/${card.id}`);
      await expect(
        page.getByText(`The table "${schema}.visits" does not exist, or the connection cannot read it.`),
      ).toBeVisible();
    } finally {
      await database.client.query(`DROP SCHEMA ${schema} CASCADE`);
    }
  });
});

test.describe("on a phone", () => {
  test.use({ role: "editor", viewport: { width: 390, height: 844 }, hasTouch: true });

  test("a question can be opened and changed", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "explore" });
    const question = await library.built(connection, {
      source: { alias: "orders", schema: "public", table: "orders" },
      columns: [{ alias: "orders", column: "status" }, { aggregate: "count" }],
      sorts: [{ column: 1, descending: true }],
    });
    await page.goto(`/questions/${question.id}`);
    await expect(page.getByRole("status").filter({ hasText: /^6 rows$/ })).toBeVisible();
    await page.getByRole("button", { name: "Change", exact: true }).click();
    await add(page, "Add a filter", "status");
    await page.getByRole("checkbox", { name: "paid" }).check();
    await screenshot(page, "builder-phone");
    await page.getByRole("button", { name: "Result" }).click();
    await expect(page.getByRole("status").filter({ hasText: /^1 row$/ })).toBeVisible();
  });

  test("a comparison of months can be read and changed", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "explore" });
    const question = await library.built(connection, {
      source: { alias: "orders", schema: "public", table: "orders" },
      columns: [
        { alias: "orders", column: "ordered_at", time_bucket: "month" },
        { aggregate: "count", window_function: "change_percent" },
      ],
      sorts: [{ column: 0 }],
      fill_periods: true,
    });
    await page.goto(`/questions/${question.id}`);
    await expect(page.getByRole("status").filter({ hasText: /^24 rows$/ })).toBeVisible();
    await page.getByRole("button", { name: "Change", exact: true }).click();
    await page.getByRole("button", { name: /^ordered_at by month/ }).click();
    await expect(page.getByRole("checkbox", { name: "Show every month, even without rows" })).toBeChecked();
    await screenshot(page, "builder-phone-periods");
    await page.getByRole("button", { name: /^Number of rows, change/ }).click();
    await page.getByLabel("Show it as").selectOption("Rank, from the largest");
    await expect(page.getByText("1 is the largest. Equal values share a rank.")).toBeVisible();
    await page.getByRole("button", { name: "Result" }).click();
    await expect(page.getByRole("columnheader", { name: /^Number of rows, rank/ })).toBeVisible();
  });
});
