import { randomInt, randomUUID } from "node:crypto";

import type { Page } from "@playwright/test";

import { accounts, url } from "../environment.ts";
import { expect, screenshot, signIn, test } from "../fixtures.ts";

// Sent by the page itself, so that the browser applies its rules for cookies and origins.
function send(page: Page, method: string, route: string, data?: unknown) {
  return page.evaluate(
    async ([method, address, body]) => {
      const response = await fetch(address, {
        method,
        headers: { "Content-Type": "application/json" },
        ...(body === undefined ? {} : { body }),
      });
      return response.status;
    },
    [method, url + route, data === undefined ? undefined : JSON.stringify(data)] as const,
  );
}

test("a person signs in and out", async ({ page, browserErrors }) => {
  browserErrors.expect(/status of 401/);
  const { email, name, password } = accounts.viewer;
  await page.goto("/status");
  expect(await send(page, "GET", "/api/account")).toBe(401);

  expect(await send(page, "POST", "/api/session", { email, password })).toBe(200);
  expect(await send(page, "GET", "/api/account")).toBe(200);
  await page.reload();
  expect(await (await page.request.get("/api/account")).json()).toMatchObject({ email, name, role: "viewer" });

  const cookies = await page.context().cookies();
  expect(await send(page, "DELETE", "/api/session")).toBe(204);
  expect(await page.context().cookies()).toEqual([]);
  // The session itself has ended, not only the cookie.
  await page.context().addCookies(cookies);
  expect(await send(page, "GET", "/api/account")).toBe(401);
});

test.describe("a failed sign-in", () => {
  test.use({ role: "administrator" });

  test("does not tell whether the account exists", async ({ request }) => {
    const known = `${randomUUID()}@example.com`;
    const user = { email: known, name: "New user", role: "viewer", password: "made-up password" };
    expect((await request.post("/api/users", { data: user })).status()).toBe(201);

    // The server refuses an address after many failures, so each run has its own.
    const headers = { "X-Forwarded-For": `198.18.${String(randomInt(256))}.${String(randomInt(256))}` };
    const answers = [];
    for (const email of [known, `${randomUUID()}@example.com`]) {
      const response = await request.post("/api/session", { headers, data: { email, password: "wrong" } });
      const { error } = (await response.json()) as { error: { code: string; message: string } };
      answers.push({ status: response.status(), code: error.code, message: error.message });
    }
    expect(answers[0]).toMatchObject({ status: 401, code: "invalid_credentials" });
    expect(answers[1]).toEqual(answers[0]);
  });
});

