import { expect, screenshot, test } from "../fixtures.ts";

test("the status page shows that the server is ready", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Server status" })).toBeVisible();
  await expect(page.getByRole("status")).toContainText("Ready");
  await page.getByRole("button", { name: "Check again" }).click();
  await expect(page.getByRole("status")).toContainText("Ready");
  await screenshot(page, "status");
});

test("the status page follows the theme of the system", async ({ page }) => {
  await page.goto("/");
  const background = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  await page.emulateMedia({ colorScheme: "light" });
  const light = await background();
  await page.emulateMedia({ colorScheme: "dark" });
  expect(await background()).not.toBe(light);
});
