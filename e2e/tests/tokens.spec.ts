import { execFile } from "node:child_process";
import { readFile } from "node:fs/promises";

import type { APIRequestContext, Page } from "@playwright/test";

import { expectAccessible } from "../accessibility.ts";
import { startApplication } from "../application.ts";
import { accounts, url } from "../environment.ts";
import { expect, screenshot, signedOut, test } from "../fixtures.ts";
import { listed, unique } from "../library.ts";

// They change the settings of the whole server, which nothing else in these tests uses.
test.describe.configure({ mode: "serial" });

/** A program, which has a token and no session. */
async function program(page: Page, token: string): Promise<APIRequestContext> {
  const browser = page.context().browser();
  if (browser === null) {
    throw new Error("the page has no browser");
  }
  const context = await browser.newContext({
    baseURL: url,
    storageState: signedOut,
    extraHTTPHeaders: { Authorization: `Bearer ${token}` },
  });
  return context.request;
}

const secretIn = async (page: Page, name: string) => page.getByRole("textbox", { name: `Token ${name}` }).inputValue();

test.beforeAll(async ({ playwright, sessionOf }) => {
  const request = await playwright.request.newContext({ baseURL: url, storageState: await sessionOf("administrator") });
  await request.put("/api/api-settings", {
    data: { enabled: false, mcp: false, max_days: 90, sign_in_days: 30, application_hosts: [] },
  });
  await request.dispose();
});

test.afterAll(async ({ playwright, sessionOf }) => {
  const request = await playwright.request.newContext({ baseURL: url, storageState: await sessionOf("administrator") });
  await request.put("/api/api-settings", {
    data: { enabled: false, mcp: false, max_days: 90, sign_in_days: 30, application_hosts: [] },
  });
  await request.dispose();
});

