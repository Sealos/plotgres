import type { Page } from "@playwright/test";

import { metadata } from "../environment.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { unique } from "../library.ts";
import { connect } from "../sample.ts";

const phone = { width: 390, height: 844 };
const rowsOf = (page: Page, table: string) => page.getByRole("dialog", { name: `Rows of ${table}` });

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("past queries are found by their SQL, their question and their connection", async ({ page, library }) => {
    const [first, second] = [
      await library.connection({ default_access: "sql" }),
      await library.connection({ default_access: "sql" }),
    ];
    const marker = unique("found").replace(" ", "_");
    const run = async (connection: { id: string }, data: object) => {
      expect((await page.request.post(`/api/connections/${connection.id}/run`, { data })).status()).toBe(200);
    };
    const question = await library.question(first, `select count(*) as ${marker} from customers`, {
      name: unique("Customers per year"),
    });
    await run(first, { sql: `select status, count(*) as ${marker} from orders group by status` });
    await run(second, { sql: `select kind, count(*) as ${marker} from events group by kind` });
    // The editor runs its text, and the history knows of which question it is.
    await page.goto(`/questions/${question.id}`);
    await expect(page.getByText(/^1 row in/)).toBeVisible();

    await page.getByRole("button", { name: "Recent queries", exact: true }).click();
    const dialog = page.getByRole("dialog", { name: "Your recent queries" });
    const search = dialog.getByRole("searchbox", { name: "Search SQL and questions" });
    // With the web app from Vite, React starts everything twice, and the first query is cancelled.
    const found = dialog.getByRole("list", { name: "Queries" }).getByRole("listitem").filter({ hasText: "Succeeded" });
    await expect(search).toBeFocused();
    await search.fill(marker.toUpperCase());
    await expect(found).toHaveCount(3);
    await screenshot(page, "history-search");
    await search.fill(`${marker} status`);
    await expect(found).toHaveCount(1);
    await expect(found).toContainText("from orders group by status");
    await search.fill(question.name);
    await expect(found).toHaveCount(1);
    await expect(found).toContainText(question.name);
    await search.fill(marker);
    await dialog.getByLabel("Connection").selectOption(second.name);
    await expect(found).toHaveCount(1);
    await expect(found).toContainText("from events");
    await page.setViewportSize(phone);
    await screenshot(page, "history-search-phone");
    await search.fill("nobody wrote this");
    await expect(dialog.getByRole("heading", { name: "Nothing found" })).toBeVisible();
    await screenshot(page, "history-search-nothing-phone");
    await page.setViewportSize({ width: 1280, height: 720 });

    await search.fill(marker);
    await found.getByRole("button").click();
    await expect(dialog).toBeHidden();
    await expect(page.getByRole("textbox", { name: /^SQL of/ })).toContainText("from events");
  });

  test("the rows of a table are there without writing SQL", async ({ page, library }) => {
    // Without the access to write SQL there is still the page of the connection.
    const connection = await library.connection({ default_access: "explore" });
    await page.goto(`/connections/${connection.id}`);
    const tree = page.getByRole("tree");
    const search = page.getByRole("searchbox", { name: "Search tables and columns" });
    await search.fill("Kundenw");
    await tree.getByRole("treeitem", { name: /^Kundenwünsche 2025/ }).click();
    await page.getByRole("button", { name: "Preview" }).click();
    const quoted = rowsOf(page, "Kundenwünsche 2025");
    await expect(quoted.getByRole("gridcell").first()).toBeVisible();
    await screenshot(page, "preview-connection");
    await page.keyboard.press("Escape");
    await expect(quoted).toBeHidden();
    await expect(page.getByRole("button", { name: "Preview" })).toBeFocused();

    await search.fill("");
    // The list follows a moment later, and a letter finds only what is in it.
    const events = tree.getByRole("treeitem", { name: /^events/ });
    await expect(events).toBeVisible();
    // Only with the keyboard.
    await tree.focus();
    await page.keyboard.press("e");
    await expect(events).toHaveAttribute("aria-selected", "true");
    await page.keyboard.press("Tab");
    await expect(page.getByRole("button", { name: "Preview" })).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(
      rowsOf(page, "events").getByText("100 rows of this table in public, in no particular order."),
    ).toBeVisible();
    await page.keyboard.press("Escape");

    await page.setViewportSize(phone);
    await tree.getByRole("treeitem", { name: /^orders/ }).click();
    await page.getByRole("button", { name: "Preview" }).click();
    await expect(rowsOf(page, "orders").getByRole("gridcell").first()).toBeVisible();
    await screenshot(page, "preview-phone");
  });

  test("a preview beside the editor leaves the SQL alone, and stops when it is closed", async ({ page, library }) => {
    await using database = await connect(metadata.login);
    const schema = unique("shop").replace(" ", "_");
    await database.client.query(`
      CREATE SCHEMA ${schema};
      CREATE VIEW ${schema}.slow AS SELECT pg_sleep(60)::text AS waited;
      CREATE MATERIALIZED VIEW ${schema}.kept AS SELECT 1 AS n WITH NO DATA;
      GRANT USAGE ON SCHEMA ${schema} TO reader; GRANT SELECT ON ALL TABLES IN SCHEMA ${schema} TO reader`);
    try {
      const connection = await library.connection({ default_access: "sql" });
      const question = await library.question(connection, "select 7 as seven");
      await page.goto(`/questions/${question.id}`);
      await expect(page.getByText(/^1 row in/)).toBeVisible();
      const tree = page.getByRole("tree");
      const preview = async (inSchema: string, table: string) => {
        await page.getByRole("searchbox", { name: "Search tables and columns" }).fill(`${inSchema}.${table}`);
        await tree.getByRole("treeitem", { name: new RegExp(`^${table}\\b`) }).click();
        await page.getByRole("button", { name: "Preview" }).click();
      };
      await preview("public", "orders");
      await expect(rowsOf(page, "orders").getByRole("gridcell").first()).toBeVisible();
      await screenshot(page, "preview-editor");
      await page.keyboard.press("Escape");

      await preview(schema, "kept");
      await expect(page.getByRole("heading", { name: "This view has no data yet" })).toBeVisible();
      await screenshot(page, "preview-unfilled");
      await page.keyboard.press("Escape");

      const active = async () =>
        (
          await database.client.query(
            "SELECT FROM pg_stat_activity WHERE state = 'active' AND pid <> pg_backend_pid() AND query LIKE $1",
            [`%${schema}%`],
          )
        ).rowCount;
      await preview(schema, "slow");
      await expect.poll(active).toBe(1);
      await page.getByRole("dialog").getByRole("button", { name: "Close" }).click();
      await expect.poll(active).toBe(0);
      await expect(page.getByRole("textbox", { name: /^SQL of/ })).toHaveText(/select 7 as seven/);
      await expect(page.getByText("Not saved")).toHaveCount(0);
    } finally {
      await database.client.query(`DROP SCHEMA ${schema} CASCADE`);
    }
  });
});

test.describe("as a viewer", () => {
  test.use({ role: "viewer" });

  test("there are no rows of tables", async ({ page, library, browserErrors }) => {
    browserErrors.expect(/status of 403/);
    const connection = await library.connection({ default_access: "sql" });
    await page.goto(`/connections/${connection.id}`);
    await expect(page.getByText("To see its tables, you need more access.")).toBeVisible();
    expect(
      (
        await page.request.post(`/api/connections/${connection.id}/preview`, {
          data: { schema: "public", table: "orders" },
        })
      ).status(),
    ).toBe(403);
  });
});
