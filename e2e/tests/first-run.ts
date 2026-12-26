import { expectAccessible } from "../accessibility.ts";
import { accounts, newUsers } from "../environment.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { Library } from "../library.ts";
import { elsewhere, signInOnPage } from "../people.ts";

// A new instance can be set up only once, so this runs alone and before all other tests.
test("the first administrator sets Plotgres up", async ({ page, browser, browserErrors }) => {
  test.slow();
  browserErrors.expect(/status of 40[13]/);
  await page.goto("/");
  const title = page.getByRole("heading", { name: "Set up Plotgres" });
  await expect(title.or(page.getByRole("heading", { name: "Sign in" }))).toBeVisible();
  test.skip(!(await title.isVisible()), "This environment was set up before, by make e2e-up");
  await expect(page).toHaveTitle("Set up - Plotgres");
  await screenshot(page, "setup");
  await expectAccessible(page, async () => { await expect(title).toBeVisible(); });

  const { name, email, password } = accounts.administrator;
  await page.getByLabel("Setup token").fill("a wrong token");
  await page.getByLabel("Your name").fill(name);
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Create administrator" }).click();
  await expect(page.getByText("The setup token is wrong.")).toBeVisible();
  await expect(page.getByLabel("Setup token")).toBeFocused();

  await page.getByLabel("Setup token").fill(process.env.SETUP_TOKEN ?? "");
  await page.getByRole("button", { name: "Create administrator" }).click();
  // Nothing exists yet, so the start page says where to begin.
  await expect(page.getByRole("heading", { name: "First steps" })).toBeVisible();
  await screenshot(page, "first-page");

  const library = new Library(page.request);
  const steps = page.getByRole("region", { name: "First steps" });
  const connection = await library.connection({ default_access: "none" });
  const question = await library.question(connection, "select 4711 as orders");
  const dashboard = await library.dashboard([{ question }]);

  await test.step("nobody else has an account", async () => {
    await page.goto("/");
    await expect(steps.getByText(/^Nobody else has an account yet/)).toBeVisible();
    await steps.getByRole("link", { name: "Add a user" }).click();
    await expect(page.getByRole("dialog", { name: "Add a user" })).toBeVisible();
    for (const user of newUsers) {
      expect((await page.request.post("/api/users", { data: user })).status()).toBe(201);
    }
  });

  await using colleague = await elsewhere(browser);
  await test.step("a teammate has no access to the data", async () => {
    await colleague.page.goto("/questions");
    await signInOnPage(colleague.page, accounts.viewer.email, accounts.viewer.password);
    await expect(colleague.page.getByText("You do not have access to any connection yet. Ask an administrator for it.")).toBeVisible();
    await colleague.page.goto(`/dashboards/${dashboard.id}`);
    await expect(colleague.page.getByText(`You do not have access to the data of this card. ${name} can give it to you.`)).toBeVisible();

    await page.goto("/");
    await steps.getByRole("link", { name: "Give access" }).click();
    const share = page.getByRole("dialog", { name: `Share ${dashboard.name}` });
    await expect(share.getByText("2 people")).toBeVisible();
    await screenshot(page, "first-steps-access", { fullPage: false });
    await share.getByRole("button", { name: `Give ${accounts.viewer.name} access to ${connection.name}` }).click();
    await expect(share.getByText("1 person")).toBeVisible();
    // The dialog opens once, and not each time that the page is loaded.
    await page.reload();
    await expect(page.getByRole("heading", { name: dashboard.name })).toBeVisible();
    await expect(share).toBeHidden();
  });

  await test.step("the steps are over once the teammate saw the dashboard", async () => {
    await page.goto("/");
    await expect(steps.getByRole("link", { name: `Share ${dashboard.name}` })).toBeVisible();
    await screenshot(page, "first-steps-share");
    await colleague.page.reload();
    await expect(colleague.page.getByRole("region", { name: question.name }).getByText("4,711")).toBeVisible();
    // The server records the outcome a moment after the last row.
    await expect(async () => {
      await page.goto("/");
      await expect(page.getByRole("link", { name: dashboard.name }).first()).toBeVisible(); // It can be among the recent ones too.
      expect(await page.evaluate(() => Object.keys(localStorage).some((key) => key.startsWith("plotgres.steps.seen.")))).toBe(true);
    }).toPass({ timeout: 20_000 });
    await expect(steps).toBeHidden();
  });
});