test.describe("as an administrator", () => {
  test.use({ role: "administrator" });

  test("allows the API, and gives a program a token of its own", async ({ page, library }) => {
    const connection = await library.connection();
    const question = await library.question(
      connection,
      "/* for a program */ select country, count(*) as customers from customers group by country order by 2 desc, 1 limit 3",
      { name: unique("Countries") },
    );
    const name = unique("Warehouse");
    await page.goto("/settings#api");
    const section = page.getByRole("region", { name: "API and MCP server" });
    await section.getByLabel("Allow access tokens").check();
    await section.getByLabel("Allow the MCP server").check();
    await section.getByRole("button", { name: "Save" }).click();
    await expect(page.getByText("Saved. Access tokens are allowed.").first()).toBeVisible();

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
    expect(await result.json()).toMatchObject({
      row_count: 3,
      truncated: false,
      columns: [
        { name: "country", type: "character" },
        { name: "customers", type: "bigint" },
      ],
    });
    const file = await robot.post(`/api/v1/questions/${question.id}/run`, {
      data: {},
      headers: { Accept: "text/csv" },
    });
    expect((await file.text()).split("\r\n")[0]).toBe("country,customers");
    expect((await robot.post(`/api/v1/connections/${connection.id}/run`, { data: { sql: "select 1" } })).status()).toBe(
      403,
    );
    // An assistant that speaks the present revision of the protocol.
    const meta = {
      "io.modelcontextprotocol/protocolVersion": "2026-07-28",
      "io.modelcontextprotocol/clientCapabilities": {},
    };
    const answer = await robot.post("/api/mcp", {
      headers: {
        "MCP-Protocol-Version": "2026-07-28",
        "Mcp-Method": "tools/call",
        "Mcp-Name": "run_question",
        Accept: "application/json, text/event-stream",
      },
      data: {
        jsonrpc: "2.0",
        id: 1,
        method: "tools/call",
        params: { name: "run_question", arguments: { id: question.id }, _meta: meta },
      },
    });
    expect(await answer.json()).toMatchObject({ id: 1, result: { resultType: "complete", isError: false } });

    await page.reload();
    const row = section.getByRole("row", { name: new RegExp(name) });
    await expect(row).not.toContainText("Never");
    await screenshot(page, "api-settings");
    await page.goto("/activity/queries");
    await page
      .getByRole("button", { name: /for a program/ })
      .first()
      .click();
    await expect(page.getByRole("dialog")).toContainText(name);
    await screenshot(page, "query-of-a-token");

    await page.goto("/settings#api");
    await row.getByRole("button", { name: `Revoke the token ${name}` }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Revoke token" }).click();
    await expect(page.getByText(`The token ${name} does not work any more.`).first()).toBeVisible();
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
    const known = (await (await script.get("/api/v1/connections")).json()) as {
      connections: { id: string; access: string }[];
    };
    const access = known.connections.find(({ id }) => id === connection.id)?.access ?? "none";
    const run = await script.post(`/api/v1/connections/${connection.id}/run`, {
      data: { sql: "select count(*) from orders" },
    });
    expect(run.status()).toBe({ sql: 200, none: 404 }[access] ?? 403);
    // A token opens nothing but the API.
    expect((await script.get("/api/account")).status()).toBe(401);
    expect((await script.get("/api/account/tokens")).status()).toBe(401);
  });
});

test.describe("an assistant that builds", () => {
  test.use({ role: "administrator" });

  test("makes a dashboard that its person opens, filters and finds changed", async ({
    page,
    browser,
    library,
    sessionOf,
  }) => {
    await library.send("PUT", "/api/api-settings", { enabled: true, mcp: true });
    const connection = await library.connection();
    const name = unique("Assistant");

    // The person makes the token, and copies the command with it.
    await page.goto("/account");
    await expect(page.getByLabel("Address of the MCP server")).toHaveValue(`${url}/api/mcp`);
    await expect(page.getByLabel("Command for Claude Code")).toHaveValue(/Bearer YOUR_TOKEN/);
    await screenshot(page, "account-connect");
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(page.getByLabel("Address of the MCP server")).toBeVisible();
    await screenshot(page, "account-connect-phone");
    await page.setViewportSize({ width: 1280, height: 720 });
    await page.getByRole("region", { name: "Access tokens" }).getByRole("button", { name: "New token" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name", { exact: true }).fill(name);
    for (const scope of ["Change questions and dashboards", "Read tables and columns", "Run SQL"]) {
      await dialog.getByLabel(scope, { exact: true }).check();
    }
    await dialog.getByRole("textbox", { name: "Your password in Plotgres" }).fill(accounts.administrator.password);
    await screenshot(page, "new-token-scopes");
    await dialog.getByRole("button", { name: "Create token" }).click();
    const secret = await secretIn(page, name);
    await expect(dialog.getByLabel("Command that asks for the token")).toHaveValue(
      new RegExp(`^read -rs TOKEN && claude mcp add .+ ${url}/api/mcp .+Bearer \\$TOKEN"$`),
    );
    await expect(dialog.getByLabel("Command for Claude Code")).toHaveValue(
      `claude mcp add --transport http plotgres ${url}/api/mcp --header "Authorization: Bearer ${secret}"`,
    );
    await screenshot(page, "token-with-command");
    await dialog.getByRole("button", { name: "Done" }).click();

    const robot = await program(page, secret);
    let calls = 0;
    const use = async (tool: string, given: Record<string, unknown>) => {
      const response = await robot.post("/api/mcp", {
        data: { jsonrpc: "2.0", id: ++calls, method: "tools/call", params: { name: tool, arguments: given } },
      });
      const { result } = (await response.json()) as { result: { isError: boolean; content: { text: string }[] } };
      const text = result.content[0]?.text ?? "";
      expect(result.isError, `${tool}: ${text}`).toBe(false);
      return JSON.parse(text) as Record<string, unknown> & {
        id: string;
        url: string;
        version: number;
        tables: { name: string }[];
        cards: { id: string }[];
      };
    };

    expect((await use("get_schema", { connection_id: connection.id })).tables.map((table) => table.name)).toContain(
      "public.customers",
    );
    await use("run_sql", {
      connection_id: connection.id,
      sql: "select country, count(*) from customers group by 1 limit 5",
    });
    const byCountry = {
      connection_id: connection.id,
      sql: "select trim(country) as country, count(*) as customers from customers where true [[ and country = {{country}} ]] group by 1 order by 2 desc, 1 limit 8",
      parameters: [{ name: "country", type: "text" }],
      visualization: { type: "bar", x_column: "country", series: [{ column: "customers" }] },
    };
    expect(await use("try_question", byCountry)).not.toHaveProperty("cut");
    const bars = await use("create_question", {
      ...byCountry,
      name: unique("Customers by country"),
      folder_id: "personal",
    });
    const count = await use("create_question", {
      connection_id: connection.id,
      name: unique("Number of customers"),
      folder_id: "personal",
      definition: {
        source: { schema: "public", table: "customers" },
        columns: [{ aggregate: "count", label: "customers" }],
        filters: [{ column: "country", operator: "equals", parameter: "country" }],
      },
      parameters: [{ name: "country", type: "text" }],
      visualization: { type: "kpi", series: [{ column: "customers" }] },
    });
    const board = await use("create_dashboard", {
      name: unique("Customers"),
      folder_id: "personal",
      filters: [{ name: "country", label: "Country", type: "text" }],
      cards: [
        { text: "Where our customers are." },
        { question_id: count.id, title: "All customers", parameters: { country: "country" } },
        { question_id: bars.id, title: "By country", width: "two_thirds", parameters: { country: "country" } },
      ],
    });

    await page.goto(board.url);
    await expect(page.getByText("Where our customers are.")).toBeVisible();
    await expect(page.getByRole("heading", { name: "By country" })).toBeVisible();
    await expect(page.getByRole("textbox", { name: /^Country/ })).toBeVisible();
    await expect(page.getByLabel(/^Bar chart/)).toBeVisible();
    await screenshot(page, "dashboard-of-an-assistant");
    await page.getByRole("textbox", { name: /^Country/ }).fill("IT");
    await page.keyboard.press("Enter");
    await expect(page.getByLabel(/^Bar chart of .+ with 1 point/)).toBeVisible();

    const first = board.cards[0]?.id ?? "";
    await use("change_dashboard", {
      id: board.id,
      version: board.version,
      change_cards: [{ id: first, text: "Changed by the assistant." }],
      add_cards: [{ question_id: bars.id, title: "Once more", width: "full" }],
    });
    await page.reload();
    await expect(page.getByText("Changed by the assistant.")).toBeVisible();
    await expect(page.getByRole("heading", { name: "Once more" })).toBeVisible();
    // Whoever looks finds that it was no person.
    const details = (await (await page.request.get(`/api/dashboards/${board.id}`)).json()) as Record<string, unknown>;
    expect(details).toMatchObject({ updated_with_token: true });

    // It is private to the person until they share it.
    const editor = await browser.newContext({ baseURL: url, storageState: await sessionOf("editor") });
    expect((await editor.request.get(`/api/dashboards/${board.id}`)).status()).toBe(404);
    await editor.close();
  });
});

/** Runs a program as someone who copied it from the guide. */
function runExample(
  command: string,
  args: readonly string[],
  cwd: string,
  env: Record<string, string>,
): Promise<{ code: number; stdout: string; stderr: string }> {
  return new Promise((resolve) => {
    execFile(command, args, { cwd, env: { ...process.env, ...env }, timeout: 60_000 }, (error, stdout, stderr) => {
      resolve({ code: error === null ? 0 : typeof error.code === "number" ? error.code : -1, stdout, stderr });
    });
  });
}

test.describe("files", () => {
  test.use({ role: "administrator" });

  // What the command `plotgres apply` sends. internal/app/api_files_integration_test.go has the command itself.
  test("make a dashboard that says where it comes from", async ({ page, library }) => {
    test.slow(); // From a new token to the audit log, over seven pages.
    await library.send("PUT", "/api/api-settings", { enabled: true, mcp: false });
    const connection = await library.connection({ default_access: "sql" });
    const name = unique("Files");
    await page.goto("/account");
    const section = page.getByRole("region", { name: "Access tokens" });
    await section.getByRole("button", { name: "New token" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name", { exact: true }).fill(name);
    await dialog.getByLabel("Apply files with questions and dashboards").check();
    await dialog.getByLabel("Apply files with connections, groups and people").check();
    await dialog.getByRole("textbox", { name: "Your password in Plotgres" }).fill(accounts.administrator.password);
    await screenshot(page, "files-token");
    await dialog.getByRole("button", { name: "Create token" }).click();
    const secret = await secretIn(page, name);
    await dialog.getByRole("button", { name: "Done" }).click();

    const [revenue, sales, team] = [unique("Revenue by month"), unique("Sales"), unique("Sales team")];
    const files = [
      {
        path: "plotgres.yaml",
        content: `kind: plotgres\nformat: 1\nsource: ${name.toLowerCase().replace(" ", "-")}\nrepository: https://git.example.org/analytics\n`,
      },
      { path: "groups/sales.yaml", content: `kind: group\nid: sales\nname: ${team}\nmembers: []\n` },
      {
        path: "questions/revenue.yaml",
        content: `kind: question\nid: revenue\nname: ${revenue}\nconnection: ${connection.name}\nsql: |\n  select month, sum(revenue) as revenue\n  from monthly_sales\n  group by month\n  order by month\n  limit 12\nvisualization:\n  type: bar\n  x_column: month\n  series:\n    - column: revenue\n      label: Revenue\n`,
      },
      {
        path: "dashboards/sales.yaml",
        content: `kind: dashboard\nid: sales\nname: ${sales}\ncards:\n  - {id: revenue, question: revenue, x: 0, y: 0, width: 12, height: 5}\n`,
      },
    ];
    const pipeline = await program(page, secret);
    const looked = (await (await pipeline.post("/api/files/apply", { data: { files } })).json()) as {
      plan: string;
      applied: boolean;
      changes: { action: string }[];
    };
    expect(looked).toMatchObject({
      applied: false,
      changes: [{ action: "create" }, { action: "create" }, { action: "create" }],
    });
    const applied = (await (
      await pipeline.post("/api/files/apply", { data: { files, plan: looked.plan } })
    ).json()) as { applied: boolean };
    expect(applied.applied).toBe(true);

    // The dashboard works, and whoever wants to change it reads that this does not last.
    await page.goto(listed("dashboards", sales));
    await page.getByRole("link", { name: sales }).first().click();
    await expect(page.getByText("From files")).toBeVisible();
    await expect(page.getByText("Loading")).toHaveCount(0);
    await screenshot(page, "files-dashboard");
    await page.goto(`${new URL(page.url()).pathname}/edit`);
    const note = page.getByRole("note");
    await expect(note).toContainText("Change dashboards/sales.yaml of");
    await expectAccessible(page, async () => {
      await expect(note).toBeVisible();
    });
    await screenshot(page, "files-dashboard-edit");

    await page.goto(listed("questions", revenue));
    await page.getByRole("link", { name: revenue }).first().click();
    await expect(note).toContainText("Change questions/revenue.yaml of");
    await expect(page.getByRole("button", { name: "Save", exact: true })).toBeVisible();
    await expectAccessible(page, async () => {
      await expect(note).toBeVisible();
    });
    await screenshot(page, "files-question");

    await page.goto("/users/groups");
    await page.getByRole("link", { name: team }).click();
    await expect(note).toContainText("This group comes from files.");
    await screenshot(page, "files-group");
    await page.goto("/activity");
    await page.getByRole("tab", { name: "Audit log" }).click();
    await expect(page.getByText("Applied files").first()).toBeVisible();
  });
});

test.describe("an application that knows only the address", () => {
  test("is connected by signing in, and ends when it is revoked", async ({
    page,
    library,
    browser,
    sessionOf,
    browserErrors,
  }) => {
    browserErrors.expect(/status of 401/);
    const application = await startApplication();
    try {
      // Nobody can connect it at first.
      await library.send("PUT", "/api/api-settings", { enabled: true, mcp: true });
      expect(await application.discover()).toBeUndefined();
      const administration = await browser.newContext({ baseURL: url, storageState: await sessionOf("administrator") });
      const settings = await administration.newPage();
      await settings.goto("/settings#api");
      const section = settings.getByRole("region", { name: "API and MCP server" });
      await section.getByLabel(/^Applications that people connect by signing in/).fill(application.host);
      await section.getByRole("button", { name: "Save" }).click();
      await expect(section.getByText(`Applications of ${application.host} need only this address.`)).toBeVisible();

      const connection = await library.connection({ default_access: "none" });
      const person = await library.user("editor");
      await library.grant(connection, person, "sql");
      const start = await application.discover();
      expect(start).toBeDefined();
      await page.goto(start ?? "");
      // Signing in is as always, and leads back to what the application asks for.
      await page.getByLabel("Email").fill(person.email);
      await page.getByRole("textbox", { name: "Password" }).fill(person.password);
      await page.getByRole("button", { name: "Sign in", exact: true }).click();
      const heading = page.getByRole("heading", { name: "Connect an application" });
      await expect(heading).toBeVisible();
      await expect(page.getByText(application.host)).toBeVisible();
      await expect(page.getByText("Plotgres cannot tell which one it is.")).toBeVisible();
      await expect(page).toHaveURL(`${url}/connect`);
      await expectAccessible(page, async () => {
        await expect(heading).toBeVisible();
      });
      await page.getByLabel("Run SQL").check();
      await page.getByRole("textbox", { name: "Your password in Plotgres" }).fill(person.password);
      await page.getByRole("button", { name: "Connect", exact: true }).click();
      await expect(page.getByText("The application is connected.")).toBeVisible();
      await application.fetchTokens();
      expect(
        await application.use("run_sql", { connection_id: connection.id, sql: "select 41 + 1 as answer" }),
      ).toContain('"42"');
      await application.refresh();
      expect(
        await application.use("run_sql", { connection_id: connection.id, sql: "select 42 + 1 as answer" }),
      ).toContain('"43"');

      await page.goto("/account#tokens");
      await expect(page.getByRole("table", { name: "Your access tokens" })).toContainText(
        `Application of ${application.host}`,
      );
      await settings.reload();
      await expect(settings.getByRole("table", { name: "Access tokens" })).toContainText(
        `Application of ${application.host}`,
      );
      await settings.getByRole("button", { name: `Revoke the token ${application.name}` }).click();
      await settings.getByRole("button", { name: "Revoke token" }).click();
      await expect(settings.getByText(`The token ${application.name} does not work any more.`).first()).toBeVisible();
      expect(await application.use("list_connections", {})).toBeUndefined();
      await administration.close();
    } finally {
      await application.stop();
    }
  });

  for (const [provider, signIn] of Object.entries({
    "Example Inc.": async (page: Page) => {
      await page.getByPlaceholder("email address").fill("nele@example.org");
      await page.getByPlaceholder("password").fill("made-up password");
      await page.getByRole("button", { name: "Login" }).click();
    },
    "Example SAML": async (page: Page) => {
      await page.getByRole("textbox", { name: "Email" }).fill(unique("application").toLowerCase().replaceAll(" ", "-"));
      await page.getByRole("combobox", { name: "Domain" }).selectOption("example.org");
      await page.getByRole("button", { name: "Sign In" }).click();
    },
  })) {
    test(`is connected after signing in with ${provider}`, async ({ page, library, browserErrors }) => {
      browserErrors.expect(/status of 401/);
      const application = await startApplication({ state: "s".repeat(1500) }); // More than a provider can bring back.
      try {
        await library.send("PUT", "/api/api-settings", {
          enabled: true,
          mcp: true,
          application_hosts: [application.host],
        });
        await page.goto((await application.discover()) ?? "");
        await page.getByRole("button", { name: `Sign in with ${provider}` }).click();
        await signIn(page);
        await expect(page.getByRole("heading", { name: "Connect an application" })).toBeVisible();
        // There is no password to ask for.
        await expect(page.getByRole("textbox", { name: "Your password in Plotgres" })).toHaveCount(0);
        await page.getByRole("button", { name: "Connect", exact: true }).click();
        await expect(page.getByText("The application is connected.")).toBeVisible();
        await application.fetchTokens();
        expect(await application.use("list_connections", {})).toContain("connections");
      } finally {
        await application.stop();
      }
    });
  }
});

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
    expect(
      (await request.post("/api/session", { data: { email: person.email, password: person.password } })).status(),
    ).toBe(200);
    const made = await request.post("/api/account/tokens", {
      data: {
        name: "Guide",
        scopes: ["library:read", "library:write", "sql:run"],
        expires_in_days: 1,
        password: person.password,
      },
    });
    const { secret } = (await made.json()) as { secret: string };
    await request.dispose();

    // Only what stands for something of the reader is replaced, and all of it has to be there.
    const guide = await readFile(new URL("../../docs/public-api.md", import.meta.url), "utf8");
    const placeholders = {
      "https://plotgres.example.com": url,
      "plotgres_pat_...": secret,
      "9d2b1c1e-5a57-4b0f-8a3e-0f1f6d3c2b1a": question.id,
    };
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
    const [find, run, file, make, ...others] = of("sh");
    const [program, ...otherPrograms] = of("python");
    const [document, settings, ...otherDocuments] = of("json");
    // A new example has to be tried here too.
    expect([find, run, file, make, program, document, settings].every((example) => example !== undefined)).toBe(true);
    expect([...others, ...otherPrograms, ...otherDocuments]).toEqual([]);
    expect(new Set(examples.map(({ language }) => language))).toEqual(new Set(["sh", "json", "python"]));

    const cwd = testInfo.outputPath();
    const environment = { PLOTGRES: url, TOKEN: secret };
    const inShell = (code = "", env: Record<string, string> = environment) =>
      runExample("bash", ["-euo", "pipefail", "-c", code], cwd, env);

    // The first one sets the variables for the others.
    const found = await inShell(find, {});
    expect(found.code, found.stderr).toBe(0);
    expect((JSON.parse(found.stdout) as { questions: { id: string }[] }).questions.map(({ id }) => id)).toContain(
      question.id,
    );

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

    const making = await inShell(make);
    expect(making.code, making.stdout + making.stderr).toBe(0);
    const board = JSON.parse(making.stdout) as {
      url: string;
      cards: { parameters: Record<string, string>; place: { width: number } }[];
    };
    expect(board.url).toMatch(/\/dashboards\/[0-9a-f-]{36}$/);
    expect(board.cards.map(({ parameters, place }) => [parameters, place.width])).toEqual([
      [{}, 12],
      [{ since: "since" }, 12],
    ]);

    // The guide promises that neither takes a part of a result for all of it.
    const broken = await library.question(
      connection,
      "select repeat('x', 9000), 1 / (50 - n) from generate_series(1, 100) n",
    );
    for (const example of [run, file]) {
      const cut = await inShell(example?.replaceAll(question.id, broken.id).replace(/'\{"values": .*\}\}'/, "'{}'"));
      expect(cut.code, cut.stderr).toBe(18); // A partial file.
    }

    // The settings for an AI application lead to the server.
    const { mcpServers } = JSON.parse(settings ?? "") as {
      mcpServers: { plotgres: { url: string; headers: Record<string, string> } };
    };
    const context = await playwright.request.newContext({ storageState: signedOut });
    const tools = await context.post(mcpServers.plotgres.url, {
      headers: mcpServers.plotgres.headers,
      data: { jsonrpc: "2.0", id: 1, method: "tools/list" },
    });
    expect(
      ((await tools.json()) as { result: { tools: { name: string }[] } }).result.tools.map(({ name }) => name),
    ).toEqual([
      "search",
      "get_question",
      "get_dashboard",
      "run_question",
      "list_connections",
      "run_sql",
      "try_question",
      "create_question",
      "change_question",
      "create_dashboard",
      "change_dashboard",
      "list_folders",
      "create_folder",
      "move_items",
    ]);
    await context.dispose();
  });
});
