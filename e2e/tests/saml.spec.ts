import type { Page } from "@playwright/test";

import { url } from "../environment.ts";
import { expect, screenshot, signIn, test } from "../fixtures.ts";

// The provider lets anyone in as anyone, see compose.e2e.yaml. The people stay when the
// tests run again, so each test accepts what an earlier run left.
async function signInAtProvider(page: Page, name: string, domain = "example.org") {
  await expect(page).toHaveURL(/saml\.localhost/);
  await page.getByRole("textbox", { name: "Email" }).fill(name);
  await page.getByRole("combobox", { name: "Domain" }).selectOption(domain);
  await page.getByRole("button", { name: "Sign In" }).click();
}

test("someone new signs in with SAML, and gets to the page that they wanted", async ({ page, browserErrors }) => {
  browserErrors.expect(/status of 401/);
  await page.goto("/questions?search=orders");
  const button = page.getByRole("button", { name: "Sign in with Example SAML" });
  await expect(button).toBeVisible();
  await screenshot(page, "saml-sign-in");
  await button.click();
  await signInAtProvider(page, "samira");
  await expect(page.getByRole("heading", { name: "Questions", exact: true, level: 1 })).toBeVisible();
  await expect(page).toHaveURL(`${url}/questions?search=orders`);
  expect(await (await page.request.get("/api/account")).json()).toMatchObject({
    email: "samira@example.org",
    name: "samira",
    role: "viewer",
  });
  // Nothing of the answer stays in the browser.
  expect(await page.evaluate(() => sessionStorage.getItem("plotgres.saml"))).toBeNull();

  await page.goto("/account");
  await expect(page.getByRole("table", { name: "Connected accounts" })).toContainText("Example SAML");
  await screenshot(page, "saml-account");
});

test("someone of another domain does not get in with SAML", async ({ page, browserErrors }) => {
  browserErrors.expect(/status of 40[13]/);
  await page.goto("/");
  await page.getByRole("button", { name: "Sign in with Example SAML" }).click();
  await signInAtProvider(page, "olaf", "example.net");
  await expect(page.getByRole("heading", { name: "That did not work" })).toBeFocused();
  await expect(page.getByText("This account cannot be used here.")).toBeVisible();
  await expect(page).toHaveURL(`${url}/sign-in/saml/callback`);
  await screenshot(page, "saml-refused");
});

test("an answer that this browser did not ask for signs nobody in", async ({ page, browserErrors }) => {
  browserErrors.expect(/status of 40[13]/);
  // The provider sends it without a request of Plotgres.
  await page.goto("/sign-in/saml");
  await page.getByRole("button", { name: "Sign in with Example SAML" }).click();
  await expect(page).toHaveURL(/saml\.localhost/);
  const provider = new URL(page.url());
  const plotgres = provider.searchParams.get("acsUrl");
  const audience = provider.searchParams.get("audience");
  await page.goto(
    `${provider.origin}/saml/login?${new URLSearchParams({ acsUrl: plotgres ?? "", audience: audience ?? "" }).toString()}`,
  );
  await signInAtProvider(page, "samira");
  await expect(page.getByText("This sign-in did not start in this browser")).toBeVisible();
  await screenshot(page, "saml-not-started");
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
});

test("a form that cannot be read shows a page that leads back to the sign-in", async ({ page, browserErrors }) => {
  browserErrors.expect(/status of 40[01]/);
  await page.goto("/sign-in/saml");
  await page.evaluate((action) => {
    const form = document.createElement("form");
    form.method = "post";
    form.action = action;
    document.body.append(form);
    form.submit();
  }, `${url}/api/sign-in/saml/acs`);
  await expect(page.getByRole("heading", { name: "That did not work" })).toBeVisible();
  await expect(page.getByText("The answer of the provider cannot be read.")).toBeVisible();
  await screenshot(page, "saml-form-refused");
  await page.getByRole("link", { name: "Back to the sign-in" }).click();
  await expect(page.getByRole("button", { name: "Sign in with Example SAML" })).toBeVisible();
});

test("a person connects a provider with SAML to their account", async ({ page, library }) => {
  const person = await library.user("editor");
  await signIn(page.context().request, person);
  await page.goto("/account");
  await page.getByRole("button", { name: "Connect Example SAML" }).click();
  await page.getByLabel("Your password in Plotgres", { exact: true }).fill(person.password);
  await page.getByRole("button", { name: "Go to Example SAML" }).click();
  // The session is still there after the form of another site.
  await signInAtProvider(page, "lasse");
  const connected = page.getByRole("table", { name: "Connected accounts" });
  await expect(connected).toContainText("Example SAML");
  await connected.getByRole("button", { name: "Disconnect Example SAML" }).click();
  await expect(connected).toBeHidden();
});

for (const [name, viewport] of [
  ["", { width: 1280, height: 800 }],
  ["phone-", { width: 375, height: 740 }],
] as const) {
  test.describe(`as an administrator, ${String(viewport.width)} wide`, () => {
    test.use({ role: "administrator", viewport });

    test("the settings say what the provider has to know", async ({ page }) => {
      await page.goto("/settings");
      const heading = page.getByRole("heading", { name: "Sign-in with Example SAML" });
      await expect(heading).toBeVisible();
      await expect(page.getByText("/api/sign-in/saml/acs")).toBeVisible();
      await page
        .getByRole("region", { name: "Sign-in with Example SAML" })
        .getByText("Values from environment variables")
        .click();
      await expect(page.getByRole("table", { name: "Settings of Example SAML" })).toContainText(
        "PLOTGRES_SAML_ID_ATTRIBUTE",
      );
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
      await heading.scrollIntoViewIfNeeded();
      await screenshot(page, `${name}saml-settings`);
    });
  });
}
