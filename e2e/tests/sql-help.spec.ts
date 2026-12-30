import type { Page } from "@playwright/test";

import { expect, screenshot, test } from "../fixtures.ts";

// The model is e2e/model/server.ts. The environment sets it up, so only the connection decides whether there is help.

const editorOf = (page: Page) => page.getByRole("textbox", { name: /^SQL of/ });
const sent = (page: Page) => page.getByRole("region", { name: "What is sent" });

async function startOn(page: Page, connection: { id: string }, sql = "") {
  await page.goto(`/questions/new?connection=${connection.id}`);
  await expect(editorOf(page)).toBeFocused();
  await page.keyboard.insertText(sql);
}

async function choose(page: Page, item: RegExp) {
  await page.getByRole("button", { name: "AI SQL assistant" }).click();
  await page.getByRole("menuitem", { name: item }).click();
}

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("somebody describes what they want, reads what is sent and takes the SQL", async ({ page, library }) => {
    const queries: string[] = [];
    page.on("request", (request) => {
      if (request.url().endsWith("/run")) {
        queries.push(request.url());
      }
    });
    await startOn(page, await library.connection({ default_access: "sql", allow_sql_help: true }), "select 1");
    await choose(page, /^Describe what you want/);
    const dialog = page.getByRole("dialog", { name: "Describe what you want" });
    await expect(dialog.getByText("made-up-model")).toBeVisible();
    await dialog.getByLabel("What do you want to know?").fill("How many paid orders does each country have?");
    await screenshot(page, "sql-help-question");
    await dialog.getByRole("button", { name: "Read what is sent" }).click();
    await expect(sent(page)).toContainText("How many paid orders does each country have?");
    await expect(sent(page)).toContainText("table public.customers");
    // No values, also not those that a type lists, and nothing that this role of the database cannot read.
    await expect(sent(page)).not.toContainText("returned");
    await expect(sent(page)).not.toContainText("salaries");
    await screenshot(page, "sql-help-sent");
    await dialog.getByRole("button", { name: "Send", exact: true }).click();
    const changes = dialog.getByRole("region", { name: /^Changed lines/ });
    await expect(changes).toContainText("where o.status = 'paid'");
    await expect(dialog.getByText(/The answer can be wrong/)).toBeVisible();
    await screenshot(page, "sql-help-proposal");
    await dialog.getByRole("button", { name: "Use this SQL" }).click();
    await expect(editorOf(page)).toContainText("group by c.country");
    await expect(editorOf(page)).toBeFocused();
    expect(queries).toEqual([]);
    await page.keyboard.press("ControlOrMeta+z");
    await expect(editorOf(page)).toHaveText("select 1");
    // A capital letter, as a keyboard sends it: with a small one, the editor takes it for undo on Linux.
    await page.keyboard.press("ControlOrMeta+Shift+Z");
    await expect(editorOf(page)).toContainText("group by c.country");
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(page.getByText(/^\d+ rows in/)).toBeVisible();
    expect(queries).toHaveLength(1);

    // They have read once what is sent, and still can.
    await choose(page, /^Explain this SQL/);
    const explanation = page.getByRole("dialog", { name: "Explain this SQL" });
    await expect(explanation.getByRole("button", { name: "Show what is sent" })).toBeVisible();
    await explanation.getByRole("button", { name: "Send", exact: true }).click();
    await expect(explanation.getByText(/It lists the paid orders of each country/)).toBeVisible();
    await screenshot(page, "sql-help-explanation");
  });

  test("an error is corrected without its text", async ({ page, library }) => {
    await startOn(
      page,
      await library.connection({ default_access: "sql", allow_sql_help: true }),
      "select name, town\nfrom customers\norder by name\nlimit 10",
    );
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(page.getByRole("region", { name: "Result" }).getByText('column "town" does not exist')).toBeVisible();
    await screenshot(page, "sql-help-error");
    await page.getByRole("button", { name: "Help with this error" }).click();
    const dialog = page.getByRole("dialog", { name: "Help with this error" });
    await expect(sent(page)).toContainText("42703 undefined_column, at line 1, character 14, which starts with: town");
    await expect(sent(page)).not.toContainText("does not exist");
    await dialog.getByRole("button", { name: "Send", exact: true }).click();
    await expect(dialog.getByText(/The table has no column town/)).toBeVisible();
    await screenshot(page, "sql-help-correction");
    await dialog.getByRole("button", { name: "Discard" }).click();
    await expect(editorOf(page)).toContainText("town");
  });

  test("links and pictures of an answer are only text, and waiting can be stopped", async ({ page, library }) => {
    const elsewhere: string[] = [];
    page.on("request", (request) => {
      const { hostname } = new URL(request.url());
      if (hostname === "example.com" || hostname.endsWith(".example.com")) {
        elsewhere.push(request.url());
      }
    });
    await startOn(page, await library.connection({ default_access: "sql", allow_sql_help: true }));
    await choose(page, /^Describe what you want/);
    const dialog = page.getByRole("dialog");
    const question = dialog.getByLabel("What do you want to know?");
    await question.fill("Sales slowly");
    await dialog.getByRole("button", { name: "Read what is sent" }).click();
    await dialog.getByRole("button", { name: "Send", exact: true }).click();
    await expect(dialog.getByText("Waiting for the model. Nothing runs until it answers.")).toBeVisible();
    await dialog.getByRole("button", { name: "Stop" }).click();
    await question.fill("Sales with a picture");
    await dialog.getByRole("button", { name: "Send", exact: true }).click();
    await expect(dialog.getByText("![sales](https://pictures.example.com/x.png?data=1)")).toBeVisible();
    await expect(dialog.getByRole("link")).toHaveCount(0);
    await expect(dialog.getByRole("img")).toHaveCount(0);
    expect(elsewhere).toEqual([]);
  });

  test("a connection that does not allow it has nothing of it", async ({ page, library }) => {
    const asked: string[] = [];
    page.on("request", (request) => {
      asked.push(request.url());
    });
    await startOn(page, await library.connection({ default_access: "sql" }), "select nothing");
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(page.getByRole("button", { name: "Go to the error" })).toBeVisible();
    await expect(page.getByText(/Help with|AI SQL assistant/)).toHaveCount(0);
    expect(asked.filter((address) => /sql-?help/i.test(address))).toEqual([]);
  });
});

test.describe("as an administrator", () => {
  test.use({ role: "administrator" });

  test("they see the model, and decide for each connection", async ({ page, library }) => {
    const connection = await library.connection();
    await page.goto(`/connections/${connection.id}`);
    await page.getByText("More rules", { exact: true }).click();
    const allow = page.getByLabel("Let the AI SQL assistant send its schema");
    await expect(allow).not.toBeChecked();
    await expect(page.getByText(/go to the model made-up-model at model:8000/)).toBeVisible();
    await allow.check();
    await screenshot(page, "sql-help-connection");
    await page.getByRole("button", { name: "Save connection" }).click();
    await expect(page.getByText(`${connection.name} was saved.`)).toBeVisible();

    await page.goto("/settings");
    const section = page.getByRole("region", { name: "AI SQL assistant", exact: true });
    await section.getByText("Values from environment variables").click();
    await expect(section.getByText("PLOTGRES_SQL_HELP_MODEL")).toBeVisible();
    await expect(section.getByText(connection.name)).toBeVisible();
    await section.getByRole("button", { name: "Test connection" }).click();
    await expect(page.getByText("The model answered.")).toBeVisible();
    await section.scrollIntoViewIfNeeded();
    await screenshot(page, "sql-help-settings");
  });
});
