import type { Page } from "@playwright/test";

import { url } from "../environment.ts";
import { expect, screenshot, signedOut, signIn, test } from "../fixtures.ts";
import { mailTo } from "../mail.ts";

// The people of the identity provider are in openid/dex.yaml. They stay the same when the
// tests run again, so each test accepts what an earlier run left.
const password = "made-up password";

async function signInAtProvider(page: Page, email: string) {
  await expect(page).toHaveURL(/oidc\.localhost/);
  await page.getByPlaceholder("email address").fill(email);
  await page.getByPlaceholder("password").fill(password);
  await page.getByRole("button", { name: "Login" }).click();
}

test("someone new signs in through a provider, and gets to the page that they wanted", async ({
  page,
  browserErrors,
}) => {
  browserErrors.expect(/status of 401/);
  await page.goto("/questions?search=orders");
  const button = page.getByRole("button", { name: "Sign in with Example Inc." });
  await expect(button).toBeVisible();
  await screenshot(page, "sign-in-providers");
  await button.click();
  await signInAtProvider(page, "nele@example.org");
  await expect(page.getByRole("heading", { name: "Questions", exact: true, level: 1 })).toBeVisible();
  await expect(page).toHaveURL(`${url}/questions?search=orders`);
  expect(await (await page.request.get("/api/account")).json()).toMatchObject({
    email: "nele@example.org",
    name: "Nele Newcomer",
    role: "viewer",
  });

  await page.goto("/account");
  await expect(page.getByRole("table", { name: "Connected accounts" })).toContainText("Example Inc.");
  await expect(page.getByRole("heading", { name: "Password" })).toBeHidden();
  await screenshot(page, "account-without-password");
});

for (const [email, reason] of [
  ["ursula@example.org", "an email that is not verified"],
  ["oskar@example.net", "an email of another domain"],
] as const) {
  test(`${reason} opens nothing`, async ({ page, browserErrors }) => {
    browserErrors.expect(/status of 40[13]/);
    await page.goto("/");
    await page.getByRole("button", { name: "Sign in with Example Inc." }).click();
    await signInAtProvider(page, email);
    await expect(page.getByRole("heading", { name: "That did not work" })).toBeFocused();
    await expect(page.getByText("This account cannot be used here.")).toBeVisible();
    // The code of the provider is not left in the address.
    await expect(page).toHaveURL(`${url}/sign-in/oidc/callback`);
    await screenshot(page, "sign-in-refused");
    await page.getByRole("link", { name: "Open Plotgres" }).click();
    await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  });
}

test("a person connects a provider, uses it after their session ended, and disconnects it", async ({
  page,
  library,
  browserErrors,
}) => {
  browserErrors.expect(/status of 40[13]/);
  const person = await library.user("editor");
  const connection = await library.connection({ default_access: "sql" });
  await signIn(page.context().request, person);
  await page.goto("/account");
  await page.getByRole("button", { name: "Connect Example Inc." }).click();
  const own = page.getByLabel("Your password in Plotgres", { exact: true });
  await own.fill("a wrong password");
  await page.getByRole("button", { name: "Go to Example Inc." }).click();
  await expect(page.getByText("The current password is wrong.")).toBeVisible();
  await screenshot(page, "connect-provider");
  await own.fill(person.password);
  await page.getByRole("button", { name: "Go to Example Inc." }).click();
  await signInAtProvider(page, "lina@example.org");
  const connected = page.getByRole("table", { name: "Connected accounts" });
  await expect(connected).toContainText("Example Inc.");
  await screenshot(page, "account-connected");

  await page.goto(`/questions/new?connection=${connection.id}`);
  const editor = page.getByRole("textbox", { name: "SQL of New question" });
  await expect(editor).toBeFocused();
  await page.keyboard.insertText("select 42 as answer");
  await page.context().clearCookies();
  await page.keyboard.press("ControlOrMeta+Enter");
  const dialog = page.getByRole("dialog", { name: "Your session has ended" });
  await expect(dialog.getByRole("link", { name: "Sign in with Example Inc." })).toBeVisible();
  await screenshot(page, "session-ended-providers");
  const opened = page.context().waitForEvent("page");
  await dialog.getByRole("link", { name: "Sign in with Example Inc." }).click();
  const other = await opened;
  // The page that another site can open too waits for a click.
  await other.getByRole("button", { name: "Sign in with Example Inc." }).click();
  await signInAtProvider(other, "lina@example.org");
  await expect(other.getByRole("button", { name: person.name })).toBeVisible();
  await other.close();
  await page.evaluate(() => {
    window.dispatchEvent(new Event("focus"));
  });
  await expect(dialog).toBeHidden();
  await expect(editor).toContainText("select 42 as answer");

  await page.goto("/account");
  await connected.getByRole("button", { name: "Disconnect Example Inc." }).click();
  await expect(connected).toBeHidden();
});

