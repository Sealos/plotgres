import { expectAccessible } from "../accessibility.ts";
import { accounts, newUsers } from "../environment.ts";
import { expect, screenshot, test } from "../fixtures.ts";

// A new instance can be set up only once, so this runs alone and before all other tests.
test("the first administrator sets Plotgres up", async ({ page, browserErrors }) => {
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
  await expect(page.getByRole("heading", { name: "Start with a database" })).toBeVisible();
  await screenshot(page, "first-page");

  for (const user of newUsers) {
    expect((await page.request.post("/api/users", { data: user })).status()).toBe(201);
  }
});
