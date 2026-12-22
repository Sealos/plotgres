import { randomInt } from "node:crypto";

import type { Browser, Page } from "@playwright/test";

import { accounts, metadata } from "../environment.ts";
import { expect, screenshot, signedOut, signIn, test } from "../fixtures.ts";
import { unique } from "../library.ts";
import { connect } from "../sample.ts";

const password = "four made-up words";

test.use({ role: "administrator" });

/** Another person at another browser. */
async function elsewhere(browser: Browser) {
  // Failed attempts count for an address, so each run has its own.
  const address = `198.18.${String(randomInt(256))}.${String(randomInt(256))}`;
  const context = await browser.newContext({ storageState: signedOut, extraHTTPHeaders: { "X-Forwarded-For": address } });
  return { page: await context.newPage(), [Symbol.asyncDispose]: () => context.close() };
}

async function takeLink(page: Page, name: string) {
  const dialog = page.getByRole("dialog", { name: `Give ${name} this link` });
  const link = await dialog.getByLabel("Link", { exact: true }).inputValue();
  await dialog.getByRole("button", { name: "Done" }).click();
  await expect(dialog).toBeHidden();
  return link;
}

async function choosePassword(page: Page, link: string, chosen: string) {
  await page.goto(link);
  await page.getByLabel("New password", { exact: true }).fill(chosen);
  await page.getByRole("button", { name: "Save password" }).click();
  await expect(page.getByRole("heading", { name: "Your password is saved" })).toBeFocused();
}

async function signInOnPage(page: Page, email: string, given: string) {
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password", { exact: true }).fill(given);
  await page.getByRole("button", { name: "Sign in" }).click();
}

const brokenLink = (page: Page) => page.getByRole("heading", { name: "This link does not work" });