test("a link for a forgotten password also disconnects the providers", async ({ page, library, browserErrors }) => {
  browserErrors.expect(/status of 401/);
  const person = await library.user("viewer");
  await signIn(page.context().request, person);
  await page.goto("/account");
  await page.getByRole("button", { name: "Connect Example Inc." }).click();
  await page.getByLabel("Your password in Plotgres", { exact: true }).fill(person.password);
  await page.getByRole("button", { name: "Go to Example Inc." }).click();
  await signInAtProvider(page, "frida@example.org");
  const connected = page.getByRole("table", { name: "Connected accounts" });
  await expect(connected).toContainText("Example Inc.");

  await page.context().clearCookies();
  await page.goto("/forgot-password");
  await page.getByLabel("Email").fill(person.email);
  await page.getByRole("button", { name: "Send link" }).click();
  await page.goto((await mailTo(person.email)).link);
  await expect(page.getByLabel("Also disconnect my sign-in providers")).toBeChecked();
  await expect(page.getByText("Example Inc.")).toHaveCount(0);
  await screenshot(page, "choose-password-providers");
  await page.getByLabel("New password", { exact: true }).fill("four made-up words");
  await page.getByRole("button", { name: "Save password" }).click();
  await expect(page.getByRole("navigation", { name: "Main" })).toBeVisible();
  await page.goto("/account");
  await expect(page.getByRole("button", { name: "Connect Example Inc." })).toBeVisible();
  await expect(connected).toBeHidden();
});

test.describe("as an administrator", () => {
  test.use({ role: "administrator" });

  test("the settings of the server and the providers of a user are shown", async ({ page, browser }) => {
    await page.goto("/users/sign-in");
    // The address from before leads to all settings.
    await expect(page).toHaveURL(`${url}/settings`);
    await expect(page.getByRole("heading", { name: "Sign-in with Example Inc." })).toBeVisible();
    await page
      .getByRole("region", { name: "Email", exact: true })
      .getByText("Values from environment variables")
      .click();
    await expect(page.getByText("mail, port 1025")).toBeVisible();
    await page
      .getByRole("region", { name: "Sign-in with Example Inc." })
      .getByText("Values from environment variables")
      .click();
    const settings = page.getByRole("table", { name: "Settings of Example Inc." });
    await expect(settings.getByRole("row", { name: /PLOTGRES_OIDC_CLIENT_SECRET/ })).toContainText("Set");
    await expect(page.getByText("made-up-client-secret")).toHaveCount(0);
    await screenshot(page, "sign-in-settings");

    // Someone whom the provider brings appears among the users, with what connects them. Not
    // the person of the first test, which can run at the same time.
    const context = await browser.newContext({ storageState: signedOut });
    const guest = await context.newPage();
    await guest.goto("/sign-in/oidc");
    await guest.getByRole("button", { name: "Sign in with Example Inc." }).click();
    await signInAtProvider(guest, "dora@example.org");
    await expect(guest.getByRole("button", { name: "Dora Disconnected" })).toBeVisible();
    await context.close();
    await page.goto("/users");
    await page.getByRole("link", { name: "Dora Disconnected" }).click();
    await expect(page.getByRole("table", { name: "Connected providers" })).toContainText("Example Inc.");
    await screenshot(page, "user-with-provider");
    // The email does not connect them again until an administrator allows it.
    await page.getByRole("button", { name: "Disconnect Example Inc." }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Disconnect" }).click();
    await page.getByRole("button", { name: "Allow connecting by email" }).click();
    await expect(page.getByText("gets this account, once")).toBeVisible();
    await screenshot(page, "allow-connecting-by-email");
    await page.getByRole("alertdialog").getByRole("button", { name: "Allow" }).click();
    await expect(page.getByRole("button", { name: "Allow connecting by email" })).toBeHidden();
    await page.goto("/activity/audit");
    await expect(page.getByText("Provider: Example Inc.").first()).toBeVisible();
    await screenshot(page, "audit-log-provider");
  });
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 375, height: 740 } });
  const fits = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);

  test("the page to sign in fits", async ({ page, browserErrors }) => {
    browserErrors.expect(/status of 401/);
    await page.goto("/");
    await expect(page.getByRole("button", { name: "Sign in with Microsoft" })).toBeVisible();
    expect(await fits(page)).toBe(true);
    await screenshot(page, "phone-sign-in-providers");
    await page.goto("/sign-in/oidc");
    await expect(page.getByRole("button", { name: "Sign in with Example Inc." })).toBeVisible();
    expect(await fits(page)).toBe(true);
    await screenshot(page, "phone-sign-in-start");
  });

  test.describe("as an administrator", () => {
    test.use({ role: "administrator" });

    test("the settings fit", async ({ page }) => {
      await page.goto("/settings");
      await page
        .getByRole("region", { name: "Sign-in with Microsoft" })
        .getByText("Values from environment variables")
        .click();
      await expect(page.getByRole("table", { name: "Settings of Microsoft" })).toBeVisible();
      expect(await fits(page)).toBe(true);
      await screenshot(page, "phone-sign-in-settings");
    });
  });
});
