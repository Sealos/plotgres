import { randomInt } from "node:crypto";

import type { Page } from "@playwright/test";

import { accounts, url } from "../environment.ts";
import { expect, screenshot, signedOut, signIn, test } from "../fixtures.ts";
import { unique } from "../library.ts";

test.use({ role: "administrator" });

const openTab = async (page: Page, name: string) => {
  await page.getByRole("tab", { name }).click();
  await expect(page.getByRole("tabpanel", { name })).toBeVisible();
};
const choosePerson = (page: Page, { name, email }: { name: string; email: string }) =>
  page.getByLabel("Person").selectOption({ label: `${name} (${email})` });

test("an administrator finds a running query and cancels it", async ({ page, library, playwright }) => {
  const connection = await library.connection();
  const person = await library.user("editor");
  await library.grant(connection, person, "sql");
  const request = await playwright.request.newContext({ baseURL: url, storageState: signedOut });
  await signIn(request, person);
  // Its answer arrives only once it is cancelled.
  const answer = request.post(`/api/connections/${connection.id}/run`, {
    data: { sql: "select id, pg_sleep(50) from orders" },
  });

  await page.goto("/");
  await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Activity" }).click();
  const row = page.getByRole("table", { name: "Running queries" }).getByRole("row", { name: person.name });
  await expect(row).toContainText("select id, pg_sleep(50) from orders", { timeout: 15_000 });
  await screenshot(page, "running-queries");
  await row.getByRole("button", { name: `Cancel the query of ${person.name}` }).click();
  await expect(page.getByText(`The query of ${person.name} is being cancelled.`).first()).toBeVisible();
  expect(await (await answer).text()).toContain("query_canceled");
  await expect(row).toBeHidden({ timeout: 15_000 });
  await request.dispose();

  await openTab(page, "Queries");
  await choosePerson(page, person);
  await expect(page.getByRole("table", { name: "Queries" }).getByRole("row", { name: person.name })).toContainText(
    "Cancelled",
  );
});

test("the history of everybody can be filtered, and shows the slowest first", async ({ page, library }) => {
  const connection = await library.connection();
  const other = await library.connection();
  const run = async (sql: string, on = connection) => {
    // An export, because it answers with a status if the query fails.
    const response = await page.request.post(`/api/connections/${on.id}/export`, { data: { sql } });
    expect(response.status()).toBe(200);
  };
  await run("select count(*) as quick from products");
  await run("select 'slow', pg_sleep(0.6)");
  await run("select status, count(*) from orders group by status order by 2 desc");
  await run("select 'elsewhere'", other);

  await page.goto("/activity/queries");
  const rows = page.getByRole("table", { name: "Queries" }).getByRole("row");
  await page.getByLabel("Connection").selectOption({ label: connection.name });
  await expect(rows).toHaveCount(4);
  await expect(rows.nth(3)).toContainText("quick");
  await page.getByLabel("Order").selectOption({ label: "Slowest first" });
  await expect(rows.nth(1)).toContainText("slow");
  // The choice is part of the address.
  await page.reload();
  await expect(rows.nth(1)).toContainText("slow");
  await expect(rows).toHaveCount(4);
  await page.getByLabel("Status").selectOption({ label: "Interrupted" });
  await expect(page.getByRole("heading", { name: "Nothing found" })).toBeVisible();
  await page.getByLabel("Status").selectOption({ label: "Every status" });
  await expect(rows).toHaveCount(4);
  await screenshot(page, "queries");

  await rows.nth(1).getByRole("button").click();
  const dialog = page.getByRole("dialog", { name: "Query" });
  await expect(dialog.getByRole("region", { name: "SQL" })).toHaveText("select 'slow', pg_sleep(0.6)");
  await expect(dialog).toContainText(accounts.administrator.name);
  await screenshot(page, "query-details");
  await page.keyboard.press("Escape");
  await expect(rows.nth(1).getByRole("button")).toBeFocused();
});