test("a user is added, changed, deactivated and gets a new password", async ({ page, browser, browserErrors }) => {
  browserErrors.expect(/status of 409/);
  const name = unique("Nora New");
  const email = `${name.replaceAll(" ", ".").toLowerCase()}@example.com`;
  await page.goto("/");
  await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Users" }).click();
  await page.getByRole("button", { name: "Add user" }).click();
  await page.getByLabel("Name", { exact: true }).fill(name);
  await page.getByLabel("Email").fill("admin@example.com");
  await page.getByRole("dialog").getByRole("button", { name: "Add user" }).click();
  await expect(page.getByText("Another user has this email.")).toBeVisible();
  await page.getByLabel("Email").fill(email);
  await page.getByRole("dialog").getByRole("button", { name: "Add user" }).click();
  await expect(page.getByRole("button", { name: "Copy link" })).toBeFocused();
  const link = await takeLink(page, name);
  await page.getByLabel("Search users").fill(name);
  await expect(page.getByRole("row", { name })).toContainText("No password yet");

  await using other = await elsewhere(browser);
  const person = other.page;
  const requested: string[] = [];
  person.on("request", (request) => { requested.push(request.url()); });
  await person.goto(link);
  await expect(person.getByText(email)).toBeVisible();
  await screenshot(person, "choose-password");
  await choosePassword(person, link, password);
  const token = new URL(link).hash.slice(1);
  expect(token).toHaveLength(43);
  expect(requested.filter((address) => new URL(address).href.replace(/#.*/, "").includes(token))).toEqual([]);

  // It works once. The page is loaded again, because only the part after the # is the same.
  await person.goto("/status");
  await person.goto(link);
  await expect(brokenLink(person)).toBeVisible();
  await screenshot(person, "link-does-not-work");
  await person.getByRole("link", { name: "Go to the sign-in" }).click();
  await signInOnPage(person, email, password);
  const navigation = person.getByRole("navigation", { name: "Main" });
  await expect(navigation.getByRole("link")).toHaveText(["Dashboards", "Questions"]);

  // A changed role applies to the next request.
  await page.getByRole("link", { name }).click();
  await page.getByLabel("Role").selectOption("editor");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText(`${name} was saved.`).first()).toBeVisible();
  await screenshot(page, "user-settings");
  await person.reload();
  await expect(navigation.getByRole("link")).toHaveText(["Dashboards", "Questions", "Connections"]);

  await page.getByRole("button", { name: "Deactivate" }).click();
  const confirmation = page.getByRole("alertdialog");
  await expect(confirmation).toContainText("Their questions and dashboards stay");
  await screenshot(page, "deactivate-user");
  await confirmation.getByRole("button", { name: "Deactivate" }).click();
  await expect(page.getByText("This user cannot sign in.")).toBeVisible();
  await expect(page.getByRole("region", { name: "Sign-in" })).toBeFocused();
  await navigation.getByRole("link", { name: "Questions" }).click();
  const ended = person.getByRole("dialog", { name: "Your session has ended" });
  await expect(ended).toBeVisible();
  await ended.getByLabel("Password", { exact: true }).fill(password);
  await ended.getByRole("button", { name: "Sign in" }).click();
  await expect(ended.getByText("The email or the password is wrong.")).toBeVisible();
  await page.getByRole("button", { name: "Activate" }).click();
  await expect(page.getByText("This user can sign in.")).toBeVisible();
  await ended.getByRole("button", { name: "Sign in" }).click();
  await expect(ended).toBeHidden();

  // A reset ends the session and the password at once.
  await page.getByRole("button", { name: "Reset password" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Reset password" }).click();
  const second = await takeLink(page, name);
  await expect(page.getByText("This user has not chosen a password yet.")).toBeVisible();
  expect((await person.request.get("/api/account")).status()).toBe(401);
  expect((await person.request.post("/api/session", { data: { email, password } })).status()).toBe(401);
  await choosePassword(person, second, "another made-up password");
  // Someone else is signed in at this browser.
  await signIn(person.request, accounts.viewer);
  await person.getByRole("button", { name: "Sign in" }).click();
  await signInOnPage(person, email, "another made-up password");
  await expect(navigation).toBeVisible();
});

test("a link that expired or was replaced does not work", async ({ page, library, browser }) => {
  const user = await library.user("viewer");
  await page.goto(`/users/${user.id}`);
  await page.getByRole("button", { name: "Reset password" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Reset password" }).click();
  const first = await takeLink(page, user.name);
  await page.getByRole("button", { name: "Make a new link" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Make link" }).click();
  const second = await takeLink(page, user.name);

  await using other = await elsewhere(browser);
  await other.page.goto(first);
  await expect(brokenLink(other.page)).toBeVisible();

  // Open in time, but used too late.
  await other.page.goto(second);
  await other.page.getByLabel("New password", { exact: true }).fill(password);
  await using database = await connect(metadata.login, metadata.database);
  await database.client.query("UPDATE plotgres.password_links SET expires_at = now() WHERE user_id = $1", [user.id]);
  await other.page.getByRole("button", { name: "Save password" }).click();
  await expect(brokenLink(other.page)).toBeVisible();
});

test("a link does not survive a corrected email, nor a new link a password chosen meanwhile", async ({ page, library, browser, browserErrors }) => {
  browserErrors.expect(/status of 409/);
  const user = await library.user("viewer");
  await page.goto(`/users/${user.id}`);
  await page.getByRole("button", { name: "Reset password" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Reset password" }).click();
  const wrong = await takeLink(page, user.name);
  await page.getByLabel("Email").fill(`right.${user.email}`);
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByText("An earlier link stopped working").first()).toBeVisible();
  await using other = await elsewhere(browser);
  await other.page.goto(wrong);
  await expect(brokenLink(other.page)).toBeVisible();

  await page.getByRole("button", { name: "Make a new link" }).click();
  const question = page.getByRole("alertdialog");
  await question.getByRole("button", { name: "Make link" }).click();
  await choosePassword(other.page, await takeLink(page, user.name), password);
  // This page still says that there is no password.
  await page.getByRole("button", { name: "Make a new link" }).click();
  await question.getByRole("button", { name: "Make link" }).click();
  await expect(question).toContainText("This user has chosen a password");
  await expect(question).toContainText("Their password stops working");
  await question.getByRole("button", { name: "Cancel" }).click();
  await signIn(other.page.request, { ...user, email: `right.${user.email}`, password });
});

test("an administrator sees and changes what a user can use", async ({ page, library, browser }) => {
  const user = await library.user("editor");
  const connection = await library.connection({ default_access: "none" });
  await using other = await elsewhere(browser);
  await signIn(other.page.request, user);
  const levelOf = async () => {
    const { connections } = (await (await other.page.request.get("/api/connections")).json()) as { connections: { id: string; access: string }[] };
    return connections.find(({ id }) => id === connection.id)?.access;
  };

  await page.goto(`/users/${user.id}`);
  await page.getByRole("tab", { name: "Access" }).click();
  const row = page.getByRole("row", { name: connection.name });
  await expect(row).toContainText("Default");
  expect(await levelOf()).toBeUndefined();
  await row.getByRole("combobox").selectOption("Explore");
  await row.getByRole("button", { name: `Change the access to ${connection.name}` }).click();
  await expect(row).toContainText("Exception");
  expect(await levelOf()).toBe("explore");
  await row.getByRole("combobox").selectOption("Default (None)");
  await row.getByRole("button", { name: `Change the access to ${connection.name}` }).click();
  await expect(row.getByRole("cell", { name: "Default", exact: true })).toBeVisible();
  expect(await levelOf()).toBeUndefined();
});

test.describe("one's own account", () => {
  test.use({ role: undefined });

  test("has a name, a password and sessions to change", async ({ page, library, browser }) => {
    const person = await library.user("viewer");
    await signIn(page.context().request, person);
    await using second = await elsewhere(browser);
    await signIn(second.page.request, person);
    await using third = await elsewhere(browser);
    await signIn(third.page.request, person);
    const statusOf = async (browser: { page: Page }) => (await browser.page.request.get("/api/account")).status();

    await page.goto("/");
    await page.getByRole("button", { name: /^Account/ }).click();
    await page.getByRole("menuitem", { name: "Your account" }).click();
    const name = unique("Vera");
    await page.getByLabel("Your name").fill(name);
    await page.getByRole("button", { name: "Save name" }).click();
    await expect(page.getByRole("button", { name: `Account: ${name}` })).toBeVisible();

    const sessions = page.getByRole("table", { name: "Your sessions" });
    await expect(sessions.getByRole("row")).toHaveCount(4);
    await expect(sessions.getByRole("row", { name: "This browser" }).getByRole("button")).toHaveCount(0);
    await screenshot(page, "account");
    // The newest one is the first of the others.
    await sessions.getByRole("button", { name: /^End the session/ }).first().click();
    await expect(sessions.getByRole("row")).toHaveCount(3);
    expect([await statusOf(second), await statusOf(third)]).toEqual([200, 401]);
    await page.getByRole("button", { name: "End all other sessions" }).click();
    await expect(sessions.getByRole("row")).toHaveCount(2);
    expect([await statusOf(second), await statusOf(third)]).toEqual([401, 401]);

    // A changed password ends the others too.
    await signIn(second.page.request, person);
    await page.getByLabel("Current password", { exact: true }).fill(person.password);
    await page.getByLabel("New password", { exact: true }).fill("another made-up password");
    await page.getByRole("button", { name: "Change password" }).click();
    await expect(page.getByText("Password changed.").first()).toBeVisible();
    expect(await statusOf(second)).toBe(401);
    expect((await page.request.get("/api/account")).status()).toBe(200);
    const withOld = await second.page.request.post("/api/session", { data: { email: person.email, password: person.password } });
    expect(withOld.status()).toBe(401);
    await signIn(second.page.request, { ...person, password: "another made-up password" });
    expect(await statusOf(second)).toBe(200);
  });
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 375, height: 740 }, hasTouch: true, isMobile: true });

  test("the pages for users fit", async ({ page, library }) => {
    const user = await library.user("editor");
    await library.connection();
    for (const [path, ready] of [
      ["/users", page.getByRole("table", { name: "Users" })],
      [`/users/${user.id}`, page.getByRole("button", { name: "Deactivate" })],
      [`/users/${user.id}/access`, page.getByRole("combobox").first()],
      ["/account", page.getByRole("table", { name: "Your sessions" })],
    ] as const) {
      await page.goto(path);
      await expect(ready).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth), path).toBeLessThanOrEqual(375);
    }
  });
});