test("a session that ends leads to the sign-in and back, without losing SQL", async ({
  page,
  library,
  browserErrors,
}) => {
  browserErrors.expect(/status of 401/);
  const person = await library.user("editor");
  const connection = await library.connection({ default_access: "sql" });
  await signIn(page.context().request, person);
  await page.goto(`/questions/new?connection=${connection.id}`);
  const editor = page.getByRole("textbox", { name: "SQL of New question" });
  await expect(editor).toBeFocused();
  await page.keyboard.insertText("select 42 as answer");

  // As if an administrator ended it, or it expired.
  await page.context().clearCookies();
  await page.keyboard.press("ControlOrMeta+Enter");
  const dialog = page.getByRole("dialog", { name: "Your session has ended" });
  await expect(dialog.getByLabel("Email")).toHaveValue(person.email);
  await expect(dialog.getByLabel("Password", { exact: true })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeVisible();
  await screenshot(page, "session-ended");
  await dialog.getByLabel("Password", { exact: true }).fill(person.password);
  await page.keyboard.press("Enter");
  await expect(dialog).toBeHidden();
  await expect(editor).toContainText("select 42 as answer");
  await page.getByRole("button", { name: "Run" }).click();
  await expect(page.getByRole("gridcell", { name: "42" })).toBeVisible();

  // A reload in that state shows the whole page to sign in, and the draft comes back too.
  await page.context().clearCookies();
  await page.reload();
  await page.getByLabel("Email").fill(person.email);
  await page.getByLabel("Password", { exact: true }).fill(person.password);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(editor).toContainText("select 42 as answer");

  // But not for the next person at this browser.
  await page.getByRole("button", { name: /^Account/ }).click();
  await page.getByRole("menuitem", { name: "Sign out" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  expect(
    await page.evaluate(() => Object.keys(sessionStorage).filter((key) => key.startsWith("plotgres.draft"))),
  ).toEqual([]);
});

test("signing out takes unsaved SQL from the other tabs too", async ({ page, library, browserErrors }) => {
  browserErrors.expect(/status of 401/);
  const person = await library.user("editor");
  const connection = await library.connection({ default_access: "sql" });
  await signIn(page.context().request, person);
  await page.goto(`/questions/new?connection=${connection.id}`);
  const editor = page.getByRole("textbox", { name: "SQL of New question" });
  await expect(editor).toBeFocused();
  await page.keyboard.insertText("select 42 as answer");
  await expect(page.getByText("Not saved")).toBeVisible();

  const other = await page.context().newPage();
  await other.goto("/dashboards");
  await other.getByRole("button", { name: /^Account/ }).click();
  await other.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(other.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await page.getByLabel("Email").fill(person.email);
  await page.getByLabel("Password", { exact: true }).fill(person.password);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await page.getByRole("link", { name: "Questions" }).click();
  await expect(page.getByRole("heading", { name: "Questions", exact: true, level: 1 })).toBeVisible();
  await expect(page.getByText("select 42 as answer")).toHaveCount(0);
});

test("nothing is saved as someone who signed in from another tab", async ({ page, library, browserErrors }) => {
  browserErrors.expect(/status of 409/);
  const [first, second] = [await library.user("editor"), await library.user("editor")];
  await signIn(page.context().request, first);
  const dashboard = await library.dashboard([{ body: "A text", title: "Note" }]);
  await page.goto(`/dashboards/${dashboard.id}/edit`);
  await page.getByRole("button", { name: "More for Note" }).click();
  await page.getByRole("menuitem", { name: "Remove" }).click();
  await signIn(page.context().request, second);
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByRole("button", { name: second.name })).toBeVisible();
  expect(await library.send("GET", `/api/dashboards/${dashboard.id}`)).toMatchObject({
    version: 1,
    cards: [{ title: "Note" }],
  });
});

test("a tab follows a new role, and a new session of another tab, without losing SQL", async ({
  page,
  library,
  browserErrors,
}) => {
  browserErrors.expect(/status of 40[13]/);
  const person = await library.user("editor");
  const connection = await library.connection({ default_access: "sql" });
  const comeBack = () =>
    page.evaluate(() => {
      window.dispatchEvent(new Event("focus"));
    });
  const become = async (role: string) => {
    await library.send("PATCH", `/api/users/${person.id}`, { role });
    await comeBack();
  };
  await signIn(page.context().request, person);
  await page.goto("/connections");
  await page.getByRole("link", { name: connection.name, exact: true }).click();
  await expect(page.getByRole("tree")).toBeVisible();
  await become("administrator");
  await expect(page.getByLabel("Host", { exact: true })).toHaveValue("postgres");

  await page.goto(`/questions/new?connection=${connection.id}`);
  const editor = page.getByRole("textbox", { name: "SQL of New question" });
  await expect(editor).toBeFocused();
  await page.keyboard.insertText("select 42 as answer");
  await become("editor");
  await expect(editor).toContainText("select 42 as answer");

  await page.context().clearCookies();
  await comeBack();
  const dialog = page.getByRole("dialog", { name: "Your session has ended" });
  await expect(dialog).toBeVisible();
  await signIn(page.context().request, person);
  await comeBack();
  await expect(dialog).toBeHidden();
  await expect(editor).toContainText("select 42 as answer");

  await become("viewer");
  await expect(editor).toBeHidden();
  await expect(page.getByRole("region", { name: "Your unsaved SQL" })).toContainText("select 42 as answer");
});