test("the audit log says who did what, and from where", async ({ page, library, playwright }) => {
  const connection = await library.connection({ default_access: "none" });
  const person = await library.user("viewer");
  await library.grant(connection, person, "view");
  await library.grant(connection, person, "sql");
  await library.send("PATCH", `/api/users/${person.id}`, { role: "editor" });
  // Failed attempts count for an address, so each run has its own.
  const address = `198.18.${String(randomInt(256))}.${String(randomInt(256))}`;
  const request = await playwright.request.newContext({
    baseURL: url,
    storageState: signedOut,
    extraHTTPHeaders: { "X-Forwarded-For": address },
  });
  const failed = await request.post("/api/session", { data: { email: person.email, password: "not the password" } });
  expect(failed.status()).toBe(401);
  await signIn(request, person);
  const question = await library.question(connection, "select id, name from products order by id", {
    name: unique("Products"),
  });
  expect((await request.post(`/api/questions/${question.id}/export`, { data: {} })).status()).toBe(200);
  expect((await request.delete(`/api/questions/${question.id}`, { data: {} })).status()).toBe(204);
  await request.dispose();

  await page.goto("/activity");
  await openTab(page, "Audit log");
  await choosePerson(page, person);
  const rows = page.getByRole("table", { name: "Audit log" }).getByRole("row");
  await expect(rows).toHaveCount(9);
  await expect(rows.nth(1)).toContainText(`Moved the question ${question.name} to the archive`);
  await expect(rows.nth(2)).toContainText(`Started an export of ${question.name} from ${connection.name}`);
  await expect(rows.nth(3)).toContainText("Signed in");
  await expect(rows.nth(3)).toContainText(address);
  await expect(rows.nth(4)).toContainText(`Failed sign-in as ${person.name}`);
  await expect(rows.nth(4)).toContainText("Not signed in");
  await expect(rows.nth(5)).toContainText("Role: from Viewer to Editor");
  await expect(rows.nth(6)).toContainText("Access: from View to SQL");
  await expect(rows.nth(8)).toContainText(`Added the user ${person.name}`);
  await expect(rows.nth(8)).toContainText(accounts.administrator.name);
  await screenshot(page, "audit-log");

  await page.getByLabel("What").selectOption({ label: "Access" });
  await expect(rows).toHaveCount(3);
  await page.getByLabel("From").fill("2040-01-01");
  await expect(page.getByRole("heading", { name: "Nothing found" })).toBeVisible();
  await page.getByLabel("From").fill("2020-01-01");
  await expect(rows).toHaveCount(3);
});

test("on a phone everything fits, and nothing is left out", async ({ page, library }) => {
  await page.setViewportSize({ width: 375, height: 740 });
  const connection = await library.connection();
  const sql = `select '${"long".repeat(60)}'`;
  expect((await page.request.post(`/api/connections/${connection.id}/export`, { data: { sql } })).status()).toBe(200);
  for (const [section, table] of [
    ["queries", "Queries"],
    ["audit", "Audit log"],
  ] as const) {
    await page.goto(`/activity/${section}`);
    await expect(page.getByRole("table", { name: table }).getByRole("row").nth(1)).toBeVisible();
    await expect(page.getByRole("table", { name: table })).toContainText(accounts.administrator.name);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375);
    await screenshot(page, `${section}-phone`);
  }
});

test.describe("everyone else", () => {
  test.use({ role: "editor" });

  test("does not see what others do", async ({ page, browserErrors }) => {
    browserErrors.expect(/status of 403/);
    await page.goto("/activity");
    await expect(page.getByRole("heading", { name: "Page not found" })).toBeVisible();
    await expect(page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Activity" })).toHaveCount(0);
    for (const path of ["/api/audit-events", "/api/executions/all"]) {
      expect((await page.request.get(path)).status()).toBe(403);
    }
  });
});
