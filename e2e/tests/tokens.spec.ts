import type { APIRequestContext, Page } from "@playwright/test";

import { accounts, url } from "../environment.ts";
import { expect, screenshot, signedOut, test } from "../fixtures.ts";
import { unique } from "../library.ts";

// They change the settings of the whole server, which nothing else in these tests uses.
test.describe.configure({ mode: "serial" });

/** A program, which has a token and no session. */
async function program(page: Page, token: string): Promise<APIRequestContext> {
  const browser = page.context().browser();
  if (browser === null) {
    throw new Error("the page has no browser");
  }
  const context = await browser.newContext({ baseURL: url, storageState: signedOut, extraHTTPHeaders: { Authorization: `Bearer ${token}` } });
  return context.request;
}

const secretIn = async (page: Page, name: string) => page.getByRole("textbox", { name: `Token ${name}` }).inputValue();

test.beforeAll(async ({ playwright, sessionOf }) => {
  const request = await playwright.request.newContext({ baseURL: url, storageState: await sessionOf("administrator") });
  await request.put("/api/api-settings", { data: { enabled: false, mcp: false, max_days: 90 } });
  await request.dispose();
});

test.afterAll(async ({ playwright, sessionOf }) => {
  const request = await playwright.request.newContext({ baseURL: url, storageState: await sessionOf("administrator") });
  await request.put("/api/api-settings", { data: { enabled: false, mcp: false, max_days: 90 } });
  await request.dispose();
});

test.describe("as an administrator", () => {
  test.use({ role: "administrator" });

  test("allows the API, and gives a program a token of its own", async ({ page, library }) => {
    const connection = await library.connection();
    const question = await library.question(connection, "select country, count(*) as customers from customers group by country order by 2 desc, 1 limit 3", { name: unique("Countries") });
    const name = unique("Warehouse");
    await page.goto("/settings#api");
    const section = page.getByRole("region", { name: "API and MCP server" });
    await section.getByLabel("Allow access tokens").check();
    await section.getByLabel("Allow the MCP server").check();
    await section.getByRole("button", { name: "Save" }).click();
    await expect(page.getByText("Saved. Access tokens are allowed.")).toBeVisible();

    await section.getByRole("button", { name: "New service token" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name", { exact: true }).fill(name);
    await dialog.getByLabel(`Access to ${connection.name}`).selectOption("view");
    await dialog.getByRole("textbox", { name: "Your password in Plotgres" }).fill(accounts.administrator.password);
    await screenshot(page, "new-service-token");
    await dialog.getByRole("button", { name: "Create token" }).click();
    const secret = await secretIn(page, name);
    expect(secret).toMatch(/^plotgres_svc_[A-Z2-7]{52}$/);
    await dialog.getByRole("button", { name: "Done" }).click();
    await expect(section.getByRole("row", { name: new RegExp(name) })).toContainText("Never");

    const robot = await program(page, secret);
    const result = await robot.post(`/api/v1/questions/${question.id}/run`, { data: {} });
    expect(result.status()).toBe(200);
    expect(await result.json()).toMatchObject({ row_count: 3, truncated: false, columns: [{ name: "country", type: "character" }, { name: "customers", type: "bigint" }] });
    const file = await robot.post(`/api/v1/questions/${question.id}/run`, { data: {}, headers: { Accept: "text/csv" } });
    expect((await file.text()).split("\r\n")[0]).toBe("country,customers");
    expect((await robot.post(`/api/v1/connections/${connection.id}/run`, { data: { sql: "select 1" } })).status()).toBe(403);
    // An assistant that speaks the present revision of the protocol.
    const meta = { "io.modelcontextprotocol/protocolVersion": "2026-07-28", "io.modelcontextprotocol/clientCapabilities": {} };
    const answer = await robot.post("/api/mcp", {
      headers: { "MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/call", "Mcp-Name": "run_question", Accept: "application/json, text/event-stream" },
      data: { jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "run_question", arguments: { id: question.id }, _meta: meta } },
    });
    expect(await answer.json()).toMatchObject({ id: 1, result: { resultType: "complete", isError: false } });

    await page.reload();
    const row = section.getByRole("row", { name: new RegExp(name) });
    await expect(row).not.toContainText("Never");
    await screenshot(page, "api-settings");
    await page.goto("/activity/queries");
    await page.getByRole("button", { name: /select country/ }).first().click();
    await expect(page.getByRole("dialog")).toContainText(name);
    await screenshot(page, "query-of-a-token");

    await page.goto("/settings#api");
    await row.getByRole("button", { name: `Revoke the token ${name}` }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Revoke token" }).click();
    await expect(page.getByText(`The token ${name} does not work any more.`)).toBeVisible();
    expect((await robot.get("/api/v1/questions")).status()).toBe(401);
  });
});

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("makes a token with their password, and their own access", async ({ page, browserErrors, library }) => {
    browserErrors.expect(/status of 403/); // The wrong password.
    const connection = await library.connection();
    const name = unique("Script");
    await page.goto("/account");
    const section = page.getByRole("region", { name: "Access tokens" });
    await section.getByRole("button", { name: "New token" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name", { exact: true }).fill(name);
    await dialog.getByLabel("Run SQL").check();
    await dialog.getByRole("textbox", { name: "Your password in Plotgres" }).fill("not my password");
    await dialog.getByRole("button", { name: "Create token" }).click();
    await expect(dialog.getByText("The current password is wrong.")).toBeVisible();
    await screenshot(page, "new-token");
    await dialog.getByRole("textbox", { name: "Your password in Plotgres" }).fill(accounts.editor.password);
    await dialog.getByRole("button", { name: "Create token" }).click();
    const secret = await secretIn(page, name);
    await screenshot(page, "token-shown-once");
    await dialog.getByRole("button", { name: "Done" }).click();
    await expect(section.getByRole("row", { name: new RegExp(name) })).toBeVisible();
    await screenshot(page, "account-tokens");
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(section.getByRole("button", { name: "New token" })).toBeVisible();
    await screenshot(page, "account-tokens-phone");

    const script = await program(page, secret);
    const known = await (await script.get("/api/v1/connections")).json() as { connections: { id: string; access: string }[] };
    const access = known.connections.find(({ id }) => id === connection.id)?.access ?? "none";
    const run = await script.post(`/api/v1/connections/${connection.id}/run`, { data: { sql: "select count(*) from orders" } });
    expect(run.status()).toBe({ sql: 200, none: 404 }[access] ?? 403);
    // A token opens nothing but the API.
    expect((await script.get("/api/account")).status()).toBe(401);
    expect((await script.get("/api/account/tokens")).status()).toBe(401);
  });
});
