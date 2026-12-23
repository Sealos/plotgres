import { execFile } from "node:child_process";
import { readFile } from "node:fs/promises";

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
  await request.put("/api/api-settings", { data: { enabled: false, mcp: false, max_days: 90, sign_in_days: 30 } });
  await request.dispose();
});

test.afterAll(async ({ playwright, sessionOf }) => {
  const request = await playwright.request.newContext({ baseURL: url, storageState: await sessionOf("administrator") });
  await request.put("/api/api-settings", { data: { enabled: false, mcp: false, max_days: 90, sign_in_days: 30 } });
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

/** Runs a program as someone who copied it from the guide. */
function runExample(command: string, args: readonly string[], cwd: string, env: Record<string, string>): Promise<{ code: number; stdout: string; stderr: string }> {
  return new Promise((resolve) => {
    execFile(command, args, { cwd, env: { ...process.env, ...env }, timeout: 60_000 }, (error, stdout, stderr) => {
      resolve({ code: error === null ? 0 : typeof error.code === "number" ? error.code : -1, stdout, stderr });
    });
  });
}

test.describe("the examples of the guide", () => {
  test.use({ role: "administrator" });

  test("work as they stand there", async ({ playwright, library }, testInfo) => {
    await library.send("PUT", "/api/api-settings", { enabled: true, mcp: true });
    const connection = await library.connection({ default_access: "none" });
    const person = await library.user("editor");
    await library.grant(connection, person, "sql");
    const revenue = `select date_trunc('month', ordered_at)::date as month, count(*)::numeric as revenue from orders where ordered_at >= {{since}} group by 1 order by 1`;
    const question = await library.question(connection, revenue, {
      name: unique("Sales"),
      parameters: [{ name: "since", label: "", type: "date", default_value: "2020-01-01", required: true }],
    });
    const request = await playwright.request.newContext({ baseURL: url, storageState: signedOut });
    expect((await request.post("/api/session", { data: { email: person.email, password: person.password } })).status()).toBe(200);
    const made = await request.post("/api/account/tokens", {
      data: { name: "Guide", scopes: ["library:read", "sql:run"], expires_in_days: 1, password: person.password },
    });
    const { secret } = await made.json() as { secret: string };
    await request.dispose();

    // Only what stands for something of the reader is replaced, and all of it has to be there.
    const guide = await readFile(new URL("../../docs/public-api.md", import.meta.url), "utf8");
    const placeholders = { "https://plotgres.example.com": url, "plotgres_pat_...": secret, "9d2b1c1e-5a57-4b0f-8a3e-0f1f6d3c2b1a": question.id };
    const examples = [...guide.matchAll(/^```(\w+)\n(.*?)^```$/gms)].map(([, language = "", code = ""]) => {
      let text = code;
      for (const [placeholder, value] of Object.entries(placeholders)) {
        text = text.replaceAll(placeholder, value);
      }
      return { language, code: text };
    });
    for (const placeholder of Object.keys(placeholders)) {
      expect(guide).toContain(placeholder);
    }
    const of = (wanted: string) => examples.filter(({ language }) => language === wanted).map(({ code }) => code);
    const [find, run, file, ...others] = of("sh");
    const [program, ...otherPrograms] = of("python");
    const [document, settings, ...otherDocuments] = of("json");
    // A new example has to be tried here too.
    expect([find, run, file, program, document, settings].every((example) => example !== undefined)).toBe(true);
    expect([...others, ...otherPrograms, ...otherDocuments]).toEqual([]);
    expect(new Set(examples.map(({ language }) => language))).toEqual(new Set(["sh", "json", "python"]));

    const cwd = testInfo.outputPath();
    const environment = { PLOTGRES: url, TOKEN: secret };
    const inShell = (code = "", env: Record<string, string> = environment) => runExample("bash", ["-euo", "pipefail", "-c", code], cwd, env);

    // The first one sets the variables for the others.
    const found = await inShell(find, {});
    expect(found.code, found.stderr).toBe(0);
    expect((JSON.parse(found.stdout) as { questions: { id: string }[] }).questions.map(({ id }) => id)).toContain(question.id);

    const answer = await inShell(run);
    expect(answer.code, answer.stdout + answer.stderr).toBe(0);
    const result = JSON.parse(answer.stdout) as Record<string, unknown> & { rows: unknown[]; columns: unknown };
    const shown = JSON.parse(document ?? "") as typeof result;
    expect(Object.keys(result)).toEqual(Object.keys(shown));
    expect(result.columns).toEqual(shown.columns);
    expect(result.rows.length).toBe(result.row_count);

    const download = await inShell(file);
    expect(download.code, download.stderr).toBe(0);
    expect((await readFile(testInfo.outputPath("sales.csv"), "utf8")).split("\r\n")[0]).toBe("month,revenue");

    const script = await runExample("python3", ["-c", program ?? ""], cwd, environment);
    expect(script.code, script.stderr).toBe(0);
    expect(script.stdout).toMatch(/^\{'status': '\w+', 'count': '\d+'\}$/m);

    // The guide promises that neither takes a part of a result for all of it.
    const broken = await library.question(connection, "select repeat('x', 9000), 1 / (500 - n) from generate_series(1, 1000) n");
    for (const example of [run, file]) {
      const cut = await inShell(example?.replaceAll(question.id, broken.id).replace(/'\{"values": .*\}\}'/, "'{}'"));
      expect(cut.code, "curl takes a part of a result for all of it").not.toBe(0);
    }

    // The settings for an AI application lead to the server.
    const { mcpServers } = JSON.parse(settings ?? "") as { mcpServers: { plotgres: { url: string; headers: Record<string, string> } } };
    const context = await playwright.request.newContext({ storageState: signedOut });
    const tools = await context.post(mcpServers.plotgres.url, { headers: mcpServers.plotgres.headers, data: { jsonrpc: "2.0", id: 1, method: "tools/list" } });
    expect(((await tools.json()) as { result: { tools: { name: string }[] } }).result.tools.map(({ name }) => name)).toEqual(["search", "get_question", "get_dashboard", "run_question", "list_connections", "run_sql"]);
    await context.dispose();
  });
});
