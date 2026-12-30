import type { Page } from "@playwright/test";

import { expect, screenshot, test } from "../fixtures.ts";
import { type Library, unique } from "../library.ts";

const phone = { width: 390, height: 844 };
const desktop = { width: 1280, height: 720 };
const orders = { alias: "orders", schema: "public", table: "orders" };

/** The orders of each month, with the oldest first, as the builder sorts them. */
const perMonth = async (library: Library, connection: { id: string; name: string }) =>
  library.built(
    connection,
    {
      source: orders,
      columns: [{ alias: "orders", column: "ordered_at", time_bucket: "month" }, { aggregate: "count" }],
      sorts: [{ column: 0 }],
    },
    { name: unique("Orders per month") },
  );

async function onPhone(page: Page, name: string) {
  await page.setViewportSize(phone);
  await screenshot(page, name);
  await page.setViewportSize(desktop);
}

test.describe("as an administrator", () => {
  test.use({ role: "administrator" });

  test("an alert on a time series reads the latest month, and says which one", async ({ page, library }) => {
    const question = await perMonth(library, await library.connection());
    await page.goto(`/questions/${question.id}`);
    // What the builder made has words that people read.
    await expect(page.getByRole("columnheader", { name: /^Month of ordered at/ })).toBeVisible();
    await expect(page.getByRole("gridcell", { name: "Jul 2024" })).toBeVisible();
    await screenshot(page, "clear-readable-table");
    await page.getByRole("button", { name: "More for this question" }).click();
    await page.getByRole("menuitem", { name: "Alerts" }).click();
    await page.getByRole("button", { name: "New alert" }).click();
    const dialog = page.getByRole("dialog", { name: "Alerts" });
    await dialog.getByLabel("Name", { exact: true }).fill("Few orders");
    await expect(dialog.getByLabel("Row", { exact: true })).toHaveValue("ordered_at_month");
    await dialog.getByLabel("Alert when").selectOption("below");
    await dialog.getByLabel("Lower limit").fill("1000000");
    await dialog.getByRole("button", { name: "Try it" }).click();
    await expect(dialog.getByText(/The condition is met now\. Number of rows: \d+ on Jun 2026\./)).toBeVisible();
    await screenshot(page, "clear-alert-latest");
    await dialog.getByLabel("Row", { exact: true }).selectOption("");
    await dialog.getByRole("button", { name: "Try it" }).click();
    await expect(dialog.getByText("The first row is the oldest one by Month of ordered at.")).toBeVisible();
    await screenshot(page, "clear-alert-oldest");
    await onPhone(page, "clear-alert-oldest-phone");
    await dialog.getByRole("button", { name: "Use the latest row" }).click();
    await dialog.getByRole("button", { name: "Save alert" }).click();
    await expect(page.getByRole("table", { name: "Alerts" })).toContainText(
      "Number of rows is below 1000000 in the latest row by Month of ordered at",
    );
  });

  test("a chart names the month that is not over, and rows that share a point", async ({ page, library }) => {
    const connection = await library.connection();
    const line = { type: "line", show_legend: true, x_column: "month", series: [{ column: "sales" }] };
    const months =
      "generate_series(date_trunc('month', now()) - interval '5 months', date_trunc('month', now()), interval '1 month')";
    const running = await library.question(
      connection,
      `select month, 100 + 20 * extract(month from month)::int as sales from ${months} month`,
      { visualization: line },
    );
    await page.goto(`/questions/${running.id}`);
    await expect(page.getByText(/^so far in .*, which is not over yet\./)).toBeVisible();
    await screenshot(page, "clear-unfinished-month");

    const mixed = await library.question(
      connection,
      `select month, country, length(country) * 10 as sales from ${months} month, unnest(array['Italy', 'France', 'Germany']) country order by 1`,
      { visualization: line },
    );
    await page.goto(`/questions/${mixed.id}`);
    await expect(page.getByText(/^Several rows have the same month: 3 rows for/)).toBeVisible();
    await screenshot(page, "clear-shared-points");
    await onPhone(page, "clear-shared-points-phone");
    await page.getByRole("button", { name: "Group by country" }).click();
    await expect(page.getByText(/^Several rows have the same month/)).toBeHidden();
    await expect(page.getByRole("list", { name: "Series" })).toContainText("Germany");

    const names = await library.question(
      connection,
      "select 'Two ceramic mugs with a saucer, handmade in Italy, no. ' || n as product, n as sales from generate_series(1, 5) n",
      { visualization: { type: "bar", x_column: "product", series: [{ column: "sales" }] } },
    );
    await page.setViewportSize(phone);
    await page.goto(`/questions/${names.id}`);
    const cut = page.getByRole("button", { name: "Two ceramic mugs with a saucer, handmade in Italy, no. 3" });
    await cut.click();
    await expect(
      page.getByRole("tooltip", { includeHidden: true }).filter({ hasText: "handmade in Italy, no. 3" }),
    ).toBeVisible();
    await screenshot(page, "clear-long-names-phone");
  });

  test("cards say if a limit can have left out rows, and warn only if nobody chose which", async ({
    page,
    library,
  }) => {
    const connection = await library.connection();
    const drawn = { visualization: { type: "bar", x_column: "country", series: [{ column: "n" }] } };
    const top = await library.question(
      connection,
      "select country, count(*) as n from customers group by 1 order by 2 desc limit 3",
      drawn,
    );
    const any = await library.question(
      connection,
      "select country, count(*) as n from customers group by 1 limit 3",
      drawn,
    );
    const all = await library.question(
      connection,
      "select country, count(*) as n from customers group by 1 order by 2 desc limit 1000",
      drawn,
    );
    const one = await library.question(connection, "select id as some_order from orders limit 1");
    const count = await library.question(connection, "select count(*) as orders from orders limit 1");
    const dashboard = await library.dashboard([
      { question: top },
      { question: any, x: 6 },
      { question: all, y: 4 },
      { question: one, x: 6, y: 4, width: 3 },
      { question: count, x: 9, y: 4, width: 3 },
    ]);
    await page.goto(`/dashboards/${dashboard.id}`);
    const card = (name: string) => page.getByRole("region", { name, exact: true });
    await expect(card(top.name).getByText("Drawn from 3 rows. A limit can have left out others.")).toBeVisible();
    await expect(
      card(any.name).getByText("Drawn from 3 unsorted rows. A limit can have left out others"),
    ).toBeVisible();
    await expect(card(all.name).getByRole("button", { name: "Show as table" })).toBeVisible();
    await expect(card(all.name).getByText(/A limit can have/)).toBeHidden();
    await expect(
      card(one.name).getByText("The database chose this row. A limit can have left out others"),
    ).toBeVisible();
    await expect(card(count.name).getByRole("definition")).toHaveText(/^[\d,]+$/);
    await expect(card(count.name).getByText(/A limit can have/)).toBeHidden();
    await screenshot(page, "clear-limited-cards");
    await onPhone(page, "clear-limited-cards-phone");
  });

  test("a table is sorted by its heading, and a parameter without a value is explained", async ({ page, library }) => {
    const connection = await library.connection({ row_limit: 3 });
    const list = await library.built(connection, {
      source: orders,
      columns: [
        { alias: "orders", column: "id" },
        { alias: "orders", column: "status" },
      ],
      sorts: [{ column: 0 }],
    });
    await page.goto(`/questions/${list.id}`);
    const id = page.getByRole("columnheader", { name: /^id/ });
    await id.click();
    await page.getByRole("columnheader", { name: /id/ }).first().click();
    await expect(page.getByText("Only these rows are sorted, more exist")).toBeVisible();
    await screenshot(page, "clear-sorted-part");
    await expect(page.getByText("Not saved")).toBeHidden();
    await page.getByRole("button", { name: "Sort all rows in the database" }).click();
    await expect(page.getByRole("dialog", { name: "Other rows can come" })).toBeVisible();
    await screenshot(page, "clear-other-rows");
    await page.getByRole("button", { name: "Sort in the question" }).click();
    await expect(page.getByRole("gridcell", { name: "3", exact: true })).toBeHidden();
    await expect(page.getByText("Not saved")).toBeVisible();

    const since = { name: "since", label: "Since", type: "date", default_value: null, required: false };
    const empty = await library.question(connection, "select id from orders where ordered_at >= {{since}}", {
      parameters: [since],
    });
    await page.goto(`/questions/${empty.id}`);
    await expect(page.getByText(/^“Since” has no value, so it is NULL/)).toBeVisible();
    await screenshot(page, "clear-missing-value");
  });

  test("a filter that loses its value keeps the rows, and the result says so", async ({ page, library }) => {
    const connection = await library.connection();
    const paid = await library.built(connection, {
      source: orders,
      columns: [
        { alias: "orders", column: "id" },
        { alias: "orders", column: "status" },
      ],
      filters: [{ alias: "orders", column: "id", operator: "less", operands: ["4"] }],
      sorts: [{ column: 0 }],
    });
    await page.goto(`/questions/${paid.id}`);
    await expect(page.getByText(/^3 rows in/)).toBeVisible();
    await page.getByRole("button", { name: /^id is less than 4/ }).click();
    await page.getByLabel("Value", { exact: true }).fill("");
    const note = page.getByRole("note");
    await expect(note).toContainText("Not applied: the filter on id, which needs a value. These rows are from before.");
    await expect(page.getByText("Rows of an earlier query")).toBeVisible();
    await expect(page.getByText(/^3 rows in/)).toBeVisible();
    await screenshot(page, "clear-unfinished-filter");
    // A phone shows the answer without the panel.
    await page.setViewportSize(phone);
    await expect(page.getByRole("button", { name: "Change", exact: true })).toBeVisible();
    await expect(note).toBeInViewport();
    await screenshot(page, "clear-unfinished-filter-phone");
    await note.getByRole("button", { name: "Go to the filter" }).click();
    await expect(page.getByLabel("Value", { exact: true })).toBeFocused();
    await page.setViewportSize(desktop);
    await page.getByRole("button", { name: "Export as CSV" }).click();
    await expect(
      page.getByText("Enter a value for the filter on id, or remove it. Then you can export the rows.").first(),
    ).toBeVisible();
    await page.getByLabel("Value", { exact: true }).fill("3");
    await expect(page.getByText(/^2 rows in/)).toBeVisible();
    await expect(note).toBeHidden();
  });

  test("a question goes on a dashboard, and who will not see it gets access there", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "none" });
    const question = await perMonth(library, connection);
    const name = unique("Weekly");
    await page.goto(`/questions/${question.id}`);
    await page.getByRole("button", { name: "Add to dashboard" }).click();
    const dialog = page.getByRole("dialog", { name: "Add to a dashboard" });
    await dialog.getByLabel("New dashboard", { exact: true }).check();
    await dialog.getByLabel("Name of the new dashboard").fill(name);
    await screenshot(page, "clear-add-to-dashboard");
    await dialog.getByRole("button", { name: "Add", exact: true }).click();
    await dialog.getByRole("link", { name: "Open the dashboard" }).click();
    await expect(page.getByRole("region", { name: question.name })).toBeVisible();
    await page.getByRole("button", { name: "Share", exact: true }).click();
    const blind = page.getByRole("list", { name: "Who cannot see all cards" });
    await expect(blind).toContainText(
      `no access to ${connection.name}, so they do not see the data of ${question.name}`,
    );
    await screenshot(page, "clear-share-audience");
    await onPhone(page, "clear-share-audience-phone");
    const give = blind.getByRole("button", { name: `access to ${connection.name}` });
    const before = await give.count();
    await give.first().click();
    // Other tests add people meanwhile, but somebody can see it now.
    await expect(page.getByText(`can see the data of ${connection.name} now.`).first()).toBeVisible();
    expect(before).toBeGreaterThan(0);
    await page.getByRole("button", { name: "Close", exact: true }).click();

    await page.goto("/users");
    await page.getByRole("button", { name: "Add user" }).click();
    const adding = page.getByRole("dialog", { name: "Add a user" });
    await expect(adding.getByLabel(connection.name)).toHaveValue("none");
    await expect(adding.getByText(/^They will not see the data of/)).toContainText(connection.name);
    await screenshot(page, "clear-add-user");
  });

  test("the navigation has words, which a person can hide", async ({ page }) => {
    await page.goto("/questions");
    await expect(page.getByRole("navigation", { name: "Main" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Collapse sidebar" })).toBeHidden(); // The page needs the room.
    await page.setViewportSize({ width: 1440, height: 900 });
    await expect(page.getByRole("button", { name: "Collapse sidebar" })).toBeVisible();
    await screenshot(page, "clear-navigation-words");
    await page.getByRole("button", { name: "Collapse sidebar" }).click();
    await page.reload();
    await expect(page.getByRole("button", { name: "Expand sidebar" })).toBeVisible();
    await screenshot(page, "clear-navigation-icons");
  });
});

test.describe("as a viewer", () => {
  test.use({ role: "viewer" });

  test("a card without access says whom to ask, and not what it hides", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "none" });
    const question = await perMonth(library, connection);
    const dashboard = await library.dashboard([{ question }]);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(
      page.getByText(/You do not have access to the data of this card\. .*Ada Admin.* can give it to you\./),
    ).toBeVisible();
    await expect(page.getByText(question.name)).toHaveCount(0);
    await expect(page.getByText(connection.name)).toHaveCount(0);
    await onPhone(page, "clear-no-access-phone");
  });
});
