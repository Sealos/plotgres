import { expect, screenshot, test } from "../fixtures.ts";

test("setup cannot be repeated", async ({ request }) => {
  const status = await request.get("/api/setup");
  expect(await status.json()).toEqual({ needed: false, password_reset: true });

  const repeated = await request.post("/api/setup", {
    data: { token: "any", email: "second@example.com", name: "Second", password: "made-up password" },
  });
  expect(repeated.status()).toBe(409);
  expect(await repeated.json()).toMatchObject({ error: { code: "setup_complete" } });
});

test.describe("the settings", () => {
  test.use({ role: "administrator" });

  test("have a list of their sections, beside them or above", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 720 });
    await page.goto("/settings#email");
    // Sections above it arrive later, and must not push it away.
    const email = page.getByRole("region", { name: "Email", exact: true });
    const list = page.getByRole("navigation", { name: "On this page" });
    await expect(list.getByRole("link", { name: "Webhooks" })).toBeVisible();
    await expect(email.getByRole("heading")).toBeInViewport();
    await list.getByRole("link", { name: "Public links" }).press("Enter");
    await expect(page.getByRole("region", { name: "Public links" })).toBeFocused();
    await expect(page.getByRole("region", { name: "Public links" }).getByRole("heading").first()).toBeInViewport({
      ratio: 1,
    });
    await expect(page).toHaveURL(/#public-links$/);
    await expect(list).toBeInViewport({ ratio: 1 });
    await screenshot(page, "settings-sections");
    // With a key, only the new tab goes there.
    const [tab] = await Promise.all([
      page.context().waitForEvent("page"),
      list.getByRole("link", { name: "Email" }).click({ modifiers: ["ControlOrMeta"] }),
    ]);
    await tab.close();
    await expect(page).toHaveURL(/#public-links$/);
    await expect(email).not.toBeFocused();
    // A heading that is no section of its own does not end behind the line of tabs either.
    await list.getByRole("link", { name: "Messages" }).click();
    const messages = page.getByRole("heading", { name: "Messages", exact: true });
    await expect(messages).toBeFocused();
    await expect.poll(async () => (await messages.boundingBox())?.y).toBeGreaterThanOrEqual(43);

    await page.setViewportSize({ width: 390, height: 844 });
    const button = page.getByRole("button", { name: "On this page" });
    await expect(button).toBeInViewport({ ratio: 1 });
    await button.press("ArrowDown");
    await page.keyboard.press("End");
    const last = page.getByRole("menuitem", { name: "Messages" });
    await expect(last).toBeInViewport({ ratio: 1 });
    await last.press("Enter");
    await expect(page.getByRole("heading", { name: "Messages", exact: true })).toBeFocused();
  });
});
